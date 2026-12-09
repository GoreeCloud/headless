// SPDX-License-Identifier: Apache-2.0
'use strict';
const assert=require('node:assert/strict'),fs=require('node:fs'),os=require('node:os'),path=require('node:path'),{spawnSync}=require('node:child_process');
const dir=fs.mkdtempSync(path.join(os.tmpdir(),'headless-destination-qa-')),exe=path.resolve('bin/gc-headless');
try{
 const p=path.join(dir,'policy.json'),s=path.join(dir,'scenario.json');
 const url='https://example.com/',next='https://example.com/report';
 const policy={version:1,destinations:[url,next]},scenario={version:1,hops:[{url,answers:['8.8.8.8','1.1.1.1'],peer:'1.1.1.1'},{url:next,answers:['8.8.8.8'],peer:'8.8.8.8'}]};
 fs.writeFileSync(p,JSON.stringify(policy));fs.writeFileSync(s,JSON.stringify(scenario));
 function cli(ok,source=s){const r=spawnSync(exe,['destination','evaluate',p,source],{encoding:'utf8',timeout:5000});if(r.error)throw r.error;assert.equal(r.status===0,ok,r.stderr);return r.stdout?JSON.parse(r.stdout):null}
 let r=cli(true);assert.equal(r.status,'simulation_passed');assert.equal(r.checked,2);assert.equal(r.networkEnabled,false);
 for(const [answer,peer,reason] of [[['127.0.0.1'],'127.0.0.1','address_denied'],[['1.1.1.1','169.254.169.254'],'1.1.1.1','address_denied'],[['1.1.1.1'],'8.8.8.8','peer_pin_mismatch']]){
  fs.writeFileSync(s,JSON.stringify({version:1,hops:[{url,answers:answer,peer}]}));r=cli(false);assert.equal(r.reason,reason);assert.equal(r.networkEnabled,false)
 }
 for(const bad of ['{"version":1,"version":1,"hops":[]}','{"Version":1,"hops":[]}','{"version":1,"hops":[{"url":"https://example.com/","url":"https://example.com/","answers":["1.1.1.1"],"peer":"1.1.1.1"}]}',JSON.stringify({...scenario,extra:true}),JSON.stringify(scenario)+'{}',' '.repeat(16385)]){
  fs.writeFileSync(s,bad);assert.equal(cli(false),null)
 }
 fs.writeFileSync(s,JSON.stringify(scenario));const link=path.join(dir,'link');fs.symlinkSync(s,link);assert.equal(cli(false,link),null);
 console.log('PASS: offline CLI policy decision, redirect chain, DNS/peer denial, duplicate/case/unknown fields, size and symlink rejection; networkEnabled always false');
}finally{fs.rmSync(dir,{recursive:true,force:true})}
