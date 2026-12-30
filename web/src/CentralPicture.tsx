import {useEffect,useState} from 'react'
import {api,errText} from './api'

type Call={Number:string;Type:string;Priority:number;Status:string;Created:string;Match:string[]|null;Linked:boolean;Assigned:number}
type Picture={Brief:string;AsOf:string;Review:string[];Board:Call[]}
export function CentralPicture({number,manage}:{number:string;manage:boolean}){
 const [data,set]=useState<Picture>()
 const [error,fail]=useState('')
 const [revision,bump]=useState(0)
 useEffect(()=>{
 let active=true
 let timer:ReturnType<typeof setTimeout>
 async function load(){
 try{
 const p=await api.get<Picture>('/central/picture/'+encodeURIComponent(number))
 if(active){set(p);fail('')}
 }catch(e){if(active){set(undefined);fail(errText(e))}}
 if(active)timer=setTimeout(load,5000)
 }
 void load()
 return()=>{active=false;clearTimeout(timer)}
 },[number,revision])
 async function link(c:Call){
 try{await api.post('/central/link/'+encodeURIComponent(number),{Other:c.Number,Linked:!c.Linked});bump(v=>v+1)}
 catch(e){fail(errText(e))}
 }
 return <section className="panel p-3 space-y-2">
 <h3 className="font-semibold">Incident picture {data&&<small className="text-slate-400"> · {new Date(data.AsOf).toLocaleTimeString()}</small>}</h3>
 {error&&<p role="alert">{error}</p>}
 {data&&<>
 <p>{data.Brief}</p>
 {data.Review.map((v,i)=><p key={i} className="text-amber-300">{v}</p>)}
 <details><summary className="cursor-pointer">Incident board · priority and age</summary>
 <div className="max-h-64 overflow-auto">
 {data.Board.map(c=><div className="py-2 border-b border-slate-700" key={c.Number}>
 <strong>P{c.Priority} · {c.Number}</strong> · {c.Type} · {c.Status} · {c.Assigned} assigned · {Math.max(0,Math.floor((Date.parse(data.AsOf)-Date.parse(c.Created))/60000))} min
 {c.Linked&&<span> · Linked</span>}
 {!!c.Match?.length&&<p className="text-amber-300">Possible connection · {c.Match.join(', ')}</p>}
 {manage&&c.Number!==number&&<button className="btn text-xs" onClick={()=>link(c)}>{c.Linked?'Unlink':'Link'} {c.Number}</button>}
 </div>)}</div></details></>}
 </section>
}

export function PhraseRehearsal(){
 const [phrase,change]=useState('')
 const [message,show]=useState('')
 const [busy,setBusy]=useState(false)
 async function submit(action:string){
 setBusy(true)
 try{await api.post('/mdt/duress-rehearsal',{Action:action,Phrase:phrase});show(action==='save'?'Saved for rehearsal only.':'Phrase matched. No alert sent.')}
 catch(e){show(errText(e))}
 finally{change('');setBusy(false)}
 }
 return <details onToggle={e=>{if(!e.currentTarget.open)change('')}}>
 <summary className="cursor-pointer">Personal duress phrase · rehearsal only</summary>
 <p className="text-amber-300 my-2">Radio detection is off. This will not send help. Do not transmit your phrase.</p>
 <input className="input" type="password" autoComplete="new-password" aria-label="Personal rehearsal phrase" placeholder="4 to 10 English words" maxLength={120} value={phrase} onChange={e=>change(e.target.value)}/>
 <button type="button" className="btn" disabled={busy||!phrase} onClick={()=>submit('save')}>Save or replace</button>
 <button type="button" className="btn" disabled={busy||!phrase} onClick={()=>submit('verify')}>Verify privately</button>
 <p role="status">{message}</p></details>
}
