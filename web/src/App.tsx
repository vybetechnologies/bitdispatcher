import Citations from './citations/Citations'
import CitationPortal from './citations/Portal'
import { lazy, Suspense, useEffect, useState } from 'react'
import { Navigate, Route, Routes } from 'react-router-dom'
import { Toaster } from 'sonner'
import * as Tooltip from '@radix-ui/react-tooltip'
import { checkMe, connect, disconnect, signOut, store, useStore } from './store'
import { api, errText } from './api'
import { LockGuard } from './Lock'
import Login from './Login'
import Console from './Console'
import Admin from './admin/Admin'
import Mdt from './mdt/Mdt'
import { Help } from './Help'
import Rms from './rms/Rms'
import { useViews } from './access'
import { KeyTestHost } from './keys'
import { SignOffBlocked } from './SignOff'
import { WorkspaceShell } from './ModuleSwitcher'
import { isWindowsMdt } from './desktop'

/** A supervisory screen only for people the agency gave it; a direct link shows why not. */
function Given({ id, children }: { id: string; children: React.ReactNode }) {
  const me = useStore((s) => s.me)
  const views = useViews(me ? me.username + '|' + me.duty : undefined)
  if (!views) return <div className="grid h-full place-items-center text-sm text-slate-500">Checking…</div>
  if (!views.has(id)) return <div className="grid h-full place-items-center p-6 text-center text-sm text-slate-400">The agency has not given you this view.<br />An administrator decides who sees it (Admin › Operations rules).</div>
  return <>{children}</>
}

const Board = lazy(() => import('./console/Board'))
const Review = lazy(() => import('./records/Review'))
const Records = lazy(() => import('./records/Records'))
const Taker = lazy(() => import('./taker/Taker'))
const Station = lazy(() => import('./Station'))
const Papers = lazy(() => import('./records/Papers'))
const Civil=lazy(()=>import('./Civil'))
const PageReply = lazy(() => import('./PageReply'))
const Staffing = lazy(() => import('./console/Staffing'))
const Supervisor = lazy(() => import('./super/Supervisor'))
const Continuity = lazy(() => import('./continuity/Continuity'))
const Overflow = lazy(() => import('./continuity/Overflow'))

const wait = (what: string) => <div className="grid h-full place-items-center text-sm text-slate-500">Loading {what}…</div>

function WindowsMdtWorkspace() {
 const me=useStore(s=>s.me)
 const [error,setError]=useState('')
 useEffect(()=>{
  if(me?.role==='field')return
  let active=true
  api.post<{session:{role:string}}>('/auth/module',{module:'mdt'}).then(async r=>{
   if(r.session.role!=='field')throw new Error('Security officer (MDT) duty is required for the Windows app. Ask an administrator to enable it.')
   await checkMe()
  }).catch(e=>{if(active)setError(errText(e))})
  return()=>{active=false}
 },[me?.username,me?.role])
 if(me?.role!=='field')return <div className="grid h-full place-items-center p-6"><div className="space-y-3 text-sm"><p>{error||'Opening your MDT officer session…'}</p>{error&&<button className="btn" onClick={()=>signOut()}>Sign out</button>}</div></div>
 return <Routes>
  <Route path="/mdt/reports" element={<Rms />} />
  <Route path="/mdt/reports/:number" element={<Rms />} />
  <Route path="/mdt" element={<Mdt />} />
  <Route path="*" element={<Navigate to="/mdt" replace />} />
 </Routes>
}

/** Home is the workspace of the duty signed in: call entry for a call-taker, the console with its own
 * discipline for a police, fire or EMS dispatcher, administration or records for those duties. */
function Home() {
  const duty = useStore((s) => s.me?.duty)
  if (duty === 'calltaker') return <Suspense fallback={wait('call entry')}><Taker /></Suspense>
  if (duty === 'admin') return <Navigate to="/admin" replace />
  if (duty === 'records') return <Navigate to="/records" replace />
  return <Console key="full" />
}

export default function App(){if(!isWindowsMdt()&&(window.location.hostname==='citations.lakesareasecurity.com'||window.location.hash.split('?')[0]==='#/citations'))return <CitationPortal/>;return <PrivateApp/>}
function CivilNotice(){
 const [open,setOpen]=useState(false)
 useEffect(()=>{
 const receive=(e:Event)=>{if((e as CustomEvent).detail==='civil.alert')setOpen(true)}
 window.addEventListener('las-civil',receive)
 return()=>window.removeEventListener('las-civil',receive)
 },[])
 return open?<a className="fixed top-1 left-1/2 z-[9999] -translate-x-1/2 rounded bg-red-700 p-3 font-semibold text-white" role="alert" href="#/civil" onClick={()=>setOpen(false)}>Civil service safety alert · Open assignment desk</a>:null
}
function PrivateApp() {
  const me = useStore((s) => s.me)
  const checked = useStore((s) => s.meChecked)
  useEffect(() => {
    checkMe()
  }, [])
  const signedIn = !!me && me.role!=='process'
  useEffect(() => {
    if (signedIn) connect()
    return () => disconnect()
  }, [signedIn])
  // A police, fire or EMS dispatcher's screens start with their own discipline.
  const duty = me?.duty
  useEffect(() => {
    if ((duty === 'police' || duty === 'fire' || duty === 'ems') && !sessionStorage.getItem('bd.lens')) store.setLens([duty])
  }, [duty])
  // A paged responder's answer link: no sign-in.
  if (!isWindowsMdt() && window.location.hash.startsWith('#/r/')) return <Suspense fallback={wait('the page')}><PageReply /></Suspense>
  if (me?.role==="process"){if(!isWindowsMdt())window.location.replace("./civil.html");return <div>Opening Civil Service…</div>}
  if (!checked) return <div className="grid h-full place-items-center text-sm text-slate-500">Starting…</div>
  return (
    <Tooltip.Provider delayDuration={300}>
      <Toaster theme="dark" position="bottom-right" richColors closeButton toastOptions={{ className: 'text-sm' }} />
      <LockGuard />
      {me&&<CivilNotice/>}
      {me && <KeyTestHost />}
      {me && <SignOffBlocked />}
      <WorkspaceShell>
      {isWindowsMdt() && me ? (
        <WindowsMdtWorkspace />
      ) : me?.role === 'field' ? (
        <Routes>
          <Route path="/rms" element={<Rms />} />
          <Route path="/rms/:number" element={<Rms />} />
          <Route path="/citations/manage" element={<Citations/>}/>
          <Route path="/help" element={<Help />} />
          <Route path="*" element={<Mdt />} />
        </Routes>
      ) : me ? (
        <Routes>
          <Route path="/mdt" element={<Mdt />} />
          <Route path="/citations/manage" element={<Citations/>}/>
          <Route path="/help" element={<Help />} />
          <Route path="/rms" element={<Rms />} />
          <Route path="/rms/:number" element={<Rms />} />
          <Route path="/" element={<Home />} />
          <Route path="/console" element={<Console key="full" />} />
          <Route path="/taker" element={<Suspense fallback={wait('call entry')}><Taker /></Suspense>} />
          <Route path="/screen/calls" element={<Console key="calls" screen="calls" />} />
          <Route path="/screen/units" element={<Console key="units" screen="units" />} />
          <Route path="/screen/stations" element={<Console key="stations" screen="stations" />} />
          <Route path="/screen/police" element={<Console key="police" screen="police" />} />
          <Route path="/screen/map" element={<Console key="map" screen="map" />} />
          <Route path="/screen/incident" element={<Console key="incident" screen="incident" />} />
          <Route path="/board" element={<Given id="board"><Suspense fallback={<div className="grid h-full place-items-center text-sm text-slate-500">Loading the board…</div>}><Board /></Suspense></Given>} />
          <Route path="/staffing" element={<Suspense fallback={wait('staffing')}><Staffing /></Suspense>} />
          <Route path="/supervisor" element={<Suspense fallback={wait('the supervisor review')}><Supervisor /></Suspense>} />
          <Route path="/requests" element={<div className="p-6">Government database requests are unavailable for private-security operations.</div>} />
          <Route path="/continuity" element={<Suspense fallback={wait('continuity')}><Continuity /></Suspense>} />
          <Route path="/overflow" element={<Suspense fallback={wait('overflow')}><Overflow /></Suspense>} />
          <Route path="/review/:number" element={<Suspense fallback={<div className="grid h-full place-items-center text-sm text-slate-500">Loading the review…</div>}><Review /></Suspense>} />
          <Route path="/records" element={<Suspense fallback={<div className="grid h-full place-items-center text-sm text-slate-500">Loading records…</div>}><Records /></Suspense>} />
          <Route path="/records/:id" element={<Suspense fallback={<div className="grid h-full place-items-center text-sm text-slate-500">Loading records…</div>}><Records /></Suspense>} />
          <Route path="/admin/*" element={<Admin />} />
          <Route path="/civil/jobs" element={me?.role==="admin"?<Suspense fallback={wait("Civil Service")}><Civil key="personal" /></Suspense>:<Navigate to="/" replace />} />
          <Route path="/civil" element={<Suspense fallback={wait("Civil Service")}><Civil manager /></Suspense>} />
          <Route path="/papers" element={<Suspense fallback={wait('the papers')}><Papers /></Suspense>} />
          <Route path="/station" element={<Suspense fallback={wait('the station screen')}><Station /></Suspense>} />
          <Route path="*" element={<Navigate to="/" replace />} />
        </Routes>
      ) : (
        <Login />
      )}
      </WorkspaceShell>
    </Tooltip.Provider>
  )
}
