// SPDX-License-Identifier: Apache-2.0
'use strict';
const assert=require('node:assert/strict');
const fs=require('node:fs'),os=require('node:os'),path=require('node:path'),crypto=require('node:crypto');
const {spawnSync}=require('node:child_process');
const state=fs.mkdtempSync(path.join(os.tmpdir(),'headless-anchor-qa-'));
const env={...process.env,XDG_STATE_HOME:state};
const exe=path.resolve('bin/gc-headless');
function cli(args,ok=true){const r=spawnSync(exe,args,{env,encoding:'utf8',timeout:65000,maxBuffer:1<<20});if(r.error)throw r.error;assert.equal(r.status===0,ok,r.stderr);return ok?JSON.parse(r.stdout):r.stderr}
const run=(...args)=>cli(['session',...args]);
try{
 const keys=path.join(state,'keys'),external=path.join(state,'external-anchor'),backup=path.join(state,'backup');for(const p of [keys,external,backup])fs.mkdirSync(p,{mode:0o700});
 const key=path.join(keys,'key'),next=path.join(keys,'next');run('keygen',key);run('keygen',next);
 const a=run('save','alpha','dark','en-US',key),b=run('save','beta','light','en-GB',key),c=run('save','reference','dark','en-GB',key);
 run('revoke','alpha',a.sha256,key);
 const early=path.join(external,'early.json'),e=run('anchor','export',early);
 const primary=path.join(state,'gc-headless-session-vault','revocations.json'),witness=path.join(state,'gc-headless-revocation-witness','002.json'),old=fs.readFileSync(primary);
 run('revoke','beta',b.sha256,key);
 const current=path.join(external,'current.json'),h=run('anchor','export',current),latest=fs.readFileSync(primary),generation=fs.readFileSync(witness);
 assert.equal(run('anchor','verify',early,e.anchorSha256).currentCount,2);
 assert.equal(run('anchor','verify',current,h.anchorSha256).anchorCount,2);
 cli(['session','anchor','export',current],false);
 cli(['session','anchor','verify',current,'0'.repeat(64)],false);
 assert.equal(run('run','reference',key,current,h.anchorSha256).result.preferences.dark,true);
 fs.writeFileSync(primary,old);fs.unlinkSync(witness);
 assert.equal(run('witness','status').status,'consistent');
 assert.match(cli(['session','run','reference',key,current,h.anchorSha256],false),/older than external anchor/);
 assert.match(cli(['session','anchor','verify',current,h.anchorSha256],false),/older than external anchor/);
 fs.writeFileSync(witness,generation,{mode:0o600});fs.writeFileSync(primary,latest);
 assert.equal(run('anchor','verify',current,h.anchorSha256).currentCount,2);
 const d=run('checkpoint','reference',c.sha256,'checkpoint',key).record;
 const r=run('rotate','checkpoint',d.sha256,'rotated',key,next).record;
 assert.equal(run('run','rotated',next,current,h.anchorSha256).result.fixtureState.before,true);
 const file=path.join(backup,'rotated.json');run('export','rotated',next,file);run('remove','rotated',r.sha256,next);run('import','rotated',next,file);
 const events=run('evidence','rotated',next);
 assert.deepEqual(events.map(x=>x.action),['rotate','run','export','remove','import']);
 assert.equal(events[0].relatedSha256,d.sha256);
 cli(['session','evidence','rotated',key],false);
 const evidenceDir=path.join(state,'gc-headless-session-evidence');
 const name=fs.readdirSync(evidenceDir).find(n=>JSON.parse(fs.readFileSync(path.join(evidenceDir,n))).identity===events[0].recordIdentity||JSON.parse(fs.readFileSync(path.join(evidenceDir,n))).recordIdentity===events[0].recordIdentity);
 assert.ok(name);
 const event=JSON.parse(fs.readFileSync(path.join(evidenceDir,name)));event.action=event.action==='run'?'save':'run';
 const raw=JSON.stringify(event),changed=crypto.createHash('sha256').update(raw).digest('hex')+'.json';
 fs.writeFileSync(path.join(evidenceDir,changed),raw,{mode:0o600});fs.unlinkSync(path.join(evidenceDir,name));
 assert.match(cli(['session','evidence','rotated',next],false),/authentication failed/);
 assert.equal(cli(['recovery','status']).status,'clear');
 console.log('PASS: guarded isolated launch, consistent dual-copy rollback refused with retained anchor, valid later prefix, rotation/checkpoint and encrypted recovery receipts, wrong key and forged receipt refusal');
}finally{fs.rmSync(state,{recursive:true,force:true})}
