// Collect notices for the modules selected by the actual target build.
// Keep filenames inside each module so the index contains no local directory.
import assert from 'node:assert/strict';
import {createHash} from 'node:crypto';
import {readdir,readFile} from 'node:fs/promises';
import {dirname,join,relative,sep} from 'node:path';

const license=/^(?:licen[sc]e|notice|patents|copyright|copying)(?:\.(?:txt|md|docs)|-(?:MIT|APACHE|BSD))?$/i;
const own=new Set(['example.org/deziro-starter','github.com/qiyuanhuakai/deziro-workbench',
  'github.com/qiyuanhuakai/dezirosdk/sdk','github.com/qiyuanhuakai/dezirosdk/sdk/adapters/sigstore']);
const hash=b=>createHash('sha256').update(b).digest('hex');

export async function notices(go,builds,localModules=[]){
  const mods=new Map(),goRoot=go('','env','GOROOT'),toolchain=go('','env','GOVERSION');
  const binaries={};
  for(const {name,cwd,env,main} of builds){
    const used=new Set();
    const lines=go(cwd,'list','-deps','-f','{{if .Module}}{{.Module.Path}}|{{.Module.Version}}|{{.Module.Dir}}|{{.Dir}}{{end}}',main,env);
    for(const line of lines.split(/\r?\n/)){
      if(!line)continue;
      const [path,version,root,folder]=line.split('|');
      if(own.has(path)||localModules.includes(path))continue;
      assert(root&&folder&&version&&path,'Unexpected local module '+path);
      const key=path+'@'+version;
      used.add(key);
      if(!mods.has(key))mods.set(key,{root,dirs:new Set()});
      const item=mods.get(key);
      assert.equal(item.root,root);
      let at=folder;
      while(at!==root){
        assert(!relative(root,at).startsWith('..')&&dirname(at)!==at);
        item.dirs.add(at);
        at=dirname(at);
      }
      item.dirs.add(root);
    }
    binaries[name]=[...used].sort();
  }
  const chunks=['Third-party notices for Deziro Native Kit\nOriginal notices are preserved below. This file does not assign a license to the kit.\n'];
  const index={toolchain,binaries,notices:{}};
  const append=async(key,root,folder,n)=>{
    const file=join(folder,n),rel=relative(root,file).split(sep).join('/');
    const b=await readFile(file);
    assert(b.length>0&&b.length<4*1024*1024&&!b.includes(0),'Unexpected notice at '+key+' '+rel);
    chunks.push('\n'+'='.repeat(72)+'\n'+key+'   '+rel+'\n'+'='.repeat(72)+'\n',b,'\n');
    (index.notices[key]??={})[rel]=hash(b);
  };
  for(const file of await readdir(goRoot))if(license.test(file))await append('Go '+toolchain,goRoot,goRoot,file);
  assert(index.notices['Go '+toolchain]?.LICENSE);
  for(const key of [...mods.keys()].sort()){
    const {root,dirs}=mods.get(key);
    for(const dir of [...dirs].sort()){
      for(const entry of (await readdir(dir,{withFileTypes:true})).sort((a,b)=>a.name<b.name?-1:a.name>b.name?1:0)){
        if(entry.isFile()&&license.test(entry.name))await append(key,root,dir,entry.name);
      }
    }
    assert(Object.keys(index.notices[key]??{}).some(f=>/^(?:licen[sc]e|copying)/i.test(f)),'Missing module license '+key);
  }
  return {text:Buffer.concat(chunks.map(c=>Buffer.isBuffer(c)?c:Buffer.from(c))),index};
}
