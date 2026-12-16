import type { US1 } from '../lib/api'
import { AnimatePresence, motion } from 'motion/react'
import { Loader2, X } from 'lucide-react'
import { useEffect, useState, useSyncExternalStore, type ButtonHTMLAttributes, type InputHTMLAttributes, type ReactNode } from 'react'

const cx = (...c: (string | false | undefined | null)[]) => c.filter(Boolean).join(' ')
export { cx }

export function Card({ className, children, ...rest }: { className?: string; children: ReactNode } & React.HTMLAttributes<HTMLDivElement>) {
  return <div className={cx('glass rounded-3xl', className)} {...rest}>{children}</div>
}

type BtnProps = ButtonHTMLAttributes<HTMLButtonElement> & { variant?: 'primary' | 'ghost' | 'danger'; loading?: boolean; icon?: ReactNode }
export function Button({ variant = 'ghost', loading, icon, className, children, disabled, ...rest }: BtnProps) {
  return (
    <button
      disabled={disabled || loading}
      className={cx(
        'inline-flex items-center justify-center gap-2 rounded-2xl px-4 h-10 text-sm font-medium transition-all active:scale-[0.97] disabled:opacity-50 disabled:pointer-events-none cursor-pointer focus-visible:outline-2 focus-visible:outline-violet-400',
        variant === 'primary' && 'bg-gradient-to-r from-violet-500 to-cyan-500 text-white shadow-lg shadow-violet-500/25 hover:brightness-110',
        variant === 'ghost' && 'bg-white/[0.06] hover:bg-white/[0.12] text-zinc-100 border border-white/[0.08]',
        variant === 'danger' && 'bg-rose-500/15 hover:bg-rose-500/25 text-rose-300 border border-rose-500/20',
        className,
      )}
      {...rest}
    >
      {loading ? <Loader2 className="size-4 animate-spin" /> : icon}
      {children}
    </button>
  )
}

export function IconButton({ label, className, children, ...rest }: ButtonHTMLAttributes<HTMLButtonElement> & { label: string }) {
  return (
    <button
      aria-label={label}
      title={label}
      className={cx('inline-flex size-9 items-center justify-center rounded-xl text-zinc-300 hover:text-white hover:bg-white/10 transition cursor-pointer focus-visible:outline-2 focus-visible:outline-violet-400', className)}
      {...rest}
    >
      {children}
    </button>
  )
}

export function Input({ className, ...rest }: InputHTMLAttributes<HTMLInputElement> & { ref?: React.Ref<HTMLInputElement> }) {
  return (
    <input
      className={cx('h-11 w-full rounded-2xl bg-white/[0.05] border border-white/10 px-4 text-sm placeholder:text-zinc-500 outline-none focus:border-violet-400/60 focus:bg-white/[0.08] transition', className)}
      {...rest}
    />
  )
}

export function Spinner({ className }: { className?: string }) {
  return <Loader2 className={cx('size-6 animate-spin text-violet-300', className)} />
}

export function Progress({ value, className }: { value: number; className?: string }) {
  return (
    <div className={cx('h-1.5 w-full overflow-hidden rounded-full bg-white/10', className)} role="progressbar" aria-valuenow={Math.round(value * 100)}>
      <motion.div className="h-full rounded-full bg-gradient-to-r from-violet-500 to-cyan-400" animate={{ width: `${Math.min(100, value * 100)}%` }} transition={{ ease: 'easeOut' }} />
    </div>
  )
}

export function Modal({ open, onClose, title, children, wide }: { open: boolean; onClose: () => void; title?: string; children: ReactNode; wide?: boolean }) {
  useEffect(() => {
    if (!open) return
    const k = (e: KeyboardEvent) => e.key === 'Escape' && onClose()
    window.addEventListener('keydown', k)
    return () => window.removeEventListener('keydown', k)
  }, [open, onClose])
  return (
    <AnimatePresence>
      {open && (
        <motion.div className="fixed inset-0 z-50 flex items-center justify-center p-4 bg-black/60 backdrop-blur-sm" initial={{ opacity: 0 }} animate={{ opacity: 1 }} exit={{ opacity: 0 }} onMouseDown={onClose}>
          <motion.div
            role="dialog" aria-modal="true" aria-label={title}
            className={cx('glass bg-zinc-900/80 rounded-3xl w-full p-6 max-h-full overflow-y-auto', /* tall content (folder lists) scrolls instead of hiding the buttons */ wide ? 'max-w-5xl' : 'max-w-md')}
            initial={{ scale: 0.95, y: 10 }} animate={{ scale: 1, y: 0 }} exit={{ scale: 0.95, y: 10 }}
            onMouseDown={(e) => e.stopPropagation()}
          >
            {title && (
              <div className="mb-4 flex items-center justify-between">
                <h2 className="text-lg font-semibold">{title}</h2>
                <IconButton label="Close" onClick={onClose}><X className="size-4" /></IconButton>
              </div>
            )}
            {children}
          </motion.div>
        </motion.div>
      )}
    </AnimatePresence>
  )
}

export function Empty({ icon, title, children }: { icon: ReactNode; title: string; children?: ReactNode }) {
  return (
    <div className="flex flex-col items-center justify-center py-20 text-center">
      <div className="mb-4 rounded-3xl bg-gradient-to-br from-violet-500/20 to-cyan-500/20 p-5 text-violet-200">{icon}</div>
      <h3 className="text-lg font-semibold">{title}</h3>
      {children && <div className="mt-2 max-w-md text-sm text-zinc-400">{children}</div>}
    </div>
  )
}

export function PageHeader({ title, subtitle, children }: { title: string; subtitle?: ReactNode; children?: ReactNode }) {
  return (
    <div className="mb-6 flex flex-wrap items-end justify-between gap-4">
      <div>
        <h1 className="text-3xl font-bold tracking-tight">{title}</h1>
        {subtitle && <p className="mt-1 text-sm text-zinc-400">{subtitle}</p>}
      </div>
      <div className="flex flex-wrap items-center gap-2">{children}</div>
    </div>
  )
}

/** A small prompt dialog returning the typed value. */
export function PromptModal({ open, title, initial = '', label, onSubmit, onClose }: { open: boolean; title: string; initial?: string; label: string; onSubmit: (v: string) => void; onClose: () => void }) {
  const [v, setV] = useState(initial)
  useEffect(() => setV(initial), [initial, open])
  return (
    <Modal open={open} onClose={onClose} title={title}>
      <form onSubmit={(e) => { e.preventDefault(); if (v.trim()) onSubmit(v.trim()) }} className="space-y-4">
        <Input autoFocus aria-label={label} placeholder={label} value={v} onChange={(e) => setV(e.target.value)} />
        <div className="flex justify-end gap-2">
          <Button type="button" onClick={onClose}>Cancel</Button>
          <Button type="submit" variant="primary">Save</Button>
        </div>
      </form>
    </Modal>
  )
}

// ---------- toasts ----------
type Toast = { id: number; text: string; tone: 'ok' | 'err' }
let toasts: Toast[] = []
const tl = new Set<() => void>()
let tid = 1
export function toast(text: string, tone: 'ok' | 'err' = 'ok') {
  const t = { id: tid++, text, tone }
  toasts = [...toasts, t]
  tl.forEach((l) => l())
  setTimeout(() => { toasts = toasts.filter((x) => x.id !== t.id); tl.forEach((l) => l()) }, 3500)
}
export function Toaster() {
  const list = useSyncExternalStore((l) => { tl.add(l); return () => tl.delete(l) }, () => toasts)
  return (
    <div className="fixed bottom-24 md:bottom-6 right-4 z-[60] flex flex-col gap-2" aria-live="polite">
      <AnimatePresence>
        {list.map((t) => (
          <motion.div key={t.id} initial={{ opacity: 0, x: 40 }} animate={{ opacity: 1, x: 0 }} exit={{ opacity: 0, x: 40 }}
            className={cx('glass bg-zinc-900/80 rounded-2xl px-4 py-3 text-sm', t.tone === 'err' ? 'text-rose-300' : 'text-zinc-100')}>
            {t.text}
          </motion.div>
        ))}
      </AnimatePresence>
    </div>
  )
}

export async function copy(text: string, what = 'Copied') {
  try {
    await navigator.clipboard.writeText(text)
    toast(`${what} to clipboard`)
  } catch {
    window.prompt('Copy this:', text) // clipboard API needs HTTPS; fall back on plain HTTP
  }
}

/** UniSense-1's availability as a small pill. */
export function US1Badge({ h }: { h: US1 }) {
  const [dot, text] = { checking: ['bg-zinc-500', 'Checking US-1…'], ok: ['bg-emerald-400', 'US-1 online'], loading: ['bg-amber-400', 'US-1 loading'], off: ['bg-rose-400', 'US-1 offline'], none: ['bg-zinc-600', 'US-1 not set up'] }[h]
  return <span className="flex w-fit items-center gap-2 rounded-2xl bg-white/[0.06] px-3 py-2 text-sm text-zinc-300"><span className={cx('size-2 rounded-full', dot)} />{text}</span>
}

// Just enough markdown for chat answers: ``` blocks, `code` and **bold**. No HTML is ever injected.
export function Md({ text }: { text: string }) {
  return <>{text.split('```').map((part, i) => i % 2
    ? <pre key={i} className="my-2 overflow-x-auto rounded-xl bg-black/40 p-3 text-xs"><code>{part.replace(/^[\w+#.-]*\n/, '')}</code></pre>
    : <span key={i} className="whitespace-pre-wrap">{inline(part)}</span>)}</>
}
function inline(s: string): ReactNode[] {
  return s.split(/(`[^`\n]+`|\*\*[^*\n]+\*\*)/).map((p, i) =>
    p.length > 2 && p[0] === '`' ? <code key={i} className="rounded bg-white/10 px-1 text-[0.9em]">{p.slice(1, -1)}</code>
      : p.length > 4 && p.startsWith('**') ? <strong key={i}>{p.slice(2, -2)}</strong> : p)
}
