// SPDX-License-Identifier: Apache-2.0
'use strict';
const assert=require('node:assert/strict');
const fs=require('node:fs'),os=require('node:os'),path=require('node:path');
const {spawnSync}=require('node:child_process');
const state=fs.mkdtempSync(path.join(os.tmpdir(),'headless-lifecycle-qa-'));
const env={...process.env,XDG_STATE_HOME:state};delete env.DISPLAY;delete env.WAYLAND_DISPLAY;
const exe=path.resolve('bin/gc-headless');
function cli(args,ok=true){
 const r=spawnSync(exe,args,{env,encoding:'utf8',timeout:65000,maxBuffer:1<<20});
 if(r.error)throw r.error;
 assert.equal(r.status===0,ok,r.stderr);
 if(!ok){assert.equal(r.stdout,'');return null}
 return JSON.parse(r.stdout);
}
const run=(...args)=>cli(['session',...args]);
try{
 const keys=path.join(state,'keys'),backup=path.join(state,'backup');fs.mkdirSync(keys,{mode:0o700});fs.mkdirSync(backup,{mode:0o700});
 const old=path.join(keys,'old'),next=path.join(keys,'next');run('keygen',old);run('keygen',next);
 const src=run('save','source','dark','en-GB',old);
 cli(['session','checkpoint','source','0'.repeat(64),'bad',old],false);
 const checkpoint=run('checkpoint','source',src.sha256,'checkpoint',old);
 assert.equal(checkpoint.sourceSha256,src.sha256);
 const check=run('run','checkpoint',old);
 assert.deepEqual(check.result.fixtureState,{before:true,after:true});assert.equal(check.result.preferences.dark,true);
 assert.equal(check.recordSha256,checkpoint.record.sha256);
 cli(['session','checkpoint','source',src.sha256,'checkpoint',old],false);
 cli(['session','checkpoint','checkpoint',checkpoint.record.sha256,'bad',old],false);
 cli(['session','rotate','checkpoint',checkpoint.record.sha256,'same-key',old,old],false);
 cli(['session','rotate','checkpoint','0'.repeat(64),'bad',old,next],false);
 cli(['session','rotate','checkpoint',checkpoint.record.sha256,'bad',next,old],false);
 const rotated=run('rotate','checkpoint',checkpoint.record.sha256,'rotated',old,next);
 assert.notEqual(rotated.record.sha256,checkpoint.record.sha256);
 cli(['session','verify','rotated',old],false);
 cli(['session','rotate','checkpoint',checkpoint.record.sha256,'rotated',old,next],false);
 assert.equal(run('verify','rotated',next).status,'authenticated');
 const observed=run('run','rotated',next);assert.deepEqual(observed.result.fixtureState,{before:true,after:true});assert.equal(observed.result.preferences.locale,'en-GB');
 assert.equal(observed.result.isolation.homeMasked,true);
 const file=path.join(backup,'rotated.json');assert.equal(run('export','rotated',next,file).sha256,rotated.record.sha256);
 run('remove','rotated',rotated.record.sha256,next);
 assert.equal(run('import','rotated',next,file).sha256,rotated.record.sha256);
 assert.deepEqual(run('run','rotated',next).result.fixtureState,{before:true,after:true});
 const rows=run('list');assert.equal(rows.length,3);assert.equal(rows.find(x=>x.name==='source').sha256,src.sha256);assert.equal(rows.find(x=>x.name==='checkpoint').sha256,checkpoint.record.sha256);
 const ordinary=run('run','source',old);assert.equal(ordinary.result.fixtureState,undefined);
 assert.equal(cli(['recovery','status']).status,'clear');
 console.log('PASS: synthetic browser checkpoint, fresh restore, new-key rotation, encrypted backup restore, old records unchanged, invalid derivations rejected');
}finally{fs.rmSync(state,{recursive:true,force:true})}
