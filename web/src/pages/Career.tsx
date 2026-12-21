import { Check, Flame, Play, SquareTerminal, GraduationCap, History, MessageSquare, NotebookPen, RefreshCw, Save, Send, Target, Trash2, X } from 'lucide-react'
import { lazy, Suspense, useState } from 'react'
import { Navigate } from 'react-router-dom'
import { useUser } from '../App'
import { Button, Card, cx, IconButton, Input, Md, PageHeader, Progress, Spinner, toast } from '../components/ui'
import { api, useApi, useUS1 } from '../lib/api'
import type { CodeError } from '../components/CodeEditor'

// The career coach: a study plan from the resume, the work log and quiz results; 10 open questions, each
// replaced once answered; every answer kept; and a chat with the coach.
export type Q = { id: string; topic: string; kind: 'mcq' | 'short' | 'code'; lang?: string; q: string; choices?: string[]; answer?: string; explain?: string; given?: string; correct: boolean; feedback?: string; at: string }
type Topic = { name: string; why: string; level: number; asked: number; right: number }
type Chat = { at: string; q: string; a: string }
export type CareerData = {
  target: string; ai: string; topics: Topic[] | null; lacking: string; planAt: string; open: Q[]; today: number; goal: number
  streak: number; total: number; right: number; log: { at: string; text: string }[]; chat: Chat[] | null; busy: string; error: string
}

const LEVELS = ['new', 'basic', 'working', 'strong']
const letter = (i: number) => String.fromCharCode(65 + i)
const CodeEditor = lazy(() => import('../components/CodeEditor')) // CodeMirror loads only when a code question shows
const LANG: Record<string, string> = { csharp: 'C#', sql: 'SQL (T-SQL)', typescript: 'TypeScript', javascript: 'JavaScript' }
const langName = (l?: string) => LANG[l ?? ''] ?? 'C#'
const fence = (q: Q, code?: string) => (q.kind === 'code' && code ? '```' + (q.lang ?? '') + '\n' + code + '\n```' : code ?? '')

export default function Career() {
  const { user } = useUser()
  const { data, reload } = useApi<CareerData>(user.admin ? '/api/career' : null, 4000)
  const [answered, setAnswered] = useState<Q[]>([]) // this visit's results, newest first
  if (!user.admin) return <Navigate to="/" replace />
  const run = async (plan: boolean) => {
    try { await api('/api/career/run', { body: { plan } }); reload() } catch (e) { toast((e as Error).message, 'err') }
  }
  const got = (q: Q) => { setAnswered((a) => [q, ...a]); reload() }
  const acc = data?.total ? Math.round((data.right / data.total) * 100) : 0
  return (
    <div>
      <PageHeader title="Career coach" subtitle={<>Your way into a <b className="text-zinc-200">{data?.target ?? 'full-stack .NET'}</b> job: what to study, where you’re lacking, and {data?.goal ?? 10} questions a day. It knows your resume and the work log below.</>} />

      <div className="mb-4 grid grid-cols-2 gap-3 lg:grid-cols-4">
        <Stat label="Today" value={`${data?.today ?? 0} of ${data?.goal ?? 10}`}><Progress value={Math.min(100, ((data?.today ?? 0) / (data?.goal ?? 10)) * 100)} className="mt-2" /></Stat>
        <Stat label="Streak" value={<span className="flex items-center gap-1.5"><Flame className={cx('size-5', data?.streak ? 'text-orange-400' : 'text-zinc-600')} />{data?.streak ?? 0} day{data?.streak === 1 ? '' : 's'}</span>} />
        <Stat label="Right answers" value={data?.total ? `${acc}%` : '–'} />
        <Stat label="Answered in all" value={data?.total ?? 0} />
      </div>

      {data?.busy && <div className="mb-4 flex items-center gap-2 rounded-2xl bg-violet-500/10 px-4 py-3 text-sm text-violet-200"><Spinner className="size-4" />{data.busy} This can take a minute or two.</div>}
      {data?.error && !data.busy && (
        <div className="mb-4 flex flex-wrap items-center gap-3 rounded-2xl bg-rose-500/10 px-4 py-3 text-sm text-rose-200">
          <span className="min-w-0 flex-1">{data.error}</span>
          <Button icon={<RefreshCw className="size-4" />} onClick={() => run(false)}>Try again</Button>
        </div>
      )}

      <div className="grid gap-4 xl:grid-cols-2">
        <Card className="p-4 sm:p-6 xl:col-span-2">
          <h2 className="mb-1 flex items-center gap-2 font-semibold"><span className="rounded-xl bg-violet-500/15 p-1.5 text-violet-300"><GraduationCap className="size-4" /></span>Today’s questions</h2>
          <p className="mb-3 text-sm text-zinc-400">Answer in any order; each answered question is replaced by a new one. Pick a choice, write one line, or write code in the language shown.</p>
          {answered.length > 0 && <div className="mb-3 space-y-2">{answered.slice(0, 3).map((q) => <Result key={q.id} q={q} />)}</div>}
          <div className="space-y-3">
            {data?.open.map((q, i) => <Question key={q.id} n={i + 1} q={q} onDone={got} />)}
            {data && !data.open.length && !data.busy && <p className="text-sm text-zinc-500">No questions yet.</p>}
          </div>
        </Card>

        <Plan data={data} onRedo={() => run(true)} />
        <div className="space-y-4">
          <Settings data={data} reload={reload} />
          <WorkLog data={data} reload={reload} />
        </div>
        <Ask data={data} reload={reload} />
        <Answered total={data?.total ?? 0} />
      </div>
    </div>
  )
}

function Stat({ label, value, children }: { label: string; value: React.ReactNode; children?: React.ReactNode }) {
  return <Card className="p-4"><div className="text-xs text-zinc-500">{label}</div><div className="mt-1 text-xl font-semibold">{value}</div>{children}</Card>
}

function Question({ n, q, onDone }: { n: number; q: Q; onDone: (q: Q) => void }) {
  const [given, setGiven] = useState('')
  const [busy, setBusy] = useState<string | null>(null)
  const [checking, setChecking] = useState(false)
  const [errs, setErrs] = useState<CodeError[] | null>(null)
  const [noCheck, setNoCheck] = useState('') // why the code couldn't be checked
  const lang = q.lang ?? 'csharp'
  const checkable = lang === 'csharp' || lang === 'typescript' || lang === 'javascript'
  const send = async (g: string) => {
    if (!g.trim() || busy) return
    setBusy(g)
    try { onDone(await api<Q>('/api/career/answer', { body: { id: q.id, given: g } })) } catch (e) { toast((e as Error).message, 'err'); setBusy(null) }
  }
  // Compile (C#, on the server) or parse (JS/TS, here) first; submit only when it's clean, else show the errors.
  const checkAndSend = async () => {
    if (!given.trim() || busy || checking) return
    setChecking(true); setErrs(null); setNoCheck('')
    try {
      const found = lang === 'csharp'
        ? (await api<{ errors: CodeError[] }>('/api/career/check', { body: { lang, code: given } })).errors ?? []
        : (await import('../components/CodeEditor')).syntaxErrors(lang, given)
      if (found.length) return setErrs(found)
    } catch (e) {
      return setNoCheck((e as Error).message)
    } finally { setChecking(false) }
    send(given)
  }
  const edit = (v: string) => { setGiven(v); setErrs(null); setNoCheck('') }
  // Run (C# only): compiled and run on the M30 in a sandbox, output shown here. Nothing is submitted.
  const [ran, setRan] = useState<RunResult | null>(null)
  const [running, setRunning] = useState(false)
  const run = async () => {
    if (!given.trim() || running) return
    setRunning(true)
    try { setRan(await api<RunResult>('/api/career/runcode', { body: { lang, code: given } })) } catch (e) { toast((e as Error).message, 'err') } finally { setRunning(false) }
  }
  return (
    <div className="rounded-2xl bg-white/[0.04] p-4">
      <div className="mb-1 flex items-center gap-2 text-xs text-zinc-500"><span className="font-semibold text-zinc-400">{n}.</span><span className="rounded-full bg-white/10 px-2 py-0.5">{q.topic}</span>{q.kind === 'short' && <span>one-line answer</span>}{q.kind === 'code' && <span className="rounded-full bg-violet-500/15 px-2 py-0.5 text-violet-200">write code · {langName(q.lang)}</span>}</div>
      <div className="mb-3 text-sm leading-relaxed text-zinc-100"><Md text={q.q} /></div>
      {q.kind === 'mcq' ? (
        <div className="grid gap-2 sm:grid-cols-2">
          {q.choices?.map((c, i) => (
            <button key={i} type="button" disabled={!!busy} onClick={() => send(letter(i))}
              className={cx('flex cursor-pointer items-start gap-2 rounded-xl border border-white/10 px-3 py-2 text-left text-sm hover:bg-white/[0.08] disabled:cursor-default', busy === letter(i) && 'border-violet-400 bg-violet-500/15')}>
              <span className="font-semibold text-zinc-400">{letter(i)}</span><span className="min-w-0 flex-1 whitespace-pre-wrap">{c}</span>
            </button>
          ))}
        </div>
      ) : q.kind === 'code' ? (
        <div className="space-y-2">
          <Suspense fallback={<Spinner className="size-5" />}>
            <CodeEditor lang={q.lang} value={given} onChange={edit} label={`${langName(q.lang)} answer to question ${n}`} />
          </Suspense>
          {(errs || noCheck) && (
            <div role="alert" className="rounded-xl border border-rose-500/30 bg-rose-500/[0.07] p-3 text-sm">
              {errs ? <>
                <div className="mb-1 font-medium text-rose-200">{errs.length} error{errs.length === 1 ? '' : 's'}: fix {errs.length === 1 ? 'it' : 'them'}, or submit as it is</div>
                <Errors errs={errs} />
              </> : <div className="text-rose-200">Couldn’t check it: {noCheck}</div>}
              <Button className="mt-2" loading={!!busy} onClick={() => send(given)}>Submit anyway</Button>
            </div>
          )}
          {ran && <Output r={ran} />}
          <div className="flex flex-wrap gap-2">
          {lang === 'csharp' && <Button icon={<Play className="size-4" />} loading={running} disabled={!given.trim()} onClick={run} title="Compile and run it on the M30 and show what it prints">{running ? 'Running…' : 'Run'}</Button>}
          {checkable
            ? <Button variant="primary" loading={checking || !!busy} disabled={!given.trim()} onClick={checkAndSend}>{checking ? 'Compiling…' : `Compile & submit ${langName(q.lang)}`}</Button>
            : <Button variant="primary" loading={!!busy} disabled={!given.trim()} onClick={() => send(given)}>Submit {langName(q.lang)}</Button>}
          </div>
          {checkable && !errs && !noCheck && <p className="text-xs text-zinc-500">{lang === 'csharp' ? 'Compiled on the M30 first (a few seconds); names your code only assumes, like an Order class, are fine.' : 'Checked for syntax errors first (not types).'}</p>}
        </div>
      ) : (
        <form onSubmit={(e) => { e.preventDefault(); send(given) }} className="flex gap-2">
          <Input value={given} onChange={(e) => setGiven(e.target.value)} placeholder="Your answer in a line" maxLength={1000} className="min-w-0 flex-1" aria-label={`Answer to question ${n}`} />
          <Button type="submit" variant="primary" loading={!!busy} disabled={!given.trim()}>Answer</Button>
        </form>
      )}
      {busy && q.kind !== 'mcq' && <p className="mt-2 text-xs text-zinc-500">Checking your answer…</p>}
    </div>
  )
}

type RunResult = { errors?: CodeError[]; output: string; exit: number; timedOut: boolean; cut: boolean; ms: number }

function Errors({ errs }: { errs: CodeError[] }) {
  return (
    <ul className="space-y-0.5 text-zinc-300">
      {errs.map((e, i) => <li key={i}><span className="text-zinc-500">Line {e.line}, col {e.col}:</span> {e.msg} {e.code !== 'syntax' && <span className="text-xs text-zinc-600">{e.code}</span>}</li>)}
    </ul>
  )
}

// What a Run printed, like a console.
function Output({ r }: { r: RunResult }) {
  const status = r.errors ? 'didn’t compile' : r.timedOut ? 'stopped: it ran too long (an endless loop?)' : r.exit === 0 ? 'finished' : `ended with exit code ${r.exit}`
  return (
    <div className="rounded-xl border border-white/10 bg-black/40 p-3 text-sm" aria-live="polite">
      <div className={cx('mb-1 flex items-center gap-1.5 text-xs', r.exit === 0 && !r.timedOut ? 'text-zinc-500' : 'text-rose-300')}>
        <SquareTerminal className="size-3.5" />Output · {status} · {(r.ms / 1000).toFixed(1)} s
      </div>
      {r.errors ? <Errors errs={r.errors} /> : (
        <pre className="max-h-72 overflow-auto whitespace-pre-wrap break-words font-mono text-xs leading-relaxed text-zinc-200">
          {r.output || '(no output: add a line that uses your code, e.g. Console.WriteLine(Sum([1, 2, 3])))'}{r.cut && '\n… cut here: it printed more than 64 KB'}
        </pre>
      )}
    </div>
  )
}

function Result({ q }: { q: Q }) {
  const right = q.kind === 'mcq' && q.answer ? `${q.answer}. ${q.choices?.[q.answer.charCodeAt(0) - 65] ?? ''}` : q.answer
  const mine = q.kind === 'mcq' && q.given ? `${q.given.toUpperCase()}. ${q.choices?.[q.given.toUpperCase().charCodeAt(0) - 65] ?? ''}` : q.given
  return (
    <div className={cx('rounded-2xl border p-3 text-sm', q.correct ? 'border-emerald-500/30 bg-emerald-500/[0.07]' : 'border-rose-500/30 bg-rose-500/[0.07]')}>
      <div className="mb-1 flex items-center gap-2 font-medium">
        {q.correct ? <Check className="size-4 text-emerald-300" /> : <X className="size-4 text-rose-300" />}
        <span className={q.correct ? 'text-emerald-200' : 'text-rose-200'}>{q.correct ? 'Right' : 'Not quite'}</span>
        <span className="text-xs text-zinc-500">{q.topic} · {new Date(q.at).toLocaleString()}</span>
      </div>
      <div className="text-zinc-200"><Md text={q.q} /></div>
      {q.kind === 'code' ? <>
        <div className="mt-1 text-zinc-400">You ({langName(q.lang)}):</div><Md text={fence(q, mine)} />
        <div className="text-zinc-400">A good answer:</div><Md text={fence(q, right)} />
      </> : <>
        <div className="mt-1 text-zinc-400">You: <span className="text-zinc-200">{mine}</span></div>
        {!q.correct || q.kind === 'short' ? <div className="text-zinc-400">{q.kind === 'mcq' ? 'Right answer' : 'A good answer'}: <span className="text-zinc-200">{right}</span></div> : null}
      </>}
      {q.feedback && <div className="mt-1 text-zinc-300">{q.feedback}</div>}
      {q.explain && <div className="mt-1 text-zinc-400"><Md text={q.explain} /></div>}
    </div>
  )
}

function Plan({ data, onRedo }: { data?: CareerData; onRedo: () => void }) {
  const topics = [...(data?.topics ?? [])].sort((a, b) => a.level - b.level || a.name.localeCompare(b.name))
  return (
    <Card className="p-4 sm:p-6">
      <div className="mb-2 flex items-center gap-2">
        <h2 className="flex items-center gap-2 font-semibold"><span className="rounded-xl bg-cyan-500/15 p-1.5 text-cyan-300"><Target className="size-4" /></span>Where you stand</h2>
        <Button className="ml-auto" icon={<RefreshCw className="size-4" />} disabled={!!data?.busy} onClick={onRedo} title="Ask the coach to look at everything again">Redo plan</Button>
      </div>
      {data?.lacking && <div className="mb-3 rounded-2xl bg-white/[0.04] p-3 text-sm leading-relaxed text-zinc-200"><Md text={data.lacking} /></div>}
      {data?.planAt && !data.planAt.startsWith('0001') && <p className="mb-3 text-xs text-zinc-500">Plan made {new Date(data.planAt).toLocaleString()}. Weakest topics first: study from the top.</p>}
      <ul className="space-y-2">
        {topics.map((t) => (
          <li key={t.name} className="text-sm">
            <div className="flex items-center gap-2">
              <span className="min-w-0 flex-1 font-medium text-zinc-200">{t.name}</span>
              {t.asked > 0 && <span className="text-xs text-zinc-500">{t.right} of {t.asked} right</span>}
              <span className="flex gap-0.5" title={`Level: ${LEVELS[t.level]}`} aria-label={`Level: ${LEVELS[t.level]}`}>
                {[0, 1, 2].map((i) => <span key={i} className={cx('h-2 w-5 rounded-full', i < t.level ? 'bg-cyan-400' : 'bg-white/10')} />)}
              </span>
              <span className="w-14 text-right text-xs text-zinc-500">{LEVELS[t.level]}</span>
            </div>
            <div className="text-xs text-zinc-500">{t.why}</div>
          </li>
        ))}
      </ul>
    </Card>
  )
}

function Settings({ data, reload }: { data?: CareerData; reload: () => void }) {
  const us1 = useUS1()
  const mini = useUS1(true, '/api/localai/mini')
  const [target, setTarget] = useState<string>()
  const [ai, setAi] = useState<string>()
  const save = async () => {
    try { await api('/api/career/settings', { method: 'PUT', body: { target: target ?? data?.target, ai: ai ?? data?.ai } }); toast('Saved'); setTarget(undefined); setAi(undefined); reload() } catch (e) { toast((e as Error).message, 'err') }
  }
  const cur = ai ?? data?.ai ?? ''
  return (
    <Card className="p-4 sm:p-6">
      <h2 className="mb-3 font-semibold">Goal and AI</h2>
      <label className="mb-1 block text-xs text-zinc-500" htmlFor="career-target">The job you want</label>
      <Input id="career-target" value={target ?? data?.target ?? ''} onChange={(e) => setTarget(e.target.value)} maxLength={200} className="mb-3 w-full" />
      <label className="mb-1 block text-xs text-zinc-500" htmlFor="career-ai">AI that writes and checks questions</label>
      <div className="flex gap-2">
        <select id="career-ai" value={cur} onChange={(e) => setAi(e.target.value)} className="h-10 min-w-0 flex-1 rounded-2xl border border-white/10 bg-zinc-900 px-3 text-sm text-zinc-100">
          <option value="">Claude</option>
          <option value="us-1" disabled={us1 !== 'ok' && cur !== 'us-1'}>UniSense-1 (free, on your PC){us1 !== 'ok' ? ': offline' : ''}</option>
          <option value="us-1-mini" disabled={mini !== 'ok' && cur !== 'us-1-mini'}>US-1 Mini (free, on this phone){mini === 'ok' ? '' : mini === 'disabled' ? ': switched off in Settings' : mini === 'none' ? ': not installed' : ': not running'}</option>
        </select>
        <Button variant="primary" icon={<Save className="size-4" />} disabled={target === undefined && ai === undefined} onClick={save}>Save</Button>
      </div>
      {cur === 'us-1' && <p className="mt-2 text-xs text-zinc-500">When your PC is off, Claude answers instead.</p>}
      {cur === 'us-1-mini' && <p className="mt-2 text-xs text-zinc-500">Small and slow, but needs no PC. When it isn't running, Claude answers instead.</p>}
    </Card>
  )
}

function WorkLog({ data, reload }: { data?: CareerData; reload: () => void }) {
  const [text, setText] = useState('')
  const [busy, setBusy] = useState(false)
  const add = async (e: React.FormEvent) => {
    e.preventDefault()
    if (!text.trim()) return
    setBusy(true)
    try { await api('/api/career/log', { body: { text } }); setText(''); reload() } catch (err) { toast((err as Error).message, 'err') } finally { setBusy(false) }
  }
  const remove = async (at: string) => {
    try { await api(`/api/career/log?at=${encodeURIComponent(at)}`, { method: 'DELETE' }); reload() } catch (e) { toast((e as Error).message, 'err') }
  }
  return (
    <Card className="p-4 sm:p-6">
      <h2 className="mb-1 flex items-center gap-2 font-semibold"><span className="rounded-xl bg-emerald-500/15 p-1.5 text-emerald-300"><NotebookPen className="size-4" /></span>What I did today</h2>
      <p className="mb-3 text-sm text-zinc-400">A line or two about your work or study each day. The coach uses it to know what you already know.</p>
      <form onSubmit={add} className="space-y-2">
        <textarea value={text} onChange={(e) => setText(e.target.value)} rows={2} maxLength={2000} aria-label="What you did today"
          placeholder="e.g. Added paging to an EF Core query; read about middleware order"
          className="w-full resize-y rounded-2xl border border-white/10 bg-zinc-900 px-3 py-2 text-sm text-zinc-100 placeholder:text-zinc-500" />
        <Button type="submit" variant="primary" loading={busy} disabled={!text.trim()}>Add</Button>
      </form>
      <ul className="mt-3 space-y-1.5">
        {data?.log.slice(0, 8).map((e) => (
          <li key={e.at} className="flex items-start gap-2 text-sm">
            <span className="w-14 shrink-0 text-xs leading-5 text-zinc-500">{new Date(e.at).toLocaleDateString(undefined, { day: 'numeric', month: 'short' })}</span>
            <span className="min-w-0 flex-1 whitespace-pre-wrap text-zinc-300">{e.text}</span>
            <IconButton label="Delete this entry" onClick={() => remove(e.at)} className="size-7"><Trash2 className="size-3.5" /></IconButton>
          </li>
        ))}
      </ul>
    </Card>
  )
}

function Ask({ data, reload }: { data?: CareerData; reload: () => void }) {
  const [q, setQ] = useState('')
  const [busy, setBusy] = useState(false)
  const [mine, setMine] = useState<Chat | null>(null) // shown at once, before the next poll brings it
  const hist = data?.chat ?? []
  const shown = mine && !hist.some((c) => c.at === mine.at) ? [...hist, mine] : hist
  const newest = shown[shown.length - 1]?.at
  const send = async (e: React.FormEvent) => {
    e.preventDefault()
    if (!q.trim()) return
    setBusy(true)
    try { setMine(await api<Chat>('/api/career/ask', { body: { q } })); setQ(''); reload() } catch (err) { toast((err as Error).message, 'err') } finally { setBusy(false) }
  }
  return (
    <Card className="p-4 sm:p-6">
      <h2 className="mb-1 flex items-center gap-2 font-semibold"><span className="rounded-xl bg-violet-500/15 p-1.5 text-violet-300"><MessageSquare className="size-4" /></span>Ask the coach</h2>
      <p className="mb-3 text-sm text-zinc-400">“Explain the question I got wrong”, “give me a 30-minute plan for tonight”, “quiz me on async/await”.</p>
      <form onSubmit={send} className="flex gap-2">
        <Input value={q} onChange={(e) => setQ(e.target.value)} placeholder="Ask anything…" maxLength={2000} className="min-w-0 flex-1" aria-label="Question for the coach" />
        <Button type="submit" variant="primary" icon={<Send className="size-4" />} loading={busy}>Ask</Button>
      </form>
      {busy && <p className="mt-3 text-sm text-zinc-400">Thinking… this can take up to a minute.</p>}
      <div className="mt-3 space-y-2">
        {[...shown].reverse().map((c) => (
          <details key={c.at} open={c.at === newest} className="group rounded-2xl bg-white/[0.04] p-3 text-sm">
            <summary className="flex cursor-pointer list-none items-start gap-2 font-medium text-zinc-200">
              <span className="text-zinc-500 transition-transform group-open:rotate-90">›</span><span className="min-w-0 flex-1">{c.q}</span>
            </summary>
            <div className="mt-2 leading-relaxed text-zinc-300"><Md text={c.a} /></div>
            <div className="mt-1 text-xs text-zinc-500">{new Date(c.at).toLocaleString()}</div>
          </details>
        ))}
      </div>
    </Card>
  )
}

// Every answered question, newest first, loaded only when opened.
function Answered({ total }: { total: number }) {
  const [open, setOpen] = useState(false)
  const [find, setFind] = useState('')
  const [only, setOnly] = useState<'all' | 'wrong'>('all')
  const { data } = useApi<Q[]>(open ? '/api/career/history' : null)
  const f = find.toLowerCase()
  const list = (data ?? []).filter((q) => (only === 'all' || !q.correct) && (!f || q.q.toLowerCase().includes(f) || q.topic.toLowerCase().includes(f)))
  return (
    <Card className="p-4 sm:p-6">
      <div className="mb-1 flex items-center gap-2">
        <h2 className="flex items-center gap-2 font-semibold"><span className="rounded-xl bg-amber-500/15 p-1.5 text-amber-300"><History className="size-4" /></span>Every question so far</h2>
        <Button className="ml-auto" onClick={() => setOpen(!open)} disabled={!total}>{open ? 'Hide' : `Show ${total}`}</Button>
      </div>
      <p className="text-sm text-zinc-400">All questions you answered, with your answers and the right ones.</p>
      {open && (
        <>
          <div className="mt-3 flex gap-2">
            <Input value={find} onChange={(e) => setFind(e.target.value)} placeholder="Search questions or topics" className="min-w-0 flex-1" aria-label="Search answered questions" />
            <select value={only} onChange={(e) => setOnly(e.target.value as 'all' | 'wrong')} aria-label="Which answers" className="h-10 rounded-2xl border border-white/10 bg-zinc-900 px-3 text-sm text-zinc-100">
              <option value="all">All</option><option value="wrong">Wrong only</option>
            </select>
          </div>
          {!data ? <Spinner className="mt-3 size-5" /> : <div className="mt-3 max-h-[36rem] space-y-2 overflow-y-auto pr-1">{list.map((q) => <Result key={q.id} q={q} />)}{!list.length && <p className="text-sm text-zinc-500">Nothing matches.</p>}</div>}
        </>
      )}
    </Card>
  )
}
