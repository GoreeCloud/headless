// SPDX-License-Identifier: Apache-2.0
'use strict';
const assert=require('node:assert/strict');
const fs=require('node:fs');
const os=require('node:os');
const path=require('node:path');
const {spawn}=require('node:child_process');
const {once}=require('node:events');
const {chromium}=require('playwright-core');
async function start(args){
 const child=spawn(path.resolve('bin/gc-headless'),args,{stdio:['ignore','pipe','pipe']});
 const exited=once(child,'exit');
 child.stderr.resume();
 let line='';
 for await(const chunk of child.stdout){line+=chunk;if(line.includes('\n'))return {child,exited,info:JSON.parse(line.split('\n')[0])}}
 throw Error('process did not start');
}
async function stop(p){if(!p)return;p.child.kill('SIGTERM');const [code]=await p.exited;assert.equal(code,0)}
(async()=>{
 let service,consoleProc,browser;
 const isolated=process.argv.includes("--isolated");
 const temp=fs.mkdtempSync(path.join(os.tmpdir(),'headless-console-qa-'));
 try{
  service=await start(isolated?['serve','--policy','isolated-only']:['serve']);
  consoleProc=await start(['console','--runtime',path.dirname(service.info.socket)]);
  const {url,pairingFile}=consoleProc.info;
  assert.match(url,/^http:\/\/127\.0\.0\.1:\d+$/);
  assert.equal(fs.statSync(pairingFile).mode&0o777,0o600);
  assert.equal(fs.statSync(path.dirname(pairingFile)).mode&0o777,0o700);
  const token=fs.readFileSync(pairingFile,'utf8');
  assert.equal((await fetch(url+'/console/overview')).status,401);
  assert.equal((await fetch(url+'/console/overview',{headers:{Authorization:'Bearer '+token,Origin:'https://example.com'}})).status,403);
  assert.equal((await fetch(url+'/console/jobs',{method:'POST',headers:{Authorization:'Bearer '+token,'Content-Type':'application/json'},body:JSON.stringify({engine:'chromium',format:'png',timeoutMs:1000})})).status,403);
  assert.equal((await fetch(url+'/console/jobs',{method:'POST',headers:{Authorization:'Bearer '+token,Origin:url,'Content-Type':'application/json'},body:JSON.stringify({engine:'chromium',format:'png',timeoutMs:1000,url:'https://example.com'})})).status,400);
  browser=await chromium.launch({headless:true,chromiumSandbox:true,timeout:20000});
  const context=await browser.newContext({viewport:{width:1280,height:900},acceptDownloads:true});
  const page=await context.newPage();const errors=[];
  page.on('pageerror',e=>errors.push(e.message));
  await page.goto(url);await page.getByRole('heading',{name:'Connect to Headless'}).waitFor();
  await page.getByLabel('Pairing code').fill(token);await page.getByRole('button',{name:'Connect',exact:true}).click();
  await page.getByRole('heading',{name:'Browser jobs'}).waitFor();
  await page.getByText('No jobs yet').waitFor();
  if(isolated){
   assert.equal(await page.getByLabel('Execution profile').inputValue(),'isolated');
   assert.equal(await page.getByLabel('Execution profile').isDisabled(),true);
   assert.deepEqual(await page.locator('#engine option').allTextContents(),['chromium']);
   const headers={Authorization:'Bearer '+token,Origin:url,'Content-Type':'application/json'};
   for(const body of [{engine:'chromium',format:'json',timeoutMs:1000},{engine:'chromium',format:'json',timeoutMs:1000,profile:'standard'},{engine:'firefox',format:'json',timeoutMs:1000,profile:'isolated'}]){
    const r=await fetch(url+'/console/jobs',{method:'POST',headers,body:JSON.stringify(body)});assert.ok([400,403,409].includes(r.status));
   }
  }
  for(const engine of (isolated?['chromium']:['chromium','firefox','webkit'])){
   await page.getByLabel('Browser engine').selectOption(engine);
   await page.getByLabel('Output format').selectOption(engine==='chromium'?'pdf':'png');
   await page.getByRole('button',{name:'Run fixture'}).click();
   await page.getByText('Succeeded',{exact:true}).waitFor({timeout:55000});
   await page.getByText("Execution evidence",{exact:true}).click();
   await page.getByText("TraceFlow timeline",{exact:true}).waitFor();
   assert.match(await page.locator(".snapshots").innerText(),/status: verified/);
   assert.equal(await page.locator(".evidence ol li").count(),7);
   const downloadPromise=page.waitForEvent('download');
   await page.getByRole('button',{name:'Download',exact:true}).click();
   const download=await downloadPromise;const file=path.join(temp,download.suggestedFilename());await download.saveAs(file);
   const b=fs.readFileSync(file);assert.ok(b.length>100);
   if(engine==='chromium')assert.equal(b.subarray(0,5).toString(),'%PDF-');else assert.equal(b.readUInt32BE(16),800);
   if(isolated){
    await page.getByText('Verified isolation',{exact:true}).waitFor();
    assert.match(await page.locator('.isolation-receipt').innerText(),/read-only/);
   }
   if(engine==='webkit'||isolated){await page.screenshot({path:path.join(temp,'desktop.png'),fullPage:true});}
   await page.getByRole('button',{name:'Remove',exact:true}).click();await page.getByText('No jobs yet').waitFor();
   console.log(engine,'UI job and download verified',b.length);
  }
  if(isolated){
   const headers={Authorization:'Bearer '+token,Origin:url,'Content-Type':'application/json'};
   const r=await fetch(url+'/console/jobs',{method:'POST',headers,body:JSON.stringify({engine:'chromium',format:'json',timeoutMs:250,profile:'isolated'})});
   assert.equal(r.status,202);
   await page.getByText('Failed',{exact:true}).waitFor({timeout:15000});
   await page.getByText('deadline_exceeded',{exact:true}).waitFor();
   await page.getByRole('button',{name:'Remove',exact:true}).click();await page.getByText('No jobs yet').waitFor();
  }
  await page.setViewportSize({width:390,height:844});
  await page.getByRole('heading',{name:'Browser jobs'}).waitFor();
  assert.equal(await page.evaluate(()=>document.documentElement.scrollWidth<=innerWidth),true);
  await page.getByRole('button',{name:'Use dark theme'}).click();
  assert.equal(await page.locator('html').getAttribute('data-gc-theme'),'dark');
  await page.screenshot({path:path.join(temp,'mobile.png'),fullPage:true});
  await page.getByRole('button',{name:'Disconnect'}).click();
  await page.getByRole('heading',{name:'Connect to Headless'}).waitFor();
  assert.deepEqual(errors,[]);
  assert.equal(await page.evaluate(()=>localStorage.length+sessionStorage.length),0);
  await context.close();
  console.log('PASS: actual React console, '+(isolated?'isolated-only policy, explicit profile, filesystem receipt and forced deadline':'3 engine jobs')+', downloads, removal, responsive viewport, theme, disconnect, auth and origin checks');
  console.log('Synthetic screenshots retained in',temp);
 }finally{if(browser)await browser.close();await stop(consoleProc);await stop(service);if(consoleProc)assert.equal(fs.existsSync(path.dirname(consoleProc.info.pairingFile)),false);if(service)assert.equal(fs.existsSync(path.dirname(service.info.socket)),false)}
})().catch(e=>{console.error(e);process.exitCode=1});
