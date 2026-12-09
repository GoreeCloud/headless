// SPDX-License-Identifier: Apache-2.0
'use strict';
const assert=require('node:assert/strict');
const fs=require('node:fs'),os=require('node:os'),path=require('node:path');
const {spawn,spawnSync}=require('node:child_process');
const {once}=require('node:events');
const {chromium}=require('playwright-core');
const state=fs.mkdtempSync(path.join(os.tmpdir(),'headless-schedule-qa-'));
const env={...process.env,XDG_STATE_HOME:state};
const exe=path.resolve('bin/gc-headless');
function cli(args,ok=true){const r=spawnSync(exe,args,{env,encoding:'utf8',timeout:90000});if(r.error)throw r.error;if(ok)assert.equal(r.status,0,r.stderr);else assert.notEqual(r.status,0);return r.stdout?JSON.parse(r.stdout):null}
async function start(args){const child=spawn(exe,args,{env,stdio:['ignore','pipe','pipe']});const exited=once(child,'exit');child.stderr.resume();let line='';for await(const c of child.stdout){line+=c;if(line.includes('\n'))return{child,exited,info:JSON.parse(line.split('\n')[0])}}throw Error('startup failed')}
async function stop(p){if(p){p.child.kill('SIGTERM');assert.equal((await p.exited)[0],0)}}
(async()=>{
 let service,bridge,browser,clean=false;
 try{
  cli(['library','capture-baseline','reference','chromium','isolated']);
  cli(['monitor','configure','reference','600','1']);
  service=await start(['serve','--policy','isolated-only']);
  bridge=await start(['console','--runtime',path.dirname(service.info.socket)]);
  const {url,pairingFile}=bridge.info,token=fs.readFileSync(pairingFile,'utf8');
  const headers={Authorization:'Bearer '+token,Origin:url,'Content-Type':'application/json'};
  const post=(body,h=headers)=>fetch(url+'/console/schedules',{method:'POST',headers:h,body:JSON.stringify(body)});
  assert.equal((await fetch(url+'/console/schedules')).status,401);
  assert.equal((await post({action:'pause',name:'alpha'},{...headers,Origin:'https://example.com'})).status,403);
  assert.equal((await post({action:'run',name:'alpha'})).status,400);
  assert.equal((await post({action:'configure',name:'../bad',baseline:'reference',intervalSeconds:60})).status,400);
  browser=await chromium.launch({headless:true,chromiumSandbox:true,timeout:20000});
  const ctx=await browser.newContext({viewport:{width:1280,height:900}}),page=await ctx.newPage(),errors=[];
  page.on('pageerror',e=>errors.push(e.message));
  await page.goto(url);await page.getByLabel('Pairing code').fill(token);await page.getByRole('button',{name:'Connect',exact:true}).click();
  await page.getByRole('button',{name:'Open schedules'}).click();
  await page.getByLabel('Schedule baseline').selectOption('reference');
  await page.getByLabel('Schedule interval').fill('60');
  await page.getByLabel('Schedule threshold').fill('1');
  for(const n of ['alpha','beta']){
   await page.getByLabel('Schedule name').fill(n);
   await page.getByRole('button',{name:'Create schedule'}).click();
   await page.getByRole('button',{name:'Pause '+n,exact:true}).waitFor();
  }
  assert.equal((await post({action:'interval',name:'alpha',intervalSeconds:120})).status,409);
  await page.getByRole('button',{name:'Pause alpha',exact:true}).click();
  await page.getByLabel('Interval for alpha').fill('120');
  await page.getByRole('button',{name:'Save interval'}).click();
  await page.getByText('reference · Paused · 120s interval',{exact:true}).waitFor();
  assert.equal(cli(['monitor','named','alpha','once']).status,'paused');
  const check=cli(['monitor','named','beta','once']);assert.equal(check.status,'passed');assert.ok(check.visual.changedPixels<=48);
  await page.getByRole('button',{name:'Refresh schedules'}).click();
  await page.getByText('1 retained observations · No active change episode',{exact:true}).waitFor();
  await page.getByRole('button',{name:'Resume alpha',exact:true}).click();
  await page.getByText('reference · Configured · 120s interval',{exact:true}).waitFor();
  const rows=cli(['monitor','list']);assert.equal(rows.length,3);assert.equal(rows.find(r=>r.name==='alpha').state.intervalSeconds,120);assert.equal(rows.find(r=>r.name==='beta').state.history.length,1);assert.equal(rows.find(r=>r.name==='').state.intervalSeconds,600);
  for(let i=0;i<6;i++)cli(['monitor','named','extra-'+i,'configure','reference','300','0']);
  cli(['monitor','named','overflow','configure','reference','300','0'],false);
  assert.equal(cli(['monitor','list']).length,9);
  // Seed only this test's synthetic state with durable pending and accepted receipts.
  // The production writer remains the only normal way to create events.
  const file=path.join(state,'gc-headless-monitor','schedule-alpha.json');
  const envelope=JSON.parse(fs.readFileSync(file,'utf8')),payload=JSON.parse(Buffer.from(envelope.payload,'base64').toString());
  payload.outbox=[{id:'a'.repeat(32),event:'changed'},{id:'b'.repeat(32),event:'recovered',topic:'test'}];
  payload.accepted=[{id:'c'.repeat(32),topic:'test',cursor:17,at:'2026-12-08T12:00:00Z'}];
  const raw=Buffer.from(JSON.stringify(payload));envelope.payload=raw.toString('base64');envelope.sha256=require('node:crypto').createHash('sha256').update(raw).digest('hex');fs.writeFileSync(file,JSON.stringify(envelope));
  await page.getByRole('button',{name:'Refresh schedules'}).click();
  await page.getByText('Notification outbox · 2/64 pending',{exact:true}).click();
  await page.getByText('Event key: headless-'+'a'.repeat(32),{exact:true}).waitFor();
  await page.getByText('Destination not yet pinned',{exact:true}).waitFor();
  await page.getByText('Pinned topic: test',{exact:true}).waitFor();
  await page.getByText('Accepted · Cursor 17',{exact:true}).waitFor();
  assert.equal((await post({action:'publish',name:'alpha'})).status,400);
  payload.outbox=Array.from({length:64},(_,i)=>({id:(i+1).toString(16).padStart(32,'0'),event:'changed'}));
  const full=Buffer.from(JSON.stringify(payload));envelope.payload=full.toString('base64');envelope.sha256=require('node:crypto').createHash('sha256').update(full).digest('hex');fs.writeFileSync(file,JSON.stringify(envelope));
  await page.getByRole('button',{name:'Refresh schedules'}).click();
  await page.getByText('Outbox full. Further checks are blocked until pending events are published.',{exact:true}).waitFor();
  assert.equal(cli(['recovery','status']).status,'clear');
  await page.setViewportSize({width:390,height:844});assert.ok(await page.evaluate(()=>document.documentElement.scrollWidth<=innerWidth));assert.deepEqual(errors,[]);
  await ctx.close();clean=true;
  console.log('PASS: authenticated graphical schedules, legacy compatibility, named check, pause/edit/resume, independent history, eight-name limit, auth/origin, mobile viewport, pending/accepted outbox and full capacity warning');
 }finally{if(browser)await browser.close();await stop(bridge);await stop(service);if(clean)fs.rmSync(state,{recursive:true,force:true});else console.error('Preserved test state:',state)}
})().catch(e=>{console.error(e);process.exitCode=1});
