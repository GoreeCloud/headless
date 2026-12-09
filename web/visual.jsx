// SPDX-License-Identifier: Apache-2.0
import React,{useEffect,useState} from 'react';
export default function VisualGuard({overview,call}){
 const [a,setA]=useState(''),[b,setB]=useState(''),[limit,setLimit]=useState(0),[result,setResult]=useState(null),[mask,setMask]=useState(''),[busy,setBusy]=useState(false),[error,setError]=useState('');
 const jobs=(overview?.jobs||[]).filter(j=>j.kind!=='document'&&j.state==='succeeded'&&j.format==='png'&&j.result);
 const selected=jobs.some(j=>j.id===a)&&jobs.some(j=>j.id===b)&&a!==b;
 const valid=selected&&Number.isInteger(limit)&&limit>=0&&limit<=10000;
 useEffect(()=>{
  if(!result){setMask('');return}
  const bytes=Uint8Array.from(atob(result.mask),c=>c.charCodeAt(0));
  const url=URL.createObjectURL(new Blob([bytes],{type:'image/png'}));
  setMask(url);return()=>URL.revokeObjectURL(url)
 },[result]);
 function change(fn,v){fn(v);setResult(null);setError('')}
 async function compare(e){e.preventDefault();if(!valid||busy)return;setBusy(true);setError('');setResult(null);try{
  const response=await call('visual/compare',{method:'POST',body:JSON.stringify({baselineId:a,candidateId:b,maxChangedBps:limit})});
  setResult(await response.json())
 }catch(e){setError(e.message)}finally{setBusy(false)}}
 const options=jobs.map(j=><option key={j.id} value={j.id}>{j.engine} · {j.profile} · {j.id.slice(0,8)}</option>);
 return <section className="panel visual-guard" aria-labelledby="visual-title">
 <div className="section-head"><h2 id="visual-title">VisualGuard</h2><span className="pill">Exact pixels</span></div>
 <p>Compare two completed PNG fixture jobs. Results are temporary, and no images are uploaded.</p>
 {jobs.length<2?<p>Run at least two PNG fixtures before comparing.</p>:null}
 <form onSubmit={compare}><div className="visual-fields">
 <label>Baseline screenshot<select aria-label="Baseline screenshot" value={a} disabled={busy} onChange={e=>change(setA,e.target.value)}><option value="">Select baseline</option>{options}</select></label>
 <label>Candidate screenshot<select aria-label="Candidate screenshot" value={b} disabled={busy} onChange={e=>change(setB,e.target.value)}><option value="">Select candidate</option>{options}</select></label>
 <label>Allowed change (basis points)<input aria-label="Allowed change (basis points)" type="number" min="0" max="10000" step="1" value={limit} disabled={busy} onChange={e=>change(setLimit,Number(e.target.value))}/></label></div>
 <p className="profile-note">{Number.isFinite(limit)?(limit/100).toFixed(2):'—'}% permitted. Zero means exact match.</p>
 <button className="primary" disabled={!valid||busy}>Compare screenshots</button></form>
 {error&&<p role="alert" className="error">{error}</p>}
 {result&&<div className="visual-result" aria-live="polite">
 <h3>{result.receipt.status==='passed'?'Within threshold':'Change exceeds threshold'}</h3>
 <p><strong>{result.receipt.changedPercent.toFixed(4)}%</strong> changed · {result.receipt.changedPixels.toLocaleString()} of {result.receipt.pixels.toLocaleString()} pixels</p>
 {(!result.sameEngineVersion||!result.sameProfile)&&<p>Different engine, browser version or profile. Rendering differences are not automatically defects.</p>}
 {result.receipt.bounds&&<p>Change bounds: {result.receipt.bounds.width} × {result.receipt.bounds.height} px at ({result.receipt.bounds.x}, {result.receipt.bounds.y})</p>}
 {mask&&<figure><img src={mask} alt="Pixel difference mask: magenta marks changed pixels; gray marks unchanged pixels."/><figcaption>Magenta: changed · Gray: unchanged</figcaption></figure>}
 <details><summary>Integrity receipts</summary><p>Baseline SHA-256: <code>{result.receipt.baselineSha256}</code></p><p>Candidate SHA-256: <code>{result.receipt.candidateSha256}</code></p><p>Mask SHA-256: <code>{result.maskSha256}</code></p></details>
 </div>}</section>
}
