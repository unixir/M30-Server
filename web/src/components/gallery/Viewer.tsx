import { AnimatePresence, motion, useReducedMotion } from 'motion/react'
import { ChevronLeft, ChevronRight, Download, EyeOff, FolderPlus, Heart, Info, RotateCcw, Trash2, X } from 'lucide-react'
import { lazy, Suspense, useCallback, useEffect, useRef, useState } from 'react'
import { createPortal } from 'react-dom'
import { api, bytes, duration } from '../../lib/api'
import { download, type Item, type Source } from '../../lib/gallery'
import { photo } from '../../lib/photocache'
import { cx, IconButton, Spinner } from '../ui'
import { Photo } from './Photo'

const MapView = lazy(() => import('./MapView'))
type Details = { size: number; width: number; height: number; camera: string; seconds: number; lat?: number; lon?: number }
export type Act = 'fav' | 'add' | 'hide' | 'delete' | 'restore' | 'unhide' | 'purge'

export function Viewer(props: { items: Item[]; index?: number; setIndex: (i?: number) => void; source: Source; act: (a: Act, p: Item) => void; paused: boolean }) {
  return createPortal(<AnimatePresence>{props.index !== undefined && props.items[props.index] && <Open key="viewer" {...props} index={props.index} />}</AnimatePresence>, document.body)
}

/** The place of a photo in the grid, as a start or end for the opening animation. */
function spot(id: number) {
  const r = document.querySelector(`[data-id="${id}"]`)?.getBoundingClientRect()
  if (!r || r.bottom < 0 || r.top > innerHeight) return { opacity: 0, scale: 0.9 }
  return { opacity: 0.3, scale: Math.max(r.width / innerWidth, 0.08), x: r.left + r.width / 2 - innerWidth / 2, y: r.top + r.height / 2 - innerHeight / 2 }
}

function Open({ items, index, setIndex, source, act, paused }: Parameters<typeof Viewer>[0] & { index: number }) {
  const p = items[index]
  const calm = useReducedMotion()
  const [bars, setBars] = useState(true)
  const [info, setInfo] = useState(false)
  const stage = useRef<HTMLDivElement>(null), pic = useRef<HTMLDivElement>(null)
  const g = useRef({ ptr: new Map<number, { x: number; y: number }>(), s: 1, x: 0, y: 0, s0: 1, x0: 0, y0: 0, d0: 0, mx: 0, my: 0, sx: 0, sy: 0, t: 0, way: '', tap: 0, tapTimer: 0 })
  const can = (c: Source['can'][number]) => source.can.includes(c)
  const close = useCallback(() => setIndex(undefined), [setIndex])
  const step = useCallback((d: number) => setIndex(Math.max(0, Math.min(items.length - 1, index + d))), [index, items.length, setIndex])

  const [zoomed, setZoomed] = useState<number>() // this photo was enlarged: now the original is worth its megabytes
  const place = (smooth = false) => {
    const el = pic.current, { x, y, s } = g.current
    if (!el) return
    el.style.transition = smooth && !calm ? 'transform .2s ease-out' : ''
    el.style.transform = `translate(${x}px, ${y}px) scale(${s})`
    if (s > 1.1) setZoomed(p.id)
  }
  const reset = (smooth = false) => { Object.assign(g.current, { s: 1, x: 0, y: 0 }); place(smooth) }
  useEffect(() => { reset(); stage.current?.focus() }, [p.id]) // eslint-disable-line react-hooks/exhaustive-deps
  useEffect(() => { // the neighbours, so that a swipe shows them at once
    for (const n of [items[index + 1], items[index - 1]]) if (n?.kind === 'image') void photo(source.pic(n, 'small')).then((u) => { const i = new Image(); i.onload = i.onerror = () => URL.revokeObjectURL(u); i.src = u })
  }, [index, items, source])
  useEffect(() => {
    const old = document.body.style.overflow
    document.body.style.overflow = 'hidden'
    return () => { document.body.style.overflow = old }
  }, [])
  useEffect(() => {
    if (paused) return // a dialog is open on top
    const k = (e: KeyboardEvent) => {
      if (e.key === 'ArrowRight') step(1)
      else if (e.key === 'ArrowLeft') step(-1)
      else if (e.key === 'Escape') { if (info) setInfo(false); else close() }
    }
    window.addEventListener('keydown', k)
    return () => window.removeEventListener('keydown', k)
  }, [step, close, info, paused])

  // Coordinates from the middle of the stage: zooming keeps the point under the fingers where it is.
  const mid = (x: number, y: number) => { const r = stage.current!.getBoundingClientRect(); return [x - r.left - r.width / 2, y - r.top - r.height / 2] }
  const zoom = (s: number, x: number, y: number) => {
    const c = g.current, k = s / c.s
    Object.assign(c, s <= 1 ? { s: 1, x: 0, y: 0 } : { s, x: x - (x - c.x) * k, y: y - (y - c.y) * k })
  }
  const down = (e: React.PointerEvent) => {
    const c = g.current, t = e.target as HTMLElement
    if (t.closest('button,a')) return
    if (t instanceof HTMLVideoElement) {
      const r = t.getBoundingClientRect()
      if (e.clientY > r.bottom - Math.max(60, r.height / 4)) return // the video's own controls
    } else stage.current?.setPointerCapture(e.pointerId)
    c.ptr.set(e.pointerId, { x: e.clientX, y: e.clientY })
    Object.assign(c, { sx: e.clientX, sy: e.clientY, x0: c.x, y0: c.y, t: e.timeStamp, way: c.ptr.size === 1 ? '' : 'pinch' })
    if (c.ptr.size === 2) {
      const [a, b] = [...c.ptr.values()]
      const [mx, my] = mid((a.x + b.x) / 2, (a.y + b.y) / 2)
      Object.assign(c, { d0: Math.hypot(a.x - b.x, a.y - b.y), s0: c.s, mx, my })
    }
  }
  const move = (e: React.PointerEvent) => {
    const c = g.current
    if (!c.ptr.has(e.pointerId)) return
    c.ptr.set(e.pointerId, { x: e.clientX, y: e.clientY })
    if (c.ptr.size === 2) {
      const [a, b] = [...c.ptr.values()], [mx, my] = mid((a.x + b.x) / 2, (a.y + b.y) / 2)
      const s = Math.min(6, Math.max(0.8, (c.s0 * Math.hypot(a.x - b.x, a.y - b.y)) / c.d0)), k = s / c.s0
      Object.assign(c, { s, x: mx - (c.mx - c.x0) * k, y: my - (c.my - c.y0) * k })
      return place()
    }
    const dx = e.clientX - c.sx, dy = e.clientY - c.sy
    if (c.way === 'pinch') return
    if (!c.way && Math.hypot(dx, dy) > 8) c.way = c.s > 1 ? 'pan' : Math.abs(dx) > Math.abs(dy) ? 'side' : 'updown'
    if (c.way === 'pan') Object.assign(c, { x: c.x0 + dx, y: c.y0 + dy })
    if (c.way === 'side') c.x = dx
    if (c.way === 'updown') c.y = Math.max(dy, -80)
    if (c.way) place()
  }
  const up = (e: React.PointerEvent) => {
    const c = g.current
    if (!c.ptr.delete(e.pointerId) || c.ptr.size) return
    const dx = e.clientX - c.sx, dy = e.clientY - c.sy, fast = e.timeStamp - c.t < 250
    if (e.type === 'pointercancel') return reset(true)
    if (c.way === 'side' && Math.abs(dx) > (fast ? 30 : 90)) {
      const to = index + (dx < 0 ? 1 : -1)
      if (to >= 0 && to < items.length) return setIndex(to)
    }
    if (c.way === 'updown' && dy > 90) return close()
    if (c.way === 'updown' && dy < -50 && can('info')) setInfo(true)
    if (!c.way && fast && !(e.target instanceof HTMLVideoElement)) {
      clearTimeout(c.tapTimer)
      if (e.timeStamp - c.tap < 300) {
        const [x, y] = mid(e.clientX, e.clientY)
        c.tap = 0
        zoom(c.s > 1 ? 1 : 2.5, x, y)
        return place(true)
      }
      c.tap = e.timeStamp
      c.tapTimer = window.setTimeout(() => setBars((b) => !b), 300)
      return
    }
    if (c.s <= 1.02 || c.way === 'side' || c.way === 'updown') reset(true)
  }
  const wheel = (e: React.WheelEvent) => {
    if (p.kind === 'video') return
    const [x, y] = mid(e.clientX, e.clientY)
    zoom(Math.min(6, g.current.s * (e.deltaY < 0 ? 1.2 : 1 / 1.2)), x, y)
    place()
  }

  const d = new Date(p.taken * 1000)
  const bar = cx('absolute inset-x-0 z-10 transition duration-200', !bars && 'pointer-events-none opacity-0')
  const near = items.slice(Math.max(0, index - 12), index + 13)
  return (
    <motion.div role="dialog" aria-modal="true" aria-label="Photo viewer" className="fixed inset-0 z-50 overflow-hidden bg-black"
      initial={{ opacity: 0 }} animate={{ opacity: 1 }} exit={{ opacity: 0 }} transition={{ duration: calm ? 0 : 0.2 }}>
      <div ref={stage} tabIndex={-1} className="absolute inset-0 touch-none select-none outline-none" onPointerDown={down} onPointerMove={move} onPointerUp={up} onPointerCancel={up} onWheel={wheel}>
        <motion.div className="size-full" initial={calm ? false : spot(p.id)} animate={{ opacity: 1, scale: 1, x: 0, y: 0 }} variants={{ out: () => (calm ? {} : spot(p.id)) }} exit="out" transition={{ type: 'spring', bounce: 0, duration: 0.3 }}>
          <div ref={pic} className="flex size-full items-center justify-center will-change-transform">
            {p.kind === 'video'
              ? <video key={p.id} src={source.pic(p, 'view')} poster={source.pic(p, 'thumb')} controls autoPlay playsInline className="max-h-full max-w-full" />
              : <Picture key={p.id} thumb={source.pic(p, 'thumb')} small={source.pic(p, 'small')} full={zoomed === p.id && source.pic(p, 'view') !== source.pic(p, 'small') ? source.pic(p, 'view') : undefined} alt={`Photo of ${d.toLocaleDateString(undefined, { dateStyle: 'long' })}`} />}
          </div>
        </motion.div>
        {index > 0 && <IconButton label="Previous" onClick={() => step(-1)} className="absolute left-3 top-1/2 z-10 hidden size-11 bg-black/40 md:inline-flex"><ChevronLeft className="size-6" /></IconButton>}
        {index < items.length - 1 && <IconButton label="Next" onClick={() => step(1)} className="absolute right-3 top-1/2 z-10 hidden size-11 bg-black/40 md:inline-flex"><ChevronRight className="size-6" /></IconButton>}
      </div>

      <div className={cx(bar, 'top-0 flex items-center justify-between bg-black/50 px-3 pb-2 pt-[max(0.5rem,env(safe-area-inset-top))] backdrop-blur-xl')}>
        <IconButton label="Close" onClick={close}><X className="size-5" /></IconButton>
        <div className="text-center leading-tight">
          <div className="font-semibold">{d.toLocaleDateString(undefined, { day: 'numeric', month: 'long', year: 'numeric' })}</div>
          <div className="text-xs text-zinc-400">{d.toLocaleTimeString(undefined, { timeStyle: 'short' })}{p.by && !p.mine ? ` · from ${p.by}` : ''}</div>
        </div>
        <a href={download(source, p)} download aria-label="Download" title="Download" className="inline-flex size-9 items-center justify-center rounded-xl text-zinc-300 hover:bg-white/10"><Download className="size-5" /></a>
      </div>

      <div className={cx(bar, 'bottom-0 bg-black/50 pb-[max(0.5rem,env(safe-area-inset-bottom))] backdrop-blur-xl')}>
        <div className="flex h-12 items-center justify-center gap-[2px] overflow-hidden py-1" aria-hidden>
          {near.map((n) => (
            <button key={n.id} tabIndex={-1} onClick={() => setIndex(items.indexOf(n))} className={cx('h-10 shrink-0 cursor-pointer overflow-hidden rounded-sm transition-all', n === p ? 'mx-2 w-10' : 'w-6 opacity-70')}>
              <Photo src={source.pic(n, 'thumb')} alt="" className="size-full object-cover" />
            </button>
          ))}
        </div>
        <div className="flex items-center justify-around px-4 pt-1">
          {can('fav') && <IconButton label={p.fav ? 'Remove from favourites' : 'Favourite'} onClick={() => act('fav', p)} className="size-11"><Heart className="size-6" fill={p.fav ? 'currentColor' : 'none'} /></IconButton>}
          {can('add') && p.mine !== false && <IconButton label="Add to a collection" onClick={() => act('add', p)} className="size-11"><FolderPlus className="size-6" /></IconButton>}
          {can('info') && <IconButton label="Details" aria-expanded={info} onClick={() => setInfo((i) => !i)} className="size-11"><Info className="size-6" /></IconButton>}
          {can('hide') && <IconButton label="Hide" onClick={() => act('hide', p)} className="size-11"><EyeOff className="size-6" /></IconButton>}
          {can('restore') && <IconButton label="Restore" onClick={() => act('restore', p)} className="size-11"><RotateCcw className="size-6" /></IconButton>}
          {can('unhide') && <IconButton label="Show in the library again" onClick={() => act('unhide', p)} className="size-11"><RotateCcw className="size-6" /></IconButton>}
          {(can('delete') || can('purge')) && <IconButton label={can('purge') ? 'Delete forever' : 'Delete'} onClick={() => act(can('purge') ? 'purge' : 'delete', p)} className="size-11"><Trash2 className="size-6" /></IconButton>}
        </div>
      </div>
      <AnimatePresence>{info && <InfoPanel key="info" p={p} calm={!!calm} onClose={() => setInfo(false)} />}</AnimatePresence>
    </motion.div>
  )
}

/** Shows the small picture until the large one is there. */
function Picture({ thumb, small, full, alt }: { thumb: string; small: string; full?: string; alt: string }) {
  const [state, set] = useState<'wait' | 'ok' | 'err'>('wait')
  const [big, setBig] = useState(false) // it was made smaller: fill the screen as the original would, and there is more to load
  const [sharp, setSharp] = useState(false)
  return (
    <div className="relative flex size-full items-center justify-center">
      {state !== 'ok' && <Photo src={thumb} alt="" draggable={false} className="absolute size-full object-contain blur-[2px]" />}
      {state === 'err' && <span className="absolute rounded-full bg-black/70 px-4 py-2 text-sm">This photo can't be loaded right now</span>}
      <Photo src={small} alt={alt} draggable={false} onLoad={(e) => { set('ok'); setBig(Math.max(e.currentTarget.naturalWidth, e.currentTarget.naturalHeight) >= 2048) }} onError={() => set('err')} className={cx('relative object-contain', big ? 'size-full' : 'max-h-full max-w-full', state !== 'ok' && 'opacity-0')} />
      {big && full && <Photo src={full} alt="" draggable={false} onLoad={() => setSharp(true)} className={cx('absolute size-full object-contain', !sharp && 'opacity-0')} />}
    </div>
  )
}

function InfoPanel({ p, calm, onClose }: { p: Item; calm: boolean; onClose: () => void }) {
  const [d, set] = useState<Details | null | undefined>()
  useEffect(() => {
    let on = true
    set(undefined)
    if (p.mine === false) set(null)
    else api<Details>(`/api/photos/${p.id}/details`).then((x) => on && set(x)).catch(() => on && set(null))
    return () => { on = false }
  }, [p])
  const when = new Date(p.taken * 1000).toLocaleString(undefined, { dateStyle: 'full', timeStyle: 'short' })
  return (
    <motion.aside aria-label="Details" initial={calm ? false : { y: '100%' }} animate={{ y: 0 }} exit={calm ? undefined : { y: '100%' }} transition={{ type: 'spring', bounce: 0, duration: 0.35 }}
      className="absolute inset-x-0 bottom-0 z-20 mx-auto max-h-[70%] max-w-xl overflow-y-auto rounded-t-3xl bg-zinc-900/95 p-5 pb-[max(1.25rem,env(safe-area-inset-bottom))] backdrop-blur-xl">
      <div className="mb-3 flex items-start justify-between gap-3">
        <div><div className="font-semibold">{when}</div>{p.path && <div className="break-all text-sm text-zinc-400">{p.path.split('/').at(-1)}</div>}</div>
        <IconButton label="Close details" onClick={onClose}><X className="size-5" /></IconButton>
      </div>
      {d === undefined ? <Spinner /> : d === null ? <p className="text-sm text-zinc-400">{p.by && p.mine === false ? `This photo belongs to ${p.by}.` : "The details can't be read right now."}</p> : <>
        <div className="rounded-2xl bg-white/5 p-4 text-sm">
          <div className="font-medium">{d.camera || (p.kind === 'video' ? 'Video' : 'No camera information')}</div>
          <div className="mt-1 text-zinc-400">{[d.width > 0 && `${d.width} × ${d.height}`, d.width > 0 && p.kind === 'image' && `${((d.width * d.height) / 1e6).toFixed(1)} MP`, d.seconds > 0 && duration(d.seconds), bytes(d.size)].filter(Boolean).join(' · ')}</div>
        </div>
        {d.lat !== undefined && d.lon !== undefined && <div className="mt-3 h-48 overflow-hidden rounded-2xl"><Suspense fallback={<Spinner />}><MapView mini points={[{ ...p, lat: d.lat, lon: d.lon }]} /></Suspense></div>}
      </>}
    </motion.aside>
  )
}
