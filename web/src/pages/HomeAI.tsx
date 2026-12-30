import { Bot, Check, FileText, MessagesSquare, Paperclip, Plus, Send, Square, Trash2, X } from 'lucide-react'
import { useEffect, useLayoutEffect, useRef, useState, type Dispatch, type SetStateAction } from 'react'
import { Navigate } from 'react-router-dom'
import { useUser } from '../App'
import { Button, Card, cx, Empty, IconButton, Md, Modal, PageHeader, Progress, Spinner, toast, US1Badge } from '../components/ui'
import { api, shrink, useApi, useUS1 } from '../lib/api'

// Chat with the LLM on the owner's PC. The server relays /api/localai/* to llama-server over the home Wi-Fi;
// chats are kept on the M30, so every device sees them. Attached files are read here: text and PDFs become text in the message,
// images are sent as pictures (only when the PC's model has its vision add-on).
type Attach = { name: string; text?: string; url?: string } // text: file contents; url: image as a data: URL
// A 'summary' message stands in for the n older messages that compaction replaced; it is always first.
type Msg = { role: 'user' | 'assistant' | 'summary'; content: string; by?: 'pc' | 'mini'; attach?: Attach[]; think?: string; thinkS?: number; stats?: string; error?: string; n?: number }
type Chat = { id: string; title: string; at?: string; msgs?: Msg[] } // msgs: undefined until the chat is opened
type ChatMeta = { id: string; title: string; at: string }
// What the model is doing right now, shown under the reply as it happens.
type Step = { k: 'compact' | 'connect' | 'read' | 'think' | 'write' | 'done'; t0: number; t1?: number }
type Live = { pct?: number; read?: number; words?: number; wrote?: number; tps?: number }
type Prog = { steps: Step[]; live: Live }

// A reply keeps streaming when you open another page: the request lives on in this module, not in the page. While the
// page is closed the reply is collected here and saved to the M30 when it ends (with a banner, see Notifier); when the
// page opens again it picks the running reply up where it is. `H` holds the open page's setters, empty while it is closed.
type Run = { id: string; title: string; at?: string; msgs: Msg[]; prog: Prog | null; ac: AbortController; target: 'pc' | 'mini' }
let run: Run | null = null
const H: { setChats?: Dispatch<SetStateAction<Chat[]>>; setBusy?: (b: boolean) => void; setProg?: (p: Prog | null) => void } = {}
// True when the end of the text is the same line over and over: a model stuck in a loop never finishes by itself.
const looping = (s: string) => { const l = s.slice(-1500).split('\n').map((x) => x.trim()).filter(Boolean); return l.length >= 8 && new Set(l.slice(-8)).size === 1 }
const secs = (s?: Step) => (s ? Math.max(1, Math.round(((s.t1 ?? Date.now()) - s.t0) / 1000)) : undefined)
// One line kept under the answer, e.g. "Read 1,433 tokens in 14s · thought for 23s · wrote 350 tokens at 9.1 tokens/s · 52s in all".
function summary(steps: Step[], live: Live) {
  const by = (k: Step['k']) => steps.find((s) => s.k === k)
  const parts = [
    by('compact') && `compacted older messages in ${secs(by('compact'))}s`,
    by('read') && `read ${live.read ? `${live.read.toLocaleString()} tokens` : 'your message'} in ${secs(by('read'))}s`,
    by('think') && `thought for ${secs(by('think'))}s`,
    live.wrote && `wrote ${live.wrote.toLocaleString()} tokens at ${live.tps?.toFixed(1)} tokens/s`,
    steps.length && `${Math.max(1, Math.round((Date.now() - steps[0].t0) / 1000))}s in all`,
  ].filter(Boolean).join(' · ')
  return parts && parts[0].toUpperCase() + parts.slice(1)
}

const KEY = 'homeai.chats'
const load = (): Chat[] => { try { return JSON.parse(localStorage.getItem(KEY) || '[]') } catch { return [] } }
const CHARS_PER_TOKEN = 3.5 // rough average for English text and code
const IMG_TOKENS = 700 // about what one 768 px image costs
const REPLY_ROOM = 1500 // tokens kept free for the answer
// The Mini reads its prompt at ~12 tokens/s, so 2,000 tokens of history is three minutes of silence before the first word,
// and it can't be cancelled meanwhile. It is sent only the newest messages that fit this; the page keeps the whole chat.
const MINI_PROMPT = 1200
const recent = (msgs: Msg[], budget: number) => {
  const out: Msg[] = []
  let n = 0
  for (const m of [...msgs].reverse()) {
    n += tokens(m)
    if (out.length && n > budget) break
    out.unshift(m)
  }
  return out
}
const KEEP = 2 // compaction keeps the last question and answer word for word
const COMPACT_PROMPT = 'Summarize our conversation so far for your own memory: key facts, decisions, names, numbers, what each attached file or image contained, and any open questions. At most 250 words. Reply with the summary only.'
const IMG_PX = 768 // smaller than Claude's 1568: the PC reads image tokens slowly
const ACCEPT = '.txt,.md,.csv,.tsv,.json,.log,.xml,.html,.css,.js,.ts,.tsx,.jsx,.py,.go,.java,.kt,.c,.h,.cpp,.cs,.rs,.sh,.ps1,.sql,.yaml,.yml,.ini,.toml,.pdf,text/*,application/pdf'
// Phones have no Shift+Enter: there Enter adds a line and the Send button sends, as on Claude's page.
const TOUCH = typeof matchMedia !== 'undefined' && matchMedia('(pointer: coarse)').matches

async function pdfText(f: File) {
  const pdfjs = await import('pdfjs-dist') // loaded only when a PDF is attached (it's large)
  pdfjs.GlobalWorkerOptions.workerSrc = (await import('pdfjs-dist/build/pdf.worker.min.mjs?url')).default
  const doc = await pdfjs.getDocument({ data: await f.arrayBuffer() }).promise
  const pages: string[] = []
  for (let i = 1; i <= doc.numPages; i++) {
    const items = (await (await doc.getPage(i)).getTextContent()).items
    pages.push(items.map((it) => ('str' in it ? it.str + (it.hasEOL ? '\n' : '') : '')).join(''))
  }
  const text = pages.join('\n\n').trim()
  if (!text) throw new Error(`${f.name} has no text to read (a scanned PDF?)`)
  return text
}

async function readFile(f: File, vision: boolean): Promise<Attach> {
  if (f.type.startsWith('image/')) {
    if (!vision) throw new Error(`${f.name}: this model can't read images yet`)
    return { name: f.name, url: (await shrink(f, IMG_PX)).url }
  }
  if (f.type === 'application/pdf' || /\.pdf$/i.test(f.name)) return { name: f.name, text: await pdfText(f) }
  if (f.size > 4_000_000) throw new Error(`${f.name} is too big to read`)
  const text = await f.text()
  if (text.includes('\u0000')) throw new Error(`${f.name} isn't a text file`)
  return { name: f.name, text }
}

// Estimated tokens a message takes in the model's memory (its thinking isn't sent back, so it doesn't count).
const tokens = (m: Msg) => Math.ceil((m.content.length + (m.attach ?? []).reduce((n, a) => n + (a.text?.length ?? 0) + 40, 0)) / CHARS_PER_TOKEN)
  + (m.attach ?? []).filter((a) => a.url).length * IMG_TOKENS + 8

async function ask(srv: string, body: object, signal: AbortSignal, accept = 'application/json') { // for a stream the server sends signs of life
  // Mini is a 2B model at ~3 tokens/s: left to think it can spend its whole answer (an hour) on thinking and write
  // nothing, so thinking is off and the answer is capped.
  // Sampling was measured on the phone (2026-12-29): calm, with DRY against loops. Strong repetition penalties made it
  // avoid right words. Keep in step with Endpoint.Ask in localai.go.
  if (srv.endsWith('/mini')) body = { max_tokens: 2000, temperature: 0.3, top_p: 0.8, top_k: 20, presence_penalty: 0.3, dry_multiplier: 0.5, ...body, chat_template_kwargs: { enable_thinking: false } }
  const res = await fetch(`${srv}/v1/chat/completions`, { method: 'POST', credentials: 'same-origin', signal, headers: { 'Content-Type': 'application/json', Accept: accept }, body: JSON.stringify(body) })
  if (res.status === 401) window.dispatchEvent(new Event('m30:unauthorized'))
  if (!res.ok || !res.body) throw new Error(await res.json().then((j) => j.error?.message ?? j.error).catch(() => res.statusText))
  return res
}

// Replaces all but the last KEEP messages with a summary the model writes. The older messages are the same
// prefix the PC already has cached from the last answer, so only the short instruction is new work for it.
async function compact(srv: string, msgs: Msg[], signal: AbortSignal): Promise<Msg[]> {
  if (msgs.length <= KEEP) return msgs
  const old = msgs.slice(0, -KEEP)
  const j = await (await ask(srv, { max_tokens: 500, messages: [...old.map(wire), { role: 'user', content: COMPACT_PROMPT }] }, signal)).json()
  const summary = (j.choices?.[0]?.message?.content ?? '').trim()
  if (!summary) throw new Error('The model returned an empty summary')
  return [{ role: 'summary', content: summary, n: old.reduce((k, m) => k + (m.role === 'summary' ? m.n ?? 0 : 1), 0) }, ...msgs.slice(-KEEP)]
}

// What the model gets for one message: file texts first, then what was typed; images as picture parts.
function wire(m: Msg) {
  if (m.role === 'summary') return { role: 'system', content: `Summary of the earlier part of this conversation (older messages were compacted):\n${m.content}` }
  const docs = (m.attach ?? []).filter((a) => a.text !== undefined).map((a) => `File: ${a.name}\n\`\`\`\n${a.text}\n\`\`\``)
  const text = [...docs, m.content].filter(Boolean).join('\n\n')
  const imgs = (m.attach ?? []).filter((a) => a.url)
  return { role: m.role, content: imgs.length ? [{ type: 'text', text }, ...imgs.map((a) => ({ type: 'image_url', image_url: { url: a.url } }))] : text }
}

export default function HomeAI() {
  const { user } = useUser()
  const [chats, setChats] = useState<Chat[]>([])
  const [cur, setCur] = useState<string | null>(null)
  const [q, setQ] = useState('')
  const [busy, setBusy] = useState(false)
  // Which model answers: US-1 on the PC, or US-1 Mini on this phone (small and weaker, but always on).
  const [target, setTarget] = useState<'pc' | 'mini'>(() => (localStorage.getItem('homeai.target') === 'mini' ? 'mini' : 'pc'))
  const srv = target === 'mini' ? '/api/localai/mini' : '/api/localai'
  const health = useUS1(user.admin, srv)
  const mini = useUS1(user.admin, '/api/localai/mini')
  const [model, setModel] = useState('')
  const [vision, setVision] = useState(false)
  const [ctx, setCtx] = useState(8192) // the model's memory in tokens, from the PC's settings
  const [phase, setPhase] = useState<'waiting' | 'compacting'>('waiting')
  const [prog, setProg] = useState<Prog | null>(null)
  const [, setNow] = useState(0) // re-renders the step timers
  const [files, setFiles] = useState<Attach[]>([])
  const [reading, setReading] = useState(false)
  const stop = useRef<AbortController | null>(null)
  const end = useRef<HTMLDivElement>(null)
  const box = useRef<HTMLTextAreaElement>(null)
  const [picking, setPicking] = useState(false) // the chat list, opened on phones
  useEffect(() => { // this page is open: send it the running reply's updates, and pick up one started before it was closed
    H.setChats = setChats; H.setBusy = setBusy; H.setProg = setProg
    if (run) {
      const r = run
      dirty.current.add(r.id)
      setChats((cs) => [{ id: r.id, title: r.title, at: r.at, msgs: r.msgs }, ...cs.filter((c) => c.id !== r.id)])
      setCur(r.id); setTarget(r.target); setBusy(true); setProg(r.prog); stop.current = r.ac
    }
    return () => { H.setChats = H.setBusy = H.setProg = undefined }
  }, []) // eslint-disable-line react-hooks/exhaustive-deps
  const { data: info } = useApi<{ pc: string }>(user.admin ? '/api/localai/info' : null)
  // What Improve taught each model for chatting (Claude reviews its chat answers). Mini has its own, it is a different model.
  const { data: imp } = useApi<{ guide?: Record<string, string>; models?: { id: string; guide?: Record<string, string> }[] }>(user.admin ? '/api/localai/improve' : null)
  const MINI_BASE = 'You are a helpful assistant running on a phone. Answer directly and briefly, without repeating yourself. Use short paragraphs and code blocks. If the user says they are an experienced developer, skip the basics. For anything with numbers, dates or logic, first work it out in short steps, then give the result on the last line. If you are not sure of a fact, say so instead of guessing. Follow the asked format exactly.'
  const learned = (t: string) => { const g = (t === 'pc' ? imp?.guide : imp?.models?.find((m) => m.id === 'mini')?.guide)?.chat?.trim(); const base = t === 'mini' ? [{ role: 'system', content: MINI_BASE }] : []; return g ? [...base, { role: 'system', content: `Extra instructions learned for you (follow them):\n${g}` }] : base }
  const chat = chats.find((c) => c.id === cur)

  // Chats live on the M30, so every device sees the same ones. The list (titles and when each changed) is
  // refreshed on load, when the page comes back into view and every 30 s; a chat's messages load when it's opened,
  // and again when another device changed it. Changes made here are saved once a reply is finished.
  const dirty = useRef(new Set<string>()) // chats changed here and not saved yet
  const busyRef = useRef(false)
  busyRef.current = busy
  const first = useRef(true)
  useEffect(() => {
    if (!user.admin) return
    const sync = async () => {
      let list: ChatMeta[]
      try { list = await api<ChatMeta[]>('/api/localai/chats') } catch { return }
      if (first.current) { // once: move the chats this browser kept before syncing up to the M30
        first.current = false
        const old = load().filter((c) => c.msgs?.length && !list.some((m) => m.id === c.id))
        const left: Chat[] = []
        for (const c of old) {
          try { list.push(await api<ChatMeta>(`/api/localai/chats/${c.id}`, { method: 'PUT', body: { id: c.id, title: c.title, msgs: c.msgs } })) } catch { left.push(c) }
        }
        if (left.length) { localStorage.setItem(KEY, JSON.stringify(left)); toast(`${left.length} old chat(s) couldn't be moved to the M30 and stay in this browser only`, 'err') } else localStorage.removeItem(KEY)
        list.sort((a, b) => b.at.localeCompare(a.at))
        setCur((c) => c ?? list[0]?.id ?? null)
      }
      setChats((cs) => {
        const keep = (c: Chat) => dirty.current.has(c.id) || run?.id === c.id || (busyRef.current && c.id === cur)
        const next: Chat[] = cs.filter((c) => keep(c) && !list.some((m) => m.id === c.id)) // new here, not saved yet
        for (const m of list) {
          const old = cs.find((c) => c.id === m.id)
          next.push(old && (old.at === m.at || keep(old)) ? old : { ...m, msgs: undefined })
        }
        return next
      })
    }
    sync()
    const t = setInterval(sync, 30000)
    const back = () => { if (document.visibilityState === 'visible') sync() }
    document.addEventListener('visibilitychange', back)
    return () => { clearInterval(t); document.removeEventListener('visibilitychange', back) }
  }, [user.admin, cur])
  useEffect(() => { // open a chat: load its messages
    if (!cur || !chat || chat.msgs) return
    api<Chat>(`/api/localai/chats/${cur}`)
      .then((full) => setChats((cs) => cs.map((c) => (c.id === cur ? { ...c, msgs: full.msgs, title: full.title } : c))))
      .catch((e) => { toast((e as Error).message, 'err'); setChats((cs) => cs.filter((c) => c.id !== cur)); setCur(null) })
  }, [cur, chat])
  useEffect(() => { // save what changed here, once no reply is streaming
    if (busy || run || !dirty.current.size) return
    const ids = [...dirty.current]
    dirty.current.clear()
    for (const id of ids) {
      const c = chats.find((x) => x.id === id)
      if (!c?.msgs) { dirty.current.add(id); continue } // not loaded (yet): save it later, never drop it
      save(c).catch((e) => { dirty.current.add(id); toast(`Couldn't save the chat: ${(e as Error).message}`, 'err') })
    }
  }, [busy, chats])
  const save = async (c: Chat) => {
    const m = await api<ChatMeta>(`/api/localai/chats/${c.id}`, { method: 'PUT', body: { id: c.id, title: c.title, msgs: c.msgs } })
    setChats((cs) => cs.map((x) => (x.id === c.id ? { ...x, at: m.at } : x)))
  }
  // The message box grows with its text up to about 10 lines, then scrolls (CSS field-sizing isn't in every browser).
  useLayoutEffect(() => {
    const t = box.current
    if (!t) return
    t.style.height = 'auto'
    t.style.height = `${Math.min(t.scrollHeight + 2, 240)}px`
  }, [q])
  useEffect(() => {
    if (!busy) return
    const t = setInterval(() => setNow(Date.now()), 500)
    return () => clearInterval(t)
  }, [busy])
  useEffect(() => { end.current?.scrollIntoView({ block: 'end' }) }, [chat?.msgs])
  useEffect(() => { localStorage.setItem('homeai.target', target) }, [target])
  // Mini switched off in Settings (or not installed): fall back to the PC rather than a dead picker.
  useEffect(() => { if (target === 'mini' && (mini === 'none' || mini === 'disabled') && !busy) setTarget('pc') }, [target, mini, busy])
  useEffect(() => { // what's loaded: model file, vision add-on, memory size
    if (health !== 'ok') return
    api<{ data: { id: string }[] }>(`${srv}/v1/models`).then((m) => setModel((m.data[0]?.id ?? '').split(/[\\/]/).pop()!.replace(/\.gguf$/, '').replace(/-\d+-of-\d+$/, ''))).catch(() => {})
    api<{ modalities?: { vision?: boolean }; default_generation_settings?: { n_ctx?: number } }>(`${srv}/props`).then((p) => {
      setVision(!!p.modalities?.vision)
      if (p.default_generation_settings?.n_ctx) setCtx(p.default_generation_settings.n_ctx)
    }).catch(() => {})
  }, [health, srv])

  if (!user.admin) return <Navigate to="/" replace />

  const patch = (id: string, f: (m: Msg) => Msg) => {
    dirty.current.add(id)
    if (run?.id === id) run.msgs = run.msgs.map((m, i) => (i === run!.msgs.length - 1 ? f(m) : m))
    const msgs = run?.id === id ? run.msgs : undefined
    H.setChats?.((cs) => cs.map((c) => (c.id === id && c.msgs ? { ...c, msgs: msgs ?? c.msgs.map((m, i) => (i === c.msgs!.length - 1 ? f(m) : m)) } : c)))
  }
  const remove = (id: string) => {
    dirty.current.delete(id)
    api(`/api/localai/chats/${id}`, { method: 'DELETE' }).catch((e) => toast(`Couldn't delete it: ${(e as Error).message}`, 'err'))
    const rest = chats.filter((c) => c.id !== id); setChats(rest); if (cur === id) setCur(rest[0]?.id ?? null)
  }

  const add = async (list: FileList | File[]) => {
    setReading(true)
    const got: Attach[] = []
    // File text may fill half the model's memory; the rest is for the chat, the question and the answer.
    let room = Math.floor((ctx / 2) * CHARS_PER_TOKEN) - files.reduce((n, a) => n + (a.text?.length ?? 0), 0)
    for (const f of [...list]) {
      try {
        const a = await readFile(f, vision)
        if (a.text !== undefined) {
          if (room <= 0) { toast(`${f.name} left out: the message already has as much file text as the model can take`, 'err'); continue }
          if (a.text.length > room) { a.text = a.text.slice(0, room); toast(`${f.name} was cut to its first ${room.toLocaleString()} characters to fit`, 'err') }
          room -= a.text.length
        }
        got.push(a)
      } catch (e) { toast((e as Error).message, 'err') }
    }
    setFiles((p) => [...p, ...got]); setReading(false)
  }

  const send = async () => {
    const text = q.trim()
    if ((!text && !files.length) || busy || reading || (chat && !chat.msgs)) return
    // Not crypto.randomUUID(): browsers only offer it over HTTPS, and M30 is reached over plain HTTP.
    const id = chat?.id ?? `${Date.now().toString(36)}-${Math.random().toString(36).slice(2)}`
    const mine: Msg = { role: 'user', content: text, attach: files.length ? files : undefined }
    let base = chat?.msgs ?? []
    const title = chat?.title ?? (text || files[0].name).slice(0, 60)
    const ac = new AbortController()
    stop.current = ac
    const show = (msgs: Msg[]) => {
      dirty.current.add(id)
      const all: Msg[] = [...msgs, mine, { role: 'assistant', content: '', by: target }]
      run = { id, title, at: chat?.at, msgs: all, prog: run?.prog ?? null, ac, target }
      H.setChats?.((cs) => [{ id, title, at: chat?.at, msgs: all }, ...cs.filter((c) => c.id !== id)])
    }
    show(base)
    save({ id, title, msgs: [...base, mine] }).catch(() => {}) // the question shows on other devices at once; the answer when it's done
    setCur(id); setQ(''); setFiles([]); setBusy(true)
    const setP = (p: Prog | null) => { if (run) run.prog = p; H.setProg?.(p) }
    // The steps shown live under the reply, as Claude's page does: each closes when the next starts.
    let steps: Step[] = []
    const live: Live = {}
    let loop = false
    const step = (k: Step['k']) => {
      if (steps.at(-1)?.k === k) return
      const now = Date.now()
      steps = [...steps.map((s) => (s.t1 ? s : { ...s, t1: now })), { k, t0: now }]
      setP({ steps, live: { ...live } })
    }
    const tick = () => setP({ steps, live: { ...live } })
    try {
      // Too full for this question and its answer: compact the older messages first.
      if (target !== 'mini' && [...base, mine].reduce((n, m) => n + tokens(m), 0) + REPLY_ROOM > ctx && base.length > KEEP) {
        step('compact')
        base = await compact(srv, base, ac.signal)
        show(base)
      }
      step('connect')
      const res = await ask(srv, { stream: true, return_progress: true, timings_per_token: true, messages: [...learned(target), ...(target === 'mini' ? recent([...base, mine], MINI_PROMPT) : [...base, mine]).map(wire)] }, ac.signal, 'text/event-stream')
      step('read')
      const rd = res.body!.pipeThrough(new TextDecoderStream()).getReader()
      let buf = ''
      for (;;) {
        const { value, done } = await rd.read()
        if (done) break
        buf += value
        const lines = buf.split('\n')
        buf = lines.pop()!
        for (const l of lines) {
          if (!l.startsWith('data: ') || l === 'data: [DONE]') continue
          const j = JSON.parse(l.slice(6))
          if (j.error) throw new Error(j.error.message ?? String(j.error)) // also from our own server, when it had already begun the answer
          const d = j.choices?.[0]?.delta ?? {}
          const t = j.timings, p = j.prompt_progress
          if (p) { live.pct = p.total > p.cache ? Math.round(((p.processed - p.cache) / (p.total - p.cache)) * 100) : 100 }
          if (t?.prompt_n) live.read = t.prompt_n
          if (t?.predicted_n) { live.wrote = t.predicted_n; live.tps = t.predicted_per_second }
          if (d.reasoning_content) { live.words = (live.words ?? 0) + (d.reasoning_content.match(/\S+/g)?.length ?? 0); step('think') }
          if (d.content) step('write')
          if (p || t) tick()
          if (d.content || d.reasoning_content) patch(id, (m) => ({ ...m, content: m.content + (d.content ?? ''), think: (m.think ?? '') + (d.reasoning_content ?? '') }))
          if (!loop && (d.content || d.reasoning_content) && looping(run?.id === id ? (run.msgs.at(-1)?.content || run.msgs.at(-1)?.think || '') : '')) { loop = true; ac.abort() }
        }
      }
      step('done')
      patch(id, (m) => ({ ...m, stats: summary(steps, live), thinkS: secs(steps.find((s) => s.k === 'think')), error: m.content.trim() ? m.error : 'The model used its whole answer on thinking and wrote no reply. Ask again, shorter and more direct.' }))
    } catch (e) {
      if (loop) patch(id, (m) => ({ ...m, error: 'Stopped: the model got stuck repeating itself. Try a shorter, more direct question.', stats: summary(steps, live) }))
      else if (!ac.signal.aborted) patch(id, (m) => ({ ...m, error: (e as Error).message || 'Something went wrong', stats: summary(steps, live) }))
    } finally {
      const done = run
      run = null
      H.setBusy?.(false); H.setProg?.(null); stop.current = null
      if (done) { // always save from the reply's own copy: the page's state may have been rebuilt meanwhile
        api<ChatMeta>(`/api/localai/chats/${done.id}`, { method: 'PUT', body: { id: done.id, title: done.title, msgs: done.msgs } })
          .then((m) => { dirty.current.delete(done.id); H.setChats?.((cs) => cs.map((c) => (c.id === done.id ? { ...c, msgs: done.msgs, at: m.at } : c))) })
          .catch(() => {})
      }
      if (!H.setChats && done) {
        if (!ac.signal.aborted) window.dispatchEvent(new CustomEvent('m30:notify', { detail: { title: 'UniSense-1 finished its answer', to: '/ai' } }))
      }
    }
  }

  const compactNow = async () => {
    if (!chat?.msgs || busy) return
    const old = chat.msgs
    const ac = new AbortController()
    stop.current = ac
    setBusy(true); setPhase('compacting')
    try {
      const msgs = await compact(srv, old, ac.signal)
      dirty.current.add(chat.id)
      setChats((cs) => cs.map((c) => (c.id === chat.id ? { ...c, msgs } : c)))
    } catch (e) {
      if (!ac.signal.aborted) toast(`Couldn't compact: ${(e as Error).message}`, 'err')
    } finally {
      setBusy(false); setPhase('waiting'); stop.current = null
    }
  }
  const used = chat?.msgs ? Math.min(100, Math.round((chat.msgs.reduce((n, m) => n + tokens(m), 0) / ctx) * 100)) : 0

  const pc = info?.pc ?? 'your PC'
  return (
    <div>
      <PageHeader title="UniSense-1" subtitle={target === 'mini'
        ? <>US-1 Mini{model && <> ({model})</>} runs on this phone itself: small, so expect simpler answers. Switch it on or off in Settings. Nothing goes to the cloud.</>
        : <>Your own local AI, US-1{model && <> ({model})</>}, runs on <b className="text-zinc-200">{pc}</b>, relayed by this M30 over your home Wi-Fi. Nothing goes to the cloud.</>}>
        <select value={target} onChange={(e) => setTarget(e.target.value as 'pc' | 'mini')} aria-label="Model" disabled={busy}
          className="h-10 rounded-2xl border border-white/10 bg-zinc-900 px-3 text-sm text-zinc-100">
          <option value="pc">US-1 (your PC)</option>
          <option value="mini" disabled={mini === 'none' || mini === 'disabled'}>US-1 Mini (this phone){mini === 'none' ? ': not installed' : mini === 'disabled' ? ': switched off in Settings' : ''}</option>
        </select>
        <US1Badge h={health} />
        <Button icon={<Plus className="size-4" />} onClick={() => setCur(null)}>New chat</Button>
      </PageHeader>
      <div className="grid grid-cols-[minmax(0,1fr)] gap-4 md:grid-cols-[15rem_minmax(0,1fr)]">
        <Card className="hidden max-h-[calc(100dvh-12rem)] self-start overflow-auto p-2 md:block">
          <ChatList chats={chats} cur={cur} pick={setCur} remove={remove} />
        </Card>
        <Card className="flex h-[calc(100dvh-17rem)] min-h-96 min-w-0 flex-col p-3 sm:p-4 max-md:h-[calc(100dvh-20rem)] max-md:rounded-none max-md:border-0 max-md:bg-transparent max-md:p-0 max-md:shadow-none max-md:backdrop-blur-none md:h-[calc(100dvh-12rem)] [@media(orientation:landscape)_and_(max-height:500px)]:h-[calc(100dvh-8rem)] [@media(orientation:landscape)_and_(max-height:500px)]:min-h-0">
          {chats.length > 0 && ( // phones: the chat list opens over the page, like Claude's app
            <Button className="mb-2 min-w-0 justify-start md:hidden" icon={<MessagesSquare className="size-4 shrink-0" />} onClick={() => setPicking(true)}>
              <span className="truncate">{chat?.title ?? 'New chat'}</span><span className="ml-auto shrink-0 pl-2 text-xs text-zinc-500">{chats.length} chat{chats.length === 1 ? '' : 's'}</span>
            </Button>
          )}
          <Modal open={picking} onClose={() => setPicking(false)} title="Your chats">
            <Button variant="primary" className="mb-2 w-full" icon={<Plus className="size-4" />} onClick={() => { setCur(null); setPicking(false) }}>New chat</Button>
            <ChatList chats={chats} cur={cur} pick={(id) => { setCur(id); setPicking(false) }} remove={remove} touch />
          </Modal>
          <div className="min-h-0 flex-1 space-y-5 overflow-x-hidden overflow-y-auto pr-1 [overflow-wrap:anywhere]">
            {!chat ? (
              <Empty icon={<Bot className="size-8" />} title="Chat with your own AI">
                Runs entirely on {pc}. Long answers take a while: this is a big model on a small GPU. The PC has to be on with UniSense-1 started.
              </Empty>
            ) : !chat.msgs ? (
              <p className="flex items-center gap-2 text-sm text-zinc-400"><Spinner className="size-4" />Loading this chat…</p>
            ) : chat.msgs.map((m, i) => m.role === 'summary' ? (
              <details key={i} className="rounded-2xl border border-dashed border-white/15 px-4 py-2 text-xs text-zinc-400">
                <summary className="cursor-pointer">Earlier conversation compacted ({m.n} message{m.n === 1 ? '' : 's'}) · show summary</summary>
                <div className="mt-2 whitespace-pre-wrap text-zinc-300">{m.content}</div>
              </details>
            ) : m.role === 'user' ? (
              <div key={i} className="ml-auto flex w-fit min-w-0 max-w-[88%] flex-col items-end gap-1.5">
                {m.attach && <Chips list={m.attach} />}
                {m.content && <div className="min-w-0 whitespace-pre-wrap rounded-3xl bg-violet-500/20 px-4 py-2.5 text-sm">{m.content}</div>}
              </div>
            ) : (
              <div key={i} className="min-w-0 text-sm leading-relaxed text-zinc-200">
                <div className="mb-1 flex items-center gap-1.5 text-xs text-zinc-500"><Bot className="size-3.5" />{m.by === 'mini' ? 'US-1 Mini · on this phone' : `UniSense-1 · on ${pc}`}</div>
                {m.think && (() => {
                  const thinking = busy && i === chat.msgs!.length - 1 && prog?.steps.at(-1)?.k === 'think'
                  return <details open={thinking || undefined} className="mb-2 rounded-xl border border-white/10 px-3 py-1.5 text-xs text-zinc-500">
                    <summary className="cursor-pointer select-none">{m.thinkS ? `Thought for ${m.thinkS}s` : thinking ? 'Thinking…' : 'Thinking'}</summary>
                    <div className="mt-1 max-h-60 overflow-y-auto whitespace-pre-wrap">{m.think}</div>
                  </details>
                })()}
                {busy && i === chat.msgs!.length - 1 && prog && <Trail prog={prog} where={m.by === 'mini' ? 'this phone' : pc} />}
                {m.content && <Md text={m.content} />}
                {m.error && <p className="mt-1 text-rose-300">{m.error}</p>}
                {m.stats && <div className="mt-1 text-xs text-zinc-500">{m.stats}</div>}
              </div>
            ))}
            {busy && phase === 'compacting' && !!chat?.msgs?.at(-1)?.content && /* Compact now; an automatic one shows in the reply placeholder */<span className="flex items-center gap-2 text-sm text-zinc-400"><Spinner className="size-4" />Compacting older messages…</span>}
            <div ref={end} />
          </div>
          {chat && (
            <div className="mt-2 flex items-center gap-2 text-xs text-zinc-500">
              <span title="How much of the model's memory this chat fills. When it's nearly full, older messages are summarized automatically.">Memory {used}% full</span>
              {(chat.msgs?.length ?? 0) > KEEP && <button type="button" onClick={compactNow} disabled={busy} className="cursor-pointer rounded-lg px-2 py-0.5 text-violet-300 hover:bg-white/10 disabled:pointer-events-none disabled:opacity-50">Compact now</button>}
            </div>
          )}
          {(files.length > 0 || reading) && (
            <div className="mt-3 flex flex-wrap items-center gap-2">
              <Chips list={files} onRemove={(i) => setFiles(files.filter((_, j) => j !== i))} />
              {reading && <span className="flex items-center gap-2 text-xs text-zinc-400"><Spinner className="size-3.5" />Reading file…</span>}
            </div>
          )}
          <form onSubmit={(e) => { e.preventDefault(); send() }} className="mt-3 flex items-end gap-2">
            <label className={cx('inline-flex size-11 shrink-0 cursor-pointer items-center justify-center rounded-2xl border border-white/[0.08] bg-white/[0.06] text-zinc-300 hover:bg-white/[0.12] focus-within:outline-2 focus-within:outline-violet-400', (busy || reading) && 'pointer-events-none opacity-50')}
              title={vision ? 'Attach files, PDFs or images' : 'Attach text files or PDFs'}>
              <Paperclip className="size-4" /><span className="sr-only">Attach files</span>
              <input type="file" multiple accept={vision ? `${ACCEPT},image/*` : ACCEPT} className="sr-only" onChange={(e) => { if (e.target.files) add(e.target.files); e.target.value = '' }} />
            </label>
            <textarea ref={box} value={q} onChange={(e) => setQ(e.target.value)} rows={1} aria-label="Message"
              placeholder={TOUCH ? 'Message your own AI…' : 'Message your own AI… (Shift+Enter for a new line)'}
              onKeyDown={(e) => { if (e.key === 'Enter' && !e.shiftKey && !TOUCH && !e.nativeEvent.isComposing) { e.preventDefault(); send() } }}
              onPaste={(e) => { if (e.clipboardData.files.length) { e.preventDefault(); add(e.clipboardData.files) } }}
              className="max-h-60 min-h-11 min-w-0 flex-1 resize-none overflow-y-auto overscroll-contain rounded-3xl border border-white/10 bg-white/[0.05] px-4 py-2.5 text-sm leading-5 outline-none placeholder:text-zinc-500 focus:border-violet-400/60" />
            {busy
              ? <Button type="button" onClick={() => stop.current?.abort()} icon={<Square className="size-4" />}>Stop</Button>
              : <Button type="submit" variant="primary" disabled={(!q.trim() && !files.length) || reading} icon={<Send className="size-4" />}>Send</Button>}
          </form>
        </Card>
      </div>
    </div>
  )
}

// Attached files as small chips (images as thumbnails); with onRemove, each gets an ✕.
function Chips({ list, onRemove }: { list: Attach[]; onRemove?: (i: number) => void }) {
  return <>{list.map((a, i) => (
    <span key={i} className="relative flex max-w-60 items-center gap-2 rounded-xl bg-white/[0.06] p-1.5 pr-3 text-xs text-zinc-300">
      {a.url ? <img src={a.url} alt={a.name} className="size-10 rounded-lg object-cover" /> : <FileText className="size-4 shrink-0 text-violet-300" />}
      <span className="truncate">{a.name}</span>
      {a.text !== undefined && <span className="shrink-0 text-zinc-500">{a.text.length.toLocaleString()} chars</span>}
      {onRemove && <button type="button" aria-label={`Remove ${a.name}`} onClick={() => onRemove(i)} className="absolute -right-1.5 -top-1.5 grid size-5 cursor-pointer place-items-center rounded-full bg-zinc-800 text-zinc-200 hover:bg-rose-500"><X className="size-3" /></button>}
    </span>
  ))}</>
}


// The live list of steps under a reply: done ones ticked with their time, the current one spinning.
function Trail({ prog: { steps, live }, where }: { prog: Prog; where: string }) {
  const label = (k: Step['k'], on: boolean) => ({
    compact: on ? 'Chat is full: compacting older messages…' : 'Compacted older messages',
    connect: on ? `Connecting to ${where}…` : `Connected to ${where}`,
    read: on ? `Reading your message${live.pct !== undefined ? ` · ${live.pct}%` : '…'}` : `Read your message${live.read ? ` (${live.read.toLocaleString()} tokens)` : ''}`,
    think: on ? `Thinking${live.words ? ` · ${live.words.toLocaleString()} words so far` : '…'}` : 'Thought it through',
    write: on ? `Writing the answer${live.tps ? ` · ${live.tps.toFixed(1)} tokens/s` : '…'}` : 'Wrote the answer',
    done: 'Done',
  })[k]
  return (
    <ul className="mb-2 space-y-1 text-xs" aria-live="polite">
      {steps.filter((s) => s.k !== 'done').map((s) => {
        const on = !s.t1
        return (
          <li key={s.k} className={cx('flex items-center gap-2', on ? 'text-zinc-300' : 'text-zinc-500')}>
            {on ? <Spinner className="size-3.5 text-violet-300" /> : <Check className="size-3.5 text-emerald-400" />}
            <span>{label(s.k, on)}</span>
            <span className="tabular-nums text-zinc-600">{secs(s)}s</span>
            {on && s.k === 'read' && live.pct !== undefined && <Progress value={live.pct} className="w-24" />}
          </li>
        )
      })}
    </ul>
  )
}

// The chats kept in this browser, newest first: tap to switch. On touch screens the delete button always shows.
function ChatList({ chats, cur, pick, remove, touch }: { chats: Chat[]; cur: string | null; pick: (id: string) => void; remove: (id: string) => void; touch?: boolean }) {
  if (!chats.length) return <p className="p-3 text-sm text-zinc-500">No chats yet.</p>
  return <>{chats.map((c) => (
    <div key={c.id} className={cx('group flex items-center gap-1 rounded-2xl pl-3 text-sm', c.id === cur ? 'bg-white/10 text-white' : 'text-zinc-400 hover:bg-white/[0.05]')}>
      <button onClick={() => pick(c.id)} className="min-w-0 flex-1 cursor-pointer truncate py-2.5 text-left">{c.title}</button>
      <IconButton label={`Delete chat: ${c.title}`} onClick={() => remove(c.id)} className={touch ? '' : 'opacity-0 group-hover:opacity-100 focus-visible:opacity-100'}><Trash2 className="size-4" /></IconButton>
    </div>
  ))}</>
}
