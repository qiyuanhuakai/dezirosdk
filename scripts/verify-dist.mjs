// Verify a local development delivery against its source allowlist and both
// sets of checksums. Only --smoke runs the matching local programs.
import assert from 'node:assert/strict';
import {spawnSync} from 'node:child_process';
import {createHash} from 'node:crypto';
import {cp,lstat,mkdir,mkdtemp,readdir,readFile,rm,writeFile} from 'node:fs/promises';
import {dirname,join,resolve} from 'node:path';
import {fileURLToPath,pathToFileURL} from 'node:url';
import {parseArgs} from 'node:util';
import {checkLifecycleFiles} from './check-lifecycle.mjs';

const {values:o}=parseArgs({options:{smoke:{type:'boolean'},'source-only':{type:'boolean'},rebuild:{type:'boolean'}}});
const root=dirname(dirname(fileURLToPath(import.meta.url))),dist=join(root,'dist'),build=join(root,'build');
const version='0.2.0-dev.2',name='Deziro-Native-Kit-'+version;
const src=name+'.zip',patch='Deziro-Pages-'+version+'.patch';
const sums='KIT-SHA256SUMS.txt',linux='dz-linux-amd64';
const programs=['dz','dzfeed','dzproof','DeziroStarter','DeziroWorkbench'];
const notices=['THIRD-PARTY-NOTICES.txt','THIRD-PARTY-MODULES.json'];
const host=process.platform==='win32'?'windows':process.platform;
const platforms=['windows','linux'].map(os=>{
  const suffix=os==='windows'?'.exe':'',label=os+'-amd64';
  return {os,suffix,label,zip:name+'-'+label+'.zip',folder:label+'/',binaries:programs.map(p=>p+suffix)};
});
const outerList=o['source-only']?'SOURCE-SHA256SUMS.txt':'SHA256SUMS.txt';
const env={...process.env};
for(const key of Object.keys(env))if(/^DZ_/i.test(key))delete env[key];
for(const k of ['GH_TOKEN','GITHUB_TOKEN','DZ_BIN','DZ_KIT','GOWORK','MYGO_GENERATE','GOOS','GOARCH','DZ_TEST_HIDDEN_WINDOW','NODE_OPTIONS'])delete env[k];
if(o.smoke)assert(!o['source-only']&&platforms.some(p=>p.os===host)&&process.arch==='x64','--smoke requires a full local Windows or Linux x64 build on the matching host');
const run=(cwd,cmd,args,status=0)=>{
  const r=spawnSync(cmd,args,{cwd,env,encoding:'utf8',windowsHide:true,maxBuffer:8<<20,timeout:900000});
  if(r.error)throw r.error;
  assert.equal(r.status,status,cmd+' '+args[0]+' failed: '+(r.stderr||r.stdout).slice(-1200));
  return r.stdout.trim();
};
const file=async path=>{
  const s=await lstat(path);
  assert(s.isFile()&&s.size<=(256<<20),path);
  return readFile(path);
};
const hash=b=>createHash('sha256').update(b).digest('hex');
const index=async(path,allowed)=>{
  const items=new Map();
  for(const line of (await file(path)).toString('utf8').trimEnd().split('\n')){
    const m=line.match(/^([a-f0-9]{64})  ([a-zA-Z0-9._+/-]+)$/);
    assert(m&&!items.has(m[2])&&!m[2].startsWith('/')&&!m[2].split('/').some(k=>!k||k==='.'||k==='..'),'Invalid checksum line');
    items.set(m[2],m[1]);
  }
  assert.deepEqual([...items.keys()].sort(),[...allowed].sort(),'Unexpected file set in '+path);
  for(const [name,want] of items)assert.equal(hash(await file(join(dirname(path),name))),want,name+' hash');
  return items;
};
const output={schema:1,version,scope:'development_artifacts',productionReady:false,archives:[],windowsSmoke:false,linuxSmoke:false,sourceChecks:false};
const targets=o['source-only']?[src,patch]:[src,patch,linux,...platforms.flatMap(p=>[p.zip,...[...p.binaries,...notices].map(n=>p.folder+n)])];
const outer=await index(join(dist,outerList),targets);
if(!o['source-only'])assert.equal(outer.get('linux-amd64/dz'),outer.get(linux));
output.deliveryFiles=outer.size;
const list=(await file(join(root,'scripts/kit-files.txt'))).toString('utf8').trimEnd().split('\n');
assert(list.includes('scripts/kit-files.txt'));
const expected=new Map();
for(const rel of list){
  assert(/^[a-zA-Z0-9._+/-]+$/.test(rel)&&!rel.split('/').includes('..')&&!rel.startsWith('/')&&!expected.has(rel));
  expected.set(rel,hash(await file(join(root,rel))));
}
expected.set('site/'+patch,outer.get(patch));
await mkdir(build,{recursive:true});
const tmp=await mkdtemp(join(build,'kit check '));
try{
  const unpack=async(zip,platform)=>{
    const dir=join(tmp,(platform?.os??'source')+' kit');
    run(root,'go',['run','scripts/pack.go','--unpack',join(dist,zip),dir]);
    const names=new Map(expected);
    if(platform){
      const {binaries,folder,os}=platform;
      for(const p of binaries){
        names.set('bin/'+p,outer.get(folder+p));
        const path=join(dir,'bin',p);
        if(process.platform!=='win32')assert.equal((await lstat(path)).mode&0o777,0o700);
        const details=run(dir,'go',['version','-m',path]);
        assert(details.includes('GOOS='+os)&&details.includes('GOARCH=amd64')&&details.includes('CGO_ENABLED=0'));
      }
      for(const p of notices)names.set(p,outer.get(folder+p));
      const catalog=JSON.parse(await file(join(dir,'THIRD-PARTY-MODULES.json')));
      assert.deepEqual(Object.keys(catalog.binaries).sort(),[...binaries].sort());
      for(const mod of Object.values(catalog.binaries).flat())assert(catalog.notices[mod]);
    }
    const inside=await index(join(dir,sums),names.keys());
    assert.deepEqual(inside,names,'Archived inputs diverge from this checkout');
    const entries=await readdir(dir,{recursive:true,withFileTypes:true});
    assert.equal(entries.filter(e=>e.isFile()).length,names.size+1);
    output.archives.push({zip,sha256:outer.get(zip),entries:names.size+1});
    return dir;
  };
  const source=await unpack(src);
  if(!o['source-only']){
    let kit,suffix;
    for(const platform of platforms){
      const dir=await unpack(platform.zip,platform);
      if(platform.os===host){kit=dir;suffix=platform.suffix;}
    }
    if(o.smoke){
      const exe=program=>join(kit,'bin',program+suffix);
      const invoke=(args,status=0)=>JSON.parse(run(kit,exe('dz'),args,status));
      assert.equal(run(kit,exe('dz'),['version']),'dz '+version);
      const hosts=join(tmp,'重启 test');
      const history=await checkLifecycleFiles(invoke(['lifecycle','--out',hosts]),hosts);
      output.lifecycleCases=history.cases.length;
      const replay=join(tmp,'offline replay');
      const demo=invoke(['demo','--out',replay]);
      assert(demo.temporaryFilesRemoved&&demo.rollback==='CATALOG_ROLLBACK'&&demo.tamperedArchive==='DIGEST_MISMATCH');
      const rehearse=(bundle,expect,status=0)=>invoke(['rehearse','--root',join(replay,'root.json'),'--policy',join(replay,'policy.json'),
        '--artifacts',join(replay,'samples'),'--store',join(tmp,'local site'),'--text-demo','--bundle',join(replay,bundle),'--expect',expect],status);
      const first=rehearse('first','empty');
      assert(first.changed&&first.code==='OK'&&!first.productionReady);
      assert.equal(rehearse('second','empty',1).code,'CATALOG_CONFLICT');
      const second=rehearse('second',first.revision);
      assert(second.changed&&second.assetsMatched===2&&second.revision!==first.revision);
      assert.equal(rehearse('first',second.revision,1).code,'CATALOG_ROLLBACK');
      assert.equal(rehearse('second',second.revision).status,'no_change');
      assert.equal(invoke(['verify','--workspace','site/testdata/pending','--profile','release'],2).code,'NO_TARGET');
      assert.equal(invoke(['native','--plan','sdk/testdata/native/set.json']).evidence.length,15);
      assert.equal(invoke(['hosts','--plan','sdk/testdata/hosts/set.json']).evidence.length,25);
      assert.equal(invoke(['clip','--tag','v0.4.0','--current','v0.3.3','--target','windows-amd64-setup','--variant','tauri'],2).code,'MANUAL_MIGRATION');
      assert.equal(invoke(['clip','--tag','v0.4.0','--current','v0.3.2','--target','windows-amd64-setup','--variant','mygo'],2).code,'BRIDGE_REQUIRED');
      const bridge=invoke(['clip','--tag','v0.3.3','--bridge','sdk/testdata/clip-v0.3.3'],2);
      assert.equal(bridge.code,'PROOF_MISSING');
      assert.equal(bridge.releaseFiles,53);
      assert.equal(bridge.nativeEntriesMatched,6);
      assert.equal(bridge.minisignVerified,0);
      const cutover=invoke(['clip','--tag','v0.3.3','--cutover','sdk/testdata/clip-v0.3.3'],2);
      assert(cutover.legacyStablePinned&&cutover.channelValidated&&!cutover.productionReady);
      assert.equal(cutover.code,'PROOF_MISSING');
      assert.equal(cutover.nativeStableSHA256,bridge.nativeChannelSHA256);
      assert.equal(cutover.historicalChannelSHA256,bridge.historicalChannelSHA256);
      assert.equal(cutover.legacyPreviewSHA256,hash(await file(join(kit,'sdk/testdata/clip-v0.3.3/preview.json'))));
      assert.equal(cutover.evidence.length,6);
      assert.equal(cutover.minisignVerified,0);
      assert.equal(invoke(['clip','--tag','v0.4.0','--cutover','sdk/testdata/clip-v0.3.3'],2).failed,'github.json');
      const missing=join(tmp,'missing projection');
      const denied=invoke(['clip','--tag','v0.3.3','--cutover','sdk/testdata/clip-v0.3.3',
        '--stage-native',missing,'--artifacts','sdk/testdata/clip-v0.3.3'],2);
      assert.equal(denied.scope,'native_local_staging');
      assert.equal(denied.code,'PROOF_MISSING');
      assert.equal(denied.preparedFiles,undefined);
      await assert.rejects(lstat(missing),{code:'ENOENT'});
      output.clipCutover=true;
      const fileName='DezirClip-v0.3.3-windows-x64-MyGo-setup.exe';
      const testPath=join(tmp,fileName);
      const checkFile=['clip','--tag','v0.3.3','--target','windows-amd64-setup','--file',testPath];
      const absent=invoke(checkFile,2);
      assert.equal(absent.code,'PROOF_MISSING');
      assert.equal(absent.expected.name,fileName);
      assert.equal(absent.planSHA256,bridge.planSHA256);
      await writeFile(testPath,'inert, deliberately incomplete',{flag:'wx'});
      const invalid=invoke(checkFile,1);
      assert.equal(invalid.code,'SIZE_MISMATCH');
      assert.equal(invalid.minisignVerified,false);
      assert.equal(invalid.verified,undefined);
      output.clipFile=true;
      run(kit,exe('dzfeed'),['-h']);
      const proof=JSON.parse(run(kit,exe('dzproof'),['--evidence','adapters/sigstore/testdata/menu-0.2.0','--tag','v0.2.0',
        '--revision','e236e51394d55cd21008019a2e41eca96e3379ba']));
      assert.equal(proof.signedSubjects,9);
      for(const [name,preset] of [['DeziroStarter','desktop'],['DeziroWorkbench','workbench']]){
        const d=JSON.parse(run(kit,exe(name),['-diagnostics']));
        assert(d.version===version&&d.preset===preset&&!d.keyConfigured);
        const png=join(tmp,name+'.png');
        run(kit,exe(name),['-dark','-width','540','-height','448',...(preset==='workbench'?['-tools']:['-updates']),'-snapshot',png]);
        const b=await file(png);
        assert(b.readUInt32BE(16)===540&&b.readUInt32BE(20)===448);
        if(preset==='desktop'){
          const lab=join(tmp,'offline exercise.png');
          run(kit,exe(name),['-tools','-dark','-width','540','-height','448','-snapshot',lab]);
          assert.notEqual(hash(await file(lab)),hash(b),'Missing offline demo tab');
          const guide=join(tmp,'migration guide.png');
          run(kit,exe(name),['-clip','-lang','en','-dark','-width','540','-height','448','-snapshot',guide]);
          const shot=await file(guide);
          assert.equal(shot.readUInt32BE(16),540);
          assert.equal(shot.readUInt32BE(20),448);
          assert.notEqual(hash(shot),hash(await file(lab)),'Missing DezirClip tab');
          output.migrationGuide=true;
        }
      }
      // Reproduce a new contributor's checkout. A local go.work is ignored
      // by Git, so the copy must build using just the documented repair.
      const fresh=join(tmp,'fresh checkout');
      await mkdir(fresh);
      for(const preset of ['minimal','workbench']){
        const original=join(tmp,'sample '+preset),copy=join(fresh,preset);
        const external=invoke(['new','my-notes','--name','My Notes','--owner','example-team','--preset',preset,'--dest',original]);
        assert.equal(external.project.installId,'io.github.example-team.my-notes');
        assert.equal(external.project.policy,'disabled');
        await cp(original,copy,{recursive:true,force:false,errorOnExist:true,filter:f=>!/[\\/]go\.work(?:\.sum)?$/.test(f)});
        const guide=(await file(join(copy,'README.md'))).toString('utf8');
        assert(guide.includes('[MITNC-1.0](LICENSE-Deziro-Native-Kit.txt)'));
        assert.deepEqual(await file(join(copy,'LICENSE-Deziro-Native-Kit.txt')),await file(join(kit,'LICENSE')));
        assert(!guide.includes(tmp)&&guide.includes('github.com/example-team/my-notes'));
        await assert.rejects(lstat(join(copy,'go.work')),{code:'ENOENT'});
        if(preset==='workbench'){
          await cp(join(kit,'sdk'),join(fresh,'deziro-kit','sdk'),{recursive:true,force:false,errorOnExist:true});
          const replace='-replace=github.com/qiyuanhuakai/dezirosdk/sdk=../deziro-kit/sdk';
          assert(guide.includes('go work init .\ngo work edit "'+replace+'"'));
          run(copy,'go',['work','init','.']);
          run(copy,'go',['work','edit',replace]);
        }else{
          assert(!guide.includes('go work'));
          assert(!(await file(join(copy,'go.mod'))).toString('utf8').includes('dezirosdk/sdk'));
        }
        run(copy,'go',['test','-count=1','./...']);
        run(copy,'go',['vet','./...']);
        assert.equal(run(copy,'go',['run','.','-version']),'My Notes 0.1.0');
      }
      output.freshTemplates=['minimal','workbench'];
      const project=join(tmp,'新项目 with spaces');
      const plan=invoke(['new','deziro-sample','--name','本地验收','--preset','workbench','--with','hybrid,cli','--dest',project]);
      assert.equal(plan.dependencyMode,'workspace');
      run(project,'go',['test','-count=1','./...']);
      const out=join(tmp,'portable package');
      const built=invoke(['pack','--project',project,'--target',host+'-amd64-portable','--out',out]);
      assert.equal(built.archives.length,1);
      assert(!built.productionReady&&!built.auditMatrix);
      const asset=built.archives[0].asset;
      const bytes=await file(join(out,asset.name));
      assert.equal(hash(bytes),asset.sha256);
      // Use the packaged binary with a real anonymous pipe. The child's
      // only task is to measure the locally built, unsigned sample.
      const req={schema:1,nonce:hash(Buffer.from('test nonce')),subject:hash(Buffer.from('local smoke test')),
        until:Date.now()+90000,size:bytes.length,sha256:asset.sha256};
      const header=Buffer.from(JSON.stringify(req)),prefix=Buffer.alloc(4);
      prefix.writeUInt32BE(header.length);
      const input=Buffer.concat([prefix,header,bytes]);
      const relay=join(tmp,'test pipe'+suffix);
      run(kit,'go',['build','-trimpath','-buildvcs=false','-o',relay,'scripts/testdata/pipe.go']);
      const readPipe=()=>spawnSync(relay,[exe('dz')],{cwd:kit,env,windowsHide:true,
        encoding:'utf8',input,maxBuffer:2048,timeout:90000});
      const ack=readPipe();
      assert.ifError(ack.error);
      assert.equal(ack.status,0);
      assert.deepEqual(JSON.parse(ack.stdout),{schema:1,nonce:req.nonce,subject:req.subject,bytes:req.size,sha256:req.sha256});
      input[input.length-1]^=1;
      const bad=readPipe();
      assert.ifError(bad.error);
      assert.equal(bad.status,1);
      assert.equal(bad.stdout,'');
      output.pipeCheck=true;
      output.packAndRehearse=true;
      output[host+'Smoke']=true;
    }
  }
  if(o.rebuild){
    run(source,process.execPath,['scripts/evidence.mjs','--check']);
    run(source,process.execPath,['scripts/platforms.mjs','--check']);
    const {sdkInputs,transitoFixture}=await import(pathToFileURL(join(source,'scripts/pilot-files.mjs')).href);
    output.pilotInputs=await sdkInputs();
    output.transitoManifests=[];
    for(const platform of ['windows-amd64','windows-arm64','linux-amd64','linux-arm64']){
      const work=join(tmp,'manifest '+platform);
      await mkdir(work);
      const {dir,manifest}=await transitoFixture(work,platform);
      const path=join(dir,manifest.name),bytes=await file(path);
      assert.equal(hash(bytes),manifest.sha256);
      bytes[0]^=1;
      await writeFile(path,bytes);
      await assert.rejects(transitoFixture(work,platform,dir),/Expected original Transito/);
      output.transitoManifests.push(platform);
    }
    run(source,process.execPath,['verify.mjs']);
    const report=JSON.parse(await file(join(source,'build/verification.json')));
    assert.equal(report.status,'pass');
    output.sourceChecks=true;
  }
  const data=JSON.stringify(output,null,2)+'\n';
  await writeFile(resolve(build,'dist-verification.json'),data);
  console.log(data.trimEnd());
}finally{
  await rm(tmp,{recursive:true,force:true,maxRetries:8,retryDelay:160});
}
