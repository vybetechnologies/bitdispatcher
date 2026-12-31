import {MailingFields} from './MailingFields'
import { useState, type FormEvent } from 'react'
import { api, errText } from './api'
import { money, photo, pointLabel, stamp, miles, type Entry, type Job, type Send } from './civil-data'

const fields = [
  'Caption',
  'Number',
  'Court',
  'Document',
  'Deadline',
  'Priority',
  'Subject',
  'DOB',
  'Home',
  'Work',
  'Other',
  'Vehicle',
  'Instructions',
  'Safety',
  'Tasks',
  'Fee',
  'Lat',
  'Lon',
] as const
const labels: Record<string, string> = {
  Caption: 'Case caption',
  Number: 'Case number',
  Deadline: 'Serve by',
  Subject: 'Subject name',
  Home: 'Primary service address',
  Work: 'Work address',
  Other: 'Other addresses',
  Vehicle: 'Vehicle information',
  Safety: 'Safety · weapons, violence, orders, dogs, gates',
  Tasks: 'Pickup / drop-off tasks',
  Fee: 'Service fee ($)',
  Lat: 'Latitude',
  Lon: 'Longitude',
  Instructions: 'Client and service instructions',
}
export function Editor({
  job,
  staff,
  send,
  close,
}: {
  job?: Job
  staff: Record<string, string>
  send: Send
  close: () => void
}) {
  const [fee,setFee]=useState(job?.Fee ?? 0)
  const commission=Math.round(Math.round(fee*100)*2/5)/100
  const [error, setError] = useState('')
  const [busy, setBusy] = useState(false)
  async function save(e: FormEvent<HTMLFormElement>) {
    e.preventDefault()
    setBusy(true)
    try {
      const form = new FormData(e.currentTarget)
      const raw = Object.fromEntries(form)
      const image = raw.image as File
      delete raw.image
      const Details = {
        ...raw,
        Assigned: String(raw.Assigned),
        Lat: Number(raw.Lat),
        Lon: Number(raw.Lon),
        Fee: Number(raw.Fee),
        Commission: commission,
        Photo: (await photo(image?.size ? image : undefined)) || job?.Photo || '',
      }
      if (await send({ Kind: 'Assign', Details, User: Details.Assigned, Job: job?.ID, Revision: job?.Revision }))
        close()
    } catch (e) {
      setError(errText(e))
    } finally {
      setBusy(false)
    }
  }
  return (
    <form className="panel p-4 space-y-3" onSubmit={save}>
      <h2 className="font-semibold">{job ? 'Edit assignment · ' + job.ID : 'New service job'}</h2>
      {!Object.keys(staff).length && (
        <p className="text-amber-300">Create a Process server in Users & positions first.</p>
      )}
      <div className="grid gap-3 sm:grid-cols-2">
        <label className="label">
          Process server
          <select name="Assigned" className="input" required defaultValue={job?.Assigned}>
            <option value="">Choose server</option>
            {Object.entries(staff).map(([k, v]) => (
              <option key={k} value={k}>
                {v || k}
              </option>
            ))}
          </select>
        </label>
        {fields.map((k) => (
          <label key={k} className="label">
            {labels[k] || k}
            {k === 'Priority' ? (
              <select className="input" name={k} defaultValue={job?.Priority}>
                {['Routine', 'Rush', 'Urgent'].map((v) => (
                  <option key={v}>{v}</option>
                ))}
              </select>
            ) : ['Safety', 'Instructions', 'Tasks'].includes(k) ? (
              <textarea className="input" name={k} defaultValue={job?.[k]} />
            ) : (
              <input
                className="input"
                name={k}
                list={k === 'Document' ? 'documents' : undefined}
                type={
                  ['DOB', 'Deadline'].includes(k)
                    ? 'date'
                    : ['Fee', 'Lat', 'Lon'].includes(k)
                      ? 'number'
                      : 'text'
                }
                step={k==='Fee'?'0.01':'any'}
                readOnly={k==='Fee' && !!job?.IntakeID}
                min={k==='Fee'?0:undefined}
                onChange={k==='Fee'?e=>setFee(Number(e.target.value)):undefined}
                required={['Caption', 'Document', 'Subject', 'Deadline', 'Home'].includes(k)}
                defaultValue={job?.[k]}
              />
            )}
          </label>
        ))}
        <output className="rounded border border-slate-700 p-3" aria-live="polite">
          Server (40%) · {money(commission)}<br/>LAS before expenses · {money(fee-commission)}
        </output>
        <datalist id="documents">
          {['Summons', 'Subpoena', 'Eviction', 'Small claims', 'Notice', 'Other civil papers'].map((v) => (
            <option key={v}>{v}</option>
          ))}
        </datalist>
        <label className="label">
          Subject photo
          <input className="input" name="image" type="file" accept="image/*" />
        </label>
      </div>
      <p className="text-xs text-slate-400">
        Clear coordinates to look up a changed address. Verify the pin before travel.
      </p>
      {error && <p role="alert">{error}</p>}
      <button type="button" className="btn" onClick={close}>
        Cancel
      </button>{' '}
      <button className="btn btn-go" disabled={busy}>
        Save assignment
      </button>
    </form>
  )
}
type Hit = {
  name: string
  dob: string
  address: string
  aliases?: string[]
  details: string[]
  safety: string[]
  photo?: string
}
function People({ job }: { job: Job }) {
  const [hits, setHits] = useState<Hit[]>([])
  const [info, setInfo] = useState('')
  const [busy, setBusy] = useState(false)
  async function search(e: FormEvent<HTMLFormElement>) {
    e.preventDefault()
    setBusy(true)
    setHits([])
    setInfo('')
    try {
      const r = await api.post<{ items: Hit[]; message: string }>(
        '/civil/jobs/' + job.ID + '/people',
        Object.fromEntries(new FormData(e.currentTarget)),
      )
      setHits(r.items)
      setInfo(r.message || (r.items.length ? 'Possible matches · verify identity' : 'No eligible matches'))
    } catch (e) {
      setInfo(errText(e))
    } finally {
      setBusy(false)
    }
  }
  return (
    <details className="panel p-3">
      <summary className="cursor-pointer font-medium">Person search · skip tracing</summary>
      <form className="mt-3 grid gap-2" onSubmit={search}>
        <label className="label">
          Name or alias
          <input className="input" required minLength={3} name="Name" defaultValue={job.Subject} />
        </label>
        <label className="label">
          Date of birth (optional)
          <input className="input" type="date" name="DOB" defaultValue={job.DOB} />
        </label>
        <MailingFields/>
        <label>
          <input type="checkbox" required name="Purpose" value="Civil service of process" /> Civil service of process
          for {job.ID} · logged search
        </label>
        <button disabled={busy} className="btn btn-go">
          {busy ? 'Searching…' : 'Search people'}
        </button>
      </form>
      <p className="mt-2 text-slate-400">{info}</p>
      {hits.map((h, i) => (
        <article key={i} className="border-t border-slate-700 py-2">
          {h.photo && <img className="float-right w-16" src={h.photo} alt="Record" />}
          <b>
            {h.name} · {h.dob}
          </b>
          <p className="text-amber-300">{h.safety.join(' · ')}</p>
          <p>{h.aliases?.join(' · ')}</p>
          <p>{h.address}</p>
          <p>{h.details.join(' · ')}</p>
        </article>
      ))}
    </details>
  )
}
export function History({ items, job }: { items?: Entry[]; job?: Job }) {
  return (
    <div className="divide-y divide-slate-800">
      {[...(items || [])].reverse().map((a) => (
        <article key={a.Key + a.By} className="py-2 break-words">
          <p className="text-xs text-slate-400">
            {stamp(a.At)} · {a.By}
          </p>
          <b>
            {a.Kind} {a.Result}
          </b>{' '}
          {a.Note}
          {a.Kind === 'Vehicle' && (
            <p>
              {a.Miles} mi · {a.Fuel} gal
            </p>
          )}
          {a.Kind === 'Attempt' && (
            <p className="text-xs">
              Captured {stamp(a.Captured)} · {pointLabel(a.GPS)}{' '}
              {job && Number.isFinite(miles(job, a.GPS)) ? ' · ' + miles(job, a.GPS).toFixed(2) + ' mi from pin' : ''}
            </p>
          )}
          {a.Photo && (
            <a href={a.Photo} download={a.Key + '.jpg'}>
              <img src={a.Photo} className="mt-2 max-h-48" alt="Download attachment" />
            </a>
          )}
        </article>
      ))}
    </div>
  )
}

function Log({ job, send }: { job: Job; send: Send }) {
  const [kind, setKind] = useState('Attempt')
  const [busy, setBusy] = useState(false)
  const [error, setError] = useState('')
  async function save(e: FormEvent<HTMLFormElement>) {
    e.preventDefault()
    setBusy(true)
    setError('')
    const form = e.currentTarget
    try {
      const d = new FormData(form)
      const file = d.get('photo') as File | null
      const Photo = file?.size ? await photo(file) : undefined
      let Note = String(d.get('note'))
      if (kind === 'Document' && Photo) {
        let number = ''
        try {
          number = (await api.post<{ number: string }>('/civil/jobs/' + job.ID + '/scan', { Photo })).number
        } catch {
          /* manual entry remains available offline */
        }
        const verified = prompt(
          number ? 'Verify scanned case number' : 'Enter case number · OCR unavailable or no match',
          number || job.Number,
        )
        if (!verified) return
        Note = verified + ' · ' + Note
      }
      const result = String(d.get('result') || '')
      if (
        (['Personally served', 'Substitute', 'Posted'].includes(result) || kind === 'Return') &&
        !confirm('Close this job with this outcome?')
      )
        return
      if (await send({ Job: job.ID, Revision: job.Revision, Kind: kind, Note, Result: result, Photo })) form.reset()
    } catch (e) {
      setError(errText(e))
    } finally {
      setBusy(false)
    }
  }
  return (
    <form className="panel grid gap-2 p-3" onSubmit={save}>
      <label className="label">
        Add to job
        <select className="input" value={kind} onChange={(e) => setKind(e.target.value)}>
          <option>Attempt</option>
          <option value="Note">Skip-trace / job note</option>
          <option value="Task">Pickup / drop-off update</option>
          <option value="Document">Scan papers</option>
          <option value="Return">Return unserved</option>
        </select>
      </label>
      {kind === 'Attempt' && (
        <select required name="result" className="input" defaultValue="">
          <option value="">Choose outcome</option>
          {[
            'No answer',
            'Vacant',
            'Evasive',
            'Wrong address',
            'Refused',
            'Moved',
            'Personally served',
            'Substitute',
            'Posted',
          ].map((v) => (
            <option key={v}>{v}</option>
          ))}
        </select>
      )}
      <textarea
        className="input"
        required
        name="note"
        maxLength={4000}
        placeholder={kind === 'Attempt' ? 'Address, recipient, method and observations' : 'Details / next steps'}
      />
      {['Attempt', 'Document'].includes(kind) && (
        <label className="label">
          {kind === 'Document' ? 'Papers' : 'Door or address photo'}
          <input
            className="input"
            name="photo"
            type="file"
            required={kind === 'Document'}
            accept="image/*"
            capture="environment"
          />
        </label>
      )}
      {error && <p>{error}</p>}
      <button className="btn btn-go" disabled={busy}>
        Save {kind.toLowerCase()}
      </button>
    </form>
  )
}

export function Detail({
  job: j,
  manager,
  send,
  edit,
  supervisor,
}: {
  job: Job
  manager: boolean
  supervisor: boolean
  send: Send
  edit: () => void
}) {
  const active = !manager && j.Status === 'Accepted'
  const served = j.Status === 'Served'
  const sig = j.History.find((a) => a.Kind === 'Signature')
  return (
    <div className="space-y-3">
      <section className="panel space-y-2 p-4">
        <div className="flex flex-wrap items-center justify-between gap-2">
          <span className="text-sm text-amber-300">
            {j.ID} · {j.Status} · {j.Priority}
          </span>
          {manager && !served && j.Status !== 'Returned' && (
            <button className="btn" onClick={edit}>
              {j.Status === 'Unassigned' ? 'Assign server' : 'Edit / reassign'}
            </button>
          )}
        </div>
        <div className="flex gap-3">
          {j.Photo && <img className="h-24 rounded" src={j.Photo} alt="Subject" />}
          <div>
            <h2 className="text-xl font-semibold">{j.Subject}</h2>
            {j.IntakeID && <section className="space-y-2"><strong>Paid online · ${j.Fee} · {j.IntakeID}</strong><p>{j.Client}</p>{j.Documents?.map((name,i)=><a key={i} className="btn" href={"./api/civil/"+(manager?"manage":"jobs")+"/"+j.ID+"/files/"+i}>Download {name}</a>)}</section>}
            {j.DOB}
            <p>
              {j.Caption} · {j.Number}
            </p>
            <p>
              {j.Court} · {j.Document}
            </p>
          </div>
        </div>
        <p className="font-medium">
          Serve by {j.Deadline} · {j.Assigned}
        </p>
        <div className="rounded border border-amber-600/50 bg-amber-500/5 p-2 text-amber-300">
          Safety · {j.Safety || 'No instructions entered. Check with dispatch if uncertain.'}
        </div>
        {(['Home', 'Work', 'Other'] as const).map(
          (k) =>
            j[k] && (
              <div key={k}>
                {k} ·{' '}
                <a
                  className="text-sky-300 underline"
                  target="_blank"
                  rel="noreferrer"
                  href={'https://www.google.com/maps/dir/?api=1&destination=' + encodeURIComponent(j[k])}
                >
                  {j[k]} ↗
                </a>
              </div>
            ),
        )}
        {j.Vehicle && <p>Vehicle · {j.Vehicle}</p>}
        <p className="whitespace-pre-wrap">{j.Instructions}</p>
        {j.Tasks && <p>Tasks · {j.Tasks}</p>}
        <p className="text-xs text-slate-400">
          Service fee {money(j.Fee)} · Server commission {money(j.Commission)}{manager && <> · LAS before expenses {money(j.Fee-j.Commission)}</>}
        </p>
        {!manager && j.Status === 'Assigned' && (
          <>
            <button className="btn btn-go" onClick={() => send({ Kind: 'Accept', Job: j.ID, Revision: j.Revision })}>
              Accept job
            </button>{' '}
            <button
              className="btn"
              onClick={() => {
                const Note = prompt('Reason for declining')
                if (Note) void send({ Kind: 'Decline', Note, Job: j.ID, Revision: j.Revision })
              }}
            >
              Decline
            </button>
          </>
        )}
      </section>
      {active && (
        <>
          <People job={j} />
          <Log job={j} send={send} />
        </>
      )}
      {served && (
        <section className="panel space-y-2 p-3">
          <b>Proof of service</b>
          {!manager && !sig && (
            <button
              className="btn"
              onClick={() => {
                const Note = prompt('I attest that this service record is accurate. Type your full name to sign.')
                if (Note) void send({ Kind: 'Signature', Job: j.ID, Revision: j.Revision, Note })
              }}
            >
              E-sign record
            </button>
          )}
          <a className="btn" href={'./api/civil/' + (manager ? 'manage' : 'jobs') + '/' + j.ID + '/proof'}>
            Download PDF
          </a>
          {supervisor && sig && (
            <button
              className="btn"
              onClick={async () => {
                const To = prompt('Client or court email address')?.trim()
                if (!To || !confirm('Send the signed PDF with attempt notes, photos and GPS to ' + To + '?')) return
                try {
                  await api.post('/civil/manage/' + j.ID + '/proof', { To })
                  alert('Submitted to email provider')
                } catch (e) {
                  alert(errText(e))
                }
              }}
            >
              Email signed PDF
            </button>
          )}
          <article className="civil-proof hidden">
            <h1>Affidavit of service · {sig ? 'Signed record' : 'Unsigned draft'}</h1>
            <p>
              {j.Court} · {j.Caption} · {j.Number}
            </p>
            <p>
              {j.Document} · {j.Subject} · {j.Home}
            </p>
            <History items={j.History.filter((a) => a.Kind === 'Attempt')} job={j} />
            {sig && (
              <p>
                I attest that this service record is accurate. Signed electronically by {sig.Note} ({sig.By}) ·{' '}
                {stamp(sig.At)}
              </p>
            )}
          </article>
        </section>
      )}
      <section className="panel p-3">
        <h3 className="font-semibold">Job history</h3>
        <History items={j.History} job={j} />
      </section>
    </div>
  )
}
