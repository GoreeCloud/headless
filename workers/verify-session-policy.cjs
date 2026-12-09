// SPDX-License-Identifier: Apache-2.0
'use strict';
const assert=require('node:assert/strict');
const fs=require('node:fs'),os=require('node:os'),path=require('node:path');
const {spawn,spawnSync}=require('node:child_process');
const {once}=require('node:events');
const {chromium}=require('playwright-core');
const state=fs.mkdtempSync(path.join(os.tmpdir(),'headless-session-policy-'));
const env={...process.env,XDG_STATE_HOME:state};
const exe=path.resolve('bin/gc-headless');
function cli(args,ok=true){
 const r=spawnSync(exe,args,{env,encoding:'utf8',timeout:65000,maxBuffer:1<<20});
 if(r.error)throw r.error;
 assert.equal(r.status===0,ok,r.stderr);
 if(!ok){assert.equal(r.stdout,'');return r.stderr}
 return JSON.parse(r.stdout);
}
const run=(...args)=>cli(['session',...args]);
async function start(args){
 const child=spawn(exe,args,{env,stdio:['ignore','pipe','pipe']});const exited=once(child,'exit');child.stderr.resume();let line='';
 for await(const c of child.stdout){line+=c;if(line.includes('\n'))return {child,exited,info:JSON.parse(line.split('\n')[0])}}
 throw Error('startup failed')
}
async function stop(p){if(p){p.child.kill('SIGTERM');assert.equal((await p.exited)[0],0)}}
(async()=>{
 let service,bridge,browser,clean=false;
 try{
  const keys=path.join(state,'keys'),backups=path.join(state,'backup');fs.mkdirSync(keys,{mode:0o700});fs.mkdirSync(backups,{mode:0o700});
  const key=path.join(keys,'key'),next=path.join(keys,'next');run('keygen',key);run('keygen',next);
  run('save','legacy','system','en-US',key);
  cli(['session','save','bad','dark','en-US',key,'59'],false);
  const a=run('save','short-lived','dark','en-GB',key,'60');
  assert.ok(Date.parse(a.expiresAt)>Date.now());
  const b=run('checkpoint','short-lived',a.sha256,'checkpoint',key).record;assert.equal(b.expiresAt,a.expiresAt);
  const c=run('rotate','checkpoint',b.sha256,'rotated',key,next).record;assert.equal(c.expiresAt,a.expiresAt);
  const live=run('run','rotated',next);assert.deepEqual(live.result.fixtureState,{before:true,after:true});
  service=await start(['serve','--policy','isolated-only']);bridge=await start(['console','--runtime',path.dirname(service.info.socket)]);
  const {url,pairingFile}=bridge.info,token=fs.readFileSync(pairingFile,'utf8');
  const headers={Authorization:'Bearer '+token,Origin:url,'Content-Type':'application/json'};
  assert.equal((await fetch(url+'/console/sessions')).status,401);
  assert.equal((await fetch(url+'/console/sessions',{headers:{...headers,Origin:'https://example.com'}})).status,403);
  assert.equal((await fetch(url+'/console/sessions',{method:'POST',headers,body:'{}'})).status,405);
  const rows=await(await fetch(url+'/console/sessions',{headers})).json();
  assert.equal(rows.length,4);for(const r of rows){assert.ok(Object.keys(r).every(k=>['name','created','sha256','expiresAt'].includes(k)))}
  browser=await chromium.launch({headless:true,chromiumSandbox:true,timeout:20000});const ctx=await browser.newContext({viewport:{width:1280,height:900}}),page=await ctx.newPage(),errors=[];
  page.on('pageerror',e=>errors.push(e.message));await page.goto(url);await page.getByLabel('Pairing code').fill(token);await page.getByRole('button',{name:'Connect',exact:true}).click();
  await page.getByRole('button',{name:'Open SessionVault inventory'}).click();await page.getByText('4/16 encrypted records',{exact:true}).waitFor();
  await page.getByText('No declared expiration (legacy or unlimited)',{exact:true}).waitFor();
  console.log('PASS: authenticated inventory, legacy compatibility, actual isolated run, checkpoint and rotation preserve deadline');
  const remaining=Date.parse(a.expiresAt)-Date.now();if(remaining>0)await new Promise(resolve=>setTimeout(resolve,remaining+300));
  assert.match(cli(['session','run','rotated',next],false),/expired|remaining lifetime/);
  assert.match(cli(['session','rotate','rotated',c.sha256,'late',next,key],false),/expired|remaining lifetime/);
  assert.match(cli(['session','checkpoint','short-lived',a.sha256,'late',key],false),/expired|remaining lifetime/);
  assert.equal(run('verify','rotated',next).status,'authenticated');
  const dest=path.join(backups,'rotated.json');assert.equal(run('export','rotated',next,dest).sha256,c.sha256);
  run('remove','rotated',c.sha256,next);assert.equal(run('import','rotated',next,dest).expiresAt,a.expiresAt);
  assert.match(cli(['session','run','rotated',next],false),/expired|remaining lifetime/);
  await page.getByRole('button',{name:'Refresh SessionVault'}).click();
  await page.waitForFunction(()=>[...document.querySelectorAll('p')].filter(p=>p.textContent==='Declared expiration elapsed').length===3);
  await page.setViewportSize({width:390,height:844});assert.ok(await page.evaluate(()=>document.documentElement.scrollWidth<=innerWidth));assert.deepEqual(errors,[]);
  assert.equal(cli(['recovery','status']).status,'clear');await ctx.close();clean=true;
  console.log('PASS: actual elapsed expiration, run/checkpoint/rotation refusal, encrypted recovery retained, restored record still expired, graphical expiration and mobile viewport');
 }finally{if(browser)await browser.close();await stop(bridge);await stop(service);if(clean)fs.rmSync(state,{recursive:true,force:true});else console.error('Preserved synthetic test state:',state)}
})().catch(e=>{console.error(e);process.exitCode=1});
