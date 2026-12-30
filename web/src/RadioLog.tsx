import {CentralPicture} from './CentralPicture'
import {useEffect,useState} from 'react'
import {api,errText} from './api'
import {Modal} from './ui'
import {toast} from 'sonner'

type Row={ID:string;At:string;Unit:string;Transcript:string;Summary:string;Tags:string[];Correction:string;Audio:boolean;Source:string;Confidence:number}
type Log={rows:Row[];client:string}
export function RadioLog({number,version,manage}:{manage:boolean;number:string;version:number}){
 const [open,show]=useState(false)
 const [data,set]=useState<Log>()
 const [query,find]=useState('')
 const [error,fail]=useState('')
 const path='/radio-log/'+encodeURIComponent(number)
 useEffect(()=>{
  if(!open)return
  let active=true
  api.get<Log>(path).then(v=>{if(active){set(v);fail('')}}).catch(e=>{if(active)fail(errText(e))})
  return()=>{active=false}
 },[open,path,version])
 const rows=data?.rows||[]
 return <>
 <button type="button" className="btn ml-auto h-7 text-xs" onClick={()=>show(true)}>Picture & radio log</button>
 {open&&<Modal open wide title={'Radio log · '+number} onClose={()=>show(false)}>
 <div className="space-y-3 text-sm">
 <CentralPicture number={number} manage={manage}/>
 <input className="input" type="search" placeholder="Search words, tags or unit" aria-label="Search radio log" value={query} onChange={e=>find(e.target.value)}/>
 {error&&<p role="alert">{error}</p>}
 {data&&<details className="panel p-3"><summary className="cursor-pointer">Client summary · review before sharing</summary>
 <p className="my-3 whitespace-pre-line">{data.client}</p>
 <button className="btn" onClick={()=>navigator.clipboard.writeText(data.client).then(()=>toast.success('Client summary copied')).catch(()=>toast.error('Select the summary to copy it'))}>Copy summary</button></details>}
 {data&&!rows.length&&<p>No radio updates recorded for this call.</p>}
 {rows.filter(r=>[r.Unit,...r.Tags,r.Transcript,r.Summary].join(' ').toLowerCase().includes(query.trim().toLowerCase())).map(r=>
 <article key={r.ID} className="rounded-lg border border-slate-700 p-3 space-y-2">
 <div className="flex flex-wrap items-center gap-2"><strong>#{rows.indexOf(r)+1} · {r.Unit}</strong><time>{new Date(r.At).toLocaleString()}</time>
 {r.Tags.map(t=><span key={t} className="rounded bg-sky-900 px-2 text-xs text-sky-100">{t}</span>)}</div>
 {r.Correction&&<p className="text-amber-300">Amends entry #{rows.findIndex(x=>x.ID===r.Correction)+1}</p>}
 <p className="font-semibold">{r.Summary}</p><blockquote className="whitespace-pre-wrap break-words">{r.Transcript||'No intelligible transcript'}</blockquote>
 <p className="text-xs text-slate-400">{r.Source} · Machine transcript, verify against audio</p>
 {r.Audio?<audio controls preload="none" className="w-full" src={'/api'+path+'/'+r.ID+'.ogg'}/>:<p className="text-xs">Audio expired or unavailable</p>}
 </article>)}
 </div></Modal>}</>
}

type Metric={Site:string;Type:string;Hour:number;Seconds:number}
export function SiteReports({from,to}:{from:string;to:string}){
 const [rows,set]=useState<Metric[]>([])
 const [site,select]=useState('')
 const [error,fail]=useState('')
 useEffect(()=>{
  let active=true
  set([]);fail('')
  api.get<Metric[]>('/radio-analytics?'+new URLSearchParams({from,to})).then(v=>{if(active)set(v)}).catch(e=>{if(active)fail(errText(e))})
  return()=>{active=false}
 },[from,to])
 const filtered=rows.filter(r=>!site||site===r.Site)
 const times=filtered.map(r=>r.Seconds).filter(n=>n>=0).sort((a,b)=>a-b)
 const pct=(p:number)=>times.length?Math.round(times[Math.ceil(times.length*p)-1]/6)/10+' min':'No arrivals'
 function group(key:keyof Metric){
  const counts=new Map<string,number>()
  for(const r of filtered){const label=key==='Hour'?String(r.Hour).padStart(2,'0')+':00':String(r[key]);counts.set(label,(counts.get(label)||0)+1)}
  return [...counts].sort(([a],[b])=>a.localeCompare(b)).map(([label,n])=>label+' — '+n).join('\n')
 }
 const summary=['Lakes Area Security · Service activity',site||'All sites',new Date(from).toLocaleString()+' – '+new Date(to).toLocaleString(),filtered.length+' calls · '+times.length+' recorded arrivals','First dispatch to first arrival · Median '+pct(.5)+' · 90th percentile '+pct(.9),'Calls by type',group('Type'),'Calls by hour (Central)',group('Hour')].join('\n')
 return <details className="panel p-4 my-3 text-sm"><summary className="cursor-pointer font-semibold">Client response times and site activity</summary>
 <select className="input my-3" value={site} aria-label="Client site" onChange={e=>select(e.target.value)}><option value="">All sites</option>{[...new Set(rows.map(r=>r.Site))].sort().map(s=><option key={s}>{s}</option>)}</select>
 {error&&<p role="alert">{error}</p>}
 <div className="grid gap-4 md:grid-cols-2"><pre className="whitespace-pre-wrap">{summary}</pre>{!site&&<pre className="whitespace-pre-wrap">Calls by site{'\n'}{group('Site')}</pre>}</div>
 <button className="btn mt-3" disabled={!site||site==='Unspecified'||!filtered.length} onClick={()=>navigator.clipboard.writeText(summary).then(()=>toast.success('Site report copied')).catch(()=>toast.error('Select the report to copy it'))}>Copy selected site report</button>
 </details>
}
