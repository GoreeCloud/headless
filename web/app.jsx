// SPDX-License-Identifier: Apache-2.0
import React,{useState,useEffect,useCallback} from 'react';
import {createRoot} from 'react-dom/client';
import './gc-ui/tokens.css';
import './style.css';
const label=s=>s.charAt(0).toUpperCase()+s.slice(1);
function App(){
 const [token,setToken]=useState(''),[entry,setEntry]=useState(''),[overview,setOverview]=useState(null),[engines,setEngines]=useState([]),[engine,setEngine]=useState('chromium'),[format,setFormat]=useState('png'),[busy,setBusy]=useState(false),[error,setError]=useState(''),[notice,setNotice]=useState(''),[dark,setDark]=useState(false);
 const call=useCallback(async(route,opts={},key=token)=>{
  const response=await fetch('/console/'+route,{...opts,headers:{Authorization:'Bearer '+key,...(opts.body?{'Content-Type':'application/json'}:{})},cache:'no-store',redirect:'error'});
  if(!response.ok)throw new Error('Request rejected ('+response.status+'). Check pairing or service state.');
  return response;
 },[token]);
 const refresh=useCallback(async()=>{try{const r=await call('overview');setOverview(await r.json());setError('')}catch(e){setOverview(null);setError(e.message)}},[call]);
 useEffect(()=>{if(!token)return;refresh();const id=setInterval(refresh,1500);return()=>clearInterval(id)},[token,refresh]);
 useEffect(()=>{document.documentElement.dataset.gcTheme=dark?'dark':'light'},[dark]);
 async function connect(e){e.preventDefault();setBusy(true);setError('');try{const [o,g]=await Promise.all([call('overview',{},entry),call('engines',{},entry)]);setOverview(await o.json());setEngines(await g.json());setToken(entry);setEntry('')}catch(e){setError(e.message)}finally{setBusy(false)}}
 async function action(fn){setBusy(true);setError('');setNotice('');try{await fn();await refresh()}catch(e){setError(e.message)}finally{setBusy(false)}}
 const formats=engines.find(x=>x.engine===engine)?.formats||[];
 return <><a className="skip" href="#main">Skip to content</a><header><div className="brand"><span className="mark" aria-hidden="true">H</span><div>Headless<small>GOREECLOUD / CONSOLE</small></div></div><div className="head-actions"><span className="local">Local preview</span><button className="quiet" onClick={()=>setDark(!dark)} aria-label={dark?'Use light theme':'Use dark theme'}>{dark?'Light':'Dark'}</button>{token&&<button className="quiet" onClick={()=>{setToken('');setEntry('');setOverview(null);setNotice('');setError('')}}>Disconnect</button>}</div></header>
 <main id="main" className="shell">
 {!token?<section className="pair"><p className="eyebrow">PRIVATE WORKSPACE</p><h1>Connect to Headless</h1><p>Open the pairing file printed by the console command locally. Paste its contents to connect. The code stays in this tab's memory.</p><form onSubmit={connect}><label htmlFor="pairing">Pairing code</label><input id="pairing" type="password" value={entry} onChange={e=>setEntry(e.target.value)} required autoComplete="off" spellCheck={false}/><button className="primary" disabled={busy||entry.length!==64}>Connect</button></form>{error&&<p role="alert" className="error">{error}</p>}</section>:<>
 <section className="intro"><div><p className="eyebrow">EXECUTION WORKSPACE</p><h1>Browser jobs</h1><p>Run controlled fixtures and inspect verified browser artifacts.</p></div><span className="pill">{overview?'Connected':'Unavailable'}</span></section>
 {error&&<p role="alert" className="error">{error}</p>}{notice&&<p role="status" className="notice">{notice}</p>}
 <section className="metrics" aria-label="Live capacity"><div><span>Active workers</span><strong>{overview?overview.active+' / 1':'—'}</strong></div><div><span>Retained jobs</span><strong>{overview?overview.retained+' / '+overview.limit:'—'}</strong></div><div><span>Admission</span><strong className="admission">{overview?(overview.accepting?'Available':'Busy / full'):'Unknown'}</strong></div></section>
 <div className="workspace"><section className="panel"><h2>New fixture</h2><p>Choose an engine and output format. Arbitrary URLs and scripts are disabled.</p><form onSubmit={e=>{e.preventDefault();action(async()=>{await call('jobs',{method:'POST',body:JSON.stringify({engine,format,timeoutMs:45000})});setNotice('Job submitted.')})}}>
 <label htmlFor="engine">Browser engine</label><select id="engine" value={engine} onChange={e=>{setEngine(e.target.value);setFormat('png')}}>{engines.filter(x=>x.formats.length).map(x=><option key={x.engine}>{x.engine}</option>)}</select>
 <label htmlFor="format">Output format</label><select id="format" value={format} onChange={e=>setFormat(e.target.value)}>{formats.map(x=><option key={x}>{x}</option>)}</select>
 <button className="primary" disabled={busy||!overview?.accepting}>Run fixture</button></form><div className="scope"><strong>Execution boundary</strong><p>Owner-local · Fixed fixture · One active job · Memory-only results</p></div></section>
 <section className="panel jobs"><div className="section-head"><h2>Recent jobs</h2><button className="quiet" disabled={busy} onClick={refresh}>Refresh</button></div>
 {!overview?<p>Service unavailable. Reconnect or refresh.</p>:overview.jobs.length===0?<div className="empty"><strong>No jobs yet</strong><p>Run a fixture to see its verified result here.</p></div>:<div className="job-list">{overview.jobs.map(j=><article key={j.id} className="job"><div className="job-top"><div><strong>{label(j.engine)} · {j.format.toUpperCase()}</strong><small>{new Date(j.created).toLocaleString()}</small></div><span className={'status '+j.state}>{label(j.state)}</span></div>{j.result&&<p>{j.result.state} · {j.result.durationMs} ms{j.result.bytes>0?' · '+j.result.bytes.toLocaleString()+' bytes':''}</p>}{j.error&&<p>{j.error}</p>}<div className="job-actions">{j.state==='succeeded'&&j.format!=='json'&&<button disabled={busy} onClick={()=>action(async()=>{const r=await call('jobs/'+j.id+'/artifact');const blob=await r.blob();const url=URL.createObjectURL(blob);const a=document.createElement('a');a.href=url;a.download='fixture-'+j.id.slice(0,8)+'.'+j.format;a.click();setTimeout(()=>URL.revokeObjectURL(url),1000);setNotice('Verified artifact download initiated.')})}>Download</button>}<button className="quiet" disabled={busy||j.state==='cancelling'} onClick={()=>action(async()=>{await call('jobs/'+j.id,{method:'DELETE'});setNotice(j.finished?'Record removed.':'Cancellation requested.')})}>{j.finished?'Remove':'Cancel'}</button></div></article>)}</div>}
 </section></div><section className="panel engines"><h2>Engine capabilities</h2><div>{engines.map(e=><article key={e.engine}><strong>{label(e.engine)}</strong><p>{e.status==='research'?'Research only':e.formats.map(x=>x.toUpperCase()).join(' · ')}</p></article>)}</div></section></>}
 </main><footer>GoreeCloud Headless · Developer preview · No remote access</footer></>
}
createRoot(document.getElementById('root')).render(<App/>);
