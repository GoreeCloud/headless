// SPDX-License-Identifier: Apache-2.0
'use strict';
const assert=require('node:assert/strict');
const fs=require('node:fs');
const os=require('node:os');
const path=require('node:path');
const {spawnSync}=require('node:child_process');
const {createHash}=require('node:crypto');
const dir=fs.mkdtempSync(path.join(os.tmpdir(),'headless-visual-qa-'));
const exe=path.resolve('bin/gc-headless');
const env={...process.env};delete env.DISPLAY;delete env.WAYLAND_DISPLAY;
function cli(args,ok=true){
 const r=spawnSync(exe,args,{env,encoding:'utf8',timeout:65000,maxBuffer:1<<20});
 if(r.error)throw r.error;
 if(ok)assert.equal(r.status,0,r.stderr);else assert.notEqual(r.status,0);
 return r.stdout?JSON.parse(r.stdout):null;
}
try{
 const a=path.join(dir,'baseline.png'),b=path.join(dir,'repeat.png'),c=path.join(dir,'firefox.png'),d=path.join(dir,'diff.png');
 for(const f of [a,b])cli(['fixture','--isolated','--format','png','--output',f]);
 cli(['fixture','--engine','firefox','--format','png','--output',c]);
 const args=['visual','compare','--baseline',a,'--candidate'];
 const same=cli([...args,a]);assert.equal(same.status,'passed');assert.equal(same.changedPixels,0);assert.equal(same.pixels,480000);
 const repeat=cli([...args,b,'--max-changed-bps','1']);assert.equal(repeat.status,'passed');assert.ok(repeat.changedPixels<=48);
 const changed=cli([...args,c,'--diff',d],false);assert.equal(changed.status,'changed');assert.ok(changed.changedPixels>0);assert.ok(changed.bounds);
 assert.equal(changed.baselineSha256,createHash('sha256').update(fs.readFileSync(a)).digest('hex'));
 assert.equal(fs.statSync(d).mode&0o777,0o600);
 const original=fs.readFileSync(d);cli([...args,b,'--diff',d],false);assert.deepEqual(fs.readFileSync(d),original);
 const permitted=cli([...args,c,'--max-changed-bps',String(Math.ceil(changed.changedPixels*10000/changed.pixels))]);assert.equal(permitted.status,'passed');
 console.log(JSON.stringify({identical:same,repeat,changed,threshold:permitted.maxChangedBps,diffSha256:createHash('sha256').update(original).digest('hex')}));
 console.log('PASS: real isolated Chromium repeat, cross-engine difference, exact threshold, mask, exclusive output');
}finally{fs.rmSync(dir,{recursive:true,force:true})}
