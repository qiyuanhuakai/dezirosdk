// Isolate each pilot's module graph. No go.mod edits, global Go settings or
// local replace directives. Overlays leave standalone builds and tidy usable.
import {spawnSync} from 'node:child_process';
import assert from 'node:assert/strict';
import {createHash} from 'node:crypto';
import {copyFile, lstat, mkdir, mkdtemp, readFile, readdir, realpath, rm, writeFile} from 'node:fs/promises';
import {basename, dirname, isAbsolute, join, relative, resolve, sep} from 'node:path';
import {fileURLToPath} from 'node:url';

export const kit=dirname(dirname(fileURLToPath(import.meta.url)));
export const sdk=join(kit,'sdk');
export const platforms=['windows-amd64','linux-amd64','darwin-amd64','windows-arm64','linux-arm64','darwin-arm64'];
export const hash=b=>createHash('sha256').update(b).digest('hex');
export const canvas={id:'dezirocanvas',sub:'cmd/deziro-canvas',cli:'./cmd/deziro-canvas',bin:'deziro-canvas',tags:['-tags=mygo_nowebview'],packages:['./cmd/...','./internal/...','./assets']};
export const transito={id:'dezirotransito',sub:'.',cli:'.',bin:'dezirotransito',tags:[],packages:['.','./internal/...','./.github/packaging']};

export function run(cwd,command,args,extra={},verbose=false){
  const env={...process.env};
  for(const k of Object.keys(env)){
    if(/^(GIT_|GO(FLAGS|WORK|ARCH|OS|AMD64|ARM64|EXPERIMENT|ENV|TOOLCHAIN|FIPS140)$|CGO_|GH_TOKEN|GITHUB_TOKEN|DEZIRO_.*(TEST|PILOT)|CANVAS_(LIVE_SIGNED_VERSION|TEST_CAPTURES)$|MYGO_ENV)/i.test(k))delete env[k];
  }
  Object.assign(env,{GIT_TERMINAL_PROMPT:'0',GIT_OPTIONAL_LOCKS:'0',GOTOOLCHAIN:'local',GOWORK:'off',GOMAXPROCS:'4'},extra);
  const r=spawnSync(command,args,{cwd,env,windowsHide:true,encoding:'utf8',timeout:900000,maxBuffer:12<<20});
  if(r.error)throw r.error;
  if(r.status!==0)throw Error(command+' '+args[0]+' failed\n'+(r.stdout+r.stderr).slice(-4500));
  if(verbose)process.stdout.write(r.stdout);
  return r.stdout.trim();
}

export async function temporary(task){
  const build=join(kit,'build');
  await mkdir(build,{recursive:true});
  const dir=await mkdtemp(join(build,'pilot-run-'));
  try{return await task(dir)}
  finally{
    assert.equal(dirname(dir),build);
    assert(/^pilot-run-[A-Za-z0-9]+$/.test(basename(dir)));
    assert((await lstat(dir)).isDirectory());
    await rm(dir,{recursive:true,maxRetries:5,retryDelay:150});
  }
}

export async function workspace(work,source,app){
  const root=await realpath(resolve(source));
  const mod=await readFile(join(root,'go.mod'),'utf8');
  assert.equal(mod.match(/^module\s+(\S+)/m)?.[1],'github.com/qiyuanhuakai/'+app.id);
  const folder=join(root,app.sub);
  const providers=join(folder,'_sdk');
  const replace={};
  const manifest=JSON.parse(run(root,'go',['mod','edit','-json']));
  const module='github.com/qiyuanhuakai/dezirosdk/sdk';
  const pinned=manifest.Require?.find(d=>d.Path===module);
  let integration;
  if(pinned) {
    // Test the product as shipped first. In the second pass use only the
    // workspace SDK, never replace a shipped provider with an old overlay.
    assert(!pinned.Indirect&&!manifest.Replace?.some(x=>x.Old.Path===module),'Require a direct, versioned SDK dependency');
    const dependency=JSON.parse(run(root,'go',['list','-mod=readonly','-m','-json',module]));
    assert(!dependency.Replace&&dependency.Version===pinned.Version);
    assert.match(dependency.Sum,/^h1:[A-Za-z0-9+/]{43}=$/);
    integration={mode:'module',version:pinned.Version,sum:dependency.Sum};
  } else {
    for(const file of (await readdir(providers)).sort()){
      if(!/^[a-z0-9_]+\.go$/.test(file))continue;
      const path=join(providers,file);
      assert((await lstat(path)).isFile());
      replace[join(folder,file)]=path;
    }
    assert(Object.keys(replace).some(f=>f.endsWith('_test.go')),'Missing pilot tests');
    integration={mode:'overlay'};
  }
  const goWork=join(work,'go.work'),overlay=join(work,'overlay.json');
  const rel=p=>{
    const r=relative(work,p);
    return JSON.stringify(isAbsolute(r)?r:r.split(sep).join('/'));
  };
  await mkdir(work,{recursive:true});
  await writeFile(goWork,'go 1.27.5\n\nuse (\n  '+rel(root)+'\n  '+rel(sdk)+'\n)\n',{flag:'wx'});
  if(!pinned)await writeFile(overlay,JSON.stringify({Replace:replace}),{flag:'wx'});
  const flags=pinned?[]:['-overlay='+overlay];
  const go=(cmd,args,env={},verbose=false)=>run(root,'go',[cmd,...flags,...app.tags,...args],{GOWORK:goWork,...env},verbose);
  return {root,go,app,integration};
}

export async function binary(w,platform,dir,extra=[]){
  const [os,arch]=platform.split('-');
  const name=w.app.bin+(os==='windows'?'.exe':'');
  const path=join(dir,name);
  await mkdir(dir,{recursive:true});
  console.log(w.app.id,'build',platform);
  w.go('build',['-buildvcs=true','-trimpath','-ldflags',['-s','-w',...extra].join(' '),'-o',path,w.app.cli],
    {GOOS:os,GOARCH:arch,CGO_ENABLED:'0'});
  const info=JSON.parse(run(w.root,'go',['version','-m','-json',path]));
  assert(info.Deps.some(d=>d.Path==='github.com/qiyuanhuakai/dezirosdk/sdk'),'SDK was not linked');
  const settings=Object.fromEntries(info.Settings.map(s=>[s.Key,s.Value]));
  assert.equal(settings.GOOS,os);
  assert.equal(settings.GOARCH,arch);
  return {name,sha256:hash(await readFile(path)),settings,version:info.Main.Version};
}

// The only commits and tags created by this runner live in a fresh, disposable
// repository. Its binaries are inputs to a test and never become release files.
export async function signedCanvas(dir,original){
  const root=join(dir,'source');
  const files=run(original.root,'git',['ls-files','--cached','--others','--exclude-standard','-z','--','go.mod','go.sum','cmd/deziro-canvas','assets','internal']).split('\0');
  for(const f of files){
    if(!/^(go\.(mod|sum)|(?:cmd|internal|assets)\/[a-zA-Z0-9_.\/-]+\.go|cmd\/deziro-canvas\/trust\/root\.json|internal\/handwrite\/fonts\/[\w.-]+\.(?:otf|ttf|txt)|assets\/canvas\.png)$/.test(f))continue;
    assert(!f.split('/').includes('..'));
    const src=join(original.root,f),dst=join(root,f);
    assert((await lstat(src)).isFile());
    await mkdir(dirname(dst),{recursive:true});
    await copyFile(src,dst);
  }
  const gitEnv={GIT_CONFIG_GLOBAL:join(dir,'empty'),GIT_CONFIG_NOSYSTEM:'1',GIT_ALLOW_PROTOCOL:'file',
    GIT_AUTHOR_NAME:'Canvas fixture',GIT_COMMITTER_NAME:'Canvas fixture',
    GIT_AUTHOR_EMAIL:'fixture@example.invalid',GIT_COMMITTER_EMAIL:'fixture@example.invalid',
    GIT_AUTHOR_DATE:'2000-01-01T00:00:00Z',GIT_COMMITTER_DATE:'2000-01-01T00:00:00Z'};
  const git=(...args)=>run(root,'git',['-c','core.autocrlf=false',...args],gitEnv);
  await assert.rejects(lstat(join(root,'.git')),{code:'ENOENT'});
  git('init','--template=','-q');
  git('add','.');
  git('commit','-q','-m','Isolated Canvas SDK fixture');
  git('tag','v0.1.0');
  const rev=git('rev-parse','HEAD');
  const w=await workspace(join(dir,'workspace'),root,canvas);
  for(const platform of platforms){
    const result=await binary(w,platform,join(dir,platform+'-portable'));
    assert.equal(result.settings['vcs.revision'],rev);
    assert.equal(result.settings['vcs.modified'],'false');
    assert.equal(result.version,'v0.1.0');
  }
  assert.equal(git('status','--porcelain'),'');
  console.log('Testing six Canvas builds with temporary offline keys');
  run(sdk,'go',['test','-count=1','-timeout=8m','-run=^TestPilotCanvasArchives$','./internal/packaging'],
    {DEZIRO_CANVAS_TEST_BUILDS:dir,DEZIRO_CANVAS_TEST_REVISION:rev},true);
  const tests=original.go('test',['-v','-count=1','-timeout=3m','-run=^TestSDKCanvasSigned$',canvas.cli],{DEZIRO_CANVAS_TEST_SITE:dir},true);
  assert(tests.includes('--- PASS: TestSDKCanvasSigned '),'Signed client test missing');
  return {localFixture:true,archives:6,verified:true,installed:false};
}
