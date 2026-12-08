// SPDX-License-Identifier: Apache-2.0
'use strict';
// No fallback: independently inspect actual kernel state before invoking Chromium.
const fs=require('node:fs');
const path=require('node:path');
const {validate,execute}=require('./fixture.cjs');
function inspect(parentNet){
 const net=fs.readlinkSync('/proc/self/ns/net');
 if(!/^net:\[\d+\]$/.test(parentNet)||net===parentNet)throw Error('network namespace not isolated');
 const interfaces=fs.readdirSync('/sys/class/net').sort();
 if(interfaces.length!==1||interfaces[0]!=='lo')throw Error('non-loopback interface present');
 const status=fs.readFileSync('/proc/self/status','utf8');
 if(!/^NoNewPrivs:\s+1$/m.test(status))throw Error('NoNewPrivs absent');
 const cg=fs.readFileSync('/proc/self/cgroup','utf8').trim().match(/^0::(\/[^\n]+)$/);
 if(!cg||!/^\/user\.slice\//.test(cg[1]))throw Error('unexpected cgroup scope');
 const dir=path.join('/sys/fs/cgroup',cg[1]);
 const read=n=>fs.readFileSync(path.join(dir,n),'utf8').trim();
 if(read('memory.max')!=='805306368'||read('pids.max')!=='128'||read('cpu.max')!=='100000 100000')throw Error('resource limits not enforced');
 return {profile:'systemd-user-private-network',network:'loopback-only',memoryBytes:805306368,taskLimit:128,cpuQuotaPercent:100,noNewPrivileges:true};
}
async function main(){
 const [parentNet,...args]=process.argv.slice(2);
 const options=validate(args);
 if(options.mode!=='fixture'||options.engine!=='chromium')throw Error('isolated preview supports Chromium fixtures only');
 const isolation=inspect(parentNet);
 const result=await execute(options);
 process.stdout.write(JSON.stringify({...result,isolation})+'\n');
}
main().catch(e=>{process.stderr.write('Isolation gate failed: '+e.message+'\n');process.exitCode=1});
