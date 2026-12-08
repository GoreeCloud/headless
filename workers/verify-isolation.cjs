// SPDX-License-Identifier: Apache-2.0
'use strict';
// Linux user-systemd qualification. Explicit opt-in, no installation or privilege changes.
const assert=require('node:assert/strict');
const fs=require('node:fs');
const path=require('node:path');
const os=require('node:os');
const {spawnSync}=require('node:child_process');
const {createHash}=require('node:crypto');
const env={...process.env};delete env.DISPLAY;delete env.WAYLAND_DISPLAY;
function cli(args,ok=true){
 const r=spawnSync(path.resolve('bin/gc-headless'),args,{env,encoding:'utf8',timeout:65000,maxBuffer:1<<20});
 if(r.error)throw r.error;
 if(!ok){assert.notEqual(r.status,0);assert.equal(r.stdout,'');return r.stderr.trim()}
 assert.equal(r.status,0,r.stderr);return JSON.parse(r.stdout);
}
function units(){
 const r=spawnSync('systemctl',['--user','list-units','--all','--no-legend','--plain','gc-headless-fixture-*.service'],{encoding:'utf8',timeout:10000});
 assert.equal(r.status,0,r.stderr);return r.stdout.trim()
}
const baseline=units();
assert.equal(baseline,'','Do not run concurrently with other isolated Headless jobs');
const dir=fs.mkdtempSync(path.join(os.tmpdir(),'headless-isolation-qa-'));
try{
 for(const format of ['json','png','pdf']){
  const args=['fixture','--isolated','--format',format];
  const file=path.join(dir,'fixture.'+format);
  if(format!=='json')args.push('--output',file);
  const r=cli(args);
  assert.deepEqual(r.isolation,{profile:'systemd-user-masked-home',network:'loopback-only',memoryBytes:805306368,taskLimit:128,cpuQuotaPercent:100,noNewPrivileges:true,rootReadOnly:true,homePrivateTmpfs:true,homeMasked:true,checkoutHidden:true,runtimeReadOnly:true,scratchWritable:true});
  assert.match(r.semantic.before,/status: ready$/);assert.match(r.semantic.after,/status: verified$/);assert.equal(r.trace.length,7);
  assert.equal(r.trace.at(-1).stage,'browser_closed');
  if(format!=='json'){const b=fs.readFileSync(file);assert.equal(createHash('sha256').update(b).digest('hex'),r.sha256)}
  console.log('isolated',format,'passed',r.durationMs,'ms');
  assert.equal(units(),baseline);
 }
 assert.match(cli(['fixture','--isolated','--engine','firefox'],false),/Chromium/);
 const deadline=cli(['fixture','--isolated','--timeout','250ms'],false);
 assert.match(deadline,/deadline|cancel/i);
 assert.equal(units(),baseline);
 console.log('PASS: fail-closed isolated runtime, kernel receipts, artifact integrity, deadline and transient-unit cleanup');
}finally{fs.rmSync(dir,{recursive:true,force:true})}
