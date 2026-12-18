import { redo, undo } from '@codemirror/commands'
import type { EditorView } from '@codemirror/view'
import { Bot, ChevronDown, ChevronRight, ChevronsDownUp, Code2, FilePlus2, FileText, Files, FlaskConical, Folder, FolderOpen, FolderPlus, Hammer, Pencil, Play, Plus, RefreshCw, Send, Server, Square, Trash2, Wrench, X } from 'lucide-react'
import { lazy, Suspense, useCallback, useEffect, useMemo, useRef, useState } from 'react'
import { Navigate } from 'react-router-dom'
import { useUser } from '../App'
import { Button, Card, cx, Empty, Input, Modal, PageHeader, PromptModal, Spinner, toast } from '../components/ui'
import { api, bytes, useApi } from '../lib/api'

const CodeEditor = lazy(() => import('../components/CodeEditor'))

type Project = { name: string; updated: string }
type Result = { step: 'restore' | 'build' | 'run' | 'test' | 'start'; output: string; exit: number; timedOut: boolean; cut: boolean; ms: number }
type Doc = { saved: string | null; draft: string; binary?: number } // saved null = loading
type Node = { name: string; path: string; dir: boolean; kids: Node[] }
type AppState = { running: boolean; exit: number; log: string; cut: boolean; since?: string; other?: string }
type AgentModel = { id: string; label: string; available: boolean; note?: string }
type AgentStep = { kind: 'you' | 'text' | 'tool' | 'error'; text?: string; tool?: string; output?: string; failed?: boolean }
type AgentState = { model?: string; running?: boolean; steps: AgentStep[]; in?: number; out?: number }
type HttpReq = { method: string; url: string; headers: [string, string][]; body: string }
type Sent = { req: string; res?: { status: number; statusText: string; headers: [string, string][]; body: string; cut: boolean; ms: number }; err?: string }

// parseHttp reads a .http file as VS Code's REST Client and Visual Studio do: @name = value variables used as
// {{name}}, requests split by ###, a request line, headers, a blank line, then the body.
// shortcut: no {{$guid}}-style dynamic variables or environments; add them if .http files start using them.
function parseHttp(text: string): HttpReq[] {
  const lines = text.split(/\r?\n/)
  const vars: Record<string, string> = {}
  for (const l of lines) { const m = /^@([\w.-]+)\s*=\s*(.*?)\s*$/.exec(l); if (m) vars[m[1]] = m[2] }
  const sub = (v: string) => { for (let i = 0; i < 5 && v.includes('{{'); i++) v = v.replace(/{{\s*([\w.-]+)\s*}}/g, (all, k: string) => vars[k] ?? all); return v }
  const out: HttpReq[] = []
  let cur: HttpReq | null = null, inBody = false, body: string[] = []
  const end = () => { if (cur) { cur.body = sub(body.join('\n').trimEnd()); out.push(cur) } cur = null; inBody = false; body = [] }
  for (const l of lines) {
    const comment = /^\s*(#|\/\/)/.test(l)
    if (l.startsWith('###')) end()
    else if (!cur) {
      if (!l.trim() || comment || l.startsWith('@')) continue
      const m = /^(GET|POST|PUT|PATCH|DELETE|HEAD|OPTIONS)\s+(\S+)(?:\s+HTTP\/[\d.]+)?\s*$/i.exec(l.trim())
      if (m) cur = { method: m[1].toUpperCase(), url: sub(m[2]), headers: [], body: '' }
      else if (/^(https?:\/\/|{{)\S*$/.test(l.trim())) cur = { method: 'GET', url: sub(l.trim()), headers: [], body: '' }
    } else if (!inBody) {
      if (!l.trim()) inBody = true
      else if (!comment) { const h = /^([\w-]+)\s*:\s*(.*)$/.exec(l); if (h) cur.headers.push([h[1], sub(h[2])]) }
    } else body.push(l)
  }
  end()
  return out
}

const EXT: Record<string, [lang: string, label: string]> = {
  cs: ['csharp', 'C#'], csx: ['csharp', 'C#'], ts: ['typescript', 'TypeScript'], tsx: ['typescript', 'TypeScript React'], js: ['javascript', 'JavaScript'], jsx: ['javascript', 'JavaScript React'],
  sql: ['sql', 'SQL'], json: ['json', 'JSON'], css: ['css', 'CSS'], scss: ['css', 'SCSS'], html: ['html', 'HTML'], cshtml: ['html', 'Razor'], razor: ['html', 'Razor'],
  csproj: ['xml', 'XML'], fsproj: ['xml', 'XML'], props: ['xml', 'XML'], targets: ['xml', 'XML'], xml: ['xml', 'XML'], config: ['xml', 'XML'], slnx: ['xml', 'XML'], resx: ['xml', 'XML'],
  md: ['text', 'Markdown'], sln: ['text', 'Solution'], http: ['text', 'HTTP'], py: ['python', 'Python'], txt: ['text', 'Plain Text'], toml: ['text', 'TOML'],
}
const extOf = (f: string) => f.slice(f.lastIndexOf('.') + 1).toLowerCase()
const langOf = (f: string) => EXT[extOf(f)] ?? ['text', 'Plain Text']
const baseName = (p: string) => p.slice(p.lastIndexOf('/') + 1)
const dirOf = (p: string) => (p.includes('/') ? p.slice(0, p.lastIndexOf('/')) : '')
const under = (p: string, dir: string) => p === dir || p.startsWith(dir + '/')
const isProj = (f: string) => /\.(cs|fs|vb)proj$/i.test(f)
const isPyMain = (f: string) => /\.py$/i.test(f) && !/(^|\/)test_[^/]*$|_test\.py$/i.test(f) // a .py file Run can start

// File icon colours, roughly VS Code's Seti theme.
const ICON: Record<string, string> = { cs: '#a074c4', csproj: '#a074c4', sln: '#a074c4', slnx: '#a074c4', json: '#cbcb41', ts: '#519aba', tsx: '#519aba', js: '#cbcb41', jsx: '#519aba', css: '#519aba', html: '#e37933', cshtml: '#e37933', razor: '#e37933', md: '#519aba', http: '#e37933', py: '#519aba', sql: '#f55385', xml: '#e37933', config: '#6d8086' }

function tree(files: string[], dirs: string[]): Node[] {
  const root: Node = { name: '', path: '', dir: true, kids: [] }
  const at = new Map<string, Node>([['', root]])
  const folder = (p: string): Node => {
    let n = at.get(p)
    if (!n) {
      n = { name: baseName(p), path: p, dir: true, kids: [] }
      at.set(p, n)
      folder(dirOf(p)).kids.push(n)
    }
    return n
  }
  dirs.forEach(folder)
  files.forEach((f) => folder(dirOf(f)).kids.push({ name: baseName(f), path: f, dir: false, kids: [] }))
  const order = (n: Node) => { n.kids.sort((a, b) => Number(b.dir) - Number(a.dir) || a.name.localeCompare(b.name, undefined, { sensitivity: 'base' })); n.kids.forEach(order) }
  order(root)
  return root.kids
}

export default function Code() {
  const { user } = useUser()
  const { data: projects, reload } = useApi<Project[]>(user.admin ? '/api/code' : null)
  const [open, setOpen] = useState<string | null>(() => localStorage.getItem('code-open'))
  const [creating, setCreating] = useState(false)
  if (!user.admin) return <Navigate to="/" replace />
  const current = projects?.some((p) => p.name === open) ? open : projects?.[0]?.name ?? null
  const pick = (n: string) => { localStorage.setItem('code-open', n); setOpen(n) }
  return (
    <div>
      <PageHeader title="Code" subtitle={<span className="hidden sm:inline">.NET and Python projects, edited here and built, run and tested on this phone. Code runs sandboxed: no internet, none of your files, stopped after 5 minutes.</span>} />
      {!projects ? <Spinner /> : current
        ? <Workspace key={current} name={current} projects={projects} onPick={pick} onNew={() => setCreating(true)} onDeleted={() => { setOpen(null); reload() }} />
        : <Card className="p-6"><Empty icon={<Code2 className="size-8" />} title="No projects yet"><Button className="mt-3" variant="primary" icon={<Plus className="size-4" />} onClick={() => setCreating(true)}>New project</Button></Empty></Card>}
      <NewProject open={creating} onClose={() => setCreating(false)} onMade={(n) => { setCreating(false); reload(); pick(n) }} />
    </div>
  )
}

function NewProject({ open, onClose, onMade }: { open: boolean; onClose: () => void; onMade: (name: string) => void }) {
  const [name, setName] = useState('')
  const [template, setTemplate] = useState('console')
  const [busy, setBusy] = useState(false)
  const create = async (e: React.FormEvent) => {
    e.preventDefault()
    setBusy(true)
    try { await api('/api/code', { body: { name, template } }); setName(''); onMade(name) } catch (err) { toast((err as Error).message, 'err') } finally { setBusy(false) }
  }
  return (
    <Modal open={open} onClose={onClose} title="New project">
      <form onSubmit={create} className="space-y-3">
        <Input autoFocus aria-label="Project name" placeholder="Project name, e.g. Shop.API" value={name} onChange={(e) => setName(e.target.value)} pattern="[A-Za-z][A-Za-z0-9_.\-]{0,59}" title="Letters, digits, _ . and -, starting with a letter" required />
        <select aria-label="Template" value={template} onChange={(e) => setTemplate(e.target.value)} className="h-10 w-full rounded-2xl border border-white/10 bg-zinc-900 px-3 text-sm text-zinc-100">
          <option value="console">Console app</option>
          <option value="webapi">ASP.NET Core Web API</option>
          <option value="classlib">Class library</option>
          <option value="xunit">xUnit tests</option>
          <option value="python">Python app (with unittest tests)</option>
          <option value="pyapi">Python web API (FastAPI)</option>
        </select>
        <div className="flex justify-end gap-2">
          <Button type="button" onClick={onClose}>Cancel</Button>
          <Button type="submit" variant="primary" loading={busy}>{busy ? 'Creating… (~10 s)' : 'Create'}</Button>
        </div>
      </form>
    </Modal>
  )
}

// One project, laid out like VS Code: explorer, tabs, editor, output panel, status bar.
function Workspace({ name, projects, onPick, onNew, onDeleted }: { name: string; projects: Project[]; onPick: (n: string) => void; onNew: () => void; onDeleted: () => void }) {
  const base = `/api/code/${encodeURIComponent(name)}`
  const { data, reload } = useApi<{ files: string[]; dirs: string[] }>(`${base}/files`)
  const files = useMemo(() => data?.files ?? [], [data])
  const nodes = useMemo(() => tree(files, data?.dirs ?? []), [files, data])
  const projs = files.filter(isProj)
  const py = projs.length === 0 && !files.some((f) => /\.slnx?$/i.test(f)) && files.some((f) => f.endsWith('.py'))
  const runnables = py ? files.filter(isPyMain) : projs // what the Run picker offers

  const [tabs, setTabs] = useState<string[]>([])
  const [active, setActive] = useState<string | null>(null)
  const [docs, setDocs] = useState<Record<string, Doc>>({})
  const [sel, setSel] = useState<{ path: string; dir: boolean } | null>(null)
  const [expanded, setExpanded] = useState<Set<string>>(new Set())
  const [explorer, setExplorer] = useState(false) // the drawer on a phone; always shown on wide screens
  const [prompt, setPrompt] = useState<null | { kind: 'file' | 'folder' | 'rename'; initial: string }>(null)
  const [startup, setStartup] = useState(() => localStorage.getItem(`code-project:${name}`) ?? '')
  const [input, setInput] = useState('')
  const [panel, setPanel] = useState<'output' | 'input' | 'app' | 'response' | null>('output')
  const [appState, setAppState] = useState<AppState | null>(null)
  const [sent, setSent] = useState<Sent | null>(null)
  const [sending, setSending] = useState(false)
  const [agentOpen, setAgentOpen] = useState(() => localStorage.getItem('code-agent-open') === '1')
  const toggleAgent = () => setAgentOpen((o) => { localStorage.setItem('code-agent-open', o ? '0' : '1'); return !o })
  const [running, setRunning] = useState<string | null>(null)
  const [result, setResult] = useState<Result | null>(null)
  const [cursor, setCursor] = useState({ line: 1, col: 1 })
  const view = useRef<EditorView | null>(null)
  const touch = useMemo(() => matchMedia('(pointer: coarse)').matches, [])

  const doc = active ? docs[active] : undefined
  const dirty = (p: string) => { const d = docs[p]; return !!d && d.saved !== null && d.draft !== d.saved }

  const openFile = (p: string) => {
    setTabs((t) => (t.includes(p) ? t : [...t, p]))
    setActive(p)
    setSel({ path: p, dir: false })
    setExplorer(false)
    setExpanded((e) => { const n = new Set(e); for (let d = dirOf(p); d; d = dirOf(d)) n.add(d); return n })
    if (docs[p]) return
    setDocs((d) => ({ ...d, [p]: { saved: null, draft: '' } }))
    api<{ text?: string; binary?: boolean; size?: number }>(`${base}/file?path=${encodeURIComponent(p)}`)
      .then((r) => setDocs((d) => ({ ...d, [p]: r.binary ? { saved: '', draft: '', binary: r.size ?? 0 } : { saved: r.text ?? '', draft: r.text ?? '' } })))
      .catch((e) => { toast((e as Error).message, 'err'); closeTab(p, true) })
  }
  // Open Program.cs (or the first C# file) the first time.
  const first = useRef(true)
  useEffect(() => {
    if (!data || !first.current) return
    first.current = false
    const f = files.find((x) => baseName(x) === 'Program.cs') ?? files.find((x) => x === 'main.py') ?? files.find((x) => x.endsWith('.cs')) ?? files[0]
    if (f) openFile(f)
  }, [data]) // eslint-disable-line react-hooks/exhaustive-deps -- once, when the files arrive

  const closeTab = (p: string, force = false) => {
    if (!force && dirty(p) && !confirm(`Discard your changes to ${baseName(p)}?`)) return
    setTabs((t) => {
      const i = t.indexOf(p), next = t.filter((x) => x !== p)
      if (active === p) setActive(next[Math.min(i, next.length - 1)] ?? null)
      return next
    })
    setDocs((d) => { const n = { ...d }; delete n[p]; return n })
  }
  const saveOne = async (p: string) => {
    const d = docs[p]
    if (!d || d.saved === null || d.draft === d.saved) return true
    try { await api(`${base}/file`, { method: 'PUT', body: { path: p, text: d.draft } }); setDocs((x) => ({ ...x, [p]: { ...x[p], saved: d.draft } })); return true } catch (e) { toast((e as Error).message, 'err'); return false }
  }
  // After the agent changed files: the explorer, and the open files that have no unsaved edits.
  const refreshOpen = () => {
    reload()
    tabs.forEach((t) => {
      if (dirty(t)) return
      api<{ text?: string; binary?: boolean; size?: number }>(`${base}/file?path=${encodeURIComponent(t)}`)
        .then((r) => setDocs((d) => ({ ...d, [t]: r.binary ? { saved: '', draft: '', binary: r.size ?? 0 } : { saved: r.text ?? '', draft: r.text ?? '' } })))
        .catch(() => closeTab(t, true))
    })
  }
  const refreshRef = useRef(refreshOpen)
  useEffect(() => { refreshRef.current = refreshOpen })
  const saveAll = async () => { for (const p of tabs) if (!(await saveOne(p))) return false; return true }

  const run = async (action: 'build' | 'run' | 'test') => {
    if (running || !(await saveAll())) return
    setRunning(action)
    setPanel('output')
    try { setResult(await api<Result>(`${base}/run`, { body: { action, input, project: startup } })) } catch (e) { toast((e as Error).message, 'err') } finally { setRunning(null) }
  }
  // The app Start keeps running (a web API): polled while it runs.
  const poll = useCallback(() => api<AppState>(`${base}/app`).then(setAppState).catch(() => {}), [base])
  useEffect(() => { poll() }, [poll])
  useEffect(() => {
    if (!appState?.running) return
    const t = setInterval(poll, 1500)
    return () => clearInterval(t)
  }, [appState?.running, poll])
  const appRunning = !!appState?.running
  const startApp = async () => {
    if (running || !(await saveAll())) return
    setRunning('start')
    try {
      const r = await api<Result>(`${base}/start`, { body: { project: startup } })
      if (r.step === 'start' && r.exit === 0) setPanel('app')
      else { setResult(r); setPanel('output') }
      await poll()
    } catch (e) { toast((e as Error).message, 'err') } finally { setRunning(null) }
  }
  const stopApp = async () => {
    try { await api(`${base}/stop`, { method: 'POST' }); await poll() } catch (e) { toast((e as Error).message, 'err') }
  }
  const isHttp = !!active && extOf(active) === 'http' && doc?.saved != null
  const reqs = useMemo(() => (isHttp && doc ? parseHttp(doc.draft) : []), [isHttp, doc])
  const send = async (r: HttpReq) => {
    const label = `${r.method} ${r.url}`
    setSending(true)
    setPanel('response')
    try { setSent({ req: label, res: await api<Sent['res']>(`${base}/send`, { body: r }) }) } catch (e) { setSent({ req: label, err: (e as Error).message }) } finally { setSending(false) }
  }
  const keys = (e: React.KeyboardEvent) => {
    const mod = e.ctrlKey || e.metaKey
    if (mod && e.key === 's') { e.preventDefault(); if (active) saveOne(active) }
    else if (mod && e.key === 'Enter') { e.preventDefault(); run('run') }
    else if (mod && e.shiftKey && e.key.toLowerCase() === 'b') { e.preventDefault(); run('build') }
  }

  // Where New File / New Folder go: the selected folder, or the selected file's folder.
  const here = sel ? (sel.dir ? sel.path : dirOf(sel.path)) : ''
  const submit = async (value: string) => {
    const p = prompt!
    setPrompt(null)
    const path = value.replace(/^\/+|\/+$/g, '')
    try {
      if (p.kind === 'file') {
        const cls = baseName(path).replace(/\.cs$/, '')
        const ns = [name, ...dirOf(path).split('/').filter(Boolean)].join('.').replace(/[^A-Za-z0-9_.]/g, '_')
        const text = path.endsWith('.cs') && /^[A-Za-z_]\w*$/.test(cls) ? `namespace ${ns};\n\npublic class ${cls}\n{\n}\n` : ''
        await api(`${base}/file`, { method: 'PUT', body: { path, text } })
        reload()
        openFile(path)
      } else if (p.kind === 'folder') {
        await api(`${base}/folder`, { method: 'PUT', body: { path } })
        setExpanded((e) => new Set(e).add(path))
        setSel({ path, dir: true })
        reload()
      } else if (sel) {
        await api(`${base}/move`, { body: { from: sel.path, to: path } })
        const move = (x: string) => (under(x, sel.path) ? path + x.slice(sel.path.length) : x)
        setTabs((t) => t.map(move))
        setDocs((d) => Object.fromEntries(Object.entries(d).map(([k, v]) => [move(k), v])))
        setActive((a) => (a ? move(a) : a))
        setSel({ path, dir: sel.dir })
        reload()
      }
    } catch (e) { toast((e as Error).message, 'err') }
  }
  const remove = async () => {
    if (!sel || !confirm(sel.dir ? `Delete the folder ${sel.path} and everything in it?` : `Delete ${sel.path}?`)) return
    try {
      await api(`${base}/${sel.dir ? 'folder' : 'file'}?path=${encodeURIComponent(sel.path)}`, { method: 'DELETE' })
      tabs.filter((t) => under(t, sel.path)).forEach((t) => closeTab(t, true))
      setSel(null)
      reload()
    } catch (e) { toast((e as Error).message, 'err') }
  }
  const removeProject = async () => {
    if (!confirm(`Delete the project ${name} and all its files? This cannot be undone.`)) return
    try { await api(base, { method: 'DELETE' }); onDeleted() } catch (e) { toast((e as Error).message, 'err') }
  }
  const pickStartup = (v: string) => { setStartup(v); localStorage.setItem(`code-project:${name}`, v) }

  const [lang, langLabel] = langOf(active ?? '')
  const bar = 'flex shrink-0 items-center'
  const iconBtn = 'grid size-7 shrink-0 cursor-pointer place-items-center rounded text-[#c5c5c5] hover:bg-white/10 disabled:opacity-40 disabled:pointer-events-none'

  return (
    <div onKeyDown={keys} className="flex flex-col overflow-hidden rounded-xl border border-[#2b2b2b] bg-[#1e1e1e] text-[13px] text-[#cccccc] shadow-2xl" style={{ height: 'calc(100dvh - 10.5rem)', minHeight: '30rem' }}>
      {/* Title bar: project, what to run, actions */}
      <div className={cx(bar, 'h-10 gap-1 border-b border-[#2b2b2b] bg-[#181818] px-1.5')}>
        <button className={cx(iconBtn, 'md:hidden')} aria-label="Explorer" aria-expanded={explorer} onClick={() => setExplorer((x) => !x)}><Files className="size-4" /></button>
        <select aria-label="Project" value={name} onChange={(e) => onPick(e.target.value)} className="h-7 min-w-0 max-w-[40%] truncate rounded border border-[#3c3c3c] bg-[#3c3c3c] px-1.5 text-[13px] text-[#cccccc] sm:max-w-56">
          {projects.map((p) => <option key={p.name} value={p.name}>{p.name}</option>)}
        </select>
        <button className={iconBtn} aria-label="New project" title="New project" onClick={onNew}><Plus className="size-4" /></button>
        {runnables.length > 1 && (
          <select aria-label="Project to build and run" title="Project to build and run" value={startup} onChange={(e) => pickStartup(e.target.value)} className="hidden h-7 min-w-0 max-w-52 truncate rounded border border-[#3c3c3c] bg-[#3c3c3c] px-1.5 text-[13px] text-[#cccccc] sm:block">
            <option value="">{py ? 'Auto (main.py)' : 'Auto (solution / startup)'}</option>
            {runnables.map((p) => <option key={p} value={p}>{baseName(p)}</option>)}
          </select>
        )}
        <div className="ml-auto flex items-center gap-0.5">
          <button className={iconBtn} title={py ? 'Check syntax (Ctrl+Shift+B)' : 'Build (Ctrl+Shift+B)'} aria-label="Build" disabled={!!running} onClick={() => run('build')}>{running === 'build' ? <Spinner className="size-4" /> : <Hammer className="size-4" />}</button>
          <button className={iconBtn} title="Test" aria-label="Test" disabled={!!running} onClick={() => run('test')}>{running === 'test' ? <Spinner className="size-4" /> : <FlaskConical className="size-4" />}</button>
          {appRunning
            ? <button className={cx(iconBtn, 'text-[#f48771]')} title="Stop the app" aria-label="Stop the app" onClick={stopApp}><Square className="size-3.5 fill-current" /></button>
            : <button className={iconBtn} title="Start: keeps it running, for web APIs (requests in .http files reach it)" aria-label="Start the app" disabled={!!running} onClick={startApp}>{running === 'start' ? <Spinner className="size-4" /> : <Server className="size-4" />}</button>}
          <button className="flex h-7 cursor-pointer items-center gap-1 rounded bg-[#0e639c] px-2.5 text-[13px] text-white hover:bg-[#1177bb] disabled:opacity-50" title="Run (Ctrl+Enter)" disabled={!!running} onClick={() => run('run')}>
            {running === 'run' ? <Spinner className="size-3.5" /> : <Play className="size-3.5 fill-current" />}Run
          </button>
          <button className={cx(iconBtn, agentOpen && 'bg-white/10')} title="Agent: a model works on this project for you" aria-label="Agent" aria-pressed={agentOpen} onClick={toggleAgent}><Bot className="size-4" /></button>
          <button className={iconBtn} title="Delete project" aria-label="Delete project" onClick={removeProject}><Trash2 className="size-4" /></button>
        </div>
      </div>
      {runnables.length > 1 && (
        <select aria-label="Project to build and run" value={startup} onChange={(e) => pickStartup(e.target.value)} className="h-8 shrink-0 border-b border-[#2b2b2b] bg-[#181818] px-2 text-[13px] text-[#cccccc] sm:hidden">
          <option value="">{py ? 'Run: auto (main.py)' : 'Run: auto (solution / startup project)'}</option>
          {runnables.map((p) => <option key={p} value={p}>Run: {p}</option>)}
        </select>
      )}

      <div className="relative flex min-h-0 flex-1">
        {/* Explorer */}
        {explorer && <div className="absolute inset-0 z-10 bg-black/40 md:hidden" onClick={() => setExplorer(false)} />}
        <aside aria-label="Explorer" className={cx('z-20 w-64 shrink-0 flex-col border-r border-[#2b2b2b] bg-[#181818] md:static md:flex', explorer ? 'absolute inset-y-0 left-0 flex shadow-2xl' : 'hidden')}>
          <div className={cx(bar, 'h-9 pl-3 pr-1 text-[11px] font-semibold tracking-wide text-[#bbbbbb]')}>
            <span className="mr-auto truncate">EXPLORER</span>
            <button className={iconBtn} title={`New file${here ? ` in ${here}` : ''}`} aria-label="New file" onClick={() => setPrompt({ kind: 'file', initial: here ? here + '/' : '' })}><FilePlus2 className="size-4" /></button>
            <button className={iconBtn} title={`New folder${here ? ` in ${here}` : ''}`} aria-label="New folder" onClick={() => setPrompt({ kind: 'folder', initial: here ? here + '/' : '' })}><FolderPlus className="size-4" /></button>
            <button className={iconBtn} title="Rename or move" aria-label="Rename" disabled={!sel} onClick={() => sel && setPrompt({ kind: 'rename', initial: sel.path })}><Pencil className="size-3.5" /></button>
            <button className={iconBtn} title="Delete" aria-label="Delete" disabled={!sel} onClick={remove}><Trash2 className="size-3.5" /></button>
            <button className={iconBtn} title="Refresh" aria-label="Refresh" onClick={reload}><RefreshCw className="size-3.5" /></button>
            <button className={iconBtn} title="Collapse folders" aria-label="Collapse folders" onClick={() => setExpanded(new Set())}><ChevronsDownUp className="size-3.5" /></button>
          </div>
          <div className="min-h-0 flex-1 overflow-auto pb-4" role="tree" onClick={(e) => { if (e.target === e.currentTarget) setSel(null) }}>
            {!data ? <div className="p-3"><Spinner /></div> : <Tree nodes={nodes} depth={0} expanded={expanded} sel={sel?.path} active={active} dirty={dirty}
              onFolder={(n) => { setSel({ path: n.path, dir: true }); setExpanded((e) => { const x = new Set(e); if (x.has(n.path)) x.delete(n.path); else x.add(n.path); return x }) }}
              onFile={(n) => openFile(n.path)} />}
          </div>
        </aside>

        <main className="flex min-w-0 flex-1 flex-col">
          {/* Tabs */}
          <div role="tablist" className={cx(bar, 'h-9 overflow-x-auto bg-[#181818] [scrollbar-width:thin]')}>
            {tabs.map((t) => (
              <div key={t} role="tab" aria-selected={t === active} onClick={() => setActive(t)}
                className={cx('group flex h-full shrink-0 cursor-pointer items-center gap-1.5 border-r border-[#2b2b2b] pl-3 pr-1', t === active ? 'border-t border-t-[#0078d4] bg-[#1e1e1e] text-white' : 'bg-[#181818] text-[#969696] hover:bg-[#1f1f1f]')}>
                <FileIcon f={t} /><span className="max-w-40 truncate">{baseName(t)}</span>
                <button aria-label={`Close ${baseName(t)}`} onClick={(e) => { e.stopPropagation(); closeTab(t) }} className="grid size-5 cursor-pointer place-items-center rounded hover:bg-white/10">
                  {dirty(t) ? <span className="size-2 rounded-full bg-[#cccccc] group-hover:hidden" /> : null}
                  <X className={cx('size-3.5', dirty(t) && 'hidden group-hover:block', t !== active && !dirty(t) && 'opacity-0 group-hover:opacity-100 max-md:opacity-100')} />
                </button>
              </div>
            ))}
          </div>
          {/* Breadcrumb */}
          {active && <div className={cx(bar, 'h-6 gap-1 overflow-hidden whitespace-nowrap px-3 text-[12px] text-[#a9a9a9]')}>
            {active.split('/').map((part, i, all) => <span key={i} className="flex items-center gap-1">{i > 0 && <ChevronRight className="size-3" />}{i === all.length - 1 && <FileIcon f={active} />}{part}</span>)}
          </div>}

          {/* Requests of a .http file */}
          {isHttp && reqs.length > 0 && (
            <div className={cx(bar, 'gap-1 overflow-x-auto border-b border-[#2b2b2b] bg-[#181818] px-2 py-1 [scrollbar-width:thin]')}>
              {!appRunning && <span className="shrink-0 px-1 text-[12px] text-[#8b8b8b]">Start the app, then send:</span>}
              {reqs.map((r, i) => (
                <button key={i} disabled={sending} onClick={() => send(r)} title={`${r.method} ${r.url}`} className="flex h-7 shrink-0 cursor-pointer items-center gap-1.5 rounded bg-[#2d2d2d] px-2 font-mono text-[12px] text-[#cccccc] hover:bg-[#3c3c3c] disabled:opacity-50">
                  <Send className="size-3 text-[#3794ff]" /><span className="font-semibold text-[#4ec9b0]">{r.method}</span>{r.url.replace(/^https?:\/\/[^/]+/, '') || '/'}
                </button>
              ))}
            </div>
          )}
          {/* Editor */}
          <div className="min-h-0 flex-1">
            {!active ? <div className="grid h-full place-items-center p-6 text-center text-[#6e6e6e]"><div><Code2 className="mx-auto mb-3 size-12 opacity-40" />Open a file from the explorer.<div className="mt-2 text-xs">Ctrl+S save · Ctrl+Enter run · Ctrl+Shift+B build · Ctrl+F find · Ctrl+/ comment</div></div></div>
              : !doc || doc.saved === null ? <div className="grid h-full place-items-center"><Spinner /></div>
              : doc.binary !== undefined ? <div className="grid h-full place-items-center p-6 text-center text-[#8b8b8b]">{baseName(active)} is a binary file ({bytes(doc.binary)}): it can’t be shown in the editor.</div>
              : <Suspense fallback={<div className="grid h-full place-items-center"><Spinner /></div>}>
                <CodeEditor key={active} vscode lang={lang} value={doc.draft} label={`${active} in ${name}`}
                  onChange={(v) => setDocs((d) => ({ ...d, [active]: { ...d[active], draft: v } }))}
                  onView={(v) => { view.current = v }} onCursor={(line, col) => setCursor({ line, col })} />
              </Suspense>}
          </div>
          {touch && active && doc?.binary === undefined && <KeysBar view={view} />}

          {/* Panel */}
          <div className={cx('flex shrink-0 flex-col border-t border-[#2b2b2b] bg-[#181818]', panel ? 'h-[32%] min-h-36' : '')}>
            <div className={cx(bar, 'h-8 gap-4 px-3 text-[11px] tracking-wide')}>
              {(['output', 'input', 'app', 'response'] as const).map((p) => (
                <button key={p} onClick={() => setPanel(panel === p ? null : p)} className={cx('h-full shrink-0 cursor-pointer border-b uppercase', panel === p ? 'border-[#e7e7e7] text-[#e7e7e7]' : 'border-transparent text-[#969696] hover:text-[#cccccc]')}>
                  {p === 'output' ? 'Output' : p === 'input' ? `Input${input ? ' •' : ''}` : p === 'app' ? <>App{appRunning && <span className="ml-1 inline-block size-1.5 rounded-full bg-[#89d185] align-middle" />}</> : 'Response'}
                </button>
              ))}
              <button className={cx(iconBtn, 'ml-auto')} aria-label={panel ? 'Hide panel' : 'Show panel'} onClick={() => setPanel(panel ? null : 'output')}><ChevronDown className={cx('size-4 transition-transform', !panel && 'rotate-180')} /></button>
            </div>
            {panel === 'output' && <Output r={result} running={running} py={py} />}
            {panel === 'app' && <AppLog s={appState} />}
            {panel === 'response' && <Response s={sent} sending={sending} />}
            {panel === 'input' && <textarea aria-label="Program input" placeholder={py ? 'What input() reads, one line per call' : 'What Console.ReadLine reads, one line per call'} value={input} onChange={(e) => setInput(e.target.value)} className="min-h-0 flex-1 resize-none bg-[#1e1e1e] px-3 py-2 font-mono text-[13px] text-[#cccccc] outline-none" />}
          </div>
        </main>
        {agentOpen && <AgentPanel base={base} startup={startup} saveAll={saveAll} onChanged={() => refreshRef.current()} onClose={toggleAgent} />}
      </div>

      {/* Status bar */}
      <div className={cx(bar, 'h-6 gap-3 overflow-hidden whitespace-nowrap bg-[#007acc] px-2 text-[12px] text-white')}>
        <span className="flex items-center gap-1"><FolderOpen className="size-3.5" />{name}</span>
        {running && <span className="flex items-center gap-1"><Spinner className="size-3" />{running === 'build' ? (py ? 'Checking' : 'Building') : running === 'run' ? (py ? 'Running' : 'Building and running') : 'Testing'} on the M30…</span>}
        {appRunning && <button className="flex cursor-pointer items-center gap-1" onClick={() => setPanel('app')}><span className="size-2 rounded-full bg-[#89d185]" />app running</button>}
        {!running && result && <span>{result.exit === 0 && !result.timedOut ? '✓' : '✗'} {result.step} {(result.ms / 1000).toFixed(1)} s</span>}
        {active && doc?.binary === undefined && <span className="ml-auto flex gap-3"><span>Ln {cursor.line}, Col {cursor.col}</span><span className="max-sm:hidden">Spaces: 4</span><span className="max-sm:hidden">UTF-8</span><span>{langLabel}</span></span>}
      </div>

      <PromptModal open={!!prompt} title={prompt?.kind === 'file' ? 'New file' : prompt?.kind === 'folder' ? 'New folder' : 'Rename or move'} initial={prompt?.initial ?? ''}
        label={prompt?.kind === 'folder' ? 'Folder path, e.g. Models' : 'Path, e.g. Models/Order.cs'} onSubmit={submit} onClose={() => setPrompt(null)} />
    </div>
  )
}

function FileIcon({ f }: { f: string }) {
  const e = extOf(f)
  if (e === 'cs') return <span className="shrink-0 font-mono text-[9px] font-bold" style={{ color: ICON.cs }}>C#</span>
  return <FileText className="size-3.5 shrink-0" style={{ color: ICON[e] ?? '#8b8b8b' }} />
}

function Tree({ nodes, depth, expanded, sel, active, dirty, onFolder, onFile }: {
  nodes: Node[]; depth: number; expanded: Set<string>; sel?: string; active: string | null; dirty: (p: string) => boolean; onFolder: (n: Node) => void; onFile: (n: Node) => void
}) {
  return nodes.map((n) => {
    const open = n.dir && expanded.has(n.path)
    return (
      <div key={n.path} role="none">
        <button role="treeitem" aria-expanded={n.dir ? open : undefined} aria-selected={sel === n.path} onClick={() => (n.dir ? onFolder(n) : onFile(n))}
          className={cx('flex h-[26px] w-full cursor-pointer items-center gap-1.5 pr-2 text-left md:h-[22px]', sel === n.path ? 'bg-[#04395e] outline outline-1 -outline-offset-1 outline-[#0078d4]' : 'hover:bg-[#2a2d2e]', !n.dir && active === n.path && sel !== n.path && 'bg-[#37373d]')}
          style={{ paddingLeft: 8 + depth * 12 }}>
          {n.dir ? <>{open ? <ChevronDown className="size-4 shrink-0" /> : <ChevronRight className="size-4 shrink-0" />}<Folder className="size-3.5 shrink-0 text-[#dcb67a]" /></> : <><span className="w-4 shrink-0" /><FileIcon f={n.path} /></>}
          <span className="truncate">{n.name}</span>
          {!n.dir && dirty(n.path) && <span className="ml-auto size-2 shrink-0 rounded-full bg-[#cccccc]" />}
        </button>
        {open && <Tree nodes={n.kids} depth={depth + 1} expanded={expanded} sel={sel} active={active} dirty={dirty} onFolder={onFolder} onFile={onFile} />}
      </div>
    )
  })
}

// The phone's keyboard has no Tab and buries brackets: one tap each, without closing the keyboard.
function KeysBar({ view }: { view: React.RefObject<EditorView | null> }) {
  const put = (text: string, back = 0) => {
    const v = view.current
    if (!v) return
    const { from, to } = v.state.selection.main
    v.dispatch({ changes: { from, to, insert: text }, selection: { anchor: from + text.length - back }, scrollIntoView: true })
    v.focus()
  }
  const keys: [string, () => void][] = [
    ['⇥', () => put('    ')], ['{ }', () => put('{}', 1)], ['( )', () => put('()', 1)], ['[ ]', () => put('[]', 1)], ['" "', () => put('""', 1)],
    [';', () => put(';')], ['=>', () => put(' => ')], ['<', () => put('<')], ['>', () => put('>')], ['=', () => put('=')], ['!', () => put('!')],
    ['&', () => put('&')], ['|', () => put('|')], ['$', () => put('$')], ['_', () => put('_')],
    ['↶', () => { if (view.current) undo(view.current) }], ['↷', () => { if (view.current) redo(view.current) }],
  ]
  return (
    <div className="flex shrink-0 gap-1 overflow-x-auto border-t border-[#2b2b2b] bg-[#252526] px-1 py-1 [scrollbar-width:none]">
      {keys.map(([k, f]) => (
        <button key={k} onPointerDown={(e) => { e.preventDefault(); f() }} className="h-9 min-w-10 shrink-0 cursor-pointer rounded bg-[#3c3c3c] px-2 font-mono text-[14px] text-[#e0e0e0] active:bg-[#0e639c]">{k}</button>
      ))}
    </div>
  )
}

function Output({ r, running, py }: { r: Result | null; running: string | null; py: boolean }) {
  if (running === 'start') return <div className="flex-1 px-3 py-2 font-mono text-[13px] text-[#8b8b8b]">{py ? 'Checking and starting' : 'Building and starting'} the app: its output shows under App.</div>
  if (running) return <div className="flex-1 px-3 py-2 font-mono text-[13px] text-[#8b8b8b]">{running === 'run' ? (py ? 'Running' : 'Building and running') : running === 'build' ? (py ? 'Checking' : 'Building') : 'Testing'} on the phone: {py ? 'a second or two, longer after changing requirements.txt' : 'about 5–15 s, longer the first time or after adding a package'}…</div>
  if (!r) return <div className="flex-1 px-3 py-2 text-[13px] text-[#6e6e6e]">Build, Run or Test: the output shows here.</div>
  const ok = r.exit === 0 && !r.timedOut
  const what = { restore: py ? 'Installing packages' : 'Restoring packages', build: py ? 'Syntax check' : 'Build', run: 'Run', test: 'Tests', start: 'Start' }[r.step]
  const status = r.timedOut ? 'stopped after 5 minutes' : ok ? (r.step === 'run' ? 'finished' : 'succeeded') : `failed${r.exit > 0 ? ` (exit code ${r.exit})` : ''}`
  return (
    <div className="min-h-0 flex-1 overflow-auto px-3 py-2" aria-live="polite">
      <div className={cx('mb-1 text-[12px]', ok ? 'text-[#89d185]' : 'text-[#f48771]')}>{what} {status} · {(r.ms / 1000).toFixed(1)} s</div>
      <pre className="whitespace-pre-wrap break-words font-mono text-[13px] leading-relaxed text-[#cccccc]">
        {r.output.trim() || (ok ? '(no output)' : '')}{r.cut && '\n… cut here: more than 64 KB of output'}
      </pre>
    </div>
  )
}

function AppLog({ s }: { s: AppState | null }) {
  const end = useRef<HTMLDivElement>(null)
  useEffect(() => { end.current?.scrollIntoView({ block: 'end' }) }, [s?.log])
  if (s?.other) return <div className="flex-1 px-3 py-2 text-[13px] text-[#8b8b8b]">The app of {s.other} is running. Starting this one stops it.</div>
  if (!s || (!s.running && !s.log)) return <div className="flex-1 px-3 py-2 text-[13px] text-[#6e6e6e]">Start (the server icon) builds the project and keeps it running, for web APIs: its output shows here, and the requests in its .http files reach it. It runs on the phone with only its own localhost, and stops after an hour.</div>
  return (
    <div className="min-h-0 flex-1 overflow-auto px-3 py-2" aria-live="polite">
      <div className={cx('mb-1 text-[12px]', s.running ? 'text-[#89d185]' : 'text-[#f48771]')}>
        {s.running ? `Running since ${s.since ? new Date(s.since).toLocaleTimeString() : ''}` : `Stopped${s.exit > 0 ? ` (exit code ${s.exit})` : ''}`}
      </div>
      <pre className="whitespace-pre-wrap break-words font-mono text-[13px] leading-relaxed text-[#cccccc]">{s.cut && '… earlier output dropped\n'}{s.log}</pre>
      <div ref={end} />
    </div>
  )
}

function Response({ s, sending }: { s: Sent | null; sending: boolean }) {
  if (sending) return <div className="flex-1 px-3 py-2 font-mono text-[13px] text-[#8b8b8b]">Sending…</div>
  if (!s) return <div className="flex-1 px-3 py-2 text-[13px] text-[#6e6e6e]">Open a .http file and press one of its requests above the editor: the response shows here.</div>
  let body = s.res?.body ?? ''
  try { if (body) body = JSON.stringify(JSON.parse(body), null, 2) } catch { /* not JSON: as it came */ }
  return (
    <div className="min-h-0 flex-1 overflow-auto px-3 py-2" aria-live="polite">
      <div className="mb-1 truncate font-mono text-[12px] text-[#8b8b8b]">{s.req}</div>
      {s.err ? <div className="text-[13px] text-[#f48771]">{s.err}</div> : s.res && <>
        <div className={cx('mb-1 text-[12px]', s.res.status < 400 ? 'text-[#89d185]' : 'text-[#f48771]')}>{s.res.status} {s.res.statusText} · {s.res.ms} ms</div>
        <details className="mb-1 text-[12px] text-[#a9a9a9]"><summary className="cursor-pointer">Headers ({s.res.headers.length})</summary>
          <pre className="whitespace-pre-wrap break-words font-mono">{s.res.headers.map(([k, v]) => `${k}: ${v}`).sort().join('\n')}</pre>
        </details>
        <pre className="whitespace-pre-wrap break-words font-mono text-[13px] leading-relaxed text-[#cccccc]">{body || '(no body)'}{s.res.cut && '\n… cut here: more than 1 MB'}</pre>
      </>}
    </div>
  )
}

// The agent: a model works on the project with the page's own tools (files, build, run, test, the app, requests).
function AgentPanel({ base, startup, saveAll, onChanged, onClose }: { base: string; startup: string; saveAll: () => Promise<boolean>; onChanged: () => void; onClose: () => void }) {
  const { data: models, reload: reloadModels } = useApi<AgentModel[]>('/api/code-agents')
  const [model, setModel] = useState(() => localStorage.getItem('code-agent-model') ?? '')
  const [st, setSt] = useState<AgentState>({ steps: [] })
  const [prompt, setPrompt] = useState('')
  const poll = useCallback(() => api<AgentState>(`${base}/agent`).then(setSt).catch(() => {}), [base])
  useEffect(() => { poll() }, [poll])
  useEffect(() => {
    if (!st.running) return
    const t = setInterval(poll, 1500)
    return () => clearInterval(t)
  }, [st.running, poll])
  const edits = st.steps.filter((x) => x.kind === 'tool' && /^(write|edit|delete|move)_file/.test(x.tool ?? '')).length
  const changed = useRef(onChanged)
  useEffect(() => { changed.current = onChanged })
  useEffect(() => { if (edits) changed.current() }, [edits])
  const end = useRef<HTMLDivElement>(null)
  useEffect(() => { end.current?.scrollIntoView({ block: 'end' }) }, [st.steps.length, st.running])

  const chosen = models?.some((m) => m.id === model) ? model : (models?.find((m) => m.available)?.id ?? '')
  const pick = (id: string) => { setModel(id); localStorage.setItem('code-agent-model', id) }
  const label = (id?: string) => models?.find((m) => m.id === id)?.label ?? id
  const send = async () => {
    if (!prompt.trim() || !chosen || st.running || !(await saveAll())) return
    try {
      await api(`${base}/agent`, { body: { model: chosen, prompt, project: startup } })
      setPrompt('')
      await poll()
    } catch (e) { toast((e as Error).message, 'err') }
  }
  const stop = () => api(`${base}/agent/stop`, { method: 'POST' }).then(poll).catch((e) => toast((e as Error).message, 'err'))
  const clear = () => api(`${base}/agent`, { method: 'DELETE' }).then(poll).catch((e) => toast((e as Error).message, 'err'))
  const iconBtn = 'grid size-7 shrink-0 cursor-pointer place-items-center rounded text-[#c5c5c5] hover:bg-white/10 disabled:opacity-40 disabled:pointer-events-none'

  return (
    <aside aria-label="Agent" className="absolute inset-0 z-30 flex flex-col border-l border-[#2b2b2b] bg-[#181818] md:static md:w-96 md:shrink-0">
      <div className="flex h-9 shrink-0 items-center gap-1 px-2 text-[11px] font-semibold tracking-wide text-[#bbbbbb]">
        <Bot className="size-4" /><span className="mr-auto">AGENT</span>
        <button className={iconBtn} title="New conversation" aria-label="New conversation" disabled={st.running || !st.steps.length} onClick={clear}><Plus className="size-4" /></button>
        <button className={iconBtn} title="Close" aria-label="Close agent" onClick={onClose}><X className="size-4" /></button>
      </div>
      <div className="flex shrink-0 items-center gap-1 px-2 pb-2">
        <select aria-label="Model" value={chosen} onChange={(e) => pick(e.target.value)} disabled={st.running} className="h-7 min-w-0 flex-1 rounded border border-[#3c3c3c] bg-[#3c3c3c] px-1.5 text-[13px] text-[#cccccc]">
          {!models && <option>Loading models…</option>}
          {models?.map((m) => <option key={m.id} value={m.id} disabled={!m.available}>{m.label}{m.available ? '' : ` (${m.note ?? 'not available'})`}</option>)}
        </select>
        <button className={iconBtn} title="Check which models are available" aria-label="Refresh models" onClick={reloadModels}><RefreshCw className="size-3.5" /></button>
      </div>

      <div className="min-h-0 flex-1 space-y-2 overflow-auto px-2 pb-2 text-[13px]" aria-live="polite">
        {!st.steps.length && <div className="px-1 text-[#8b8b8b]">Tell the agent what to do, as you would in VS Code: "add a GET /todos/{'{'}id{'}'} endpoint and test it". It reads and edits the files, builds, runs and tests, and can start the app and send it requests, on its own, in the same sandbox as this page. Open files you haven't changed update as it works.</div>}
        {st.steps.map((x, i) => x.kind === 'you'
          ? <div key={i} className="ml-6 whitespace-pre-wrap break-words rounded-lg bg-[#264f78] px-2.5 py-1.5 text-[#e7e7e7]">{x.text}</div>
          : x.kind === 'text' ? <div key={i} className="whitespace-pre-wrap break-words px-1 leading-relaxed text-[#cccccc]">{x.text}</div>
          : x.kind === 'error' ? <div key={i} className="px-1 text-[#f48771]">{x.text}</div>
          : <details key={i} className="rounded bg-[#1f1f1f] px-2 py-1">
              <summary className={cx('flex cursor-pointer items-center gap-1.5 font-mono text-[12px]', x.failed ? 'text-[#f48771]' : 'text-[#9cdcfe]')}><Wrench className="size-3 shrink-0" /><span className="truncate">{x.tool}</span></summary>
              <pre className="mt-1 max-h-60 overflow-auto whitespace-pre-wrap break-words font-mono text-[12px] text-[#a9a9a9]">{x.output || '(nothing)'}</pre>
            </details>)}
        {st.running && <div className="flex items-center gap-2 px-1 text-[#8b8b8b]"><Spinner className="size-3.5" />{label(st.model)} is working…</div>}
        <div ref={end} />
      </div>

      <div className="shrink-0 border-t border-[#2b2b2b] p-2">
        {st.model && chosen && st.model !== chosen && st.steps.length > 0 && <div className="mb-1 text-[12px] text-[#8b8b8b]">Sending starts a new conversation with {label(chosen)}.</div>}
        <textarea aria-label="Task for the agent" rows={3} value={prompt} onChange={(e) => setPrompt(e.target.value)} placeholder={st.steps.length ? 'Follow up…' : 'What should it do?'}
          onKeyDown={(e) => { e.stopPropagation(); if ((e.ctrlKey || e.metaKey) && e.key === 'Enter') { e.preventDefault(); send() } }}
          className="w-full resize-none rounded border border-[#3c3c3c] bg-[#1e1e1e] px-2 py-1.5 text-[13px] text-[#cccccc] outline-none focus:border-[#0078d4]" />
        <div className="mt-1 flex items-center gap-2 text-[11px] text-[#6e6e6e]">
          <span className="mr-auto">{st.in || st.out ? `${st.in} tokens read · ${st.out} written` : 'Ctrl+Enter sends'}</span>
          {st.running
            ? <button onClick={stop} className="flex h-7 cursor-pointer items-center gap-1 rounded bg-[#5a1d1d] px-2.5 text-[13px] text-white hover:bg-[#7a2525]"><Square className="size-3 fill-current" />Stop</button>
            : <button onClick={send} disabled={!prompt.trim() || !chosen} className="flex h-7 cursor-pointer items-center gap-1 rounded bg-[#0e639c] px-2.5 text-[13px] text-white hover:bg-[#1177bb] disabled:opacity-50"><Send className="size-3" />Send</button>}
        </div>
      </div>
    </aside>
  )
}
