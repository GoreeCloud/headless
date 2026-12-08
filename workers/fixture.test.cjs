// SPDX-License-Identifier: Apache-2.0
'use strict';
const {test}=require('node:test');
const assert=require('node:assert/strict');
const {validate,execute}=require('./fixture.cjs');
test('strict allowlist of modes and formats',()=>{
  assert.deepEqual(validate(['doctor']),{mode:'doctor'});
  for(const format of ['json','png','pdf']) assert.deepEqual(validate(['fixture',format]),{mode:'fixture',format});
  for(const input of [[],['fixture','https://example.com'],['fixture','json','--no-sandbox'],['navigate','file:///etc/passwd'],['doctor','extra']]) assert.throws(()=>validate(input));
});
test('doctor identifies pinned adapter without launching a browser',async()=>{
  const r=await execute(validate(['doctor']));
  assert.equal(r.playwright,'1.65.2');
  assert.equal(r.sandboxRequired,true);
  assert.equal(r.scope,'fixed-fixture-only');
});
