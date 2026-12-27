// Rebuild only two pinned, public DeziroCanvas commits from a local Git
// repository. No existing worktree is checked out or modified. No program
// produced by the experiment or read from a release is ever run.
import assert from 'node:assert/strict';
import {spawnSync} from 'node:child_process';
import {createHash} from 'node:crypto';
import {copyFile,lstat,mkdir,mkdtemp,readFile,realpath,rename,rm,writeFile} from 'node:fs/promises';
import {basename,dirname,join,resolve} from 'node:path';
import {fileURLToPath,pathToFileURL} from 'node:url';
import {parseArgs} from 'node:util';

const {values:{repo}}=parseArgs({options:{repo:{type:'string'}}});
assert(repo,'Supply --repo with a local DeziroCanvas Git checkout containing v0.1.0 and 8050d53');
const here=dirname(dirname(fileURLToPath(import.meta.url)));
const source=await realpath(resolve(repo));
assert((await lstat(source)).isDirectory());
const build=join(here,'build');
await mkdir(build,{recursive:true});
const sandbox=await mkdtemp(join(build,'canvas-rebuild-'));
// Windows runners check out native line endings, whereas Linux and macOS
// build from LF sources. Keep the two trees independent, including Git state.
const trees={crlf:join(sandbox,'windows'),lf:join(sandbox,'unix')};
let checkout;
const output=join(build,'canvas-rebuild.json');
const tag='v0.1.0',old='5fa141a1f50ebad1ba5f1ad4fb167c6893c5b5a8';
const fixed='8050d53f5eabb2bef02dc7da28184b3a4086a5ba';
const workflow='.github/workflows/release.yml';
const toolchain='go1.27.5';
const env={...process.env};
for(const k of Object.keys(env)){
  if(/^(GIT_|GO(FLAGS|WORK|ARCH|OS|AMD64|ARM64|EXPERIMENT|FIPS140|ENV|TOOLCHAIN|PROXY|NO(?:SUMDB|PROXY)|PRIVATE|VCS)$|CGO_|GH_TOKEN|GITHUB_TOKEN)/i.test(k))delete env[k];
}
Object.assign(env,{
  GIT_TERMINAL_PROMPT:'0',GIT_CONFIG_GLOBAL:join(sandbox,'empty'),GIT_CONFIG_NOSYSTEM:'1',
  GIT_ALLOW_PROTOCOL:'file',GIT_NO_REPLACE_OBJECTS:'1',GIT_OPTIONAL_LOCKS:'0',
  // A file-only proxy keeps this run offline without selecting stale cached
  // pseudo-versions by commit hash when GOPROXY=off on Go 1.27.5.
  GOENV:'off',GOFLAGS:'',GOPROXY:pathToFileURL(join(sandbox,'no-network')).href,GOWORK:'off',GOTOOLCHAIN:'local',GOVCS:'*:off',CGO_ENABLED:'0'
});
function run(cwd,bin,args,extra={}){
  const r=spawnSync(bin,args,{cwd,env:{...env,...extra},encoding:'utf8',windowsHide:true,maxBuffer:4<<20,timeout:240000});
  if(r.error)throw r.error;
  assert.equal(r.status,0,bin+' '+args[0]+' failed. Check local Go dependencies and pinned Git refs.\n'+r.stderr.slice(-600));
  return r.stdout.trim();
}
const git=(...args)=>run(checkout,'git',args);
const status=()=>git('status','--porcelain=v1','--untracked-files=normal');
const hash=raw=>createHash('sha256').update(raw).digest('hex');
// Cover the exact resource destinations in the pinned v0.1.0 workflow.
// Do not execute any helper scripts or inspect files in the caller's worktree.
async function resources(os){
  const names=['assets/canvas.icns','assets/canvas.ico','assets/canvas.png','assets/canvas.svg',
    'docs/continuous-demo.png','docs/continuous-writing.md','docs/handwriting-models.md',
    'hanzi/ARPHICPL.TXT','hanzi/medians.txt','hanzi/README.md','LICENSE','README.md'];
  const src=new Map(names.map(n=>[n,n]));
  for(const f of ['OFL.txt','OFL-NotoSansSC.txt'])src.set(f,'internal/handwrite/fonts/'+f);
  if(os==='windows')src.set('practice.cmd','docs/practice.cmd');
  let bytes=0;
  const h=createHash('sha256').update('deziro-resources-v1\n');
  for(const name of [...src.keys()].sort()){
    const data=await readFile(join(checkout,src.get(name)));
    bytes+=data.length;
    h.update(name+'\0'+data.length+'\0'+hash(data)+'\n');
  }
  return {files:src.size,bytes,sha256:h.digest('hex')};
}
const cleanup=async(path,parent,expected)=>{
  assert.equal(dirname(path),parent);
  assert(expected.test(basename(path)));
  const info=await lstat(path);
  assert(info.isDirectory()&&!info.isSymbolicLink());
  await rm(path,{recursive:true,maxRetries:6,retryDelay:150});
};
const compile=async(rev,os,arch,round,modified,src)=>{
  const name=os==='windows'?'deziro-canvas.exe':'deziro-canvas';
  const dir=join(sandbox,'runner-temp',round,os,arch);
  await mkdir(dir,{recursive:true});
  const file=join(dir,name);
  const flags='-s -w '+(os==='windows'?'-H=windowsgui ':'')+'-X main.Version='+(rev===old?'0.1.0':'0.0.0-dev+'+fixed.slice(0,7));
  run(checkout,'go',['build','-mod=readonly','-tags','mygo_nowebview','-trimpath','-ldflags',flags,'-o',file,'./cmd/deziro-canvas'],{GOOS:os,GOARCH:arch});
  const b=JSON.parse(run(checkout,'go',['version','-m','-json',file]));
  const settings=Object.fromEntries(b.Settings.map(s=>[s.Key,s.Value]));
  assert.equal(b.Path,'github.com/qiyuanhuakai/dezirocanvas/cmd/deziro-canvas');
  assert.equal(b.GoVersion,toolchain);
  assert.equal(settings['vcs.revision'],rev);
  assert.equal(settings['vcs.modified'],String(modified));
  assert.equal(settings.GOOS,os);
  assert.equal(settings.GOARCH,arch);
  assert.equal(settings.CGO_ENABLED,'0');
  assert.equal(settings['-trimpath'],'true');
  if(rev===old)assert.equal(b.Main.Version,tag+(modified?'+dirty':''));
  const data=await readFile(file);
  const measured={size:data.length,sha256:hash(data),version:b.Main.Version,modified};
  if(src)measured.matchesPublicBinary=src.sha256===measured.sha256&&src.size===measured.size;
  console.error([round,os,arch,b.Main.Version,modified?'dirty':'clean',src?(measured.matchesPublicBinary?'same bytes':'different bytes'):''].join(' '));
  return {file,measured};
};

try{
  const audit=JSON.parse(await readFile(join(here,'examples/canvas/audit-v0.1.0.json'),'utf8'));
  assert.equal(audit.id,'dezirocanvas');
  assert.equal(audit.version,tag);
  assert.equal(audit.assets.length,6);
  assert.equal(audit.code,'PROOF_MISSING');
  assert.equal(run(sandbox,'go',['env','GOVERSION']),toolchain,'Use the exact toolchain and a pre-populated Go module cache');
  for(const [eol,dir] of Object.entries(trees)){
    checkout=dir;
    await mkdir(checkout);
    git('init','-q','--template=');
    git('config','core.autocrlf',String(eol==='crlf'));
    git('fetch','--quiet','--depth=2','--no-tags','--no-recurse-submodules',source,
      'refs/tags/'+tag+':refs/tags/'+tag,fixed+':refs/heads/fixed');
    assert.equal(git('rev-parse','refs/tags/'+tag+'^{commit}'),old);
    assert.equal(git('rev-parse',fixed+'^'),old);
    assert.equal(git('diff','--name-only',old,fixed),workflow);
    assert.equal(git('rev-parse',old+':'+workflow),'9c14c778b61a95f44c3ad0254908f9ce1aba46d1');
    assert.equal(git('rev-parse',fixed+':'+workflow),'1e64cfa0827ae345ee51bdd87e8504f44bc5a4f6');
    assert(!/^(120000|160000) /m.test(git('ls-tree','-r',old)));
    git('checkout','--quiet','--detach',old);
    assert(git('ls-files','--eol','--','cmd/deziro-canvas/main.go').includes('w/'+eol+' '));
  }
  const order={windows:['amd64','arm64'],linux:['amd64','arm64'],darwin:['arm64','amd64']};
  const report={schema:1,scope:'isolated_main_executable_rebuild',productionReady:false,toolchain,tag,
    revision:old,workflowOnlyFix:fixed,simulatedUntrackedFile:'stage/first/README.md',
    publicArchiveStatus:audit.status,publicArchiveCode:audit.code,results:[]};
  for(const [os,arches] of Object.entries(order)){
    const lineEndings=os==='windows'?'crlf':'lf';
    checkout=trees[lineEndings];
    assert.equal(status(),'');
    const expected=await resources(os);
    const list=[];
    for(const arch of arches){
      const target=os+'-'+arch+'-portable';
      const item=audit.assets.find(x=>x.target===target);
      assert.deepEqual(item.resources,expected,target+' bundled resources');
      const current=item.binary;
      assert(current&&current.revision===old&&/^[a-f0-9]{64}$/.test(current.sha256));
      assert.equal(current.modified,list.length===1);
      const {measured}=await compile(old,os,arch,'external',false,current);
      list.push({target,lineEndings,verifiedResources:expected,observedSHA256:current.sha256,observedSize:current.size,observedModified:current.modified,clean:measured});
      assert.equal(status(),'');
    }
    // A single untracked file copied by the original job suffices. Keep
    // every other input and every tracked source byte exactly the same.
    const stage=join(checkout,'stage');
    await mkdir(join(stage,'first'),{recursive:true});
    await copyFile(join(checkout,'README.md'),join(stage,'first','README.md'));
    assert.equal(status(),'?? stage/');
    assert.equal(git('status','--porcelain=v1','--untracked-files=all'),'?? stage/first/README.md');
    const second=list[1];
    const {measured}=await compile(old,os,arches[1],'in-tree',true,{sha256:second.observedSHA256,size:second.observedSize});
    second.withUntrackedFile=measured;
    assert.equal(status(),'?? stage/');
    await cleanup(stage,checkout,/^stage$/);
    report.results.push(...list);
  }
  for(const dir of Object.values(trees)){
    checkout=dir;
    assert.equal(status(),'');
    git('checkout','--quiet','--detach',fixed);
  }
  for(const r of report.results){
    checkout=trees[r.lineEndings];
    const [os,arch]=r.target.split('-');
    assert.equal(status(),'');
    // Build the next commit with its natural Git stamp. It is not v0.1.0.
    const {measured}=await compile(fixed,os,arch,'fixed',false);
    r.afterFix=measured;
    assert.equal(status(),'');
  }
  report.cleanMatches=report.results.filter(r=>r.clean.matchesPublicBinary).length;
  report.replayedMatches=report.results.filter(r=>(r.withUntrackedFile??r.clean).matchesPublicBinary).length;
  report.cleanAfterFix=report.results.filter(r=>!r.afterFix.modified).length;
  report.resourcesMatched=report.results.reduce((n,r)=>n+r.verifiedResources.files,0);
  const previous=await lstat(output).catch(err=>{if(err.code!=='ENOENT')throw err;});
  if(previous){
    assert(previous.isFile()&&previous.size<65536);
    assert.equal(JSON.parse(await readFile(output,'utf8')).scope,report.scope);
  }
  const result=join(sandbox,'report.json');
  await writeFile(result,JSON.stringify(report,null,2)+'\n',{flag:'wx'});
  await rename(result,output);
  console.log(JSON.stringify({cleanMatches:report.cleanMatches,replayedMatches:report.replayedMatches,cleanAfterFix:report.cleanAfterFix,resourcesMatched:report.resourcesMatched,productionReady:false}));
  assert.equal(report.cleanMatches,3);
  assert.equal(report.replayedMatches,6);
  assert.equal(report.cleanAfterFix,6);
  assert.equal(report.resourcesMatched,86);
}finally{
  await cleanup(sandbox,build,/^canvas-rebuild-[a-zA-Z0-9]+$/);
}
