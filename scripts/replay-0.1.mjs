// Optional audit replay. Run only the original, hash-pinned archive in a disposable tree.
import assert from 'node:assert/strict';
import {createHash, generateKeyPairSync, sign} from 'node:crypto';
import {mkdtemp, mkdir, readFile, rm, writeFile} from 'node:fs/promises';
import {join, resolve} from 'node:path';
import {tmpdir} from 'node:os';
import {execFileSync, spawnSync} from 'node:child_process';
import {pathToFileURL} from 'node:url';

const expected = '562f3b7bdaf5a600d376f5ff9282b55c8a42fdce454d6d3f374055aa3cd736d5';
const id = 'dezirocanvas', target = 'windows-amd64-portable';
const sha = b => createHash('sha256').update(b).digest('hex');

export async function replay(zip) {
  zip = resolve(zip);
  assert.equal(sha(await readFile(zip)), expected, 'Not the audited 0.1.0 kit');
  const work = await mkdtemp(join(tmpdir(), 'deziro-audit-'));
  const original = join(work, 'deziro-kit');
  const sdk = join(original, 'sdk');
  const env={...process.env};
  for(const key of ['GH_TOKEN','GITHUB_TOKEN','GOWORK','NODE_OPTIONS'])delete env[key];
  const cmd = (cwd, tool, ...args) => execFileSync(tool, args, {cwd,env,encoding:'utf8', windowsHide:true}).trim();
  const status = (cwd, tool, ...args) => {
    const run = spawnSync(tool, args, {cwd,env,encoding:'utf8', windowsHide:true});
    if (run.error || run.status === null) throw run.error || new Error('missing exit status');
    return run.status;
  };
  try {
    if(process.platform==='linux')cmd(work,'unzip','-qq',zip);
    else cmd(work, 'tar', '-xf', zip);
    const bin = name => join(work, name + (process.platform === 'win32' ? '.exe' : ''));
    const dzfeed = bin('dzfeed'), client = bin('select');
    cmd(sdk,'go','build','-o',dzfeed,'./cmd/dzfeed');
    await writeFile(join(work, 'probe.go'), `package main
import("os"; "fmt"; "encoding/base64"; "time"; u "github.com/qiyuanhuakai/deziro-update")
func main(){
  data,e:=os.ReadFile(os.Args[1]);if e!=nil{panic(e)}
  key,e:=base64.StdEncoding.DecodeString(os.Args[2]);if e!=nil{panic(e)}
  o,e:=u.Select(data,u.Request{ID:"dezirocanvas",Target:"windows-amd64-portable",Key:key,Current:"0.1.0"},time.Now())
  if e!=nil{fmt.Print(e);return}; if o==nil{panic("missing offer")};fmt.Print(o.Version())
}`);
    cmd(sdk, 'go','build','-o',client,join(work,'probe.go'));
    const {publicKey, privateKey} = generateKeyPairSync('ed25519');
    const key = Buffer.from(publicKey.export({format:'jwk'}).x,'base64url').toString('base64');
    const asset = {name:'demo.zip', size:1, sha256:sha('x')};
    const entry = (version, targets = {[target]:asset}, expires='2099-01-01T00:00:00Z') => {
      const raw = Buffer.from(JSON.stringify({schema:1,id,version,expires,targets}));
      return {payload:raw.toString('base64'),signature:sign(null,raw,privateKey).toString('base64')};
    };
    await writeFile(join(work,'products.js'),'const products = [{id:"dezirocanvas"}];');
    await writeFile(join(work,'update-keys.json'),JSON.stringify({[id]:key}));
    const catalog = join(work,'updates','v1',id+'.json');
    const site = () => status(work,process.execPath,join(original,'site/scripts/prepare-updates.mjs'),'_site');
    const cases = {R06:{pages:site()}};
    await mkdir(join(work,'updates','v1'),{recursive:true});
    async function compare(...entries) {
      await writeFile(catalog,JSON.stringify(entries));
      return {pages:site(),sdk:cmd(work,client,catalog,key)};
    }
    cases.R01 = [await compare(entry('v1.0.0'),entry('v2.0.0')),await compare(entry('v1.0.0'))];
    cases.R02 = await compare(entry('v1.0.0',undefined,'2020-01-01T00:00:00Z'));
    cases.R03 = await compare(entry('v01.0.0'));
    cases.R04 = await compare(entry('v1.0.0',{[target]:asset,'windows-amd64-mygo':{...asset,name:'wrong.json'}}));
    cases.R05 = await compare(entry('v1.0.0',{[target]:{...asset,name:'demo_linux_arm64.tar.gz'}}));
    const dest = join(work,'invalid');
    cases.R07 = {generator:status(work,process.execPath,join(original,'new.mjs'),'con','Test',dest),go:status(dest,'go','list','-m')};
    cmd(work,dzfeed,'-init','-key','test.seed');
    const feed = (out, platform=target) => status(work,dzfeed,'-id',id,'-key','test.seed','-tag','v1.0.0','-out',out,platform+'=demo.zip');
    await writeFile(join(work,'demo.zip'),'v1');
    assert.equal(feed('history'),0);
    await writeFile(join(work,'demo.zip'),'v2');
    cases.R08 = {known:feed('history'),fresh:feed('other')};
    cases.R09 = {universal:feed('mac','darwin-universal-portable')};
    const invalid = 'invalid or unauthenticated release';
    assert.deepEqual(cases,{
      R01:[{pages:0,sdk:'v2.0.0'},{pages:0,sdk:'v1.0.0'}],
      R02:{pages:0,sdk:'release expired'},R03:{pages:0,sdk:invalid},R04:{pages:0,sdk:invalid},
      R05:{pages:0,sdk:'v1.0.0'},R06:{pages:0},R07:{generator:0,go:1},
      R08:{known:1,fresh:0},R09:{universal:1}
    });
    return {sha256:expected,observed:Object.fromEntries(Object.entries(cases).sort())};
  } finally {
    // Windows can retain a handle to the Go process's working directory
    // briefly after the child exits. Keep failures visible after retries.
    await rm(work,{recursive:true,force:true,maxRetries:8,retryDelay:160});
  }
}
if (process.argv[1] && import.meta.url === pathToFileURL(process.argv[1]).href) {
  if (!process.argv[2]) throw new Error('Usage: node scripts/replay-0.1.mjs <original.zip>');
  console.log(JSON.stringify(await replay(process.argv[2]),null,2));
}
