// Build a single patch for the Deziro website. With --source, run it only
// against pinned, LF-normalised copies in a temporary directory.
import assert from 'node:assert/strict';
import {spawnSync} from 'node:child_process';
import {createHash} from 'node:crypto';
import {copyFile,mkdir,mkdtemp,readFile,rm,writeFile} from 'node:fs/promises';
import {tmpdir} from 'node:os';
import {dirname,join,resolve} from 'node:path';
import {fileURLToPath} from 'node:url';
import {parseArgs} from 'node:util';

const {values:options}=parseArgs({options:{source:{type:'string'},live:{type:'string'},preview:{type:'string'}}});
if((options.live||options.preview)&&!options.source)throw new Error('--live and --preview expect --source');
const kit=dirname(dirname(fileURLToPath(import.meta.url)));
const read=async file=>(await readFile(file,'utf8')).replaceAll('\r\n','\n');
const sha=data=>createHash('sha256').update(data).digest('hex');
const {commit:base,files,assets}=JSON.parse(await read(join(kit,'site/website-base.json')));
const parse=s=>JSON.parse(s.slice(s.indexOf('{'),s.lastIndexOf('}')+1));
async function preview(dir,tmp,copy,body){
  const data={'products.js':copy,'releases.js':body};
  for(const name of ['index.html','style.css','app.js'])data[name]=await read(join(tmp,name));
  for(const [name,digest] of Object.entries(assets)){
    assert(/^assets\/[a-z0-9-]+\.(svg|webp|png)$/.test(name));
    const path=join(resolve(options.source),name);
    data[name]=name.endsWith('.svg')?await read(path):await readFile(path);
    assert.equal(sha(data[name]),digest,'review website asset before preview '+name);
  }
  // Keep the preview a plain local website. No workflow, credentials,
  // repository metadata, update catalog, or simulated future release.
  const output=resolve(dir);
  await mkdir(dirname(output),{recursive:true});
  await mkdir(output);
  await mkdir(join(output,'assets'));
  const write=name=>writeFile(join(output,name),data[name],{flag:'wx'});
  for(const name of Object.keys(data))if(name!=='index.html')await write(name);
  await write('index.html');
  return {files:Object.keys(data).length,entry:'index.html#dezirclip',sha256:sha(data['index.html'])};
}
const patch=join(kit,'dist','Deziro-Pages-0.2.0-dev.2.patch');
let diff=await read(join(kit,'site/pages.patch'));
for(const path of ['manual-downloads.json','update-keys.json','update-products.json','update-roots/dezirocanvas.json','scripts/prepare-updates.mjs']){
  const text=await read(join(kit,'site',path));
  const lines=text.trimEnd().split('\n');
  diff+='diff --git a/'+path+' b/'+path+'\nnew file mode 100644\n--- /dev/null\n+++ b/'+path+'\n@@ -0,0 +1,'+lines.length+' @@\n'+lines.map(l=>'+'+l+'\n').join('');
  if(!text.endsWith('\n'))diff+='\\ No newline at end of file\n';
}
await mkdir(dirname(patch),{recursive:true});
await writeFile(patch,diff);
const result={base,patchSHA256:sha(diff),tested:false};
if(options.source){
  const tmp=await mkdtemp(join(tmpdir(),'deziro site '));
  const env={...process.env};
  for(const key of Object.keys(env))if(/(^GIT_|^NODE_|^DZ_|_TOKEN$)/i.test(key))delete env[key];
  const run=(tool,args,expected=0)=>{
    const r=spawnSync(tool,args,{cwd:tmp,env,windowsHide:true,encoding:'utf8'});
    if(r.error)throw r.error;
    assert.equal(r.status,expected,r.stderr);
    return r.stdout;
  };
  try{
    for(const [path,want] of Object.entries(files)){
      const data=await read(join(resolve(options.source),path));
      assert.equal(sha(data),want,'review website drift before testing '+path);
      await mkdir(dirname(join(tmp,path)),{recursive:true});
      await writeFile(join(tmp,path),data);
    }
    run('git',['-c','core.autocrlf=false','apply','--check',patch]);
    run('git',['-c','core.autocrlf=false','apply',patch]);
    const copy=await read(join(tmp,'products.js'));
    assert(copy.includes('v0.3.3')&&copy.includes('MyGo Native')&&!copy.includes('可选原生版或 Tauri 版'));
    assert(copy.includes("exactArch:true, migrationTag:'v0.3.3'"));
    const page=await read(join(tmp,'index.html'));
    assert(page.includes('dezirclip/releases/tag/v0.3.3')&&!page.includes('dezirclip/releases/latest'));
    assert(!page.includes('macOS 目前提供原生预览版'));
    for(const name of ['products.js','app.js','releases.js','style.css'])assert(page.includes(name+'?v=3"'));
    for(const name of ['app.js','products.js','releases.js'])run(process.execPath,['--check',name]);
    await mkdir(join(tmp,'_site'));
    // A script accidentally executing the marketing copy must fail this test.
    await writeFile(join(tmp,'products.js'),"throw new Error('marketing JS executed');\n");
    const metadata=await read(join(kit,'site/testdata/releases.json'));
    await writeFile(join(tmp,'releases.json'),metadata);
    await writeFile(join(tmp,'replay.mjs'),`
      import {readFile} from 'node:fs/promises';
      const replies=JSON.parse(await readFile('releases.json','utf8'));
      globalThis.fetch=async (url,options)=>{
        const name=Object.keys(replies).find(id=>url==='https://api.github.com/repos/qiyuanhuakai/'+id+'/releases/latest');
        if(!name||options.redirect!=='error'||options.headers.Authorization)throw new Error('Unexpected request');
        return Response.json(replies[name]);
      };
      await import('./scripts/sync-releases.mjs');
    `);
    run(process.execPath,['replay.mjs','_site/releases.js']);
    const body=await read(join(tmp,'_site/releases.js')), data=parse(body);
    const inputs=JSON.parse(metadata);
    assert.deepEqual(Object.keys(data),Object.keys(inputs));
    let count=0;
    for(const [id,value] of Object.entries(data)){
      assert.equal(value.tag,inputs[id].tag_name);
      for(const link of [...Object.values(value.builds).flat(),value.demo,value.react].filter(Boolean)){
        assert(inputs[id].assets.some(a=>a.state==='uploaded'&&a.name===link.file));
        assert.equal(link.preview,false);
        count++;
      }
    }
    assert.equal(count,33);
    result.products=Object.keys(data).length;
    result.links=count;
    result.releasesSHA256=sha(body);
    const frozen=JSON.parse(await read(join(kit,'sdk/testdata/clip-v0.3.3/github.json')));
    const channel=JSON.parse(await read(join(kit,'sdk/testdata/clip-v0.3.3/native-stable.json')));
    assert.equal(inputs.dezirclip.tag_name,frozen.tag_name);
    assert.deepEqual(inputs.dezirclip.assets,frozen.assets.map(({name,state})=>({name,state})));
    const published=Object.values(data.dezirclip.builds).flat();
    assert.equal(published.length,6);
    const names=Object.values(channel.mygo_platforms).map(x=>x.url.split('/').pop()).sort();
    assert.deepEqual(published.map(x=>x.file).sort(),names);
    assert.deepEqual(parse(await read(join(tmp,'releases.js'))).dezirclip,data.dezirclip,'offline website snapshot');
    result.publishedClip={tag:frozen.tag_name,assets:frozen.assets.length,nativeLinks:published.length};
    // A stable manual-download slot must stay empty if a single CPU or OS
    // is missing. No borrowing from legacy desktops, previews or old tags.
    const tag='v0.4.0',next=structuredClone(inputs),clip=next.dezirclip;
    clip.tag_name=tag;
    clip.assets=clip.assets.filter(a=>a.name.includes('MyGo')||a.name.startsWith('dzc-'))
        .map(a=>({...a,name:a.name.replace('0.3.3',tag.slice(1))}));
    const replay=async sample=>{
      await writeFile(join(tmp,'releases.json'),JSON.stringify(sample));
      run(process.execPath,['replay.mjs','_site/transition.js']);
      return parse(await read(join(tmp,'_site/transition.js'))).dezirclip;
    };
    const complete=await replay(next);
    const links=Object.values(complete.builds).flat();
    assert.equal(links.length,6);
    assert(links.every(a=>a.tag===tag&&a.file.includes('MyGo')&&a.file.includes(tag.slice(1))&&!a.preview));
    const missing=[],slotsMissing={};
    for(const [system,slots] of Object.entries(complete.builds)){
      for(const [i,original] of slots.entries()){
        const sample=structuredClone(next),p=sample.dezirclip;
        const stale=original.file.replace('0.4.0','0.3.3');
        p.assets.find(a=>a.name===original.file).state='new';
        for(const name of [original.file.replace('-MyGo',''),stale,'Unexpected-'+original.file,original.file.replace('0.4.0','0.4.0-rc.1')]){
          p.assets.unshift({name,state:'uploaded'});
        }
        const expected=structuredClone(complete);
        expected.builds[system][i]=null;
        const rec=await replay(sample);
        assert.deepEqual(rec,expected);
        slotsMissing[system+i]=rec;
        missing.push(system+'-'+['amd64','arm64'][i]);
      }
    }
    const pre=structuredClone(next);
    pre.dezirclip.prerelease=true;
    const blocked=await replay(pre);
    assert.equal(blocked.tag,null);
    assert(Object.values(blocked.builds).flat().every(a=>a===null));
    const mislabeled=structuredClone(next);
    mislabeled.dezirclip.tag_name+='-rc.1';
    for(const asset of mislabeled.dezirclip.assets)asset.name=asset.name.replace('0.4.0','0.4.0-rc.1');
    assert.deepEqual(await replay(mislabeled),blocked);
    result.simulatedClip={tag,links:links.length,missing,previewBlocked:true,mislabeledBlocked:true};
    await writeFile(join(tmp,'cases.json'),JSON.stringify({
      published:data.dezirclip,next:complete,missing:slotsMissing,rejected:blocked,
      urls:Object.fromEntries(Object.entries(channel.mygo_platforms).map(([k,v])=>[k,v.url]))
    }));
    await writeFile(join(tmp,'site-ui.mjs'),await read(join(kit,'scripts/site-ui.mjs')));
    const permission=process.allowedNodeEnvironmentFlags.has('--permission')?'--permission':'--experimental-permission';
    result.ui=JSON.parse(run(process.execPath,[permission,'--allow-fs-read='+tmp,'site-ui.mjs']));
    if(options.live){
      const live=parse(await read(resolve(options.live)));
      result.differences=[];
      for(const [id,rec] of Object.entries(data)){
        if(live[id]?.tag!==rec.tag)result.differences.push({id,website:live[id]?.tag,fixture:rec.tag});
        else assert.deepEqual(rec,live[id],id+' links changed for the same release');
      }
    }
    const args=['scripts/prepare-updates.mjs','_site','--static-only'];
    run(process.execPath,args,3);
    const registry=JSON.parse(await read(join(tmp,'update-products.json')));
    assert.deepEqual(registry.products.filter(p=>p.state==='active').map(p=>p.id),['dezirocanvas']);
    assert.equal(sha(await readFile(join(tmp,'update-roots/dezirocanvas.json'))),'249ff00a582f027657c4fd7d8bdf9e1000eff16363cb627372819db80914c5fc');
    await copyFile(join(kit,'site/testdata/pending/update-products.json'),join(tmp,'update-products.json'));
    run(process.execPath,args);
    await mkdir(join(tmp,'updates'));
    run(process.execPath,args,3);
    await rm(join(tmp,'updates'),{recursive:true});
    await writeFile(join(tmp,'update-products.json'),JSON.stringify(registry));
    run(process.execPath,args,3);
    if(options.preview)result.preview=await preview(options.preview,tmp,copy,body);
    result.tested=true;
  }finally{
    await rm(tmp,{recursive:true,force:true});
  }
}
console.log(JSON.stringify(result,null,2));
