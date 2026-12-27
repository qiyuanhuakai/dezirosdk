// Build a local development distribution. Never sign, upload, install or read
// product archives, Git credentials or private trust state.
import assert from 'node:assert/strict';
import {spawnSync} from 'node:child_process';
import {createHash} from 'node:crypto';
import {chmod,cp,lstat,mkdir,mkdtemp,readFile,rename,rm,writeFile} from 'node:fs/promises';
import {dirname,join,relative,resolve,sep} from 'node:path';
import {fileURLToPath} from 'node:url';
import {parseArgs} from 'node:util';
import {notices} from './notices.mjs';

const root=dirname(dirname(fileURLToPath(import.meta.url))),dist=join(root,'dist'),build=join(root,'build');
const {values:o}=parseArgs({options:{'source-only':{type:'boolean'}}});
const version='0.2.0-dev.2',kit='Deziro-Native-Kit-'+version,patch='Deziro-Pages-'+version+'.patch';
const env={...process.env,CGO_ENABLED:'0',GOWORK:'off'};
for(const key of Object.keys(env))if(/^DZ_/i.test(key))delete env[key];
for(const key of ['GITHUB_TOKEN','GH_TOKEN','DZ_BIN','NODE_OPTIONS','GOOS','GOARCH'])delete env[key];
const run=(cwd,tool,args,extra={},expected=0)=>{
  const r=spawnSync(tool,args,{cwd:resolve(root,cwd),env:{...env,...extra},windowsHide:true,encoding:'utf8',timeout:600000,maxBuffer:32<<20});
  if(r.error)throw r.error;
  assert.equal(r.status,expected,tool+' '+args[0]+' failed\n'+(r.stderr||r.stdout).slice(-2000));
  return r.stdout.trim();
};
const go=(cwd,...args)=>{
  const extra=typeof args.at(-1)==='object'?args.pop():{};
  return run(cwd,'go',args,extra);
};
const hash=b=>createHash('sha256').update(b).digest('hex');
const put=async(path,b)=>{
  await mkdir(dirname(path),{recursive:true});
  await writeFile(path,b,{flag:'wx'});
};
const writeJSON=(path,obj)=>put(path,JSON.stringify(obj,null,2)+'\n');
const targets=['windows','linux'];
const host=process.platform==='win32'?'windows':process.platform;
await mkdir(dist,{recursive:true});
await mkdir(build,{recursive:true});
const tmp=await mkdtemp(join(build,'kit build ')),stage=join(tmp,'source');
const files=new Map();
const deliver=async(file,path=join(tmp,file))=>{
  const b=await readFile(path);
  const temp=join(tmp,'output',file);
  await put(temp,b);
  if(file==='dz-linux-amd64'||file.startsWith('linux-amd64/')&&!file.includes('.'))await chmod(temp,0o755);
  const digest=hash(b);
  assert.equal(hash(await readFile(temp)),digest);
  files.set(file,digest);
};
const zip=async (name,dir=stage)=>{
  console.log(go('','run','scripts/pack.go',dir,join(tmp,name)));
  await deliver(name);
};
try {
  go('','test','-count=1','scripts/pack.go','scripts/pack_test.go');
  const paths=(await readFile(join(root,'scripts/kit-files.txt'),'utf8')).trim().split(/\r?\n/);
  assert(paths.includes('scripts/kit-files.txt')&&paths.includes('sdk/go.mod')&&paths.includes('README.md'));
  const seen=new Set();
  for(const rel of paths){
    const path=join(root,rel);
    assert(/^[a-zA-Z0-9._+/-]+$/.test(rel)&&relative(root,path).split(sep).join('/')===rel&&
      !/(^|\/)(?:\.git|build|dist|bin|\.env[^/]*|go\.work(?:\.sum)?)(?:$|\/)|\.(?:seed|pem|key|private|trusted\.json|exe|zip|tar\.gz)$/i.test(rel)&&
      !/\.dpapi$/i.test(rel)&&!rel.split('/').includes('..')&&!seen.has(rel.toLowerCase()),'Disallowed path '+rel);
    seen.add(rel.toLowerCase());
    const info=await lstat(path);
    assert(info.isFile()&&info.size<(8<<20),'Invalid input '+rel);
    const b=await readFile(path);
    assert(!/-----BEGIN (?:[A-Z0-9]+ )*PRIVATE KEY-----/.test(b.toString('latin1')),'Private material in '+rel);
    await put(join(stage,rel),b);
  }
  const config=JSON.parse(await readFile(join(stage,'starter/deziro.project.json'),'utf8'));
  assert.equal(config.version,version,'Starter does not match the distribution');
  assert.equal(config.templateVersion,version);
  assert.equal(config.sdkVersion,'v'+version);
  const meta=JSON.parse(run(stage,process.execPath,['scripts/site-bundle.mjs']));
  const patchBytes=await readFile(join(stage,'dist',patch));
  assert.equal(hash(patchBytes),meta.patchSHA256);
  await rename(join(stage,'dist',patch),join(stage,'site',patch));
  await deliver(patch,join(stage,'site',patch));
  run(stage,process.execPath,['scripts/evidence.mjs','--check']);
  run(stage,process.execPath,['scripts/platforms.mjs','--check']);
  run(stage,process.execPath,['scripts/check-docs.mjs']);
  await zip(kit+'.zip');
  if(!o['source-only']){
    // Build from the copied sources. All paths in the allowlist must be enough
    // to regenerate the binaries, with no implicit dependencies on the checkout.
    const sdk=join(stage,'sdk'),starter=join(stage,'starter'),adapter=join(stage,'adapters/sigstore');
    const project=join(tmp,'workbench');
    const generate=['new','deziro-workbench','--name','Deziro Workbench','--preset','workbench','--with','hybrid,cli','--dest',project,'--kit',stage];
    const plan=JSON.parse(go(sdk,'run','./cmd/dz',...generate));
    assert.equal(plan.dependencyMode,'workspace');
    const cfg=join(project,'deziro.project.json');
    const workbench=JSON.parse(await readFile(cfg,'utf8'));
    workbench.version=version;
    await writeFile(cfg,JSON.stringify(workbench,null,2)+'\n');
    for(const os of targets){
      const label=os+'-amd64',suffix=os==='windows'?'.exe':'',tree=join(tmp,label),bin=join(tree,'bin');
      await cp(stage,tree,{recursive:true,force:false,errorOnExist:true});
      const outputs=[];
      const app=name=>join(bin,name+suffix);
      const compile=(name,cwd,main,options={})=>{
        const path=app(name);
        const flags=options.gui&&os==='windows'?'-s -w -H=windowsgui':'-s -w';
        const e={GOOS:os,GOARCH:'amd64',GOWORK:options.work?'auto':'off'};
        console.log('Building '+label+'/'+name+suffix);
        go(cwd,'build','-trimpath','-buildvcs=false','-ldflags',flags,'-o',path,main,e);
        outputs.push({name:name+suffix,path,cwd,main,env:e});
        return path;
      };
      await mkdir(bin,{recursive:true});
      const dz=compile('dz',sdk,'./cmd/dz');
      compile('dzfeed',sdk,'./cmd/dzfeed');
      compile('dzproof',adapter,'./cmd/dzproof');
      compile('DeziroStarter',starter,'.',{gui:true});
      compile('DeziroWorkbench',project,'.',{gui:true,work:true});
      const {text,index}=await notices(go,outputs);
      await put(join(tree,'THIRD-PARTY-NOTICES.txt'),text);
      await writeJSON(join(tree,'THIRD-PARTY-MODULES.json'),index);
      console.log('Collected notices for '+Object.keys(index.notices).length+' dependency entries');
      for(const {name,path} of outputs){
        // The first line of go version -m prints the input filename verbatim.
        const details=go(dirname(path),'version','-m',name);
        const binary=await readFile(path);
        assert(details.includes('CGO_ENABLED=0')&&details.includes('-trimpath=true'),name+' build flags');
        for(const local of [root,root.split(sep).join('/'),tmp,tmp.split(sep).join('/')]){
          assert(!details.includes(local)&&!binary.includes(local)&&!binary.includes(Buffer.from(local,'utf16le')),name+' embeds a workspace path');
        }
        assert(details.includes('GOOS='+os)&&details.includes('GOARCH=amd64'));
      }
      if(host===os&&process.arch==='x64'){
        assert.equal(run(stage,dz,['version']),'dz '+version);
        const migration=JSON.parse(run(stage,dz,['clip','--tag','v0.4.0','--variant','tauri',
          '--target','windows-amd64-setup','--current','v0.3.3'],{},2));
        assert.equal(migration.code,'MANUAL_MIGRATION');
        assert(migration.expected.length===6&&migration.expected.every(e=>e.variant==='mygo'));
        assert.equal(JSON.parse(run(stage,dz,['demo','--out',join(tmp,'replay')])).rollback,'CATALOG_ROLLBACK');
        const proof=JSON.parse(run(stage,app('dzproof'),['--evidence','adapters/sigstore/testdata/menu-0.2.0','--tag','v0.2.0','--revision','e236e51394d55cd21008019a2e41eca96e3379ba']));
        assert.equal(proof.signedSubjects,9);
        run(stage,app('dzfeed'),['-h']);
        for(const [name,mode] of [['DeziroStarter','desktop'],['DeziroWorkbench','workbench']]){
          const diag=JSON.parse(run(stage,app(name),['-diagnostics']));
          assert.equal(diag.preset,mode);
          assert.equal(diag.keyConfigured,false);
          assert.equal(diag.version,version);
          const png=join(tmp,name+'.png');
          run(stage,app(name),[...(mode==='workbench'?['-tools']:[]),'-snapshot',png]);
          const bytes=await readFile(png);
          assert.equal(bytes.readUInt32BE(16),680);
          assert.equal(bytes.readUInt32BE(20),474);
        }
      }
      await zip(kit+'-'+label+'.zip',tree);
      for(const {name,path} of outputs)await deliver(label+'/'+name,path);
      if(os==='linux')await deliver('dz-linux-amd64',dz);
      for(const name of ['THIRD-PARTY-NOTICES.txt','THIRD-PARTY-MODULES.json'])await deliver(label+'/'+name,join(tree,name));
    }
  }
  const sums=[...files.keys()].sort().map(name=>files.get(name)+'  '+name).join('\n')+'\n';
  const list=o['source-only']?'SOURCE-SHA256SUMS.txt':'SHA256SUMS.txt';
  await put(join(tmp,'output',list),sums);
  // All source, binary and notice checks finish before replacing any
  // development build. Commit individual files, then publish checksums last.
  const ordered=[...files.keys(),list];
  assert((await lstat(dist)).isDirectory());
  for(const name of ordered){
    const path=join(dist,name);
    await mkdir(dirname(path),{recursive:true});
    assert((await lstat(dirname(path))).isDirectory());
    const info=await lstat(path).catch(e=>{if(e.code!=='ENOENT')throw e;});
    assert(!info||info.isFile(),'Refusing to replace a non-regular file: '+name);
  }
  for(const name of ordered){
    const path=join(dist,name);
    await rename(join(tmp,'output',name),path);
    assert.equal(hash(await readFile(path)),name===list?hash(sums):files.get(name));
  }
  console.log(sums.trimEnd());
}finally{
  await rm(tmp,{recursive:true,force:true});
}
