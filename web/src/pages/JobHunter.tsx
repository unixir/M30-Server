import { Briefcase, Download, ExternalLink, FileText, Mail, Mailbox, Play } from 'lucide-react'
import { useEffect, useState } from 'react'
import { Navigate } from 'react-router-dom'
import { useUser } from '../App'
import { Button, Card, Empty, Input, Modal, PageHeader, toast } from '../components/ui'
import { api, bytes, fileUrl, useApi, useUS1, type Entry } from '../lib/api'

type Job = { ID: string; Title: string; Company: string; Location: string; URL: string; Status: string; Match: number; ApplyEmail: string; RemoteIntl: boolean; Folder: string; Seen: string; Reason: string; MakeErr: string; Pending: string[] | null }

export default function JobHunter() {
  const { user } = useUser()
  if (!user.admin) return <Navigate to="/" replace />
  return (
    <div>
      <PageHeader title="Job Hunter" subtitle="Searches job boards for you, scores them against your resume and prepares applications" />
      <div className="grid gap-4 xl:grid-cols-2">
        <SettingsCard />
        <JobsList />
      </div>
    </div>
  )
}

// Matches first, with the apply link; "ready" ones have a resume folder in Drive > Jobs.
function JobsList() {
  const { data, reload } = useApi<Job[]>('/api/jobhunter/jobs')
  const busy = !!data?.some((j) => j.Pending?.length)
  useEffect(() => { // poll only while a file is being made
    if (!busy) return
    const t = setInterval(reload, 5000)
    return () => clearInterval(t)
  }, [busy, reload])
  const [openId, setOpenId] = useState<string>()
  const open = data?.find((j) => j.ID === openId)
  const setOpen = (j?: Job) => setOpenId(j?.ID)
  return (
    <Card className="p-6">
      <h2 className="mb-4 flex items-center gap-2 font-semibold"><span className="rounded-xl bg-violet-500/15 p-1.5 text-violet-300"><Mailbox className="size-4" /></span>Jobs found{data ? ` (${data.length})` : ''}</h2>
      {!data?.length ? (
        <Empty icon={<Briefcase className="size-8" />} title="Nothing yet">Matches appear here after the first search. Use “Run now” on the left.</Empty>
      ) : (
        <ul className="max-h-[36rem] space-y-2 overflow-auto">
          {data.map((j) => (
            <li key={j.ID} onClick={() => setOpen(j)} className="cursor-pointer rounded-2xl bg-white/[0.04] p-3 text-sm hover:bg-white/[0.08]">
              <div className="flex items-start gap-3">
                <div className={'grid size-11 shrink-0 place-items-center rounded-xl text-sm font-bold ' + (j.Status === 'ready' ? 'bg-emerald-500/20 text-emerald-300' : j.Status === 'match' ? 'bg-amber-500/20 text-amber-300' : 'bg-white/10 text-zinc-300')}>{j.Match}%</div>
                <div className="min-w-0 flex-1">
                  <div className="font-medium leading-snug">{j.Title}</div>
                  <div className="text-xs text-zinc-400">{j.Company} · {j.Location}</div>
                  <div className="mt-1 flex flex-wrap gap-1.5 text-[11px]">
                    {j.ApplyEmail && <span className="rounded-full bg-violet-500/20 px-2 py-0.5 text-violet-200">email: {j.ApplyEmail}</span>}
                    {j.RemoteIntl && <span className="rounded-full bg-cyan-500/20 px-2 py-0.5 text-cyan-200">remote, open to India</span>}
                    {j.Status === 'ready' && <span className="rounded-full bg-emerald-500/20 px-2 py-0.5 text-emerald-200">resume ready: Drive → Jobs → {j.Folder}</span>}
                    {j.Pending?.length ? <span className="rounded-full bg-violet-500/20 px-2 py-0.5 text-violet-200">creating {j.Pending.join(' + ').replace('cover', 'cover letter')}…</span>
                      : j.Status === 'match' && <span className="rounded-full bg-amber-500/20 px-2 py-0.5 text-amber-200">no resume yet: open to create</span>}
                    {j.Status === 'low' && <span className="rounded-full bg-white/10 px-2 py-0.5 text-zinc-300">below your match level</span>}
                  </div>
                  {j.Reason && <div className="mt-1 text-xs text-zinc-500">{j.Reason}</div>}
                </div>
                <a href={j.URL} onClick={(e) => e.stopPropagation()} target="_blank" rel="noreferrer noopener" aria-label={`Open ${j.Title}`} className="shrink-0 rounded-lg p-2 text-violet-300 hover:bg-white/10"><ExternalLink className="size-4" /></a>
              </div>
            </li>
          ))}
        </ul>
      )}
      <Modal open={!!open} onClose={() => setOpen(undefined)} title={open?.Title}>{open && <JobDetails j={open} reload={reload} />}</Modal>
    </Card>
  )
}

// One job: what the hunter knows, the posting link, and the files it prepared in Drive > Jobs > <folder>.
function JobDetails({ j, reload }: { j: Job; reload: () => void }) {
  const dir = j.Folder ? `drive/Jobs/${j.Folder}` : null // drive paths start at the user home (drive/, photos/)
  const { data: files, error, reload: reloadFiles } = useApi<Entry[]>(dir && `/api/files?path=${encodeURIComponent(dir)}`)
  const pending = j.Pending ?? []
  useEffect(() => { reloadFiles() }, [pending.length, reloadFiles]) // a finished request adds a file
  const canMake = j.Status === 'match' || j.Status === 'ready'
  const make = async (kind: string) => {
    try { await api('/api/jobhunter/make', { body: { id: j.ID, kind } }); reload() } catch (e) { toast((e as Error).message, 'err') }
  }
  const makeBtn = (kind: string, label: string, suffix: string, icon: React.ReactNode) => {
    const has = files?.some((f) => f.name.endsWith(suffix))
    return (
      <Button icon={icon} loading={pending.includes(kind)} onClick={() => make(kind)} className="flex-1"
        title={has ? 'Writes a new version, replacing the current file' : undefined}>
        {pending.includes(kind) ? `Creating ${label}…` : `${has ? 'Recreate' : 'Create'} ${label}`}
      </Button>
    )
  }
  const row = (k: string, v: string | number) => v !== '' && <div className="flex gap-3"><dt className="w-24 shrink-0 text-zinc-500">{k}</dt><dd className="min-w-0 break-words text-zinc-200">{v}</dd></div>
  return (
    <div className="space-y-4 text-sm">
      <dl className="space-y-1.5">
        {row('Company', j.Company)}
        {row('Location', j.Location)}
        {row('Match', `${j.Match}%`)}
        {row('Why', j.Reason)}
        {row('Apply email', j.ApplyEmail)}
        {row('Found', new Date(j.Seen).toLocaleString())}
      </dl>
      {canMake && (
        <div className="space-y-1.5">
          <div className="flex gap-2">
            {makeBtn('resume', 'resume', '_Resume.pdf', <FileText className="size-4" />)}
            {makeBtn('cover', 'cover letter', '_CoverLetter.pdf', <Mail className="size-4" />)}
          </div>
          <p className="text-xs text-zinc-500">{pending.length ? 'Takes a minute or two; you can close this and come back.' : 'Each one uses Claude once, tailored to this posting.'}</p>
          {j.MakeErr && <p className="text-xs text-rose-300">Last attempt failed: {j.MakeErr}</p>}
        </div>
      )}
      {dir && (
        <div className="space-y-1.5">
          <div className="text-zinc-500">Prepared files</div>
          {error && <p className="text-rose-300">{error}</p>}
          {files?.filter((f) => !f.dir).map((f) => (
            <a key={f.name} href={fileUrl(`${dir}/${f.name}`)} download className="flex items-center gap-3 rounded-2xl bg-white/[0.04] p-3 hover:bg-white/[0.08]">
              <FileText className="size-4 text-violet-300" /><span className="min-w-0 flex-1 truncate">{f.name}</span><span className="text-xs text-zinc-500">{bytes(f.size)}</span><Download className="size-4" />
            </a>
          ))}
        </div>
      )}
      {!canMake && <p className="text-zinc-500">Below your match level, so no resume or cover letter.</p>}
      <a href={j.URL} target="_blank" rel="noreferrer noopener" className="block"><Button variant="primary" icon={<ExternalLink className="size-4" />} className="w-full justify-center">Open the posting to apply</Button></a>
    </div>
  )
}

type JH = {
  config: { intervalHours?: number; minMatch?: number; paused?: boolean; excludeContract?: boolean; titles?: string[]; locations?: string[]; skipSources?: string[]; ai?: string }
  keys?: Record<string, boolean> // which board API keys are set; values never come back
  usage?: Record<string, { calls: number; input: number; output: number; sonnetCalls: number }>
  status: { running?: boolean; lastRun?: string; nextRun?: string; lastSummary?: string; lastError?: string }
}

const when = (iso?: string) => (iso && !iso.startsWith('0001') ? new Date(iso).toLocaleString() : 'never')

// Controls the separate job-hunter daemon: it re-reads these settings every 30 s, so a new frequency applies at once.
// The job hunter's boards (its sources.go). LinkedIn, Naukri, Shine and Indeed are not here: their terms forbid bots.
const BOARDS: [string, string][] = [['remotive', 'Remotive'], ['remoteok', 'Remote OK'], ['himalayas', 'Himalayas'], ['weworkremotely', 'We Work Remotely'], ['arbeitnow', 'Arbeitnow'], ['hn', 'Hacker News "Who is hiring"'], ['adzuna', 'Adzuna (India; needs key)'], ['jooble', 'Jooble (India; needs key)']]

function SettingsCard() {
  const { data, error, reload } = useApi<JH>('/api/jobhunter')
  const [f, setF] = useState({ intervalHours: 3, minMatch: 70, paused: false, excludeContract: true, titles: '', locations: '', skipSources: [] as string[], ai: '' })
  const us1 = useUS1()
  useEffect(() => {
    const c = data?.config
    if (c) setF({ intervalHours: c.intervalHours ?? 3, minMatch: c.minMatch ?? 70, paused: !!c.paused, excludeContract: c.excludeContract !== false, titles: (c.titles ?? []).join('\n'), locations: (c.locations ?? []).join('\n'), skipSources: c.skipSources ?? [], ai: c.ai ?? '' })
  }, [data])
  if (error || !data) return null // feature is off on this server (or still loading)
  const lines = (t: string) => t.split('\n').map((x) => x.trim()).filter(Boolean)
  const save = async (e: React.FormEvent) => {
    e.preventDefault()
    try {
      await api('/api/jobhunter/config', { method: 'PUT', body: { ...f, intervalHours: Number(f.intervalHours), minMatch: Number(f.minMatch), titles: lines(f.titles), locations: lines(f.locations) } })
      toast('Job hunter settings saved'); reload()
    } catch (err) { toast((err as Error).message, 'err') }
  }
  const st = data.status
  const days = Object.entries(data.usage ?? {}).sort().slice(-7)
  const sum = (k: 'calls' | 'input' | 'output') => days.reduce((a, [, d]) => a + d[k], 0)
  const k = (n: number) => (n >= 1000 ? `${(n / 1000).toFixed(1)}k` : String(n))
  return (
    <Card className="p-6"><h2 className="mb-4 flex items-center gap-2 font-semibold"><span className="rounded-xl bg-violet-500/15 p-1.5 text-violet-300"><Briefcase className="size-4" /></span>Settings</h2>
      <div className="mb-4 space-y-1 rounded-2xl bg-white/[0.04] p-3 text-sm text-zinc-400">
        <div>{st.running ? <b className="text-emerald-300">Searching now…</b> : <>Last search: <b className="text-zinc-200">{when(st.lastRun)}</b> · next: <b className="text-zinc-200">{f.paused ? 'paused' : when(st.nextRun)}</b></>}</div>
        {st.lastSummary && <div>{st.lastSummary}</div>}
        {st.lastError && <div className="text-rose-300">Last problem: {st.lastError}</div>}
        <div>Claude use, last {days.length || 0} day(s): <b className="text-zinc-200">{sum('calls')}</b> calls · read <b className="text-zinc-200">{k(sum('input'))}</b> tokens · wrote <b className="text-zinc-200">{k(sum('output'))}</b>{days.length > 0 && <> · today {k(days[days.length - 1][1].input + days[days.length - 1][1].output)}</>}</div>
      </div>
      <form onSubmit={save} className="space-y-3">
        <div className="grid gap-3 sm:grid-cols-2">
          <label className="text-sm text-zinc-400">Search every (hours)
            <Input type="number" min={1} max={48} value={f.intervalHours} onChange={(e) => setF({ ...f, intervalHours: Number(e.target.value) })} required />
          </label>
          <label className="text-sm text-zinc-400">Offer resume and cover letter at match % or higher
            <Input type="number" min={1} max={100} value={f.minMatch} onChange={(e) => setF({ ...f, minMatch: Number(e.target.value) })} required />
          </label>
        </div>
        <label className="block text-sm text-zinc-400">AI that scores jobs and writes resumes
          <select value={f.ai} onChange={(e) => setF({ ...f, ai: e.target.value })} className="mt-1 h-10 w-full rounded-2xl border border-white/10 bg-zinc-900 px-3 text-sm text-zinc-100">
            <option value="">Claude (Haiku scores, Sonnet writes)</option>
            <option value="us-1" disabled={us1 !== 'ok' && data.config.ai !== 'us-1'}>UniSense-1 (free, on your PC{us1 === 'ok' ? '' : ': offline'})</option>
          </select>
          {f.ai === 'us-1' && <span className="mt-1 block text-xs text-zinc-500">Much slower: a search can take an hour or more. If your PC is off, Claude does the work instead.</span>}
        </label>
        <label className="block text-sm text-zinc-400">Job titles (one per line)
          <textarea value={f.titles} onChange={(e) => setF({ ...f, titles: e.target.value })} rows={3} className="mt-1 w-full rounded-2xl border border-white/10 bg-white/[0.04] p-3 text-sm text-zinc-100 outline-none focus:border-violet-400/60" />
        </label>
        <label className="block text-sm text-zinc-400">Locations, most wanted first (one per line)
          <textarea value={f.locations} onChange={(e) => setF({ ...f, locations: e.target.value })} rows={4} className="mt-1 w-full rounded-2xl border border-white/10 bg-white/[0.04] p-3 text-sm text-zinc-100 outline-none focus:border-violet-400/60" />
        </label>
        <fieldset>
          <legend className="text-sm text-zinc-400">Job boards to search</legend>
          <div className="mt-1 flex flex-wrap gap-x-4 gap-y-1">
            {BOARDS.map(([id, name]) => (
              <label key={id} className="flex items-center gap-2 text-sm text-zinc-300"><input type="checkbox" checked={!f.skipSources.includes(id)} onChange={(e) => setF({ ...f, skipSources: e.target.checked ? f.skipSources.filter((x) => x !== id) : [...f.skipSources, id] })} className="accent-violet-500" />{name}</label>
            ))}
          </div>
        </fieldset>
        <div className="flex flex-wrap items-center gap-4">
          <label className="flex items-center gap-2 text-sm text-zinc-400"><input type="checkbox" checked={f.excludeContract} onChange={(e) => setF({ ...f, excludeContract: e.target.checked })} className="accent-violet-500" />Skip contract jobs</label>
          <label className="flex items-center gap-2 text-sm text-zinc-400"><input type="checkbox" checked={f.paused} onChange={(e) => setF({ ...f, paused: e.target.checked })} className="accent-violet-500" />Pause searching</label>
          <div className="ml-auto flex gap-2">
            <Button type="button" icon={<Play className="size-4" />} onClick={async () => { try { await api('/api/jobhunter/run', { method: 'POST', body: {} }); toast('Search requested: starts within 30 seconds') } catch (err) { toast((err as Error).message, 'err') } }}>Run now</Button>
            <Button type="submit" variant="primary">Save</Button>
          </div>
        </div>
        <MailLog />
        <p className="text-xs text-zinc-500">Changes apply within 30 seconds. A longer interval uses less battery, CPU and Claude usage. Resumes and cover letters appear in Drive → Jobs.</p>
      </form>
      <KeysForm keys={data.keys ?? {}} reload={reload} />
    </Card>
  )
}

const KEYS: [string, string, string][] = [
  ['ADZUNA_APP_ID', 'Adzuna app ID', 'https://developer.adzuna.com/'],
  ['ADZUNA_APP_KEY', 'Adzuna app key', 'https://developer.adzuna.com/'],
  ['JOOBLE_KEY', 'Jooble key', 'https://jooble.org/api/about'],
]

// Board API keys go into the hunter's .env on the phone. Saved keys are never shown again, only "saved".
function KeysForm({ keys, reload }: { keys: Record<string, boolean>; reload: () => void }) {
  const [v, setV] = useState<Record<string, string>>({})
  const send = async (body: Record<string, string>, msg: string) => {
    try { await api('/api/jobhunter/keys', { method: 'PUT', body }); toast(msg); setV({}); reload() } catch (err) { toast((err as Error).message, 'err') }
  }
  const typed = Object.fromEntries(Object.entries(v).filter(([, x]) => x.trim()))
  return (
    <details className="mt-3 rounded-2xl bg-white/[0.04] p-3 text-sm">
      <summary className="cursor-pointer text-zinc-300">Job board API keys (Adzuna, Jooble)</summary>
      <form onSubmit={(e) => { e.preventDefault(); send(typed, 'Keys saved: used from the next search') }} className="mt-3 space-y-2">
        {KEYS.map(([k, label, site]) => (
          <div key={k}>
            <div className="mb-1 flex items-center gap-2 text-xs text-zinc-400">
              {label} · <a href={site} target="_blank" rel="noreferrer noopener" className="text-violet-300 underline">get one</a>
              {keys[k] ? <><span className="text-emerald-300">saved</span><button type="button" onClick={() => confirm(`Remove the ${label}?`) && send({ [k]: '' }, `${label} removed`)} className="ml-auto cursor-pointer text-zinc-500 hover:text-rose-300">remove</button></> : <span className="text-zinc-500">not set</span>}
            </div>
            <Input type="password" aria-label={label} autoComplete="off" placeholder={keys[k] ? 'Type to replace the saved key' : 'Paste the key'} value={v[k] ?? ''} onChange={(e) => setV({ ...v, [k]: e.target.value })} />
          </div>
        ))}
        <div className="flex items-center justify-between gap-2">
          <p className="text-xs text-zinc-500">Stored only on the phone. Also tick the board above.</p>
          <Button type="submit" variant="primary" disabled={!Object.keys(typed).length}>Save keys</Button>
        </div>
      </form>
    </details>
  )
}

type MailRec = { time: string; subject: string; body: string; sent: boolean; error?: string }

// Every mail the hunter sent in the last 30 days (a missed email can be read here). URLs are tappable.
function MailLog() {
  const { data } = useApi<MailRec[]>('/api/jobhunter/mails')
  const link = (t: string) => t.split(/(https?:\/\/\S+)/g).map((p, i) => (/^https?:\/\//.test(p) ? <a key={i} href={p} target="_blank" rel="noreferrer noopener" className="break-all text-violet-300 underline">{p}</a> : p))
  return (
    <details className="rounded-2xl bg-white/[0.04] p-3 text-sm">
      <summary className="flex cursor-pointer items-center gap-2 text-zinc-300"><Mail className="size-4" />Mails from the last 30 days ({data?.length ?? 0})</summary>
      <div className="mt-3 max-h-96 space-y-2 overflow-auto">
        {!data?.length && <p className="text-zinc-500">No mails yet.</p>}
        {data?.map((m, i) => (
          <details key={i} className="rounded-xl bg-black/20 p-2">
            <summary className="cursor-pointer text-zinc-200">{m.subject} <span className="text-xs text-zinc-500">· {new Date(m.time).toLocaleString()}{m.sent ? '' : ' · not emailed'}</span></summary>
            <pre className="mt-2 whitespace-pre-wrap font-sans text-xs text-zinc-400">{link(m.body)}</pre>
            {m.error && <p className="text-xs text-rose-300">{m.error}</p>}
          </details>
        ))}
      </div>
    </details>
  )
}
