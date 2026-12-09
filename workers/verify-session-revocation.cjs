// SPDX-License-Identifier: Apache-2.0
'use strict';
const assert=require('node:assert/strict');
const fs=require('node:fs'),os=require('node:os'),path=require('node:path');
const {spawnSync}=require('node:child_process');
const state=fs.mkdtempSync(path.join(os.tmpdir(),'headless-revoke-qa-'));
const env={...process.env,XDG_STATE_HOME:state};
const exe=path.resolve('bin/gc-headless');
function cli(args,ok=true){
 const r=spawnSync(exe,args,{env,encoding:'utf8',timeout:65000,maxBuffer:1<<20});
 if(r.error)throw r.error;
 assert.equal(r.status===0,ok,r.stderr);
 if(!ok){assert.equal(r.stdout,'');return r.stderr}
 return JSON.parse(r.stdout)
}
const run=(...args)=>cli(['session',...args]);
try{
 const keys=path.join(state,'keys'),backup=path.join(state,'backup');fs.mkdirSync(keys,{mode:0o700});fs.mkdirSync(backup,{mode:0o700});
 const key=path.join(keys,'key'),other=path.join(keys,'other');run('keygen',key);run('keygen',other);
 const a=run('save','reference','dark','en-GB',key);
 const live=run('run','reference',key);assert.equal(live.result.preferences.dark,true);
 const copy=path.join(backup,'reference.json');run('export','reference',key,copy);
 cli(['session','revoke','reference',a.sha256,other],false);
 cli(['session','revoke','reference','0'.repeat(64),key],false);
 const r=run('revoke','reference',a.sha256,key);assert.equal(r.status,'revoked');
 assert.deepEqual(run('revoke','reference',a.sha256,key),r);
 assert.equal(run('list')[0].revokedAt,r.revokedAt);
 assert.equal(run('verify','reference',key).locallyRevoked,true);
 assert.match(cli(['session','run','reference',key],false),/locally revoked/);
 assert.match(cli(['session','checkpoint','reference',a.sha256,'child',key],false),/locally revoked/);
 assert.match(cli(['session','rotate','reference',a.sha256,'rotated',key,other],false),/locally revoked/);
 run('remove','reference',a.sha256,key);assert.deepEqual(run('list'),[]);
 assert.equal(run('revocations').length,1);
 // Reformat encrypted backup; canonical identity must remain revoked.
 fs.writeFileSync(copy,JSON.stringify(JSON.parse(fs.readFileSync(copy)),null,2));
 const restored=run('import','reference',key,copy);assert.equal(restored.revokedAt,r.revokedAt);
 assert.match(cli(['session','run','reference',key],false),/locally revoked/);
 const ledger=path.join(state,'gc-headless-session-vault','revocations.json');
 assert.equal(fs.statSync(ledger).mode&0o777,0o600);
 const b=run('save','independent','light','en-US',key);
 assert.equal(run('run','independent',key).result.preferences.dark,false);
 fs.writeFileSync(ledger,'{}');
 cli(['session','list'],false);cli(['session','run','independent',key],false);
 assert.equal(cli(['recovery','status']).status,'clear');
 console.log('PASS: live before revocation, idempotent authenticated revocation, execution/derivation denial, removal and reformatted backup restoration still revoked, independent record unaffected, corrupt ledger fails closed');
}finally{fs.rmSync(state,{recursive:true,force:true})}
