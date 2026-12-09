// SPDX-License-Identifier: Apache-2.0
'use strict';
const assert=require('node:assert/strict');
const fs=require('node:fs'),os=require('node:os'),path=require('node:path');
const {spawnSync}=require('node:child_process');
const state=fs.mkdtempSync(path.join(os.tmpdir(),'headless-session-qa-'));
const env={...process.env,XDG_STATE_HOME:state};
const exe=path.resolve('bin/gc-headless');
function cli(args,ok=true){
 const r=spawnSync(exe,['session',...args],{env,encoding:'utf8',timeout:10000});
 if(r.error)throw r.error;
 assert.equal(r.status===0,ok,r.stderr);
 return r.stdout?JSON.parse(r.stdout):null;
}
try{
 const keys=path.join(state,'keys'),backup=path.join(state,'backup');
 fs.mkdirSync(keys,{mode:0o700});fs.mkdirSync(backup,{mode:0o700});
 const key=path.join(keys,'key'),wrong=path.join(keys,'wrong'),copy=path.join(backup,'reference.json');
 assert.equal(cli(['keygen',key]).status,'created');cli(['keygen',wrong]);
 assert.equal(fs.statSync(key).mode&0o777,0o600);assert.equal(fs.statSync(key).size,32);
 cli(['keygen',key],false);
 const saved=cli(['save','reference','dark','en-US',key]);
 const p=path.join(state,'gc-headless-session-vault','session-reference.json');
 const bytes=fs.readFileSync(p);assert.equal(fs.statSync(p).mode&0o777,0o600);
 assert.ok(!bytes.includes('dark')&&!bytes.includes('en-US')&&!bytes.includes('chromium'));
 assert.equal(cli(['verify','reference',key]).status,'authenticated');
 cli(['verify','reference',wrong],false);cli(['save','reference','light','en-GB',key],false);
 const exported=cli(['export','reference',key,copy]);assert.equal(exported.sha256,saved.sha256);assert.deepEqual(fs.readFileSync(copy),bytes);
 cli(['export','reference',key,copy],false);cli(['import','reference',key,copy],false);
 cli(['remove','reference',saved.sha256,key]);assert.deepEqual(cli(['list']),[]);
 cli(['import','reference',wrong,copy],false);
 const restored=cli(['import','reference',key,copy]);assert.equal(restored.sha256,saved.sha256);assert.equal(cli(['verify','reference',key]).status,'authenticated');
 const tampered=JSON.parse(bytes);const c=Buffer.from(tampered.ciphertext,'base64');c[c.length-1]^=1;tampered.ciphertext=c.toString('base64');fs.writeFileSync(p,JSON.stringify(tampered));
 cli(['verify','reference',key],false);cli(['remove','reference',saved.sha256,key],false);
 console.log('PASS: separate CLI processes, private random key, ciphertext-only profile, wrong-key/tamper refusal, encrypted backup and restore, no overwrite');
}finally{fs.rmSync(state,{recursive:true,force:true})}
