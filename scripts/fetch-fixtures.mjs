// Explicitly invoked download helper. Only fetch public, hash-pinned examples.
// No package is installed, extracted, signed or run. Existing files are never replaced.
import assert from 'node:assert/strict';
import {spawnSync} from 'node:child_process';
import {createHash} from 'node:crypto';
import {createReadStream,constants} from 'node:fs';
import {copyFile,lstat,mkdir,mkdtemp,readFile,rm,writeFile} from 'node:fs/promises';
import {dirname,join,resolve} from 'node:path';
import {fileURLToPath} from 'node:url';
import {parseArgs} from 'node:util';
import {releases,sample} from './check-previews.mjs';

const {values:o}=parseArgs({options:{
  canvas:{type:'string'},native:{type:'string'},menu:{type:'string'},hosts:{type:'string'},clip:{type:'string'},'clip-final':{type:'string'},
  'clip-previews':{type:'string'},'verify-only':{type:'boolean'}
}});
if(!o.canvas&&!o.native&&!o.menu&&!o.hosts&&!o.clip&&!o['clip-final']&&!o['clip-previews'])throw new Error('Supply --canvas DIR, --native DIR, --menu DIR, --hosts DIR, --clip DIR, --clip-final DIR or --clip-previews DIR');
const kit=dirname(dirname(fileURLToPath(import.meta.url)));
const read=async p=>JSON.parse(await readFile(join(kit,p),'utf8'));
const jobs=[];
if(o.canvas){
  const matrix=await read('examples/canvas/matrix-v0.1.0.json');
  const body=await read('examples/canvas/github-v0.1.0.json');
  assert.equal(matrix.version,body.tag_name);
  for(const {name} of Object.values(matrix.targets)){
    const a=body.assets.find(e=>e.name===name&&e.state==='uploaded');
    jobs.push([o.canvas,matrix.id,matrix.version,{name,size:a.size,sha256:a.digest.replace(/^sha256:/,'')}]);
  }
}
if(o['clip-previews'])for(const pin of releases){
  const {assets}=await sample(kit,pin);
  for(const a of assets)jobs.push([join(o['clip-previews'],pin.tag,'files'),'dezirclip',pin.tag,
    {name:a.name,size:a.size,sha256:a.digest.slice(7)},a.id]);
}
if(o.clip){
  const {id,tag,channel,candidate,packages}=await read('sdk/testdata/clip-v0.3.2.json');
  assert(id==='dezirclip'&&tag==='v0.3.2'&&packages.length===10&&channel.id===945513511&&channel.name==='stable.json');
  // The channel can be renamed on promotion. Pin its asset ID and digest
  // independently of its current display name.
  jobs.push([o.clip,id,'updater-channels',channel,channel.id]);
  for(const a of [candidate,...packages])jobs.push([o.clip,id,tag,a]);
}
if(o['clip-final']){
  const plan=await read('sdk/testdata/clip-v0.3.3/plan.json');
  const raw=await readFile(join(kit,'sdk/testdata/clip-v0.3.3/github.json'));
  const release=JSON.parse(raw);
  assert.equal(createHash('sha256').update(raw).digest('hex'),plan.snapshotSHA256);
  assert.equal(release.id,498288254);
  assert.equal(release.tag_name,'v0.3.3');
  assert.equal(release.assets.length,53);
  assert.deepEqual(plan.channels.map(a=>a.id),[945895838,945900367]);
  for(const a of [...plan.channels,...release.assets.slice().sort((a,b)=>a.size-b.size)]){
    const channel=plan.channels.includes(a);
    assert.equal(a.state,'uploaded');
    jobs.push([o['clip-final'],'dezirclip',channel?'updater-channels':'v0.3.3',
      {name:a.name,size:a.size,sha256:a.digest.replace(/^sha256:/,'')},channel?a.id:undefined]);
  }
}
if(o.hosts){
  const plan=await read('sdk/testdata/hosts/set.json');
  for(const {id,tag,snapshotSHA256,channel} of plan.products){
    assert(['dezirclip','dezirobroso'].includes(id)&&/^v[0-9.]+$/.test(tag));
    const raw=await readFile(join(kit,'sdk/testdata/hosts',id,tag,'github.json'));
    assert.equal(createHash('sha256').update(raw).digest('hex'),snapshotSHA256);
    const info=JSON.parse(raw);
    assert.equal(info.tag_name,tag);
    const dir=join(o.hosts,id,tag);
    for(const a of info.assets){
      assert.equal(a.state,'uploaded');
      jobs.push([dir,id,tag,{name:a.name,size:a.size,sha256:a.digest.replace(/^sha256:/,'')}]);
    }
    if(channel)jobs.push([dir,id,'updater-channels',channel]);
  }
}
if(o.menu){
  const snapshot=await read('adapters/sigstore/testdata/menu-0.2.0/github.json');
  assert.equal(snapshot.tag_name,'v0.2.0');
  for(const a of snapshot.assets){
    assert.equal(a.state,'uploaded');
    jobs.push([o.menu,'deziromenu',snapshot.tag_name,{name:a.name,size:a.size,sha256:a.digest.replace(/^sha256:/,'')}]);
  }
}
if(o.native){
  const set=await read('sdk/testdata/native/set.json');
  for(const {policy:{id},version,targets} of set.products){
    assert(['dezirotransito','deziroslides'].includes(id));
    assert(/^v[0-9.]+$/.test(version));
    for(const t of targets){
      jobs.push([o.native,id,version,t.asset]);
      if(!t.packages)continue;
      assert(/^linux-(amd64|arm64)$/.test(t.platform));
      const manifest=await read(join('sdk/testdata/native',id,version,'update-'+t.platform+'.json'));
      for(const [kind,name] of Object.entries(t.packages)){
        const {size,sha256}=manifest.linuxPackages[kind];
        jobs.push([o.native,id,version,{name,size,sha256}]);
      }
    }
  }
}
const check=async (file,a)=>{
  const info=await lstat(file);
  assert(info.isFile()&&info.size===a.size,'Unexpected file or size for '+a.name);
  const h=createHash('sha256');
  for await (const chunk of createReadStream(file))h.update(chunk);
  assert.equal(h.digest('hex'),a.sha256,'SHA-256 mismatch for '+a.name);
};
let fetched=0,total=0;
for(const [dest,id,version,a,assetID] of jobs){
  assert(['dezirotransito','deziroslides','dezirocanvas','deziromenu','dezirclip','dezirobroso'].includes(id));
  const history=id==='dezirclip'&&version==='updater-channels'&&/^stable-previous-\d+-[a-f0-9]{64}\.json$/.test(a.name);
  const preview=id==='dezirclip'&&releases.some(p=>p.tag===version)&&Number.isSafeInteger(assetID)&&assetID>0;
  assert((history||preview||[945513511,945895838,945900367].includes(assetID)||/^v[0-9.]+$/.test(version))&&/^[A-Za-z0-9][A-Za-z0-9._+-]*$/.test(a.name));
  assert(/^[a-f0-9]{64}$/.test(a.sha256)&&Number.isSafeInteger(a.size)&&a.size>0);
  if(preview)assert(a.size<100*1024*1024);
  total+=a.size;
  const dir=resolve(dest);
  const file=join(dir,a.name);
  try{await check(file,a);continue;}catch(e){if(e.code!=='ENOENT'||o['verify-only'])throw e;}
  await mkdir(dir,{recursive:true});
  assert((await lstat(dir)).isDirectory());
  const scratch=await mkdtemp(join(dir,'.dz-download-'));
  try{
    console.error('Fetching '+id+' '+version+' '+a.name);
    const args=assetID?['api','repos/qiyuanhuakai/'+id+'/releases/assets/'+assetID,'-H','Accept: application/octet-stream']:
      ['release','download',version,'-R','qiyuanhuakai/'+id,'-p',a.name,'--dir',scratch];
    const result=spawnSync('gh',args,
      {windowsHide:true,stdio:assetID?['ignore','pipe','ignore']:'ignore',maxBuffer:preview?Math.max(1<<20,a.size+1):1<<20,timeout:300000});
    if(result.error||result.status!==0)throw new Error('GitHub CLI download failed for '+a.name);
    const staged=join(scratch,a.name);
    if(assetID)await writeFile(staged,result.stdout,{flag:'wx'});
    await check(staged,a);
    await copyFile(staged,file,constants.COPYFILE_EXCL);
    await check(file,a);
    fetched++;
  }finally{await rm(scratch,{recursive:true,force:true});}
}
console.log(JSON.stringify({matched:jobs.length,bytes:total,downloaded:fetched}));
