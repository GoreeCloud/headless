// SPDX-License-Identifier: Apache-2.0
'use strict';
const assert=require('node:assert/strict');
const fs=require('node:fs'),os=require('node:os'),path=require('node:path');
const {spawnSync}=require('node:child_process');
const state=fs.mkdtempSync(path.join(os.tmpdir(),'headless-session-worker-'));
const env={...process.env,XDG_STATE_HOME:state};delete env.DISPLAY;delete env.WAYLAND_DISPLAY;
const exe=path.resolve('bin/gc-headless');
function cli(args,ok=true){
 const r=spawnSync(exe,args,{env,encoding:'utf8',timeout:65000,maxBuffer:1<<20});
 if(r.error)throw r.error;
 assert.equal(r.status===0,ok,r.stderr);
 if(!ok){assert.equal(r.stdout,'');return null}
 return JSON.parse(r.stdout);
}
try{
 const dir=path.join(state,'keys');fs.mkdirSync(dir,{mode:0o700});
 const key=path.join(dir,'key'),wrong=path.join(dir,'wrong');
 cli(['session','keygen',key]);cli(['session','keygen',wrong]);
 const records=[];
 for(const [name,theme,locale] of [['night','dark','en-GB'],['day','light','en-US'],['default','system','en-US']]){
  const saved=cli(['session','save',name,theme,locale,key]);records.push(saved);
  const checked=cli(['session','run',name,key]);
  assert.equal(checked.recordSha256,saved.sha256);
  assert.equal(checked.result.state,'verified');assert.equal(checked.result.isolation.homeMasked,true);
  assert.equal(checked.result.preferences.theme,theme);assert.equal(checked.result.preferences.locale,locale);
  if(theme!=='system')assert.equal(checked.result.preferences.dark,theme==='dark');
  assert.equal(checked.result.artifact,undefined);
  console.log(JSON.stringify({name,preferences:checked.result.preferences,isolated:checked.result.isolation.network}));
 }
 cli(['session','run','night',wrong],false);
 const repeat=cli(['session','run','night',key]);assert.equal(repeat.recordSha256,records[0].sha256);assert.equal(repeat.result.preferences.dark,true);
 const unchanged=cli(['session','list']);for(const r of records)assert.equal(unchanged.find(x=>x.name===r.name).sha256,r.sha256);
 const ordinary=cli(['fixture','--isolated']);assert.equal(ordinary.preferences,undefined);
 assert.equal(cli(['recovery','status']).status,'clear');
 console.log('PASS: actual isolated Chromium preferences, repeat continuity, wrong-key refusal, immutable records and ordinary fixture unchanged');
}finally{fs.rmSync(state,{recursive:true,force:true})}
