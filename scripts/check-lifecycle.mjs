// Independently describe the expected effect on the fake version pointer.
// A refusal to restore, including a failed old service, is a safety success.
import assert from 'node:assert/strict';
import {readFile,readdir} from 'node:fs/promises';
import {join} from 'node:path';

const deferrals={
  no_consent:['consent_required','CONSENT_REQUIRED'],
  managed:['managed_install','MANAGED_INSTALL'],
  old_busy:['host_busy','HOST_BUSY']
};
const recovery={
  new_busy:'unknown_owner',changed_schema:'data_changed',
  damaged_backup:'invalid_backup',broken_restore:'restored_host_unhealthy'
};
const recovered=['crash','timeout','stale','wrong_process','wrong_image','wrong_version','unhealthy','interrupted'];

export function checkLifecycle(r){
  const names=['healthy',...Object.keys(deferrals),...recovered,...Object.keys(recovery)];
  assert.equal(r.schema,1);
  assert.equal(r.scope,'isolated_local_service_with_synthetic_versions');
  assert.equal(r.installed,false);
  assert.equal(r.productionReady,false);
  assert.deepEqual([r.committed,r.rolledBack,r.recoveryRequired,r.deferred],[1,8,4,3]);
  assert.deepEqual(r.cases.map(v=>v.case).sort(),names.sort());
  for(const row of r.cases){
    const name=row.case,old=recovered.includes(name),refused=deferrals[name],unsafe=recovery[name];
    assert.equal(row.phase,old?'rolled_back':refused?'deferred':unsafe?'recovery_required':'committed');
    assert.equal(row.reason,refused?.[0]??unsafe??name);
    assert.equal(row.code,refused?.[1]??(unsafe?'RECOVERY_REQUIRED':'OK'));
    assert.equal(row.healthConfirmed,name==='healthy'||old);
    assert.equal(row.journalReopened,old||!!unsafe);
    assert.equal(row.restoredHostStarted,old||name==='broken_restore');
    assert.equal(row.activeVersion,refused||old||name==='broken_restore'?'v1.0.0':'v1.1.0');
  }
  return r;
}

export async function checkLifecycleFiles(result,dir){
  const r=checkLifecycle(result);
  const json=async (...names)=>JSON.parse(await readFile(join(dir,...names),'utf8'));
  assert.deepEqual(await json('result.json'),r);
  for(const row of r.cases){
    const name=row.case;
    assert.deepEqual(await json(name,'active.json'),{id:'deziro-lab',version:row.activeVersion});
    assert.deepEqual(await json(name,'data.json'),{schema:name==='changed_schema'?2:1,value:'example document'});
    if(row.phase==='deferred'){
      const files=await readdir(join(dir,name));
      assert(!files.includes('journal.json')&&!files.includes('backup.json'));
    }else{
      const journal=await json(name,'journal.json');
      assert.equal(journal.phase,row.phase);
      assert.match(journal.transaction,/^[a-f0-9]{64}$/);
      assert.equal((await json(name,'backup.json')).version,name==='damaged_backup'?'v1.1.0':'v1.0.0');
    }
  }
  return r;
}
