import { ArrowLeftRight, Check, Download, FlipHorizontal2, FlipVertical2, Images, Play, Plus, RefreshCcw, RotateCw, Save, Trash2, VolumeX } from 'lucide-react'
import { useCallback, useEffect, useMemo, useRef, useState, type ReactNode } from 'react'
import { createPortal } from 'react-dom'
import { api, bytes, fileUrl, uploadFiles, useApi } from '../../lib/api'
import { plural, timeline, type Item } from '../../lib/gallery'
import { arrange, box, even, MAX_PHOTOS, MAX_ZOOM, moveDivider, PLANS, visible, type Crop, type Divider, type Weights } from '../../lib/layout'
import { photo } from '../../lib/photocache'
import { Button, cx, Modal, Progress, Spinner, toast } from '../ui'
import { Photo } from './Photo'
import { PhotoList } from './PhotoList'

const RATIOS = ['1:1', '4:5', '3:4', '2:3', '9:16', '5:4', '4:3', '3:2', '16:9']
const SIZES = [[1080, 'Normal'], [1440, 'Large'], [2160, 'Very large']] as const // the shorter side; an iPhone can't draw much more
const MAX_VIDEOS = 4 // the server's limit
const CHOOSE = timeline('', ['No photos yet', 'Upload some first.'])
const BEHIND = timeline('images', ['No photos yet', 'Upload some first.'])
const MADE = timeline('layouts', ['No grids yet', 'The ones you save show up here and in the library.'])

const COLOURS = [['#ffffff', 'White'], ['#000000', 'Black'], ['#8e8e93', 'Grey'], ['#f3e9dc', 'Cream'], ['#f9c6d0', 'Pink'], ['#e5484d', 'Red'], ['#f5b83d', 'Yellow'], ['#3f9d63', 'Green'], ['#2f6fed', 'Blue']]

type Shape = { ratio: string; size: number }
type Cell = Crop & { item: Item; mx: 1 | -1; my: 1 | -1; turn: number; tilt: number; soft: number } // quarter turns, degrees, how far the edges fade (0 to 1)
const cellOf = (item: Item): Cell => ({ item, fx: 0.5, fy: 0.5, z: 1, mx: 1, my: 1, turn: 0, tilt: 0, soft: 0 })
const angle = (c: Cell) => ((c.turn * 90 + c.tilt) * Math.PI) / 180

/** Fades the edges of what is drawn on g, w by h from its middle. The server does the same for videos (gridvideo.go). */
function fade(g: CanvasRenderingContext2D, w: number, h: number, soft: number) {
  const edge = (soft * Math.min(w, h)) / 2
  g.globalCompositeOperation = 'destination-in'
  for (const [x, y, side] of [[w / 2, 0, w], [0, h / 2, h]]) {
    const l = g.createLinearGradient(-x, -y, x, y)
    for (let i = 0; i <= 8; i++) {
      const t = i / 8, at = (t * edge) / side, colour = `rgba(0,0,0,${t * t * (3 - 2 * t)})`
      l.addColorStop(at, colour)
      l.addColorStop(1 - at, colour)
    }
    g.fillStyle = l
    g.fillRect(-w / 2, -h / 2, w, h)
  }
}
const pixels = ({ ratio, size }: Shape): [number, number] => {
  const [a, b] = ratio.split(':').map(Number)
  return a > b ? [Math.round((size * a) / b), size] : [size, Math.round((size * b) / a)]
}

const videos = (l: Item[]) => l.filter((p) => p.kind === 'video')
const fits = (l: Item[]) => {
  if (videos(l).length <= MAX_VIDEOS) return true
  toast(`A grid can have up to ${MAX_VIDEOS} videos`, 'err')
  return false
}

/** Photo grids: shape, photos and videos, then arranging them. */
export function Layouts() {
  const [shape, setShape] = useState<Shape>({ ratio: '1:1', size: 1080 })
  const [step, setStep] = useState<'start' | 'pick' | 'arrange'>('start')
  const [cells, setCells] = useState<Cell[]>([])
  const h1 = 'text-3xl font-bold tracking-tight'
  if (step === 'pick') return (
    <PhotoList source={CHOOSE} title={() => <><h1 className={h1}>Choose photos and videos</h1><p className="text-sm text-zinc-400">2 to {MAX_PHOTOS}, in the order they get in the grid. Up to {MAX_VIDEOS} of them can be videos.</p></>}
      buttons={() => <Button onClick={() => setStep('start')}>Cancel</Button>}
      pick={{ min: 2, max: MAX_PHOTOS, done: (l) => { if (!fits(l)) return; setCells(l.map(cellOf)); setStep('arrange') } }} />
  )
  if (step === 'arrange') return <Arrange {...{ cells, setCells, shape, setShape }} close={() => { setStep('start'); setCells([]) }} />
  return (
    <>
      <h1 className={h1}>Photo grids</h1>
      <p className="mb-5 text-sm text-zinc-400">Put up to {MAX_PHOTOS} photos into one picture. With a video among them, the grid becomes a video. The originals don’t change.</p>
      <Making className="mb-6 max-w-xl rounded-3xl bg-white/5 p-4" />
      <ShapePicker shape={shape} set={setShape} />
      <Button variant="primary" className="mb-10 mt-6" icon={<Images className="size-4" />} onClick={() => setStep('pick')}>Choose photos and videos</Button>
      <PhotoList source={MADE} title={(n) => <h2 className="text-xl font-bold">Your grids{n > 0 && <span className="ml-2 text-sm font-normal text-zinc-400">{n}</span>}</h2>} />
    </>
  )
}

const chip = (on: boolean) => cx('cursor-pointer rounded-xl px-3 py-2 text-sm transition focus-visible:outline-2 focus-visible:outline-blue-400', on ? 'bg-blue-500 text-white' : 'bg-white/[0.07] text-zinc-300 hover:bg-white/15')

type Job = { running: boolean; done: number; error?: string; file?: string }

/** The video grid that the M30 is making or has just made; nothing when there is none. */
function Making({ className }: { className?: string }) {
  const { data: j, reload } = useApi<Job>('/api/photos/gridvideo', 2000)
  const clear = () => api('/api/photos/gridvideo', { method: 'DELETE' }).then(reload).catch((e) => toast((e as Error).message, 'err'))
  if (!j || (!j.running && !j.error && !j.file)) return null
  return (
    <div className={className} aria-live="polite">
      {j.running ? <>
        <p className="mb-2 font-medium">Your video is being made: {Math.round(j.done * 100)}%</p>
        <Progress value={j.done} />
        <p className="my-3 text-sm text-zinc-400">The M30 does this by itself. You can close this page; the video is saved to the gallery and “Grid Maker”.</p>
        <Button onClick={clear}>Stop</Button>
      </> : j.error ? <>
        <p className="mb-3 text-rose-300">The video grid didn’t work: {j.error}</p>
        <Button onClick={clear}>OK</Button>
      </> : j.file && <>
        <p className="mb-2 font-medium">Your video grid is ready</p>
        <video src={fileUrl(`photos/${j.file}`, true)} controls playsInline className="mx-auto max-h-[45dvh] rounded-lg" />
        <p className="my-3 text-sm text-zinc-400">It is saved. In about a minute it shows up in the library and in “Grid Maker”.</p>
        <div className="flex gap-2">
          <a href={fileUrl(`photos/${j.file}`)} download className="flex min-h-11 items-center justify-center gap-2 rounded-xl bg-white/10 px-4 text-sm font-medium hover:bg-white/15 focus-visible:outline-2 focus-visible:outline-blue-400"><Download className="size-4" />Download</a>
          <Button onClick={clear}>OK</Button>
        </div>
      </>}
    </div>
  )
}

function ShapePicker({ shape, set, video }: { shape: Shape; set: (s: Shape) => void; video?: boolean }) {
  return (
    <div className="space-y-4">
      <div role="group" aria-label="Shape" className="flex flex-wrap gap-2">
        {RATIOS.map((r) => {
          const [a, b] = r.split(':').map(Number), k = 16 / Math.max(a, b)
          return <button key={r} aria-pressed={r === shape.ratio} onClick={() => set({ ...shape, ratio: r })} className={cx(chip(r === shape.ratio), 'flex items-center gap-2')}><span className="grid size-4 shrink-0 place-items-center"><span className="rounded-[2px] border-2 border-current" style={{ width: a * k, height: b * k }} /></span>{r}</button>
        })}
      </div>
      {video ? <p className="text-sm text-zinc-400">A grid with a video is {pixels(shape).join(' × ')}.</p> : <div role="group" aria-label="Resolution" className="flex flex-wrap gap-2">
        {SIZES.map(([size, name]) => <button key={size} aria-pressed={size === shape.size} onClick={() => set({ ...shape, size })} className={cx(chip(size === shape.size), 'text-left')}>{name}<span className="block text-xs opacity-75">{pixels({ ...shape, size }).join(' × ')}</span></button>)}
      </div>}
    </div>
  )
}

/** Loads photos and keeps each as a canvas of a sensible size: nine originals would be too much for a phone's memory. */
function usePictures(items: Item[]) {
  const [pics, setPics] = useState<Record<number, HTMLCanvasElement | 'failed'>>({})
  const asked = useRef(new Set<number>())
  useEffect(() => {
    for (const p of items) {
      if (asked.current.has(p.id)) continue
      asked.current.add(p.id)
      const img = new Image()
      const done = (c: HTMLCanvasElement | 'failed') => setPics((old) => ({ ...old, [p.id]: c }))
      img.onload = () => {
        const k = Math.min(1, (items.length > 4 ? 1600 : 2400) / Math.max(img.naturalWidth, img.naturalHeight)), c = document.createElement('canvas')
        c.width = Math.max(1, Math.round(img.naturalWidth * k))
        c.height = Math.max(1, Math.round(img.naturalHeight * k))
        const g = c.getContext('2d')
        g?.drawImage(img, 0, 0, c.width, c.height)
        URL.revokeObjectURL(img.src)
        done(g ? c : 'failed')
      }
      img.onerror = () => { done('failed'); toast(`${p.path?.split('/').pop() ?? 'A photo'} can’t be shown`, 'err') }
      void photo(CHOOSE.pic(p, p.kind === 'video' ? 'small' : 'view')).then((u) => { img.src = u })
    }
  }, [items])
  return pics
}

function Arrange({ cells, setCells, shape: wanted, setShape, close }: { cells: Cell[]; setCells: React.Dispatch<React.SetStateAction<Cell[]>>; shape: Shape; setShape: (s: Shape) => void; close: () => void }) {
  const plans = PLANS[cells.length]
  const [no, setNo] = useState(0)
  const plan = plans[no] ?? plans[0]
  const [moved, setMoved] = useState<{ plan: typeof plan; weights: Weights }>()
  const weights = moved?.plan === plan ? moved.weights : even(plan)
  const [border, setBorder] = useState(1)
  const [colour, setColour] = useState('#ffffff')
  const [sel, setSel] = useState<number>()
  const [swap, setSwap] = useState(false)
  const [adding, setAdding] = useState<'add' | 'replace' | 'behind'>()
  const [busy, setBusy] = useState(false)
  const [result, setResult] = useState<{ file: File; url: string; saved: boolean }>()
  const items = useMemo(() => cells.map((c) => c.item), [cells])
  const [behind, setBehind] = useState<Item>() // a photo in place of the border's colour
  const pics = usePictures(useMemo(() => (behind ? [...items, behind] : items), [items, behind]))
  const clips = videos(items), shape = clips.length ? { ...wanted, size: SIZES[0][0] } : wanted // more would take the M30 too long
  const [heard, setHeard] = useState<number>() // the video whose sound is used, 0 = none
  const sound = heard === 0 || clips.some((p) => p.id === heard) ? heard : clips[0]?.id
  const [making, setMaking] = useState(false)
  const [W, H] = pixels(shape), gap = (border / 100) * Math.min(W, H)
  const { cells: rects, dividers } = arrange(plan, weights, W, H, gap)
  const canvas = useRef<HTMLCanvasElement>(null)
  const stage = useRef<HTMLDivElement>(null)
  const [wide, setWide] = useState(0) // of the preview, in points of the screen

  const draw = (c: HTMLCanvasElement, still = false) => { // still: without the videos
    const g = c.getContext('2d')
    if (!g) throw new Error('This browser can’t draw the picture.')
    g.setTransform(c.width / W, 0, 0, c.height / H, 0, 0)
    g.imageSmoothingQuality = 'high'
    g.fillStyle = colour
    g.fillRect(0, 0, W, H)
    const b = behind && pics[behind.id]
    if (b && b !== 'failed') {
      const v = visible(b.width, b.height, { x: 0, y: 0, w: W, h: H }, { fx: 0.5, fy: 0.5, z: 1 })
      g.drawImage(b, v.x, v.y, v.w, v.h, 0, 0, W, H)
    }
    rects.forEach((r, i) => {
      const cell = cells[i], { item, mx, my, soft } = cell, pic = pics[item.id]
      if (still && item.kind === 'video') return
      if (!pic || pic === 'failed') { g.fillStyle = '#27272a'; g.fillRect(r.x, r.y, r.w, r.h); return }
      const a = angle(cell), b = box(r, a), v = visible(pic.width, pic.height, b, cell)
      const paint = (to: CanvasRenderingContext2D) => { // around the middle of the cell
        if (cell.tilt) { to.beginPath(); to.rect(-r.w / 2, -r.h / 2, r.w, r.h); to.clip() }
        to.scale(mx, my)
        to.rotate(a)
        to.drawImage(pic, v.x, v.y, v.w, v.h, -b.w / 2, -b.h / 2, b.w, b.h)
      }
      g.save()
      if (soft) {
        const layer = document.createElement('canvas'), k = c.width / W
        layer.width = Math.max(1, Math.round(r.w * k))
        layer.height = Math.max(1, Math.round(r.h * k))
        const l = layer.getContext('2d')
        if (!l) return
        l.setTransform(layer.width / r.w, 0, 0, layer.height / r.h, layer.width / 2, layer.height / 2)
        l.imageSmoothingQuality = 'high'
        l.save()
        paint(l)
        l.restore()
        fade(l, r.w, r.h, soft)
        g.drawImage(layer, r.x, r.y, r.w, r.h)
      } else {
        g.translate(r.x + r.w / 2, r.y + r.h / 2)
        paint(g)
      }
      g.restore()
    })
  }
  useEffect(() => {
    if (!stage.current) return
    const o = new ResizeObserver(([e]) => setWide(e.contentRect.width))
    o.observe(stage.current)
    return () => o.disconnect()
  }, [adding])
  useEffect(() => { // the preview: the same drawing, as large as the screen shows it
    const c = canvas.current
    if (!c || !wide) return
    c.width = Math.min(W, Math.round(wide * devicePixelRatio))
    c.height = Math.round((c.width * H) / W)
    draw(c)
  })

  const change = useCallback((i: number, f: (c: Cell) => Partial<Cell>) => setCells((l) => l.map((c, k) => (k === i ? { ...c, ...f(c) } : c))), [setCells])
  const view = (c: Cell, i: number, crop: Crop) => { const p = pics[c.item.id]; return p && p !== 'failed' ? visible(p.width, p.height, box(rects[i], angle(c)), crop) : undefined }
  /** Moves by points of the screen and enlarges; what is under the fingers stays there. */
  const adjust = (i: number, dx: number, dy: number, zoom = 1) => change(i, (c) => {
    const p = pics[c.item.id], v = view(c, i, { ...c, z: c.z * zoom })
    if (!v || !p || p === 'failed') return {}
    const k = W / wide / v.scale, a = angle(c), x = dx * k * c.mx, y = dy * k * c.my // on the photo, which may be turned
    return visible(p.width, p.height, box(rects[i], a), { ...v.crop, fx: v.crop.fx - (x * Math.cos(a) + y * Math.sin(a)) / p.width, fy: v.crop.fy - (y * Math.cos(a) - x * Math.sin(a)) / p.height }).crop
  })

  const hand = useRef<{ at: Map<number, { x: number; y: number }>; cell?: number; divider?: { d: Divider; from: Weights; x: number; y: number }; moved: boolean }>({ at: new Map(), moved: false })
  const middle = () => { const l = [...hand.current.at.values()], n = l.length; return { x: l.reduce((a, p) => a + p.x, 0) / n, y: l.reduce((a, p) => a + p.y, 0) / n, far: n > 1 ? Math.hypot(l[0].x - l[1].x, l[0].y - l[1].y) : 0 } }
  const down = (e: React.PointerEvent) => {
    const h = hand.current, el = (e.target as HTMLElement).closest<HTMLElement>('[data-cell],[data-divider]')
    if (!el || e.button) return
    if (!h.at.size) {
      h.moved = false
      h.cell = el.dataset.cell === undefined ? undefined : Number(el.dataset.cell)
      h.divider = el.dataset.divider === undefined ? undefined : { d: dividers[Number(el.dataset.divider)], from: weights, x: e.clientX, y: e.clientY }
    }
    h.at.set(e.pointerId, { x: e.clientX, y: e.clientY })
    e.currentTarget.setPointerCapture(e.pointerId)
  }
  const move = (e: React.PointerEvent) => {
    const h = hand.current, old = h.at.get(e.pointerId)
    if (!old) return
    if (!h.moved && Math.hypot(e.clientX - old.x, e.clientY - old.y) < 5) return // a tap is never quite still
    h.moved = true
    const before = middle()
    h.at.set(e.pointerId, { x: e.clientX, y: e.clientY })
    if (h.divider) {
      const { d, from, x, y } = h.divider
      setMoved({ plan, weights: moveDivider(from, d, ((d.axis === 'x' ? e.clientX - x : e.clientY - y) * W) / wide) })
    } else if (h.cell !== undefined) {
      const now = middle()
      adjust(h.cell, now.x - before.x, now.y - before.y, before.far && now.far ? now.far / before.far : 1)
    }
  }
  const tap = (i: number) => {
    if (swap && sel !== undefined && sel !== i) {
      setCells((l) => l.map((c, k) => (k === i ? l[sel] : k === sel ? l[i] : c)))
      setSwap(false)
    }
    setSel(sel === i && !swap ? undefined : i)
  }
  const up = (e: React.PointerEvent) => {
    const h = hand.current
    if (h.at.delete(e.pointerId) && e.type === 'pointerup' && !h.at.size && !h.moved && h.cell !== undefined) tap(h.cell)
  }
  useEffect(() => { // React's own wheel handler can't keep the page from scrolling
    const s = stage.current
    if (!s || sel === undefined) return
    const f = (e: WheelEvent) => { e.preventDefault(); adjust(sel, 0, 0, Math.exp(-e.deltaY / 500)) }
    s.addEventListener('wheel', f, { passive: false })
    return () => s.removeEventListener('wheel', f)
  })
  const keys = (e: React.KeyboardEvent, i: number) => {
    const by: Record<string, [number, number, number?]> = { ArrowLeft: [-12, 0], ArrowRight: [12, 0], ArrowUp: [0, -12], ArrowDown: [0, 12], '+': [0, 0, 1.1], '-': [0, 0, 1 / 1.1] }
    if (by[e.key]) { e.preventDefault(); adjust(i, ...by[e.key]) }
  }

  const make = async (still = false) => {
    const c = document.createElement('canvas')
    c.width = W
    c.height = H
    draw(c, still)
    const b = await new Promise<Blob | null>((r) => c.toBlob(r, 'image/jpeg', 0.92))
    if (!b) throw new Error('The picture couldn’t be made. Try a smaller size.')
    const d = new Date(), two = (n: number) => String(n).padStart(2, '0')
    return new File([b], `Grid_${d.getFullYear()}-${two(d.getMonth() + 1)}-${two(d.getDate())}_${two(d.getHours())}-${two(d.getMinutes())}-${two(d.getSeconds())}.jpg`, { type: 'image/jpeg' })
  }
  const finish = async () => {
    setBusy(true)
    try {
      const file = await make(clips.length > 0)
      if (clips.length) { // the picture has everything that stands still, the M30 lays the videos over it
        const films = cells.flatMap((c, i) => {
          const p = pics[c.item.id], r = rects[i]
          if (c.item.kind !== 'video' || !p || p === 'failed') return []
          const v = visible(p.width, p.height, box(r, angle(c)), c)
          return [{ ...r, id: c.item.id, sx: v.x / p.width, sy: v.y / p.height, sw: v.w / p.width, sh: v.h / p.height, mirror: c.mx < 0, flip: c.my < 0, angle: angle(c), soft: c.soft }]
        })
        const f = new FormData()
        f.append('plan', JSON.stringify({ w: W, h: H, sound: films.findIndex((x) => x.id === sound), cells: films }))
        f.append('back', file)
        await api('/api/photos/gridvideo', { raw: f })
        setMaking(true)
        return
      }
      setResult({ file, url: URL.createObjectURL(file), saved: false })
    } catch (e) { toast((e as Error).message, 'err') } finally { setBusy(false) }
  }
  useEffect(() => () => { if (result?.url) URL.revokeObjectURL(result.url) }, [result?.url])
  const save = () => {
    if (!result || result.saved) return
    setResult({ ...result, saved: true })
    toast('Saving. In about a minute it is in the library and in “Grid Maker”')
    // The server puts it into the collection when it finds the file, also if this page is closed by then.
    uploadFiles([result.file], 'photos/Layouts', () => { api('/api/photos/rescan', { method: 'POST' }).catch(() => { /* the next scan finds it */ }) })
  }

  if (adding === 'behind') return (
    <PhotoList source={BEHIND} title={() => <h1 className="text-3xl font-bold tracking-tight">Choose a photo for the background</h1>}
      buttons={() => <Button onClick={() => setAdding(undefined)}>Cancel</Button>}
      pick={{ min: 1, max: 1, done: ([p]) => { setBehind(p); setBorder(Math.max(border, 4)); setAdding(undefined) } }} />
  )
  if (adding) return (
    <PhotoList source={CHOOSE} title={() => <h1 className="text-3xl font-bold tracking-tight">{adding === 'add' ? 'Add a photo or video' : 'Choose another photo or video'}</h1>}
      buttons={() => <Button onClick={() => setAdding(undefined)}>Cancel</Button>}
      pick={{ min: 1, max: 1, done: ([p]) => {
        if (!fits([...items.filter((_, i) => adding === 'add' || i !== sel), p])) return
        if (adding === 'add') { setCells([...cells, cellOf(p)]); setNo(0) } else if (sel !== undefined) change(sel, () => cellOf(p))
        setAdding(undefined)
      } }} />
  )
  const ready = cells.every((c) => pics[c.item.id] instanceof HTMLCanvasElement) && (!behind || !!pics[behind.id]), chosen = sel === undefined ? undefined : cells[sel]
  const pct = (r: { x: number; y: number }) => ({ left: `${(r.x / W) * 100}%`, top: `${(r.y / H) * 100}%` })
  return (
    <div>
      <div className="mb-3 flex flex-wrap items-center justify-between gap-2">
        <h1 className="text-2xl font-bold tracking-tight">Arrange</h1>
        <div className="flex items-center gap-2">
          <Button onClick={close}>Close</Button>
          <Button variant="primary" icon={<Check className="size-4" />} loading={busy} disabled={!ready} onClick={finish}>Done</Button>
        </div>
      </div>

      <div ref={stage} onPointerDown={down} onPointerMove={move} onPointerUp={up} onPointerCancel={up}
        className="relative mx-auto w-full touch-none select-none overflow-hidden shadow-2xl [-webkit-touch-callout:none]" style={{ aspectRatio: `${W} / ${H}`, maxWidth: `calc(56dvh * ${W / H})` }}>
        <canvas ref={canvas} className="absolute inset-0 size-full" />
        {!ready && <span className="pointer-events-none absolute inset-0 z-10 grid place-items-center"><Spinner /></span>}
        {rects.map((r, i) => (
          <button key={i} data-cell={i} aria-pressed={sel === i} aria-label={`Photo ${i + 1} of ${cells.length}. Arrow keys move it, plus and minus zoom.`}
            onClick={(e) => { if (!e.detail) tap(i) /* the keyboard; fingers and mouse end in up() */ }} onKeyDown={(e) => keys(e, i)}
            className={cx('absolute cursor-grab outline-none ring-inset active:cursor-grabbing focus-visible:ring-4 focus-visible:ring-blue-400', sel === i && 'ring-4 ring-blue-500', swap && sel !== i && 'bg-blue-500/30')}
            style={{ ...pct(r), width: `${(r.w / W) * 100}%`, height: `${(r.h / H) * 100}%` }}>
            {cells[i].item.kind === 'video' && <Play className="absolute bottom-1.5 right-1.5 size-5 drop-shadow" fill="white" />}
          </button>
        ))}
        {dividers.map((d, i) => (
          <span key={i} data-divider={i} className={cx('absolute grid place-items-center', d.axis === 'x' ? '-ml-3 w-6 cursor-col-resize' : '-mt-3 h-6 cursor-row-resize')}
            style={{ ...pct(d), ...(d.axis === 'x' ? { height: `${(d.h / H) * 100}%` } : { width: `${(d.w / W) * 100}%` }) }}>
            <span className={cx('rounded-full bg-blue-500 shadow ring-1 ring-white/70', d.axis === 'x' ? 'h-8 w-1.5' : 'h-1.5 w-8')} />
          </span>
        ))}
      </div>

      {chosen && sel !== undefined ? (
        <div className="mx-auto mt-4 max-w-2xl">
          <div className="flex justify-center gap-1">
            <Tool label="Replace" onClick={() => setAdding('replace')}><RefreshCcw /></Tool>
            <Tool label="Swap" on={swap} onClick={() => setSwap(!swap)}><ArrowLeftRight /></Tool>
            <Tool label="Rotate" onClick={() => change(sel, (c) => ({ turn: (c.turn + 1) % 4 }))}><RotateCw /></Tool>
            <Tool label="Mirror" on={chosen.mx < 0} onClick={() => change(sel, (c) => ({ mx: c.mx < 0 ? 1 : -1 }))}><FlipVertical2 /></Tool>
            <Tool label="Flip" on={chosen.my < 0} onClick={() => change(sel, (c) => ({ my: c.my < 0 ? 1 : -1 }))}><FlipHorizontal2 /></Tool>
            <Tool label="Remove" disabled={cells.length <= 2} onClick={() => { setCells(cells.filter((_, k) => k !== sel)); setSel(undefined); setSwap(false); setNo(0) }}><Trash2 /></Tool>
          </div>
          <label className="mt-2 flex items-center gap-3 text-sm text-zinc-300"><span className="w-20">Zoom</span><input type="range" min={1} max={MAX_ZOOM} step={0.01} value={chosen.z} onChange={(e) => { const z = Number(e.target.value); adjust(sel, 0, 0, z / chosen.z) }} className="h-10 flex-1 accent-blue-500" /></label>
          <label className="flex items-center gap-3 text-sm text-zinc-300"><span className="w-20">Tilt{chosen.tilt ? ` ${chosen.tilt}°` : ''}</span><input type="range" min={-45} max={45} step={1} value={chosen.tilt} onChange={(e) => { const tilt = Number(e.target.value); change(sel, () => ({ tilt: Math.abs(tilt) < 2 ? 0 : tilt })) /* easy to get straight again */ }} className="h-10 flex-1 accent-blue-500" /></label>
          <label className="flex items-center gap-3 text-sm text-zinc-300"><span className="w-20">Soft edges</span><input type="range" min={0} max={1} step={0.05} value={chosen.soft} onChange={(e) => change(sel, () => ({ soft: Number(e.target.value) }))} className="h-10 flex-1 accent-blue-500" /></label>
          {swap && <p aria-live="polite" className="text-center text-sm text-blue-300">Tap the photo to swap it with.</p>}
        </div>
      ) : <p className="mt-4 text-center text-sm text-zinc-400">Drag a photo to move it, pinch to zoom, drag a blue line to change the sizes. Tap a photo for more.</p>}

      <div className="mt-6 space-y-6">
        <Section title={`Grid for ${plural(cells.length)}`}>
          <div className="flex gap-2 overflow-x-auto pb-2">
            {plans.map((p, i) => {
              const k = 44 / Math.max(W, H)
              return (
                <button key={i} aria-label={`Grid ${i + 1}: ${p.by === 'rows' ? 'rows' : 'columns'} of ${p.counts.join(', ')}`} aria-pressed={p === plan} onClick={() => { setNo(i); setMoved(undefined) }} className={cx(chip(p === plan), 'grid size-16 shrink-0 place-items-center !p-0')}>
                  <svg width={W * k} height={H * k} fill="currentColor">{arrange(p, even(p), W * k, H * k, 1.5).cells.map((r, n) => <rect key={n} x={r.x} y={r.y} width={r.w} height={r.h} />)}</svg>
                </button>
              )
            })}
            {cells.length < MAX_PHOTOS && <button onClick={() => { setSel(undefined); setSwap(false); setAdding('add') }} className={cx(chip(false), 'grid size-16 shrink-0 place-items-center !p-0 text-xs')}><span className="grid place-items-center"><Plus className="size-5" />Photo</span></button>}
          </div>
        </Section>
        {clips.length > 0 && <Section title="Sound">
          <div role="group" aria-label="Whose sound is used" className="flex flex-wrap gap-2">
            {clips.map((p) => {
              const n = items.indexOf(p) + 1
              return <button key={p.id} aria-pressed={p.id === sound} onClick={() => setHeard(p.id)} className={cx(chip(p.id === sound), 'flex items-center gap-2 !p-1.5 !pr-3')}><Photo src={CHOOSE.pic(p, 'thumb')} alt="" className="size-10 rounded-lg object-cover" />Video in place {n}</button>
            })}
            <button aria-pressed={sound === 0} onClick={() => setHeard(0)} className={cx(chip(sound === 0), 'flex items-center gap-2')}><VolumeX className="size-5" />No sound</button>
          </div>
          <p className="mt-2 text-sm text-zinc-400">The grid is as long as its longest video, up to a minute. Shorter ones start again.</p>
        </Section>}
        <Section title="Border">
          <label className="flex max-w-lg items-center gap-3 text-sm text-zinc-300">Thickness
            <input type="range" min={0} max={10} step={0.25} value={border} onChange={(e) => setBorder(Number(e.target.value))} className="h-10 flex-1 accent-blue-500" />
            <span className="w-14 text-right tabular-nums">{border ? `${Math.round(gap)} px` : 'None'}</span>
          </label>
          <div role="group" aria-label="Colour or photo of the border" className="mt-1 flex flex-wrap items-center gap-2.5">
            {COLOURS.map(([c, name]) => <button key={c} aria-label={`${name} border`} aria-pressed={!behind && c === colour} onClick={() => { setColour(c); setBehind(undefined) }} className={cx('size-9 cursor-pointer rounded-full border border-white/30 focus-visible:outline-2 focus-visible:outline-blue-400', !behind && c === colour && 'ring-2 ring-blue-500 ring-offset-2 ring-offset-ink')} style={{ background: c }} />)}
            <label title="Any colour" className={cx('relative size-9 cursor-pointer rounded-full border border-white/30 focus-within:outline-2 focus-within:outline-blue-400', !behind && !COLOURS.some(([c]) => c === colour) && 'ring-2 ring-blue-500 ring-offset-2 ring-offset-ink')} style={{ background: 'conic-gradient(red, yellow, lime, cyan, blue, magenta, red)' }}>
              <input type="color" aria-label="Any other colour for the border" value={colour} onChange={(e) => { setColour(e.target.value); setBehind(undefined) }} className="absolute inset-0 size-full cursor-pointer opacity-0" />
            </label>
            <button aria-pressed={!!behind} onClick={() => setAdding('behind')} className={cx(chip(false), 'flex h-9 items-center gap-2 !py-0', behind && '!pl-1 ring-2 ring-blue-500 ring-offset-2 ring-offset-ink')}>
              {behind ? <Photo src={BEHIND.pic(behind, 'thumb')} alt="" className="size-7 rounded-lg object-cover" /> : <Images className="size-4" />}Photo
            </button>
          </div>
        </Section>
        <Section title="Shape and resolution"><ShapePicker shape={shape} set={(s) => setShape(clips.length ? { ...s, size: wanted.size } : s)} video={clips.length > 0} /></Section>
      </div>

      {createPortal(
        <Modal open={making} onClose={() => setMaking(false)} title="Video grid">
          <Making />
          <Button className="mt-4 w-full" onClick={() => setMaking(false)}>Keep editing</Button>
        </Modal>, document.body)}
      {createPortal(
        <Modal open={!!result} onClose={() => setResult(undefined)} title="Your grid is ready">
          {result && <>
            <img src={result.url} alt="The finished grid" className="mx-auto max-h-[45dvh] rounded-lg" />
            <p className="mb-5 mt-2 text-center text-xs text-zinc-400">{W} × {H} · {bytes(result.file.size)}</p>
            <div className="grid gap-2">
              <Button variant="primary" className="!h-auto min-h-11 py-2" disabled={result.saved} icon={result.saved ? <Check className="size-4" /> : <Save className="size-4" />} onClick={save}>{result.saved ? 'Saved to the gallery and “Grid Maker”' : 'Save to the gallery and “Grid Maker”'}</Button>
              <a href={result.url} download={result.file.name} className="flex min-h-11 items-center justify-center gap-2 rounded-xl bg-white/10 text-sm font-medium hover:bg-white/15 focus-visible:outline-2 focus-visible:outline-blue-400"><Download className="size-4" />Download</a>
              <Button onClick={() => setResult(undefined)}>Keep editing</Button>
            </div>
          </>}
        </Modal>, document.body)}
    </div>
  )
}

const Section = ({ title, children }: { title: string; children: ReactNode }) => <section><h2 className="mb-2 font-semibold">{title}</h2>{children}</section>

function Tool({ label, on, children, ...rest }: React.ButtonHTMLAttributes<HTMLButtonElement> & { label: string; on?: boolean }) {
  return <button {...rest} aria-pressed={on} className={cx('flex min-w-14 cursor-pointer flex-col items-center gap-1 rounded-xl px-2 py-1.5 text-[11px] hover:bg-white/10 focus-visible:outline-2 focus-visible:outline-blue-400 disabled:pointer-events-none disabled:text-zinc-600 [&_svg]:size-6', on ? 'bg-blue-500/25 text-blue-300' : 'text-blue-400')}>{children}{label}</button>
}
