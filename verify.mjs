// Native Kit acceptance runner. All signing material lives in an isolated temp dir.
import assert from 'node:assert/strict';
import {spawnSync} from 'node:child_process';
import {copyFile,lstat,mkdir,mkdtemp,readFile,rm,stat,writeFile,rename} from 'node:fs/promises';
import {tmpdir} from 'node:os';
import {dirname,join,resolve} from 'node:path';
import {fileURLToPath} from 'node:url';
import {parseArgs} from 'node:util';
import {replay} from './scripts/replay-0.1.mjs';
import {checkClip,checkFinal,checkCutover,checkPublicClip} from './scripts/check-clip.mjs';
import {checkPreviews} from './scripts/check-previews.mjs';
import {checkPack} from './scripts/check-pack.mjs';
import {checkLifecycleFiles} from './scripts/check-lifecycle.mjs';

const root = dirname(fileURLToPath(import.meta.url));
const {values: flags} = parseArgs({options:{
  baseline:{type:'string'},canvas:{type:'string'},native:{type:'string'},menu:{type:'string'},hosts:{type:'string'},website:{type:'string'},race:{type:'boolean'},cross:{type:'boolean'},
  full:{type:'boolean'},report:{type:'string'},clip:{type:'string'},'clip-final':{type:'string'},'all-presets':{type:'boolean'},'windows-window':{type:'boolean'},'linux-window':{type:'boolean'},
  'canvas-source':{type:'string'},'clip-source':{type:'string'},'public-range':{type:'boolean'},'public-clip':{type:'boolean'},
  'clip-previews':{type:'string'}
}});
if(flags['canvas-source']&&!flags.canvas)throw new Error('--canvas-source also requires --canvas to remeasure the public binaries');
if(flags['public-clip']&&!flags['clip-final'])throw new Error('--public-clip requires --clip-final DIR to compare the captured indexes to signed packages');
const build = join(root,'build'), sdk = join(root,'sdk'), starter = join(root,'starter');
const sigstore = join(root,'adapters','sigstore');
const exe = name => join(build,name+(process.platform==='win32'?'.exe':''));
const dz=exe('dz'),feed=exe('dzfeed'),site=join(root,'site/scripts/prepare-updates.mjs');
const dest = resolve(flags.report ?? join(build,'verification.json'));
if(!/\.json$/i.test(dest))throw new Error('--report requires a JSON file path');
const summary = dest.replace(/\.json$/i,'.md');
for(const path of [dest,summary]){
  const info=await lstat(path).catch(e=>{if(e.code!=='ENOENT')throw e;});
  if(!info)continue;
  assert(info.isFile()&&info.size<4<<20,'Invalid existing verification report');
  const b=await readFile(path,'utf8');
  const ours=()=>{
    if(path===summary)return b.startsWith('# Deziro Native Kit 验收记录\n');
    try{const r=JSON.parse(b);return r.schema===1&&r.profile==='ci'&&r.productionReady===false&&r.startedAt&&Array.isArray(r.steps);}
    catch{return false;}
  };
  if(!ours())throw new Error('Refusing to overwrite a non-verification file: '+path);
}
const work = await mkdtemp(join(tmpdir(),'deziro acceptance '));
const report = {schema:1,profile:'ci',status:'running',steps:[],productionReady:false,
  startedAt:new Date().toISOString(),host:process.platform+'/'+process.arch,
  evidence:{baseline:!!flags.baseline,canvas:!!flags.canvas,nativeFiles:!!flags.native,menuFiles:!!flags.menu,hostFiles:!!flags.hosts,sitePatch:!!flags.website,
    clipFiles:!!flags.clip,clipFinalFiles:!!flags['clip-final'],clipPreviewFiles:!!flags['clip-previews'],clipPublic:!!flags['public-clip'],
    clipSource:!!flags['clip-source'],canvasRebuild:!!flags['canvas-source'],platform:'headless',http:'simulated',moduleProxy:'local',platformInstall:'pending'},
  pending:['production-trust','host-integration','real-platform-upgrade','external-mirrors']};
const env = {...process.env, DZ_BIN:dz, DZ_SITE_SCRIPT:site, DZ_KIT:root};
for(const key of ['GITHUB_TOKEN','GH_TOKEN','GOWORK','DZ_TEST_HIDDEN_WINDOW','MYGO_GENERATE'])delete env[key];
// One-off snapshot generation and cache subprocess probes never belong to a
// normal run. Ignore inherited names case-insensitively on Windows, too.
for(const key of Object.keys(env))if(/^(?:GIT_|DZ_TEST_|DZ_KIT_CACHE_TEST_CHILD$)/i.test(key))delete env[key];
const run = (cwd,tool,args,expected=0,extra={}) => {
  const result=spawnSync(tool,args,{cwd,encoding:'utf8',windowsHide:true,maxBuffer:12<<20,env:{...env,...extra}});
  if (result.error) throw result.error;
  if (result.status!==expected) {
    const message = [result.stdout,result.stderr].filter(Boolean).join('\n').slice(-3500);
    throw new Error(tool+' '+args[0]+' exited '+result.status+' (expected '+expected+')\n'+message);
  }
  return result.stdout.trim();
};
const go = (cwd,...args) => run(cwd,'go',args);
async function step(name,task) {
  const start=Date.now(), item={name,status:'running'};
  report.steps.push(item);
  console.log('→ '+name);
  try {
    const result=await task();
    if (result!==undefined) item.result=result;
    item.status='pass';
  } catch(err) {item.status='fail';throw err;}
  finally {item.ms=Date.now()-start;}
}
const missing = path => stat(path).then(()=>false,e=>{if(e.code==='ENOENT')return true;throw e;});
try {
  await mkdir(build,{recursive:true});
  report.go=go(sdk,'version');
  report.node=process.version;
  await step('Local documentation links and previews',()=>JSON.parse(run(root,process.execPath,['scripts/check-docs.mjs'])));
  if (flags.baseline) await step('Reproduce 0.1.0 R01–R09',()=>replay(flags.baseline));
  await step('Build dz and dzfeed',async()=>{
    go(sdk,'build','-trimpath','-buildvcs=false','-o',dz,'./cmd/dz');
    go(sdk,'build','-trimpath','-buildvcs=false','-o',feed,'./cmd/dzfeed');
    const banner=run(root,dz,['version']);
    const project=JSON.parse(await readFile(join(starter,'deziro.project.json'),'utf8'));
    assert.equal(banner,'dz '+project.version,'Starter and dz must ship the same version');
    assert.equal(project.templateVersion,project.version);
    assert.equal(project.sdkVersion,'v'+project.version);
    return banner;
  });
  const suites=[['sdk',sdk],['starter',starter]];
  if(flags.full||flags.menu||flags['all-presets'])suites.push(['Sigstore',sigstore]);
  await step('Check dependencies and prime offline module tests',()=>{
    for(const [,dir] of suites)go(dir,'mod','tidy','-diff');
  });
  for(const [name,dir] of suites){
    await step(name+' tests, vet and module checks',()=>{
      go(dir,'mod','verify');
      go(dir,'vet','./...');
      const args=['test','-count=1','-cover'];
      // Some suites run their own Go toolchains and isolated Git checkouts.
      // Bound concurrent child processes on Windows builders.
      if(process.platform==='win32')args.push('-p=4');
      if(flags.full||flags.race) args.push('-race');
      const log=go(dir,...args,'./...');
      console.log(log);
      return {race:args.includes('-race'),packages:log.split(/\r?\n/).map(l=>l.replace(/\s+/g,' '))};
    });
  }
  if(flags['windows-window']&&process.platform!=='win32')throw new Error('--windows-window requires a Windows host');
  if(flags['linux-window']&&process.platform!=='linux')throw new Error('--linux-window requires a Linux host');
  const probeOS=process.platform==='win32'&&(flags.full||flags['windows-window'])?'windows':flags['linux-window']?'linux':'';
  if(probeOS)await step((probeOS==='windows'?'Windows':'Linux')+' native hidden window, resize, settings and shutdown',async()=>{
    const probe=join(work,'hidden-window'+(probeOS==='windows'?'.exe':''));
    run(starter,'go',['test','-c','-trimpath','-buildvcs=false','-o',probe,'.'],0,{CGO_ENABLED:'0'});
    const probeEnv={...env,DZ_TEST_HIDDEN_WINDOW:'1'};
    if(probeOS==='linux'){
      if(!probeEnv.DISPLAY)throw new Error('--linux-window requires an X11 display, e.g. xvfb-run -a dbus-run-session -- node verify.mjs --linux-window');
      for(const key of ['WAYLAND_DISPLAY','GDK_DEBUG','GDK_DISABLE','GSK_RENDERER'])delete probeEnv[key];
      Object.assign(probeEnv,{MYGO_GPU:'0',GDK_BACKEND:'x11',GIO_USE_VFS:'local',GTK_A11Y:'none'});
    }
    const native=spawnSync(probe,[],{cwd:work,windowsHide:true,encoding:'utf8',timeout:25000,env:probeEnv});
    if(native.error)throw native.error;
    assert.equal(native.status,0,native.stderr);
    assert(!native.stderr.includes('reads a signal outside any binding'),native.stderr);
    const r=JSON.parse(native.stdout);
    assert.deepEqual(r,{platform:probeOS,ready:true,nativeHandle:true,hidden:true,resized:true,
      settingsPersisted:true,closed:true,quit:true});
    await writeFile(join(build,probeOS+'-native.json'),JSON.stringify(r,null,2)+'\n');
    report.evidence.platform='headless+'+probeOS+'-hidden-window';
    return r;
  });
  await step('Offline v2 demo, restart, rollback and same-size corruption',async()=>{
    const dir=join(work,'offline demo'),state=join(work,'durable state');
    const r=JSON.parse(run(root,dz,['demo','--out',dir]));
    assert.equal(r.productionReady,false);
    assert.equal(r.temporaryFilesRemoved,true);
    assert.deepEqual(r.versions,['v1.0.0','v2.0.0']);
    assert.equal(r.rollback,'CATALOG_ROLLBACK');
    assert.equal(r.tamperedArchive,'DIGEST_MISMATCH');
    const read=(name,status=0)=>JSON.parse(run(root,dz,['snapshot','--bundle',join(dir,name),'--state',state,
      '--root',join(dir,'root.json'),'--policy',join(dir,'policy.json'),'--current','0.1.0','--target',r.target],status));
    assert.equal(read('first').decision.subject.version,r.versions[0]);
    assert.equal(read('second').decision.subject.version,r.versions[1]);
    assert.equal(read('first',1).code,r.rollback);
    assert.equal(read('second').history.snapshot.version,2);
    run(root,dz,['demo','--out',dir],3);
    await writeFile(join(build,'demo.json'),JSON.stringify(r,null,2)+'\n');
    return {scope:r.scope,rollback:r.rollback,tamperedArchive:r.tamperedArchive,cleanup:r.temporaryFilesRemoved};
  });
  await step('Service startup, concurrent ownership, interruption and verified rollback',async()=>{
    const dir=join(work,'lifecycle');
    const r=JSON.parse(run(root,dz,['lifecycle','--out',dir]));
    await checkLifecycleFiles(r,dir);
    run(root,dz,['lifecycle','--out',dir],3);
    await checkLifecycleFiles(r,dir);
    await writeFile(join(build,'lifecycle.json'),JSON.stringify(r,null,2)+'\n');
    return r;
  });
  await step('Local repository rehearsal, conditional commits, v1 bridge and replay',async()=>{
    const dir=join(work,'offline demo'),store=join(work,'local staging');
    const commit=(name,expect,status=0)=>JSON.parse(run(root,dz,['rehearse','--bundle',join(dir,name),
      '--store',store,'--root',join(dir,'root.json'),'--policy',join(dir,'policy.json'),
      '--artifacts',join(dir,'samples'),'--text-demo','--expect',expect],status));
    const first=commit('first','empty');
    assert(first.changed&&first.assetsMatched===1&&first.textDemo);
    const conflict=commit('second','empty',1);
    assert.equal(conflict.code,'CATALOG_CONFLICT');
    const second=commit('second',first.revision);
    assert(second.changed&&second.assetsMatched===2&&second.previous===first.revision);
    const retry=commit('second',second.revision);
    assert.equal(retry.code,'CURRENT');
    assert(!retry.changed&&retry.revision===second.revision);
    const rollback=commit('first',second.revision,1);
    assert.equal(rollback.code,'CATALOG_ROLLBACK');
    const head=JSON.parse(await readFile(join(store,'head.json'),'utf8'));
    assert.equal(head.revision,second.revision);
    for(const [label,r] of [['first',first],['second',second]]){
      assert.equal(r.productionReady,false);
      assert.equal(r.metadataObjects,5);
      assert.deepEqual(await readFile(join(store,r.relativeSite,'updates/v1',r.id+'.json')),await readFile(join(dir,label,'catalog.json')));
    }
    const evidence={schema:1,productionReady:false,first,conflict,second,retry,rollback};
    await writeFile(join(build,'rehearsal.json'),JSON.stringify(evidence,null,2)+'\n');
    return {scope:second.scope,bridge:'identical',conflict:conflict.code,retry:retry.code,rollback:rollback.code};
  });
  await step('Registry and six frozen release samples',()=>{
    const pending=join(root,'site/testdata/pending');
    const info=JSON.parse(run(root,dz,['verify','--workspace',pending,'--profile','ci','--report',join(build,'registry.json')]));
    assert.equal(info.products.length,6);
    assert.equal(info.active,0);
    const release=JSON.parse(run(root,dz,['verify','--workspace',pending,'--profile','release','--report',join(build,'release-gate.json')],2));
    assert.equal(release.status,'pending');
    assert.equal(release.code,'NO_TARGET');
    run(pending,process.execPath,[site,'_site','--static-only']);
    run(join(root,'site'),process.execPath,[site,'_site','--static-only'],3);
    return {scope:'inactive_regression_fixture',registered:info.products.length,approved:info.approved,release:release.status,missing:release.missing};
  });
  if(flags.website)await step('Website patch and manual-download replay',()=>{
    const r=JSON.parse(run(root,process.execPath,['scripts/site-bundle.mjs','--source',resolve(flags.website)]));
    assert.equal(r.tested,true);
    return r;
  });
  await step('MyGo, manifest proof and Linux package evidence',()=>{
    const args=['native','--plan','sdk/testdata/native/set.json','--report',join(build, flags.native?'native.json':'native-metadata.json')];
    if(flags.native)args.push('--artifacts',resolve(flags.native));
    const r=JSON.parse(run(root,dz,args));
    assert.equal(r.evidence.length,15);
    const managed=r.evidence.flatMap(e=>e.packages||[]).length;
    if(flags.native){
      assert.equal(managed,6);
      const universal=r.evidence.find(e=>e.platform==='darwin-universal');
      assert.deepEqual(universal.archive.binary.architectures,['amd64','arm64']);
      for(const arch of ['amd64','arm64']){
        const host='darwin-'+arch;
        assert.deepEqual(r.routes.find(x=>x.id==='dezirotransito'&&x.host===host).platforms,[host,'darwin-universal']);
      }
    } else {
      assert.equal(r.routes,undefined);
    }
    return {targets:r.evidence.length,systemPackagesRead:managed,scope:r.scope};
  });
  await step('DezirClip v0.3.2 and simulated Tauri retirement',()=>
    checkClip(root,build,flags.clip,(args,expected)=>run(root,dz,args,expected)));
  await step('DezirClip v0.3.3 final Tauri and Native stable indexes',()=>
    checkFinal(root,build,flags['clip-final'],(args,expected)=>run(root,dz,args,expected)));
  await step('DezirClip cutover from the last Tauri release to Native only',()=>
    checkCutover(root,build,flags['clip-final'],(args,expected)=>run(root,dz,args,expected)));
  await step('Published DezirClip Native previews',()=>
    checkPreviews(root,work,flags['clip-previews'],(args,expected)=>run(root,dz,args,expected)));
  if(flags['public-clip'])await step('Public DezirClip release inventory and active channels',()=>
    checkPublicClip(root,work,flags['clip-final'],(args,expected)=>run(root,dz,args,expected),flags['clip-previews']));
  if(flags['clip-final'])await step('DezirClip migration file check in the desktop guide',()=>{
    const name='TestMigrationRealDownload';
    const log=run(starter,'go',['test','-json','-count=1','-run','^'+name+'$','.'],0,
      {DZ_TEST_CLIP_ARTIFACTS:resolve(flags['clip-final'])});
    const tests=log.split(/\r?\n/).map(line=>JSON.parse(line)).filter(v=>v.Test===name);
    assert(tests.some(v=>v.Action==='pass')&&!tests.some(v=>v.Action==='skip'));
    return {target:'windows-amd64-setup',input:'v0.3.3',picker:'simulated',verified:true};
  });
  if(flags['public-range'])await step('Public HTTPS range readback with DezirClip v0.3.3',async()=>{
    const saved=join(work,'public-range.json');
    run(sdk,'go',['test','-count=1','-run','^TestPublicRangeDownload$','.'],0,
      {DZ_TEST_PUBLIC_RANGE:'dezirclip-v0.3.3',DZ_TEST_RANGE_REPORT:saved});
    const live=JSON.parse(await readFile(saved,'utf8'));
    const [initial,tail]=live.requests.slice(-2);
    assert(live.scope==='single_public_asset_ephemeral_catalog'&&live.minisignVerified&&live.temporaryFilesRemoved);
    assert(!live.installed&&!live.productionReady&&live.offset===1048576);
    assert(initial.status===200&&initial.strongTag&&initial.bytes===live.asset.size);
    assert(tail.status===206&&tail.strongTag&&tail.host===initial.host&&tail.bytes+live.offset===live.asset.size);
    report.evidence.http='simulated+public-https-range';
    return live;
  });
  if(flags['clip-source'])await step('DezirClip Go and Rust source replay at v0.3.2 and v0.3.3',()=>{
    const r=JSON.parse(run(root,process.execPath,['scripts/replay-clip-host.mjs','--repo',resolve(flags['clip-source'])]));
    assert.deepEqual(r.builds.map(b=>[b.tag,b.publishedStatus,b.publishedChecks,b.simulatedChecks,b.rejections]),
      [['v0.3.2','available',12,0,18],['v0.3.3','current',12,18,48]]);
    assert.deepEqual(r.builds.map(b=>b.legacyPreviewChecks),[6,0]);
    assert.deepEqual(r.builds.map(b=>b.previewSeriesChecks),[0,42]);
    assert.deepEqual(r.builds.map(b=>b.missingPlatformsRejected),[0,6]);
    assert(!r.installAttempted&&!r.productionReady);
    return r;
  });
  await step('DezirClip and Broso host evidence',()=>{
    const args=['hosts','--plan','sdk/testdata/hosts/set.json','--report',join(build,flags.hosts?'hosts.json':'hosts-metadata.json')];
    if(flags.hosts)args.push('--artifacts',resolve(flags.hosts));
    const r=JSON.parse(run(root,dz,args));
    assert.equal(r.evidence.length,25);
    assert.equal(r.minisignVerified,flags.hosts?18:0);
    assert.equal(r.channelEntriesVerified,flags.hosts?10:0);
    assert.equal(r.cliBinariesInspected,flags.hosts?4:0);
    assert.equal(r.releaseFilesMatched,flags.hosts?51:0);
    assert.equal(r.evidence.find(e=>e.id==='dezirobroso').verification,flags.hosts?'checksum_and_sha256':'metadata_only');
    return {scope:r.scope,targets:r.evidence.length,files:r.releaseFilesMatched,
      signed:r.minisignVerified,cliBinaries:r.cliBinariesInspected,channelEntries:r.channelEntriesVerified};
  });
  if(suites.some(([,dir])=>dir===sigstore))await step('Menu v0.2.0 Sigstore identity and release set',async()=>{
    const proof=exe('dzproof');
    go(sigstore,'build','-trimpath','-buildvcs=false','-o',proof,'./cmd/dzproof');
    const args=['--evidence',join(sigstore,'testdata/menu-0.2.0'),'--tag','v0.2.0',
      '--revision','e236e51394d55cd21008019a2e41eca96e3379ba'];
    if(flags.menu)args.push('--artifacts',resolve(flags.menu));
    const result=run(root,proof,args);
    const r=JSON.parse(result);
    assert.equal(r.signedSubjects,9);
    assert.equal(r.localFilesMatched,flags.menu?10:0);
    assert.equal(r.assets.length,10);
    await writeFile(join(build,flags.menu?'menu-proof.json':'menu-metadata.json'),result+'\n');
    return {scope:r.scope,signedSubjects:r.signedSubjects,matched:r.localFilesMatched};
  });
  const sample=join(work,'sample'),keyFile=join(work,'temporary.seed');
  let publicKey;
  await step('Signing, renewal, fresh directory, site and release gate',async()=>{
    publicKey=run(work,feed,['-init','-key',keyFile]);
    run(work,feed,['-init','-key',keyFile],1);
    const id='deziroexample';
    const file=join(work,'sample-setup.exe');
    const publish=(tag,out='updates/v1',expected=0)=>run(work,feed,['-key',keyFile,'-id',id,'-tag',tag,'-out',out,'windows-amd64-setup='+file],expected);
    await writeFile(join(work,'update-products.json'),JSON.stringify({schema:1,products:[{
      id,name:'Example',repo:'qiyuanhuakai/'+id,state:'active',policy:'discovery-v1',targets:['windows-amd64-setup']
    }]}));
    await writeFile(join(work,'update-keys.json'),JSON.stringify({[id]:publicKey}));
    await writeFile(file,'test fixture only');
    publish('v0.2.0');
    publish('v0.2.0');
    await writeFile(file,'other simulated bytes');
    publish('v0.2.0','updates/v1',1);
    publish('v0.2.0','empty',1);
    assert(await missing(join(work,'empty')));
    publish('v0.3.0-beta.10');
    const src=join(work,'updates/v1/'+id+'.json');
    const verifySite=(out,options=[],expect=0)=>JSON.parse(run(work,process.execPath,[site,out,...options],expect));
    const blocked=verifySite('_release',[],2);
    run(work,process.execPath,[site,'_static','--static-only'],3);
    assert.equal(blocked.code,'PROOF_MISSING');
    assert(await missing(join(work,'_release')));
    const ok=verifySite('_site',['--profile','ci']);
    assert.equal(ok.approved,1);
    assert.deepEqual(await readFile(join(work,'_site/updates/v1/'+id+'.json')),await readFile(src));
    const records=JSON.parse(await readFile(src,'utf8'));
    records[0].signature=records[1].signature;
    await writeFile(src,JSON.stringify(records));
    assert.equal(verifySite('_bad',['--profile','ci'],1).code,'BAD_SIGNATURE');
    assert(await missing(join(work,'_bad')));
    assert.equal(verifySite('_fallback',['--profile','ci','--previous','_site']).retained,1);
  });
  await step('Generated desktop app, offline selection and compatibility entry point',async()=>{
    const name='示例 $& "Deziro"';
    const create = (id,dest,expected=0) => run(work,process.execPath,[join(root,'new.mjs'),id,name,dest,publicKey],expected);
    create('con',join(work,'bad'),3);
    assert(await missing(join(work,'bad')));
    create('deziroexample',sample);
    create('deziroexample',sample,3);
    assert(await missing(join(sample,'local-sdk')));
    await writeFile(join(sample,'integration_test.go'),`package main
import ("encoding/base64"; "os"; "testing"; "time"; update "github.com/qiyuanhuakai/dezirosdk/sdk")
func TestPublished(t *testing.T) {
  b,err:=os.ReadFile("../_site/updates/v1/deziroexample.json");if err!=nil{t.Fatal(err)}
  key,err:=base64.StdEncoding.DecodeString(product.PublicKey);if err!=nil{t.Fatal(err)}
  for pre,want:=range map[bool]string{false:"v0.2.0",true:"v0.3.0-beta.10"}{
    o,err:=update.Select(b,update.Request{ID:product.ID,Current:product.Version,Target:"windows-amd64-setup",Preview:pre,Key:key},time.Now())
    if err!=nil||o==nil||o.Version()!=want{t.Fatal(o,err)}
  }
}`);
    go(sample,'test','./...');
    assert.equal(go(sample,'run','.','-version'),name+' 0.1.0');
  });
  const crossTargets=[['starter',starter]];
  if (flags.full||flags['all-presets']) {
    await step('Standalone GitHub owner and isolation from Deziro',async()=>{
      const results=[];
      for(const preset of ['minimal','workbench']){
        const dir=join(work,'external '+preset);
        const args=['new','my-notes','--name','My Notes','--owner','Sample-Team','--preset',preset,'--dest',dir];
        const {project:p}=JSON.parse(run(root,dz,args));
        assert.equal(p.module,'github.com/Sample-Team/my-notes');
        assert.equal(p.installId,'io.github.sample-team.my-notes');
        assert.equal(p.policy,'disabled');
        assert(!p.capabilities.includes('updates'));
        assert(await missing(join(dir,'packaging/site-product.json')));
        assert.equal(await missing(join(dir,'go.work')),preset==='minimal');
        const guide=await readFile(join(dir,'README.md'),'utf8');
        assert(guide.includes('[MITNC-1.0](LICENSE-Deziro-Native-Kit.txt)'));
        assert.deepEqual(await readFile(join(dir,'LICENSE-Deziro-Native-Kit.txt')),await readFile(join(root,'LICENSE')));
        assert(guide.includes(p.module)&&guide.includes(p.installId)&&!guide.includes(dir));
        assert.equal(guide.includes('go work init .'),preset!=='minimal');
        go(dir,'test','-count=1','./...');
        go(dir,'vet','./...');
        const target='windows-amd64-portable';
        const pack=JSON.parse(run(root,dz,['pack','--project',dir,'--target',target,'--out',dir+' output']));
        assert.equal(pack.archives[0].binary.module,p.module);
        assert(!pack.auditMatrix&&!pack.productionReady);
        results.push(preset);
      }
      return {presets:results,siteRegistration:false,deziroUpdates:false};
    });
    for(const name of ['minimal','desktop','resident','overlay','workbench','hybrid','combined']){
      await step('Generate and test '+name,async()=>{
        const preset=name==='combined'?'workbench':name;
        const features=name==='combined'?'resident,hybrid,cli':'cli';
        const id='demo-'+name,dir=join(work,'presets '+name);
        const args=['new',id,'--name','示例工具','--preset',preset,'--with',features,'--dest',dir];
        const plan=JSON.parse(run(root,dz,[...args,'--dry-run']));
        assert(await missing(dir));
        const actual=JSON.parse(run(root,dz,args));
        assert.deepEqual(actual.project,plan.project);
        const guide=await readFile(join(dir,'README.md'),'utf8');
        assert(guide.includes('go test ./...')&&guide.includes('go run . -info'));
        assert(guide.includes(preset==='minimal'?'main_test.go':'workspace.go'));
        const test=['test','-count=1'];
        if(name==='combined'&&(flags.full||flags.race)) test.push('-race');
        go(dir,...test,'./...');
        go(dir,'vet','./...');
        const program=join(work,name+(process.platform==='win32'?'.exe':''));
        go(dir,'build','-trimpath','-buildvcs=false','-o',program,'.');
        assert.equal(JSON.parse(run(dir,program,['-info'])).id,id);
        if(name==='combined'||name==='overlay')crossTargets.push([name,dir]);
        if(name==='combined'){
          const requests=['hello','health','shutdown'].map((kind,i)=>JSON.stringify({v:1,id:i+1,kind})).join('\n')+'\n';
          const child=spawnSync(program,['-demo-backend'],{cwd:dir,env,encoding:'utf8',windowsHide:true,input:requests,timeout:10000});
          assert.equal(child.status,0);
          assert.deepEqual(child.stdout.trim().split(/\r?\n/).map(s=>JSON.parse(s)),
            ['ready','healthy','bye'].map((kind,i)=>({v:1,id:i+1,kind})));
        }
        if(name!=='minimal'){
          const diagnostics=JSON.parse(run(dir,program,['-diagnostics']));
          assert.equal(diagnostics.product,id);
          assert.equal(diagnostics.keyConfigured,false);
          assert(!JSON.stringify(diagnostics).includes(work));
        }
        if(name!=='minimal'&&name!=='desktop'){
          const file=join(work,name+'.png');
          run(dir,program,['-tools','-lang','en','-dark','-width','540','-height','448','-snapshot',file]);
          const png=await readFile(file);
          assert.equal(png.readUInt32BE(16),540);
          assert.equal(png.readUInt32BE(20),448);
        }
        const deps=go(dir,'list','-deps','.');
        assert(!deps.includes('github.com/qiyuanhuakai/dezirosdk/sdk/examples/lab'));
        assert(!deps.includes('github.com/qiyuanhuakai/dezirosdk/sdk/verify/clip'));
        assert(!deps.includes('github.com/qiyuanhuakai/dezirosdk/sdk/testdata'));
        assert(!deps.includes('github.com/qiyuanhuakai/dezirosdk/sdk/internal/testrepo'));
        if(preset==='minimal') assert(!deps.includes('github.com/qiyuanhuakai/dezirosdk/sdk'));
        return {mode:plan.dependencyMode,capabilities:plan.project.capabilities,hostRequirements:plan.project.hostRequirements||[]};
      });
    }
  }
  if(flags.full)await step('Package a tagged project for six targets and replay a simulated release',()=>
    checkPack(work,build,dz,run));
  if(flags.canvas)await step('Canvas v0.1.0 frozen archive regression',async()=>{
    const args=['audit','--matrix','examples/canvas/matrix-v0.1.0.json','--artifacts',resolve(flags.canvas),
      '--github-snapshot','examples/canvas/github-v0.1.0.json','--report',join(build,'canvas-v0.1.0.json')];
    const a=JSON.parse(run(root,dz,args,2));
    assert.equal(a.matched,6);
    assert.deepEqual(a,JSON.parse(await readFile(join(root,'examples/canvas/audit-v0.1.0.json'),'utf8')));
    assert.deepEqual(a.unclean,['darwin-amd64-portable','linux-arm64-portable','windows-arm64-portable']);
    const supplied=join(work,'frozen Canvas'),input=join(supplied,a.version),dest=join(work,'blocked trial');
    await mkdir(input,{recursive:true});
    await copyFile(join(root,'examples/canvas/matrix-v0.1.0.json'),join(input,'matrix.json'));
    await copyFile(join(root,'examples/canvas/github-v0.1.0.json'),join(input,'github.json'));
    for(const {asset} of a.assets)await copyFile(join(resolve(flags.canvas),asset.name),join(input,asset.name));
    const trial=JSON.parse(run(root,dz,['trial','--id',a.id,'--tag',a.version,'--current','0.0.1',
      '--artifacts',supplied,'--out',dest],2));
    assert.equal(trial.code,'PROOF_MISSING');
    assert.equal(trial.archivesMatched,6);
    assert.deepEqual(trial.unclean,a.unclean);
    assert(!trial.installed&&!trial.productionReady&&!trial.testRootSHA256&&await missing(dest));
    return {matched:a.matched,reviewRequired:a.unclean,releaseStatus:a.status,trialCode:trial.code,trialOutputCreated:false};
  });
  if(flags['canvas-source'])await step('Canvas isolated source rebuild against six public programs',()=>{
    const replay=JSON.parse(run(root,process.execPath,['scripts/reproduce-canvas.mjs','--repo',resolve(flags['canvas-source'])]));
    assert.deepEqual(replay,{cleanMatches:3,replayedMatches:6,cleanAfterFix:6,resourcesMatched:86,productionReady:false});
    return replay;
  });
  if(flags.full||flags.cross){
    for(const os of ['windows','linux','darwin'])for(const arch of ['amd64','arm64']){
      await step('Cross-compile '+os+'/'+arch,()=>{
        for(const [name,dir] of crossTargets){
          const output=join(work,name+'-'+os+'-'+arch);
          run(dir,'go',['build','-trimpath','-buildvcs=false','-o',output,'.'],0,{CGO_ENABLED:'0',GOOS:os,GOARCH:arch});
        }
        return {scope:'compile only',projects:crossTargets.map(x=>x[0])};
      });
    }
  }
  report.status='pass';
  console.log('CI checks passed. Release and installation are separate gates.');
} catch(err) {
  report.status='fail';
  console.error(err.message);
  process.exitCode=1;
} finally {
  await rm(work,{recursive:true,force:true,maxRetries:5,retryDelay:150});
  report.finishedAt=new Date().toISOString();
  await mkdir(dirname(dest),{recursive:true});
  async function commit(path,raw){
    const tmp=path+'.'+process.pid+'.tmp';
    await writeFile(tmp,raw,{flag:'wx'});
    try{await rename(tmp,path);}finally{await rm(tmp,{force:true});}
  }
  await commit(dest,JSON.stringify(report,null,2)+'\n');
  const lines=[
    '# Deziro Native Kit 验收记录','',
    '本次开发验收'+(report.status==='pass'?'通过。':'未通过。')+'生产发布仍需独立证明。','',
    '运行环境为 '+[report.host,report.go,report.node].filter(Boolean).join(' · ')+'。','',
    flags['public-range']?'使用公开的 DezirClip v0.3.3 Windows x64 MyGo 附件实测 HTTPS 续传。其余客户端下载场景使用模拟响应。':'客户端下载场景使用模拟响应。',
    ...(flags['public-clip']?['GitHub CLI 读取了真实公开清单与当前通道，后续验签和索引重建在本地完成。']:[]),
    flags['clip-previews']?'DezirClip RC1、RC2、RC3 各核验 14 份桌面附件，重建预览通道并逐字节比对。':'DezirClip RC1、RC2、RC3 只检查随附元数据，未核验本次安装包。',
    '交叉编译和归档检查没有在其他系统上运行程序。安装、自动重启及产品数据恢复仍需宿主验收。','',
    '| 验收项 | 结果 | 耗时 |','| --- | --- | ---: |',
    ...report.steps.map(s=>'| '+s.name+' | '+s.status+' | '+(s.ms/1000).toFixed(1)+' s |'),
    '','尚待验证的项目包括生产信任根、宿主交接、真机升级回滚和外部镜像。',''
  ];
  await commit(summary,lines.join('\n'));
  console.log('Report: '+dest);
}
