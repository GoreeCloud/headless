// SPDX-License-Identifier: Apache-2.0
'use strict';
// Run explicitly against built CLI and existing qualified engines. No external network.
const assert=require('node:assert/strict');
const fs=require('node:fs');
const http=require('node:http');
const path=require('node:path');
const {spawn}=require('node:child_process');
const {once}=require('node:events');
const {createHash}=require('node:crypto');
const {setTimeout:delay}=require('node:timers/promises');
(async()=>{
 const env={...process.env};delete env.DISPLAY;delete env.WAYLAND_DISPLAY;
 const isolated=process.argv.includes('--isolated');
 const child=spawn(path.resolve('bin/gc-headless'),isolated?['serve','--policy','isolated-only']:['serve'],{env,stdio:['ignore','pipe','pipe']});
 const exited=once(child,'exit');let info, stderr='';
 child.stderr.on('data',d=>{if(stderr.length<4096)stderr+=d});
 try{
  let line='';
  for await(const chunk of child.stdout){line+=chunk.toString();if(line.includes('\n')){info=JSON.parse(line.split('\n')[0]);break}}
  assert.ok(info&&info.socket&&info.tokenFile);
  const token=fs.readFileSync(info.tokenFile,'utf8');
  assert.match(token,/^[a-f0-9]{64}$/);
  assert.equal(fs.statSync(path.dirname(info.socket)).mode&0o777,0o700);
  assert.equal(fs.statSync(info.socket).mode&0o777,0o600);
  assert.equal(fs.statSync(info.tokenFile).mode&0o777,0o600);
  function req(method,url,body,auth=true,origin){
   return new Promise((resolve,reject)=>{
    const data=body===undefined?undefined:JSON.stringify(body);
    const headers={Host:'localhost'};
    if(auth)headers.Authorization='Bearer '+token;
    if(origin)headers.Origin=origin;
    if(data!==undefined){headers['Content-Type']='application/json';headers['Content-Length']=Buffer.byteLength(data)}
    const r=http.request({socketPath:info.socket,path:url,method,headers,timeout:5000},res=>{
     const chunks=[];res.on('data',d=>chunks.push(d));res.on('end',()=>resolve({status:res.statusCode,headers:res.headers,body:Buffer.concat(chunks)}));res.on('error',reject);
    });r.on('timeout',()=>r.destroy(new Error('request timeout')));r.on('error',reject);r.end(data);
   });
  }
  const json=r=>JSON.parse(r.body.toString());
  assert.equal((await req('GET','/v1/health',undefined,false)).status,401);
  assert.equal((await req('GET','/v1/health',undefined,true,'https://example.com')).status,403);
  assert.equal((await req('GET','/v1/health')).status,200);
  assert.equal((await req('GET','/v1/engines')).status,200);
  assert.equal((await req('POST','/v1/jobs',{engine:'chromium',format:'json',timeoutMs:1000,url:'https://example.com'})).status,400);
  if(isolated){assert.equal((await req('POST','/v1/jobs',{engine:'chromium',format:'json',timeoutMs:1000})).status,403);assert.equal((await req('POST','/v1/jobs',{engine:'firefox',format:'json',timeoutMs:1000,profile:'isolated'})).status,400)}
  for(const [engine,format] of (isolated?[['chromium','pdf']]:[['chromium','pdf'],['firefox','png'],['webkit','png']])){
   let r=await req('POST','/v1/jobs',{engine,format,timeoutMs:45000,...(isolated?{profile:'isolated'}:{})});
   assert.equal(r.status,202);const id=json(r).id;const deadline=Date.now()+55000;
   let job;
   for(;;){r=await req('GET','/v1/jobs/'+id);assert.equal(r.status,200);job=json(r);if(job.finished)break;if(Date.now()>deadline)throw Error('job timeout');await delay(50)}
   assert.equal(job.state,'succeeded',JSON.stringify(job));
   if(isolated){assert.equal(job.profile,'isolated');assert.equal(job.result.isolation.rootReadOnly,true)}
   assert.equal(job.result.state,'verified');assert.equal(job.result.artifact,undefined);
   r=await req('GET','/v1/jobs/'+id+'/artifact');assert.equal(r.status,200);
   assert.equal(createHash('sha256').update(r.body).digest('hex'),job.result.sha256);
   assert.equal(r.body.length,job.result.bytes);
   console.log(engine,format,'verified',job.result.bytes,job.result.sha256);
   assert.equal((await req('DELETE','/v1/jobs/'+id)).status,204);
   assert.equal((await req('GET','/v1/jobs/'+id)).status,404);
  }
  let r=await req('POST','/v1/jobs',{engine:isolated?'chromium':'firefox',format:'json',timeoutMs:45000,...(isolated?{profile:'isolated'}:{})});
  assert.equal(r.status,202);const id=json(r).id;
  assert.equal((await req('DELETE','/v1/jobs/'+id)).status,202);
  const deadline=Date.now()+10000;
  for(;;){r=await req('GET','/v1/jobs/'+id);const j=json(r);if(j.finished){assert.equal(j.state,'cancelled');break}if(Date.now()>deadline)throw Error('cancel timeout');await delay(50)}
  console.log('PASS: owner-private socket/token, auth, origin rejection, strict inputs, '+(isolated?'isolated Chromium job and downgrade rejection':'three real browser jobs')+', artifact digests, deletion, cancellation');
 }finally{
  child.kill('SIGTERM');
  const [code,signal]=await exited;
  assert.equal(code,0,stderr||String(signal));
  if(info)assert.equal(fs.existsSync(path.dirname(info.socket)),false);
 }
})().catch(e=>{console.error(e);process.exitCode=1});
