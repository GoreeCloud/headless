// SPDX-License-Identifier: Apache-2.0
'use strict';
const assert=require('node:assert/strict'),fs=require('node:fs'),os=require('node:os'),path=require('node:path'),crypto=require('node:crypto');
const {spawnSync}=require('node:child_process');
const state=fs.mkdtempSync(path.join(os.tmpdir(),'headless-document-qa-')),env={...process.env,XDG_STATE_HOME:state};
const exe=path.resolve('bin/gc-headless');
function cli(args,ok=true){const r=spawnSync(exe,args,{env,encoding:'utf8',timeout:65000,maxBuffer:1<<20});if(r.error)throw r.error;assert.equal(r.status===0,ok,r.stderr);return ok?JSON.parse(r.stdout):r.stderr}
const hash=b=>crypto.createHash('sha256').update(b).digest('hex');
try{
 const input=path.join(state,'document.json'),png=path.join(state,'document.png'),pdf=path.join(state,'document.pdf');
 const d={version:1,title:'Private document & <example>',paragraphs:['Literal markup: <script>alert(1)</script>','<img src="https://example.invalid/image"> <iframe src="file:///etc/passwd">','Unicode: café — 日本語. \nSecond line.\tTabbed text.']};
 fs.writeFileSync(input,JSON.stringify(d));
 const run=(format,output,source=input,ok=true)=>cli(['document','--input',source,'--format',format,'--output',output],ok);
 for(const [format,output] of [['png',png],['pdf',pdf]]){
  const r=run(format,output),raw=fs.readFileSync(output);
  assert.equal(r.scope,'structured-document-only');assert.equal(r.state,'rendered');assert.equal(r.document.textSha256,hash([d.title,...d.paragraphs].join('\n')));
  assert.equal(r.document.paragraphs,3);assert.equal(r.document.scriptDisabled,true);assert.equal(r.document.networkDenied,true);assert.equal(r.isolation.homeMasked,true);
  assert.equal(r.sha256,hash(raw));assert.equal(r.bytes,raw.length);assert.equal(fs.statSync(output).mode&0o777,0o600);assert.equal(r.artifact,undefined);
  if(format==='png'){assert.equal(raw.readUInt32BE(16),800);assert.ok(raw.readUInt32BE(20)>=600&&raw.readUInt32BE(20)<=3200)}else{assert.equal(raw.subarray(0,5).toString(),'%PDF-')}
  run(format,output,input,false);assert.equal(hash(fs.readFileSync(output)),r.sha256);
  console.log(JSON.stringify({format,bytes:r.bytes,sha256:r.sha256,scope:r.scope}));
 }
 const bad=path.join(state,'bad.json'),unused=path.join(state,'unused.png');
 for(const raw of ['{"version":1,"title":"a","title":"b","paragraphs":["x"]}','{"Version":1,"title":"a","paragraphs":["x"]}',JSON.stringify({...d,url:'https://example.invalid'}),JSON.stringify({...d,paragraphs:['a'.repeat(2049)]}),JSON.stringify({...d,paragraphs:['\u0000']}),JSON.stringify({...d,paragraphs:[]})]){
  fs.writeFileSync(bad,raw);run('png',unused,bad,false);assert.ok(!fs.existsSync(unused));
 }
 const link=path.join(state,'link.json');fs.symlinkSync(input,link);run('png',unused,link,false);
 fs.writeFileSync(bad,Buffer.alloc(32769,32));run('png',unused,bad,false);
 assert.equal(cli(['fixture','--isolated']).scope,'fixed-fixture-only');
 assert.equal(cli(['recovery','status']).status,'clear');
 console.log('PASS: actual PNG/PDF, literal hostile markup, bounded input, no network/JavaScript, digest, no overwrite, malformed/symlink rejection, ordinary fixture unchanged');
}finally{fs.rmSync(state,{recursive:true,force:true})}
