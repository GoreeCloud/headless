// SPDX-License-Identifier: Apache-2.0
import React,{useState} from 'react';
export default function SessionPanel({call}){
 const [rows,setRows]=useState([]),[loaded,setLoaded]=useState(false),[busy,setBusy]=useState(false),[error,setError]=useState('');
 async function load(){setBusy(true);setError('');try{const r=await call('sessions');setRows(await r.json());setLoaded(true)}catch(e){setRows([]);setLoaded(false);setError(e.message)}finally{setBusy(false)}}
 return <section className="panel library-panel" aria-labelledby="session-title"><div className="section-head"><h2 id="session-title">SessionVault</h2><span className="pill">Encrypted · Local</span></div>
 <p>Inspect encrypted records without unlocking them. Names, creation times, declared expiration and ciphertext digests are visible metadata, not authenticated until native key verification.</p>
 <button type="button" disabled={busy} onClick={load}>{loaded?'Refresh SessionVault':'Open SessionVault inventory'}</button>
 {error&&<p role="alert">{error}</p>}
 {loaded&&<><p role="status">{rows.length}/16 encrypted records</p>
 {rows.length===0?<p>No encrypted records.</p>:<div className="library-records">{rows.map(r=><article key={r.name}><strong>{r.name}</strong>
 <p>Created: {new Date(r.created).toLocaleString()}</p>
 <p>{r.expiresAt?(Date.parse(r.expiresAt)<=Date.now()?'Declared expiration elapsed':'Declared expiration: '+new Date(r.expiresAt).toLocaleString()):'No declared expiration (legacy or unlimited)'}</p>
 {r.revokedAt&&<p>Locally revoked · {new Date(r.revokedAt).toLocaleString()} (unverified receipt)</p>}
 <details><summary>Record digest</summary><p><code>{r.sha256}</code></p></details>
 </article>)}</div>}
 <p>Use the native SessionVault commands to authenticate, run, checkpoint, rotate, revoke, back up or remove records. No key, decrypted preferences, browser state or ciphertext is sent to this panel.</p>
 </>}</section>
}
