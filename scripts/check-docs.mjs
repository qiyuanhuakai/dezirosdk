// Check local links against the actual allowlist, including filename case on
// Windows. The two archived specifications are historical source material.
import assert from 'node:assert/strict';
import {lstat,readFile} from 'node:fs/promises';
import {dirname,join,posix} from 'node:path';
import {fileURLToPath} from 'node:url';

const kit=dirname(dirname(fileURLToPath(import.meta.url)));
const names=(await readFile(join(kit,'scripts/kit-files.txt'),'utf8')).trim().split(/\r?\n/);
const docs=names.filter(name=>name.endsWith('.md')&&!name.startsWith('docs/archive/')&&name!=='Deziro-Native-Spec.md');
assert(docs.includes('README.md')&&docs.includes('site/README.md')&&docs.includes('docs/PROGRESS.md'));
const files=new Set(names);
assert(files.has('LICENSE')&&files.has('sdk/LICENSE'));
const notice=await readFile(join(kit,'LICENSE'),'utf8');
assert(notice.includes('SPDX-License-Identifier: LicenseRef-MITNC-1.0'));
assert.equal(await readFile(join(kit,'sdk/LICENSE'),'utf8'),notice);
const folders=new Set();
for(const name of names){
  for(let dir=posix.dirname(name);dir!=='.'&&dir!=='/';dir=posix.dirname(dir))folders.add(dir);
}
let references=0,images=0;
for(const doc of docs){
  const content=await readFile(join(kit,doc),'utf8');
  if(doc==='README.md'){
    // The first screenshot represents the template in the MyGo catalog.
    assert.equal(content.match(/!\[[^\]]*\]\(([^)]+)\)/u)?.[1],'preview/my-notes-linux.png');
    assert(content.includes('dz new my-notes --name "My Notes" --owner example-team --preset workbench'));
  }
  assert(!content.includes('\uFFFD'),doc+' contains invalid UTF-8');
  let fence='';
  for(const [index,line] of content.split('\n').entries()){
    const marker=line.match(/^\s*(~{3,}|`{3,})/);
    if(marker){
      if(!fence)fence=marker[1];else if(marker[1]===fence)fence='';
      continue;
    }
    if(fence)continue;
    for(const [,isImage,link] of line.matchAll(/(!?)\[[^\]]*?\]\(([^)\s]+)\)/gu)){
      if(/^https?:\/\//.test(link))continue;
      const [path,anchor]=decodeURIComponent(link).split('#');
      const target=path?posix.normalize(posix.join(posix.dirname(doc),path)).replace(/\/$/,''):doc;
      const where=doc+' line '+(index+1)+' links to '+link;
      assert(!path.includes('\\')&&!posix.isAbsolute(path)&&(files.has(target)||folders.has(target)),where);
      const entry=join(kit,target);
      const st=await lstat(entry);
      assert(files.has(target)?st.isFile():st.isDirectory(),where);
      if(isImage){
        const b=await readFile(entry);
        assert(target.endsWith('.png')&&b.subarray(0,8).toString('hex')==='89504e470d0a1a0a',where);
        if(target==='preview/my-notes.png'||target==='preview/my-notes-linux.png'){
          const desktop=target.includes('-linux');
          assert.equal(b.readUInt32BE(16),desktop?1266:720,where);
          assert.equal(b.readUInt32BE(20),desktop?726:474,where);
          assert(b.length<5_000_000,where);
        }
        images++;
      }
      if(anchor){
        const headings=(await readFile(entry,'utf8')).split('\n').filter(x=>/^#+ /.test(x))
          .map(x=>x.replace(/^#+ /,'').trim().toLowerCase().replace(/[^\p{L}\p{M}\p{N}\s_-]/gu,'').replace(/\s+/g,'-'));
        assert(headings.includes(anchor),where);
      }
      references++;
    }
  }
  assert(!fence,doc+' has an unclosed fence');
}
console.log(JSON.stringify({documents:docs.length,references,images}));
