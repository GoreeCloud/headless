// SPDX-License-Identifier: Apache-2.0
'use strict';
const assert=require('node:assert/strict');
const fs=require('node:fs'),os=require('node:os'),path=require('node:path');
const {spawn,spawnSync}=require('node:child_process');
const {once}=require('node:events');
const {chromium}=require('playwright-core');
const state=fs.mkdtempSync(path.join(os.tmpdir(),'headless-revoke-console-'));
const env={...process.env,XDG_STATE_HOME:state};
const exe=path.resolve('bin/gc-headless');
function cli(args){const r=spawnSync(exe,args,{env,encoding:'utf8',timeout:10000});if(r.error)throw r.error;assert.equal(r.status,0,r.stderr);return JSON.parse(r.stdout)}
async function start(args){const child=spawn(exe,args,{env,stdio:['ignore','pipe','pipe']});const exited=once(child,'exit');child.stderr.resume();let line='';for await(const c of child.stdout){line+=c;if(line.includes('\n'))return{child,exited,info:JSON.parse(line.split('\n')[0])}}throw Error('startup failed')}
async function stop(p){if(p){p.child.kill('SIGTERM');assert.equal((await p.exited)[0],0)}}
(async()=>{
 let service,bridge,browser;
 try{
  const keys=path.join(state,'keys');fs.mkdirSync(keys,{mode:0o700});const key=path.join(keys,'key');
  cli(['session','keygen',key]);const record=cli(['session','save','reference','dark','en-GB',key]);
  const r=cli(['session','revoke','reference',record.sha256,key]);
  service=await start(['serve','--policy','isolated-only']);bridge=await start(['console','--runtime',path.dirname(service.info.socket)]);
  const {url,pairingFile}=bridge.info,token=fs.readFileSync(pairingFile,'utf8');
  const headers={Authorization:'Bearer '+token,Origin:url,'Content-Type':'application/json'};
  assert.equal((await fetch(url+'/console/sessions')).status,401);
  assert.equal((await fetch(url+'/console/sessions',{headers:{...headers,Origin:'https://example.com'}})).status,403);
  assert.equal((await fetch(url+'/console/sessions',{method:'POST',headers,body:'{}'})).status,405);
  const rows=await(await fetch(url+'/console/sessions',{headers})).json();assert.equal(rows.length,1);assert.equal(rows[0].revokedAt,r.revokedAt);assert.ok(Object.keys(rows[0]).every(k=>['name','created','sha256','expiresAt','revokedAt'].includes(k)));
  browser=await chromium.launch({headless:true,chromiumSandbox:true,timeout:20000});const ctx=await browser.newContext({viewport:{width:390,height:844}}),page=await ctx.newPage(),errors=[];
  page.on('pageerror',e=>errors.push(e.message));await page.goto(url);await page.getByLabel('Pairing code').fill(token);await page.getByRole('button',{name:'Connect',exact:true}).click();await page.getByRole('button',{name:'Open SessionVault inventory'}).click();
  await page.getByText(/Locally revoked · .*\(unverified receipt\)/).waitFor();assert.ok(await page.evaluate(()=>document.documentElement.scrollWidth<=innerWidth));assert.deepEqual(errors,[]);
  await ctx.close();console.log('PASS: authenticated read-only revoked inventory, metadata minimization, auth/origin/method refusal and mobile viewport')
 }finally{if(browser)await browser.close();await stop(bridge);await stop(service);fs.rmSync(state,{recursive:true,force:true})}
})().catch(e=>{console.error(e);process.exitCode=1});
