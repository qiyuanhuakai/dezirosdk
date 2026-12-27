// Rehearse pinned Native previews without changing an
// installed app, a user checkout, a release, or a live channel.
import assert from 'node:assert/strict';
import {createHash} from 'node:crypto';
import {copyFile,mkdir,readFile,readdir,writeFile} from 'node:fs/promises';
import {join,resolve} from 'node:path';

export const releases=[
  {tag:'v0.4.0-rc.1',id:498751719,release:'9f09fa3f3c9970b0351d50ff0c3eb8fa6ab61b1030e1362e58ef1abc7c4c844f',
   indexID:948166138,index:'2e6fa9c7ab114f30546f65931f226caa0735a8d2133ea615c815425394bf0dee'},
  {tag:'v0.4.0-rc.2',id:499364412,release:'25fc680cd2ee798e08c09aa6104a3694deefbe303c336b79d999ae4d6f990915',
   indexID:951405445,index:'61a2041278950ef335aed8ad2e33810f041a04acb4318a8f2ec72862186e9c3a'},
  {tag:'v0.4.0-rc.3',id:499698286,release:'275036ddabab12fa6a410aced3f57abc0ea7dd962e9de3a0b4cf2407103ecde6',
   indexID:953070645,index:'ea32fe462ca9105db0619e95af34b7018c7d697326a81d11b4a33f552ffdff4a'}
];
export const stableNames=['stable.json','preview.json','native-stable.json'];
export const previewNames=['native-preview.json','DezirClip-MyGo-preview-amd64.AppImage.zsync','DezirClip-MyGo-preview-aarch64.AppImage.zsync'];
const hash=b=>createHash('sha256').update(b).digest('hex');

export async function sample(kit,pin){
  const base=join(kit,'sdk','testdata','clip-'+pin.tag);
  const raw=await readFile(join(base,'github.json'));
  const index=await readFile(join(base,'native-preview.json'));
  assert.equal(hash(raw),pin.release);
  assert.equal(hash(index),pin.index);
  const inventory=JSON.parse(raw),channel=JSON.parse(index);
  assert.equal(inventory.id,pin.id);
  assert.equal(inventory.tag_name,pin.tag);
  assert.equal(inventory.assets.length,33);
  assert(inventory.prerelease&&!inventory.draft);
  assert.equal('v'+channel.version,pin.tag);
  assert.deepEqual(channel.platforms,{});
  assert.equal(Object.keys(channel.mygo_platforms).length,6);
  const assets=inventory.assets.filter(a=>/(?:\.AppImage|\.dmg|-setup\.exe)(?:\.sig|\.zsync)?$/.test(a.name));
  assert.equal(assets.length,14);
  assert(assets.every(a=>a.name.includes('MyGo')&&a.state==='uploaded'&&/^[a-zA-Z0-9_.-]+$/.test(a.name)&&/^sha256:[a-f0-9]{64}$/.test(a.digest)));
  for(const cpu of ['amd64','aarch64']){
    const file=await readFile(join(base,'DezirClip-MyGo-preview-'+cpu+'.AppImage.zsync'));
    const item=assets.find(a=>a.name==='DezirClip-MyGo_'+channel.version+'_'+cpu+'.AppImage.zsync');
    assert.equal(item.size,file.length);
    assert.equal(item.digest,'sha256:'+hash(file));
  }
  return {base,assets,channel};
}

export async function checkPreviews(kit,work,dir,invoke){
  const original=join(kit,'sdk/testdata/clip-v0.3.3');
  const scratch=join(work,'Native preview replay');
  const bridge=join(scratch,'bridge');
  await mkdir(bridge,{recursive:true});
  for(const name of stableNames)await copyFile(join(original,name),join(bridge,name));
  const result=[];
  let prior;
  for(const pin of releases){
    const {base,assets,channel}=await sample(kit,pin);
    const folder=join(scratch,pin.tag),channels=join(folder,'channels'),files=join(folder,'files');
    await mkdir(channels,{recursive:true});
    for(const n of [...stableNames,...previewNames])await copyFile(join(stableNames.includes(n)?original:base,n),join(channels,n));
    const inventory=join(folder,'github.json');
    await copyFile(join(base,'github.json'),inventory);
    const run=(path,extra=[],status=0)=>JSON.parse(invoke(['clip','--tag',pin.tag,'--cutover',path,'--github-snapshot',inventory,...extra],status));
    const meta=run(channels,[],2);
    assert.equal(meta.code,'PROOF_MISSING');
    assert.equal(meta.releaseSHA256,pin.release);
    assert.equal(meta.nativePreviewSHA256,pin.index);
    assert.equal(meta.selectedIndex,'native-preview.json');
    assert.equal(meta.minisignVerified,0);
    assert(meta.legacyStablePinned&&meta.channelValidated&&!meta.productionReady);
    assert.equal(meta.evidence.length,6);
    assert(meta.evidence.every(e=>e.target.variant==='mygo'));
    // Repeat the boundary checks on the published shape, independently of
    // the small synthetic fixtures. Only scratch copies are ever modified.
    const index=join(channels,'native-preview.json');
    await writeFile(index,JSON.stringify({...channel,platforms:channel.mygo_platforms}));
    assert.equal(run(channels,[],1).code,'TARGET_MISMATCH');
    await copyFile(join(base,'native-preview.json'),index);
    const github=JSON.parse(await readFile(inventory));
    const rpm=github.assets.find(a=>a.name.endsWith('.rpm'));
    assert(rpm);
    rpm.name=rpm.name.replace('.rpm','-unexpected.rpm');
    await writeFile(inventory,JSON.stringify(github));
    assert.equal(run(channels,[],1).code,'TARGET_MISMATCH');
    await copyFile(join(base,'github.json'),inventory);
    const summary={tag:pin.tag,releaseID:pin.id,releaseSHA256:pin.release,nativePreviewSHA256:pin.index,
      countedAssets:33,desktopTargets:6,verified:0,rebuilt:0,legacyPinned:true,productionReady:false};
    if(dir){
      await mkdir(files);
      for(const a of assets)await copyFile(join(resolve(dir),pin.tag,'files',a.name),join(files,a.name));
      const audit=run(channels,['--artifacts',files]);
      assert.equal(audit.code,'OK');
      assert.equal(audit.releaseFilesMatched,14);
      assert.equal(audit.minisignVerified,6);
      assert.equal(audit.previewAliasesMatched,2);
      assert.equal(audit.nativePreviewSHA256,pin.index);
      assert.equal(audit.nativeStableSHA256,hash(await readFile(join(bridge,'native-stable.json'))));
      assert.equal(audit.legacyPreviewSHA256,hash(await readFile(join(bridge,'preview.json'))));
      assert(!audit.productionReady);
      const notes=join(folder,'release-notes.txt'),out=join(scratch,pin.tag+'-staged');
      await writeFile(notes,channel.notes,{flag:'wx'});
      const args=['--artifacts',files,'--notes',notes,'--stage-native',out];
      const unchecked=run(channels,args,1);
      assert.equal(unchecked.code,'CATALOG_CONFLICT');
      const rollback=run(channels,[...args,'--previous-preview',folder],1);
      assert.equal(rollback.code,'CATALOG_ROLLBACK');
      assert(!unchecked.preparedFiles&&!rollback.preparedFiles);
      await assert.rejects(readdir(out),{code:'ENOENT'});
      if(prior)args.push('--previous-preview',prior);
      const staged=run(prior?join(prior,'channels'):bridge,args);
      assert.equal(staged.minisignVerified,6);
      assert.equal(staged.previewAliasesMatched,2);
      assert(!staged.productionReady);
      if(prior){
        const previous = releases[result.length - 1];
        assert.equal(staged.previousPreview.tag,previous.tag);
        assert.equal(staged.previousPreview.inventory.sha256,previous.release);
        assert.equal(staged.previousPreview.index.sha256,previous.index);
        assert.equal(staged.previousPreview.minisignVerified,6);
        assert.equal(staged.previousPreview.releaseFilesMatched,14);
        summary.previousPreview=staged.previousPreview.tag;
      }
      assert.deepEqual((await readdir(out)).sort(),[...previewNames].sort());
      for(const name of previewNames)assert.deepEqual(await readFile(join(out,name)),await readFile(join(base,name)),name);
      for(const name of stableNames)assert.deepEqual(await readFile(join(channels,name)),await readFile(join(original,name)));
      Object.assign(summary,{verified:6,releaseFilesMatched:14,aliases:2,rebuilt:3});
    }
    result.push(summary);
    prior=folder;
  }
  return result;
}
