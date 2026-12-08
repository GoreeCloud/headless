// SPDX-License-Identifier: Apache-2.0
'use strict';
const assert=require('node:assert/strict');
const fs=require('node:fs');
const os=require('node:os');
const path=require('node:path');
const {spawn,spawnSync}=require('node:child_process');
const {once}=require('node:events');
const {createHash}=require('node:crypto');
const {setTimeout:delay}=require('node:timers/promises');
(async()=>{
 const exe=path.resolve('bin/gc-headless');
 const env={...process.env};delete env.DISPLAY;delete env.WAYLAND_DISPLAY;
 const isolated=process.argv.includes('--isolated');
 const child=spawn(exe,isolated?['serve','--policy','isolated-only']:['serve'],{env,stdio:['ignore','pipe','pipe']});
 const exit=once(child,'exit');let info,dir;
 const temp=fs.mkdtempSync(path.join(os.tmpdir(),'headless-client-'));
 try{
  let line='';
  for await(const chunk of child.stdout){line+=chunk; if(line.includes('\n')){info=JSON.parse(line.split('\n')[0]);break}}
  assert.ok(info);dir=path.dirname(info.socket);
  function cli(args,ok=true){
   const r=spawnSync(exe,['client','--runtime',dir,...args],{env,encoding:'utf8',timeout:15000});
   if(r.error)throw r.error;
   if(!ok){assert.notEqual(r.status,0);return}
   assert.equal(r.status,0,r.stderr);return JSON.parse(r.stdout)
  }
  assert.equal(cli(['health']).status,'ready');
  assert.equal(cli(['engines']).length,4);
  let v=cli(['overview']);assert.equal(v.active,0);assert.equal(v.retained,0);assert.equal(v.accepting,true);
  if(isolated){assert.equal(v.policy,'isolated-only');cli(['submit','--engine','chromium','--format','json'],false);cli(['submit','--profile','isolated','--engine','firefox'],false)}
  for(const [engine,format] of (isolated?[['chromium','pdf']]:[['chromium','pdf'],['firefox','png'],['webkit','png']])){
   const j=cli(['submit','--engine',engine,'--format',format,...(isolated?['--profile','isolated']:[])]);
   const deadline=Date.now()+55000;let done;
   for(;;){done=cli(['job',j.id]);if(done.finished)break;if(Date.now()>deadline)throw Error('job timeout');await delay(60)}
   assert.equal(done.state,'succeeded',JSON.stringify(done));
   if(isolated){assert.equal(done.profile,'isolated');assert.equal(done.result.isolation.rootReadOnly,true);assert.equal(done.result.isolation.homePrivateTmpfs,true);assert.equal(done.result.isolation.checkoutHidden,true);assert.equal(done.result.isolation.homeMasked,true);assert.equal(done.result.isolation.runtimeReadOnly,true);assert.equal(done.result.isolation.scratchWritable,true)}
   v=cli(['overview']);assert.equal(v.active,0);assert.equal(v.retained,1);assert.equal(v.jobs[0].id,j.id);
   const out=path.join(temp,engine+'.'+format);
   const receipt=cli(['download',j.id,out]);
   const b=fs.readFileSync(out);assert.equal(receipt.bytes,b.length);assert.equal(receipt.sha256,createHash('sha256').update(b).digest('hex'));
   assert.equal(fs.statSync(out).mode&0o777,0o600);
   cli(['download',j.id,out],false);
   cli(['delete',j.id]);assert.equal(cli(['overview']).retained,0);
   console.log(engine,format,'client verified',receipt.bytes,receipt.sha256);
  }
  cli(['job','../health'],false);
  console.log('PASS: native client, overview, '+(isolated?'isolated Chromium receipt and downgrade rejection':'three real jobs')+', artifact integrity, exclusive output, removal');
 }finally{child.kill('SIGTERM');const [code]=await exit;assert.equal(code,0);if(dir)assert.equal(fs.existsSync(dir),false);fs.rmSync(temp,{recursive:true,force:true})}
})().catch(e=>{console.error(e);process.exitCode=1});
