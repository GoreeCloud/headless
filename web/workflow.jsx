// SPDX-License-Identifier: Apache-2.0
import React,{useState} from 'react';
const step=(engine='chromium',profile='isolated')=>({engine,profile,timeoutMs:15000});
export default function WorkflowStudio({overview,engines,busy,submit,save}){
 const locked=overview?.policy==='isolated-only';
 const [selected,setSelected]=useState('isolated-only');
 const [name,setName]=useState('');
 const policy=locked?'isolated-only':selected;
 const [steps,setSteps]=useState(()=>[step(),step()]);
 const rows=steps.map(s=>policy==='isolated-only'?{...s,profile:'isolated',engine:'chromium'}:s);
 const total=rows.reduce((a,s)=>a+s.timeoutMs,0);
 const valid=rows.every(s=>Number.isInteger(s.timeoutMs)&&s.timeoutMs>=250&&s.timeoutMs<=45000)&&total<=90000;
 const change=(index,patch)=>setSteps(rows.map((s,i)=>i===index?{...s,...patch}:s));
 return <section className="panel workflow-studio" aria-labelledby="workflow-title">
 <div className="section-head"><h2 id="workflow-title">Workflow Studio</h2><span className="pill">Sequential · JSON</span></div>
 <p>Combine up to four controlled fixtures. The runner stops at the first failure and retains completed evidence.</p>
 <div className="workflow-tools"><button type="button" disabled={busy} onClick={()=>{setSelected('isolated-only');setSteps([step(),step()])}}>Isolated checks</button><button type="button" disabled={locked||busy} onClick={()=>{setSelected('mixed');setSteps(['chromium','firefox','webkit'].map(e=>step(e,'standard')))}}>Cross-browser checks</button></div>
 <form onSubmit={e=>{e.preventDefault();if(valid&&overview?.accepting&&!busy)submit({version:1,policy,steps:rows.map((s,i)=>({id:'step-'+(i+1),...s}))})}}>
 <label htmlFor="workflow-policy">Workflow policy</label><select id="workflow-policy" value={policy} disabled={locked||busy} onChange={e=>{setSelected(e.target.value);if(e.target.value==='isolated-only')setSteps(rows.map(s=>({...s,profile:'isolated',engine:'chromium'})))}}><option value="isolated-only">Isolated only</option><option value="mixed" disabled={locked}>Mixed</option></select>
 <div className="workflow-steps">{rows.map((s,i)=><fieldset key={i} disabled={busy}><legend>Step {i+1}</legend><div className="workflow-fields">
 <label>Profile<select aria-label={'Step '+(i+1)+' profile'} disabled={policy==='isolated-only'} value={s.profile} onChange={e=>change(i,{profile:e.target.value,engine:e.target.value==='isolated'?'chromium':s.engine})}><option value="isolated">Isolated</option><option value="standard" disabled={policy==='isolated-only'}>Standard</option></select></label>
 <label>Engine<select aria-label={'Step '+(i+1)+' engine'} value={s.engine} onChange={e=>change(i,{engine:e.target.value})}>{engines.filter(x=>x.formats.includes('json')&&(s.profile==='standard'||x.engine==='chromium')).map(x=><option key={x.engine}>{x.engine}</option>)}</select></label>
 <label>Deadline (ms)<input aria-label={'Step '+(i+1)+' deadline'} type="number" required min="250" max="45000" step="1" value={s.timeoutMs} onChange={e=>change(i,{timeoutMs:Number(e.target.value)})}/></label></div>
 <div className="workflow-tools"><button type="button" disabled={i===0} onClick={()=>{const n=[...rows];[n[i-1],n[i]]=[n[i],n[i-1]];setSteps(n)}} aria-label={'Move step '+(i+1)+' up'}>Move up</button><button type="button" disabled={i===rows.length-1} onClick={()=>{const n=[...rows];[n[i],n[i+1]]=[n[i+1],n[i]];setSteps(n)}} aria-label={'Move step '+(i+1)+' down'}>Move down</button><button type="button" disabled={rows.length===1} onClick={()=>setSteps(rows.filter((_,k)=>k!==i))} aria-label={'Remove step '+(i+1)}>Remove step</button></div></fieldset>)}</div>
 <div className="workflow-tools"><button type="button" disabled={rows.length>=4||busy} onClick={()=>setSteps([...rows,step()])}>Add step</button><span className="profile-note">{rows.length}/4 steps · {(total/1000).toFixed(2)}/90 s declared deadlines</span></div>
 {!valid&&<p role="alert">Each deadline must be 250–45,000 ms; total must not exceed 90 seconds.</p>}
 <button className="primary" disabled={!valid||busy||!overview?.accepting}>Run workflow</button><label>Save workflow name<input aria-label="Save workflow name" maxLength={40} value={name} onChange={e=>setName(e.target.value)}/></label><button type="button" disabled={!valid||busy||!/^[a-z][a-z0-9-]{0,39}$/.test(name)} onClick={()=>save(name,{version:1,policy,steps:rows.map((s,i)=>({id:"step-"+(i+1),...s}))})}>Save workflow definition</button></form></section>
}
