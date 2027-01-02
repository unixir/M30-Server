import { AnimatePresence, motion } from 'motion/react'
import { Bot, Briefcase, CheckCircle2, Code2, GraduationCap, Cloud, Command, Film, FolderOpen, Image, LayoutDashboard, LogOut, Magnet, MoreHorizontal, PanelLeftClose, PanelLeftOpen, Search, Settings as Cog, Terminal, TrendingUp, TriangleAlert, X } from 'lucide-react'
import { createContext, useContext, useEffect, useMemo, useState, type ReactNode } from 'react'
import { BrowserRouter, Navigate, NavLink, Route, Routes, useLocation, useNavigate } from 'react-router-dom'
import Notifier from './components/Notifier'
import { cx, Progress, Spinner, Toaster } from './components/ui'
import { api, bytes, cancelUploads, clearUploads, resumeUploads, useUploads, type User } from './lib/api'
import { useNavTop } from './lib/device'
import { forgetAll } from './lib/photocache'
import Career from './pages/Career'
import Code from './pages/Code'
import Dashboard from './pages/Dashboard'
import HomeAI from './pages/HomeAI'
import Drive from './pages/Drive'
import JobHunter from './pages/JobHunter'
import Login from './pages/Login'
import Movies from './pages/Movies'
import Photos from './pages/Photos'
import Python from './pages/Python'
import Settings from './pages/Settings'
import Stocks from './pages/Stocks'
import Torrents from './pages/Torrents'

const UserCtx = createContext<{ user: User; logout: () => void } | null>(null)
export const useUser = () => useContext(UserCtx)!

const NAV = [
  { to: '/', label: 'Home', icon: LayoutDashboard },
  { to: '/drive', label: 'Drive', icon: FolderOpen },
  { to: '/photos', label: 'Photos', icon: Image },
  { to: '/movies', label: 'Movies', icon: Film },
  { to: '/torrents', label: 'Torrents', icon: Magnet },
  { to: '/jobs', label: 'Job Hunter', icon: Briefcase, admin: true },
  { to: '/stocks', label: 'Stocks', icon: TrendingUp, admin: true },
  { to: '/career', label: 'Career', icon: GraduationCap, admin: true },
  { to: '/python', label: 'Python', icon: Terminal, admin: true },
  { to: '/code', label: 'Code', icon: Code2, admin: true },
  { to: '/ai', label: 'UniSense-1', icon: Bot, admin: true },
  { to: '/settings', label: 'Settings', icon: Cog },
]

export default function App() {
  const [state, setState] = useState<{ setupNeeded: boolean; user: User | null } | null>(null)
  const refresh = () => api<{ setupNeeded: boolean; user: User | null }>('/api/auth/state').then(setState).catch(() => setState({ setupNeeded: false, user: null }))
  useEffect(() => {
    refresh()
    const onUnauth = () => setState((s) => (s ? { ...s, user: null } : s))
    window.addEventListener('m30:unauthorized', onUnauth)
    return () => window.removeEventListener('m30:unauthorized', onUnauth)
  }, [])
  const me = state?.user && !state.user.guest ? state.user.id : 0
  useEffect(() => { if (me) return resumeUploads(me) }, [me])

  return (
    <>
      <Backdrop />
      <Toaster />
      {!state ? (
        <div className="grid min-h-dvh place-items-center"><Spinner className="size-8" /></div>
      ) : !state.user ? (
        <Login setup={state.setupNeeded} onDone={refresh} />
      ) : (
        <UserCtx.Provider value={{ user: state.user, logout: () => { void forgetAll(); return api('/api/auth/logout', { method: 'POST' }).finally(refresh) } }}>
          <BrowserRouter>
            <Shell />
          </BrowserRouter>
        </UserCtx.Provider>
      )}
    </>
  )
}

function Backdrop() {
  return (
    <div aria-hidden className="pointer-events-none fixed inset-0 -z-10 overflow-hidden">
      <div className="blob absolute -left-40 -top-40 size-[38rem] rounded-full bg-violet-600/25 blur-[120px]" />
      <div className="blob absolute -right-40 top-1/3 size-[34rem] rounded-full bg-cyan-500/20 blur-[120px]" style={{ animationDelay: '-9s' }} />
      <div className="blob absolute bottom-[-12rem] left-1/3 size-[30rem] rounded-full bg-fuchsia-600/15 blur-[120px]" style={{ animationDelay: '-18s' }} />
      <div className="absolute inset-0 bg-[radial-gradient(rgba(255,255,255,0.05)_1px,transparent_1px)] [background-size:24px_24px] [mask-image:radial-gradient(ellipse_at_center,black,transparent_75%)]" />
    </div>
  )
}

function Shell() {
  const { user, logout } = useUser()
  const [palette, setPalette] = useState(false)
  const [more, setMore] = useState(false)
  // Focus mode: the side menu and the phone tab bar are hidden so the page gets the whole screen (kept per device).
  const [focus, setFocusState] = useState(() => { try { return localStorage.getItem('m30.focus') === '1' } catch { return false } })
  const setFocus = (v: boolean) => { setFocusState(v); try { localStorage.setItem('m30.focus', v ? '1' : '0') } catch { /* not kept */ } }
  const navTop = useNavTop() // the phone's tab bar at the top, a per-device setting
  const loc = useLocation()
  // Guests only get movies (the server refuses everything else anyway).
  const nav = (user.guest ? NAV.filter((n) => n.to === '/movies' || n.to === '/settings') : NAV).filter((n) => !('admin' in n) || user.admin)
  // The phone tab bar fits 5 slots: 4 tabs and "More" when there are more pages than that.
  const tabs = nav.length > 5 ? nav.slice(0, 4) : nav
  const extra = nav.length > 5 ? nav.slice(4) : []
  useEffect(() => setMore(false), [loc.pathname])
  const only = (el: ReactNode) => (user.guest ? <Navigate to="/movies" replace /> : el)
  useEffect(() => {
    const k = (e: KeyboardEvent) => {
      if ((e.metaKey || e.ctrlKey) && e.key.toLowerCase() === 'k') { e.preventDefault(); setPalette((p) => !p) }
    }
    window.addEventListener('keydown', k)
    return () => window.removeEventListener('keydown', k)
  }, [])

  return (
    <div className="flex min-h-dvh">
      {/* Desktop sidebar */}
      <aside className={cx('sticky top-0 hidden h-dvh w-64 shrink-0 flex-col p-4', !focus && 'md:flex')}>
        <div className="glass flex h-full flex-col rounded-3xl p-4">
          <div className="mb-8 flex items-center gap-3 px-2 pt-2">
            <div className="rounded-2xl bg-gradient-to-br from-violet-500 to-cyan-500 p-2 shadow-lg shadow-violet-500/30"><Cloud className="size-5" /></div>
            <div>
              <div className="font-bold leading-tight">M30 Cloud</div>
              <div className="text-xs text-zinc-500">your pocket server</div>
            </div>
          </div>
          {!user.guest && <button onClick={() => setPalette(true)} className="mb-4 flex items-center gap-2 rounded-2xl border border-white/10 bg-white/[0.04] px-3 py-2 text-sm text-zinc-400 hover:bg-white/[0.08] cursor-pointer">
            <Search className="size-4" /> Search… <kbd className="ml-auto flex items-center gap-0.5 rounded-md bg-white/10 px-1.5 text-[10px]"><Command className="size-3" />K</kbd>
          </button>}
          <nav className="flex flex-col gap-1">
            {nav.map(({ to, label, icon: Icon }) => (
              <NavLink key={to} to={to} end={to === '/'} className={({ isActive }) => cx('relative flex items-center gap-3 rounded-2xl px-3 py-2.5 text-sm font-medium transition', isActive ? 'text-white' : 'text-zinc-400 hover:text-zinc-100 hover:bg-white/[0.05]')}>
                {({ isActive }) => (
                  <>
                    {isActive && <motion.span layoutId="nav" className="absolute inset-0 rounded-2xl bg-gradient-to-r from-violet-500/25 to-cyan-500/15 border border-white/10" transition={{ type: 'spring', bounce: 0.2, duration: 0.5 }} />}
                    <Icon className="relative size-[18px]" /> <span className="relative">{label}</span>
                  </>
                )}
              </NavLink>
            ))}
          </nav>
          <div className="mt-auto flex items-center gap-3 rounded-2xl bg-white/[0.04] p-3">
            <div className="grid size-9 place-items-center rounded-xl bg-gradient-to-br from-fuchsia-500 to-violet-600 text-sm font-bold uppercase">{user.name[0]}</div>
            <div className="min-w-0 flex-1">
              <div className="truncate text-sm font-medium">{user.name}</div>
              <div className="text-xs text-zinc-500">{user.admin ? 'Admin' : user.guest ? 'Guest' : 'Member'}</div>
            </div>
            <button aria-label="Log out" title="Log out" onClick={logout} className="rounded-lg p-2 text-zinc-400 hover:bg-white/10 hover:text-white cursor-pointer"><LogOut className="size-4" /></button>
          </div>
        </div>
      </aside>

      {/* --up, --off, --down: for a page that fills a phone's whole screen (the chat): how far to move up, what the tab bar takes, how far to reach down */}
      <main className={cx('min-w-0 flex-1', focus ? '[--up:-1rem] [--off:0rem] [--down:-1.5rem] px-3 pb-6 pt-4 [--gut:0.75rem] md:px-5 md:[--gut:1.25rem]' : navTop ? '[--up:0rem] [--off:6rem] [--down:-2.5rem] px-4 pb-10 pt-24 [--gut:1rem] md:px-8 md:pt-8 md:[--gut:2rem]' : '[--up:-1.5rem] [--off:5.75rem] [--down:-1.25rem] px-4 pb-28 pt-6 [--gut:1rem] md:px-8 md:pb-10 md:pt-8 md:[--gut:2rem]')}>
        <AnimatePresence mode="wait">
          <motion.div key={loc.pathname} initial={{ opacity: 0, y: 8 }} animate={{ opacity: 1, y: 0 }} exit={{ opacity: 0, y: -8 }} transition={{ duration: 0.18 }}>
            <Routes location={loc}>
              <Route path="/" element={only(<Dashboard />)} />
              <Route path="/drive/*" element={only(<Drive />)} />
              <Route path="/photos" element={only(<Photos />)} />
              <Route path="/movies" element={<Movies />} />
              <Route path="/torrents" element={only(<Torrents />)} />
              <Route path="/jobs" element={only(<JobHunter />)} />
              <Route path="/stocks" element={only(<Stocks />)} />
              <Route path="/career" element={only(<Career />)} />
              <Route path="/python/*" element={only(<Python />)} />
              <Route path="/code" element={only(<Code />)} />
              <Route path="/ai" element={only(<HomeAI />)} />
              <Route path="/settings" element={<Settings />} />
            </Routes>
          </motion.div>
        </AnimatePresence>
      </main>

      {/* A thin tab on the left edge hides or shows the menus */}
      <button type="button" onClick={() => setFocus(!focus)} aria-pressed={focus} aria-label={focus ? 'Show the menus' : 'Hide the menus to use the whole screen'} title={focus ? 'Show the menus' : 'Hide the menus: use the whole screen'}
        className="fixed left-0 top-1/2 z-50 grid h-14 w-6 -translate-y-1/2 cursor-pointer place-items-center rounded-r-xl border border-l-0 border-white/10 bg-zinc-900/80 text-zinc-400 backdrop-blur hover:text-white">
        {focus ? <PanelLeftOpen className="size-4" /> : <PanelLeftClose className="size-4" />}
      </button>

      {/* Mobile tab bar */}
      <nav className={cx('glass fixed inset-x-3 z-40 flex justify-around rounded-3xl bg-zinc-900/70 px-2 py-2 md:hidden', navTop ? 'top-3' : 'bottom-3', focus && '!hidden')} style={navTop ? { marginTop: 'env(safe-area-inset-top)' } : { paddingBottom: 'max(0.5rem, env(safe-area-inset-bottom))' }}>
        {tabs.map(({ to, label, icon: Icon }) => (
          <NavLink key={to} to={to} end={to === '/'} className={({ isActive }) => cx('flex flex-col items-center gap-0.5 rounded-2xl px-2 py-1 text-[10px] font-medium', isActive ? 'text-violet-300' : 'text-zinc-500')}>
            <Icon className="size-5" />{label}
          </NavLink>
        ))}
        {extra.length > 0 && (
          <button onClick={() => setMore((m) => !m)} aria-expanded={more} className={cx('flex cursor-pointer flex-col items-center gap-0.5 rounded-2xl px-2 py-1 text-[10px] font-medium', more || extra.some((n) => loc.pathname.startsWith(n.to)) ? 'text-violet-300' : 'text-zinc-500')}>
            <MoreHorizontal className="size-5" />More
          </button>
        )}
      </nav>
      {more && !focus && (
        <div className={cx('glass fixed right-3 z-40 flex min-w-44 flex-col gap-1 rounded-3xl bg-zinc-900/90 p-2 md:hidden', navTop ? 'top-24' : 'bottom-24')}>
          {extra.map(({ to, label, icon: Icon }) => (
            <NavLink key={to} to={to} className={({ isActive }) => cx('flex items-center gap-3 rounded-2xl px-3 py-2.5 text-sm font-medium', isActive ? 'bg-white/10 text-violet-300' : 'text-zinc-300')}>
              <Icon className="size-5" />{label}
            </NavLink>
          ))}
        </div>
      )}

      <UploadTray top={navTop} />
      <Notifier />
      {!user.guest && <Palette open={palette} onClose={() => setPalette(false)} />}
    </div>
  )
}

function UploadTray({ top }: { top: boolean }) {
  const list = useUploads()
  if (!list.length) return null
  const active = list.filter((u) => u.state === 'uploading')
  const total = list.reduce((a, u) => a + u.size, 0) || 1
  const sent = list.reduce((a, u) => a + (u.state === 'uploading' ? u.sent : u.size), 0)
  return (
    <motion.div initial={{ y: 40, opacity: 0 }} animate={{ y: 0, opacity: 1 }} className={cx('glass fixed left-4 z-40 w-80 rounded-3xl bg-zinc-900/80 p-4 md:bottom-6 md:left-auto md:right-6', top ? 'bottom-4' : 'bottom-24')}>
      <div className="mb-2 flex items-center justify-between text-sm font-medium">
        {active.length ? <span>Uploading {active.length} file{active.length > 1 ? 's' : ''}…</span> : <span className="flex items-center gap-2"><CheckCircle2 className="size-4 text-emerald-400" />Uploads finished</span>}
        {active.length
          ? <button onClick={cancelUploads} className="-my-2 -mr-2 cursor-pointer rounded-xl px-3 py-2 text-rose-300 hover:bg-white/10 hover:text-rose-200">Cancel</button>
          : <button aria-label="Dismiss" onClick={clearUploads} className="cursor-pointer text-zinc-400 hover:text-white"><X className="size-4" /></button>}
      </div>
      <Progress value={sent / total} />
      <div className="mt-2 max-h-32 space-y-1 overflow-auto text-xs text-zinc-400">
        {list.slice(-6).map((u) => (
          <div key={u.id} className="flex items-center gap-2">
            {u.state === 'error' ? <TriangleAlert className="size-3 text-rose-400" /> : u.state === 'done' ? <CheckCircle2 className="size-3 text-emerald-400" /> : <Spinner className="size-3" />}
            <span className="truncate">{u.name}</span>
            <span className="ml-auto shrink-0">{u.state === 'error' ? u.error : bytes(u.size)}</span>
          </div>
        ))}
      </div>
    </motion.div>
  )
}

function Palette({ open, onClose }: { open: boolean; onClose: () => void }) {
  const nav = useNavigate()
  const { user } = useUser()
  const [q, setQ] = useState('')
  const [sel, setSel] = useState(0)
  const items = useMemo(() => {
    const all: { label: string; hint: string; icon: ReactNode; run: () => void }[] = [
      ...NAV.filter((n) => !('admin' in n) || user.admin).map((n) => ({ label: n.label, hint: 'Go to', icon: <n.icon className="size-4" />, run: () => nav(n.to) })),
      { label: 'Add magnet link', hint: 'Torrents', icon: <Magnet className="size-4" />, run: () => nav('/torrents?add=1') },
      { label: 'Upload to Drive', hint: 'Drive', icon: <FolderOpen className="size-4" />, run: () => nav('/drive?upload=1') },
      ...(q.length > 1 ? [{ label: `Search files for “${q}”`, hint: 'Drive', icon: <Search className="size-4" />, run: () => nav(`/drive?q=${encodeURIComponent(q)}`) }] : []),
    ]
    return all.filter((i) => i.label.toLowerCase().includes(q.toLowerCase()) || i.label.startsWith('Search files'))
  }, [q, nav, user.admin])
  useEffect(() => { if (open) { setQ(''); setSel(0) } }, [open])
  const run = (i: number) => { items[i]?.run(); onClose() }
  return (
    <AnimatePresence>
      {open && (
        <motion.div className="fixed inset-0 z-50 flex items-start justify-center bg-black/50 p-4 pt-[15vh] backdrop-blur-sm" initial={{ opacity: 0 }} animate={{ opacity: 1 }} exit={{ opacity: 0 }} onMouseDown={onClose}>
          <motion.div role="dialog" aria-label="Command palette" className="glass w-full max-w-lg overflow-hidden rounded-3xl bg-zinc-900/85" initial={{ scale: 0.96, y: -10 }} animate={{ scale: 1, y: 0 }} onMouseDown={(e) => e.stopPropagation()}>
            <div className="flex items-center gap-3 border-b border-white/10 px-4">
              <Search className="size-4 text-zinc-500" />
              <input autoFocus value={q} onChange={(e) => { setQ(e.target.value); setSel(0) }} placeholder="Type a command or search…" aria-label="Command"
                onKeyDown={(e) => {
                  if (e.key === 'ArrowDown') { e.preventDefault(); setSel((s) => Math.min(items.length - 1, s + 1)) }
                  if (e.key === 'ArrowUp') { e.preventDefault(); setSel((s) => Math.max(0, s - 1)) }
                  if (e.key === 'Enter') run(sel)
                  if (e.key === 'Escape') onClose()
                }}
                className="h-14 flex-1 bg-transparent text-sm outline-none placeholder:text-zinc-500" />
            </div>
            <ul className="max-h-80 overflow-auto p-2" role="listbox">
              {items.map((it, i) => (
                <li key={it.label} role="option" aria-selected={i === sel} onMouseEnter={() => setSel(i)} onClick={() => run(i)}
                  className={cx('flex cursor-pointer items-center gap-3 rounded-2xl px-3 py-2.5 text-sm', i === sel && 'bg-white/10')}>
                  <span className="text-violet-300">{it.icon}</span>{it.label}<span className="ml-auto text-xs text-zinc-500">{it.hint}</span>
                </li>
              ))}
            </ul>
          </motion.div>
        </motion.div>
      )}
    </AnimatePresence>
  )
}
