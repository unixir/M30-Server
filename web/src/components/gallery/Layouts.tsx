import { ArrowLeftRight, Check, Download, FlipHorizontal2, FlipVertical2, Images, Plus, RefreshCcw, Save, Trash2 } from 'lucide-react'
import { useCallback, useEffect, useMemo, useRef, useState, type ReactNode } from 'react'
import { createPortal } from 'react-dom'
import { api, bytes, uploadFiles } from '../../lib/api'
import { plural, timeline, type Item } from '../../lib/gallery'
import { arrange, even, MAX_PHOTOS, MAX_ZOOM, moveDivider, PLANS, visible, type Crop, type Divider, type Weights } from '../../lib/layout'
import { photo } from '../../lib/photocache'
import { Button, cx, Modal, Spinner, toast } from '../ui'
import { PhotoList } from './PhotoList'

const RATIOS = ['1:1', '4:5', '3:4', '2:3', '9:16', '5:4', '4:3', '3:2', '16:9']
const SIZES = [[1080, 'Normal'], [1440, 'Large'], [2160, 'Very large']] as const // the shorter side; an iPhone can't draw much more
const CHOOSE = timeline('images', ['No photos yet', 'Upload some first.'])
const MADE = timeline('layouts', ['No grids yet', 'The ones you save show up here and in the library.'])

const COLOURS = [['#ffffff', 'White'], ['#000000', 'Black'], ['#8e8e93', 'Grey'], ['#f3e9dc', 'Cream'], ['#f9c6d0', 'Pink'], ['#e5484d', 'Red'], ['#f5b83d', 'Yellow'], ['#3f9d63', 'Green'], ['#2f6fed', 'Blue']]

type Shape = { ratio: string; size: number }
type Cell = Crop & { item: Item; mx: 1 | -1; my: 1 | -1 }
const cellOf = (item: Item): Cell => ({ item, fx: 0.5, fy: 0.5, z: 1, mx: 1, my: 1 })
const pixels = ({ ratio, size }: Shape): [number, number] => {
  const [a, b] = ratio.split(':').map(Number)
  return a > b ? [Math.round((size * a) / b), size] : [size, Math.round((size * b) / a)]
}

/** Photo grids: shape, photos, then arranging them. */
export function Layouts() {
  const [shape, setShape] = useState<Shape>({ ratio: '1:1', size: 1080 })
  const [step, setStep] = useState<'start' | 'pick' | 'arrange'>('start')
  const [cells, setCells] = useState<Cell[]>([])
  const h1 = 'text-3xl font-bold tracking-tight'
  if (step === 'pick') return (
    <PhotoList source={CHOOSE} title={() => <><h1 className={h1}>Choose photos</h1><p className="text-sm text-zinc-400">2 to {MAX_PHOTOS}, in the order they get in the grid.</p></>}
      buttons={() => <Button onClick={() => setStep('start')}>Cancel</Button>}
      pick={{ min: 2, max: MAX_PHOTOS, done: (l) => { setCells(l.map(cellOf)); setStep('arrange') } }} />
  )
  if (step === 'arrange') return <Arrange {...{ cells, setCells, shape, setShape }} close={() => { setStep('start'); setCells([]) }} />
  return (
    <>
      <h1 className={h1}>Photo grids</h1>
      <p className="mb-5 text-sm text-zinc-400">Put up to {MAX_PHOTOS} photos into one picture. The photos themselves don’t change.</p>
      <ShapePicker shape={shape} set={setShape} />
      <Button variant="primary" className="mb-10 mt-6" icon={<Images className="size-4" />} onClick={() => setStep('pick')}>Choose photos</Button>
      <PhotoList source={MADE} title={(n) => <h2 className="text-xl font-bold">Your grids{n > 0 && <span className="ml-2 text-sm font-normal text-zinc-400">{n}</span>}</h2>} />
    </>
  )
}

const chip = (on: boolean) => cx('cursor-pointer rounded-xl px-3 py-2 text-sm transition focus-visible:outline-2 focus-visible:outline-blue-400', on ? 'bg-blue-500 text-white' : 'bg-white/[0.07] text-zinc-300 hover:bg-white/15')

function ShapePicker({ shape, set }: { shape: Shape; set: (s: Shape) => void }) {
  return (
    <div className="space-y-4">
      <div role="group" aria-label="Shape" className="flex flex-wrap gap-2">
        {RATIOS.map((r) => {
          const [a, b] = r.split(':').map(Number), k = 16 / Math.max(a, b)
          return <button key={r} aria-pressed={r === shape.ratio} onClick={() => set({ ...shape, ratio: r })} className={cx(chip(r === shape.ratio), 'flex items-center gap-2')}><span className="grid size-4 shrink-0 place-items-center"><span className="rounded-[2px] border-2 border-current" style={{ width: a * k, height: b * k }} /></span>{r}</button>
        })}
      </div>
      <div role="group" aria-label="Resolution" className="flex flex-wrap gap-2">
        {SIZES.map(([size, name]) => <button key={size} aria-pressed={size === shape.size} onClick={() => set({ ...shape, size })} className={cx(chip(size === shape.size), 'text-left')}>{name}<span className="block text-xs opacity-75">{pixels({ ...shape, size }).join(' × ')}</span></button>)}
      </div>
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
      void photo(CHOOSE.pic(p, 'view')).then((u) => { img.src = u })
    }
  }, [items])
  return pics
}

function Arrange({ cells, setCells, shape, setShape, close }: { cells: Cell[]; setCells: React.Dispatch<React.SetStateAction<Cell[]>>; shape: Shape; setShape: (s: Shape) => void; close: () => void }) {
  const plans = PLANS[cells.length]
  const [no, setNo] = useState(0)
  const plan = plans[no] ?? plans[0]
  const [moved, setMoved] = useState<{ plan: typeof plan; weights: Weights }>()
  const weights = moved?.plan === plan ? moved.weights : even(plan)
  const [border, setBorder] = useState(1)
  const [colour, setColour] = useState('#ffffff')
  const [sel, setSel] = useState<number>()
  const [swap, setSwap] = useState(false)
  const [adding, setAdding] = useState<'add' | 'replace'>()
  const [busy, setBusy] = useState(false)
  const [result, setResult] = useState<{ file: File; url: string; saved: boolean }>()
  const items = useMemo(() => cells.map((c) => c.item), [cells])
  const pics = usePictures(items)
  const [W, H] = pixels(shape), gap = (border / 100) * Math.min(W, H)
  const { cells: rects, dividers } = arrange(plan, weights, W, H, gap)
  const canvas = useRef<HTMLCanvasElement>(null)
  const stage = useRef<HTMLDivElement>(null)
  const [wide, setWide] = useState(0) // of the preview, in points of the screen

  const draw = (c: HTMLCanvasElement) => {
    const g = c.getContext('2d')
    if (!g) throw new Error('This browser can’t draw the picture.')
    g.setTransform(c.width / W, 0, 0, c.height / H, 0, 0)
    g.imageSmoothingQuality = 'high'
    g.fillStyle = colour
    g.fillRect(0, 0, W, H)
    rects.forEach((r, i) => {
      const { item, mx, my, ...crop } = cells[i], pic = pics[item.id]
      if (!pic || pic === 'failed') { g.fillStyle = '#27272a'; g.fillRect(r.x, r.y, r.w, r.h); return }
      const v = visible(pic.width, pic.height, r, crop)
      g.save()
      g.translate(r.x + r.w / 2, r.y + r.h / 2)
      g.scale(mx, my)
      g.drawImage(pic, v.x, v.y, v.w, v.h, -r.w / 2, -r.h / 2, r.w, r.h)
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
  const view = (c: Cell, i: number, crop: Crop) => { const p = pics[c.item.id]; return p && p !== 'failed' ? visible(p.width, p.height, rects[i], crop) : undefined }
  /** Moves by points of the screen and enlarges; what is under the fingers stays there. */
  const adjust = (i: number, dx: number, dy: number, zoom = 1) => change(i, (c) => {
    const p = pics[c.item.id], v = view(c, i, { ...c, z: c.z * zoom })
    if (!v || !p || p === 'failed') return {}
    const k = W / wide / v.scale
    return visible(p.width, p.height, rects[i], { ...v.crop, fx: v.crop.fx - (dx * k * c.mx) / p.width, fy: v.crop.fy - (dy * k * c.my) / p.height }).crop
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

  const make = async () => {
    const c = document.createElement('canvas')
    c.width = W
    c.height = H
    draw(c)
    const b = await new Promise<Blob | null>((r) => c.toBlob(r, 'image/jpeg', 0.92))
    if (!b) throw new Error('The picture couldn’t be made. Try a smaller size.')
    const d = new Date(), two = (n: number) => String(n).padStart(2, '0')
    return new File([b], `Grid_${d.getFullYear()}-${two(d.getMonth() + 1)}-${two(d.getDate())}_${two(d.getHours())}-${two(d.getMinutes())}-${two(d.getSeconds())}.jpg`, { type: 'image/jpeg' })
  }
  const finish = async () => {
    setBusy(true)
    try {
      const file = await make()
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

  if (adding) return (
    <PhotoList source={CHOOSE} title={() => <h1 className="text-3xl font-bold tracking-tight">{adding === 'add' ? 'Add a photo' : 'Choose another photo'}</h1>}
      buttons={() => <Button onClick={() => setAdding(undefined)}>Cancel</Button>}
      pick={{ min: 1, max: 1, done: ([p]) => {
        if (adding === 'add') { setCells([...cells, cellOf(p)]); setNo(0) } else if (sel !== undefined) change(sel, () => cellOf(p))
        setAdding(undefined)
      } }} />
  )
  const ready = cells.every((c) => pics[c.item.id] instanceof HTMLCanvasElement), chosen = sel === undefined ? undefined : cells[sel]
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
            style={{ ...pct(r), width: `${(r.w / W) * 100}%`, height: `${(r.h / H) * 100}%` }} />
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
            <Tool label="Mirror" on={chosen.mx < 0} onClick={() => change(sel, (c) => ({ mx: c.mx < 0 ? 1 : -1 }))}><FlipVertical2 /></Tool>
            <Tool label="Flip" on={chosen.my < 0} onClick={() => change(sel, (c) => ({ my: c.my < 0 ? 1 : -1 }))}><FlipHorizontal2 /></Tool>
            <Tool label="Remove" disabled={cells.length <= 2} onClick={() => { setCells(cells.filter((_, k) => k !== sel)); setSel(undefined); setSwap(false); setNo(0) }}><Trash2 /></Tool>
          </div>
          <label className="mt-2 flex items-center gap-3 text-sm text-zinc-300">Zoom<input type="range" min={1} max={MAX_ZOOM} step={0.01} value={chosen.z} onChange={(e) => { const z = Number(e.target.value); adjust(sel, 0, 0, z / chosen.z) }} className="h-10 flex-1 accent-blue-500" /></label>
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
        <Section title="Border">
          <label className="flex max-w-lg items-center gap-3 text-sm text-zinc-300">Thickness
            <input type="range" min={0} max={10} step={0.25} value={border} onChange={(e) => setBorder(Number(e.target.value))} className="h-10 flex-1 accent-blue-500" />
            <span className="w-14 text-right tabular-nums">{border ? `${Math.round(gap)} px` : 'None'}</span>
          </label>
          <div role="group" aria-label="Colour of the border" className="mt-1 flex flex-wrap items-center gap-2.5">
            {COLOURS.map(([c, name]) => <button key={c} aria-label={`${name} border`} aria-pressed={c === colour} onClick={() => setColour(c)} className={cx('size-9 cursor-pointer rounded-full border border-white/30 focus-visible:outline-2 focus-visible:outline-blue-400', c === colour && 'ring-2 ring-blue-500 ring-offset-2 ring-offset-ink')} style={{ background: c }} />)}
            <label title="Any colour" className={cx('relative size-9 cursor-pointer rounded-full border border-white/30 focus-within:outline-2 focus-within:outline-blue-400', !COLOURS.some(([c]) => c === colour) && 'ring-2 ring-blue-500 ring-offset-2 ring-offset-ink')} style={{ background: 'conic-gradient(red, yellow, lime, cyan, blue, magenta, red)' }}>
              <input type="color" aria-label="Any other colour for the border" value={colour} onChange={(e) => setColour(e.target.value)} className="absolute inset-0 size-full cursor-pointer opacity-0" />
            </label>
          </div>
        </Section>
        <Section title="Shape and resolution"><ShapePicker shape={shape} set={setShape} /></Section>
      </div>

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
