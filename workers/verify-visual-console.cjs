// SPDX-License-Identifier: Apache-2.0
'use strict';
const assert=require('node:assert/strict');
const fs=require('node:fs');
const path=require('node:path');
const {spawn}=require('node:child_process');
const {once}=require('node:events');
const {chromium}=require('playwright-core');
async function start(args){
 const child=spawn(path.resolve('bin/gc-headless'),args,{stdio:['ignore','pipe','pipe']});
 const exited=once(child,'exit');child.stderr.resume();let line='';
 for await(const c of child.stdout){line+=c;if(line.includes('\n'))return {child,exited,info:JSON.parse(line.split('\n')[0])}}
 throw Error('process did not start')
}
async function stop(p){if(p){p.child.kill('SIGTERM');const [code]=await p.exited;assert.equal(code,0)}}
(async()=>{
 let service,bridge,browser;
 try{
  service=await start(['serve']);bridge=await start(['console','--runtime',path.dirname(service.info.socket)]);
  const {url,pairingFile}=bridge.info,token=fs.readFileSync(pairingFile,'utf8');
  const headers={Authorization:'Bearer '+token,Origin:url,'Content-Type':'application/json'};
  const endpoint=url+'/console/visual/compare';
  const q={baselineId:'a'.repeat(32),candidateId:'b'.repeat(32),maxChangedBps:0};
  const post=(body,h=headers)=>fetch(endpoint,{method:'POST',headers:h,body:JSON.stringify(body)});
  assert.equal((await post(q,{'Content-Type':'application/json'})).status,401);
  assert.equal((await post(q,{...headers,Origin:'https://example.com'})).status,403);
  assert.equal((await post({...q,path:'/tmp/image.png'})).status,400);
  assert.equal((await post(q)).status,409);
  browser=await chromium.launch({headless:true,chromiumSandbox:true,timeout:20000});
  const ctx=await browser.newContext({viewport:{width:1280,height:900}});
  const page=await ctx.newPage(),errors=[];page.on('pageerror',e=>errors.push(e.message));
  await page.goto(url);await page.getByLabel('Pairing code').fill(token);await page.getByRole('button',{name:'Connect',exact:true}).click();
  await page.getByRole('heading',{name:'VisualGuard'}).waitFor();
  await page.getByLabel('Execution profile').selectOption('isolated');
  for(let i=1;i<=2;i++){
   await page.getByRole('button',{name:'Run fixture'}).click();
   await page.waitForFunction(n=>document.querySelectorAll('.job .succeeded').length===n,i,{timeout:55000});
  }
  await page.getByLabel('Execution profile').selectOption('standard');
  await page.getByLabel('Browser engine').selectOption('firefox');
  await page.getByRole('button',{name:'Run fixture'}).click();
  await page.waitForFunction(()=>document.querySelectorAll('.job .succeeded').length===3,null,{timeout:55000});
  const opts=await page.locator('select[aria-label="Baseline screenshot"] option').evaluateAll(xs=>xs.slice(1).map(x=>({id:x.value,label:x.textContent})));
  const iso=opts.filter(o=>o.label.includes('chromium')&&o.label.includes('isolated')),ff=opts.find(o=>o.label.includes('firefox'));
  assert.equal(iso.length,2);assert.ok(ff);
  await page.getByLabel('Baseline screenshot').selectOption(iso[0].id);
  await page.getByLabel('Candidate screenshot').selectOption(iso[1].id);
  async function compare(){
   const pending=page.waitForResponse(r=>r.url().endsWith('/console/visual/compare')&&r.request().method()==='POST');
   await page.getByRole('button',{name:'Compare screenshots'}).click();
   const response=await pending;assert.equal(response.status(),200);
   const v=await response.json(),r=v.receipt;
   assert.equal(r.status,r.changedPixels*10000>r.maxChangedBps*r.pixels?'changed':'passed');
   await page.getByText(r.status==='passed'?'Within threshold':'Change exceeds threshold',{exact:true}).waitFor({timeout:5000});
   return r;
  }
  const repeat=await compare();assert.equal(repeat.pixels,480000);assert.ok(repeat.changedPixels<=48);
  // Exact comparator remains strict; the test explicitly allows up to 1 bp of rendering variability.
  await page.getByLabel('Allowed change (basis points)').fill('1');
  assert.equal((await compare()).status,'passed');
  await page.getByLabel('Candidate screenshot').selectOption(ff.id);
  await page.getByLabel('Allowed change (basis points)').fill('0');
  const cross=await compare();assert.equal(cross.status,'changed');assert.ok(cross.changedPixels>48);
  await page.waitForFunction(()=>{const i=document.querySelector('.visual-result img');return i&&i.complete&&i.naturalWidth===800});
  await page.getByLabel('Allowed change (basis points)').fill(String(Math.ceil(cross.changedPixels*10000/cross.pixels)));
  assert.equal((await compare()).status,'passed');
  console.log(JSON.stringify({repeatChangedPixels:repeat.changedPixels,crossChangedPixels:cross.changedPixels,crossChangedPercent:cross.changedPercent}));
  await page.setViewportSize({width:390,height:844});
  assert.ok(await page.evaluate(()=>document.documentElement.scrollWidth<=innerWidth));
  assert.deepEqual(errors,[]);
  await page.getByRole('button',{name:'Disconnect'}).click();
  await page.getByRole('heading',{name:'Connect to Headless'}).waitFor();
  await ctx.close();
  console.log('PASS: authenticated graphical VisualGuard, real isolated repeat, cross-engine change, threshold, rendered mask, responsive viewport and disconnect');
 }finally{if(browser)await browser.close();await stop(bridge);await stop(service);if(service)assert.equal(fs.existsSync(path.dirname(service.info.socket)),false);if(bridge)assert.equal(fs.existsSync(path.dirname(bridge.info.pairingFile)),false)}
})().catch(e=>{console.error(e);process.exitCode=1});
