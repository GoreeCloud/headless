// SPDX-License-Identifier: Apache-2.0
'use strict';
const assert=require('node:assert/strict');
const fs=require('node:fs');
const path=require('node:path');
const os=require('node:os');
const {spawn,spawnSync}=require('node:child_process');
const {once}=require('node:events');
const {setTimeout:delay}=require('node:timers/promises');
const {chromium}=require('playwright-core');
async function start(args){
 const child=spawn(path.resolve('bin/gc-headless'),args,{stdio:['ignore','pipe','pipe']});
 const exited=once(child,'exit');child.stderr.resume();let line='';
 for await(const c of child.stdout){line+=c;if(line.includes('\n'))return {child,exited,info:JSON.parse(line.split('\n')[0])}}
 throw Error('process did not start');
}
async function stop(p){if(p){p.child.kill('SIGTERM');const [code]=await p.exited;assert.equal(code,0)}}
(async()=>{
 let service,bridge,browser;
 const isolated=process.argv.includes('--isolated');
 try{
  service=await start(isolated?['serve','--policy','isolated-only']:['serve']);
  const runtime=path.dirname(service.info.socket);
  bridge=await start(['console','--runtime',runtime]);
  const {url,pairingFile}=bridge.info,token=fs.readFileSync(pairingFile,'utf8');
  const headers={Authorization:'Bearer '+token,Origin:url,'Content-Type':'application/json'};
  const request=(body,h=headers)=>fetch(url+'/console/workflows',{method:'POST',headers:h,body:JSON.stringify(body)});
  const good={version:1,policy:'isolated-only',steps:[{id:'first',engine:'chromium',profile:'isolated',timeoutMs:15000}]};
  assert.equal((await request(good,{'Content-Type':'application/json'})).status,401);
  assert.equal((await request(good,{...headers,Origin:'https://example.com'})).status,403);
  assert.equal((await request({...good,steps:[{...good.steps[0],url:'https://example.com'}]})).status,400);
  if(isolated)assert.equal((await request({...good,policy:'mixed'})).status,409);
  const cli=(args,ok=true)=>{
   const r=spawnSync(path.resolve('bin/gc-headless'),['client','--runtime',runtime,...args],{encoding:'utf8',timeout:15000});
   if(r.error)throw r.error;if(!ok){assert.notEqual(r.status,0);return}
   assert.equal(r.status,0,r.stderr);return JSON.parse(r.stdout)
  };
  if(isolated)cli(['workflow','examples/workflows/engine-matrix.json'],false);
  const j=cli(['workflow','examples/workflows/isolated-check.json']);
  assert.equal(j.kind,'workflow');assert.equal(j.workflow.planned,2);
  let job;const deadline=Date.now()+60000;
  for(;;){job=cli(['job',j.id]);if(job.finished)break;if(Date.now()>deadline)throw Error('workflow timeout');await delay(100)}
  assert.equal(job.state,'succeeded',JSON.stringify(job));assert.equal(job.workflow.completed,2);assert.ok(job.workflow.steps.every(s=>s.result.isolation.homeMasked));cli(['delete',j.id]);
  console.log('Native client: two isolated workflow steps verified');
  browser=await chromium.launch({headless:true,chromiumSandbox:true,timeout:20000});
  const context=await browser.newContext({viewport:{width:1280,height:900}});
  const page=await context.newPage(),errors=[];page.on('pageerror',e=>errors.push(e.message));
  await page.goto(url);await page.getByLabel('Pairing code').fill(token);await page.getByRole('button',{name:'Connect',exact:true}).click();
  await page.getByRole('heading',{name:'Workflow Studio'}).waitFor();
  if(isolated){assert.equal(await page.getByLabel('Workflow policy').isDisabled(),true);assert.equal(await page.getByRole('button',{name:'Cross-browser checks'}).isDisabled(),true)}
  else await page.getByRole('button',{name:'Cross-browser checks'}).click();
  await page.getByRole('button',{name:'Add step'}).click();
  await page.getByRole('button',{name:'Remove step '+(isolated?3:4),exact:true}).click();
  await page.getByRole('button',{name:'Move step 2 up'}).click();
  await page.getByLabel('Step 1 deadline').fill('100');
  assert.equal(await page.getByRole('button',{name:'Run workflow'}).isDisabled(),true);
  await page.getByLabel('Step 1 deadline').fill('15000');
  await page.getByRole('button',{name:'Run workflow'}).click();
  await page.getByText('Succeeded',{exact:true}).waitFor({timeout:60000});
  await page.getByText((isolated?'2 of 2':'3 of 3')+' steps completed',{exact:true}).waitFor();
  await page.getByText('Step evidence',{exact:true}).first().click();
  assert.match(await page.locator('.workflow-receipt').innerText(),/status: verified/);
  await page.getByRole('button',{name:'Remove',exact:true}).click();
  await page.getByText('No jobs yet').waitFor();
  // A real failing first step must prevent later execution.
  await page.getByRole('button',{name:'Isolated checks'}).click();
  await page.getByLabel('Step 1 deadline').fill('250');
  await page.getByRole('button',{name:'Run workflow'}).click();
  await page.getByText('Failed',{exact:true}).waitFor({timeout:20000});
  await page.getByText('0 of 2 steps completed',{exact:true}).waitFor();
  assert.match(await page.locator('.workflow-receipt').innerText(),/deadline_exceeded/);
  assert.equal(await page.locator('.workflow-receipt>ol>li').count(),1);
  await page.getByRole('button',{name:'Remove',exact:true}).click();await page.getByText('No jobs yet').waitFor();
  // Preserve evidence from a successful step when the following step times out.
  await page.getByRole('button',{name:'Isolated checks'}).click();
  await page.getByLabel('Step 2 deadline').fill('250');
  await page.getByRole('button',{name:'Run workflow'}).click();
  await page.getByText('Failed',{exact:true}).waitFor({timeout:20000});
  await page.getByText('1 of 2 steps completed',{exact:true}).waitFor();
  assert.equal(await page.locator('.workflow-receipt>ol>li').count(),2);
  await page.getByText('Step evidence',{exact:true}).click();
  assert.match(await page.locator('.workflow-receipt').innerText(),/status: verified/);
  await page.getByRole('button',{name:'Remove',exact:true}).click();await page.getByText('No jobs yet').waitFor();
  // Cancel a four-step run using the actual graphical control.
  await page.getByRole('button',{name:'Isolated checks'}).click();
  await page.getByRole('button',{name:'Add step'}).click();
  await page.getByRole('button',{name:'Add step'}).click();
  await page.getByRole('button',{name:'Run workflow'}).click();
  await page.getByRole('button',{name:'Cancel',exact:true}).click();
  await page.getByText('Cancelled',{exact:true}).waitFor({timeout:20000});
  await page.getByRole('button',{name:'Remove',exact:true}).click();await page.getByText('No jobs yet').waitFor();
  await page.setViewportSize({width:390,height:844});assert.ok(await page.evaluate(()=>document.documentElement.scrollWidth<=innerWidth));
  assert.deepEqual(errors,[]);await context.close();
  console.log('PASS: '+(isolated?'isolated-only':'mixed')+' graphical workflow editor, templates, reorder, add/remove, validation, real execution, partial failure evidence, auth/origin, mobile viewport');
 }finally{if(browser)await browser.close();await stop(bridge);await stop(service);if(service)assert.equal(fs.existsSync(path.dirname(service.info.socket)),false);if(bridge)assert.equal(fs.existsSync(path.dirname(bridge.info.pairingFile)),false)}
})().catch(e=>{console.error(e);process.exitCode=1});
