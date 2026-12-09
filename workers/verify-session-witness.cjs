// SPDX-License-Identifier: Apache-2.0
'use strict';
const assert=require('node:assert/strict');
const fs=require('node:fs'),os=require('node:os'),path=require('node:path');
const {spawnSync}=require('node:child_process');
const state=fs.mkdtempSync(path.join(os.tmpdir(),'headless-witness-qa-'));
const env={...process.env,XDG_STATE_HOME:state};
const exe=path.resolve('bin/gc-headless');
function cli(args,ok=true){const r=spawnSync(exe,args,{env,encoding:'utf8',timeout:65000,maxBuffer:1<<20});if(r.error)throw r.error;assert.equal(r.status===0,ok,r.stderr);return ok?JSON.parse(r.stdout):r.stderr}
const run=(...args)=>cli(['session',...args]);
try{
 const keys=path.join(state,'keys');fs.mkdirSync(keys,{mode:0o700});const key=path.join(keys,'key');run('keygen',key);
 const a=run('save','alpha','dark','en-US',key),b=run('save','beta','light','en-GB',key);
 const p=path.join(state,'gc-headless-session-vault','revocations.json');
 assert.equal(run('run','beta',key).result.preferences.dark,false);
 run('revoke','alpha',a.sha256,key);const old=fs.readFileSync(p);
 run('revoke','beta',b.sha256,key);
 let status=run('witness','status');assert.equal(status.status,'consistent');assert.equal(status.witnessCount,2);
 fs.writeFileSync(p,old);
 assert.match(cli(['session','run','beta',key],false),/differs from witness/);
 assert.equal(run('witness','status').status,'blocked');
 cli(['session','witness','recover','0'.repeat(64)],false);
 run('witness','recover',status.witnessSha256);
 assert.match(cli(['session','run','beta',key],false),/locally revoked/);
 fs.unlinkSync(p);
 assert.match(cli(['session','run','alpha',key],false),/differs from witness/);
 run('witness','recover',status.witnessSha256);
 assert.equal(run('verify','alpha',key).locallyRevoked,true);
 assert.equal(run('verify','beta',key).locallyRevoked,true);
 assert.equal(run('witness','status').status,'consistent');
 assert.equal(cli(['recovery','status']).status,'clear');
 console.log('PASS: live pre-revocation run, stale/missing ledger denial, digest-bound witness recovery, both revocations preserved');
}finally{fs.rmSync(state,{recursive:true,force:true})}
