// SPDX-License-Identifier: Apache-2.0
'use strict';
const assert=require('node:assert/strict');
const fs=require('node:fs');
const os=require('node:os');
const path=require('node:path');
const {spawnSync}=require('node:child_process');
const dir=fs.mkdtempSync(path.join(os.tmpdir(),'headless-workflow-qa-'));
const exe=path.resolve('bin/gc-headless');
const env={...process.env};delete env.DISPLAY;delete env.WAYLAND_DISPLAY;
function cli(args,ok=true){
 const r=spawnSync(exe,args,{encoding:'utf8',env,timeout:110000,maxBuffer:1<<20});
 if(r.error)throw r.error;
 if(ok)assert.equal(r.status,0,r.stderr);else assert.notEqual(r.status,0);
 return r.stdout?JSON.parse(r.stdout):null;
}
try{
 const isolated='examples/workflows/isolated-check.json';
 assert.equal(cli(['workflow','validate',isolated]).status,'valid');
 const a=cli(['workflow','run',isolated]);assert.equal(a.completed,2);assert.equal(a.status,'succeeded');
 for(const s of a.steps){assert.equal(s.result.isolation.homeMasked,true);assert.equal(s.result.isolation.checkoutHidden,true);assert.equal(s.result.isolation.runtimeReadOnly,true);assert.equal(s.result.state,'verified')}
 const b=cli(['workflow','run','examples/workflows/engine-matrix.json']);assert.equal(b.completed,3);assert.deepEqual(b.steps.map(s=>s.result.engine),['chromium','firefox','webkit']);
 const failure=path.join(dir,'failure.json');
 fs.writeFileSync(failure,JSON.stringify({version:1,policy:'isolated-only',steps:[{id:'deadline',engine:'chromium',profile:'isolated',timeoutMs:250},{id:'never-run',engine:'chromium',profile:'isolated',timeoutMs:15000}]}),{mode:0o600});
 const f=cli(['workflow','run',failure],false);assert.equal(f.status,'failed');assert.equal(f.completed,0);assert.equal(f.steps.length,1);assert.equal(f.steps[0].error,'deadline_exceeded');
 const bad=path.join(dir,'bad.json');fs.writeFileSync(bad,JSON.stringify({version:1,policy:'isolated-only',steps:[{id:'downgrade',engine:'chromium',profile:'standard',timeoutMs:15000}]}));
 assert.equal(cli(['workflow','run',bad],false),null);
 console.log('PASS: two isolated steps, three-engine workflow, forced deadline, stop-on-failure and preflight downgrade rejection');
}finally{fs.rmSync(dir,{recursive:true,force:true})}
