// Compare the public results of two full test runs. The product fixtures and
// scenario decisions must agree even when host-specific details differ.
import assert from 'node:assert/strict';
import {lstat,readFile,rename,rm,writeFile} from 'node:fs/promises';
import {dirname,join,resolve} from 'node:path';
import {fileURLToPath} from 'node:url';
import {parseArgs} from 'node:util';
import {checkLifecycle} from './check-lifecycle.mjs';

const {values}=parseArgs({options:{check:{type:'boolean'},linux:{type:'string'}}});
assert(!!values.check!==!!values.linux,'Use --check or --linux FILE');
const root=dirname(dirname(fileURLToPath(import.meta.url))),dir=join(root,'docs/evidence');
const dest=join(dir,'linux-verification.json');
const read=async file=>{
  const s=await lstat(file);
  assert(s.isFile()&&s.size<(2<<20));
  const text=(await readFile(file,'utf8')).replaceAll('\r\n','\n');
  assert(!/(?:\b[a-z]:[\\/]|\/(?:Users|home|tmp|var\/tmp)\/|BEGIN [A-Z ]*PRIVATE KEY|(?:gh[pousr]_|github_pat_)[a-z0-9_]{15}|Bearer\s+\S+|https?:\/\/[^\s"]+\?)/i.test(text),'Private data in platform report');
  return JSON.parse(text);
};
const windows=await read(join(dir,'verification.json'));
const linux=await read(values.check?dest:resolve(values.linux));
function validate(r,platform){
  assert.equal(r.host,platform==='linux'?'linux/x64':'win32/x64');
  assert(r.schema===1&&r.profile==='ci'&&r.status==='pass'&&r.productionReady===false);
  assert(r.go.endsWith(' '+platform+'/amd64'));
  assert(new Date(r.finishedAt)>new Date(r.startedAt));
  assert.equal(r.evidence.platform,'headless+'+platform+'-hidden-window');
  assert.equal(r.evidence.platformInstall,'pending');
  for(const k of ['canvas','nativeFiles','menuFiles','hostFiles','sitePatch','clipFiles','clipFinalFiles','clipPreviewFiles'])assert.equal(r.evidence[k],true,k);
  assert(r.steps.every(x=>x.name&&x.status==='pass'&&x.ms>=0));
  const results=new Map(r.steps.map(x=>[x.name,x.result]));
  assert.equal(results.size,r.steps.length);
  const step=prefix=>{
    const keys=[...results.keys()].filter(x=>x.startsWith(prefix));
    assert.equal(keys.length,1,'Expected one step starting with '+prefix);
    return results.get(keys[0]);
  };
  for(const suite of ['sdk','starter','Sigstore']){
    const {race,packages}=step(suite+' tests,');
    assert(race&&packages.some(p=>p.startsWith('ok ')));
  }
  const title=platform==='linux'?'Linux':'Windows';
  assert.deepEqual(step(title+' native hidden window'),{platform,ready:true,nativeHandle:true,hidden:true,resized:true,
    settingsPersisted:true,closed:true,quit:true});
  checkLifecycle(step('Service startup'));
  assert.equal(step('DezirClip migration file').verified,true);
  assert.deepEqual(step('DezirClip v0.3.3').singleFile,{missing:6,verified:6,wrongCPU:6,modified:6});
  const trial=step('Package a tagged project');
  assert(trial.trialReadback===6&&trial.trialPipes===6&&trial.trialResumes===6&&trial.trialCleanup&&trial.generatedClientReadback&&trial.generatedStartup);
  for(const os of ['windows','darwin','linux'])for(const cpu of ['amd64','arm64']){
    assert.deepEqual(step('Cross-compile '+os+'/'+cpu),{scope:'compile only',projects:['starter','overlay','combined']});
  }
  return step;
}
const a=validate(windows,'windows'),b=validate(linux,'linux');
const shared=['Build dz and dzfeed','Offline v2 demo','Service startup','Local repository rehearsal','Registry and six','Website patch',
  'MyGo, manifest','DezirClip v0.3.2','DezirClip v0.3.3','DezirClip cutover','DezirClip migration file','DezirClip and Broso','Menu v0.2.0',
  'Canvas v0.1.0 frozen','Package a tagged project',
  'Standalone GitHub owner','Published DezirClip Native previews',
  ...['minimal','desktop','resident','overlay','workbench','hybrid','combined'].map(x=>'Generate and test '+x)];
for(const step of shared)assert.deepEqual(b(step),a(step),'Host mismatch in '+step);
if(!values.check){
  const temp=dest+'.'+process.pid+'.tmp';
  await writeFile(temp,JSON.stringify(linux,null,2)+'\n',{flag:'wx'});
  try{await rename(temp,dest);}finally{await rm(temp,{force:true})}
}
console.log(JSON.stringify({windows:windows.steps.length,linux:linux.steps.length,shared:shared.length,
  hiddenWindows:2,install:'pending',productionReady:false}));
