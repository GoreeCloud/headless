// SPDX-License-Identifier: Apache-2.0
'use strict';
// Explicit opt-in runtime verification. No browser downloads, external URLs or real data.
const assert=require('node:assert/strict');
const fs=require('node:fs');
const os=require('node:os');
const path=require('node:path');
const {spawnSync}=require('node:child_process');
const {createHash}=require('node:crypto');
const temp=fs.mkdtempSync(path.join(os.tmpdir(),'headless-qa-'));
const scratch=path.join(temp,'scratch');
fs.mkdirSync(scratch,{mode:0o700});
const env={...process.env,TMPDIR:scratch};
delete env.DISPLAY; delete env.WAYLAND_DISPLAY;
function cli(args,ok=true){
 const r=spawnSync(path.resolve('bin/gc-headless'),args,{encoding:'utf8',env,timeout:160000,maxBuffer:1024*1024});
 if(r.error)throw r.error;
 if(!ok){assert.notEqual(r.status,0);assert.equal(r.stdout,'');return}
 assert.equal(r.status,0,r.stderr);return JSON.parse(r.stdout);
}
function artifact(engine,format){
 const out=path.join(temp,engine+'.'+format);
 const r=cli(['fixture','--engine',engine,'--format',format,'--output',out]);
 const data=fs.readFileSync(out);
 assert.equal(r.state,'verified');assert.equal(r.bytes,data.length);assert.equal(r.sha256,createHash('sha256').update(data).digest('hex'));
 assert.equal(fs.statSync(out).mode & 0o777,0o600);
 if(format==='png'){assert.deepEqual(data.subarray(0,8),Buffer.from([137,80,78,71,13,10,26,10]));assert.equal(data.readUInt32BE(16),800);assert.equal(data.readUInt32BE(20),600)}
 else assert.equal(data.subarray(0,5).toString(),'%PDF-');
 cli(['fixture','--engine',engine,'--format',format,'--output',out],false);
 assert.equal(createHash('sha256').update(fs.readFileSync(out)).digest('hex'),r.sha256);
 console.log(engine,format,r.bytes,r.sha256);
}
try{
 const rows=cli(['matrix']);
 assert.deepEqual(rows.map(r=>r.engine),['chromium','firefox','webkit']);
 for(const r of rows){assert.equal(r.before,'ready');assert.equal(r.state,'verified');assert.equal(r.scope,'fixed-fixture-only');assert.ok(r.browserVersion)}
 console.log(JSON.stringify(rows));
 for(const engine of ['chromium','firefox','webkit'])artifact(engine,'png');
 artifact('chromium','pdf');
 cli(['fixture','--engine','webkit','--format','pdf','--output',path.join(temp,'unsupported.pdf')],false);
 assert.equal(fs.existsSync(path.join(temp,'unsupported.pdf')),false);
 assert.deepEqual(fs.readdirSync(scratch),[]);
 console.log('PASS: engine matrix, artifact integrity and dimensions, exclusive outputs, unsupported format, scratch cleanup');
}finally{fs.rmSync(temp,{recursive:true,force:true})}
