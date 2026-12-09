// SPDX-License-Identifier: Apache-2.0
import React,{useState} from 'react';
export default function SchedulePanel({call}){
 const [rows,setRows]=useState([]),[refs,setRefs]=useState([]),[loaded,setLoaded]=useState(false),[busy,setBusy]=useState(false),[error,setError]=useState(''),[notice,setNotice]=useState(''),[name,setName]=useState(''),[baseline,setBaseline]=useState(''),[interval,setInterval]=useState(300),[threshold,setThreshold]=useState(0),[edits,setEdits]=useState({});
 const validInterval=n=>Number.isInteger(n)&&n>=60&&n<=86400;
 const valid=/^[a-z][a-z0-9-]{0,39}$/.test(name)&&refs.some(r=>r.name===baseline)&&validInterval(interval)&&Number.isInteger(threshold)&&threshold>=0&&threshold<=10000;
 async function load(){
  const [s,l]=await Promise.all([call('schedules'),call('library')]);
  const data=await s.json(),library=await l.json();setRows(data);setRefs(library.filter(r=>r.kind==='baseline'&&r.engine==='chromium'&&r.profile==='isolated'));setLoaded(true);
 }
 async function perform(fn){setBusy(true);setError('');setNotice('');try{await fn()}catch(e){setError(e.message)}finally{setBusy(false)}}
 function act(q){return perform(async()=>{await call('schedules',{method:'POST',body:JSON.stringify(q)});await load();setNotice(q.action==='configure'?'Schedule saved. No runner started.':'Schedule updated.')})}
 return <section className="panel library-panel" aria-labelledby="schedule-title"><div className="section-head"><h2 id="schedule-title">ChangeSense schedules</h2><span className="pill">Opt-in · Foreground</span></div>
 <p>Manage up to eight named schedules. Configuration does not start monitoring. Use the native foreground runner to perform checks.</p>
 <button type="button" disabled={busy} onClick={()=>perform(load)}>{loaded?'Refresh schedules':'Open schedules'}</button>
 {error&&<p role="alert">{error}</p>}{notice&&<p role="status">{notice}</p>}
 {loaded&&<>
 <p>{rows.filter(r=>r.name).length}/8 named schedules</p>
 <div className="library-records">{rows.map(({name:n,state:s})=><article key={n||'legacy'}>
 <strong>{n||'Default (legacy)'}</strong><p>{s.baseline} · {s.paused?'Paused':'Configured'} · {s.intervalSeconds}s interval</p>
 <p>Next due: {new Date(s.nextDue).toLocaleString()} · {(s.maxChangedBps/100).toFixed(2)}% tolerance</p>
 <p>{s.history.length} retained observations · {s.episode?'Active change episode':'No active change episode'}</p>
 {n&&<div className="workflow-tools"><button type="button" disabled={busy} aria-label={(s.paused?'Resume ':'Pause ')+n} onClick={()=>act({action:s.paused?'resume':'pause',name:n})}>{s.paused?'Resume schedule':'Pause schedule'}</button>
 {s.paused&&<><label>New interval (seconds)<input aria-label={'Interval for '+n} type="number" min="60" max="86400" value={edits[n]??s.intervalSeconds} onChange={e=>setEdits(v=>({...v,[n]:Number(e.target.value)}))}/></label><button type="button" disabled={busy||!validInterval(edits[n]??s.intervalSeconds)} onClick={()=>act({action:'interval',name:n,intervalSeconds:edits[n]??s.intervalSeconds})}>Save interval</button></>}</div>}
 <details className="outbox-view"><summary>Notification outbox · {(s.outbox||[]).length}/64 pending</summary>
 <p>Publication is performed explicitly by the native CLI with a scoped credential. Acceptance is not a delivery or read receipt.</p>
 {(s.outbox||[]).length>=64&&<p role="alert">Outbox full. Further checks are blocked until pending events are published.</p>}
 {(s.outbox||[]).length===0?<p>No pending events.</p>:<ul>{s.outbox.map(e=><li key={e.id}><strong>{e.event==="changed"?"Change detected":"Reference restored"}</strong><p>Event key: <code>headless-{e.id}</code></p><p>{e.topic?"Pinned topic: "+e.topic:"Destination not yet pinned"}</p></li>)}</ul>}
 <h4>Recent Notify acceptance receipts</h4>
 {(s.accepted||[]).length===0?<p>No confirmed acceptances.</p>:<ul>{[...s.accepted].reverse().map(e=><li key={e.id}><strong>Accepted · Cursor {e.cursor}</strong><p>Topic: {e.topic} · {new Date(e.at).toLocaleString()}</p><p>Event key: <code>headless-{e.id}</code></p></li>)}</ul>}
 <p><code>gc-headless monitor {n?'named '+n+' ':''}outbox</code></p></details>
 <p><code>gc-headless monitor {n?'named '+n+' ':''}run</code></p>
 <details><summary>Check history</summary>{s.history.length===0?<p>No observations yet.</p>:<ol>{[...s.history].reverse().map((h,i)=><li key={i}>{new Date(h.at).toLocaleString()} · {h.status}{h.visual?' · '+h.visual.changedPixels+' changed pixels':''}{h.event?' · '+h.event+' event':''}</li>)}</ol>}</details>
 </article>)}</div>
 <form onSubmit={e=>{e.preventDefault();if(valid&&!busy)act({action:'configure',name,baseline,intervalSeconds:interval,maxChangedBps:threshold})}}>
 <h3>New isolated schedule</h3><label>Schedule name<input aria-label="Schedule name" maxLength={40} value={name} onChange={e=>setName(e.target.value)}/></label>
 <label>Reference baseline<select aria-label="Schedule baseline" value={baseline} onChange={e=>setBaseline(e.target.value)}><option value="">Select isolated baseline</option>{refs.map(r=><option key={r.name}>{r.name}</option>)}</select></label>
 <label>Interval (seconds)<input aria-label="Schedule interval" type="number" min="60" max="86400" value={interval} onChange={e=>setInterval(Number(e.target.value))}/></label>
 <label>Threshold (basis points)<input aria-label="Schedule threshold" type="number" min="0" max="10000" value={threshold} onChange={e=>setThreshold(Number(e.target.value))}/></label>
 <button className="primary" disabled={!valid||busy||rows.filter(r=>r.name).length>=8}>Create schedule</button></form></>}</section>
}
