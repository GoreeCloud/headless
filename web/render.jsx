// SPDX-License-Identifier: Apache-2.0
import React,{useState,useRef} from 'react';
const templates={
 note:{title:'Private note',paragraphs:['Write your note here.']},
 report:{title:'Status report',paragraphs:['Summary','Progress','Next steps']},
 letter:{title:'Letter',paragraphs:['Dear recipient,','Write your message here.','Kind regards,']}
};
const bytes=s=>new TextEncoder().encode(s).length;
const textOK=s=>s.trim()&&!/[\x00-\x08\x0b-\x1f\x7f\ufffd]/u.test(s);
export default function RenderStudio({overview,busy,submit}){
 const [title,setTitle]=useState(''),[paragraphs,setParagraphs]=useState(['']),[format,setFormat]=useState('pdf');
 const next=useRef(1),[ids,setIds]=useState([0]);
 const change=(i,v)=>setParagraphs(p=>p.map((x,k)=>k===i?v:x));
 const template=name=>{const t=templates[name];setTitle(t.title);setParagraphs([...t.paragraphs]);setIds(t.paragraphs.map(()=>next.current++))};
 const d={version:1,title,paragraphs};
 const valid=textOK(title)&&bytes(title)<=256&&paragraphs.every(p=>textOK(p)&&bytes(p)<=2048)&&bytes(JSON.stringify(d))<=32768;
 return <section className="panel render-studio" aria-labelledby="render-title">
 <div className="section-head"><h2 id="render-title">RenderFlow Studio</h2><span className="pill">Offline · Isolated</span></div>
 <p>Create a private text document and render it to PNG or PDF. No HTML, scripts, remote images or website navigation. Drafts stay in this tab; submitted artifacts are retained in service memory until removed, expired or stopped. Downloads are not encrypted.</p>
 <form onSubmit={e=>{e.preventDefault();if(valid&&!busy&&overview?.accepting)submit(format,d)}}>
 <div className="workflow-tools" aria-label="Document templates">{Object.keys(templates).map(k=><button key={k} type="button" disabled={busy} onClick={()=>template(k)}>{k[0].toUpperCase()+k.slice(1)} template</button>)}</div>
 <label htmlFor="render-document-title">Document title</label><input id="render-document-title" value={title} maxLength={256} onChange={e=>setTitle(e.target.value)} autoComplete="off"/>
 <div className="render-paragraphs">{paragraphs.map((p,i)=><div key={ids[i]}><label htmlFor={'render-p-'+ids[i]}>Paragraph {i+1}</label><textarea id={'render-p-'+ids[i]} rows={3} value={p} maxLength={2048} onChange={e=>change(i,e.target.value)}/><div className="workflow-tools"><span className="profile-note">{bytes(p)}/2048 bytes</span><button type="button" disabled={busy||paragraphs.length===1} aria-label={'Remove paragraph '+(i+1)} onClick={()=>{setParagraphs(paragraphs.filter((_,k)=>k!==i));setIds(ids.filter((_,k)=>k!==i))}}>Remove</button></div></div>)}</div>
 <div className="workflow-tools"><button type="button" disabled={busy||paragraphs.length===12} onClick={()=>{setParagraphs([...paragraphs,'']);setIds([...ids,next.current++])}}>Add paragraph</button><span className="profile-note">{paragraphs.length}/12 paragraphs</span><button type="button" onClick={()=>{setTitle('');setParagraphs(['']);setIds([next.current++])}}>Clear draft</button></div>
 <label htmlFor="render-format">Document format</label><select id="render-format" value={format} onChange={e=>setFormat(e.target.value)}><option value="pdf">PDF · A4 pages</option><option value="png">PNG · full page</option></select>
 {!valid&&<p role="status">Enter a title and nonempty paragraphs within the byte limits.</p>}
 <button className="primary" disabled={!valid||busy||!overview?.accepting}>Render document</button>
 </form></section>
}
