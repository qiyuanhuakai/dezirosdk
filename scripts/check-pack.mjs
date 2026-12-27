// Called only on the minimal project created inside this run's disposable
// directory. No pre-existing checkout, user Git identity or remote is used.
import assert from 'node:assert/strict';
import {createHash} from 'node:crypto';
import {cp,lstat,readFile,readdir,writeFile} from 'node:fs/promises';
import {dirname,join} from 'node:path';
import {fileURLToPath} from 'node:url';

export async function checkPack(work,build,dz,run){
  const root=join(work,'presets minimal'),out=join(work,'candidate packages');
  const fixture=await readFile(join(root,'deziro.project.json'),'utf8');
  const product=JSON.parse(fixture);
  assert.equal(product.id,'demo-minimal');
  assert.equal(product.preset,'minimal');
  await assert.rejects(lstat(join(root,'.git')),{code:'ENOENT'});
  const env={
    GIT_CONFIG_GLOBAL:join(work,'no-global-config'),GIT_CONFIG_NOSYSTEM:'1',GIT_CONFIG_COUNT:'0',
    GIT_TERMINAL_PROMPT:'0',GIT_AUTHOR_NAME:'Kit Test',GIT_COMMITTER_NAME:'Kit Test',
    GIT_AUTHOR_EMAIL:'kit@example.invalid',GIT_COMMITTER_EMAIL:'kit@example.invalid',
    GIT_AUTHOR_DATE:'2000-01-01T00:00:00Z',GIT_COMMITTER_DATE:'2000-01-01T00:00:00Z'
  };
  const git=(...args)=>run(root,'git',['-c','core.autocrlf=false',...args],0,env);
  git('init','--template=','-q');
  git('add','.');
  git('commit','-q','-m','Isolated local packaging fixture');
  git('tag','v'+product.version);
  const revision=git('rev-parse','HEAD');
  const pack=['pack','--project',root,'--profile','candidate','--out',out];
  const call=(args,status=0)=>run(work,dz,args,status,env);
  const plan=JSON.parse(call([...pack,'--dry-run']));
  assert(plan.dryRun&&!plan.auditMatrix&&plan.targets.length===6);
  await assert.rejects(lstat(out),{code:'ENOENT'});
  const built=JSON.parse(call(pack));
  assert.deepEqual(plan.targets,built.targets);
  assert.equal(built.revision,revision);
  assert(!built.productionReady&&built.auditMatrix&&built.archives.length===6);
  assert.deepEqual(JSON.parse(await readFile(join(out,'build.json'),'utf8')),built);
  const assets=[];
  const sums=await readFile(join(out,'SHA256SUMS.txt'),'utf8');
  for(const e of built.archives){
    const [os,arch]=e.target.split('-');
    assert.equal(e.binary.revision,revision);
    assert.equal(e.binary.version,'v'+product.version);
    assert.equal(e.binary.os,os);
    assert.deepEqual(e.binary.architectures,[arch]);
    assert.equal(e.binary.modified,false);
    assert.equal(e.binary.program,product.module);
    assert(e.binary.size>0&&/^[0-9a-f]{64}$/.test(e.binary.sha256));
    const raw=await readFile(join(out,e.asset.name));
    const hex=createHash('sha256').update(raw).digest('hex');
    assert.equal(hex,e.asset.sha256);
    assert.equal(raw.length,e.asset.size);
    assert(sums.split('\n').includes(hex+'  '+e.asset.name));
    assets.push({name:e.asset.name,size:raw.length,state:'uploaded',digest:'sha256:'+hex});
  }
  // A simulated public response is deliberately kept out of the package
  // output and clearly labelled in the acceptance report.
  const snapshot=join(work,'simulated-public.json');
  const metadata={tag_name:built.version,draft:false,prerelease:false,published_at:'2000-01-01T00:00:00Z',assets};
  await writeFile(snapshot,JSON.stringify(metadata));
  const auditArgs=['audit','--matrix',join(out,'matrix.json'),'--artifacts',out,'--github-snapshot',snapshot];
  const audit=JSON.parse(call(auditArgs));
  assert.equal(audit.matched,6);
  assert.equal(audit.code,'OK');
  const artifacts=join(work,'trial inputs'),base=join(artifacts,built.version);
  const trialDir=join(work,'offline client trial');
  await cp(out,base,{recursive:true,force:false,errorOnExist:true});
  await cp(snapshot,join(base,'github.json'));
  const trialArgs=['trial','--id',built.id,'--tag',built.version,'--artifacts',artifacts,'--pipe-check','--resume-check'];
  const testTrial=(version,dir,expected=0)=>JSON.parse(call([...trialArgs,'--current',version,'--out',dir],expected));
  const trial=testTrial('0.0.1',trialDir);
  assert.deepEqual(trial,JSON.parse(await readFile(join(trialDir,'result.json'),'utf8')));
  assert.equal(trial.status,'allow');
  assert.equal(trial.code,'OK');
  assert.equal(trial.targets.length,6);
  assert.equal(trial.archivesMatched,6);
  assert.equal(trial.suppliedSnapshotSHA256,audit.publicSnapshotSHA256);
  assert.equal(trial.matrixSHA256,audit.matrixSHA256);
  assert(trial.idempotentRetry&&trial.temporaryFilesRemoved&&!trial.installed&&!trial.productionReady);
  assert.equal(trial.pipeCheckRequested,true);
  assert.equal(trial.resumeCheckRequested,true);
  for(const t of trial.targets){
    const offset=Math.floor(t.asset.size/2);
    assert.deepEqual(t.resume,{scope:'simulated_http_range',offset,remaining:t.asset.size-offset,requests:2});
    assert.deepEqual(t.pipe,{scope:'read_only_pipe',size:t.asset.size,sha256:t.asset.sha256});
    const a=built.archives.find(a=>a.target===t.target);
    assert.deepEqual(t.asset,a.asset);
    assert.equal(t.programSHA256,a.binary.sha256);
    assert.equal(t.sourceRevision,revision);
    assert.equal(t.entry,a.binary.entry);
  }
  const output=await readdir(trialDir,{recursive:true});
  assert(!output.some(n=>/\.(?:key|pem|seed|zip|gz|exe)$/i.test(n)||n.startsWith('.trial-client')));
  const kit=dirname(dirname(fileURLToPath(import.meta.url)));
  const client=join(work,'generated v2 client');
  const policy=JSON.parse(await readFile(join(trialDir,'policy.json'),'utf8'));
  const config=JSON.parse(call(['new',built.id,'--name','Trial client','--preset','desktop','--kit',kit,
    '--dest',client,'--public-key',policy.key,'--trust-root',join(trialDir,'root.json')]));
  assert.equal(config.project.updateProtocol,'v2');
  const site=join(trialDir,'repository','revisions',trial.localRevision,'site','updates','v2',built.id);
  const objects={};
  for(const name of ['timestamp.json','1.snapshot.json','1.targets.json',trial.catalogSHA256+'.catalog.json']){
    objects['https://deziro.qiyuaner.moe/updates/v2/'+built.id+'/'+name]=join(site,name);
  }
  for(const {asset} of trial.targets){
    objects['https://github.com/qiyuanhuakai/'+built.id+'/releases/download/'+built.version+'/'+asset.name]=join(base,asset.name);
  }
  await writeFile(join(client,'trial-input.json'),JSON.stringify({version:built.version,objects,targets:trial.targets}),{flag:'wx'});
  await cp(join(kit,'sdk/verify/trust/testdata/packed_v2.go.tmpl'),join(client,'packed_application_test.go'));
  run(client,'go',['test','-run','^TestPackedV2$','-count=1','.'],0,env);
  const currentDir=join(work,'already current');
  assert.equal(testTrial(built.version,currentDir).code,'CURRENT');
  await assert.rejects(lstat(currentDir),{code:'ENOENT'});
  call([...trialArgs,'--current','0.0.1','--out',trialDir],3);
  assets[0].digest='sha256:'+'0'.repeat(64);
  await writeFile(snapshot,JSON.stringify(metadata));
  const modified=JSON.parse(call(auditArgs,1));
  assert.equal(modified.code,'DIGEST_MISMATCH');
  await writeFile(join(base,'github.json'),JSON.stringify(metadata));
  const rejected=join(work,'rejected trial');
  assert.equal(testTrial('0.0.1',rejected,1).code,'DIGEST_MISMATCH');
  await assert.rejects(lstat(rejected),{code:'ENOENT'});
  call(pack,3);
  const dirty=join(work,'dirty build');
  await writeFile(join(root,'dirty-test.txt'),'untracked');
  call(['pack','--project',root,'--profile','candidate','--out',dirty],3);
  await assert.rejects(lstat(dirty),{code:'ENOENT'});
  const result={schema:1,scope:'temporary_git_project_simulated_github',productionReady:false,
    built,matched:audit.matched,modifiedDigest:modified.code,dirtySourceBlocked:true,trial,generatedClientReadback:true,generatedStartup:true};
  await writeFile(join(build,'pack-test.json'),JSON.stringify(result,null,2)+'\n');
  return {scope:result.scope,archives:built.archives.length,matched:audit.matched,modifiedDigest:modified.code,dirtySourceBlocked:true,
    trialReadback:trial.targets.length,trialPipes:trial.targets.filter(t=>t.pipe).length,trialResumes:trial.targets.filter(t=>t.resume).length,
    trialCleanup:trial.temporaryFilesRemoved,generatedClientReadback:true,generatedStartup:true};
}
