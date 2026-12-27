// Build and exercise existing applications with this checkout's local
// SDK. No publication, global configuration edits, or installer invocations.
import assert from 'node:assert/strict';
import {copyFile, cp, lstat, mkdir, readFile, realpath, writeFile} from 'node:fs/promises';
import {dirname, join, resolve} from 'node:path';
import {parseArgs} from 'node:util';
import {binary,canvas,hash,kit,platforms,run,signedCanvas,temporary,transito,workspace} from './pilot-workspace.mjs';
import {resourcesFor,sdkInputs,transitoFixture} from './pilot-files.mjs';

const path={type:'string'},flag={type:'boolean'};
const {values:o}=parseArgs({options:{canvas:path,transito:path,manifests:path,live:flag,race:flag,matrix:flag,
  'signed-canvas':flag,out:path,help:flag}});
if(o.help||!(o.canvas||o.transito)){
  console.log('node scripts/pilots.mjs [--canvas REPO] [--transito REPO] [--manifests TRANSITO_0.4.10_JSON_DIR] [--live] [--race] [--matrix] [--signed-canvas] [--out NEW_DIR]');
  process.exit(o.help?0:2);
}
assert(!o['signed-canvas']||o.canvas,'--signed-canvas needs --canvas');
assert(!o.manifests||o.transito,'--manifests needs --transito');
const host=run(kit,'go',['env','GOHOSTOS','GOHOSTARCH']).split(/\s+/).join('-');
assert(platforms.includes(host),'Unsupported pilot host');
const out=o.out&&resolve(o.out);
if(out){
  const existing=await lstat(out).catch(err=>{if(err.code!=='ENOENT')throw err;return null});
  assert(!existing,'--out needs a new directory. The existing output was not changed.');
}
if(o.transito&&o.live&&host.startsWith('darwin-'))throw Error('MyGo discovery smoke needs a writable Windows or Linux test executable');
const manifestDir=o.manifests&&await realpath(o.manifests);
const report={schema:1,scope:'local_development_pilots',host,live:!!o.live,race:!!o.race,installed:false,published:false,products:[]};

function updateFlags(cfg,platform){
  assert.equal(cfg.updates.github,'qiyuanhuakai/dezirotransito');
  assert.equal(cfg.updates.deltas,0);
  assert.match(cfg.updates.publicKey,/^[a-zA-Z0-9+/]{43}=$/);
  const mod='github.com/egoist/mygo.';
  return ['-X',mod+'production=1','-X',mod+'packageUpdateFeed=https://github.com/'+cfg.updates.github+'/releases/latest/download/update-'+platform+'.json','-X',mod+'packageUpdateKey='+cfg.updates.publicKey];
}
async function modFiles(root){
  return Promise.all(['go.mod','go.sum'].map(async name=>hash(await readFile(join(root,name)))));
}

// Exercise the product's own pinned SDK with a fresh client state. The
// archive is verified and discarded by the product test, never executed.
async function deployedCanvas(w,work,test){
  const app=await readFile(join(w.root,canvas.sub,'app.go'),'utf8');
  const version=app.match(/^var Version = "(\d+\.\d+\.\d+)"\r?$/m)?.[1];
  assert(version,'Missing stable Canvas version');
  const env={CANVAS_LIVE_SIGNED_VERSION:'v'+version};
  if(out){
    env.CANVAS_TEST_CAPTURES=join(work,'signed-update');
    await mkdir(env.CANVAS_TEST_CAPTURES);
  }
  const log=run(w.root,'go',['test','-mod=readonly',...canvas.tags,'-v',...test,'-run=^TestSignedReleaseUI$',canvas.cli],env,true);
  for(const scenario of ['idle','current','older']){
    assert(log.includes('--- PASS: TestSignedReleaseUI/'+scenario+' '),'Skipped signed UI scenario '+scenario);
  }
  const match=log.match(/verified ([a-z0-9_.-]+) · ([1-9]\d*) bytes · Show file received the path/);
  assert(match,'Missing verified download');
  const [os,cpu]=host.split('-');
  const name=['deziro-canvas',version,os,cpu].join('_')+(os==='windows'?'.zip':'.tar.gz');
  assert.equal(match[1],name);
  return {version:'v'+version,name,size:Number(match[2]),temporaryFileRemoved:true};
}

await temporary(async work=>{
  const fixture=o.transito&&!host.startsWith('darwin-')?await transitoFixture(work,host,manifestDir):null;
  report.sdkInputs=await sdkInputs();
  report.toolchain=run(kit,'go',['version']);
  for(const [app,source] of [[canvas,o.canvas],[transito,o.transito]]){
    if(!source)continue;
    const w=await workspace(join(work,app.id),source,app);
    const before=await modFiles(w.root);
    const meta=app===transito?JSON.parse(await readFile(join(w.root,'mygo.json'),'utf8')):null;
    const item={id:app.id,source:run(w.root,'git',['rev-parse','HEAD']),integration:w.integration,builds:[]};
    const test=['-timeout=5m','-p=2','-count=1',...(o.race?['-race']:[])];
    console.log(app.id,'standalone');
    run(w.root,'go',['test',...app.tags,...test,...app.packages],{},true);
    run(w.root,'go',['vet',...app.tags,...app.packages]);
    console.log(app.id,'SDK');
    w.go('test',[...test,...app.packages],{},true);
    w.go('vet',app.packages);
    const env=o.live?{DEZIRO_PILOT_LIVE:'1'}:{};
    if(app===canvas&&out)env.DEZIRO_CANVAS_TEST_VIEW=join(work,'canvas-settings.png');
    const checks=['-v',...test,'-run=^TestSDK'];
    if(app===transito&&fixture){
      item.manifest=fixture.manifest;
      env.DEZIRO_TRANSITO_TEST_MANIFESTS=fixture.dir;
      env.DEZIRO_TRANSITO_TEST_HOST='1';
      checks.push('-ldflags',updateFlags(meta,host).join(' '));
    }
    const result=w.go('test',[...checks,app.cli],env,true);
    const passed=name=>assert(result.includes('--- PASS: '+name+' '),'Pilot hook was not exercised: '+name);
    passed(app===canvas?'TestSDKCanvasSettings':'TestSDKTransitoTransport');
    if(app===transito&&env.DEZIRO_TRANSITO_TEST_HOST)passed('TestSDKTransitoHost');
    if(app===transito&&host.startsWith('linux-'))passed('TestSDKTransitoLinuxPackages');
    if(o.live)passed(app===canvas?'TestSDKCanvasLivePublic':'TestSDKTransitoLive');
    item.tests=result.split(/\r?\n/).filter(l=>/^--- PASS: TestSDK/.test(l)).map(l=>l.split(' ')[2]);
    item.liveChecks=result.split(/\r?\n/).map(l=>l.match(/(?:public v|MyGo (?:stable|preview) v)\d+\.\d+\.\d+(?:-[a-zA-Z0-9.-]+)?/g)?.[0]).filter(Boolean);
    if(app===canvas&&o.live&&w.integration.mode==='module')item.signedDownload=await deployedCanvas(w,work,test);
    if(app===canvas&&o['signed-canvas'])item.signed=await signedCanvas(join(work,'canvas-fixture'),w);
    for(const platform of o.matrix?platforms:[host]){
      const dir=join(work,'binaries',app.id,platform);
      const extra=app===transito?updateFlags(meta,platform):[];
      if(platform.startsWith('windows-'))extra.push('-H=windowsgui');
      const info=await binary(w,platform,dir,extra);
      assert.equal(info.settings['vcs.revision'],item.source,'Product changed during build');
      assert(['true','false'].includes(info.settings['vcs.modified']));
      const modified=info.settings['vcs.modified']==='true';
      item.modified??=modified;
      assert.equal(item.modified,modified,'Product working tree state changed during build');
      const files=out?await resourcesFor(w,dir,platform):{};
      item.builds.push({platform,name:info.name,sha256:info.sha256,files});
    }
    assert.deepEqual(await modFiles(w.root),before);
    report.products.push(item);
  }
  assert.deepEqual(await sdkInputs(),report.sdkInputs,'SDK inputs changed during the pilot run');
  if(out){
    await mkdir(dirname(out),{recursive:true});
    await mkdir(out);
    for(const item of report.products){
      const dir=join(out,item.id);
      await mkdir(dir);
      for(const b of item.builds){
        const dest=join(dir,b.platform);
        await cp(join(work,'binaries',item.id,b.platform),dest,{recursive:true,force:false,errorOnExist:true});
        for(const [name,digest] of Object.entries({...b.files,[b.name]:b.sha256})){
          assert.equal(hash(await readFile(join(dest,name))),digest);
        }
      }
      if(item.id===canvas.id)await copyFile(join(work,'canvas-settings.png'),join(dir,'settings.png'));
      if(item.signedDownload){
        for(const step of ['ready','current','offer','verified']){
          await copyFile(join(work,'signed-update',step+'.png'),join(dir,'update-'+step+'.png'));
        }
      }
    }
    await writeFile(join(out,'report.json'),JSON.stringify(report,null,2)+'\n',{flag:'wx'});
  }
});
console.log(JSON.stringify(report));
