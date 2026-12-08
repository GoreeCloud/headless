// SPDX-License-Identifier: Apache-2.0
'use strict';
const { chromium } = require('playwright-core');
const { version } = require('playwright-core/package.json');
const PIN = '1.65.2';
const FORMATS = new Set(['json', 'png', 'pdf']);
const FIXTURE = '<!doctype html><html lang="en"><head><meta charset="utf-8"><title>Headless fixture</title><meta http-equiv="Content-Security-Policy" content="default-src \'none\'; script-src \'unsafe-inline\'; style-src \'unsafe-inline\'"></head><body><main><h1>Headless fixture</h1><button id="advance" onclick="document.getElementById(\'state\').textContent=\'verified\'">Verify action</button><p role="status" id="state">ready</p></main></body></html>';
function validate(args) {
  if (args.length === 1 && args[0] === 'doctor') return { mode:'doctor' };
  if (args.length === 2 && args[0] === 'fixture' && FORMATS.has(args[1])) return {mode:'fixture',format:args[1]};
  throw new Error('Only doctor or fixture json|png|pdf is supported');
}
async function execute(options) {
  if (version !== PIN) throw new Error('Unqualified Playwright dependency version');
  if (options.mode === 'doctor') return {engine:'chromium',playwright:version,scope:'fixed-fixture-only',sandboxRequired:true};
  let browser;
  let context;
  try {
    browser = await chromium.launch({headless:true, chromiumSandbox:true, timeout:20000, handleSIGINT:true, handleSIGTERM:true, handleSIGHUP:true});
    context = await browser.newContext({viewport:{width:800,height:600},deviceScaleFactor:1,offline:true,serviceWorkers:'block',acceptDownloads:false});
    await context.route('**/*', route => route.abort());
    const page = await context.newPage();
    page.setDefaultTimeout(5000);
    await page.setContent(FIXTURE, {waitUntil:'domcontentloaded',timeout:5000});
    await page.getByRole('button',{name:'Verify action'}).click();
    const state = await page.getByRole('status').textContent();
    const title = await page.title();
    if (state !== 'verified' || title !== 'Headless fixture') throw new Error('Fixture verification failed');
    const result = {engine:'chromium',browserVersion:browser.version(),playwright:version,title,state,format:options.format};
    if (options.format === 'png') result.artifact=(await page.screenshot({type:'png',timeout:5000})).toString('base64');
    if (options.format === 'pdf') result.artifact=(await page.pdf({format:'A4',printBackground:true})).toString('base64');
    return result;
  } finally {
    try { if(context) await context.close(); } finally { if(browser) await browser.close(); }
  }
}
if (require.main === module) {
  Promise.resolve().then(()=>execute(validate(process.argv.slice(2)))).then(r=>process.stdout.write(JSON.stringify(r)+'\n')).catch(e=>{process.stderr.write('Headless fixture failed: '+e.message+'\n');process.exitCode=1;});
}
module.exports={validate,execute};
