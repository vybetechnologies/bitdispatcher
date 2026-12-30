import { lazy, Suspense, useEffect, useRef, useState } from 'react'
import { BriefcaseBusiness, MapPinned, Users, RefreshCw, ShieldAlert } from 'lucide-react'
import { api, ApiError, errText } from './api'
import { Detail, Editor, History } from './CivilDetail'
import {
  endpoint,
  fresh,
  miles,
  money,
  pointLabel,
  sessionName,
  stamp,
  type Board,
  type Entry,
  type Point,
  type Send,
  type Shift,
} from './civil-data'
import './civil.css'

const CivilMap = lazy(() => import('./CivilMap'))
const iso = () => new Date().toISOString()
const uid = () => crypto.randomUUID()
function cacheKey(name: string) {
  return 'las.civil.' + name
}
const today = () => new Date().toLocaleDateString('sv-SE')
function Staff({ b, manager, send }: { b: Board; manager: boolean; send: Send }) {
  const [selected, select] = useState('')
  const user = selected || Object.keys(b.staff)[0]
  const sh: Shift | undefined = b.shifts[user]
  const history = sh?.History || []
  const jobs = b.jobs.filter((j) => j.Assigned === user && j.Status === 'Served')
  const goal = [...history].reverse().find((a) => a.Kind === 'Milestone')
  const equipment = ['Byrna', 'Taser', 'OC', 'ASP', 'Cuffs']
  if (!user) return <div className="panel p-3">Create a Process server under Users & positions.</div>
  return (
    <div className="grid gap-3 lg:grid-cols-2">
      <section className="panel space-y-3 p-3">
        {manager && (
          <select className="input" value={user} onChange={(e) => select(e.target.value)}>
            {Object.entries(b.staff).map(([k, v]) => (
              <option key={k} value={k}>
                {v || k} · {b.shifts[k]?.Duty || 'Off Duty'} {b.shifts[k]?.Alert}
              </option>
            ))}
          </select>
        )}
        <h2 className="text-lg font-semibold">
          {b.staff[user] || user} · {sh?.Duty || 'Off Duty'}
        </h2>
        <p>{pointLabel(sh?.GPS)}</p>
        {sh?.GPS && Date.now() - Date.parse(sh.GPS.At) > 120000 && (
          <p className="text-amber-300">Last position is over two minutes old</p>
        )}
        {stamp(sh?.Due) && (
          <p>
            Check-out due {stamp(sh.Due)} · {sh.Job}
          </p>
        )}
        <div className="border-y border-slate-700 py-2">
          {jobs.length} served · {money(jobs.reduce((n, j) => n + j.Commission, 0))} commission ·{' '}
          {history.reduce((n, x) => n + (x.Miles || 0), 0).toFixed(1)} mi
        </div>
        {goal && (
          <p>
            Milestone · {jobs.length} / {goal.Minutes} served · {goal.Note}
          </p>
        )}
        {manager && b.supervisor && (
          <button
            className="btn"
            onClick={() => {
              const Minutes = Number(prompt('Total jobs served for milestone'))
              if (!Minutes) return
              const Note = prompt('Bonus terms')
              if (Note) void send({ Kind: 'Milestone', User: user, Minutes, Note })
            }}
          >
            Set milestone bonus
          </button>
        )}
        <form
          className="grid gap-2"
          onSubmit={async (e) => {
            e.preventDefault()
            const f = e.currentTarget
            const d = new FormData(f)
            if (
              await send({
                Kind: String(d.get('kind')),
                Note: String(d.get('note')),
                User: user,
                Miles: Number(d.get('miles')),
                Fuel: Number(d.get('fuel')),
              })
            )
              f.reset()
          }}
        >
          <select name="kind" className="input">
            <option value="Message">{manager ? 'Message server' : 'Message dispatch / commander'}</option>
            {manager && b.supervisor && <option value="Certification">Training / certification record</option>}
            {!manager && <option value="Vehicle">Vehicle / mileage / fuel log</option>}
          </select>
          <textarea required name="note" className="input" placeholder="Message or log details" />
          {!manager && (
            <div className="flex gap-2">
              <input type="number" min="0" step=".1" name="miles" className="input" placeholder="Miles" />
              <input type="number" min="0" step=".1" name="fuel" className="input" placeholder="Fuel (gal)" />
            </div>
          )}
          <button className="btn btn-go">Send / record</button>
        </form>
        <h3 className="font-semibold">Equipment</h3>
        {equipment.map((item) => {
          const out =
            [...history].reverse().find((a) => a.Kind === 'Equipment' && a.Note === item)?.Result === 'Checked out'
          return (
            <div className="flex items-center justify-between" key={item}>
              {item} · {out ? 'Out' : 'In'}
              {!manager && (
                <button
                  className="btn"
                  onClick={() =>
                    send({ Kind: 'Equipment', User: user, Note: item, Result: out ? 'Checked in' : 'Checked out' })
                  }
                >
                  {out ? 'Check in' : 'Check out'}
                </button>
              )}
            </div>
          )
        })}
      </section>
      <section className="panel p-3">
        <h2 className="font-semibold">Messages & activity</h2>
        <History items={history} />
      </section>
    </div>
  )
}

export default function Civil({ manager = false }: { manager?: boolean }) {
  const [b, setBoard] = useState<Board>()
  const [id, select] = useState(() => manager ? new URLSearchParams(location.hash.split('?')[1]).get('job') || '' : '')
  const [editing, edit] = useState(false)
  const [tab, setTab] = useState('Jobs')
  const [sort, order] = useState('Deadline')
  const [archive, closed] = useState(false)
  const [msg, message] = useState('')
  const [error, fail] = useState('')
  const [offline, setOffline] = useState(false)
  const [gps, position] = useState<Point>()
  const [gpsError, setGpsError] = useState('')
  const [count, pending] = useState(0)
  const [minutes, setMinutes] = useState(10)
  const syncing = useRef(false)
  const last = useRef(0)
  const user = b?.username || sessionName()
  const key = cacheKey(user)
  const path = endpoint(manager)
  const sh = b?.shifts[user]
  const duty = sh?.Duty || 'Off Duty'
  const active = !manager && duty !== 'Off Duty'
  const queue = (k: string): Entry[] => JSON.parse(sessionStorage.getItem(k + '.pending') || '[]')
  async function refresh() {
    if (syncing.current) return
    syncing.current = true
    try {
      let next = await api.get<Board>(path)
      const k = cacheKey(next.username)
      if (!manager) {
        const q = queue(k)
        pending(q.length)
        for (const x of q) {
          try {
            await api.post(path, x)
            const rest = queue(k).filter((y) => y.Key !== x.Key)
            sessionStorage.setItem(k + '.pending', JSON.stringify(rest))
            pending(rest.length)
          } catch (e) {
            fail('Unsynced ' + x.Job + ' · ' + errText(e))
            break
          }
        }
        if (q.length) next = await api.get<Board>(path)
        try {
          sessionStorage.setItem(k, JSON.stringify(next))
        } catch {
          fail('Storage full. Keep this page open and reconnect before continuing.')
        }
      }
      setBoard(next)
      setOffline(false)
    } catch (e) {
      if (e instanceof ApiError) {
        fail(errText(e))
        if (!manager && [401, 403].includes(e.status)) {
          sessionStorage.removeItem(key)
          location.replace('./')
        }
      } else {
        setOffline(true)
        if (!manager && user) {
          pending(queue(key).length)
          const cached = sessionStorage.getItem(key)
          if (cached) setBoard(JSON.parse(cached))
        }
      }
    } finally {
      syncing.current = false
    }
  }
  useEffect(() => {
    void refresh()
    const stream = manager ? null : new EventSource('./api/civil/updates')
    if (stream)
      stream.onmessage = () => {
        message('Civil Service update received · review your jobs and messages')
        void refresh()
      }
    window.addEventListener('las-civil', refresh)
    const t = setInterval(refresh, 30000)
    window.addEventListener('online', refresh)
    return () => {
      stream?.close()
      window.removeEventListener('las-civil', refresh)
      clearInterval(t)
      window.removeEventListener('online', refresh)
    }
  }, [manager, user])
  useEffect(() => {
    if (!active) {
      position(undefined)
      return
    }
    if (!navigator.geolocation) {
      setGpsError('GPS unavailable')
      return
    }
    const watch = navigator.geolocation.watchPosition(
      (p) => {
        const fix = {
          Lat: p.coords.latitude,
          Lon: p.coords.longitude,
          Accuracy: p.coords.accuracy,
          At: new Date(p.timestamp).toISOString(),
        }
        position(fix)
        setGpsError('')
        if (Date.now() - last.current > 30000) {
          last.current = Date.now()
          api
            .post(path, { Kind: 'Location', Key: uid(), GPS: fix })
            .catch(() => setGpsError('Location not shared · check connection'))
        }
      },
      () => setGpsError('GPS unavailable · check location permissions'),
      { enableHighAccuracy: true, maximumAge: 15000, timeout: 25000 },
    )
    return () => navigator.geolocation.clearWatch(watch)
  }, [active, path])
  const send: Send = async (data) => {
    if (!manager && queue(key).length && ['Attempt', 'Note', 'Document', 'Task'].includes(data.Kind)) {
      try {
        const q = [...queue(key), { ...data, Key: uid(), Captured: iso(), GPS: fresh(gps) }]
        sessionStorage.setItem(key + '.pending', JSON.stringify(q))
        pending(q.length)
        void refresh()
        return true
      } catch {
        fail('Could not queue entry. Keep your notes and reconnect.')
        return false
      }
    }
    const x = { ...data, Key: uid(), Captured: iso(), GPS: fresh(gps) }
    fail('')
    message('')
    try {
      await api.post(path, x)
      message(
        ['Panic', 'Backup'].includes(x.Kind) ? 'Alert recorded by LAS. This does not contact 911.' : x.Kind + ' saved',
      )
      await refresh()
      return true
    } catch (e) {
      if (!manager && !(e instanceof ApiError) && ['Attempt', 'Note', 'Document', 'Task'].includes(x.Kind)) {
        try {
          const q = [...queue(key), x]
          sessionStorage.setItem(key + '.pending', JSON.stringify(q))
          pending(q.length)
          setOffline(true)
          return true
        } catch {
          fail('Storage full. Entry not saved.')
          return false
        }
      }
      fail(x.Kind + ' not confirmed · ' + errText(e))
      return false
    }
  }
  if (!b)
    return (
      <div className="p-5">
        {error || (offline ? 'No cached jobs in this tab. Reconnect to start.' : 'Opening Civil Service…')}{' '}
        <button className="btn" onClick={refresh}>
          Retry
        </button>
      </div>
    )
  const jobs = b.jobs
    .filter((j) => archive === ['Served', 'Returned', 'Declined'].includes(j.Status))
    .sort(
      (a, b) =>
        (sort === 'Distance' ? miles(a, gps) - miles(b, gps) : 0) ||
        a.Deadline.localeCompare(b.Deadline) ||
        a.ID.localeCompare(b.ID),
    )
  const job = jobs.find((j) => j.ID === id)
  const pick = (v: string) => {
    select(v)
    edit(false)
  }
  const due = stamp(sh?.Due)
  const alerts = Object.entries(b.shifts).filter(([, s]) => s.Alert)
  const urgency = jobs.filter((j) => !archive && j.Deadline <= today()).length
  return (
    <main className="civil h-full overflow-auto text-sm">
      <header className="sticky top-0 z-20 flex flex-wrap items-center gap-2 border-b border-slate-700 bg-slate-900 px-3 py-2">
        <img src="./las-logo.webp" className="h-9" alt="LAS" />
        <div className="mr-auto">
          <h1 className="font-semibold">Civil Service</h1>
          <p className="text-xs text-slate-400">{manager ? 'Assignment desk' : b.staff[user] || user}</p>
        </div>
        {b.admin && (
          <a className="btn" href={manager ? './#/civil/jobs' : './#/admin/civil'}>
            {manager ? 'My service jobs' : 'Assignment desk'}
          </a>
        )}
        {manager ? (
          <a className="btn" href="#/">
            Back to CAD
          </a>
        ) : (
          <>
            <select
              aria-label="Duty"
              className="input max-w-32"
              value={duty}
              onChange={(e) => send({ Kind: 'Duty', Result: e.target.value })}
            >
              {['Available', 'Serving', 'Off Duty'].map((v) => (
                <option key={v}>{v}</option>
              ))}
            </select>
            <button className="btn" onClick={() => send({ Kind: 'Backup' })}>
              Backup
            </button>
            <button className="btn bg-red-700! text-white!" onClick={() => send({ Kind: 'Panic' })}>
              <ShieldAlert size={16} />
              LAS panic
            </button>
            <button
              className="btn"
              disabled={count > 0 || !!stamp(sh?.Due)}
              onClick={async () => {
                try {
                  if (active && !(await send({ Kind: 'Duty', Result: 'Off Duty' }))) return
                  await api.post('/auth/logout')
                  sessionStorage.removeItem(key)
                  localStorage.removeItem('bd.me')
                  location.replace('./')
                } catch (e) {
                  fail(errText(e))
                }
              }}
            >
              Sign out
            </button>
          </>
        )}
      </header>
      <div className="mx-auto max-w-7xl space-y-3 p-3">
        {!manager && (
          <div className="flex flex-wrap items-center gap-2 text-xs text-slate-400">
            <span className="mr-auto">
              LAS alerts only · No 911 dispatch ·{' '}
              {active ? gpsError || pointLabel(fresh(gps)) : 'On duty shares GPS while this page is active'}
            </span>
            {due ? (
              <button className="btn btn-go" onClick={() => send({ Kind: 'Check out' })}>
                Check out · due {due}
              </button>
            ) : (
              job?.Status === 'Accepted' && (
                <>
                  <input
                    type="number"
                    className="input max-w-16"
                    aria-label="Timer minutes"
                    min="1"
                    max="120"
                    value={minutes}
                    onChange={(e) => setMinutes(+e.target.value)}
                  />{' '}
                  min
                  <button
                    className="btn"
                    disabled={!active}
                    onClick={() => send({ Kind: 'Check in', Job: job.ID, Minutes: minutes })}
                  >
                    Check in
                  </button>
                </>
              )
            )}
          </div>
        )}
        {alerts.map(([who, v]) => (
          <div key={who} className="rounded bg-red-900 p-3 font-semibold text-white" role="alert">
            {v.Alert} · {who} · {v.Job} · {pointLabel(v.GPS)}{' '}
            {b.supervisor && (
              <button className="btn" onClick={() => send({ Kind: 'Resolve', User: who })}>
                Resolve
              </button>
            )}
          </div>
        ))}
        {(offline || count > 0) && (
          <div className="bg-amber-950 p-2 text-amber-200">
            {offline ? 'Offline · safety alerts and timers require a connection. ' : ''}
            {count} unsynced entries. Keep this tab open until synced.
          </div>
        )}
        {count > 0 && (
          <details className="panel p-3">
            <summary>Review pending work</summary>
            {queue(key).map((x) => (
              <div className="my-2" key={x.Key}>
                {x.Job} · {x.Kind} {x.Result} · {stamp(x.Captured)} · {x.Note}
                {x.Photo && (
                  <a href={x.Photo} download={x.Key + '.jpg'}>
                    {' '}
                    Save photo
                  </a>
                )}
                <button
                  className="btn"
                  onClick={() => {
                    if (!confirm('Discard this unsynced entry? Only continue after recording it elsewhere.')) return
                    const rest = queue(key).filter((y) => y.Key !== x.Key)
                    sessionStorage.setItem(key + '.pending', JSON.stringify(rest))
                    pending(rest.length)
                    fail('')
                    void refresh()
                  }}
                >
                  Discard local copy
                </button>
              </div>
            ))}
          </details>
        )}
        {error && (
          <p role="alert" className="text-rose-300">
            {error}
          </p>
        )}
        {msg && (
          <p role="status" className="text-emerald-300">
            {msg}
          </p>
        )}
        <nav className="flex flex-wrap items-center gap-2">
          {['Jobs', 'Map', 'Staff & messages'].map((v, i) => (
            <button key={v} className={'btn ' + (tab === v ? 'btn-go' : '')} onClick={() => setTab(v)}>
              {[<BriefcaseBusiness size={15} />, <MapPinned size={15} />, <Users size={15} />][i]}{' '}
              {i === 2 && !manager ? 'My shift & messages' : v}
            </button>
          ))}
          <button className="btn" aria-label="Refresh" onClick={refresh}>
            <RefreshCw size={14} />
          </button>
          {urgency > 0 && <span className="text-amber-300">{urgency} due today or overdue</span>}
          {manager && (
            <button
              className="btn btn-go ml-auto"
              onClick={() => {
                setTab('Jobs')
                pick('')
                edit(true)
              }}
            >
              + New job
            </button>
          )}
        </nav>
        {tab === 'Staff & messages' ? (
          <Staff b={b} manager={manager} send={send} />
        ) : (
          <>
            {tab === 'Map' && (
              <Suspense fallback="Loading map…">
                <CivilMap board={b} manager={manager} jobs={jobs} choose={pick} point={gps} />
              </Suspense>
            )}
            <div className="grid items-start gap-3 md:grid-cols-[minmax(260px,34%)_1fr]">
              <section className="panel overflow-hidden">
                <div className="panel-head">
                  {archive ? 'History' : 'Active jobs'} · {jobs.length}
                </div>
                <div className="flex gap-2 p-2">
                  <button
                    className="btn"
                    onClick={() => {
                      closed(!archive)
                      pick('')
                    }}
                  >
                    {archive ? 'Active' : 'History'}
                  </button>
                  <select aria-label="Sort" className="input" value={sort} onChange={(e) => order(e.target.value)}>
                    <option>Deadline</option>
                    <option>Distance</option>
                  </select>
                </div>
                <div className="max-h-[45vh] divide-y divide-slate-800 overflow-auto md:max-h-[65vh]">
                  {jobs.map((j) => (
                    <button
                      className={
                        'block w-full border-l-2 p-3 text-left hover:bg-slate-800 ' +
                        (id === j.ID ? 'border-amber-400 bg-slate-800' : 'border-transparent')
                      }
                      key={j.ID}
                      onClick={() => pick(j.ID)}
                    >
                      <span className="flex justify-between text-xs text-slate-400">
                        {j.ID} · {j.Status}
                        <span className={j.Priority !== 'Routine' ? 'text-amber-300' : ''}>{j.Priority}</span>
                      </span>
                      <strong className="my-1 block">{j.Subject}</strong>
                      {j.Document} · {j.Caption}
                      <p className={j.Deadline <= today() ? 'text-amber-300' : 'text-slate-400'}>
                        {j.Deadline} · {manager ? j.Assigned : j.Home}{' '}
                        {Number.isFinite(miles(j, gps)) && miles(j, gps).toFixed(1) + ' mi'}
                      </p>
                    </button>
                  ))}
                  {!jobs.length && <p className="p-4 text-slate-400">No jobs in this queue.</p>}
                </div>
              </section>
              {editing && manager ? (
                <Editor key={id} job={job} staff={b.staff} send={send} close={() => edit(false)} />
              ) : job ? (
                <Detail
                  key={job.ID + job.Revision}
                  job={job}
                  supervisor={b.supervisor}
                  manager={manager}
                  send={send}
                  edit={() => edit(true)}
                />
              ) : (
                <section className="panel grid min-h-48 place-items-center p-6 text-slate-400">
                  Select a job to review instructions and history.
                </section>
              )}
            </div>
          </>
        )}
      </div>
    </main>
  )
}
