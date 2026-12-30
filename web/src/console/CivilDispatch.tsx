import {useEffect,useState} from 'react'
import {Link} from 'react-router-dom'
import {api,errText} from '../api'
import {Modal} from '../ui'
import {toast} from 'sonner'

type ServerRow={User:string;Name:string;Duty:string;Alert:string;Due:string;Job:string;GPS?:{Lat:number;Lon:number;At:string};Messages:{By:string;Note:string;At:string}[]}
type Job={ID:string;Assigned:string;Status:string;Deadline:string;Priority:string;Document:string;Revision:number}
type Summary={staff:ServerRow[];jobs:Job[]}
export function CivilDispatch(){
 const [open,show]=useState(false)
 const [data,set]=useState<Summary>()
 const [error,fail]=useState('')
 const [busy,lock]=useState(false)
 const [rev,reload]=useState(0)
 useEffect(()=>{
  let live=true,waiting=false
  async function refresh(){
   if(waiting)return
   waiting=true
   try{const d=await api.get<Summary>('/civil/dispatch')
    if(live){set(d);fail('')}
   }catch(e){if(live)fail(errText(e))}finally{waiting=false}
  }
  void refresh()
  const timer=setInterval(refresh,open?8000:30000)
  window.addEventListener('las-civil',refresh)
  return()=>{live=false;clearInterval(timer);window.removeEventListener('las-civil',refresh)}
 },[open,rev])
 async function send(body:object,form:HTMLFormElement){
  lock(true)
  try{await api.post('/civil/manage',{...body,Key:crypto.randomUUID()});form.reset();toast.success('Sent to Civil Service')}
  catch(e){toast.error(errText(e))}
  finally{lock(false);reload(x=>x+1)}
 }
 const staff=data?.staff||[]
 const jobs=data?.jobs||[]
 const pending=jobs.filter(j=>['Unassigned','Declined'].includes(j.Status))
 const alerts=staff.filter(p=>p.Alert).length
 return <>
 <button className={'btn px-2 '+(alerts?'bg-red-700 text-white':pending.length?'text-amber-300':'btn-ghost')} onClick={()=>show(true)} title="Process server dispatch">Civil {error?'!':alerts?alerts+' alert':pending.length||''}</button>
 {open&&<Modal open xl title="Civil dispatch" onClose={()=>show(false)} footer={<><Link className="btn btn-go" to="/civil">Full Civil Service desk</Link><button className="btn" onClick={()=>show(false)}>Close</button></>}>
 {error&&<p role="alert" className="text-amber-300">Updates unavailable. {error}</p>}
 {!data&&!error&&<p>Loading civil dispatch…</p>}
 <div className="grid gap-5 text-sm lg:grid-cols-2">
 <section className="space-y-3"><h3 className="font-semibold">Process servers · {staff.filter(p=>p.Duty!=='Off Duty').length} on duty</h3>
 {staff.map(p=><article key={p.User} className={'space-y-2 rounded-lg border p-3 '+(p.Alert?'border-red-500 bg-red-950/40':'border-slate-700')}>
 <div className="flex flex-wrap justify-between gap-1"><strong>{p.Name||p.User}</strong><span className={p.Duty==='Off Duty'?'text-slate-400':'text-emerald-300'}>{p.Duty}</span></div>
 {p.Alert&&<strong role="alert" className="block text-red-300">{p.Alert} · Open Civil Service for safety follow-up</strong>}
 {p.Job&&<p>{p.Job} · Check-out due {new Date(p.Due).toLocaleTimeString()}</p>}
 {p.GPS&&<p className="text-xs">Last GPS {p.GPS.Lat.toFixed(5)}, {p.GPS.Lon.toFixed(5)} · {new Date(p.GPS.At).toLocaleString()}</p>}
 {(p.Messages||[]).map((m,i)=><p key={i} className="break-words"><span className="text-slate-400">{m.By} · {new Date(m.At).toLocaleTimeString()} </span>{m.Note}</p>)}
 <form className="flex items-center gap-2" onSubmit={e=>{e.preventDefault();const form=e.currentTarget;void send({Kind:'Message',User:p.User,Note:new FormData(form).get('note')},form)}}>
 <input className="input" required maxLength={500} placeholder="Message server" aria-label={'Message '+p.Name} name="note"/><button disabled={busy||!!error} className="btn">Send</button></form>
 </article>)}</section>
 <section className="space-y-3"><h3 className="font-semibold">Open jobs · {pending.length} need assignment</h3>
 {!jobs.length&&<p>No open civil jobs</p>}
 {jobs.map(j=><article className="space-y-2 rounded-lg border border-slate-700 p-3" key={j.ID}>
 <div className="flex flex-wrap justify-between gap-1"><Link className="font-semibold text-sky-300 underline" to={'/civil?job='+encodeURIComponent(j.ID)}>{j.ID} · {j.Document}</Link><span>{j.Priority}</span></div>
 <p>Serve by {j.Deadline} · {j.Status} {staff.find(p=>p.User===j.Assigned)?.Name}</p>
 {pending.includes(j)&&<form className="flex items-center gap-2" onSubmit={e=>{e.preventDefault();const form=e.currentTarget;void send({Kind:'Dispatch',Job:j.ID,Revision:j.Revision,User:new FormData(form).get('user')},form)}}>
 <select name="user" aria-label={'Assign '+j.ID} className="input" required defaultValue=""><option value="">Choose server</option>{staff.map(p=><option key={p.User} value={p.User} disabled={!!p.Alert}>{p.Name||p.User} · {p.Duty}</option>)}</select>
 <button className="btn btn-go" disabled={busy||!!error}>Assign</button></form>}
 </article>)}</section></div></Modal>}
 </>
}
