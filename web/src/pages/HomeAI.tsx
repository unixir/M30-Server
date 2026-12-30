import { ArrowUp, Bot, Brain, Check, ChevronRight, FileText, Globe, Info, MessagesSquare, MoreVertical, PencilLine, Plus, RotateCcw, Shrink, Square, SquareTerminal, Trash2, X } from 'lucide-react'
import { useEffect, useLayoutEffect, useRef, useState, type ReactNode } from 'react'
import { Navigate, useLocation } from 'react-router-dom'
import { useUser } from '../App'
import { Button, cx, IconButton, Md, Modal, Progress, Spinner, toast } from '../components/ui'
import { api, ApiError, shrink, useApi, useUS1 } from '../lib/api'
import { flush, newId, onAccepted, post, unpost, useOutbox, watchRun, type Attach, type Msg, type Out, type RunState, type Step, type Web } from '../lib/chatrun'

// Chat with the LLM on the owner's PC. The M30 keeps the chats and gets the answers by itself (lib/chatrun.ts), so this
// page can be closed, locked or offline meanwhile. Attached files are read here: text and PDFs become text in the message,
// images are sent as pictures (only when the PC's model has its vision add-on).
type Chat = { id: string; title: string; at?: string; busy?: boolean; msgs?: Msg[]; stale?: boolean } // msgs: undefined until the chat is opened; stale: changed on the M30 since
type ChatMeta = { id: string; title: string; at: string; busy?: boolean }
const secs = (s: Step) => Math.max(1, Math.round(((s.t1 ?? Date.now()) - s.t0) / 1000))

const KEY = 'homeai.chats'
const load = (): Chat[] => { try { return JSON.parse(localStorage.getItem(KEY) || '[]') } catch { return [] } }
const CHARS_PER_TOKEN = 3.5 // rough average for English text and code
const IMG_TOKENS = 700 // about what one 768 px image costs
const KEEP = 2 // compaction keeps the last question and answer word for word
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

// A chat with one more question in it, or with its last answer asked for again, as the M30 will save it.
function withOut(msgs: Msg[], o: Out): Msg[] {
  if (msgs.some((m) => m.key === o.key)) return msgs // the M30 has it already
  let l = msgs
  if (o.again) while (l.at(-1)?.role === 'assistant') l = l.slice(0, -1)
  return [...l, ...(o.msg ? [o.msg] : []), { role: 'assistant', content: '', by: o.by, key: o.key, pending: !o.error, error: o.error }]
}

export default function HomeAI() {
  const { user } = useUser()
  const [chats, setChats] = useState<Chat[]>([])
  const loc = useLocation()
  const [cur, setCur] = useState<string | null>(() => loc.state?.chat ?? null) // another page can open a chat (Python: Explain)
  const [q, setQ] = useState(() => localStorage.getItem('homeai.draft') ?? '') // phones throw tabs away: what was typed stays
  // Which model answers: US-1 on the PC, or US-1 Mini on this phone (small and weaker, but always on).
  const [target, setTarget] = useState<'pc' | 'mini'>(() => (localStorage.getItem('homeai.target') === 'mini' ? 'mini' : 'pc'))
  const srv = target === 'mini' ? '/api/localai/mini' : '/api/localai'
  const health = useUS1(user.admin, srv)
  const mini = useUS1(user.admin, '/api/localai/mini')
  const [model, setModel] = useState('')
  const [vision, setVision] = useState(false)
  const [ctx, setCtx] = useState(8192) // the model's memory in tokens, from the PC's settings
  const [seen, setSeen] = useState<RunState | null>(null) // the open chat's answer in the making
  const [compacting, setCompacting] = useState<string | null>(null) // the chat that Compact now works on
  const [again, setAgain] = useState(0) // starts a new watch
  const [reached, setReached] = useState(true) // the M30 answered the last time we asked for the list
  const [, setNow] = useState(0) // re-renders the step timers
  const [files, setFiles] = useState<Attach[]>([])
  const [reading, setReading] = useState(false)
  const list = useRef<HTMLDivElement>(null)
  const stick = useRef(true) // follow the answer, unless the reader scrolled up
  const box = useRef<HTMLTextAreaElement>(null)
  const [web, setWeb] = useState(() => localStorage.getItem('homeai.web') !== '0') // may US-1 search the web when it isn't sure?
  useEffect(() => { localStorage.setItem('homeai.web', web ? '1' : '0') }, [web])
  const [menu, setMenu] = useState(false)
  const [picking, setPicking] = useState(false) // the chat list, opened on phones
  const { data: info } = useApi<{ pc: string }>(user.admin ? '/api/localai/info' : null)
  // What Improve taught each model for chatting (Claude reviews its chat answers). Mini has its own, it is a different model.
  const { data: imp } = useApi<{ guide?: Record<string, string>; models?: { id: string; guide?: Record<string, string> }[] }>(user.admin ? '/api/localai/improve' : null)
  const MINI_BASE = 'You are a helpful assistant running on a phone. Answer directly and briefly, without repeating yourself. Use short paragraphs and code blocks. If the user says they are an experienced developer, skip the basics. For anything with numbers, dates or logic, first work it out in short steps, then give the result on the last line. If you are not sure of a fact, say so instead of guessing. Follow the asked format exactly.'
  const learned = (t: 'pc' | 'mini') => { const g = (t === 'pc' ? imp?.guide : imp?.models?.find((m) => m.id === 'mini')?.guide)?.chat?.trim(); return [t === 'mini' && MINI_BASE, g && `Extra instructions learned for you (follow them):\n${g}`].filter(Boolean).join('\n\n') }
  const outbox = useOutbox().filter((o) => o.user === user.id)
  const all = [...outbox.filter((o) => o.msg && !chats.some((c) => c.id === o.id)).map((o): Chat => ({ id: o.id, title: o.title, msgs: [] })), ...chats]
  const chat = all.find((c) => c.id === cur)
  const mine = outbox.filter((o) => o.id === cur)
  const saved = chat?.msgs?.at(-1)
  const live = !!saved?.pending || (!!cur && compacting === cur) // the M30 is working in this chat
  const msgs = live ? chat?.msgs : chat?.msgs && mine.reduce(withOut, chat.msgs)
  const tail = msgs?.at(-1)
  const sending = !live && mine.some((o) => !o.error)
  const busy = live || sending
  // Questions waiting for the answer before them: on the M30 already, or still on their way there.
  const waiting = live ? [...(seen?.next ?? []).map((n) => ({ ...n, unsent: false })), ...mine.filter((o) => o.msg && !seen?.next.some((n) => n.key === o.key)).map((o) => ({ key: o.key, text: o.msg!.content, files: o.msg!.attach?.length, unsent: true }))] : []
  // Chats live on the M30, so every device sees the same ones. The list (titles and when each changed) is
  // refreshed on load, when the page comes back into view and every 30 s (3 s while the M30 can't be reached); a chat's
  // messages load when it's opened, and again when they changed on the M30.
  const first = useRef(true)
  useEffect(() => {
    if (!user.admin) return
    let t = 0, gone = false
    const sync = async () => {
      clearTimeout(t)
      let l: ChatMeta[] | null = null
      try { l = await api<ChatMeta[]>('/api/localai/chats') } catch { /* asked again soon */ }
      if (gone) return
      clearTimeout(t)
      t = window.setTimeout(sync, l ? 30000 : 3000)
      setReached(!!l)
      if (!l) return
      const now = l
      if (first.current) { // once: move the chats this browser kept before syncing up to the M30
        first.current = false
        const old = load().filter((c) => c.msgs?.length && !now.some((m) => m.id === c.id))
        const left: Chat[] = []
        for (const c of old) {
          try { now.push(await api<ChatMeta>(`/api/localai/chats/${c.id}`, { method: 'PUT', body: { id: c.id, title: c.title, msgs: c.msgs } })) } catch { left.push(c) }
        }
        if (left.length) { localStorage.setItem(KEY, JSON.stringify(left)); toast(`${left.length} old chat(s) couldn't be moved to the M30 and stay in this browser only`, 'err') } else localStorage.removeItem(KEY)
        now.sort((a, b) => b.at.localeCompare(a.at))
        setCur((c) => c ?? now[0]?.id ?? null)
      }
      setChats((cs) => now.map((m) => {
        const old = cs.find((c) => c.id === m.id)
        return old?.msgs ? { ...old, ...m, stale: old.stale || old.at !== m.at } : m
      }))
    }
    sync()
    const back = () => { if (document.visibilityState === 'visible') sync() }
    document.addEventListener('visibilitychange', back)
    window.addEventListener('online', back)
    return () => { gone = true; clearTimeout(t); document.removeEventListener('visibilitychange', back); window.removeEventListener('online', back) }
  }, [user.admin])
  // Loads a chat's messages, trying until it works. Returns a function that gives up.
  const open = (id: string, then?: () => void) => {
    let gone = false, t = 0
    const go = () => api<Chat>(`/api/localai/chats/${id}`).then((full) => {
      if (gone) return
      setChats((cs) => (cs.some((c) => c.id === id) ? cs : [{ id, title: full.title }, ...cs]).map((c) => (c.id === id ? { ...c, msgs: full.msgs, title: full.title, stale: false, busy: !!full.msgs?.at(-1)?.pending } : c)))
      then?.()
    }).catch((e) => {
      if (gone) return
      if (e instanceof ApiError && e.status === 404) { toast(e.message, 'err'); setChats((cs) => cs.filter((c) => c.id !== id)); setCur((c) => (c === id ? null : c)) } else t = window.setTimeout(go, 3000)
    })
    go()
    return () => { gone = true; clearTimeout(t) }
  }
  const wanted = !!chat && (!chat.msgs || !!chat.stale) && !live
  useEffect(() => { if (cur && wanted) return open(cur) }, [cur, wanted])
  useEffect(() => { flush() }, []) // questions from the last visit that the M30 didn't get
  useEffect(() => onAccepted((o) => setChats((cs) => { // it's on the M30 now
    const c = cs.find((x) => x.id === o.id) ?? { id: o.id, title: o.title, msgs: o.again ? undefined : [] }
    return [{ ...c, busy: true, msgs: c.msgs?.at(-1)?.pending ? c.msgs : c.msgs && withOut(c.msgs, o) }, ...cs.filter((x) => x.id !== o.id)]
  })), [])
  useEffect(() => { // follow the answer being written; when it's finished, load the chat with it
    setSeen(null)
    if (!cur || !live) return
    let quit: (() => void) | undefined
    const close = watchRun(cur, setSeen, (note) => {
      if (note) toast(note, 'err')
      quit = open(cur, () => { setCompacting(null); setAgain((n) => n + 1) })
    })
    return () => { close(); quit?.() }
  }, [cur, live, saved?.key, again])
  // The message box grows with its text up to about 10 lines, then scrolls (CSS field-sizing isn't in every browser).
  useLayoutEffect(() => {
    const t = box.current
    if (!t) return
    t.style.height = 'auto'
    t.style.height = `${Math.min(t.scrollHeight + 2, 240)}px`
    localStorage.setItem('homeai.draft', q)
  }, [q])
  useEffect(() => {
    if (!busy) return
    const t = setInterval(() => setNow(Date.now()), 500)
    return () => clearInterval(t)
  }, [busy])
  useLayoutEffect(() => { stick.current = true }, [cur])
  useLayoutEffect(() => { if (stick.current) list.current?.scrollTo({ top: list.current.scrollHeight }) }, [cur, chat?.msgs, mine.length, seen, msgs?.length])
  useEffect(() => { localStorage.setItem('homeai.target', target) }, [target])
  // Mini switched off in Settings (or not installed): fall back to the PC rather than a dead picker.
  useEffect(() => { if (target === 'mini' && (mini === 'none' || mini === 'disabled')) setTarget('pc') }, [target, mini])
  useEffect(() => { // what's loaded: model file, vision add-on, memory size
    if (health !== 'ok') return
    api<{ data: { id: string }[] }>(`${srv}/v1/models`).then((m) => setModel((m.data[0]?.id ?? '').split(/[\\/]/).pop()!.replace(/\.gguf$/, '').replace(/-\d+-of-\d+$/, ''))).catch(() => {})
    api<{ modalities?: { vision?: boolean }; default_generation_settings?: { n_ctx?: number } }>(`${srv}/props`).then((p) => {
      setVision(!!p.modalities?.vision)
      if (p.default_generation_settings?.n_ctx) setCtx(p.default_generation_settings.n_ctx)
    }).catch(() => {})
  }, [health, srv])

  if (!user.admin) return <Navigate to="/" replace />

  const remove = (id: string) => {
    outbox.filter((o) => o.id === id).forEach((o) => unpost(o.key))
    if (!chats.some((c) => c.id === id)) return setCur(chats[0]?.id ?? null) // the M30 never had it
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

  const send = () => {
    const text = q.trim()
    if ((!text && !files.length) || reading || (chat && !msgs)) return
    const id = chat?.id ?? newId()
    stick.current = true
    post({ user: user.id, id, key: newId(), title: chat?.title ?? (text || files[0].name).slice(0, 60), by: target, system: learned(target), web, msg: { role: 'user', content: text, attach: files.length ? files : undefined } })
    setCur(id); setQ(''); setFiles([])
  }
  // A question that wasn't taken yet goes back into the message box.
  const takeBack = (o: Out) => {
    unpost(o.key)
    if (o.msg && !q) { setQ(o.msg.content); setFiles(o.msg.attach ?? []) }
  }
  const unqueue = async (w: { key: string; text: string; files?: number }) => {
    const o = mine.find((x) => x.key === w.key)
    if (o) takeBack(o)
    try {
      await api(`/api/localai/chats/${cur}/run?key=${w.key}`, { method: 'DELETE' })
      if (!o && !q) setQ(w.text)
      if (!o && w.files) toast('Attach the files again if you still need them')
    } catch (e) { if (!o) toast((e as Error).message, 'err') }
  }
  const stop = () => {
    if (sending) mine.forEach(takeBack) // it may have arrived all the same, so stop it there too
    api(`/api/localai/chats/${cur}/run`, { method: 'DELETE' }).catch((e) => { if (!sending) toast(`Couldn't stop it: ${(e as Error).message}`, 'err') })
  }
  const retry = () => { stick.current = true; post({ user: user.id, id: cur!, key: newId(), title: chat!.title, by: target, system: learned(target), web, again: true }) }
  const compactNow = async () => {
    if (!msgs || busy || !cur) return
    try {
      await api(`/api/localai/chats/${cur}/run`, { method: 'POST', body: { key: newId(), by: target, compact: true } })
      setCompacting(cur)
    } catch (e) { toast(`Couldn't compact: ${(e as Error).message}`, 'err') }
  }
  const used = msgs ? Math.min(100, Math.round((msgs.reduce((n, m) => n + tokens(m), 0) / ctx) * 100)) : 0

  const pc = info?.pc ?? 'your PC'
  const name = target === 'mini' ? 'US-1 Mini' : 'US-1'
  const [dot, state] = { checking: ['bg-zinc-500', 'checking…'], ok: ['bg-emerald-400', 'online'], loading: ['bg-amber-400', 'loading'], off: ['bg-rose-400', 'offline'], none: ['bg-zinc-600', 'not set up'], disabled: ['bg-zinc-600', 'switched off'] }[health]
  const canCompact = !!msgs && msgs.length > KEEP && !busy
  const typed = !!q.trim() || files.length > 0
  return (
    <div className="flex gap-4 max-md:-mx-[var(--gut)] max-md:mb-[var(--down)] max-md:mt-[var(--up)] max-md:h-[calc(100dvh-var(--off))] md:h-[calc(100dvh-4.5rem)]">
      <aside className="hidden w-60 shrink-0 flex-col gap-2 overflow-auto rounded-3xl bg-[#121212] p-2 md:flex">
        <Button icon={<Plus className="size-4" />} onClick={() => setCur(null)}>New chat</Button>
        <ChatList chats={all} cur={cur} pick={setCur} remove={remove} />
      </aside>
      <section className="flex min-w-0 flex-1 flex-col bg-[#0b0b0b] md:overflow-hidden md:rounded-3xl">
        <header className="flex items-center gap-3 px-3 pb-3 pt-[max(0.75rem,env(safe-area-inset-top))]">
          <Round label="Your chats" onClick={() => setPicking(true)} className="md:hidden"><MessagesSquare className="size-5" /></Round>
          <h1 className="min-w-0 flex-1 md:pl-3">
            <span className="block truncate text-lg font-medium text-zinc-100">{chat?.title ?? 'New chat'}</span>
            <span className="flex items-center gap-1.5 text-xs text-zinc-500"><span className={cx('size-1.5 rounded-full', dot)} />{name} {state}</span>
          </h1>
          <div className="relative flex gap-0.5">
            {chat && <button type="button" onClick={() => setMenu(!menu)} aria-label={`The model's memory is ${used}% full`} title={`${used}% of the model's memory is used by this chat. When it's nearly full, older messages are shortened automatically.`}
              className="grid size-11 cursor-pointer place-items-center rounded-l-full rounded-r-lg bg-[#262626] hover:bg-[#333]"><Ring value={used} /></button>}
            <button type="button" onClick={() => setMenu(!menu)} aria-label="More" aria-expanded={menu} className={cx('grid size-11 cursor-pointer place-items-center bg-[#262626] text-zinc-200 hover:bg-[#333]', chat ? 'rounded-l-lg rounded-r-full' : 'rounded-full')}><MoreVertical className="size-5" /></button>
            {menu && <>
              <div className="fixed inset-0 z-40" onClick={() => setMenu(false)} />
              <div className="absolute right-0 top-13 z-50 w-64 rounded-3xl border border-white/10 bg-[#222] p-2 text-sm shadow-2xl" onClick={() => setMenu(false)} onKeyDown={(e) => e.key === 'Escape' && setMenu(false)}>
                <MenuItem icon={<Plus className="size-4" />} onClick={() => setCur(null)}>New chat</MenuItem>
                {chat && <MenuItem icon={<Shrink className="size-4" />} onClick={compactNow} disabled={!canCompact}>Compact now ({used}% full)</MenuItem>}
                {chat && <MenuItem icon={<Trash2 className="size-4" />} onClick={() => remove(chat.id)}>Delete this chat</MenuItem>}
                <div className="my-1 border-t border-white/10" />
                <MenuItem icon={target === 'pc' ? <Check className="size-4" /> : <Bot className="size-4" />} onClick={() => setTarget('pc')}>US-1 on {pc}</MenuItem>
                <MenuItem icon={target === 'mini' ? <Check className="size-4" /> : <Bot className="size-4" />} onClick={() => setTarget('mini')} disabled={mini === 'none' || mini === 'disabled'}>US-1 Mini on this M30{mini === 'none' ? ': not installed' : mini === 'disabled' ? ': off in Settings' : ''}</MenuItem>
                <div className="my-1 border-t border-white/10" />
                <button type="button" role="switch" aria-checked={web} onClick={(e) => { e.stopPropagation(); setWeb(!web) }} className="flex w-full cursor-pointer items-center gap-3 rounded-2xl px-3 py-2.5 text-left text-zinc-200 hover:bg-white/10">
                  <Globe className="size-4" /><span className="min-w-0 flex-1">Web search</span>
                  <span className={cx('flex h-5 w-9 shrink-0 rounded-full p-0.5 transition', web ? 'justify-end bg-[#d97757]' : 'bg-zinc-600')}><i className="size-4 rounded-full bg-white" /></span>
                </button>
                <p className="px-3 py-2 text-xs text-zinc-500">{model && <>{model}. </>}{web ? 'When US-1 is less than 50% sure, its search words go to a search service. Everything else stays at home.' : 'Nothing goes to the cloud.'}</p>
              </div>
            </>}
          </div>
        </header>
        <Modal open={picking} onClose={() => setPicking(false)} title="Your chats">
          <Button variant="primary" className="mb-2 w-full" icon={<Plus className="size-4" />} onClick={() => { setCur(null); setPicking(false) }}>New chat</Button>
          <ChatList chats={all} cur={cur} pick={(id) => { setCur(id); setPicking(false) }} remove={remove} touch />
        </Modal>
        <div className="flex min-h-0 flex-1 flex-col rounded-t-[2rem] border-t border-white/10 bg-[#1a1a1a]">
          {/* the wide margin on phones keeps the text clear of the tab on the left edge that hides the menus */}
          <div ref={list} onScroll={(e) => { const l = e.currentTarget; stick.current = l.scrollHeight - l.scrollTop - l.clientHeight < 60 }}
            className="min-h-0 flex-1 overflow-x-hidden overflow-y-auto overscroll-contain px-7 py-6 [overflow-wrap:anywhere]">
            <div className="mx-auto flex min-h-full max-w-3xl flex-col gap-7 text-base leading-relaxed text-zinc-200">
              {!reached && <p role="status" className="flex items-center gap-2 text-sm text-amber-200"><Spinner className="size-3.5" />No connection to your M30. Trying again; nothing is lost.</p>}
              {!chat ? (
                <div className="m-auto text-center">
                  <Bot className="mx-auto mb-3 size-9 text-[#d97757]" />
                  <p className="text-xl font-medium text-zinc-100">What should {name} work on?</p>
                  <p className="mt-2 text-sm text-zinc-500">Runs on {target === 'mini' ? 'your M30' : pc}{web && target === 'pc' ? ', and searches the web when it isn\'t sure' : ', nothing goes to the cloud'}. You can close this page while it answers.</p>
                </div>
              ) : !msgs ? (
                <p className="flex items-center gap-2 text-sm text-zinc-400"><Spinner className="size-4" />Loading this chat…</p>
              ) : msgs.map((m, i) => m.role === 'summary' ? (
                <Row key={i} icon={<Shrink className="size-5" />} label={`Shortened ${m.n} older message${m.n === 1 ? '' : 's'}`}><div className="whitespace-pre-wrap">{m.content}</div></Row>
              ) : m.role === 'user' ? (
                <div key={i} className="ml-auto flex w-fit min-w-0 max-w-[88%] flex-col items-end gap-1.5">
                  {m.attach && <Chips list={m.attach} />}
                  {m.content && <div className="min-w-0 max-w-full whitespace-pre-wrap rounded-3xl bg-[#2b2b2b] px-4 py-2.5">{m.content.includes('```') ? <Md text={m.content} /> : m.content}</div>}
                </div>
              ) : (
                <div key={i} className="flex min-w-0 flex-col gap-5">
                  {m.pending ? <Answer s={sending ? null : seen} where={m.by === 'mini' ? 'US-1 Mini' : 'US-1'} /> : <>
                    {m.think && <Row icon={<Brain className="size-5" />} label={m.thinkS ? `Thought for ${m.thinkS}s` : 'Thought about it'}><div className="max-h-80 overflow-y-auto whitespace-pre-wrap">{m.think}</div></Row>}
                    {m.web && <Searched web={m.web} />}
                    {m.log && <Log log={m.log} />}
                    {m.content && <div><Md text={m.content} /></div>}
                    {m.error && <p className="text-rose-300">{m.error}</p>}
                    {m.sure !== undefined && !m.error && <Sure value={m.sure} searched={!!m.web?.sources?.length} />}
                    {m.stats && <Stats text={m.stats} by={m.by === 'mini' ? 'US-1 Mini' : 'US-1'} />}
                    {m.error && i === msgs.length - 1 && !busy && (mine.length
                      ? <Button className="self-start" icon={<PencilLine className="size-4" />} onClick={() => mine.forEach(takeBack)}>Edit the message</Button>
                      : <Button className="self-start" icon={<RotateCcw className="size-4" />} onClick={retry}>Try again</Button>)}
                  </>}
                </div>
              ))}
              {tail?.role === 'user' && !busy && <Button className="self-start" icon={<RotateCcw className="size-4" />} onClick={retry}>Get an answer</Button>}
              {!!cur && compacting === cur && <Now>{seen?.note || 'Shortening older messages…'}</Now>}
              {waiting.map((w) => (
                <div key={w.key} className="ml-auto flex w-fit min-w-0 max-w-[88%] items-center gap-2 rounded-3xl border border-dashed border-white/20 py-2 pl-4 pr-2 text-zinc-400">
                  <div className="min-w-0"><div className="line-clamp-4 whitespace-pre-wrap">{w.text}</div><div className="text-xs text-zinc-500">{w.unsent ? 'Being sent, please keep this page open' : 'Queued'}{w.files ? ` · ${w.files} file${w.files === 1 ? '' : 's'}` : ''}</div></div>
                  <IconButton label="Take this message back" onClick={() => unqueue(w)}><X className="size-4" /></IconButton>
                </div>
              ))}
            </div>
          </div>
          <div className="mx-auto w-full max-w-3xl px-3 pb-3 pt-1">
            {health === 'off' && !busy && <p className="px-4 pb-2 text-xs text-amber-200/80">{name} is offline. You can still ask: the answer starts by itself when it's back.</p>}
            {(files.length > 0 || reading) && (
              <div className="flex flex-wrap items-center gap-2 px-3 pb-2 pt-1">
                <Chips list={files} onRemove={(i) => setFiles(files.filter((_, j) => j !== i))} />
                {reading && <span className="flex items-center gap-2 text-xs text-zinc-400"><Spinner className="size-3.5" />Reading file…</span>}
              </div>
            )}
            <form onSubmit={(e) => { e.preventDefault(); send() }} className="flex items-end gap-1.5 rounded-[2rem] border border-white/15 bg-[#1f1f1f] p-1.5 focus-within:border-white/30">
              <label className={cx('grid size-11 shrink-0 cursor-pointer place-items-center rounded-full bg-[#333] text-zinc-200 hover:bg-[#404040] focus-within:outline-2 focus-within:outline-[#d97757]', reading && 'pointer-events-none opacity-50')}
                title={vision ? 'Attach files, PDFs or images' : 'Attach text files or PDFs'}>
                <Plus className="size-5" /><span className="sr-only">Attach files</span>
                <input type="file" multiple accept={vision ? `${ACCEPT},image/*` : ACCEPT} className="sr-only" onChange={(e) => { if (e.target.files) add(e.target.files); e.target.value = '' }} />
              </label>
              <textarea ref={box} value={q} onChange={(e) => setQ(e.target.value)} rows={1} aria-label="Message"
                placeholder={busy ? 'Queue a message' : `Message ${name}`}
                onKeyDown={(e) => { if (e.key === 'Enter' && !e.shiftKey && !TOUCH && !e.nativeEvent.isComposing) { e.preventDefault(); send() } }}
                onPaste={(e) => { if (e.clipboardData.files.length) { e.preventDefault(); add(e.clipboardData.files) } }}
                className="max-h-60 min-h-11 min-w-0 flex-1 resize-none overflow-y-auto overscroll-contain bg-transparent px-2 py-2.5 text-base leading-6 outline-none placeholder:text-zinc-500" />
              {(typed || !busy) && <button type="submit" disabled={!typed || reading} aria-label={busy ? 'Queue this message' : 'Send'} title={busy ? 'Queue this message' : 'Send'} className="grid size-11 shrink-0 cursor-pointer place-items-center rounded-full bg-[#d97757] text-white hover:brightness-110 disabled:cursor-default disabled:bg-[#333] disabled:text-zinc-500"><ArrowUp className="size-5" /></button>}
              {busy && <Round label="Stop" onClick={stop}><Square className="size-4" /></Round>}
            </form>
          </div>
        </div>
      </section>
    </div>
  )
}

function Round({ label, className, children, onClick }: { label: string; className?: string; children: ReactNode; onClick: () => void }) {
  return <button type="button" aria-label={label} title={label} onClick={onClick} className={cx('grid size-11 shrink-0 cursor-pointer place-items-center rounded-full bg-[#333] text-zinc-200 hover:bg-[#404040]', className)}>{children}</button>
}

function MenuItem({ icon, children, ...rest }: { icon: ReactNode; children: ReactNode; onClick: () => void; disabled?: boolean }) {
  return <button type="button" {...rest} className="flex w-full cursor-pointer items-center gap-3 rounded-2xl px-3 py-2.5 text-left text-zinc-200 hover:bg-white/10 disabled:cursor-default disabled:opacity-40">{icon}<span className="min-w-0">{children}</span></button>
}

// How full the model's memory is.
function Ring({ value }: { value: number }) {
  return (
    <span className="relative grid size-8 place-items-center text-[0.7rem] font-medium tabular-nums">
      <svg viewBox="0 0 36 36" className="absolute inset-0 -rotate-90" aria-hidden>
        <circle cx="18" cy="18" r="15.5" fill="none" stroke="#555" strokeWidth="3" />
        <circle cx="18" cy="18" r="15.5" fill="none" stroke={value > 85 ? '#d97757' : '#3b82f6'} strokeWidth="3" strokeLinecap="round" pathLength="100" strokeDasharray={`${value} 100`} opacity={value ? 1 : 0} />
      </svg>{value}
    </span>
  )
}

// One process, folded to a line; with children it opens to show them.
function Row({ icon, label, children }: { icon: ReactNode; label: string; children?: ReactNode }) {
  const line = <><span className="shrink-0">{icon}</span><span className="truncate">{label}</span></>
  if (!children) return <div className="flex items-center gap-3 text-zinc-500">{line}</div>
  return (
    <details className="group min-w-0 text-zinc-500">
      <summary className="flex cursor-pointer list-none items-center gap-3 hover:text-zinc-300 [&::-webkit-details-marker]:hidden">{line}<ChevronRight className="size-4 shrink-0 transition group-open:rotate-90" /></summary>
      <div className="mt-2 border-l border-white/10 pl-4 text-sm text-zinc-400">{children}</div>
    </details>
  )
}

function Log({ log }: { log: string[] }) {
  if (!log.length) return null
  return <Row icon={<Info className="size-5" />} label={log.length === 1 ? log[0].slice(6) : `${log.length} interruptions on the way`}>{log.map((l, i) => <p key={i} className="py-0.5">{l}</p>)}</Row>
}

function Searched({ web }: { web: Web }) {
  const n = web.sources?.length ?? 0
  return (
    <Row icon={<Globe className="size-5" />} label={`Searched the web${n ? `, used ${n} page${n === 1 ? '' : 's'}` : ': nothing useful'}`}>
      {web.queries.map((q) => <p key={q} className="py-0.5">Searched for “{q}”</p>)}
      <ol className="mt-1 space-y-1">{web.sources?.map((s, i) => <li key={s.url}>[{i + 1}] <a href={s.url} target="_blank" rel="noopener noreferrer" className="text-sky-300 underline underline-offset-2">{s.title}</a></li>)}</ol>
    </Row>
  )
}

// How sure the model says it is. It is its own estimate, not a measurement.
function Sure({ value, searched }: { value: number; searched: boolean }) {
  const [tone, hint] = value >= 80 ? ['bg-emerald-400', ''] : value >= 50 ? ['bg-amber-400', 'Check it if it matters.'] : ['bg-rose-400', searched ? 'Even after searching it isn\'t sure. Please check this.' : 'Please check this.']
  return (
    <p className="flex items-center gap-3 text-sm text-zinc-400" title="The model's own estimate of how likely its answer is right. It can be wrong about that too.">
      <span className="grid w-5 shrink-0 place-items-center"><span className={cx('size-2.5 rounded-full', tone)} /></span><span>{value}% sure{hint && `. ${hint}`}</span>
    </p>
  )
}

// "Read 141 tokens in 7s · wrote 112 tokens at 5.7 tokens/s · 52s in all"
function Stats({ text, by }: { text: string; by: string }) {
  const l = text.split(' · ')
  return <Row icon={<SquareTerminal className="size-5" />} label={`${by} worked for ${l.at(-1)!.replace(' in all', '')}`}>{l.slice(0, -1).map((x, i) => <p key={i} className="py-0.5">{x[0].toUpperCase() + x.slice(1)}</p>)}</Row>
}

// The line that says what is happening right now.
function Now({ children }: { children: ReactNode }) {
  return (
    <div role="status" className="flex items-center gap-3 text-[#d97757]">
      <span className="flex w-5 shrink-0 justify-center gap-1" aria-hidden><i className="size-1.5 animate-bounce rounded-full bg-current" /><i className="size-1.5 animate-bounce rounded-full bg-current [animation-delay:150ms]" /></span>
      <span className="min-w-0">{children}</span>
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


// An answer in the making. s is null until the M30 has the question and told us how far it is.
function Answer({ s, where }: { s: RunState | null; where: string }) {
  if (!s) return <Now>Sending your question to the M30…</Now>
  const { steps, live } = s
  const now = steps.at(-1)
  const hint = s.lost ? 'No connection to your M30 right now. This page connects again by itself, and the M30 goes on with the answer.'
    : s.note || (s.quiet < 20 ? '' : now?.k === 'connect' ? `${where} is busy or taking a short break to cool down. Your question is in line.` : `${where} is taking a short break (cooling down, or busy). It goes on by itself.`)
  const did = (x: Step) => ({
    compact: 'Shortened older messages', connect: `${where} took your question`, read: `Read your message${live.read ? ` (${live.read.toLocaleString()} tokens)` : ''}`,
    think: `Thought for ${secs(x)}s`, write: 'Wrote the answer', check: 'Checked how sure it is', search: 'Searched the web', rate: 'Rated its answer',
  })[x.k]
  const doing = now && {
    compact: 'The chat is full: shortening older messages…', connect: `Waiting for ${where}…`, read: `Reading your message…${live.pct !== undefined ? ` ${live.pct}%` : ''}`,
    think: 'Thinking…', write: 'Writing…', check: 'Checking how sure it is…', search: `Searching the web${s.web ? ` for “${s.web.queries[0]}”` : ''}…`, rate: 'Rating its answer…',
  }[now.k]
  const more = now && [now.k === 'think' && live.words ? `${live.words.toLocaleString()} words` : now.k === 'write' && live.tps ? `${live.tps.toFixed(1)} tokens/s` : '', `${secs(now)}s`].filter(Boolean).join(' · ')
  return <>
    {steps.slice(0, -1).filter((x) => x.k !== 'connect' || secs(x) > 5).map((x, i) => (
      <Row key={i} icon={x.k === 'think' ? <Brain className="size-5" /> : x.k === 'search' ? <Globe className="size-5" /> : <SquareTerminal className="size-5" />} label={x.k === 'think' ? did(x) : `${did(x)} · ${secs(x)}s`}>
        {x.k === 'think' && <div className="max-h-80 overflow-y-auto whitespace-pre-wrap">{s.think}</div>}
      </Row>))}
    <Log log={s.note ? s.log.slice(0, -1) : s.log} />
    {now?.k === 'think' && <Row icon={<Brain className="size-5" />} label={s.think.trim().split('\n').at(-1) || 'Thinking'}><div className="whitespace-pre-wrap">{s.think}</div></Row>}
    {s.content && <div><Md text={s.content} /></div>}
    <Now>{doing ?? 'Starting…'}{more && <span className="text-zinc-500"> · {more}</span>}</Now>
    {now?.k === 'read' && live.pct !== undefined && live.pct < 100 && <Progress value={live.pct} className="w-40" />}
    {hint && <p className="text-sm text-amber-200/80">{hint}{!s.lost && ' You can close this page.'}</p>}
  </>
}

// The chats kept in this browser, newest first: tap to switch. On touch screens the delete button always shows.
function ChatList({ chats, cur, pick, remove, touch }: { chats: Chat[]; cur: string | null; pick: (id: string) => void; remove: (id: string) => void; touch?: boolean }) {
  if (!chats.length) return <p className="p-3 text-sm text-zinc-500">No chats yet.</p>
  return <>{chats.map((c) => (
    <div key={c.id} className={cx('group flex items-center gap-1 rounded-2xl pl-3 text-sm', c.id === cur ? 'bg-white/10 text-white' : 'text-zinc-400 hover:bg-white/[0.05]')}>
      <button onClick={() => pick(c.id)} className="min-w-0 flex-1 cursor-pointer truncate py-2.5 text-left">{c.title}</button>
      {(c.busy || c.msgs?.at(-1)?.pending) && <Spinner className="size-3.5 shrink-0 text-violet-300" />}
      <IconButton label={`Delete chat: ${c.title}`} onClick={() => remove(c.id)} className={touch ? '' : 'opacity-0 group-hover:opacity-100 focus-visible:opacity-100'}><Trash2 className="size-4" /></IconButton>
    </div>
  ))}</>
}
