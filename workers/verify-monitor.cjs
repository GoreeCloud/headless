// SPDX-License-Identifier: Apache-2.0
'use strict';
const assert=require('node:assert/strict');
const fs=require('node:fs');
const os=require('node:os');
const path=require('node:path');
const {spawn,spawnSync}=require('node:child_process');
const {once}=require('node:events');
const dir=fs.mkdtempSync(path.join(os.tmpdir(),'headless-monitor-qa-'));
const env={...process.env,XDG_STATE_HOME:dir};delete env.DISPLAY;delete env.WAYLAND_DISPLAY;
const exe=path.resolve('bin/gc-headless');
function cli(args,ok=true){
 const r=spawnSync(exe,args,{env,encoding:'utf8',timeout:90000,maxBuffer:1<<20});
 if(r.error)throw r.error;
 if(ok)assert.equal(r.status,0,r.stderr);else assert.notEqual(r.status,0);
 return r.stdout?JSON.parse(r.stdout):null;
}
(async()=>{
 let proc,clean=false;
 try{
  assert.equal(cli(['monitor','status']).status,'unconfigured');
  const b=cli(['library','capture-baseline','reference','chromium','isolated']);
  const initial=cli(['monitor','configure','reference','60','1']);assert.equal(initial.baselineSha256,b.sha256);
  cli(['monitor','configure','reference','60','0'],false);
  cli(['monitor','configure','reference','1','0'],false);
  proc=spawn(exe,['monitor','run'],{env,stdio:['ignore','pipe','pipe']});proc.stderr.resume();
  const exited=once(proc,'exit');
  const r=await Promise.race([(async()=>{let text='';for await(const c of proc.stdout){text+=c;if(text.includes('\n'))return JSON.parse(text.split('\n')[0])}throw Error('runner ended')})(),new Promise((_,reject)=>{const t=setTimeout(()=>reject(Error('runner timeout')),60000);t.unref()})]);
  assert.equal(r.status,'passed');assert.ok(r.visual.changedPixels<=48);assert.equal(r.semanticChanged||false,false);
  proc.kill('SIGTERM');const [exit]=await exited;assert.equal(exit,0);proc=null;
  const state=cli(['monitor','status']);assert.equal(state.history.length,1);assert.equal(state.history[0].status,'passed');
  assert.equal(cli(['monitor','once']).status,'not_due');assert.equal(cli(['monitor','status']).history.length,1);
  assert.deepEqual(cli(['monitor','events','test']),[]);
  assert.equal(cli(['monitor','pause']).paused,true);
  assert.equal(cli(['monitor','once']).status,'paused');
  assert.equal(cli(['monitor','run']).status,'paused');
  assert.equal(cli(['monitor','resume']).paused,false);
  assert.equal(cli(['monitor','once']).status,'not_due');
  assert.equal(cli(['monitor','status']).history.length,1);

  assert.equal(fs.statSync(path.join(dir,'gc-headless-monitor','state.json')).mode&0o777,0o600);
  assert.equal(cli(['library','list'])[0].sha256,b.sha256);
  assert.equal(cli(['recovery','status']).status,'clear');
  clean=true;
  console.log(JSON.stringify({status:r.status,changedPixels:r.visual.changedPixels,history:state.history.length,nextDue:state.nextDue}));
  console.log('PASS: actual foreground monitor, isolated fixture, persistent history, restart not-due, unchanged baseline, no false event and clean recovery');
 }finally{if(proc){proc.kill('SIGTERM');await once(proc,'exit')}if(clean)fs.rmSync(dir,{recursive:true,force:true});else console.error('Preserved test-only state:',dir)}
})().catch(e=>{console.error(e);process.exitCode=1});
