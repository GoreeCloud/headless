// SPDX-License-Identifier: Apache-2.0
import React,{useState} from 'react';
export default function LibraryPanel({overview,call,refreshKey,onJob}){
 const [records,setRecords]=useState([]),[loaded,setLoaded]=useState(false),[busy,setBusy]=useState(false),[error,setError]=useState(''),[notice,setNotice]=useState(''),[name,setName]=useState(''),[job,setJob]=useState(''),[reference,setReference]=useState(''),[limit,setLimit]=useState(0),[report,setReport]=useState(null),[confirm,setConfirm]=useState(null);
 const jobs=(overview?.jobs||[]).filter(j=>j.kind!=='document'&&j.state==='succeeded'&&j.format==='png'&&j.result);
 const baselines=records.filter(r=>r.kind==='baseline'),chosen=baselines.find(r=>r.name===reference);
 const selected=jobs.find(j=>j.id===job);
 const allowed=selected&&(overview?.policy!=='isolated-only'||selected.profile==='isolated');
 const validName=/^[a-z][a-z0-9-]{0,39}$/.test(name);
 async function load(){const r=await call('library');setRecords(await r.json());setLoaded(true)}
 async function perform(fn){setBusy(true);setError('');setNotice('');try{await fn()}catch(e){setError(e.message)}finally{setBusy(false)}}
 async function request(q){const r=await call('library',{method:'POST',body:JSON.stringify(q)});return r.json()}
 React.useEffect(()=>{if(!loaded||!refreshKey)return;perform(load)},[refreshKey]);
 function act(q){return perform(async()=>{const v=await request(q);if(v.job){setNotice('Saved workflow submitted.');await onJob()}else if(v.visual){setReport(v)}else{setNotice(q.action==='remove'?'Record removed.':'Baseline saved.');await load()}setConfirm(null)})}
 return <section className="panel library-panel" aria-labelledby="library-title">
 <div className="section-head"><h2 id="library-title">Persistent library</h2><span className="pill">Owner-local</span></div>
 <p>Save immutable workflow definitions in Workflow Studio. Save verified PNG jobs as named baselines here. Definitions survive a service restart.</p>
 <button type="button" disabled={busy} onClick={()=>perform(load)}>{loaded?'Refresh library':'Open library'}</button>
 {error&&<p role="alert">{error}</p>}{notice&&<p role="status">{notice}</p>}
 {loaded&&<>
 <p>{records.filter(r=>r.kind==='workflow').length}/16 workflows · {baselines.length}/16 baselines</p>
 {records.length===0?<p>No saved records.</p>:<div className="library-records">{records.map(r=><article key={r.kind+'-'+r.name}>
 <strong>{r.name}</strong><p>{r.kind==='workflow'?r.steps+' steps · '+r.policy:r.engine+' · '+r.profile+' · '+r.browserVersion}</p>
 <div className="workflow-tools">{r.kind==='workflow'&&<button type="button" disabled={busy||!overview?.accepting||(overview?.policy==='isolated-only'&&r.policy!=='isolated-only')} onClick={()=>act({action:'run-workflow',name:r.name})} aria-label={'Run saved '+r.name}>Run saved workflow</button>}
 <button type="button" disabled={busy} aria-label={'Remove saved '+r.name} onClick={()=>setConfirm(r)}>Remove record</button></div>
 {confirm?.kind===r.kind&&confirm?.name===r.name&&<div role="group" aria-label={'Confirm removal '+r.name}><p>Remove this saved {r.kind}? This does not remove any job.</p><button type="button" disabled={busy} onClick={()=>act({action:'remove',kind:r.kind,name:r.name,sha256:r.sha256})}>Confirm removal</button> <button type="button" onClick={()=>setConfirm(null)}>Keep record</button></div>}
 </article>)}</div>}
 <h3>Save or check a baseline</h3>
 <label>Completed PNG job<select aria-label="Library PNG job" value={job} disabled={busy} onChange={e=>{setJob(e.target.value);setReport(null)}}><option value="">Select a verified PNG</option>{jobs.map(j=><option key={j.id} value={j.id}>{j.engine} · {j.profile} · {j.id.slice(0,8)}</option>)}</select></label>
 <label>New baseline name<input aria-label="New baseline name" value={name} maxLength={40} onChange={e=>setName(e.target.value)}/></label>
 <button type="button" disabled={busy||!allowed||!validName} onClick={()=>act({action:'save-baseline',name,jobId:job})}>Save baseline</button>
 <label>Saved baseline<select aria-label="Saved baseline" value={reference} disabled={busy} onChange={e=>{setReference(e.target.value);setReport(null)}}><option value="">Select baseline</option>{baselines.map(r=><option key={r.name} value={r.name}>{r.name}</option>)}</select></label>
 <label>Check threshold (basis points)<input aria-label="Check threshold (basis points)" type="number" min="0" max="10000" step="1" value={limit} onChange={e=>{setLimit(Number(e.target.value));setReport(null)}}/></label>
 <p className="profile-note">Compare a retained PNG with the saved reference. Matching engine, profile and browser version required. Run a fresh fixture first for a new observation.</p>
 <button type="button" disabled={busy||!allowed||!chosen||chosen.engine!==selected?.engine||chosen.profile!==selected?.profile||!Number.isInteger(limit)||limit<0||limit>10000} onClick={()=>act({action:'check-baseline',name:reference,jobId:job,maxChangedBps:limit})}>Check saved baseline</button>
 {report&&<div role="status"><strong>{report.status==='passed'?'Baseline within threshold':'Baseline change detected'}</strong><p>{report.visual.changedPixels.toLocaleString()} changed pixels · {report.semanticChanged?'Semantic change':'No semantic change'}</p></div>}
 </>}</section>
}
