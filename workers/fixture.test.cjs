// SPDX-License-Identifier: Apache-2.0
'use strict';
const {test}=require('node:test');
const assert=require('node:assert/strict');
const {validate,execute,renderDocument}=require('./fixture.cjs');
test('strict allowlist of modes, engines and formats',()=>{
  assert.deepEqual(validate(['doctor']),{mode:'doctor',engine:'chromium'});
  for(const engine of ['chromium','firefox','webkit']) for(const format of ['json','png']) assert.deepEqual(validate(['fixture',engine,format]),{mode:'fixture',engine,format});
  assert.deepEqual(validate(['fixture','chromium','pdf']),{mode:'fixture',engine:'chromium',format:'pdf'});
  for(const input of [[],['fixture','https://example.com','json'],['fixture','chromium','json','--no-sandbox'],['fixture','firefox','pdf'],['fixture','webkit','pdf'],['fixture','servo','json'],['navigate','file:///etc/passwd'],['doctor','extra']]) assert.throws(()=>validate(input));
});
test('doctor identifies pinned adapter without launching a browser',async()=>{
  const r=await execute(validate(['doctor']));
  assert.equal(r.playwright,'1.65.2');
  assert.equal(r.sandboxRequired,true);
  assert.equal(r.scope,'fixed-fixture-only');
});
test('browser start never ends before the longest deadline a caller may choose',async()=>{
  const {chromium}=require('playwright-core');
  const source=require('node:fs').readFileSync(require('node:path').join(__dirname,'../cmd/gc-headless/main.go'),'utf8');
  const limit=Number(source.match(/^const maxTimeout = (\d+) \* time\.Second$/m)[1])*1000;
  const original=chromium.launch,seen=[];
  chromium.launch=async options=>{seen.push(options);throw Error('launch stopped by test')};
  try{
    await assert.rejects(execute(validate(['fixture','chromium','json'])),/launch stopped by test/);
    await assert.rejects(renderDocument(Buffer.from(JSON.stringify({version:1,title:'Synthetic',paragraphs:['One']})),'png'),/launch stopped by test/);
  }finally{chromium.launch=original}
  assert.deepEqual(seen.map(o=>o.timeout),[limit,limit]);
  assert.ok(seen.every(o=>o.chromiumSandbox===true));
});
