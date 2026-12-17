import { Code2, FilePlus2, FileText, FlaskConical, Hammer, Play, Plus, Save, SquareTerminal, Trash2 } from 'lucide-react'
import { lazy, Suspense, useEffect, useState } from 'react'
import { Navigate } from 'react-router-dom'
import { useUser } from '../App'
import { Button, Card, cx, Empty, IconButton, Input, PageHeader, PromptModal, Spinner, toast } from '../components/ui'
import { api, useApi } from '../lib/api'

const CodeEditor = lazy(() => import('../components/CodeEditor'))

type Project = { name: string; updated: string }
type Result = { step: 'restore' | 'build' | 'run' | 'test'; output: string; exit: number; timedOut: boolean; cut: boolean; ms: number }

const langOf = (file: string) => (file.endsWith('.cs') ? 'csharp' : file.endsWith('.ts') ? 'typescript' : file.endsWith('.js') ? 'javascript' : file.endsWith('.sql') ? 'sql' : 'text')

export default function Code() {
  const { user } = useUser()
  const { data: projects, reload } = useApi<Project[]>(user.admin ? '/api/code' : null)
  const [open, setOpen] = useState<string | null>(null)
  if (!user.admin) return <Navigate to="/" replace />
  const current = open ?? projects?.[0]?.name ?? null
  return (
    <div>
      <PageHeader title="Code" subtitle="Small .NET projects, written here and built, run and tested on this phone. They run sandboxed: no internet, no access to your files or this app's data, and stopped after 5 minutes." />
      <div className="grid gap-4 lg:grid-cols-[16rem_1fr]">
        <Projects projects={projects} current={current} onOpen={setOpen} reload={reload} />
        {current ? <Workspace key={current} name={current} onDeleted={() => { setOpen(null); reload() }} />
          : projects && <Card className="p-6"><Empty icon={<Code2 className="size-8" />} title="No projects yet">Make one on the left: a console app to try things, a class library, or xUnit tests.</Empty></Card>}
      </div>
    </div>
  )
}

function Projects({ projects, current, onOpen, reload }: { projects?: Project[]; current: string | null; onOpen: (n: string) => void; reload: () => void }) {
  const [name, setName] = useState('')
  const [template, setTemplate] = useState('console')
  const [busy, setBusy] = useState(false)
  const create = async (e: React.FormEvent) => {
    e.preventDefault()
    setBusy(true)
    try { await api('/api/code', { body: { name, template } }); setName(''); reload(); onOpen(name) } catch (err) { toast((err as Error).message, 'err') } finally { setBusy(false) }
  }
  return (
    <Card className="h-fit p-4">
      <h2 className="mb-2 text-sm font-semibold">Projects</h2>
      {!projects ? <Spinner /> : (
        <ul className="mb-4 space-y-1">
          {projects.map((p) => (
            <li key={p.name}>
              <button onClick={() => onOpen(p.name)} aria-current={p.name === current} className={cx('w-full cursor-pointer truncate rounded-xl px-3 py-2 text-left text-sm', p.name === current ? 'bg-violet-500/20 text-violet-100' : 'text-zinc-300 hover:bg-white/[0.06]')}>{p.name}</button>
            </li>
          ))}
        </ul>
      )}
      <form onSubmit={create} className="space-y-2 border-t border-white/10 pt-3">
        <Input aria-label="New project name" placeholder="New project name" value={name} onChange={(e) => setName(e.target.value)} pattern="[A-Za-z][A-Za-z0-9_]{0,39}" title="Letters, digits and _, starting with a letter" required />
        <select aria-label="Template" value={template} onChange={(e) => setTemplate(e.target.value)} className="h-10 w-full rounded-2xl border border-white/10 bg-zinc-900 px-3 text-sm text-zinc-100">
          <option value="console">Console app</option>
          <option value="classlib">Class library</option>
          <option value="xunit">xUnit tests</option>
        </select>
        <Button type="submit" className="w-full" icon={<Plus className="size-4" />} loading={busy}>{busy ? 'Creating… (~10 s)' : 'Create'}</Button>
      </form>
    </Card>
  )
}

function Workspace({ name, onDeleted }: { name: string; onDeleted: () => void }) {
  const base = `/api/code/${name}`
  const { data, reload } = useApi<{ files: string[] }>(`${base}/files`)
  const files = data?.files
  const [file, setFile] = useState<string | null>(null)
  const [text, setText] = useState<string | null>(null) // as saved
  const [draft, setDraft] = useState('')
  const [adding, setAdding] = useState(false)
  const [input, setInput] = useState('')
  const [running, setRunning] = useState<string | null>(null)
  const [result, setResult] = useState<Result | null>(null)
  const dirty = text !== null && draft !== text
  const shown = file ?? files?.find((f) => f === 'Program.cs') ?? files?.find((f) => f.endsWith('.cs')) ?? files?.[0] ?? null

  useEffect(() => {
    if (!shown) return
    let live = true
    setText(null)
    api<{ text: string }>(`${base}/file?path=${encodeURIComponent(shown)}`).then((r) => { if (live) { setText(r.text); setDraft(r.text) } }).catch((e) => toast((e as Error).message, 'err'))
    return () => { live = false }
  }, [base, shown])

  const save = async () => {
    if (!shown || !dirty) return true
    try { await api(`${base}/file`, { method: 'PUT', body: { path: shown, text: draft } }); setText(draft); return true } catch (e) { toast((e as Error).message, 'err'); return false }
  }
  const pick = async (f: string) => { if (await save()) setFile(f) }
  const add = async (path: string) => {
    setAdding(false)
    const cls = path.split('/').pop()!.replace(/\.cs$/, '')
    const starter = path.endsWith('.cs') ? `namespace ${name};\n\npublic class ${cls}\n{\n}\n` : ''
    try { await save(); await api(`${base}/file`, { method: 'PUT', body: { path, text: starter } }); reload(); setFile(path) } catch (e) { toast((e as Error).message, 'err') }
  }
  const remove = async () => {
    if (!shown || !confirm(`Delete ${shown}?`)) return
    try { await api(`${base}/file?path=${encodeURIComponent(shown)}`, { method: 'DELETE' }); setFile(null); reload() } catch (e) { toast((e as Error).message, 'err') }
  }
  const removeProject = async () => {
    if (!confirm(`Delete the project ${name} and all its files? This cannot be undone.`)) return
    try { await api(base, { method: 'DELETE' }); onDeleted() } catch (e) { toast((e as Error).message, 'err') }
  }
  const run = async (action: 'build' | 'run' | 'test') => {
    if (running || !(await save())) return
    setRunning(action)
    try { setResult(await api<Result>(`${base}/run`, { body: { action, input } })) } catch (e) { toast((e as Error).message, 'err') } finally { setRunning(null) }
  }
  const keys = (e: React.KeyboardEvent) => {
    if ((e.ctrlKey || e.metaKey) && e.key === 's') { e.preventDefault(); save() }
    if ((e.ctrlKey || e.metaKey) && e.key === 'Enter') { e.preventDefault(); run('run') }
  }

  return (
    <Card className="min-w-0 p-4 sm:p-5">
      <div className="mb-3 flex flex-wrap items-center gap-2">
        <h2 className="mr-auto text-lg font-semibold">{name}</h2>
        <Button icon={<Hammer className="size-4" />} loading={running === 'build'} disabled={!!running} onClick={() => run('build')}>Build</Button>
        <Button variant="primary" icon={<Play className="size-4" />} loading={running === 'run'} disabled={!!running} onClick={() => run('run')} title="Ctrl+Enter">{running === 'run' ? 'Running…' : 'Run'}</Button>
        <Button icon={<FlaskConical className="size-4" />} loading={running === 'test'} disabled={!!running} onClick={() => run('test')}>Test</Button>
        <IconButton label="Delete project" onClick={removeProject}><Trash2 className="size-4" /></IconButton>
      </div>
      <div className="grid gap-3 md:grid-cols-[13rem_1fr]">
        <nav aria-label="Files" className="space-y-0.5">
          {files?.map((f) => (
            <button key={f} onClick={() => pick(f)} aria-current={f === shown} className={cx('flex w-full cursor-pointer items-center gap-2 truncate rounded-lg px-2 py-1.5 text-left font-mono text-xs', f === shown ? 'bg-white/10 text-zinc-100' : 'text-zinc-400 hover:bg-white/[0.05]')}>
              <FileText className="size-3.5 shrink-0" /><span className="truncate">{f}</span>
            </button>
          ))}
          <button onClick={() => setAdding(true)} className="flex w-full cursor-pointer items-center gap-2 rounded-lg px-2 py-1.5 text-xs text-violet-300 hover:bg-white/[0.05]"><FilePlus2 className="size-3.5" />New file</button>
        </nav>
        <div className="min-w-0 space-y-2" onKeyDown={keys}>
          {shown && <div className="flex items-center gap-2 text-xs text-zinc-500">
            <span className="mr-auto font-mono">{shown}{dirty && ' •'}</span>
            <Button className="h-8 px-3" icon={<Save className="size-3.5" />} disabled={!dirty} onClick={save} title="Ctrl+S">Save</Button>
            <Button className="h-8 px-3" variant="danger" icon={<Trash2 className="size-3.5" />} onClick={remove}>Delete file</Button>
          </div>}
          {text === null ? <div className="grid h-96 place-items-center"><Spinner /></div> : (
            <Suspense fallback={<div className="grid h-96 place-items-center"><Spinner /></div>}>
              <CodeEditor key={shown} tall lang={langOf(shown ?? '')} value={text} onChange={setDraft} label={`${shown} in ${name}`} />
            </Suspense>
          )}
          <details className="text-sm">
            <summary className="cursor-pointer text-xs text-zinc-500">Program input (what Console.ReadLine reads){input && ': set'}</summary>
            <textarea aria-label="Program input" value={input} onChange={(e) => setInput(e.target.value)} rows={3} className="mt-2 w-full rounded-2xl border border-white/10 bg-black/30 p-3 font-mono text-xs text-zinc-100" />
          </details>
          {running && <p className="text-xs text-zinc-500">{running === 'build' ? 'Building' : running === 'run' ? 'Building and running' : 'Building and testing'} on the phone: about 5–15 s, longer the first time or after adding a package.</p>}
          {result && <Output r={result} />}
        </div>
      </div>
      <PromptModal open={adding} title="New file" label="Path, e.g. Models/Order.cs" onSubmit={add} onClose={() => setAdding(false)} />
    </Card>
  )
}

function Output({ r }: { r: Result }) {
  const ok = r.exit === 0 && !r.timedOut
  const what = { restore: 'Restoring packages', build: 'Build', run: 'Run', test: 'Tests' }[r.step]
  const status = r.timedOut ? 'stopped after 5 minutes' : ok ? (r.step === 'run' ? 'finished' : 'succeeded') : `failed (exit code ${r.exit})`
  return (
    <div className="rounded-xl border border-white/10 bg-black/40 p-3" aria-live="polite">
      <div className={cx('mb-1 flex items-center gap-1.5 text-xs', ok ? 'text-zinc-500' : 'text-rose-300')}>
        <SquareTerminal className="size-3.5" />{what} {status} · {(r.ms / 1000).toFixed(1)} s
      </div>
      <pre className="max-h-96 overflow-auto whitespace-pre-wrap break-words font-mono text-xs leading-relaxed text-zinc-200">
        {r.output.trim() || (ok ? '(no output)' : '')}{r.cut && '\n… cut here: more than 64 KB of output'}
      </pre>
    </div>
  )
}
