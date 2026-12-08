// SPDX-License-Identifier: Apache-2.0
'use strict';
const assert=require('node:assert/strict');
const fs=require('node:fs');
const path=require('node:path');
const os=require('node:os');
const {spawnSync}=require('node:child_process');
const dir=fs.mkdtempSync(path.join(os.tmpdir(),'headless-library-qa-'));
const env={...process.env,XDG_STATE_HOME:dir};delete env.DISPLAY;delete env.WAYLAND_DISPLAY;
const exe=path.resolve('bin/gc-headless');
function cli(args,ok=true){
 const r=spawnSync(exe,args,{env,encoding:'utf8',timeout:110000,maxBuffer:1<<20});
 if(r.error)throw r.error;
 if(ok)assert.equal(r.status,0,r.stderr);else assert.notEqual(r.status,0);
 return r.stdout?JSON.parse(r.stdout):null;
}
try{
 const run=(...args)=>cli(['library',...args]);
 assert.deepEqual(run('list'),[]);
 const w=run('save-workflow','isolated-check','examples/workflows/isolated-check.json');
 assert.equal(w.steps,2);
 assert.equal(run('show-workflow','isolated-check').policy,'isolated-only');
 const result=run('run-workflow','isolated-check');assert.equal(result.completed,2);assert.equal(result.status,'succeeded');
 cli(['library','save-workflow','isolated-check','examples/workflows/engine-matrix.json'],false);
 const b=run('capture-baseline','chromium-reference','chromium','isolated');
 assert.equal(b.profile,'isolated');assert.equal(b.engine,'chromium');
 const rows=run('list');assert.equal(rows.length,2);assert.equal(rows.find(x=>x.kind==='baseline').sha256,b.sha256);
 const checked=run('check-baseline','chromium-reference','1');assert.equal(checked.status,'passed');assert.equal(checked.semanticChanged,false);assert.ok(checked.visual.changedPixels<=48);
 assert.equal(run('list').find(x=>x.kind==='baseline').sha256,b.sha256);
 cli(['library','remove','baseline','chromium-reference','0'.repeat(64)],false);
 assert.equal(run('list').length,2);
 const root=path.join(dir,'gc-headless-library');
 assert.equal(fs.statSync(root).mode&0o777,0o700);
 for(const file of fs.readdirSync(root))assert.equal(fs.statSync(path.join(root,file)).mode&0o777,0o600);
 run('remove','baseline','chromium-reference',b.sha256);run('remove','workflow','isolated-check',w.sha256);
 assert.deepEqual(run('list'),[]);
 assert.equal(cli(['recovery','status']).status,'clear');
 console.log(JSON.stringify({workflowSteps:result.completed,baselineEngine:b.engine,browserVersion:b.browserVersion,changedPixels:checked.visual.changedPixels,semanticChanged:checked.semanticChanged}));
 console.log('PASS: persistent immutable records across CLI processes, real isolated workflow, baseline capture and fresh check, digest-bound removal, permissions and recovery');
}finally{fs.rmSync(dir,{recursive:true,force:true})}
