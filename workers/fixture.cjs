// SPDX-License-Identifier: Apache-2.0
'use strict';
const { chromium, firefox, webkit } = require('playwright-core');
const { version } = require('playwright-core/package.json');
const PIN = '1.65.2';
const ENGINES = new Map([['chromium',chromium],['firefox',firefox],['webkit',webkit]]);
const FORMATS = new Set(['json','png','pdf']);
// Equal to maxTimeout in cmd/gc-headless/main.go. The CLI enforces the caller's own, shorter
// deadline from outside, so a smaller value here would silently override what the caller chose.
const LAUNCH_LIMIT_MS = 45000;
const FIXTURE = '<!doctype html><html lang="en"><head><meta charset="utf-8"><title>Headless fixture</title><meta http-equiv="Content-Security-Policy" content="default-src \'none\'; script-src \'unsafe-inline\'; style-src \'unsafe-inline\'"></head><body><main><h1>Headless fixture</h1><button id="advance" onclick="document.getElementById(\'state\').textContent=\'verified\'">Verify action</button><p role="status" id="state">ready</p></main></body></html>';
function validate(args) {
  if (args.length === 1 && args[0] === 'doctor') return {mode:'doctor',engine:'chromium'};
  if (args.length === 3 && args[0] === 'fixture' && ENGINES.has(args[1]) && FORMATS.has(args[2])) {
    if (args[2] === 'pdf' && args[1] !== 'chromium') throw new Error('PDF requires Chromium');
    return {mode:'fixture',engine:args[1],format:args[2]};
  }
  throw new Error('Only doctor or fixture chromium|firefox|webkit json|png|pdf is supported');
}
async function execute(options) {
  if (version !== PIN) throw new Error('Unqualified Playwright dependency version');
  if (options.mode === 'doctor') return {engine:'chromium',playwright:version,scope:'fixed-fixture-only',sandboxRequired:true};
  const start=process.hrtime.bigint();
  const trace=[];
  const mark=stage=>trace.push({stage,elapsedMs:Number((process.hrtime.bigint()-start)/1000000n)});
  const type=ENGINES.get(options.engine);
  if (!type || !FORMATS.has(options.format) || (options.format === 'pdf' && options.engine !== 'chromium')) throw new Error('Unsupported engine/format');
  let browser, context, result;
  try {
    const launch={headless:true,timeout:LAUNCH_LIMIT_MS,handleSIGINT:true,handleSIGTERM:true,handleSIGHUP:true};
    if (options.engine === 'chromium') launch.chromiumSandbox=true;
    browser=await type.launch(launch);mark("browser_launched");
    const prefs=options.preferences;
    if(prefs&&(options.engine!=='chromium'||options.format!=='json'||!['light','dark','system'].includes(prefs.theme)||!['en-US','en-GB'].includes(prefs.locale)))throw Error('Invalid fixture preferences');
    context=await browser.newContext({viewport:{width:800,height:600},deviceScaleFactor:1,offline:true,serviceWorkers:'block',acceptDownloads:false,...(prefs?{locale:prefs.locale,colorScheme:prefs.theme==='system'?null:prefs.theme}:{})});
    await context.route('**/*', route=>route.abort());
    // One fixed, non-authentication test marker. No generic cookie or storage-state input.
    const mode=options.stateMode;
    const origin='https://headless-fixture.invalid/';
    const marker={name:'gc_fixture_checkpoint',value:'verified',url:origin,secure:true,httpOnly:true,sameSite:'Strict'};
    let stateBefore=false;
    async function observeMarker(){
      const rows=await context.cookies(origin);
      if(rows.length===0)return false;
      if(rows.length!==1||rows[0].name!==marker.name||rows[0].value!==marker.value||rows[0].domain!=='headless-fixture.invalid'||rows[0].path!=='/'||!rows[0].secure||!rows[0].httpOnly||rows[0].sameSite!=='Strict')throw Error('Unexpected fixture marker');
      return true;
    }
    if(mode){
      if(!prefs||!['capture','restore'].includes(mode))throw Error('Invalid fixture state mode');
      if(mode==='restore')await context.addCookies([marker]);
      stateBefore=await observeMarker();
      if(stateBefore!==(mode==='restore'))throw Error('Fixture marker restoration failed');
    }
    const page=await context.newPage();
    page.setDefaultTimeout(5000);
    await page.setContent(FIXTURE,{waitUntil:'domcontentloaded',timeout:5000});
    mark("fixture_rendered");
    const before=await page.getByRole('status').textContent();
    const semanticBefore=await page.locator("main").ariaSnapshot({timeout:5000});mark("before_observed");
    if (before !== 'ready') throw new Error('Unexpected initial fixture state');
    await page.getByRole('button',{name:'Verify action'}).click();
    mark("action_completed");
    const state=await page.getByRole('status').textContent(), title=await page.title();
    const semanticAfter=await page.locator("main").ariaSnapshot({timeout:5000});
    if (state !== 'verified' || title !== 'Headless fixture') throw new Error('Fixture verification failed');
    mark("after_verified");
    result={semantic:{before:semanticBefore,after:semanticAfter},trace,engine:options.engine,browserVersion:browser.version(),playwright:version,title,before,state,format:options.format,scope:'fixed-fixture-only'};
    if(mode){
      if(mode==='capture')await context.addCookies([marker]);
      const after=await observeMarker();
      if(!after)throw Error('Fixture marker capture failed');
      result.fixtureState={before:stateBefore,after};
    }
    if(prefs){
      const actual=await page.evaluate(()=>({locale:navigator.language,dark:matchMedia('(prefers-color-scheme: dark)').matches}));
      if(actual.locale!==prefs.locale||(prefs.theme!=='system'&&actual.dark!==(prefs.theme==='dark')))throw Error('Preference verification failed');
      result.preferences={theme:prefs.theme,...actual};
    }
    if (options.format === 'png') result.artifact=(await page.screenshot({type:'png',timeout:5000})).toString('base64');
    if (options.format === 'pdf') result.artifact=(await page.pdf({format:'A4',printBackground:true})).toString('base64');
    mark("artifact_ready");
  } finally {
    try { if(context) await context.close(); } finally { if(browser) await browser.close(); }
  }
  mark("browser_closed");
  result.durationMs=Number((process.hrtime.bigint()-start)/1000000n);
  return result;
}
async function renderDocument(raw,format){
  const crypto=require('node:crypto'),hash=b=>crypto.createHash('sha256').update(b).digest('hex');
  const d=JSON.parse(raw.toString('utf8'));
  if(version!==PIN||!['png','pdf'].includes(format)||!d||Object.keys(d).sort().join(',')!=='paragraphs,title,version'||d.version!==1||typeof d.title!=='string'||Buffer.byteLength(d.title)>256||!Array.isArray(d.paragraphs)||d.paragraphs.length<1||d.paragraphs.length>12)throw Error('Invalid document request');
  for(const s of [d.title,...d.paragraphs])if(typeof s!=='string'||!s.trim()||Buffer.byteLength(s)>2048||/[\x00-\x08\x0b-\x1f\x7f\ufffd]/u.test(s))throw Error('Invalid document text');
  const escape=s=>s.replace(/[&<>"']/g,c=>({'&':'&amp;','<':'&lt;','>':'&gt;','"':'&quot;',"'":'&#39;'}[c]));
  const html='<!doctype html><html lang="en"><head><meta charset="utf-8"><meta http-equiv="Content-Security-Policy" content="default-src \'none\'; style-src \'unsafe-inline\'; base-uri \'none\'; form-action \'none\'"><title>Headless document</title><style>body{font:16px sans-serif;margin:36px;color:#202124;background:white}h1{font-size:26px;overflow-wrap:anywhere;white-space:pre-wrap}p{line-height:1.55;white-space:pre-wrap;overflow-wrap:anywhere;break-inside:avoid}main{max-width:720px}</style></head><body><main><h1>'+escape(d.title)+'</h1>'+d.paragraphs.map(p=>'<p>'+escape(p)+'</p>').join('')+'</main></body></html>';
  let browser,context;
  try{
    browser=await chromium.launch({headless:true,chromiumSandbox:true,timeout:LAUNCH_LIMIT_MS});
    context=await browser.newContext({viewport:{width:800,height:600},deviceScaleFactor:1,offline:true,javaScriptEnabled:false,serviceWorkers:'block',acceptDownloads:false});
    let requests=0;
    await context.route('**/*',route=>{requests++;return route.abort()});
    const page=await context.newPage();
    await page.setContent(html,{waitUntil:'domcontentloaded',timeout:5000});
    const h=await page.locator('main > h1').textContent({timeout:5000});
    const paragraphs=await page.locator('main > p').allTextContents();
    if(h!==d.title||paragraphs.length!==d.paragraphs.length||paragraphs.some((p,i)=>p!==d.paragraphs[i])||await page.locator('script,iframe,object,embed,img,link,form,a').count()!==0||requests!==0||page.url()!=='about:blank')throw Error('Document structure verification failed');
    if(format==='png'&&await page.evaluate(()=>document.documentElement.scrollHeight)>3200)throw Error('PNG height limit; use PDF');
    const artifact=format==='png'?await page.screenshot({type:'png',fullPage:true,timeout:5000}):await page.pdf({format:'A4',printBackground:true});
    if(requests!==0||page.url()!=='about:blank'||artifact.length>2*1024*1024)throw Error('Document boundary verification failed');
    return {engine:'chromium',browserVersion:browser.version(),playwright:version,scope:'structured-document-only',state:'rendered',format,artifact:artifact.toString('base64'),document:{inputSha256:hash(raw),textSha256:hash([h,...paragraphs].join('\n')),paragraphs:paragraphs.length,scriptDisabled:true,networkDenied:true}};
  }finally{try{if(context)await context.close()}finally{if(browser)await browser.close()}}
}
if (require.main === module) {
  Promise.resolve().then(()=>execute(validate(process.argv.slice(2)))).then(r=>process.stdout.write(JSON.stringify(r)+'\n')).catch(e=>{process.stderr.write('Headless fixture failed: '+e.message+'\n');process.exitCode=1;});
}
module.exports={validate,execute,renderDocument};
