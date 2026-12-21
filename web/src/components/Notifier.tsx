import { AnimatePresence, motion } from 'motion/react'
import { Bell, X } from 'lucide-react'
import { useEffect, useRef, useState } from 'react'
import { useLocation, useNavigate } from 'react-router-dom'
import { api } from '../lib/api'

// A phone-style banner when a background task (a stock brief, a job search, a download, ...) finishes while you are on
// another page. Tapping it opens that page. The server only says which tasks are running (/api/activity); the banner
// appears when one this page saw running is no longer running.

type Task = { id: string; label: string; done: string; to: string; running: boolean }
type Banner = { key: number; title: string; to: string }

const SHOWN_MS = 10000
let next = 0

export default function Notifier() {
  const nav = useNavigate()
  const loc = useLocation()
  const here = useRef(loc.pathname)
  const was = useRef<Record<string, boolean>>({})
  const [items, setItems] = useState<Banner[]>([])
  useEffect(() => { here.current = loc.pathname }, [loc.pathname])

  const drop = (key: number) => setItems((l) => l.filter((b) => b.key !== key))
  const show = (title: string, to: string) => {
    const key = ++next
    setItems((l) => [...l.slice(-2), { key, title, to }])
    setTimeout(() => drop(key), SHOWN_MS)
  }
  // Pages can raise a banner themselves, e.g. a chat reply that finished after the page was closed.
  useEffect(() => {
    const on = (e: Event) => { const d = (e as CustomEvent<{ title: string; to: string }>).detail; if (here.current !== d.to) show(d.title, d.to) }
    window.addEventListener('m30:notify', on)
    return () => window.removeEventListener('m30:notify', on)
  }, []) // eslint-disable-line react-hooks/exhaustive-deps

  useEffect(() => {
    let off = false
    const poll = async () => {
      if (document.hidden) return
      let tasks: Task[]
      try { tasks = await api<Task[]>('/api/activity') } catch { return }
      if (off) return
      for (const t of tasks) {
        const onIt = t.to === '/' ? here.current === '/' : here.current === t.to || here.current.startsWith(t.to + '/')
        if (was.current[t.id] && !t.running && !onIt) {
          show(t.done, t.to)
        }
        was.current[t.id] = t.running
      }
    }
    poll()
    const timer = setInterval(poll, 8000)
    document.addEventListener('visibilitychange', poll)
    return () => { off = true; clearInterval(timer); document.removeEventListener('visibilitychange', poll) }
  }, [])

  return (
    <div className="pointer-events-none fixed inset-x-3 z-[60] mx-auto flex max-w-md flex-col gap-2" style={{ top: 'max(0.75rem, env(safe-area-inset-top))' }} aria-live="polite">
      <AnimatePresence>
        {items.map((b) => (
          <motion.div key={b.key} layout initial={{ y: -40, opacity: 0 }} animate={{ y: 0, opacity: 1 }} exit={{ y: -30, opacity: 0 }}
            className="glass pointer-events-auto flex items-center gap-3 rounded-2xl border border-white/10 bg-zinc-900/90 p-3 shadow-xl">
            <button type="button" onClick={() => { drop(b.key); nav(b.to) }} className="flex min-w-0 flex-1 cursor-pointer items-center gap-3 text-left">
              <span className="grid size-9 shrink-0 place-items-center rounded-xl bg-gradient-to-br from-violet-500 to-cyan-500"><Bell className="size-4" /></span>
              <span className="min-w-0">
                <span className="block text-[11px] uppercase tracking-wide text-zinc-500">M30 Cloud · now</span>
                <span className="block truncate text-sm font-medium">{b.title}</span>
              </span>
            </button>
            <button type="button" aria-label="Dismiss" onClick={() => drop(b.key)} className="cursor-pointer rounded-lg p-1.5 text-zinc-500 hover:text-white"><X className="size-4" /></button>
          </motion.div>
        ))}
      </AnimatePresence>
    </div>
  )
}
