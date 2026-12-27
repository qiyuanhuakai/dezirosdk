// Exercise both halves of the DezirClip transition. Plans do not stand in
// for released packages. Real bytes are checked only with an explicit path.
import assert from 'node:assert/strict';
import {createHash} from 'node:crypto';
import {copyFile,mkdir,mkdtemp,open,readFile,readdir,rm,writeFile} from 'node:fs/promises';
import {tmpdir} from 'node:os';
import {join,resolve} from 'node:path';
import {releases,stableNames,previewNames,sample} from './check-previews.mjs';

const hash=b=>createHash('sha256').update(b).digest('hex');
export async function checkClip(root,build,dir,invoke){
  const read=rel=>readFile(join(root,rel));
  const want=JSON.parse(await read('sdk/testdata/clip-v0.3.2.json'));
  const snapshot='sdk/testdata/clip-v0.3.2-github.json';
  const raw=await read(snapshot),published=JSON.parse(raw);
  assert.equal(hash(raw),want.snapshotSHA256);
  assert.equal(published.id,want.releaseID);
  assert.equal(published.tag_name,want.tag);
  assert.equal(published.published_at,want.publishedAt);
  assert.equal(published.assets.length,49);
  for(const a of [...want.packages,want.candidate]){
    const p=published.assets.find(x=>x.name===a.name);
    assert.deepEqual(p,{name:a.name,id:a.id,size:a.size,state:'uploaded',digest:'sha256:'+a.sha256,updated_at:a.updatedAt});
  }
  const cmd=(args,expected=0)=>JSON.parse(invoke(['clip',...args],expected));
  const last=cmd(['--tag','v0.3.3']);
  const next=cmd(['--tag','v0.4.0']);
  assert.equal(last.phase,'final-tauri');
  assert.equal(last.expected.filter(e=>e.variant==='tauri').length,4);
  assert.equal(last.expected.filter(e=>e.variant==='mygo').length,6);
  assert.equal(next.phase,'mygo-only');
  assert.equal(next.expected.length,6);
  assert(next.expected.every(e=>e.variant==='mygo'));
  const host=['--current','v0.3.3','--target','windows-amd64-setup','--variant'];
  const migration=cmd(['--tag','v0.4.0',...host,'tauri'],2);
  const retained=cmd(['--tag','v0.4.0',...host,'mygo']);
  const older=['--current','v0.3.2','--variant','mygo','--target','windows-amd64-setup'];
  const early=cmd(['--tag','v0.4.0',...older],2);
  const bridge=cmd(['--tag','v0.3.3',...older]);
  assert.equal(early.code,'BRIDGE_REQUIRED');
  assert.equal(early.requiredBridge,'v0.3.3');
  assert.equal(bridge.advice,'switch_to_native_channels');
  assert.deepEqual(early.clientIndexes,['stable.json']);
  assert.deepEqual(migration.clientIndexes,['stable.json']);
  assert.deepEqual(retained.clientIndexes,['native-stable.json']);
  assert.equal(migration.code,'MANUAL_MIGRATION');
  assert.equal(retained.advice,'same_desktop_only');
  const beta=cmd(['--tag','v0.4.0-rc.1',...host,'tauri']);
  assert.equal(beta.code,'WAIT_FOR_STABLE');
  const transition={schema:1,scope:'client_advice_with_simulated_successor',productionReady:false,last,next,migration,retained,beta,early,bridge};
  await writeFile(join(build,'clip-transition.json'),JSON.stringify(transition,null,2)+'\n');
  const args=['--tag',want.tag,'--github-snapshot',snapshot];
  if(dir){
    const readPinned=async a=>{
      const b=await readFile(join(resolve(dir),a.name));
      assert.equal(b.length,a.size);
      assert.equal(hash(b),a.sha256);
      return JSON.parse(b);
    };
    const candidate=await readPinned(want.candidate);
    await readPinned(want.channel);
    assert.equal(candidate.repository,'qiyuanhuakai/dezirclip');
    assert.equal(candidate.source_revision,want.revision);
    assert.equal(candidate.release_id,want.releaseID);
    assert.equal(candidate.tag,want.tag);
    assert.equal(candidate.channel.sha256,want.channel.sha256);
    assert.equal(candidate.channel.asset_name,want.channel.name);
    assert.equal(candidate.channel.name,'stable');
    assert.equal(candidate.products.length,published.assets.length-1);
    const byName=new Map(published.assets.map(a=>[a.name,a]));
    byName.delete(want.candidate.name);
    for(const a of candidate.products){
      assert.deepEqual(a,byName.get(a.name));
      byName.delete(a.name);
    }
    assert.equal(byName.size,0);
    const hosts=JSON.parse(await read('sdk/testdata/hosts/set.json'));
    const {publicKey}=hosts.products.find(p=>p.id==='dezirclip');
    args.push('--channel',join(resolve(dir),want.channel.name),'--artifacts',resolve(dir),'--public-key',publicKey);
  }
  const observed=cmd([...args,'--report',join(build,dir?'clip-v0.3.2.json':'clip-metadata.json')],dir?0:2);
  assert.equal(observed.releaseFiles,49);
  assert.equal(observed.minisignVerified,dir?10:0);
  assert.equal(observed.productionReady,false);
  assert.equal(observed.code,dir?'OK':'PROOF_MISSING');
  assert.equal(observed.releaseSHA256,want.snapshotSHA256);
  assert.equal(observed.expected.length,10);
  if(dir)assert.equal(observed.channelSHA256,want.channel.sha256);
  for(const entry of observed.expected){
    const file=want.packages.find(a=>a.name===entry.name);
    assert(file);
    if(dir)assert.deepEqual(entry.verified,{name:file.name,size:file.size,sha256:file.sha256});
    else assert.equal(entry.verified,undefined);
  }
  return {tag:want.tag,scope:observed.scope,releaseFiles:observed.releaseFiles,verified:observed.minisignVerified,
    lastTauri:last.tag,simulated:{mygoOnly:next.tag,legacyClient:migration.code,olderNative:early.code,preview:beta.code}};
}

export async function checkFinal(root,build,dir,invoke){
  const base='sdk/testdata/clip-v0.3.3';
  const read=name=>readFile(join(root,base,name));
  const raw=await read('plan.json'),plan=JSON.parse(raw);
  const snapshot=await read('github.json'),published=JSON.parse(snapshot);
  const prior=JSON.parse(await readFile(join(root,'sdk/testdata/hosts/set.json')));
  assert.equal(plan.publicKey,prior.products.find(p=>p.id==='dezirclip').publicKey);
  assert.equal(hash(snapshot),plan.snapshotSHA256);
  assert.equal(published.id,plan.releaseID);
  assert.equal(published.published_at,plan.publishedAt);
  const args=['clip','--tag','v0.3.3','--bridge',base];
  if(dir)args.push('--artifacts',resolve(dir));
  const report=join(build,dir?'clip-v0.3.3.json':'clip-final-metadata.json');
  const r=JSON.parse(invoke([...args,'--report',report],dir?0:2));
  assert.equal(r.code,dir?'OK':'PROOF_MISSING');
  assert.equal(r.scope,dir?'bridge_release_files':'bridge_metadata');
  assert.equal(r.productionReady,false);
  assert.equal(r.tag,plan.tag);
  assert.equal(r.revision,plan.revision);
  assert.equal(r.releaseID,published.id);
  assert.equal(r.planSHA256,hash(raw));
  assert.equal(r.releaseSHA256,hash(snapshot));
  assert.equal(r.releaseFiles,53);
  assert.equal(r.candidateProducts,52);
  assert.equal(r.evidence.length,24);
  assert.equal(r.nativeEntriesMatched,6);
  assert.equal(r.historicalChannelSHA256,hash(await read('stable.json')));
  assert.equal(r.nativeChannelSHA256,hash(await read('native-stable.json')));
  assert.equal(r.releaseFilesMatched,dir?53:0);
  assert.equal(r.channelFilesMatched,dir?2:0);
  assert.equal(r.channelEntriesVerified,dir?10:0);
  assert.equal(r.minisignVerified,dir?18:0);
  assert.equal(r.cliBinariesInspected,dir?4:0);
  assert.equal(r.appImages?.length??0,dir?4:0);
  for(const {asset,control,route} of r.appImages??[]){
    for(const file of [asset,control]){
      const a=published.assets.find(a=>a.name===file.name);
      assert.equal(a.digest,'sha256:'+file.sha256);
      assert.equal(a.size,file.size);
    }
    assert.equal(control.name,asset.name+'.zsync');
    assert.equal(route.startsWith('gh-releases-zsync|'),asset.name.startsWith('DezirClip-MyGo_'));
  }
  const names=Object.values(JSON.parse(await read('native-stable.json')).mygo_platforms).map(e=>e.url.split('/').at(-1));
  const six=r.evidence.filter(e=>names.includes(e.target.name));
  assert.equal(six.length,6);
  assert.equal(new Set(six.map(e=>e.target.target)).size,6);
  const scratch=await mkdtemp(join(tmpdir(),'Deziro 单个文件 '));
  const one=(target,path,expected=0)=>{
    const raw=invoke(['clip','--tag',r.tag,'--target',target,'--file',path],expected);
    assert(!raw.includes('单个文件'));
    const d=JSON.parse(raw);
    assert.equal(d.planSHA256,r.planSHA256);
    assert.equal(d.releaseID,r.releaseID);
    assert.equal(d.target,target);
    assert.equal(d.scope,'native_bridge_download');
    assert.equal(d.productionReady,false);
    assert.equal(d.variant,'mygo');
    assert.equal(d.minisignVerified,expected===0);
    assert.equal(d.status,['allow','deny','pending'][expected]);
    if(expected!==0)assert.equal(d.verified,undefined);
    return d;
  };
  try{
    // Supply one file at a time. An adjacent signature, channel, or download
    // directory must not be needed to decide what is trusted.
    for(const {target,asset} of six){
      const path=join(scratch,asset.name);
      const absent=one(target.target,path,2);
      assert.equal(absent.code,'PROOF_MISSING');
      assert.deepEqual(absent.expected,asset);
      if(!dir)continue;
      await copyFile(join(resolve(dir),asset.name),path);
      const d=one(target.target,path);
      assert.equal(d.code,'OK');
      assert.deepEqual(d.expected,asset);
      assert.deepEqual(d.verified,asset);
      const wrong=six.find(e=>e.target.target!==target.target&&e.target.target.split('-')[0]===target.target.split('-')[0]);
      assert.equal(one(wrong.target.target,path,1).code,'TARGET_MISMATCH');
      const f=await open(path,'r+');
      try{
        const pos=Math.floor(asset.size/2),byte=Buffer.alloc(1);
        assert.equal((await f.read(byte,0,1,pos)).bytesRead,1);
        byte[0]^=1;
        assert.equal((await f.write(byte,0,1,pos)).bytesWritten,1);
      }finally{await f.close()}
      assert.equal(one(target.target,path,1).code,'BAD_SIGNATURE');
      await rm(path);
    }
  }finally{await rm(scratch,{recursive:true,force:true})}
  return {tag:r.tag,scope:r.scope,releaseFiles:r.releaseFilesMatched,channels:r.channelFilesMatched,
    nativeMatches:r.nativeEntriesMatched,verified:r.minisignVerified,appImages:r.appImages?.length??0,cli:r.cliBinariesInspected,
    singleFile:{missing:six.length,verified:dir?six.length:0,wrongCPU:dir?six.length:0,modified:dir?six.length:0}};
}

// Check the frozen release using only supplied channels. Then simulate the
// first preview and stable switch, with no production signing material.
export async function checkCutover(root,build,dir,invoke){
  const base=join(root,'sdk/testdata/clip-v0.3.3');
  const raw=name=>readFile(join(base,name));
  const run=(tag,channels,extra=[],expected=2)=>{
    const r=JSON.parse(invoke(['clip','--tag',tag,'--cutover',channels,...extra],expected));
    assert.equal(r.productionReady,false);
    assert.equal(r.status,['allow','deny','pending'][expected]);
    assert.equal(r.legacyTag,'v0.3.3');
    assert.equal(r.tag,tag);
    return r;
  };
  const legacy=await raw('stable.json'),native=await raw('native-stable.json');
  const report=join(build,dir?'clip-cutover.json':'clip-cutover-metadata.json');
  const r=run('v0.3.3',dir?resolve(dir):base,[...(dir?['--artifacts',resolve(dir)]:[]),'--report',report],dir?0:2);
  assert.deepEqual(r,JSON.parse(await readFile(report)));
  assert.equal(r.scope,dir?'native_cutover_desktop_files':'native_cutover_metadata');
  assert.equal(r.code,dir?'OK':'PROOF_MISSING');
  assert.equal(r.planSHA256,hash(await raw('plan.json')));
  assert.equal(r.releaseSHA256,hash(await raw('github.json')));
  assert.equal(r.historicalChannelSHA256,hash(legacy));
  assert.equal(r.nativeStableSHA256,hash(native));
  assert.equal(r.selectedIndex,'native-stable.json');
  assert(r.legacyStablePinned&&r.channelValidated);
  assert.equal(r.evidence.length,6);
  assert(r.evidence.every(e=>e.target.variant==='mygo'&&e.target.proof==='minisign'));
  assert.equal(r.minisignVerified,dir?6:0);
  assert.equal(r.releaseFilesMatched,dir?14:0);
  assert.equal(r.channelEntriesVerified,dir?6:0);
  assert.equal(r.appImages?.length??0,dir?2:0);
  assert.equal(r.previewAliasesMatched,0);
  const scratch=await mkdtemp(join(tmpdir(),'Deziro 新通道 '));
  const staging=await mkdtemp(join(tmpdir(),'Native 索引 '));
  const previous=join(scratch,'previous'),prior=join(previous,'channels');
  const put=(name,b)=>writeFile(join(scratch,name),Buffer.isBuffer(b)?b:JSON.stringify(b));
  const simulated=[];
  try{
    assert.equal(run('v0.3.3',scratch).failed,'stable.json');
    await put('stable.json',legacy);
    assert.equal(run('v0.3.3',scratch).failed,'native-stable.json');
    // The original dual index is the only channel input. The generated
    // Native index must match the independently published bytes exactly.
    const out=join(staging,'新索引');
    const project=['--artifacts',dir?resolve(dir):base,'--stage-native',out];
    const staged=run('v0.3.3',scratch,project,dir?0:2);
    assert.equal(staged.scope,'native_local_staging');
    assert.deepEqual(await readdir(scratch),['stable.json']);
    assert.deepEqual(await readFile(join(scratch,'stable.json')),legacy);
    if(dir){
      assert.deepEqual(staged.preparedFiles,[{name:'native-stable.json',size:native.length,sha256:hash(native)}]);
      assert.deepEqual(staged.evidence,r.evidence);
      assert.deepEqual(await readdir(out),['native-stable.json']);
      assert.deepEqual(await readFile(join(out,'native-stable.json')),native);
      assert.equal(run('v0.3.3',scratch,project,1).code,'CATALOG_CONFLICT');
      assert.deepEqual(await readFile(join(out,'native-stable.json')),native);
      await rm(out,{recursive:true});
    }else{
      assert.equal(staged.code,'PROOF_MISSING');
      assert.equal(staged.preparedFiles,undefined);
    }
    assert.deepEqual(await readdir(staging),[]);
    for(const tag of ['v0.4.0-rc.1','v0.4.0']){
      const preview=tag.includes('-');
      const index=preview?'native-preview.json':'native-stable.json';
      const {expected}=JSON.parse(invoke(['clip','--tag',tag],0));
      assert.equal(expected.length,6);
      const now='2027-01-01T00:00:00Z';
      const release={id:700000001,tag_name:tag,prerelease:preview,draft:false,published_at:now,assets:[]};
      const channel={version:tag.slice(1),platforms:{},mygo_platforms:{}};
      const add=async(name,text)=>{
        const body=Buffer.from(text);
        release.assets.push({id:release.assets.length+1,name,size:body.length,state:'uploaded',digest:'sha256:'+hash(body),updated_at:now});
        await put(name,body);
      };
      for(const {name,variant,platform,target} of expected){
        assert.equal(variant,'mygo');
        const signature='inert '+platform;
        channel.mygo_platforms[platform]={url:'https://github.com/qiyuanhuakai/dezirclip/releases/download/'+tag+'/'+name,signature};
        await add(name,'inert '+name);
        await add(name+'.sig',signature);
        if(target.endsWith('-appimage'))await add(name+'.zsync','sample');
      }
      assert.equal(release.assets.length,14);
      await put('native-stable.json',native);
      await put(index,channel);
      await put('github.json',release);
      const args=['--github-snapshot',join(scratch,'github.json')];
      const check=(status=1)=>run(tag,scratch,args,status);
      const active=check(2);
      assert(active.channelValidated&&active.legacyStablePinned);
      assert.equal(active.code,'PROOF_MISSING');
      assert.equal(active.selectedIndex,index);
      assert.equal(active.minisignVerified,0);
      assert.equal(active.evidence.length,6);
      if(preview){
        assert.equal(active.nativeStableSHA256,hash(native));
        assert.equal(active.nativePreviewSHA256,hash(Buffer.from(JSON.stringify(channel))));
        await put('native-stable.json',channel);
        assert.equal(check().failed,'native-stable.json');
        await put('native-stable.json',native);
      }
      const fake=run(tag,scratch,[...args,'--artifacts',scratch],1);
      assert.equal(fake.code,'INVALID_SCHEMA');
      assert(!fake.minisignVerified);
      const unsigned=run(tag,base,[...args,'--artifacts',scratch,'--stage-native',out],1);
      assert.equal(unsigned.code,'INVALID_SCHEMA');
      assert.equal(unsigned.preparedFiles,undefined);
      if(preview){
        await mkdir(prior,{recursive:true});
        for(const name of ['stable.json','preview.json','native-stable.json'])await writeFile(join(prior,name),await raw(name));
        await copyFile(join(scratch,index),join(prior,index));
        await copyFile(join(scratch,'github.json'),join(previous,'github.json'));
      }
      const advance=[...args,'--artifacts',scratch,'--stage-native',out];
      const unknown=run(tag,prior,advance,1);
      assert.equal(unknown.code,'CATALOG_CONFLICT');
      assert.equal(unknown.failed,'native-preview.json');
      const blocked=run(tag,prior,[...advance,'--previous-preview',previous],preview?1:2);
      assert.equal(blocked.code,preview?'CATALOG_ROLLBACK':'PROOF_MISSING');
      assert(blocked.failed.startsWith('previous/'));
      assert.equal(blocked.previousPreview,undefined);
      assert.equal(blocked.preparedFiles,undefined);
      assert.deepEqual(await readdir(staging),[]);
      const changed=Buffer.from(legacy);
      changed[0]^=1;
      await put('stable.json',changed);
      assert.equal(check().code,'DIGEST_MISMATCH');
      await put('stable.json',legacy);
      const [platform]=Object.keys(channel.mygo_platforms);
      const one=channel.mygo_platforms[platform];
      const absent=structuredClone(channel);
      delete absent.platforms;
      await put(index,absent);
      assert.equal(check().code,'INVALID_SCHEMA');
      await put(index,{...channel,platforms:{[platform]:one}});
      assert.equal(check().code,'TARGET_MISMATCH');
      const partial=structuredClone(channel);
      delete partial.mygo_platforms[platform];
      await put(index,partial);
      assert.equal(check(2).channelValidated,false);
      await put(index,channel);
      await put('github.json',{...release,prerelease:!preview});
      assert.equal(check().code,'INVALID_SCHEMA');
      await add('DezirClip_'+channel.version+'_x64-setup.exe','retired desktop');
      await put('github.json',release);
      assert.equal(check().code,'TARGET_MISMATCH');
      simulated.push({tag,index,code:active.code,rejectedUnsigned:true,unverifiedPrevious:unknown.code,previousPreview:blocked.code});
    }
  }finally{
    await rm(scratch,{recursive:true,force:true});
    await rm(staging,{recursive:true,force:true});
  }
  return {tag:r.tag,releaseFiles:r.releaseFilesMatched,verified:r.minisignVerified,appImages:r.appImages?.length??0,
    legacyPinned:r.legacyStablePinned,rebuiltNativeSHA256:dir?hash(native):null,simulated};
}

// Opt in to public metadata only. The programs used as evidence still come
// from the explicitly supplied local fixture directory, never from gh.
export async function checkPublicClip(root,work,dir,invoke,previews){
  const tag='v0.3.3',input=join(work,'capture'),output=join(work,'native projection');
  const snapshot=JSON.parse(invoke(['clip','--tag',tag,'--capture-github',input],0));
  assert.equal(snapshot.scope,'public_native_inputs');
  assert.equal(snapshot.code,'OK');
  assert.equal(snapshot.tag,tag);
  assert(snapshot.captured&&!snapshot.productionReady);
  const sources=join(input,'channels');
  const frozen=join(root,'sdk/testdata/clip-v0.3.3');
  const files=await readdir(sources);
  const latest=releases.at(-1),preview=await sample(root,latest);
  const active=[...stableNames,...previewNames].sort();
  assert.deepEqual(files.sort(),active);
  assert.deepEqual(snapshot.activeChannels.map(a=>a.name).sort(),active);
  const actual=join(input,'github.json');
  assert.equal(hash(await readFile(actual)),hash(await readFile(join(frozen,'github.json'))),
    'The public v0.3.3 release inventory differs from the pinned inventory');
  for(const file of snapshot.activeChannels){
    assert(files.includes(file.name));
    const b=await readFile(join(sources,file.name));
    const stable=stableNames.includes(file.name);
    const expected=await readFile(join(stable?frozen:preview.base,file.name));
    assert.equal(hash(b),hash(expected),
      file.name+' changed since '+(stable?tag:latest.tag)+'. Review the new public release and its signed artifacts before updating the fixture.');
    if(file.name==='native-preview.json')assert.equal(file.id,latest.indexID);
    assert.equal('sha256:'+hash(b),file.digest);
    assert.equal(b.length,file.size);
  }
  const args=['clip','--tag',tag,'--cutover',sources,'--github-snapshot',actual,'--artifacts',resolve(dir)];
  const audit=JSON.parse(invoke(args,0));
  assert(audit.legacyStablePinned&&audit.channelValidated&&!audit.productionReady);
  assert.equal(audit.minisignVerified,6);
  assert.equal(audit.releaseFilesMatched,14);
  assert.equal(audit.legacyPreviewSHA256,hash(await readFile(join(frozen,'preview.json'))));
  assert.equal(audit.releaseSHA256,snapshot.releaseSHA256);
  const rebuilt=JSON.parse(invoke([...args,'--stage-native',output],0));
  assert.equal(rebuilt.code,'OK');
  assert.equal(rebuilt.preparedFiles.length,1);
  assert.equal(rebuilt.preparedFiles[0].sha256,audit.nativeStableSHA256);
  assert.deepEqual(await readFile(join(output,'native-stable.json')),await readFile(join(sources,'native-stable.json')));
  const check=['clip','--tag',latest.tag,'--cutover',sources,'--github-snapshot',join(preview.base,'github.json')];
  if(previews)check.push('--artifacts',resolve(previews,latest.tag,'files'));
  const rc=JSON.parse(invoke(check,previews?0:2));
  assert.equal(rc.code,previews?'OK':'PROOF_MISSING');
  assert.equal(rc.nativePreviewSHA256,latest.index);
  assert.equal(rc.minisignVerified,previews?6:0);
  assert.equal(rc.previewAliasesMatched,previews?2:0);
  assert(rc.legacyStablePinned&&rc.channelValidated&&!rc.productionReady);
  return {snapshot,matched:audit.releaseFilesMatched,signed:audit.minisignVerified,rebuilt:rebuilt.preparedFiles[0],
    preview:{tag:rc.tag,sha256:rc.nativePreviewSHA256,verified:rc.minisignVerified,aliases:rc.previewAliasesMatched}};
}
