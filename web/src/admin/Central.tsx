import { useEffect, useState } from 'react'
import { toast } from 'sonner'
import { api, errText } from '../api'

type Site = { Address: string; Lat: number; Lon: number; Units: string[] }
type Config = {
  Mode: string
  Channel: string
  Accounts: Record<string, string> | null
  Sites: Site[] | null
}
type Desk = {
  servers?:Record<string,string>
  civilRadios?:Record<string,string>
  dutyUnits?: Record<string,string>
  patrolUnits: Record<string,string>
  config: Config
  codes: Record<string, string>
  greeting: string
  preview?: string
  speechVerified: boolean
  radioOnline: boolean
  configured: boolean
  fallback: string
}
export default function Central() {
  const [desk, set] = useState<Desk>()
  const [accounts, setAccounts] = useState<string[][]>([])
  const [sites, setSites] = useState<Site[]>([])
  const [channel, setChannel] = useState('')
  const [filter, search] = useState('')
  const [error, report] = useState('')
  const [busy, lock] = useState(false)
  const refresh = async (initial = false) => {
    try {
      const d = await api.get<Desk>('/admin/central')
      if (initial) {
        setAccounts(Object.entries(d.config.Accounts || {}))
        setSites(d.config.Sites || [])
        setChannel(d.config.Channel)
      }
      set(d)
      report('')
    } catch (e) {
      report(errText(e))
    }
  }
  useEffect(() => {
    void refresh(true)
  }, [])
  async function save(Mode: string) {
    if (!desk || busy) return
    if (
      Mode === 'live' &&
      !window.confirm(
        'Enable live CAD writes and eligible automatic patrol dispatch? Confirm the outage fallback, on-duty coverage and radio mappings have been tested.',
      )
    )
      return
    lock(true)
    try {
      if (
        Mode !== 'off' &&
        (accounts.some(([z, u]) => !z.trim() || !u.trim()) ||
          new Set(accounts.map((a) => a[0].trim())).size !== accounts.length)
      )
        throw Error(
          'Enter a unique Zello account and CAD username for each row.',
        )
      const config: Config =
        Mode === 'off'
          ? { ...desk.config, Mode }
          : {
              Mode,
              Channel: channel.trim(),
              Accounts: Object.fromEntries(
                accounts.map(([z, u]) => [z.trim(), u.trim().toLowerCase()]),
              ),
              Sites: sites.map((s) => ({
                ...s,
                Units: s.Units.map((x) => x.trim().toUpperCase()).filter(
                  Boolean,
                ),
              })),
            }
      await api.put('/admin/central', config)
      toast.success('Central settings saved')
      await refresh(Mode !== 'off')
    } catch (e) {
      report(errText(e))
    } finally {
      lock(false)
    }
  }
  return (
    <section className="panel p-4 rounded-lg space-y-4 text-sm mb-4">
      <div className="flex flex-wrap items-center gap-3">
        <h2 className="font-semibold text-lg">Central Dispatch</h2>
        <span className="text-sky-300 uppercase">{desk?.config.Mode}</span>
        <button className="btn ml-auto" onClick={() => refresh()}>
          Refresh status
        </button>
      </div>
      {error && (
        <p role="alert" className="text-amber-300">
          {error}
        </p>
      )}
      {desk && (
        <>
          <div className="flex flex-wrap gap-4 text-slate-300">
            <span>
              {desk.configured
                ? 'Gateway keys configured'
                : 'Gateway setup pending'}
            </span>
            <span>
              {desk.radioOnline ? 'Radio connected' : 'Radio offline'}
            </span>
            <span>
              Outage fallback{' '}
              {desk.fallback ? 'ending in ' + desk.fallback : 'not configured'}
            </span>
          </div>
          <p>{desk.greeting}</p>
          {desk.config.Mode === 'shadow' && (
            <p className="text-sky-300">
              {desk.preview ||
                'Say “Central, ten two” on the mapped radio, then refresh status to check recognition.'}
            </p>
          )}
          <p className="text-slate-400">
            Radio call sign · Central. Simulation makes no CAD changes. Live
            mode can assign confirmed routine patrol requests across the LAS service area. Other requests require staff. Changing modes does not change
            carrier forwarding.
          </p>
          <label className="label">
            Zello Work channel
            <input
              className="input"
              value={channel}
              onChange={(e) => setChannel(e.target.value)}
            />
          </label>
          <h3 className="font-semibold">Radio identities</h3>
          <p>
            Use the Zello login and CAD username. CAD looks up the current bound
            unit on every transmission.
          </p>
          {accounts.map((pair, i) => (
            <div key={i} className="grid gap-2 sm:grid-cols-3">
              {pair.map((v, k) => (
                <input
                  key={k}
                  className="input"
                  placeholder={k ? 'CAD username' : 'Zello username'}
                  aria-label={k ? 'CAD username' : 'Zello username'}
                  value={v}
                  onChange={(e) =>
                    setAccounts(
                      accounts.map((row, j) =>
                        j === i
                          ? row.map((a, b) => (b === k ? e.target.value : a))
                          : row,
                      ),
                    )
                  }
                />
              ))}
              <button
                className="btn"
                onClick={() => setAccounts(accounts.filter((_, j) => j !== i))}
              >
                Remove mapping
              </button>
            </div>
          ))}
          <button
            className="btn"
            onClick={() => setAccounts([...accounts, ['', '']])}
          >
            Add radio
          </button>
          <CivilRadios desk={desk} />
          <h3 className="font-semibold">Patrol site overrides · {sites.length}</h3>
          <p className="text-slate-300">Set verified coordinates and limit eligible units for a specific address. Other routine calls use the caller-confirmed street, city, state and ZIP. Without coordinates, CAD cannot rank units by distance.</p>
          {!sites.length && <p className="text-amber-300">No overrides. All available mapped patrol units are eligible for routine calls in supported postal areas.</p>}
          {sites.map((site, i) => (
            <div
              key={i}
              className="grid gap-2 sm:grid-cols-2 border-t border-slate-700 pt-3"
            >
              {(['Address', 'Lat', 'Lon'] as const).map((k) => (
                <label key={k} className="label">
                  {
                    {
                      Address: 'Full service address',
                      Lat: 'Latitude',
                      Lon: 'Longitude',

                    }[k]
                  }
                  <input
                    className="input"
                    type={k === 'Lat' || k === 'Lon' ? 'number' : 'text'}
                    step="any"
                    value={site[k] || ''}
                    onChange={(e) =>
                      setSites(
                        sites.map((s, j) =>
                          j === i
                            ? {
                                ...s,
                                [k]: k === 'Address' ? e.target.value : Number(e.target.value),
                              }
                            : s,
                        ),
                      )
                    }
                  />
                </label>
              ))}
              <fieldset className="sm:col-span-2 space-y-2">
                <legend className="font-medium">Eligible patrol units</legend>
                {Array.from(new Set([...Object.keys(desk.patrolUnits || {}), ...site.Units])).sort().map(unit => {
                  const user = desk.patrolUnits?.[unit]
                  const mapped = !!user && accounts.some(([z, u]) => z.trim() && u.trim().toLowerCase() === user)
                  const selected = site.Units.includes(unit)
                  if (!mapped && !selected) return null
                  return <label key={unit} className="flex items-center gap-2">
                    <input type="checkbox" checked={selected} onChange={() => setSites(sites.map((s,j) => j !== i ? s : {...s,Units:selected?s.Units.filter(x=>x!==unit):[...s.Units,unit]}))}/>
                    <span className="font-mono">{unit}</span>
                    {mapped ? user : <span className="text-amber-300">Unavailable · remove or restore radio mapping</span>}
                  </label>
                })}
                {!site.Units.length && <p className="text-amber-300">Select at least one unit. Add a radio mapping above if needed.</p>}
              </fieldset>
              <button
                className="btn"
                onClick={() => setSites(sites.filter((_, j) => i !== j))}
              >
                Remove site
              </button>
            </div>
          ))}
          <button
            className="btn"
            onClick={() =>
              setSites([...sites, { Address: '', Lat: 0, Lon: 0, Units: [] }])
            }
          >
            Add patrol site
          </button>
          <div className="flex gap-2 flex-wrap">
            <button
              disabled={busy}
              className="btn"
              onClick={() => save('shadow')}
            >
              Save in simulation
            </button>
            <button
              disabled={
                busy ||
                !desk.configured ||
                !desk.radioOnline ||
                !desk.speechVerified
              }
              className="btn btn-go"
              onClick={() => save('live')}
            >
              Enable live dispatch
            </button>
            <button
              className="btn text-red-300"
              disabled={busy}
              onClick={() => save('off')}
            >
              Stop Central
            </button>
          </div>
          <details>
            <summary className="cursor-pointer font-semibold">
              Echo911 radio reference · {Object.keys(desk.codes).length} codes
            </summary>
            <input
              className="input my-2"
              aria-label="Search codes"
              placeholder="Search a code or meaning"
              value={filter}
              onChange={(e) => search(e.target.value)}
            />
            <div className="max-h-72 overflow-auto">
              {Object.entries(desk.codes)
                .filter(([k, v]) =>
                  (k + ' ' + v).toLowerCase().includes(filter.toLowerCase()),
                )
                .map(([k, v]) => (
                  <div
                    key={k}
                    className="flex gap-4 border-t border-slate-700 py-2"
                  >
                    <b className="min-w-20">{k}</b>
                    <span>{v}</span>
                  </div>
                ))}
            </div>
          </details>
        </>
      )}
    {desk && <Operations units={desk.dutyUnits ?? desk.patrolUnits ?? {}} />}
    </section>
  )
}
type Rule = { User:string; Every:number; Temporary:number; Until:string; Phone:string }
const opsPath='/admin/central/operations'
function Operations({units}:{units:Record<string,string>}) {
 const [rules,setRules]=useState<Record<string,Rule>>({})
 const [callbacks,list]=useState<string[]>([])
 const [ready,enable]=useState(false)
 const [dirty,markDirty]=useState(false)
 const [failure,setFailure]=useState('')
 const [loaded,done]=useState(false)
 async function refresh(){
 try{
 const v=await api.get<{Rules:Record<string,Rule>;Callbacks:string[];Ready:boolean}>(opsPath)
 setFailure('');markDirty(false);setRules(v.Rules);list(v.Callbacks);enable(v.Ready);done(true)
 }catch(e){setFailure(errText(e));toast.error(errText(e))}
 }
 useEffect(()=>{void refresh()},[])
 async function call(Unit:string,Callback:string){
 if(!confirm('Place a Central phone call for '+(Unit||Callback)+' now?'))return
 try{await api.post(opsPath,{Unit,Callback});toast.success('Call submitted to Vapi');list(old=>old.filter(k=>k!==Callback))}
 catch(e){toast.error(errText(e))}
 }
 return <div style={{display:'grid',gap:12}}>
 <h3 className="font-semibold text-base">Status checks and calls</h3>
 {failure && <p role="alert" className="text-amber-300">Could not load duty phones. {failure}</p>}
 {!loaded && !failure && <p>Loading duty phones…</p>}
 {loaded && !Object.keys(units).length && <p role="alert">No eligible officers. Assign an MDT unit and field duty to an active user in User Management, then refresh status.</p>}
 <p>Enter minutes between radio checks. Zero disables a schedule. Temporary checks override regular checks until the local time shown. Central asks three times, one minute apart. One minute after the third unanswered check, Central raises a panic, dispatches available security units including supervisors and announces Priority One on LAS Dispatch. Save before calling.</p>
 {loaded && Object.entries(units).map(([unit,User])=>{
 const r:Rule=rules[unit]?.User===User?rules[unit]:{User,Every:0,Temporary:0,Until:'',Phone:''}
 const change=(v:Partial<Rule>)=>{markDirty(true);setRules({...rules,[unit]:{...r,...v}})}
 const date=new Date(r.Until)
 return <fieldset key={unit} className="min-w-0 rounded-lg border border-slate-500 p-4">
 <legend className="px-2 font-semibold">{unit} · {User}</legend>
 <div className="flex flex-wrap items-end gap-3">
 <label className="grid gap-1">Verified duty phone
 <input className="input w-full" type="tel" autoComplete="off" placeholder="Enter phone number" value={r.Phone} onChange={e=>change({Phone:e.target.value})}/></label>
 {(['Every','Temporary'] as const).map(k=><label className="grid gap-1" key={k}>{k==='Every'?'Regular':'Temporary'} (min)
 <input className="input" style={{width:110}} type="number" min="0" max="1440" value={r[k]} onChange={e=>change({[k]:Number(e.target.value)})}/></label>)}
 <label className="grid gap-1">Until <input className="input" type="datetime-local" value={r.Until?new Date(+date-date.getTimezoneOffset()*60000).toISOString().slice(0,16):''} onChange={e=>change({Until:e.target.value?new Date(e.target.value).toISOString():''})}/></label>
 <button type="button" className="btn" disabled={!ready||!r.Phone||dirty} onClick={()=>call(unit,'')}>Call on duty</button>
 </div>
 </fieldset>})}
 <div><button type="button" className="btn btn-go" disabled={!loaded||!dirty} onClick={async()=>{try{await api.put(opsPath,rules);toast.success('Duty phones and schedules saved');await refresh()}catch(e){toast.error(errText(e))}}}>Save schedules and phones</button></div>
 <h3>Requested callbacks</h3>
 <div><button className="btn" type="button" onClick={refresh}>Reload saved settings and requests</button></div>
 {!ready && <p>Outbound calling unavailable</p>}
 {callbacks.length===0 && <p>No pending callbacks</p>}
 {callbacks.map(id=><button className="btn" type="button" key={id} disabled={!ready} onClick={()=>call('',id)}>Return requested call · {id}</button>)}
 </div>
}

function CivilRadios({desk}:{desk:Desk}){
 const [rows,set]=useState<Record<string,string>>(desk.civilRadios||{})
 const [busy,lock]=useState(false)
 return <section className="space-y-2 rounded border border-slate-700 p-3">
 <h3 className="font-semibold">Process servers · shared dispatch channel</h3>
 <p>Add or edit process servers in <a className="text-sky-300 underline" href="#/admin/users">Users</a>. Enter their exact Zello login here. Leave blank to disconnect. Civil radios have no patrol permissions.</p>
 {Object.entries(desk.servers||{}).map(([id,name])=><label className="grid gap-2 sm:grid-cols-2 items-center" key={id}>{name} · {id}<input className="input" aria-label={name+' Zello login'} placeholder="Zello username" value={rows[id]||''} onChange={e=>set({...rows,[id]:e.target.value})}/></label>)}
 <button className="btn btn-go" disabled={busy} onClick={async()=>{lock(true);try{set(await api.put<Record<string,string>>('/admin/central/civil',rows));toast.success('Civil radios saved')}catch(e){toast.error(errText(e))}finally{lock(false)}}}>Save civil radios</button>
 </section>
}
