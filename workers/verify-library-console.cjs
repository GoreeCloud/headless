// SPDX-License-Identifier: Apache-2.0
'use strict';
const assert=require('node:assert/strict');
const fs=require('node:fs');
const os=require('node:os');
const path=require('node:path');
const {spawn}=require('node:child_process');
const {once}=require('node:events');
const {chromium}=require('playwright-core');
const state=fs.mkdtempSync(path.join(os.tmpdir(),'headless-library-console-'));
const env={...process.env,XDG_STATE_HOME:state};
async function start(args){
 const child=spawn(path.resolve('bin/gc-headless'),args,{env,stdio:['ignore','pipe','pipe']});
 const exited=once(child,'exit');child.stderr.resume();let line='';
 for await(const c of child.stdout){line+=c;if(line.includes('\n'))return {child,exited,info:JSON.parse(line.split('\n')[0])}}
 throw Error('process did not start')
}
async function stop(p){if(p){p.child.kill('SIGTERM');const [code]=await p.exited;assert.equal(code,0)}}
(async()=>{
 let service,bridge,browser,ctx;
 try{
  browser=await chromium.launch({headless:true,chromiumSandbox:true,timeout:20000});
  ctx=await browser.newContext({viewport:{width:1280,height:900}});
  const page=await ctx.newPage(),errors=[];page.on('pageerror',e=>errors.push(e.message));
  async function connect(){
   service=await start(['serve','--policy','isolated-only']);bridge=await start(['console','--runtime',path.dirname(service.info.socket)]);
   const {url,pairingFile}=bridge.info,token=fs.readFileSync(pairingFile,'utf8');
   const headers={Authorization:'Bearer '+token,Origin:url,'Content-Type':'application/json'};
   const post=(body,h=headers)=>fetch(url+'/console/library',{method:'POST',headers:h,body:JSON.stringify(body)});
   assert.equal((await fetch(url+'/console/library')).status,401);
   assert.equal((await post({action:'show-workflow',name:'check'},{...headers,Origin:'https://example.com'})).status,403);
   assert.equal((await post({action:'save-baseline',name:'check',path:'/tmp/input.png'})).status,400);
   await page.goto(url);await page.getByLabel('Pairing code').fill(token);await page.getByRole('button',{name:'Connect',exact:true}).click();
   await page.getByRole('button',{name:'Open library'}).click();
   return post;
  }
  let post=await connect();
  await page.getByText('No saved records.',{exact:true}).waitFor();
  await page.getByLabel('Save workflow name').fill('saved-check');
  await page.getByRole('button',{name:'Save workflow definition'}).click();
  await page.getByRole('button',{name:'Run saved saved-check'}).waitFor();
  const w=await post({action:'show-workflow',name:'saved-check'});assert.equal(w.status,200);assert.equal((await w.json()).plan.steps.length,2);
  assert.equal((await post({action:'save-workflow',name:'bad-plan',plan:{version:1,policy:'mixed',steps:[{id:'first',engine:'chromium',profile:'standard',timeoutMs:15000}]}})).status,409);
  await page.getByRole('button',{name:'Run fixture'}).click();await page.getByText('Succeeded',{exact:true}).waitFor({timeout:55000});
  const id=await page.getByLabel('Library PNG job').locator('option').nth(1).getAttribute('value');
  await page.getByLabel('Library PNG job').selectOption(id);await page.getByLabel('New baseline name').fill('reference');
  await page.getByRole('button',{name:'Save baseline',exact:true}).click();await page.getByRole('button',{name:'Remove saved reference'}).waitFor();
  assert.equal((await post({action:'save-baseline',name:'reference',jobId:id})).status,409);
  assert.equal((await post({action:'remove',kind:'baseline',name:'reference',sha256:'0'.repeat(64)})).status,409);
  await stop(bridge);bridge=null;await stop(service);service=null;
  post=await connect();
  await page.getByRole('button',{name:'Run saved saved-check'}).waitFor();await page.getByRole('button',{name:'Remove saved reference'}).waitFor();
  await page.getByText('No jobs yet').waitFor();
  await page.getByRole('button',{name:'Run saved saved-check'}).click();
  await page.getByText('2 of 2 steps completed',{exact:true}).waitFor({timeout:55000});
  await page.getByRole('button',{name:'Run fixture'}).click();await page.waitForFunction(()=>document.querySelectorAll('.job .succeeded').length===2,null,{timeout:55000});
  const candidate=await page.getByLabel('Library PNG job').locator('option').nth(1).getAttribute('value');
  await page.getByLabel('Library PNG job').selectOption(candidate);await page.getByLabel('Saved baseline').selectOption('reference');
  await page.getByLabel('Check threshold (basis points)').fill('1');await page.getByRole('button',{name:'Check saved baseline'}).click();
  await page.getByText('Baseline within threshold',{exact:true}).waitFor();await page.getByText(/changed pixels · No semantic change/).waitFor();
  console.log('Fresh isolated baseline check:',await page.getByText(/changed pixels · No semantic change/).innerText());
  await page.getByRole('button',{name:'Remove saved reference'}).click();await page.getByRole('button',{name:'Keep record'}).click();assert.equal(await page.getByRole('button',{name:'Remove saved reference'}).count(),1);
  for(const n of ['reference','saved-check']){
   await page.getByRole('button',{name:'Remove saved '+n}).click();await page.getByRole('button',{name:'Confirm removal'}).click();
   await page.getByRole('button',{name:'Remove saved '+n}).waitFor({state:'detached'});
  }
  await page.getByText('No saved records.',{exact:true}).waitFor();
  await page.setViewportSize({width:390,height:844});assert.ok(await page.evaluate(()=>document.documentElement.scrollWidth<=innerWidth));assert.deepEqual(errors,[]);
  console.log('PASS: authenticated saved workflows and baselines, actual restart persistence, fresh isolated check, duplicate and wrong digest refusal, removal confirmation and responsive viewport');
 }finally{if(ctx)await ctx.close();if(browser)await browser.close();await stop(bridge);await stop(service);fs.rmSync(state,{recursive:true,force:true})}
})().catch(e=>{console.error(e);process.exitCode=1});
