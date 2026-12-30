import { Bot, CheckCircle2, ChevronLeft, ChevronRight, Circle, CircleDot, Flame, ListChecks, Menu, PanelLeftClose, Play, RotateCcw, Target, Trophy } from 'lucide-react'
import { lazy, Suspense, useEffect, useRef, useState, type ReactNode } from 'react'
import { Navigate, NavLink, useNavigate, useParams } from 'react-router-dom'
import { useUser } from '../App'
import { Button, Card, cx, Md, PageHeader, Progress, Spinner, toast } from '../components/ui'
import { api, useApi } from '../lib/api'
import { newId, post } from '../lib/chatrun'
import { enqueue, flush, get, loose, normalize, put, queued } from '../lib/pyoffline'

// The Python course: a sidebar of topics with progress dots, short lessons in the style of w3schools (examples you
// can try), a quiz at the end of each topic, and a dashboard with progress and knowledge scores. Content and marking
// are on the server (internal/pycoach).

type Status = 'done' | 'progress' | 'new'
type TopicInfo = { id: string; title: string; area: string; minutes: number; questions: number; right: number; status: Status; answered: number }
type TrackInfo = { key: string; title: string; blurb: string; topics: TopicInfo[]; done: number }
type AreaInfo = { key: string; title: string; score: number; n: number; done: number; topics: number }
type Overview = {
  tracks: TrackInfo[]; areas: AreaInfo[]; next: string; done: number; total: number; answers: number; right: number
  streak: number; today: number; goal: number; recent: { at: string; topic: string; title: string; correct: boolean }[] | null; python: string
}
type QView = { id: string; kind: 'mcq' | 'output' | 'code'; q: string; choices?: string[]; answered: boolean; correct: boolean; given?: string; attempts: number; answer?: string; model?: string; explain?: string }
type TopicView = TopicInfo & { track: string; lesson: string; quiz: QView[]; need: number; prev?: string; next?: string }
type Result = { correct: boolean; answer?: string; model?: string; explain?: string; output?: string; timedOut?: boolean; done: boolean; right: number }
type RunResult = { output: string; exit: number; timedOut: boolean; cut: boolean; ms: number; saved?: boolean }
type SyntaxErr = { line: number; col: number; code: string; msg: string }

const CodeEditor = lazy(() => import('../components/CodeEditor')) // CodeMirror loads only when an editor opens

export default function Python() {
  const { user } = useUser()
  const { '*': rest } = useParams()
  const id = rest?.replace(/\/$/, '') || ''
  const { data: live, reload } = useApi<Overview>(user.admin ? '/api/python' : null)
  const data = live ?? get<Overview | undefined>('py.overview', undefined) // the last one seen, while the server can't be reached
  useEffect(() => { if (live) put('py.overview', live) }, [live])
  const [menu, setMenu] = useState(false) // the topic list, opened on phones
  const [hideTopics, setHideTopics] = useState(() => get<boolean>('py.hideTopics', false)) // collapsed on wide screens for a full-width page
  const toggleTopics = () => { const v = !hideTopics; setHideTopics(v); put('py.hideTopics', v || undefined) }
  const [waiting, setWaiting] = useState(queued().length)
  useEffect(() => { // answers made offline go to the server as soon as it can be reached
    const sync = async () => { if (queued().length && (await flush())) reload(); setWaiting(queued().length) }
    sync()
    const t = setInterval(sync, 20000)
    window.addEventListener('online', sync)
    window.addEventListener('py:queued', sync)
    return () => { clearInterval(t); window.removeEventListener('online', sync); window.removeEventListener('py:queued', sync) }
  }, []) // eslint-disable-line react-hooks/exhaustive-deps
  useEffect(() => setMenu(false), [id])
  if (!user.admin) return <Navigate to="/" replace />
  return (
    <div className={cx('grid gap-4', !hideTopics && 'md:grid-cols-[17rem_minmax(0,1fr)]')}>
      <div className="md:sticky md:top-6 md:max-h-[calc(100dvh-3rem)] md:self-start">
        <Button className={cx('mb-2', hideTopics ? '' : 'w-full md:hidden')} icon={<Menu className="size-4" />} onClick={() => { setMenu((m) => !m); if (hideTopics) toggleTopics() }} aria-expanded={menu}>Topics</Button>
        {!hideTopics && <Button className="mb-2 hidden w-full md:inline-flex" icon={<PanelLeftClose className="size-4" />} onClick={toggleTopics} title="Hide the topic list: the lesson gets the full width">Hide topics</Button>}
        <Card className={cx('max-h-[70dvh] overflow-auto p-2 md:max-h-[calc(100dvh-3rem)]', hideTopics ? 'hidden' : menu ? 'block md:block' : 'hidden md:block')}>
          <Sidebar data={data} id={id} />
        </Card>
      </div>
      <div className="min-w-0">
        {waiting > 0 && <div role="status" className="mb-3 rounded-xl border border-amber-400/30 bg-amber-500/[0.08] px-3 py-2 text-xs text-amber-200">{waiting} answer{waiting === 1 ? '' : 's'} saved on this device, waiting for the server. They are sent by themselves when it can be reached.</div>}
        {!data ? <div className="grid place-items-center py-24"><Spinner className="size-8" /></div>
          : id ? <TopicPage key={id} id={id} data={data} refresh={reload} /> : <Dashboard data={data} />}
      </div>
    </div>
  )
}

function Dot({ s }: { s: Status }) {
  return s === 'done' ? <CheckCircle2 aria-label="done" className="size-4 shrink-0 text-emerald-400" />
    : s === 'progress' ? <CircleDot aria-label="in progress" className="size-4 shrink-0 text-violet-300" />
      : <Circle aria-label="not started" className="size-4 shrink-0 text-zinc-600" />
}

function Sidebar({ data, id }: { data?: Overview; id: string }) {
  const link = 'flex items-center gap-2 rounded-xl px-3 py-1.5 text-sm hover:bg-white/[0.06]'
  return (
    <nav aria-label="Python topics">
      <NavLink to="/python" end className={({ isActive }) => cx(link, 'mb-1 font-semibold', isActive && 'bg-violet-500/15 text-violet-200')}>
        <Trophy className="size-4 text-amber-300" />Dashboard
      </NavLink>
      {!data ? <div className="p-3"><Spinner className="size-5" /></div> : data.tracks.map((tr) => (
        <details key={tr.key} open className="group mt-2">
          <summary className="flex cursor-pointer list-none items-center justify-between px-3 py-1.5 text-xs font-semibold uppercase tracking-wide text-zinc-400">
            <span>{tr.title}</span><span className="font-normal normal-case text-zinc-500">{tr.done}/{tr.topics.length}</span>
          </summary>
          {tr.topics.map((t) => (
            <NavLink key={t.id} to={`/python/${t.id}`} className={({ isActive }) => cx(link, (isActive || id === t.id) && 'bg-violet-500/15 text-violet-200')}>
              <Dot s={t.status} /><span className="min-w-0 flex-1 truncate">{t.title}</span>
            </NavLink>
          ))}
        </details>
      ))}
    </nav>
  )
}

// ---------- dashboard ----------

const scoreColor = (s: number) => (s >= 80 ? 'bg-emerald-400' : s >= 60 ? 'bg-amber-400' : 'bg-rose-400')

function Stat({ icon, label, value, sub, bar }: { icon: ReactNode; label: string; value: ReactNode; sub?: ReactNode; bar?: number }) {
  return (
    <Card className="p-4">
      <div className="mb-1 flex items-center gap-2 text-xs text-zinc-400">{icon}{label}</div>
      <div className="text-2xl font-bold">{value}</div>
      {bar !== undefined && <Progress value={bar} className="mt-2" />}
      {sub && <div className="mt-1 text-xs text-zinc-500">{sub}</div>}
    </Card>
  )
}

function Dashboard({ data }: { data: Overview }) {
  const nav = useNavigate()
  const next = data.tracks.flatMap((t) => t.topics).find((t) => t.id === data.next)
  const acc = data.answers ? Math.round((data.right / data.answers) * 100) : 0
  return (
    <div>
      <PageHeader title="Python coach" subtitle={<>Short lessons, a quiz after each. {data.python ? `Examples run on Python ${data.python} on the M30.` : 'Python is not installed on the server, so “Try it” and code answers are off.'}</>}>
        {next && <Button variant="primary" icon={<Play className="size-4" />} onClick={() => nav(`/python/${next.id}`)}>{next.status === 'progress' ? 'Continue' : 'Start'}: {next.title}</Button>}
      </PageHeader>
      <div className="mb-4 grid grid-cols-2 gap-3 lg:grid-cols-4">
        <Stat icon={<ListChecks className="size-4" />} label="Topics done" value={<>{data.done}<span className="text-base font-normal text-zinc-500"> / {data.total}</span></>} bar={data.total ? data.done / data.total : 0} />
        <Stat icon={<Target className="size-4" />} label="Accuracy" value={data.answers ? `${acc}%` : '–'} sub={`${data.right} right of ${data.answers} answers`} bar={data.answers ? data.right / data.answers : 0} />
        <Stat icon={<Flame className="size-4 text-orange-300" />} label="Streak" value={<>{data.streak}<span className="text-base font-normal text-zinc-500"> day{data.streak === 1 ? '' : 's'}</span></>} sub="days in a row with an answer" />
        <Stat icon={<Trophy className="size-4 text-amber-300" />} label="Today" value={<>{data.today}<span className="text-base font-normal text-zinc-500"> / {data.goal}</span></>} sub="questions answered" bar={Math.min(1, data.today / data.goal)} />
      </div>
      <div className="grid gap-4 xl:grid-cols-2">
        <Card className="p-5">
          <h2 className="mb-3 font-semibold">Knowledge</h2>
          <ul className="space-y-3">
            {data.areas.map((a) => (
              <li key={a.key}>
                <div className="mb-1 flex items-baseline justify-between text-sm">
                  <span>{a.title}</span>
                  <span className="text-xs text-zinc-500">{a.score >= 0 ? <><b className="text-zinc-200">{a.score}%</b> over your last {a.n} answers</> : a.topics === 0 ? 'no lessons yet' : 'answer a few questions to see a score'} · {a.done}/{a.topics} topics</span>
                </div>
                <div className="h-2 overflow-hidden rounded-full bg-white/10"><div className={cx('h-full rounded-full transition-all', a.score >= 0 ? scoreColor(a.score) : 'bg-transparent')} style={{ width: `${Math.max(a.score, 0)}%` }} /></div>
              </li>
            ))}
          </ul>
          <p className="mt-3 text-xs text-zinc-500">Each score is the share of your last 20 answers in that area that were right, so it follows what you remember now, not what you once knew.</p>
        </Card>
        <Card className="p-5">
          <h2 className="mb-3 font-semibold">Tracks</h2>
          <ul className="space-y-4">
            {data.tracks.map((t) => (
              <li key={t.key}>
                <div className="mb-1 flex items-baseline justify-between text-sm"><span className="font-medium">{t.title}</span><span className="text-xs text-zinc-500">{t.done}/{t.topics.length}</span></div>
                <Progress value={t.topics.length ? t.done / t.topics.length : 0} />
                <p className="mt-1 text-xs text-zinc-500">{t.blurb}</p>
              </li>
            ))}
          </ul>
          {data.recent && data.recent.length > 0 && <>
            <h2 className="mb-2 mt-5 font-semibold">Recent answers</h2>
            <ul className="space-y-1 text-sm">
              {data.recent.map((r, i) => (
                <li key={i} className="flex items-center gap-2"><span className={r.correct ? 'text-emerald-400' : 'text-rose-400'}>{r.correct ? '✓' : '✗'}</span>
                  <NavLink to={`/python/${r.topic}`} className="min-w-0 flex-1 truncate hover:text-violet-200">{r.title}</NavLink>
                  <span className="text-xs text-zinc-500">{new Date(r.at).toLocaleString([], { month: 'short', day: 'numeric', hour: '2-digit', minute: '2-digit' })}</span></li>
              ))}
            </ul>
          </>}
        </Card>
      </div>
    </div>
  )
}

// ---------- a topic ----------

function TopicPage({ id, data, refresh }: { id: string; data: Overview; refresh: () => void }) {
  const cacheKey = `py.topic.${id}`
  const [tv, setTv] = useState<TopicView | undefined>(() => get<TopicView | undefined>(cacheKey, undefined)) // the copy from the last visit shows first
  const [error, setError] = useState('')
  const cur = useRef(tv)
  const setData = (v: TopicView) => { cur.current = v; setTv(v); put(cacheKey, v) }
  const nav = useNavigate()
  useEffect(() => {
    let gone = false
    api(`/api/python/topics/${id}/open`, { method: 'POST' }).then(refresh).catch(() => {})
    ;(async () => {
      await flush()
      if (queued().length) return // answers still waiting here are newer than the server's copy
      try { const v = await api<TopicView>(`/api/python/topics/${id}`); if (!gone) { setData(v); setError('') } } catch (e) { if (!gone && !cur.current) setError((e as Error).message) }
    })()
    return () => { gone = true }
  }, [id]) // eslint-disable-line react-hooks/exhaustive-deps
  if (error && !tv) return <Card className="p-6 text-sm text-zinc-400">{error}</Card>
  if (!tv) return <div className="grid place-items-center py-24"><Spinner className="size-8" /></div>
  const track = data.tracks.find((t) => t.key === tv.track)
  /** Notes an answer in the page at once (marking was done here or by the server), then lets the server catch up. */
  const record = (qid: string, given: string, correct: boolean, queue: boolean): boolean => {
    const before = cur.current ?? tv
    const next = applyAnswer(before, qid, given, correct)
    setData(next)
    if (queue) { enqueue({ op: 'answer', topic: id, id: qid, given }); window.dispatchEvent(new Event('py:queued')) }
    return before.status !== 'done' && next.status === 'done'
  }
  const retryQuiz = () => {
    setData(applyRetry(cur.current ?? tv))
    enqueue({ op: 'retry', topic: id })
    window.dispatchEvent(new Event('py:queued'))
  }
  const prevNext = (
    <div className="flex items-center justify-between gap-2">
      <Button disabled={!tv.prev} icon={<ChevronLeft className="size-4" />} onClick={() => nav(`/python/${tv.prev}`)}>Previous</Button>
      <Button variant="primary" disabled={!tv.next} onClick={() => nav(`/python/${tv.next}`)}>Next <ChevronRight className="size-4" /></Button>
    </div>
  )
  return (
    <div>
      <div className="mb-1 text-xs text-zinc-500">{track?.title} · about {tv.minutes} min</div>
      <div className="mb-4 flex flex-wrap items-center gap-3">
        <h1 className="text-3xl font-bold tracking-tight">{tv.title}</h1>
        <Dot s={tv.status} />
      </div>
      <Card className="p-5 sm:p-6"><Lesson md={tv.lesson} tryIt topic={tv.title} /></Card>
      <Quiz tv={tv} record={record} retryQuiz={retryQuiz} refresh={refresh} />
      <div className="mt-6">{prevNext}</div>
    </div>
  )
}

/** The topic as the server will have it once it has seen this answer. */
function applyAnswer(tv: TopicView, qid: string, given: string, correct: boolean): TopicView {
  const quiz = tv.quiz.map((q) => (q.id === qid ? { ...q, answered: true, correct, given, attempts: q.attempts + 1 } : q))
  const right = quiz.filter((q) => q.correct).length
  return { ...tv, quiz, right, answered: quiz.filter((q) => q.answered).length, status: tv.status === 'done' || right >= tv.need ? 'done' : 'progress' }
}

/** A retried quiz: every answer cleared, the topic stays done if it was. */
function applyRetry(tv: TopicView): TopicView {
  return { ...tv, quiz: tv.quiz.map((q) => ({ ...q, answered: false, correct: false, given: undefined, attempts: 0 })), right: 0, answered: 0, status: tv.status === 'done' ? 'done' : 'progress' }
}

// ---------- lessons: markdown with example boxes ----------

type Block = { t: 'text'; text: string } | { t: 'code'; info: string; body: string; out?: string }

function blocks(md: string): Block[] {
  const out: Block[] = []
  let text: string[] = []
  let fence: { info: string; body: string[] } | null = null
  const flush = () => { if (text.join('').trim()) out.push({ t: 'text', text: text.join('\n') }); text = [] }
  for (const l of md.split('\n')) {
    if (l.startsWith('```')) {
      if (!fence) { flush(); fence = { info: l.slice(3).trim(), body: [] } } else {
        const body = fence.body.join('\n')
        const prev = out.at(-1)
        if (fence.info === 'output' && prev?.t === 'code') prev.out = body // shown as this example's result
        else out.push({ t: 'code', info: fence.info, body })
        fence = null
      }
    } else if (fence) fence.body.push(l)
    else text.push(l)
  }
  flush()
  return out
}

const KW = new Set('False None True and as assert async await break class continue def del elif else except finally for from global if import in is lambda match case nonlocal not or pass raise return try while with yield'.split(' '))
const BUILTIN = new Set('print len range enumerate zip map filter sorted reversed sum min max abs round any all isinstance type str int float bool list dict set tuple open input iter next super self'.split(' '))

function highlight(code: string, lang: string): ReactNode {
  if (lang !== 'python') return code
  const out: ReactNode[] = []
  const re = /(#[^\n]*)|("""[\s\S]*?"""|'''[\s\S]*?'''|[fFrRbB]{0,2}"(?:\\.|[^"\\\n])*"|[fFrRbB]{0,2}'(?:\\.|[^'\\\n])*')|(\b\d[\d_]*(?:\.\d+)?\b)|(@?\b[A-Za-z_]\w*\b)/g
  let last = 0, k = 0
  for (let m = re.exec(code); m; m = re.exec(code)) {
    if (m.index > last) out.push(code.slice(last, m.index))
    const [t, com, str, num, word] = m
    const cls = com ? 'text-zinc-500 italic' : str ? 'text-emerald-300' : num ? 'text-orange-300' : word?.startsWith('@') ? 'text-yellow-300' : KW.has(word) ? 'text-fuchsia-300' : BUILTIN.has(word) ? 'text-cyan-300' : ''
    out.push(cls ? <span key={k++} className={cls}>{t}</span> : t)
    last = m.index + t.length
  }
  out.push(code.slice(last))
  return out
}

/** Lesson text: "> " lines become call-out boxes; the rest goes through the shared markdown renderer. */
function Text({ text }: { text: string }) {
  const parts: { quote: boolean; lines: string[] }[] = []
  for (const l of text.split('\n')) {
    const quote = l.startsWith('>')
    const line = quote ? l.replace(/^>\s?/, '') : l
    const last = parts.at(-1)
    if (last && last.quote === quote) last.lines.push(line)
    else parts.push({ quote, lines: [line] })
  }
  return <>{parts.map((p, i) => p.quote
    ? <div key={i} className="my-3 rounded-xl border-l-4 border-cyan-400/60 bg-cyan-400/[0.07] px-4 py-2 text-sm text-zinc-300"><Md text={p.lines.join('\n')} /></div>
    : <div key={i} className="text-[0.95rem] leading-relaxed text-zinc-300"><Md text={p.lines.join('\n')} /></div>)}</>
}

/** Opens a new UniSense-1 chat in which US-1 explains this code. */
function Explain({ code, out, topic, className }: { code: string; out?: string; topic?: string; className?: string }) {
  const { user } = useUser()
  const nav = useNavigate()
  if (!user.admin) return null
  const go = () => {
    const id = newId()
    const text = `Explain this Python code to me in depth, so that I really understand it${topic ? ` (it's from the lesson "${topic}")` : ''}.\n\n\`\`\`python\n${code.trimEnd()}\n\`\`\`${out ? `\n\nIt prints:\n\n\`\`\`\n${out.trimEnd()}\n\`\`\`` : ''}\n\nFirst say in one sentence what it does. Then go through it step by step: what each part does, why it's written that way, and which values the variables have while it runs. Then show the mistakes people often make with it. End with one small exercise for me, without the solution.`
    post({ user: user.id, id, key: newId(), title: `Explain: ${topic ?? code.trim().split('\n')[0]}`.slice(0, 60), by: 'pc', system: '', web: localStorage.getItem('homeai.web') !== '0', msg: { role: 'user', content: text } })
    nav('/ai', { state: { chat: id } })
  }
  return <button type="button" onClick={go} title="US-1 explains this code in a new chat" className={cx('inline-flex cursor-pointer items-center gap-1.5 rounded-md bg-violet-500/80 px-2.5 py-1 text-xs font-semibold text-white hover:bg-violet-500', className)}><Bot className="size-3.5" />Explain</button>
}

function Lesson({ md, tryIt, topic }: { md: string; tryIt?: boolean; topic?: string }) {
  return <div className="lesson space-y-1">{blocks(md).map((b, i) => b.t === 'text' ? <Text key={i} text={b.text} /> : <Example key={i} b={b} tryIt={tryIt} topic={topic} />)}</div>
}

function Example({ b, tryIt, topic }: { b: Extract<Block, { t: 'code' }>; tryIt?: boolean; topic?: string }) {
  const [open, setOpen] = useState(false)
  const lang = b.info.split(' ')[0] || 'text'
  const runnable = tryIt && b.info === 'python'
  return (
    <div className="my-3 overflow-hidden rounded-2xl border border-white/10 bg-black/30">
      <div className="flex items-center justify-between bg-white/[0.06] px-3 py-1.5 text-xs text-zinc-400">
        <span>{b.info === 'output' ? 'Output' : lang === 'python' ? 'Example' : lang}</span>
        <span className="flex items-center gap-2">
          {tryIt && lang === 'python' && !open && <Explain code={b.body} out={b.out} topic={topic} />}
          {runnable && <button type="button" onClick={() => setOpen((o) => !o)} className="cursor-pointer rounded-md bg-emerald-500 px-2.5 py-1 text-xs font-semibold text-white hover:bg-emerald-400">{open ? 'Close editor' : 'Try it Yourself »'}</button>}
        </span>
      </div>
      {open ? <TryIt code={b.body} out={b.out} topic={topic} /> : <pre className="overflow-x-auto p-3 text-[13px] leading-relaxed"><code>{highlight(b.body, lang)}</code></pre>}
      {b.out !== undefined && !open && (
        <div className="border-t border-white/10 bg-white/[0.03] px-3 py-2">
          <div className="text-[11px] uppercase tracking-wide text-zinc-500">Result</div>
          <pre className="overflow-x-auto text-[13px] text-zinc-200">{b.out}</pre>
        </div>
      )}
    </div>
  )
}

function Output({ r }: { r: RunResult }) {
  return (
    <div className="rounded-xl border border-white/10 bg-black/40 p-3 text-xs">
      <pre className="max-h-72 overflow-auto whitespace-pre-wrap text-zinc-200">{r.output || (r.timedOut ? '' : '(no output)')}</pre>
      <div className="mt-1 text-zinc-500">
        {r.saved ? 'Result saved with the lesson. Change the code to run it on the M30.' : <>{r.timedOut ? 'Stopped: it ran too long.' : r.exit === 0 ? 'Finished' : `Exited with code ${r.exit}`}{r.cut && ' · output cut'} · {(r.ms / 1000).toFixed(1)} s</>}
      </div>
    </div>
  )
}

/** "Try it Yourself": the example in an editor, run on the M30 in the sandbox. */
function TryIt({ code, out, topic }: { code: string; out?: string; topic?: string }) {
  const [src, setSrc] = useState(code)
  const [ran, setRan] = useState<RunResult | null>(null)
  const [busy, setBusy] = useState(false)
  const run = async () => {
    if (src === code && out !== undefined) return setRan({ output: out, exit: 0, timedOut: false, cut: false, ms: 0, saved: true }) // the lesson already has its result
    setBusy(true)
    try { setRan(await api<RunResult>('/api/python/run', { body: { code: src } })) } catch (e) { toast((e as Error).message, 'err') } finally { setBusy(false) }
  }
  return (
    <div className="space-y-2 p-2">
      <Suspense fallback={<Spinner className="size-5" />}><CodeEditor lang="python" value={src} onChange={(v) => { setSrc(v) }} label="Python example" /></Suspense>
      <div className="flex gap-2">
        <Button variant="primary" loading={busy} icon={<Play className="size-4" />} onClick={run}>Run</Button>
        <Button icon={<RotateCcw className="size-4" />} onClick={() => { setSrc(code); setRan(null) }}>Reset</Button>
        <Explain code={src} out={src === code ? out : undefined} topic={topic} className="ml-auto" />
      </div>
      {ran && <Output r={ran} />}
    </div>
  )
}

// ---------- the quiz ----------

type Recorder = (qid: string, given: string, correct: boolean, queue: boolean) => boolean

function Quiz({ tv, record, retryQuiz, refresh }: { tv: TopicView; record: Recorder; retryQuiz: () => void; refresh: () => void }) {
  const nav = useNavigate()
  const retry = () => { retryQuiz(); window.scrollTo({ top: document.getElementById('quiz')?.offsetTop ?? 0, behavior: 'smooth' }) }
  const answered = tv.quiz.filter((q) => q.answered).length
  const right = tv.quiz.filter((q) => q.correct).length
  return (
    <section id="quiz" className="mt-6">
      <div className="mb-3 flex flex-wrap items-end justify-between gap-2">
        <h2 className="text-xl font-bold">Quiz</h2>
        <div className="text-sm text-zinc-400">{right} right · {answered}/{tv.quiz.length} answered · {tv.need} right completes the topic</div>
      </div>
      <Progress value={right / tv.quiz.length} className="mb-4" />
      <div className="space-y-4">{tv.quiz.map((q, i) => <Question key={q.id} n={i + 1} q={q} topic={tv.id} record={record} refresh={refresh} />)}</div>
      {tv.status === 'done' && (
        <Card className="mt-4 flex flex-wrap items-center justify-between gap-3 border border-emerald-400/30 bg-emerald-500/[0.08] p-4">
          <div className="flex items-center gap-2 font-medium text-emerald-200"><CheckCircle2 className="size-5" />Topic complete{tv.next ? '. On to the next one?' : '.'}</div>
          <div className="flex gap-2">
            <Button icon={<RotateCcw className="size-4" />} onClick={retry}>Retry the quiz</Button>
            {tv.next && <Button variant="primary" onClick={() => nav(`/python/${tv.next}`)}>Next topic <ChevronRight className="size-4" /></Button>}
          </div>
        </Card>
      )}
      {tv.status !== 'done' && answered === tv.quiz.length && (
        <Card className="mt-4 flex flex-wrap items-center justify-between gap-3 p-4">
          <div className="text-sm text-zinc-300">That’s all of them, and {tv.need} right are needed. Read the explanations, then go again.</div>
          <Button icon={<RotateCcw className="size-4" />} onClick={retry}>Retry the quiz</Button>
        </Card>
      )}
    </section>
  )
}

const letter = (i: number) => String.fromCharCode(65 + i)
const KIND: Record<QView['kind'], string> = { mcq: 'choose one', output: 'what does it print?', code: 'write code' }

function Question({ n, q, topic, record, refresh }: { n: number; q: QView; topic: string; record: Recorder; refresh: () => void }) {
  const draftKey = `py.draft.${topic}.${q.id}` // what was typed last, kept for the next try, even after the quiz is retried
  const draft = () => get<string>(draftKey, '')
  const [given, setGiven] = useState(draft)
  const [again, setAgain] = useState(false) // answering a question that was already answered
  const [busy, setBusy] = useState(false)
  const [res, setRes] = useState<Result | null>(null) // what the last answer in this visit got, with the test output
  const [checking, setChecking] = useState(false)
  const [errs, setErrs] = useState<SyntaxErr[] | null>(null)
  const [noCheck, setNoCheck] = useState('')
  const [ran, setRan] = useState<RunResult | null>(null)
  const [running, setRunning] = useState(false)
  const open = !q.answered || again

  useEffect(() => { if (!q.answered) setGiven((g) => g || draft()) }, [q.answered]) // eslint-disable-line react-hooks/exhaustive-deps

  /** Marks it here when the page already knows the answer; only code that isn't the model answer goes to the server. */
  const send = async (g: string) => {
    if (!g.trim() || busy) return
    if (q.kind !== 'code') put(draftKey, g)
    const known = q.kind === 'mcq' ? g.trim().toUpperCase() === q.answer?.toUpperCase()
      : q.kind === 'output' ? loose(g) === loose(q.answer ?? '')
        : normalize(g) === normalize(q.model ?? '\u0000') ? true : undefined // undefined: only the tests can say
    if (known !== undefined) {
      setRes({ correct: known, answer: q.answer, model: q.model, explain: q.explain, done: false, right: 0 }); setAgain(false); setErrs(null); setNoCheck('')
      if (record(q.id, g, known, true)) toast('Topic complete 🎉')
      return
    }
    setBusy(true)
    try {
      const r = await api<Result>('/api/python/answer', { body: { topic, id: q.id, given: g } })
      setRes(r); setAgain(false); setErrs(null); setNoCheck('')
      record(q.id, g, r.correct, false)
      refresh()
      if (r.done) toast('Topic complete 🎉')
    } catch (e) { toast(e instanceof TypeError ? 'No connection. Your code is kept here: submit it again when the server can be reached.' : (e as Error).message, 'err') } finally { setBusy(false) }
  }
  const checkAndSend = async () => {
    if (!given.trim() || busy || checking) return
    put(draftKey, given)
    if (normalize(given) === normalize(q.model ?? '\u0000')) return send(given) // the model answer needs no syntax check or tests
    setChecking(true); setErrs(null); setNoCheck('')
    try {
      const found = (await api<{ errors: SyntaxErr[] }>('/api/python/check', { body: { code: given } })).errors ?? []
      if (found.length) return setErrs(found)
    } catch (e) { return setNoCheck((e as Error).message) } finally { setChecking(false) }
    send(given)
  }
  const run = async () => {
    if (!given.trim() || running) return
    setRunning(true)
    try { setRan(await api<RunResult>('/api/python/run', { body: { code: given } })) } catch (e) { toast(e instanceof TypeError ? 'No connection to the M30: running needs it.' : (e as Error).message, 'err') } finally { setRunning(false) }
  }
  const edit = (v: string) => { setGiven(v); put(draftKey, v); setErrs(null); setNoCheck('') }
  const tryAgain = () => { setAgain(true); setGiven(q.kind === 'mcq' ? '' : q.given || draft()); setRes(null); setRan(null) } // code and output keep what was typed

  return (
    <Card className={cx('p-4 sm:p-5', q.answered && !again && (q.correct ? 'ring-1 ring-emerald-400/30' : 'ring-1 ring-rose-400/30'))}>
      <div className="mb-2 flex items-center gap-2 text-xs text-zinc-500">
        <span className="font-semibold text-zinc-300">{n}.</span><span className="rounded-full bg-white/10 px-2 py-0.5">{KIND[q.kind]}</span>
        {q.answered && !again && <span className={q.correct ? 'text-emerald-300' : 'text-rose-300'}>{q.correct ? 'Right' : 'Not quite'}{q.attempts > 1 && ` · attempt ${q.attempts}`}</span>}
      </div>
      <div className="mb-3"><Lesson md={q.q} /></div>

      {q.kind === 'mcq' && (
        <div className="grid gap-2 sm:grid-cols-2">
          {q.choices?.map((c, i) => {
            const l = letter(i)
            const shown = !open
            return (
              <button key={i} type="button" disabled={shown || busy} onClick={() => send(l)}
                className={cx('flex cursor-pointer items-start gap-2 rounded-xl border px-3 py-2 text-left text-sm disabled:cursor-default',
                  shown && q.answer === l ? 'border-emerald-400/60 bg-emerald-500/15'
                    : shown && q.given === l ? 'border-rose-400/60 bg-rose-500/15'
                      : 'border-white/10 hover:bg-white/[0.08]')}>
                <span className="font-semibold text-zinc-400">{l}</span><span className="min-w-0 flex-1 whitespace-pre-wrap"><Md text={c} /></span>
              </button>
            )
          })}
        </div>
      )}

      {q.kind === 'output' && (open ? (
        <form onSubmit={(e) => { e.preventDefault(); send(given) }} className="space-y-2">
          <textarea value={given} onChange={(e) => { setGiven(e.target.value); put(draftKey, e.target.value) }} rows={Math.min(6, Math.max(2, (q.given ?? '').split('\n').length))} spellCheck={false} autoCapitalize="off" autoCorrect="off"
            aria-label={`Output of question ${n}`} placeholder="Type exactly what it prints, one line per line"
            className="w-full rounded-xl border border-white/10 bg-black/30 p-3 font-mono text-[13px] outline-none focus:border-violet-400" />
          <Button type="submit" variant="primary" loading={busy} disabled={!given.trim()}>Check</Button>
        </form>
      ) : (
        <div className="space-y-1 text-sm">
          <div className="text-xs text-zinc-500">You wrote</div><pre className="overflow-x-auto rounded-xl bg-black/30 p-3 text-[13px]">{q.given}</pre>
          {!q.correct && <><div className="text-xs text-zinc-500">It prints</div><pre className="overflow-x-auto rounded-xl bg-black/30 p-3 text-[13px]">{q.answer}</pre></>}
        </div>
      ))}

      {q.kind === 'code' && (open ? (
        <div className="space-y-2">
          <Suspense fallback={<Spinner className="size-5" />}><CodeEditor lang="python" value={given} onChange={edit} label={`Python answer to question ${n}`} /></Suspense>
          {(errs || noCheck) && (
            <div role="alert" className="rounded-xl border border-rose-500/30 bg-rose-500/[0.07] p-3 text-sm">
              {errs ? <>
                <div className="mb-1 font-medium text-rose-200">{errs.length} syntax error{errs.length === 1 ? '' : 's'}: fix {errs.length === 1 ? 'it' : 'them'}, or submit as it is</div>
                <ul className="space-y-0.5 text-zinc-300">{errs.map((e, i) => <li key={i}><span className="text-zinc-500">Line {e.line}, col {e.col}:</span> {e.msg}</li>)}</ul>
              </> : <div className="text-rose-200">Couldn’t check it: {noCheck}</div>}
              <Button className="mt-2" loading={busy} onClick={() => send(given)}>Submit anyway</Button>
            </div>
          )}
          {ran && <Output r={ran} />}
          <div className="flex flex-wrap gap-2">
            <Button icon={<Play className="size-4" />} loading={running} disabled={!given.trim()} onClick={run} title="Run your code on the M30 and show what it prints. Nothing is submitted.">{running ? 'Running…' : 'Run'}</Button>
            <Button variant="primary" loading={checking || busy} disabled={!given.trim()} onClick={checkAndSend} title="Checks the syntax first, then runs your code against hidden tests">{checking ? 'Checking…' : 'Check & submit'}</Button>
          </div>
          <p className="text-xs text-zinc-500">Marked by running your code against hidden tests on the M30, so it has to work, not just look right.</p>
        </div>
      ) : (
        <div className="space-y-2">
          <div className="flex items-center justify-between text-xs text-zinc-500">Your answer{q.given && <Explain code={q.given} />}</div>
          <pre className="overflow-x-auto rounded-xl bg-black/30 p-3 text-[13px]"><code>{highlight(q.given ?? '', 'python')}</code></pre>
          {res && res.output && !q.correct && <><div className="text-xs text-zinc-500">What the tests said</div><pre className="max-h-60 overflow-auto whitespace-pre-wrap rounded-xl bg-rose-500/[0.07] p-3 text-xs text-rose-100">{res.output}</pre></>}
          {res?.timedOut && <p className="text-xs text-rose-300">It ran too long and was stopped (an endless loop?).</p>}
        </div>
      ))}

      {!open && (
        <div className="mt-3 space-y-2 border-t border-white/10 pt-3 text-sm">
          {q.kind === 'code' && q.model && <>
            <div className="flex items-center justify-between text-xs text-zinc-500">A good answer<Explain code={q.model} /></div>
            <pre className="overflow-x-auto rounded-xl bg-black/30 p-3 text-[13px]"><code>{highlight(q.model, 'python')}</code></pre>
          </>}
          {q.explain && <div className="text-zinc-300"><Md text={q.explain} /></div>}
          {!q.correct && <Button icon={<RotateCcw className="size-4" />} onClick={tryAgain}>Try again</Button>}
        </div>
      )}
    </Card>
  )
}
