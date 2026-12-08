// SPDX-License-Identifier: Apache-2.0
const {build}=require('esbuild');
const fs=require('node:fs');
(async()=>{fs.mkdirSync('web/dist',{recursive:true});await build({entryPoints:['web/app.jsx'],bundle:true,format:'esm',minify:true,define:{'process.env.NODE_ENV':'"production"'},outfile:'web/dist/app.js',legalComments:'eof'});fs.copyFileSync('web/index.html','web/dist/index.html')})().catch(e=>{console.error(e);process.exitCode=1});
