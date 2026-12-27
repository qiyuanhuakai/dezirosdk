// Collect only the named, non-secret results of a full local acceptance run.
// --check reads the packaged copy and needs no downloads or workspace state.
import assert from 'node:assert/strict';
import {createHash} from 'node:crypto';
import {lstat,mkdir,readFile,rename,rm,writeFile} from 'node:fs/promises';
import {dirname,join} from 'node:path';
import {fileURLToPath} from 'node:url';
import {parseArgs} from 'node:util';
import {checkLifecycle} from './check-lifecycle.mjs';
import {releases,stableNames,previewNames,sample} from './check-previews.mjs';

const {values:{check}}=parseArgs({options:{check:{type:'boolean'}}});
const kit=dirname(dirname(fileURLToPath(import.meta.url))),dest=join(kit,'docs/evidence');
const input=check?dest:join(kit,'build');
const names=['verification','native','menu-proof','hosts','clip-v0.3.2','clip-v0.3.3','clip-cutover','clip-transition','registry',
  'release-gate','windows-native','demo','rehearsal','pack-test','fixtures','site','canvas-rebuild','lifecycle'];
const files=[...names.map(n=>n+'.json'),'verification.md','discovery-benchmark.txt'];
const raw={},data={};
const sha=b=>createHash('sha256').update(b).digest('hex');
for(const name of files){
  const src=join(input,name);
  const stat=await lstat(src);
  assert(stat.isFile()&&stat.size<2<<20,name);
  const text=(await readFile(src,'utf8')).replaceAll('\r\n','\n');
  assert(!/(?:\b[a-z]:[\\/]|\/(?:Users|home|tmp)\/|BEGIN [A-Z ]*PRIVATE KEY|(?:gh[pousr]_|github_pat_)[a-z0-9_]{15}|Bearer\s+\S+)/i.test(text),name+' contains local or private data');
  raw[name]=text;
  if(name.endsWith('.json'))data[name.slice(0,-5)]=JSON.parse(text);
}
const {verification:v,native,hosts,registry,demo,fixtures,site}=data;
assert(v.status==='pass'&&v.profile==='ci'&&v.productionReady===false&&v.host==='win32/x64');
for(const key of ['baseline','canvas','canvasRebuild','nativeFiles','menuFiles','hostFiles','clipFiles','clipFinalFiles','clipPreviewFiles','sitePatch'])assert.equal(v.evidence[key],true,key);
assert.equal(v.evidence.platform,'headless+windows-hidden-window');
assert.equal(v.evidence.platformInstall,'pending');
assert(v.steps.every(x=>x.status==='pass'&&x.ms>=0));
assert.equal(v.steps.filter(x=>x.result?.race===true).length,3);
const cross=v.steps.filter(x=>x.name.startsWith('Cross-compile '));
assert.equal(cross.length,6);
for(const step of cross)assert.deepEqual(step.result.projects,['starter','overlay','combined']);
assert.equal(v.steps.filter(x=>x.name.startsWith('Generate and test ')).length,7);
const step=prefix=>{
  const r=v.steps.find(x=>x.name.startsWith(prefix));
  assert(r?.result,'Missing step '+prefix);
  return r.result;
};
assert.equal(step('Reproduce 0.1.0').sha256,'562f3b7bdaf5a600d376f5ff9282b55c8a42fdce454d6d3f374055aa3cd736d5');
assert.deepEqual(step('Windows native'),data['windows-native']);
assert.deepEqual(step('Service startup'),checkLifecycle(data.lifecycle));
assert.deepEqual(step('Website patch'),Object.fromEntries(Object.keys(step('Website patch')).map(key=>[key,site[key]])));
assert(site.tested&&site.products===8&&site.links===33);
assert.deepEqual(site.publishedClip,{tag:'v0.3.3',assets:53,nativeLinks:6});
assert.equal(site.simulatedClip.links,6);
assert.deepEqual(site.simulatedClip.missing.slice().sort(),['linux-amd64','linux-arm64','mac-amd64','mac-arm64','windows-amd64','windows-arm64']);
assert.equal(site.simulatedClip.previewBlocked,true);
assert.equal(site.simulatedClip.mislabeledBlocked,true);
assert.deepEqual(site.ui,{checks:48,focusCount:96,selectedArchitecturePreserved:true,bridgeLinkPinned:true});
const client=step('DezirClip Go and Rust');
assert.equal(v.evidence.clipSource,true);
assert.equal(client.scope,'pinned_source_offline_index_evaluation');
assert.equal(client.installAttempted,false);
assert.equal(client.productionReady,false);
assert.equal(client.platforms,'parameters_only');
assert.equal(client.future,'synthetic_metadata_only');
assert.equal(client.http,'simulated');
assert.equal(client.source.upstreamTests,11);
assert.equal(client.source.lockedDependencies,14);
assert.deepEqual(client.builds.map(b=>b.legacyPreviewChecks),[6,0]);
assert.deepEqual(client.builds.map(b=>b.previewSeriesChecks),[0,42]);
assert.deepEqual(client.builds.map(b=>b.missingPlatformsRejected),[0,6]);
const targets=['windows','linux','darwin'].flatMap(os=>['x86_64','aarch64'].map(cpu=>os+'-'+cpu));
for(const build of client.builds)assert.deepEqual(build.targets,targets);
assert.deepEqual(client.builds.map(b=>[b.tag,b.revision,b.endpoints,b.publishedStatus,b.publishedChecks,b.simulatedChecks,b.rejections]),[
  ['v0.3.2','b17868f2869b016756ce00b41ae3633ac3b10c46',['stable.json','preview.json'],'available',12,0,18],
  ['v0.3.3','522da9db643d618a04cc9f2bb061d81eed27aae6',['native-stable.json','native-preview.json'],'current',12,18,48]
]);
assert(raw['verification.md'].includes('本次开发验收通过')&&v.steps.every(x=>raw['verification.md'].includes('| '+x.name+' | pass |')));
assert.equal(raw['discovery-benchmark.txt'].match(/^BenchmarkDiscovery\//gm)?.length,6);
assert.deepEqual(fixtures,{matched:184,bytes:2709714281,downloaded:0});
assert.equal(registry.products.length,6);
assert.equal(registry.active,0);
const gate=data['release-gate'];
assert(gate.profile==='release'&&gate.status==='pending'&&gate.code==='NO_TARGET'&&gate.approved===0);
const menu=data['menu-proof'],clip=data['clip-v0.3.2'],plans=data['clip-transition'];
const final=data['clip-v0.3.3'],cutover=data['clip-cutover'];
for(const result of [native,hosts,menu,clip,final,cutover,registry]){
  assert.equal(result.status,'allow');
  assert.equal(result.code,'OK');
  assert.equal(result.engineBuild,'0.2.0-dev.1');
}
assert.equal(native.evidence.length,15);
assert(native.evidence.every(e=>e.archive?.binary?.size>0&&/^[a-f0-9]{64}$/.test(e.archive.binary.sha256)));
assert.equal(native.evidence.flatMap(e=>e.packages??[]).length,6);
assert.equal(hosts.releaseFilesMatched,51);
assert.equal(hosts.minisignVerified,18);
assert.equal(hosts.channelEntriesVerified,10);
assert.equal(hosts.cliBinariesInspected,4);
assert.equal(menu.localFilesMatched,10);
assert.equal(menu.signedSubjects,9);
assert.equal(clip.minisignVerified,10);
assert.equal(clip.releaseFiles,49);
assert.equal(clip.releaseSHA256,sha(await readFile(join(kit,'sdk/testdata/clip-v0.3.2-github.json'))));
assert.equal(clip.productionReady,false);
assert(plans.last.phase==='final-tauri'&&plans.next.phase==='mygo-only'&&plans.next.expected.length===6);
assert.equal(plans.migration.code,'MANUAL_MIGRATION');
assert.equal(plans.beta.code,'WAIT_FOR_STABLE');
assert.equal(plans.early.code,'BRIDGE_REQUIRED');
assert.equal(plans.early.requiredBridge,final.tag);
assert.equal(plans.bridge.advice,'switch_to_native_channels');
assert.deepEqual(plans.migration.clientIndexes,['stable.json']);
assert.deepEqual(plans.retained.clientIndexes,['native-stable.json']);
assert.equal(final.productionReady,false);
assert.equal(final.releaseFiles,53);
assert.equal(final.candidateProducts,52);
assert.equal(final.channelEntriesVerified,10);
assert.equal(final.evidence.length,24);
const finalBase=join(kit,'sdk/testdata/clip-v0.3.3');
for(const [name,key] of [['plan','planSHA256'],['github','releaseSHA256'],['stable','historicalChannelSHA256'],['native-stable','nativeChannelSHA256']]){
  assert.equal(sha(await readFile(join(finalBase,name+'.json'))),final[key]);
}
assert.deepEqual(step('DezirClip v0.3.3'),{tag:final.tag,scope:final.scope,releaseFiles:final.releaseFilesMatched,channels:final.channelFilesMatched,
  nativeMatches:final.nativeEntriesMatched,verified:final.minisignVerified,appImages:final.appImages.length,cli:final.cliBinariesInspected,
  singleFile:{missing:6,verified:6,wrongCPU:6,modified:6}});
assert.deepEqual(step('DezirClip v0.3.3'),{tag:'v0.3.3',scope:'bridge_release_files',releaseFiles:53,channels:2,nativeMatches:6,verified:18,appImages:4,cli:4,
  singleFile:{missing:6,verified:6,wrongCPU:6,modified:6}});
assert.equal(cutover.productionReady,false);
assert.equal(cutover.scope,'native_cutover_desktop_files');
assert.equal(cutover.legacyTag,'v0.3.3');
assert(cutover.legacyStablePinned&&cutover.channelValidated);
for(const field of ['tag','planSHA256','releaseID','releaseSHA256','historicalChannelSHA256']){
  assert(cutover[field]);
  assert.equal(cutover[field],final[field]);
}
assert.equal(cutover.selectedIndex,'native-stable.json');
assert.equal(cutover.nativeStableSHA256,final.nativeChannelSHA256);
assert.equal(cutover.nativePreviewSHA256,undefined);
assert.equal(cutover.previewAliasesMatched,0);
assert.equal(cutover.releaseFilesMatched,14);
assert.equal(cutover.minisignVerified,6);
assert.equal(cutover.channelEntriesVerified,6);
assert.equal(cutover.evidence.length,6);
assert.equal(cutover.appImages.length,2);
const byName=rows=>[...rows].sort((a,b)=>a.asset.name.localeCompare(b.asset.name,'en'));
assert.deepEqual(byName(cutover.evidence),byName(final.evidence.filter(e=>e.target.variant==='mygo'&&e.channelPlatform)));
assert.deepEqual(byName(cutover.appImages),byName(final.appImages.filter(e=>e.asset.name.startsWith('DezirClip-MyGo_'))));
assert.deepEqual(step('DezirClip cutover'),{tag:'v0.3.3',releaseFiles:14,verified:6,appImages:2,legacyPinned:true,rebuiltNativeSHA256:final.nativeChannelSHA256,
  simulated:[{tag:'v0.4.0-rc.1',index:'native-preview.json',code:'PROOF_MISSING',rejectedUnsigned:true,unverifiedPrevious:'CATALOG_CONFLICT',previousPreview:'CATALOG_ROLLBACK'},
    {tag:'v0.4.0',index:'native-stable.json',code:'PROOF_MISSING',rejectedUnsigned:true,unverifiedPrevious:'CATALOG_CONFLICT',previousPreview:'PROOF_MISSING'}]});
assert.deepEqual(step('DezirClip migration file'),{target:'windows-amd64-setup',input:'v0.3.3',picker:'simulated',verified:true});
const proofs=step('Published DezirClip Native previews');
assert.equal(proofs.length,releases.length);
for(const [i,pin] of releases.entries()){
  await sample(kit,pin);
  assert.deepEqual(proofs[i],{tag:pin.tag,releaseID:pin.id,releaseSHA256:pin.release,nativePreviewSHA256:pin.index,
    countedAssets:33,desktopTargets:6,verified:6,rebuilt:3,legacyPinned:true,productionReady:false,
    releaseFilesMatched:14,aliases:2,...(i?{previousPreview:releases[i-1].tag}:{})});
}
if(v.evidence.clipPublic){
  const {snapshot,matched,signed,rebuilt,preview}=step('Public DezirClip');
  const latest=releases.at(-1),rc=await sample(kit,latest);
  assert.deepEqual(preview,{tag:latest.tag,sha256:latest.index,verified:6,aliases:2});
  assert(snapshot.scope==='public_native_inputs'&&snapshot.captured&&!snapshot.productionReady);
  assert.equal(snapshot.tag,final.tag);
  assert.equal(snapshot.releaseFiles,53);
  assert.equal(snapshot.releaseID,final.releaseID);
  assert.equal(snapshot.releaseSHA256,final.releaseSHA256);
  assert.equal(snapshot.channelReleaseID,418413063);
  assert(snapshot.channelAssets>=6&&Date.parse(snapshot.observedAt)>=Date.parse(v.startedAt)&&Date.parse(snapshot.observedAt)<=Date.parse(v.finishedAt));
  assert.deepEqual(snapshot.activeChannels.map(a=>a.name).sort(),[...stableNames,...previewNames].sort());
  for(const a of snapshot.activeChannels){
    if(a.name==='native-preview.json')assert.equal(a.id,latest.indexID);
    const bytes=await readFile(join(stableNames.includes(a.name)?finalBase:rc.base,a.name));
    assert.equal('sha256:'+sha(bytes),a.digest);
    assert.equal(bytes.length,a.size);
  }
  assert.equal(matched,14);
  assert.equal(signed,6);
  assert.deepEqual(rebuilt,{name:'native-stable.json',size:6454,sha256:final.nativeChannelSHA256});
}
if(v.evidence.http==='simulated+public-https-range'){
  const live=step('Public HTTPS range'),a=final.evidence.find(e=>e.target.target==='windows-amd64-setup'&&e.target.variant==='mygo').asset;
  assert.equal(live.scope,'single_public_asset_ephemeral_catalog');
  assert.deepEqual(live.asset,a);
  assert.equal(live.offset,1048576);
  assert(live.minisignVerified&&live.temporaryFilesRemoved&&!live.installed&&!live.productionReady);
  const [full,rest]=live.requests.slice(-2);
  assert(live.requests.every(x=>['github.com','release-assets.githubusercontent.com','objects.githubusercontent.com'].includes(x.host)));
  assert(full.status===200&&full.strongTag&&full.bytes===a.size);
  assert(rest.status===206&&rest.strongTag&&rest.host===full.host&&rest.bytes+live.offset===a.size);
}else assert.equal(v.evidence.http,'simulated');
const canvas=await readFile(join(kit,'examples/canvas/audit-v0.1.0.json'));
if(!check)assert.equal(sha(canvas),sha(await readFile(join(input,'canvas-v0.1.0.json'))));
const audit=JSON.parse(canvas);
assert(audit.matched===6&&audit.unclean.length===3&&audit.status==='pending'&&audit.code==='PROOF_MISSING');
const rejected=step('Canvas v0.1.0 frozen archive regression');
assert.equal(rejected.trialCode,audit.code);
assert.equal(rejected.trialOutputCreated,false);
assert.deepEqual(rejected.reviewRequired,audit.unclean);
const rebuild=data['canvas-rebuild'];
assert(rebuild.productionReady===false&&rebuild.scope==='isolated_main_executable_rebuild'&&rebuild.toolchain==='go1.27.5');
assert.equal(rebuild.revision,'5fa141a1f50ebad1ba5f1ad4fb167c6893c5b5a8');
assert.equal(rebuild.workflowOnlyFix,'8050d53f5eabb2bef02dc7da28184b3a4086a5ba');
assert.equal(rebuild.publicArchiveStatus,audit.status);
assert.equal(rebuild.publicArchiveCode,audit.code);
const replay=step('Canvas isolated source rebuild');
assert.deepEqual(replay,{cleanMatches:3,replayedMatches:6,cleanAfterFix:6,resourcesMatched:86,productionReady:false});
for(const key of Object.keys(replay))assert.equal(rebuild[key],replay[key]);
assert.equal(rebuild.results.length,6);
for(const {target,binary,resources} of audit.assets){
  const row=rebuild.results.find(r=>r.target===target);
  assert(row&&row.lineEndings===(target.startsWith('windows-')?'crlf':'lf'));
  assert.equal(row.observedModified,binary.modified);
  assert.equal(row.observedSize,binary.size);
  assert.equal(row.observedSHA256,binary.sha256);
  assert(!row.clean.modified&&!row.afterFix.modified);
  assert.equal(row.clean.matchesPublicBinary,!binary.modified);
  assert.equal(!!row.withUntrackedFile,binary.modified);
  assert.deepEqual(row.verifiedResources,resources);
  assert.equal(resources.files,target.startsWith('windows-')?15:14);
  const match=row.withUntrackedFile??row.clean;
  assert(match.matchesPublicBinary&&match.sha256===binary.sha256&&match.size===binary.size&&match.version===binary.version);
  assert.equal(match.modified,binary.modified);
}
assert(demo.temporaryFilesRemoved&&demo.productionReady===false);
assert.equal(demo.rollback,'CATALOG_ROLLBACK');
assert.equal(demo.tamperedArchive,'DIGEST_MISMATCH');
const rehearsal=data.rehearsal;
assert(rehearsal.first.changed&&rehearsal.second.changed&&!rehearsal.retry.changed&&!rehearsal.productionReady);
assert.equal(rehearsal.second.previous,rehearsal.first.revision);
assert.equal(rehearsal.second.revision,rehearsal.retry.revision);
assert.equal(rehearsal.second.assetsMatched,2);
assert.equal(rehearsal.conflict.code,'CATALOG_CONFLICT');
assert.equal(rehearsal.rollback.code,'CATALOG_ROLLBACK');
assert.equal(step('Local repository rehearsal').bridge,'identical');
const pack=data['pack-test'];
assert.equal(pack.scope,'temporary_git_project_simulated_github');
assert(pack.matched===6&&pack.dirtySourceBlocked&&pack.productionReady===false);
assert.equal(pack.modifiedDigest,'DIGEST_MISMATCH');
assert.equal(pack.built.archives.length,6);
assert(pack.built.archives.every(a=>a.binary.modified===false&&a.binary.revision===pack.built.revision&&a.binary.size>0&&/^[a-f0-9]{64}$/.test(a.binary.sha256)));
assert.equal(step('Package a tagged project').archives,6);
const trial=pack.trial;
assert.equal(trial.scope,'portable_trial_ephemeral_keys_offline_http');
assert(trial.status==='allow'&&trial.code==='OK'&&trial.idempotentRetry&&trial.temporaryFilesRemoved);
assert.equal(trial.installed,false);
assert.equal(trial.pipeCheckRequested,true);
assert.equal(trial.productionReady,false);
assert.equal(trial.archivesMatched,6);
assert.equal(trial.id,pack.built.id);
assert.equal(trial.tag,pack.built.version);
assert.equal(trial.targets.length,6);
assert.equal(new Set(trial.targets.map(t=>t.target)).size,6);
for(const t of trial.targets){
  const a=pack.built.archives.find(e=>e.target===t.target);
  assert.deepEqual(t.asset,a.asset);
  assert.deepEqual(t.pipe,{scope:'read_only_pipe',size:a.asset.size,sha256:a.asset.sha256});
  const offset=Math.floor(a.asset.size/2);
  assert.deepEqual(t.resume,{scope:'simulated_http_range',offset,remaining:a.asset.size-offset,requests:2});
  assert.equal(t.programSHA256,a.binary.sha256);
  assert.equal(t.entry,a.binary.entry);
  assert.equal(t.sourceRevision,pack.built.revision);
}
assert(pack.generatedClientReadback&&step('Package a tagged project').generatedClientReadback);
assert(pack.generatedStartup&&step('Package a tagged project').generatedStartup);
assert.equal(step('Package a tagged project').trialReadback,6);
assert.equal(step('Package a tagged project').trialPipes,6);
assert.equal(trial.resumeCheckRequested,true);
assert.equal(step('Package a tagged project').trialResumes,6);
assert.equal(step('Package a tagged project').trialCleanup,true);
assert.equal(sha(await readFile(join(kit,'sdk/testdata/hosts/set.json'))),hosts.planSHA256);
if(!check){
  await mkdir(dest,{recursive:true});
  for(const [file,bytes] of Object.entries(raw)){
    const to=join(dest,file),temp=to+'.'+process.pid+'.tmp';
    await writeFile(temp,bytes,{flag:'wx'});
    try{await rename(temp,to);}finally{await rm(temp,{force:true});}
  }
}
console.log(JSON.stringify({checked:files.length,steps:v.steps.length,projectsCompiled:cross.length*3,filesMatched:fixtures.matched,productionReady:false}));
