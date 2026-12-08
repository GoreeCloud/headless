// SPDX-License-Identifier: Apache-2.0
'use strict';
const {test}=require('node:test');
const assert=require('node:assert/strict');
const {validate,execute}=require('./fixture.cjs');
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
