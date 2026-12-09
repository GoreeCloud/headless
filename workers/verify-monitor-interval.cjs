// SPDX-License-Identifier: Apache-2.0
'use strict';
const assert=require('node:assert/strict');
const fs=require('node:fs');
const os=require('node:os');
const path=require('node:path');
const {spawn,spawnSync}=require('node:child_process');
const {once}=require('node:events');
const dir=fs.mkdtempSync(path.join(os.tmpdir(),'headless-monitor-interval-'));
const env={...process.env,XDG_STATE_HOME:dir};delete env.DISPLAY;delete env.WAYLAND_DISPLAY;
const exe=path.resolve('bin/gc-headless');
function cli(args){const r=spawnSync(exe,args,{env,encoding:'utf8',timeout:90000,maxBuffer:1<<20});if(r.error)throw r.error;assert.equal(r.status,0,r.stderr);return JSON.parse(r.stdout)}
(async()=>{
 let child,exited,clean=false;
 try{
  const b=cli(['library','capture-baseline','reference','chromium','isolated']);
  cli(['monitor','configure','reference','60','1']);
  child=spawn(exe,['monitor','run'],{env,stdio:['ignore','pipe','pipe']});child.stderr.resume();exited=once(child,'exit');
  const rows=[];let buffer='';
  const timeout=setTimeout(()=>child.kill('SIGTERM'),100000);timeout.unref();
  try{
   for await(const chunk of child.stdout){
    buffer+=chunk;
    while(buffer.includes('\n')){
     const i=buffer.indexOf('\n'),line=buffer.slice(0,i);buffer=buffer.slice(i+1);
     const r=JSON.parse(line);if(r.status==='not_due')continue;
     assert.equal(r.status,'passed');assert.ok(r.visual.changedPixels<=48);rows.push(r);
     console.log('Observed check '+rows.length+': '+r.at+', changed pixels '+r.visual.changedPixels);
     if(rows.length===2){child.kill('SIGTERM');break}
    }
    if(rows.length===2)break
   }
  }finally{clearTimeout(timeout)}
  const [code]=await exited;assert.equal(code,0);child=null;
  assert.equal(rows.length,2);
  const elapsed=Date.parse(rows[1].at)-Date.parse(rows[0].at);assert.ok(elapsed>=60000&&elapsed<90000);
  const state=cli(['monitor','status']);assert.equal(state.history.length,2);assert.equal(cli(['monitor','once']).status,'not_due');assert.equal(cli(['library','list'])[0].sha256,b.sha256);assert.equal(cli(['recovery','status']).status,'clear');
  clean=true;console.log(JSON.stringify({checks:2,elapsedMs:elapsed,history:state.history.length,baselineUnchanged:true}));
 }finally{if(child){child.kill('SIGTERM');await exited}if(clean)fs.rmSync(dir,{recursive:true,force:true});else console.error('Preserved test-only state: '+dir)}
})().catch(e=>{console.error(e);process.exitCode=1});
