// SPDX-License-Identifier: Apache-2.0
'use strict';
// Deliberately interrupted, synthetic isolated worker. Test-owned state only.
const assert=require('node:assert/strict');
const fs=require('node:fs');
const os=require('node:os');
const path=require('node:path');
const {spawn,spawnSync}=require('node:child_process');
const {once}=require('node:events');
const {setTimeout:delay}=require('node:timers/promises');
(async()=>{
 const base=fs.mkdtempSync(path.join(os.tmpdir(),'headless-recovery-qa-'));
 const scratch=path.join(base,'scratch');fs.mkdirSync(scratch,{mode:0o700});
 const env={...process.env,XDG_STATE_HOME:base,TMPDIR:scratch};
 delete env.DISPLAY;delete env.WAYLAND_DISPLAY;
 const exe=path.resolve('bin/gc-headless');
 const marker=path.join(base,'gc-headless-recovery','pending.json');
 let child,unit,clean=false;
 function cli(args,ok=true){
  const r=spawnSync(exe,args,{env,encoding:'utf8',timeout:15000});
  if(r.error)throw r.error;
  if(ok){assert.equal(r.status,0,r.stderr);return JSON.parse(r.stdout)}
  assert.notEqual(r.status,0);return r.stderr
 }
 function systemctl(...args){return spawnSync('/usr/bin/systemctl',['--user',...args],{encoding:'utf8',timeout:10000})}
 try{
  assert.equal(cli(['recovery','status']).status,'clear');
  child=spawn(exe,['fixture','--isolated'],{env,stdio:'ignore'});
  const exited=once(child,'exit');const deadline=Date.now()+15000;
  for(;;){
   if(fs.existsSync(marker)){
    try{const r=JSON.parse(fs.readFileSync(marker,'utf8'));if(/^gc-headless-fixture-[0-9a-f]{32}\.service$/.test(r.unit)){unit=r.unit;const s=systemctl('show',unit,'--property=ActiveState','--value');if(s.stdout.trim()==='active')break}}catch(e){if(e.code!=='ENOENT'&&!(e instanceof SyntaxError))throw e}
   }
   if(Date.now()>deadline||child.exitCode!==null)throw Error('did not observe active owned isolated worker');
   await delay(15)
  }
  assert.equal(child.kill('SIGKILL'),true);
  const [code,signal]=await exited;assert.equal(signal,'SIGKILL');
  assert.equal(fs.statSync(marker).mode&0o777,0o600);
  const status=cli(['recovery','status']);assert.equal(status.status,'blocked');assert.equal(status.unit,unit);assert.equal(status.previousBoot,false);
  assert.match(cli(['serve','--policy','isolated-only'],false),/pending isolated worker/);
  assert.match(cli(['fixture'],false),/pending isolated worker/);
  assert.match(cli(['recovery','acknowledge-reboot'],false),/same boot/);
  // Stop only the unit created by this test, then confirm absence. Do not clear its record.
  const stopped=systemctl('stop',unit);assert.equal(stopped.status,0,stopped.stderr);
  const observed=systemctl('show',unit,'--property=LoadState','--property=ActiveState','--value');
  assert.match(observed.stdout,/not-found/);assert.match(observed.stdout,/inactive/);
  assert.equal(cli(['recovery','status']).status,'blocked');
  clean=true;
  console.log('PASS: live isolated worker interrupted; durable record survived, restart and standard fixture blocked, same-boot acknowledgement refused; exact test unit stopped');
 }finally{
  if(child&&child.exitCode===null&&child.signalCode===null){child.kill('SIGTERM')}
  if(clean){fs.rmSync(base,{recursive:true,force:true})}else{console.error('Preserved test-only recovery directory:',base)}
 }
})().catch(e=>{console.error(e);process.exitCode=1});
