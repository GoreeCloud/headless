// SPDX-License-Identifier: Apache-2.0
'use strict';
// No fallback: independently inspect actual kernel state before invoking Chromium.
const fs=require('node:fs');
const path=require('node:path');
const {validate,execute,renderDocument}=require('./fixture.cjs');
function coveringMount(target) {
 const real=fs.realpathSync(target);
 const decode=s=>s.replace(/\\([0-7]{3})/g,(_,oct)=>String.fromCharCode(parseInt(oct,8)));
 let best=null;
 for(const line of fs.readFileSync('/proc/self/mountinfo','utf8').trim().split('\n')){
  const fields=line.split(' ');
  const mount=decode(fields[4]);
  if(real===mount||real.startsWith(mount==='/'?'/':mount+'/')){
   if(!best||mount.length>=best.mount.length)best={mount,options:fields[5].split(','),type:fields[fields.indexOf('-')+1]};
  }
 }
 if(!best)throw Error('mount not found');
 return best;
}
const mountReadOnly=target=>coveringMount(target).options.includes('ro');
function inspect(parentNet,hostHome,hostCheckout){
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
 const rootReadOnly=mountReadOnly('/'),homePrivateTmpfs=coveringMount('/home').mount==='/home'&&coveringMount('/home').type==='tmpfs',scratchWritable=!mountReadOnly(process.env.TMPDIR);
 const absent=p=>{try{fs.lstatSync(p);return false}catch(e){if(e.code==='ENOENT')return true;throw e}};
 const homeMasked=absent(hostHome)&&fs.readdirSync('/home').length===0;
 const checkoutHidden=absent(hostCheckout);
 const runtimeReadOnly=[process.execPath,__filename,path.join(__dirname,'fixture.cjs'),path.join(process.cwd(),'node_modules/playwright-core'),path.join(process.env.PLAYWRIGHT_BROWSERS_PATH,'chromium_headless_shell-1255')].every(mountReadOnly);
 if(!rootReadOnly||!homePrivateTmpfs||!homeMasked||!checkoutHidden||!runtimeReadOnly||!scratchWritable)throw Error('required masked-home policy not enforced: '+JSON.stringify({rootReadOnly,homePrivateTmpfs,homeMasked,checkoutHidden,runtimeReadOnly,scratchWritable}));
 if(process.env.HOME!==path.join(process.env.TMPDIR,'home')||fs.readdirSync(process.env.HOME).length!==0)throw Error('worker home not fresh');
 return {rootReadOnly,homePrivateTmpfs,homeMasked,checkoutHidden,runtimeReadOnly,scratchWritable,profile:'systemd-user-masked-home',network:'loopback-only',memoryBytes:805306368,taskLimit:128,cpuQuotaPercent:100,noNewPrivileges:true};
}
async function main(){
 const [parentNet,hostHome,hostCheckout,...args]=process.argv.slice(2);
 if(args.length===3&&args[0]==='document'&&args[1]==='chromium'&&['png','pdf'].includes(args[2])){
  const isolation=inspect(parentNet,hostHome,hostCheckout);
  const chunks=[];let length=0;
  for await(const chunk of process.stdin){length+=chunk.length;if(length>256*1024)throw Error('Document input limit');chunks.push(chunk)}
  const result=await renderDocument(Buffer.concat(chunks),args[2]);
  process.stdout.write(JSON.stringify({...result,isolation})+'\n');return;
 }
  const options=validate(args.slice(0,3));
 if(args.length!==3){
  if((args.length!==5&&args.length!==6)||options.format!=='json'||!['light','dark','system'].includes(args[3])||!['en-US','en-GB'].includes(args[4]))throw Error('Invalid isolated preference arguments');
  options.preferences={theme:args[3],locale:args[4]};
  if(args.length===6){if(!['capture','restore'].includes(args[5]))throw Error('Invalid fixture state mode');options.stateMode=args[5];}
 }
 if(options.mode!=='fixture'||options.engine!=='chromium')throw Error('isolated preview supports Chromium fixtures only');
 const isolation=inspect(parentNet,hostHome,hostCheckout);
 const result=await execute(options);
 process.stdout.write(JSON.stringify({...result,isolation})+'\n');
}
main().catch(e=>{process.stderr.write('Isolation gate failed: '+e.message+'\n');process.exitCode=1});
