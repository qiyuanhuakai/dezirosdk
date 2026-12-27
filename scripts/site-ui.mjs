// Run in a disposable, permission-limited Node process with the pinned, patched
// app.js and hand-built product data. Never import products.js or releases.js.
import assert from 'node:assert/strict';
import {readFile} from 'node:fs/promises';
const json=async file=>JSON.parse(await readFile(new URL(file,import.meta.url),'utf8'));
const {published,next,missing,rejected,urls}=await json('cases.json');
const rule=(await json('manual-downloads.json')).find(p=>p.id==='dezirclip');
const clip={id:'dezirclip',name:'DezirClip',migrationTag:'v0.3.3',exactArch:true,features:[],downloads:rule.downloads};
const base='https://github.com/qiyuanhuakai/dezirclip/releases/';
const events={},elements=new Map();
let focusCount=0;
function element(name){
  if(!elements.has(name))elements.set(name,{
    innerHTML:'',setAttribute(){},querySelector:element,
    showModal(){this.open=true;},close(){this.open=false;},
    focus(){focusCount++;}
  });
  return elements.get(name);
}
globalThis.document={
  querySelector:element,documentElement:{classList:{contains:()=>false}},
  addEventListener:(id,fn)=>{events[id]=fn;}
};
globalThis.window={addEventListener:(id,fn)=>{events[id]=fn;}};
globalThis.location={hash:''};
globalThis.products=[clip];
globalThis.releases={dezirclip:published};
globalThis.fetch=async()=>{throw new Error('unexpected request');};
await import('./app.js');
const choose=(choice,value)=>events.change({target:{dataset:{choice},value:String(value),closest:()=>({parentElement:document})}});
const systems={windows:'Windows',mac:'macOS',linux:'Linux'};
let checks=0;
function check(os,i,href){
  const cpu=(os==='mac'?['Intel','Apple 芯片']:['x64','ARM64'])[i];
  const dialog=element('#detail');
  for(const section of ['#packages','#installer']){
    if(section==='#installer'){
      location.hash='#dezirclip';
      events.hashchange();
      assert(dialog.open);
    }
    const html=element(section).innerHTML;
    const choices=section==='#packages'?element('#platform').innerHTML:html;
    const arch=choices.split('data-choice="arch"')[1].split('</select>')[0];
    assert(!arch.includes('disabled'));
    assert(arch.includes('value="'+i+'" selected>'+cpu+'</option>'),choices);
    assert(choices.includes('value="'+os+'" selected>'+systems[os]+'</option>'));
    assert.equal(html.split('href="'+base+'tag/v0.3.3"').length,2,'exactly one migration link');
    assert(html.includes('class="migration"')&&html.includes('迁移说明'));
    const links=[...html.matchAll(/href="([^"]*\/releases\/download\/[^"]*)"/g)].map(m=>m[1]);
    if(href){
      assert.deepEqual(links,[href]);
      assert(html.includes('aria-label="下载 DezirClip '+systems[os]+' '+cpu+'"'));
    }else{
      assert.deepEqual(links,[]);
      assert(!html.includes('class="btn '));
      assert(html.includes('暂无 '+systems[os]+' '+cpu+' 安装包'));
    }
    checks++;
    if(dialog.open){
      choose('arch',1-i);
      choose('arch',i);
      assert.equal(element(section).innerHTML,html,'changing back must restore the exact selected slot');
      location.hash='';
      events.hashchange();
      assert(!dialog.open);
    }
  }
}
for(const os of Object.keys(systems)){
  for(const i of [0,1]){
    const key=(os==='mac'?'darwin':os)+'-'+['x86_64','aarch64'][i];
    for(const [snapshot,url] of [
      [published,urls[key]],[next,urls[key].replaceAll('0.3.3','0.4.0')],
      [missing[os+i],null],[rejected,null]
    ]){
      releases.dezirclip=snapshot;
      choose('os',os);
      choose('arch',i);
      check(os,i,url);
    }
  }
}
assert.equal(checks,48);
assert.equal(focusCount,96);
console.log(JSON.stringify({checks,focusCount,selectedArchitecturePreserved:true,bridgeLinkPinned:true}));
