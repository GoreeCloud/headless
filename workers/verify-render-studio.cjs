// SPDX-License-Identifier: Apache-2.0
'use strict';
const assert=require('node:assert/strict'),fs=require('node:fs'),os=require('node:os'),path=require('node:path'),crypto=require('node:crypto');
const {spawn,spawnSync}=require('node:child_process'),{once}=require('node:events'),{setTimeout:delay}=require('node:timers/promises'),{chromium}=require('playwright-core');
const state=fs.mkdtempSync(path.join(os.tmpdir(),'headless-render-studio-')),env={...process.env,XDG_STATE_HOME:state};
const exe=path.resolve('bin/gc-headless'),hash=b=>crypto.createHash('sha256').update(b).digest('hex');
async function start(args){const child=spawn(exe,args,{env,stdio:['ignore','pipe','pipe']});const exited=once(child,'exit');child.stderr.resume();let line='';for await(const c of child.stdout){line+=c;if(line.includes('\n'))return{child,exited,info:JSON.parse(line.split('\n')[0])}}throw Error('startup failed')}
async function stop(p){if(p){p.child.kill('SIGTERM');assert.equal((await p.exited)[0],0)}}
(async()=>{
 let service,bridge,browser;
 try{
  service=await start(['serve','--policy','isolated-only']);bridge=await start(['console','--runtime',path.dirname(service.info.socket)]);
  const {url,pairingFile}=bridge.info,token=fs.readFileSync(pairingFile,'utf8'),headers={Authorization:'Bearer '+token,Origin:url,'Content-Type':'application/json'};
  const call=(route,method='GET',body,h=headers)=>fetch(url+'/console/'+route,{method,headers:h,...(body===undefined?{}:{body:typeof body==='string'?body:JSON.stringify(body)})});
  const d={version:1,title:'Synthetic confidential note',paragraphs:['<script>alert(1)</script>','<img src="https://example.invalid">']};
  assert.equal((await call('documents/png','POST',d,{'Content-Type':'application/json'})).status,401);
  assert.equal((await call('documents/png','POST',d,{...headers,Origin:'https://example.invalid'})).status,403);
  assert.equal((await call('documents/png','POST',{...d,url:'https://example.invalid'})).status,400);
  assert.equal((await call('documents/png','POST','{"version":1,"title":"a","title":"b","paragraphs":["x"]}')).status,400);
  assert.equal((await call('documents/html','POST',d)).status,400);
  const job=async id=>{for(let i=0;i<300;i++){const o=await(await call('overview')).json(),j=o.jobs.find(j=>j.id===id);if(j?.finished)return j;await delay(100)}throw Error('job timeout')};
  const submit=async format=>{const r=await call('documents/'+format,'POST',d);assert.equal(r.status,202);return r.json()};
  const j=await submit('png');
  assert.equal((await call('jobs','POST',{profile:'isolated',engine:'chromium',format:'json',timeoutMs:45000})).status,409);
  const done=await job(j.id);assert.equal(done.state,'succeeded',JSON.stringify(done));assert.equal(done.kind,'document');assert.equal(done.result.document.textSha256,hash([d.title,...d.paragraphs].join('\n')));assert.equal(done.result.document.scriptDisabled,true);assert.ok(!JSON.stringify(done).includes(d.title));
  const artifact=await call('jobs/'+j.id+'/artifact');assert.equal(artifact.status,200);assert.equal(artifact.headers.get('content-disposition'),'attachment; filename=document.png');assert.equal(hash(Buffer.from(await artifact.arrayBuffer())),done.result.sha256);
  assert.equal((await call('library','POST',{action:'save-baseline',name:'private-test',jobId:j.id})).status,409);
  const other=await submit('png'),otherDone=await job(other.id);assert.equal(otherDone.state,'succeeded');
  assert.equal((await call('visual/compare','POST',{baselineId:j.id,candidateId:other.id,maxChangedBps:0})).status,409);
  for(const x of [j,other])assert.equal((await call('jobs/'+x.id,'DELETE')).status,204);
  browser=await chromium.launch({headless:true,chromiumSandbox:true,timeout:20000});const ctx=await browser.newContext({viewport:{width:1280,height:900},acceptDownloads:true}),page=await ctx.newPage(),errors=[];
  page.on('pageerror',e=>errors.push(e.message));await page.goto(url);await page.getByLabel('Pairing code').fill(token);await page.getByRole('button',{name:'Connect',exact:true}).click();
  await page.getByRole('heading',{name:'RenderFlow Studio'}).waitFor();await page.getByRole('button',{name:'Report template'}).click();await page.getByLabel('Document title').fill('Synthetic report');await page.getByRole('button',{name:'Remove paragraph 3'}).click();await page.getByRole('button',{name:'Add paragraph'}).click();await page.getByLabel('Paragraph 3',{exact:true}).fill('Next steps');
  await page.getByRole('button',{name:'Render document'}).click();await page.getByText('Succeeded',{exact:true}).waitFor({timeout:60000});
  await page.getByText('Document receipt',{exact:true}).click();assert.match(await page.locator('.job-list').innerText(),/Script disabled · Network denied/);
  const dl=page.waitForEvent('download');await page.getByRole('button',{name:'Download',exact:true}).click();const download=await dl;assert.match(download.suggestedFilename(),/^document-.*\.pdf$/);const file=path.join(state,'download.pdf');await download.saveAs(file);assert.equal(fs.readFileSync(file).subarray(0,5).toString(),'%PDF-');
  const o=await(await call('overview')).json();assert.equal(hash(fs.readFileSync(file)),o.jobs[0].result.sha256);
  await page.getByRole('button',{name:'Remove',exact:true}).last().click();await page.getByText('No jobs yet').waitFor();
  await page.setViewportSize({width:390,height:844});assert.ok(await page.evaluate(()=>document.documentElement.scrollWidth<=innerWidth));assert.deepEqual(errors,[]);
  await page.getByRole('button',{name:'Clear draft'}).click();assert.equal(await page.getByRole('button',{name:'Render document'}).isDisabled(),true);
  const cancelled=await submit('pdf');assert.equal((await call('jobs/'+cancelled.id,'DELETE')).status,204);const cancelledJob=await job(cancelled.id);assert.equal(cancelledJob.state,'cancelled');
  assert.equal((await call('jobs/'+cancelled.id+'/artifact')).status,409);
  assert.equal((await call('jobs/'+cancelled.id,'DELETE')).status,204);
  await ctx.close();console.log('PASS: paired API boundaries, shared capacity, actual PNG/PDF, template editing, receipt/digest/download, document excluded from fixture storage/comparison, cancellation, mobile viewport');
 }finally{if(browser)await browser.close();await stop(bridge);await stop(service);fs.rmSync(state,{recursive:true,force:true})}
})().catch(e=>{console.error(e);process.exitCode=1});
