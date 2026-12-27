// Replay the two released desktop request paths through the pinned Rust
// evaluator. Read git objects only. Never run vendor programs, host services,
// working-tree code, installers, or network clients from a product checkout.
import assert from 'node:assert/strict';
import {spawnSync} from 'node:child_process';
import {createHash} from 'node:crypto';
import {copyFile,mkdir,mkdtemp,readFile,rm,writeFile} from 'node:fs/promises';
import {tmpdir} from 'node:os';
import {join,resolve,dirname} from 'node:path';
import {fileURLToPath} from 'node:url';
import {parseArgs} from 'node:util';

const {values:{repo}}=parseArgs({options:{repo:{type:'string'}}});
if(!repo)throw new Error('Usage: node scripts/replay-clip-host.mjs --repo <local dezirclip git repository>');
const scripts=dirname(fileURLToPath(import.meta.url));
const harness=join(scripts,'clip-host');
const frozen=join(scripts,'../sdk/testdata/clip-v0.3.3');
const versions=[
  {tag:'v0.3.2',revision:'b17868f2869b016756ce00b41ae3633ac3b10c46',
    desktop:'9181cead765fb9b3a1c564e4b10937cc417ccc0b768814078d534455e25a6b83',
    lock:'553fe6b725ee1723caa29fefa15efc49ddbdbc7864388981fa3ce66c91052d9c'},
  {tag:'v0.3.3',revision:'522da9db643d618a04cc9f2bb061d81eed27aae6',
    desktop:'baa5f308103f6ee11ad4310d8ace5976fead6243b8d805e43e220a2a12c2936e',
    lock:'f3b63564502858b2058342f81aa9659015922a5b9c9c9f8af619c88a973b5ba4'}
];
const policy='263e3fad04a9a64a857e989b003a97711d676cddd57b934ffa1e93796514a932';
const encoder='76f96220ba89966461ba131687953e2d32906f9007cc4bc7519d21e76d119e73';
const hash=d=>createHash('sha256').update(d).digest('hex');
const env={...process.env};
for(const key of Object.keys(env)){
  if(/^(?:GIT_|GH_|GITHUB_|GO(?:FLAGS|WORK|ARCH|OS)|RUST(?:C|FLAGS)|CARGO_(?!HOME$)|NODE_|KIT_TEST_|DZ_|DZC_)|_TOKEN$/i.test(key))delete env[key];
}
Object.assign(env,{GIT_TERMINAL_PROMPT:'0',GIT_NO_LAZY_FETCH:'1',GIT_NO_REPLACE_OBJECTS:'1',GOWORK:'off',GOPROXY:'off',
  GOENV:'off',GOTOOLCHAIN:'local',CARGO_NET_OFFLINE:'true',CARGO_TERM_COLOR:'never'});
const temp=await mkdtemp(join(tmpdir(),'Deziro Clip policy '));
function run(cwd,tool,args,extra={}){
  const r=spawnSync(tool,args,{cwd,env:{...env,...extra},encoding:'utf8',windowsHide:true,maxBuffer:4<<20,timeout:240000});
  if(r.error)throw r.error;
  assert.equal(r.status,0,tool+' '+args[0]+' failed\n'+[r.stderr,r.stdout].join('\n').slice(-2400));
  return r.stdout;
}
const git=(...args)=>run(temp,'git',['-C',resolve(repo),...args]);
const blob=(v,name,digest)=>{
  const data=git('cat-file','blob',v.revision+':'+name);
  assert.equal(hash(data),digest,'unexpected bytes for '+name+' at '+v.tag);
  return data;
};
const cargo=(...args)=>run(temp,'cargo',args);
const deps=lock=>lock.split('[[package]]').slice(1).map(block=>{
  const str=name=>block.match(new RegExp('^'+name+' = "([^"]+)"','m'))?.[1];
  return [str('name'),str('version'),str('source'),str('checksum')];
});
try{
  const plan=JSON.parse(await readFile(join(frozen,'plan.json'),'utf8'));
  assert.equal(plan.revision,versions[1].revision);
  const channels={};
  for(const {name,digest} of plan.channels){
    assert(['stable.json','native-stable.json'].includes(name));
    const bytes=await readFile(join(frozen,name));
    assert.equal('sha256:'+hash(bytes),digest);
    channels[name]=bytes;
  }
  assert.equal(Object.keys(channels).length,2);
  const legacy=await readFile(join(frozen,'preview.json'));
  assert.equal(hash(legacy),'c88204701cdb8ed6a58511498e8ffaa6623e289a74b862697225bb357a36de2a');
  assert.equal(JSON.parse(legacy).version,'0.3.0-rc.4');
  channels['preview.json']=legacy;
  const snapshots=versions.map(v=>{
    assert.equal(git('rev-parse','--verify','refs/tags/'+v.tag+'^{commit}').trim(),v.revision);
    return {...v,
      updater:blob(v,'frontends/dzc-surface/cmd/dzc-desktop/updater.go',v.desktop),
      parser:blob(v,'crates/dzc-host/src/update.rs',policy),
      wire:blob(v,'clients/go/client/package_tools.go',encoder),
      manifest:blob(v,'Cargo.lock',v.lock)};
  });
  await mkdir(join(temp,'src'));
  await writeFile(join(temp,'src/lib.rs'),snapshots[1].parser);
  await copyFile(join(harness,'main.rs'),join(temp,'src/main.rs'));
  await writeFile(join(temp,'Cargo.toml'),`[package]
name = "clip_policy"
version = "0.0.0"
edition = "2024"
publish = false

[dependencies]
base64 = "=0.22.1"
semver = "=1.0.28"
serde = { version = "=1.0.228", features = ["derive"] }
serde_json = "=1.0.150"
urlencoding = "=2.1.3"
`);
  // Reduce a copy of the release lockfile without executing build steps.
  // All retained source/version/checksum tuples must be present in both tags.
  await writeFile(join(temp,'Cargo.lock'),snapshots[1].manifest);
  cargo('tree','--offline','--quiet','--prefix','none');
  const retained=deps(await readFile(join(temp,'Cargo.lock'),'utf8')).filter(([name])=>name!=='clip_policy');
  assert(retained.length>=5);
  for(const r of snapshots){
    const approved=deps(r.manifest);
    for(const tuple of retained){
      assert.match(tuple[3],/^[a-f0-9]{64}$/);
      assert(approved.some(want=>JSON.stringify(want)===JSON.stringify(tuple)),'dependency drift for '+tuple[0]);
    }
  }
  const tests=cargo('test','--frozen','--quiet','--lib');
  assert.match(tests,/test result: ok\. 11 passed; 0 failed; 0 ignored/);
  cargo('build','--frozen','--quiet','--bin','clip_policy');
  const bin=join(temp,'target','debug','clip_policy'+(process.platform==='win32'?'.exe':''));
  const results=[];
  for(const source of snapshots){
    const dir=join(temp,source.tag);
    await mkdir(join(dir,'clients/go/client'),{recursive:true});
    await writeFile(join(dir,'go.mod'),'module github.com/qiyuanhuakai/dezirclip\n\ngo 1.25.0\n');
    await writeFile(join(dir,'updater.go'),source.updater);
    await writeFile(join(dir,'clients/go/client/package_tools.go'),source.wire);
    await copyFile(join(harness,'command.go.tmpl'),join(dir,'clients/go/client/adapter.go'));
    await copyFile(join(harness,'replay_test.go.tmpl'),join(dir,'replay_test.go'));
    for(const [name,data] of Object.entries(channels))await writeFile(join(dir,name),data);
    run(dir,'go',['test','-count=1','-mod=readonly','-timeout','90s','.'],{KIT_TEST_POLICY:bin,KIT_TEST_TAG:source.tag});
    const result=JSON.parse(await readFile(join(dir,'report.json'),'utf8'));
    assert.equal(result.tag,source.tag);
    assert.equal(result.targets.length,6);
    results.push({...result,revision:source.revision,updaterSHA256:source.desktop});
  }
  console.log(JSON.stringify({schema:1,scope:'pinned_source_offline_index_evaluation',productionReady:false,installAttempted:false,
    source:{policySHA256:policy,goClientSHA256:encoder,upstreamTests:11,lockedDependencies:retained.length},
    http:'simulated',platforms:'parameters_only',future:'synthetic_metadata_only',builds:results},null,2));
}finally{
  await rm(temp,{force:true,recursive:true,maxRetries:5,retryDelay:150});
}
