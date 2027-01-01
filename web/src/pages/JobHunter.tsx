import { Archive, ArchiveRestore, Briefcase, ClipboardPaste, Download, ExternalLink, FileText, Mail, Mailbox, Play, Plus, Trash2 } from 'lucide-react'
import { useEffect, useState } from 'react'
import { Navigate } from 'react-router-dom'
import { useUser } from '../App'
import { Button, Card, Empty, Input, Modal, PageHeader, toast } from '../components/ui'
import { api, bytes, fileUrl, useApi, useUS1, type Entry } from '../lib/api'
import { pdfText } from '../lib/pdf'

type Job = { ID: string; Source: string; Title: string; Company: string; Location: string; URL: string; Status: string; Match: number; ApplyEmail: string; RemoteIntl: boolean; Folder: string; Seen: string; Reason: string; MakeErr: string; Pending: string[] | null; Stage?: string; StageAt?: string; Stashed?: boolean }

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
  const [adding, setAdding] = useState(false)
  const [picked, setPicked] = useState<string[]>(() => { try { return JSON.parse(localStorage.getItem('jh.picked') ?? '[]') } catch { return [] } })
  const [stashView, setStashView] = useState(false) // the stash is a separate view of the same list
  const [sortBy, setSortBy] = useState(() => localStorage.getItem('jh.sort') ?? 'best')
  useEffect(() => { localStorage.setItem('jh.picked', JSON.stringify(picked)); localStorage.setItem('jh.sort', sortBy) }, [picked, sortBy])
  const bin = (data ?? []).filter((j) => !!j.Stashed === stashView)
  const list = bin.filter((j) => !picked.length || picked.includes(j.Stage ?? ''))
  if (sortBy !== 'best') list.sort(SORTS.find((s) => s.id === sortBy)!.cmp) // 'best' keeps the server's order
  const toggle = (id: string) => setPicked(picked.includes(id) ? picked.filter((p) => p !== id) : [...picked, id])
  const notInterested = bin.filter((j) => j.Stage === 'skipped')
  const stashed = data?.filter((j) => j.Stashed).length ?? 0
  const chip = (on: boolean, cls: string) => 'rounded-full px-3 py-1 text-xs transition ' + (on ? cls + ' ring-1 ring-current' : 'bg-white/[0.04] text-zinc-400 hover:bg-white/10')
  return (
    <Card className="p-6">
      <h2 className="mb-4 flex items-center gap-2 font-semibold"><span className="rounded-xl bg-violet-500/15 p-1.5 text-violet-300"><Mailbox className="size-4" /></span>Jobs found{data ? ` (${data.length})` : ''}
        <Button className="ml-auto" icon={<Plus className="size-4" />} onClick={() => setAdding(true)}>Add a job</Button>
      </h2>
      {!data?.length ? (
        <Empty icon={<Briefcase className="size-8" />} title="Nothing yet">Matches appear here after the first search. Use “Run now” on the left, or add a job you found yourself.</Empty>
      ) : (<>
        <div className="mb-2 flex flex-wrap gap-1.5" role="group" aria-label="Show jobs with status">
          <button type="button" aria-pressed={!picked.length} onClick={() => setPicked([])} className={chip(!picked.length, 'bg-white/15 text-zinc-100')}>All ({bin.length})</button>
          {STAGES.map((s) => {
            const n = bin.filter((j) => (j.Stage ?? '') === s.id).length
            return <button key={s.id} type="button" aria-pressed={picked.includes(s.id)} onClick={() => toggle(s.id)} className={chip(picked.includes(s.id), s.chip)}>{s.label} ({n})</button>
          })}
          <button type="button" aria-pressed={stashView} onClick={() => setStashView(!stashView)} className={chip(stashView, 'bg-zinc-500/30 text-zinc-100') + ' inline-flex items-center gap-1'}>
            <Archive className="size-3" />Stashed ({stashed})
          </button>
        </div>
        <div className="mb-3 flex flex-wrap items-center gap-2 text-sm">
          {!stashView && notInterested.length > 0 && (
            <Button icon={<Archive className="size-4" />} onClick={() => stash(notInterested.map((j) => j.ID), true, reload)}>Stash {notInterested.length} not interested</Button>
          )}
          {stashView && <span className="text-xs text-zinc-500">Stashed jobs are hidden from the list, not deleted. Open one to restore it.</span>}
          <label className="ml-auto flex items-center gap-2 text-zinc-400">Sort by
            <select value={sortBy} onChange={(e) => setSortBy(e.target.value)} className={SELECT}>
              {SORTS.map((s) => <option key={s.id} value={s.id}>{s.label}</option>)}
            </select>
          </label>
        </div>
        {!list.length && <p className="py-6 text-center text-sm text-zinc-500">{stashView && !stashed ? 'Nothing stashed.' : 'No jobs with these statuses.'}</p>}
        <ul className="max-h-[36rem] space-y-2 overflow-auto">
          {list.map((j) => (
            <li key={j.ID} onClick={() => setOpen(j)} className={'cursor-pointer rounded-2xl border-l-4 p-3 text-sm ' + stageOf(j).card}>
              <div className="flex items-start gap-3">
                <div className={'grid size-11 shrink-0 place-items-center rounded-xl text-sm font-bold ' + (j.Status === 'ready' ? 'bg-emerald-500/20 text-emerald-300' : j.Status === 'match' ? 'bg-amber-500/20 text-amber-300' : 'bg-white/10 text-zinc-300')}>{unscored(j) ? '–' : `${j.Match}%`}</div>
                <div className="min-w-0 flex-1">
                  <div className="font-medium leading-snug">{j.Title}</div>
                  <div className="text-xs text-zinc-400">{[j.Company, j.Location].filter(Boolean).join(' · ')}</div>
                  <div className="mt-1 flex flex-wrap gap-1.5 text-[11px]">
                    {j.Stage && <span className={'rounded-full px-2 py-0.5 font-medium ' + stageOf(j).chip}>{stageOf(j).label}{j.StageAt ? ` · ${new Date(j.StageAt).toLocaleDateString()}` : ''}</span>}
                    {j.ApplyEmail && <span className="rounded-full bg-violet-500/20 px-2 py-0.5 text-violet-200">email: {j.ApplyEmail}</span>}
                    {j.RemoteIntl && <span className="rounded-full bg-cyan-500/20 px-2 py-0.5 text-cyan-200">remote, open to India</span>}
                    {j.Status === 'ready' && <span className="rounded-full bg-emerald-500/20 px-2 py-0.5 text-emerald-200">resume ready: Drive → Jobs → {j.Folder}</span>}
                    {j.Pending?.length ? <span className="rounded-full bg-violet-500/20 px-2 py-0.5 text-violet-200">{doing(j.Pending)}…</span>
                      : j.Status === 'match' && <span className="rounded-full bg-amber-500/20 px-2 py-0.5 text-amber-200">no resume yet: open to create</span>}
                    {j.Source === 'Added by you' && <span className="rounded-full bg-white/10 px-2 py-0.5 text-zinc-300">added by you</span>}
                    {j.Status === 'needtext' && !j.Pending?.length && <span className="rounded-full bg-rose-500/20 px-2 py-0.5 text-rose-200">couldn't read the page: open it to paste the description</span>}
                    {j.Status === 'low' && <span className="rounded-full bg-white/10 px-2 py-0.5 text-zinc-300">below your match level</span>}
                  </div>
                  {j.Reason && <div className="mt-1 text-xs text-zinc-500">{j.Reason}</div>}
                </div>
                <a href={j.URL} onClick={(e) => e.stopPropagation()} target="_blank" rel="noreferrer noopener" aria-label={`Open ${j.Title}`} className="shrink-0 rounded-lg p-2 text-violet-300 hover:bg-white/10"><ExternalLink className="size-4" /></a>
              </div>
            </li>
          ))}
        </ul>
      </>)}
      <Modal open={!!open} onClose={() => setOpen(undefined)} title={open?.Title}>{open && <JobDetails j={open} reload={reload} />}</Modal>
      <Modal open={adding} onClose={() => setAdding(false)} title="Add a job you found">{adding && <AddJob done={() => { setAdding(false); reload() }} />}</Modal>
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
        {!unscored(j) && row('Match', `${j.Match}%`)}
        {row('Why', j.Reason)}
        {row('Apply email', j.ApplyEmail)}
        {!j.Seen.startsWith('0001') && row(j.Source === 'Added by you' ? 'Added' : 'Found', new Date(j.Seen).toLocaleString())}
      </dl>
      <StagePicker j={j} reload={reload} />
      {(j.Status === 'needtext' || j.Source === 'Added by you') && <PasteText j={j} reload={reload} />}
      {canMake && (
        <div className="space-y-1.5">
          <div className="flex gap-2">
            {makeBtn('resume', 'resume', '_Resume.pdf', <FileText className="size-4" />)}
            {makeBtn('cover', 'cover letter', '_CoverLetter.pdf', <Mail className="size-4" />)}
          </div>
          <p className="text-xs text-zinc-500">{pending.length ? 'Takes a minute or two; you can close this and come back.' : 'Each one uses Claude once, tailored to this posting.'}</p>
          {j.MakeErr && j.Status !== 'needtext' && <p className="text-xs text-rose-300">Last attempt failed: {j.MakeErr}</p>}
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
      {!canMake && j.Status === 'low' && <p className="text-zinc-500">Below your match level, so no resume or cover letter.</p>}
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
      <Resumes />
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

type Resume = { name?: string; headline?: string; summary?: string; contact?: string[]; links?: string[]; skills?: { label: string; items: string }[]; experience?: { company: string; role: string; location: string; period: string; bullets: string[] }[]; projects?: { name: string; tech: string; description: string; links: string }[]; education?: { degree: string; school: string; period: string }[] }
type Saved = { id: string; name: string; added: string; active: boolean; resume: Resume }

// The resume that jobs are scored against and that every tailored resume and cover letter is made from.
function Resumes() {
  const { data, error, reload } = useApi<{ list: Saved[]; busy: string; error: string }>('/api/jobhunter/resumes')
  const [sending, setSending] = useState(false)
  const busy = !!data?.busy
  useEffect(() => { // poll only while a PDF is being read
    if (!busy) return
    const t = setInterval(reload, 4000)
    return () => clearInterval(t)
  }, [busy, reload])
  if (error || !data) return null
  const run = async (f: () => Promise<unknown>, msg: string) => { try { await f(); toast(msg) } catch (err) { toast((err as Error).message, 'err') } reload() }
  const upload = async (f: File) => {
    setSending(true)
    await run(async () => {
      if (f.size > 15_000_000) throw new Error('That PDF is over 15 MB')
      await api('/api/jobhunter/resumes', { method: 'POST', body: { name: f.name.slice(0, 200), text: await pdfText(f, true) } })
    }, 'Reading your resume: this takes a few minutes')
    setSending(false)
  }
  const use = (r: Saved) => run(() => api('/api/jobhunter/resumes', { method: 'PUT', body: { id: r.id } }), `Now using ${r.name}`)
  const remove = (r: Saved) => confirm(`Delete ${r.name}? This can't be undone.`) && run(() => api(`/api/jobhunter/resumes?id=${r.id}`, { method: 'DELETE' }), 'Deleted')
  return (
    <section className="mb-4 rounded-2xl bg-white/[0.04] p-3 text-sm" aria-label="Your resume">
      <div className="mb-2 flex flex-wrap items-center justify-between gap-2">
        <h3 className="font-medium text-zinc-200">Your resume</h3>
        <label className={`inline-flex h-9 cursor-pointer items-center gap-2 rounded-2xl border border-white/10 px-3 text-zinc-200 focus-within:outline-2 focus-within:outline-violet-400 hover:bg-white/[0.06] ${busy || sending ? 'pointer-events-none opacity-50' : ''}`}>
          <FileText className="size-4" />Add a PDF
          <input type="file" accept="application/pdf,.pdf" className="sr-only" disabled={busy || sending} onChange={(e) => { const f = e.target.files?.[0]; e.target.value = ''; if (f) upload(f) }} />
        </label>
      </div>
      <ul className="space-y-2">
        {data.list.map((r) => (
          <li key={r.id} className={`rounded-xl p-2 ${r.active ? 'bg-emerald-500/10' : 'bg-black/20'}`}>
            <div className="flex flex-wrap items-center gap-2">
              <span className="min-w-0 flex-1 wrap-anywhere text-zinc-200">{r.name}<span className="block text-xs text-zinc-500">{r.resume.headline}</span></span>
              {r.active ? <span className="text-xs font-medium text-emerald-300">In use</span> : <>
                <Button type="button" className="h-9" onClick={() => use(r)}>Use this one</Button>
                <button type="button" aria-label={`Delete ${r.name}`} onClick={() => remove(r)} className="cursor-pointer p-2 text-zinc-500 hover:text-rose-300"><Trash2 className="size-4" /></button>
              </>}
            </div>
            <details className="mt-1 text-xs text-zinc-400"><summary className="cursor-pointer">Check what was read</summary><ResumeText r={r.resume} /></details>
          </li>
        ))}
      </ul>
      {busy && <p role="status" className="mt-2 text-violet-300">Reading {data.busy}… You can leave this page.</p>}
      {data.error && <p role="alert" className="mt-2 text-rose-300">Could not read {data.error}</p>}
      <p className="mt-2 text-xs text-zinc-500">New jobs are scored against the resume in use, and every resume and cover letter is made from it. Jobs already in the list keep their score.</p>
    </section>
  )
}

function ResumeText({ r }: { r: Resume }) {
  return (
    <div className="mt-2 max-h-96 space-y-2 overflow-auto wrap-anywhere">
      <p><b className="text-zinc-200">{r.name}</b><br />{[...(r.contact ?? []), ...(r.links ?? [])].join(' · ')}</p>
      <p>{r.summary}</p>
      {r.skills?.map((s, i) => <p key={i}><b className="text-zinc-300">{s.label}:</b> {s.items}</p>)}
      {r.experience?.map((e, i) => <div key={i}><b className="text-zinc-300">{[e.role, e.company, e.location, e.period].filter(Boolean).join(', ')}</b><ul className="list-disc pl-4">{e.bullets?.map((b, k) => <li key={k}>{b}</li>)}</ul></div>)}
      {r.projects?.map((p, i) => <p key={i}><b className="text-zinc-300">{p.name}</b> {p.tech && `(${p.tech})`} {p.description} {p.links}</p>)}
      {r.education?.map((e, i) => <p key={i}>{[e.degree, e.school, e.period].filter(Boolean).join(', ')}</p>)}
    </div>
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

const doing = (p: string[]) => p.map((k) => ({ add: 'reading the job', resume: 'creating resume', cover: 'creating cover letter' })[k] ?? k).join(' + ')
const AREA = 'mt-1 block w-full resize-y rounded-2xl border border-white/10 bg-white/[0.04] p-3 text-sm text-zinc-100 outline-none placeholder:text-zinc-500 focus:border-violet-400/60'

// A job found anywhere (Indeed, LinkedIn, a company site). The hunter reads the link when the site allows it;
// many boards block that, so the description can be pasted instead. It's then scored against your resume.
function AddJob({ done }: { done: () => void }) {
  const [f, setF] = useState({ url: '', text: '', title: '', company: '', location: '' })
  const [busy, setBusy] = useState(false)
  const submit = async (e: React.FormEvent) => {
    e.preventDefault()
    setBusy(true)
    try {
      await api('/api/jobhunter/add', { body: f })
      toast(f.text.trim() ? 'Added: scoring it now (about a minute)' : 'Added: reading the link now (about a minute)')
      done()
    } catch (err) { toast((err as Error).message, 'err') } finally { setBusy(false) }
  }
  return (
    <form onSubmit={submit} className="space-y-3 text-sm">
      <label className="block text-zinc-400">Link to the job
        <Input required type="url" value={f.url} onChange={(e) => setF({ ...f, url: e.target.value })} placeholder="https://in.indeed.com/viewjob?jk=…" className="mt-1" />
      </label>
      <label className="block text-zinc-400">Job description <span className="text-zinc-500">(optional: leave empty to let the app read the link)</span>
        <textarea value={f.text} onChange={(e) => setF({ ...f, text: e.target.value })} rows={6} maxLength={30000} className={AREA}
          placeholder="Paste the description here if the site needs a sign-in (Indeed and LinkedIn usually do)" />
      </label>
      <details>
        <summary className="cursor-pointer text-zinc-400">Title, company, location (optional: read from the description if empty)</summary>
        <div className="mt-2 grid gap-2 sm:grid-cols-3">
          <Input value={f.title} onChange={(e) => setF({ ...f, title: e.target.value })} maxLength={200} placeholder="Title" aria-label="Title" />
          <Input value={f.company} onChange={(e) => setF({ ...f, company: e.target.value })} maxLength={200} placeholder="Company" aria-label="Company" />
          <Input value={f.location} onChange={(e) => setF({ ...f, location: e.target.value })} maxLength={200} placeholder="Location" aria-label="Location" />
        </div>
      </details>
      <Button type="submit" variant="primary" loading={busy} icon={<Plus className="size-4" />} className="w-full">Add job</Button>
    </form>
  )
}

// Paste (or replace) the description of a job you added, e.g. when its page couldn't be read.
function PasteText({ j, reload }: { j: Job; reload: () => void }) {
  const [text, setText] = useState('')
  const [busy, setBusy] = useState(false)
  const need = j.Status === 'needtext'
  const reading = !!j.Pending?.includes('add')
  const save = async () => {
    setBusy(true)
    try { await api('/api/jobhunter/add', { body: { url: j.URL, text } }); toast('Saved: scoring it now (about a minute)'); setText(''); reload() } catch (e) { toast((e as Error).message, 'err') } finally { setBusy(false) }
  }
  return (
    <div className="space-y-1.5">
      {need && j.MakeErr && <p className="text-xs text-amber-300">{j.MakeErr}</p>}
      <textarea value={text} onChange={(e) => setText(e.target.value)} rows={need ? 6 : 3} maxLength={30000} aria-label="Job description" className={AREA}
        placeholder={need ? 'Open the job link, copy the whole description and paste it here' : 'Paste a fuller description to score it again (optional)'} />
      <Button icon={<ClipboardPaste className="size-4" />} loading={busy || reading} disabled={!text.trim()} onClick={save} className="w-full">
        {reading ? 'Reading it…' : 'Use this description'}
      </Button>
    </div>
  )
}
// Not scored yet: still being read, waiting for a pasted description, or the AI couldn't be reached.
const unscored = (j: Job) => j.Status === 'adding' || j.Status === 'needtext' || j.Reason?.startsWith('Not scored')

// How the owner's application is going, set by hand; the card takes the stage's color.
const STAGES = [
  { id: '', label: 'Not applied', card: 'border-transparent bg-white/[0.04] hover:bg-white/[0.08]', chip: 'bg-white/10 text-zinc-300' },
  { id: 'applied', label: 'Applied', card: 'border-sky-400 bg-sky-500/10 hover:bg-sky-500/15', chip: 'bg-sky-500/25 text-sky-200' },
  { id: 'heard', label: 'Heard back', card: 'border-amber-400 bg-amber-500/10 hover:bg-amber-500/15', chip: 'bg-amber-500/25 text-amber-200' },
  { id: 'interview', label: 'Interviewing', card: 'border-violet-400 bg-violet-500/10 hover:bg-violet-500/15', chip: 'bg-violet-500/25 text-violet-200' },
  { id: 'offer', label: 'Offer', card: 'border-emerald-400 bg-emerald-500/10 hover:bg-emerald-500/15', chip: 'bg-emerald-500/25 text-emerald-200' },
  { id: 'rejected', label: 'Rejected', card: 'border-rose-400 bg-rose-500/10 opacity-75 hover:bg-rose-500/15', chip: 'bg-rose-500/25 text-rose-200' },
  { id: 'skipped', label: 'Not interested', card: 'border-zinc-600 bg-white/[0.02] opacity-50 hover:bg-white/[0.06]', chip: 'bg-white/10 text-zinc-400' },
]
const stageOf = (j: Job) => STAGES.find((s) => s.id === (j.Stage ?? '')) ?? STAGES[0]

function StagePicker({ j, reload }: { j: Job; reload: () => void }) {
  const [busy, setBusy] = useState(false)
  if (j.Status === 'adding') return null // not in the hunter's list yet
  const set = async (body: { Stage?: string; Stashed?: boolean }) => {
    setBusy(true)
    try { await api('/api/jobhunter/stage', { method: 'PUT', body: { IDs: [j.ID], ...body } }); reload() } catch (e) { toast((e as Error).message, 'err') } finally { setBusy(false) }
  }
  return (
    <div className="space-y-1.5">
      <div className="flex items-center text-zinc-500">Your application
        <button type="button" disabled={busy} onClick={() => set({ Stashed: !j.Stashed })} className="ml-auto inline-flex items-center gap-1 rounded-full px-2 py-0.5 text-xs text-zinc-400 hover:bg-white/10 hover:text-zinc-200 disabled:opacity-50">
          {j.Stashed ? <><ArchiveRestore className="size-3.5" />Restore to the list</> : <><Archive className="size-3.5" />Stash (hide from the list)</>}
        </button>
      </div>
      <div className="flex flex-wrap gap-1.5" role="group" aria-label="Application status">
        {STAGES.map((s) => (
          <button key={s.id} type="button" disabled={busy} aria-pressed={stageOf(j).id === s.id} onClick={() => set({ Stage: s.id })}
            className={'rounded-full px-3 py-1 text-xs transition disabled:opacity-50 ' + (stageOf(j).id === s.id ? s.chip + ' ring-1 ring-current' : 'bg-white/[0.04] text-zinc-400 hover:bg-white/10')}>
            {s.label}
          </button>
        ))}
      </div>
    </div>
  )
}

const SELECT = 'h-9 rounded-xl border border-white/10 bg-zinc-900 px-2 text-sm text-zinc-100'
const time = (s?: string) => (s ? Date.parse(s) || 0 : 0)
const SORTS: { id: string; label: string; cmp: (a: Job, b: Job) => number }[] = [
  { id: 'best', label: 'Best first', cmp: () => 0 },
  { id: 'match', label: 'Match %', cmp: (a, b) => b.Match - a.Match },
  { id: 'newest', label: 'Newest found', cmp: (a, b) => time(b.Seen) - time(a.Seen) },
  { id: 'updated', label: 'Status last changed', cmp: (a, b) => time(b.StageAt) - time(a.StageAt) },
  { id: 'stage', label: 'Status', cmp: (a, b) => STAGES.findIndex((s) => s.id === (a.Stage ?? '')) - STAGES.findIndex((s) => s.id === (b.Stage ?? '')) },
  { id: 'company', label: 'Company A–Z', cmp: (a, b) => a.Company.localeCompare(b.Company) },
]

// stash hides jobs from the list (or brings them back); nothing is deleted.
async function stash(ids: string[], on: boolean, reload: () => void) {
  try { await api('/api/jobhunter/stage', { method: 'PUT', body: { IDs: ids, Stashed: on } }); toast(on ? `Stashed ${ids.length}` : 'Restored'); reload() } catch (e) { toast((e as Error).message, 'err') }
}
