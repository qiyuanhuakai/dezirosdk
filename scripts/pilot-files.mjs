import assert from 'node:assert/strict';
import {lstat,mkdir,readFile,writeFile} from 'node:fs/promises';
import {dirname,join} from 'node:path';
import {canvas,hash,kit,run} from './pilot-workspace.mjs';
import {notices} from './notices.mjs';

const resources=['README.md','LICENSE','docs/continuous-writing.md','docs/continuous-demo.png','docs/handwriting-models.md',
  'hanzi/ARPHICPL.TXT','hanzi/medians.txt','hanzi/README.md','assets/canvas.icns','assets/canvas.ico','assets/canvas.png','assets/canvas.svg'];

// An application commit alone cannot distinguish two local SDK revisions.
// Hash the distribution's SDK files plus the scripts used to run the pilot.
// Keep the relative paths in the digest, never local checkout paths.
export async function sdkInputs(){
  const list=(await readFile(join(kit,'scripts/kit-files.txt'),'utf8')).trim().split(/\r?\n/);
  const paths=list.filter(p=>p.startsWith('sdk/')||/^scripts\/(?:pilot-files|pilot-workspace|pilots|notices)\.mjs$/.test(p)).sort();
  assert(paths.includes('sdk/go.mod')&&paths.includes('sdk/mygohttp/discovery.go')&&paths.includes('sdk/portable/manual.go'));
  const lines=[];
  for(const p of paths){
    assert(/^[a-zA-Z0-9._+/-]+$/.test(p)&&!p.split('/').includes('..'));
    const file=join(kit,p);
    const s=await lstat(file);
    assert(s.isFile()&&s.size<8<<20);
    lines.push(hash(await readFile(file))+'  '+p+'\n');
  }
  return {scope:'listed_sdk_and_pilot_scripts',files:paths.length,sha256:hash(lines.join(''))};
}

// Give the host test the exact release bytes that were checked, including
// when the caller supplies a separate directory of release attachments.
export async function transitoFixture(work,platform,source){
  const root=join(kit,'sdk/testdata/native');
  const {products}=JSON.parse(await readFile(join(root,'set.json'),'utf8'));
  const release=products.find(p=>p.policy.id==='dezirotransito'&&p.version==='v0.4.10');
  const target=release?.targets.find(t=>t.platform===platform);
  assert(target&&/^(windows|linux)-(amd64|arm64)$/.test(platform),'Missing Transito desktop fixture');
  const name='update-'+platform+'.json';
  const file=join(source??join(root,release.policy.id,release.version),name);
  const stat=await lstat(file);
  assert(stat.isFile()&&stat.size>0&&stat.size<=1<<20,'Invalid Transito manifest file');
  const bytes=await readFile(file);
  assert.equal(hash(bytes),target.manifestSHA256,'Expected original Transito v0.4.10 '+name);
  const dir=join(work,'transito-manifest');
  await mkdir(dir);
  await writeFile(join(dir,name),bytes,{flag:'wx'});
  return {dir,manifest:{tag:release.version,name,sha256:target.manifestSHA256}};
}

// Mirror only the known resources used by the application. Never copy a
// developer's whole checkout, configuration, downloads or build directory.
export async function resourcesFor(w,dir,platform){
  const files={};
  const put=async(n,b)=>{
    const f=join(dir,n);
    await mkdir(dirname(f),{recursive:true});
    await writeFile(f,b,{flag:'wx'});
    files[n]=hash(b);
  };
  const copy=async(n,rel=n)=>{
    const src=join(w.root,rel);
    const info=await lstat(src);
    assert(info.isFile()&&info.size<32<<20,rel);
    await put(n,await readFile(src));
  };
  if(w.app===canvas){
    for(const n of resources)await copy(n);
    for(const n of ['OFL.txt','OFL-NotoSansSC.txt'])await copy(n,'internal/handwrite/fonts/'+n);
    if(platform.startsWith('windows-'))await copy('practice.cmd','docs/practice.cmd');
  }else{
    for(const n of ['README.md','LICENSE','THIRD-PARTY-LICENSES.txt'])await copy(n);
  }
  const [GOOS,GOARCH]=platform.split('-');
  const go=(_,cmd,...args)=>cmd==='env'?run(kit,'go',[cmd,...args]):w.go(cmd,args.slice(0,-1),args.at(-1));
  const builds=[{name:w.app.bin,cwd:w.root,main:w.app.cli,env:{GOOS,GOARCH,CGO_ENABLED:'0'}}];
  const {text,index}=await notices(go,builds,['github.com/qiyuanhuakai/'+w.app.id]);
  await put('SDK-THIRD-PARTY-NOTICES.txt',text);
  await put('SDK-THIRD-PARTY-MODULES.json',JSON.stringify(index,null,2)+'\n');
  await put('PILOT.txt','Deziro Native Kit · local SDK pilot · '+platform+'\n'+
    '本地开发构建，未做平台代码签名。使用现有应用的配置目录。请勿作为正式版本分发。\n'+
    (w.app===canvas?'在设置底部手动查询 GitHub 公开版本。此构建没有配置线上签名目录。\n':
      '继续使用 MyGo 的更新偏好与安装流程。SDK 额外检查更新清单。\n'));
  return files;
}
