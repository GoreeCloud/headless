// SPDX-License-Identifier: Apache-2.0
'use strict';
const assert=require('node:assert/strict');
const fs=require('node:fs'),os=require('node:os'),path=require('node:path');
const {spawnSync}=require('node:child_process');
const state=fs.mkdtempSync(path.join(os.tmpdir(),'headless-dispatch-qa-'));
const env={...process.env,XDG_STATE_HOME:state};
const exe=path.resolve('bin/gc-headless');
function cli(args){const r=spawnSync(exe,args,{env,encoding:'utf8',timeout:100000});if(r.error)throw r.error;assert.equal(r.status,0,r.stderr);return r.stdout.trim().split('\n').map(JSON.parse)}
let clean=false;
try{
 const baseline=cli(['library','capture-baseline','reference','chromium','isolated'])[0];
 for(const n of ['alpha','beta','paused'])cli(['monitor','named',n,'configure','reference','60','1']);
 cli(['monitor','named','paused','pause']);
 const rows=cli(['monitor','dispatch','once']);
 assert.equal(rows.length,2);assert.deepEqual(rows.map(r=>r.schedule),['alpha','beta']);
 assert.ok(rows.every(r=>r.check.status==='passed'&&r.check.visual.changedPixels<=48));
 assert.equal(cli(['monitor','dispatch','once'])[0].status,'no_due_schedules');
 const list=cli(['monitor','list'])[0];assert.equal(list.find(r=>r.name==='paused').state.history.length,0);
 assert.ok(list.filter(r=>r.name!=='paused').every(r=>r.state.history.length===1));
 assert.deepEqual(cli(['monitor','named','alpha','outbox'])[0].pending,[]);
 assert.equal(cli(['library','list'])[0][0].sha256,baseline.sha256);
 assert.equal(cli(['recovery','status'])[0].status,'clear');
 clean=true;console.log(JSON.stringify(rows.map(r=>({schedule:r.schedule,status:r.check.status,pixels:r.check.visual.changedPixels}))));
 console.log('PASS: real sequential due checks, paused skip, independent history, restart not due, baseline unchanged');
}finally{if(clean)fs.rmSync(state,{recursive:true,force:true});else console.error('Preserved test-only state:',state)}
