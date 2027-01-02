import { Check, Heart, Play } from 'lucide-react'
import { useEffect, useMemo, useRef, useState } from 'react'
import { useNavTop } from '../../lib/device'
import { bytes } from '../../lib/api'
import { weight, type Item, type Source } from '../../lib/gallery'
import { cx } from '../ui'
import { Photo } from './Photo'

const COLS = [[2, 4], [3, 6], [5, 9], [7, 13]] // phone, wide screen
const SIZE = 'm30.gallery.size'

export function useSize() {
  const [size, set] = useState(() => { try { return Math.min(3, Math.max(0, Number(localStorage.getItem(SIZE) ?? 1))) } catch { return 1 } })
  return [size, (n: number) => {
    const v = Math.min(3, Math.max(0, n))
    set(v)
    try { localStorage.setItem(SIZE, String(v)) } catch { /* not kept */ }
  }] as const
}

function useWide() {
  const q = '(min-width: 768px)'
  const [wide, set] = useState(() => matchMedia(q).matches)
  useEffect(() => {
    const m = matchMedia(q), f = () => set(m.matches)
    m.addEventListener('change', f)
    return () => m.removeEventListener('change', f)
  }, [])
  return wide
}

/** Photos by month, or by group where they have one. In select mode a tap marks one, a sideways drag marks a row of them, a month title its month. */
export function Grid({ items, source, size, setSize, selected, onSelect, onOpen }: {
  items: Item[]; source: Source; size: number; setSize: (n: number) => void
  selected?: Set<number>; onSelect: (change: (now: Set<number>) => Set<number>) => void; onOpen: (i: number) => void
}) {
  const box = useRef<HTMLDivElement>(null)
  const cols = COLS[size][useWide() ? 1 : 0]
  const top = useNavTop()
  const drag = useRef<{ id: number; x: number; y: number; i: number; on: boolean; base: Set<number>; active: boolean } | null>(null)
  const skipClick = useRef(false)
  const touches = useRef(new Map<number, { x: number; y: number }>())
  const pinch = useRef(0)

  const months = useMemo(() => {
    const out: { key: string; label: string; year: string; items: { p: Item; i: number }[] }[] = []
    items.forEach((p, i) => {
      const d = new Date(p.taken * 1000), key = p.group !== undefined ? `g${p.group}` : `${d.getFullYear()}-${d.getMonth()}`
      if (out.at(-1)?.key !== key) out.push({ key, label: d.toLocaleDateString(undefined, { month: 'long' }), year: String(d.getFullYear()), items: [] })
      out.at(-1)!.items.push({ p, i })
    })
    return out
  }, [items])

  const cell = (x: number, y: number) => {
    const el = document.elementFromPoint(x, y)?.closest<HTMLElement>('[data-i]')
    return el && box.current?.contains(el) ? Number(el.dataset.i) : -1
  }
  const paint = (x: number, y: number) => {
    const d = drag.current, i = cell(x, y)
    if (!d || i < 0) return
    const next = new Set(d.base)
    for (let k = Math.min(d.i, i); k <= Math.max(d.i, i); k++) if (d.on) next.add(items[k].id); else next.delete(items[k].id)
    onSelect(() => next)
  }

  const down = (e: React.PointerEvent) => {
    touches.current.set(e.pointerId, { x: e.clientX, y: e.clientY })
    skipClick.current = false
    if (touches.current.size === 2) {
      const [a, b] = [...touches.current.values()]
      pinch.current = Math.hypot(a.x - b.x, a.y - b.y)
      drag.current = null
      return
    }
    const i = cell(e.clientX, e.clientY)
    if (selected && i >= 0 && e.button === 0) drag.current = { id: e.pointerId, x: e.clientX, y: e.clientY, i, on: !selected.has(items[i].id), base: new Set(selected), active: false }
  }
  const move = (e: React.PointerEvent) => {
    if (touches.current.has(e.pointerId)) touches.current.set(e.pointerId, { x: e.clientX, y: e.clientY })
    if (touches.current.size === 2 && pinch.current) {
      const [a, b] = [...touches.current.values()], k = Math.hypot(a.x - b.x, a.y - b.y) / pinch.current
      if (k > 1.35 || k < 0.74) { setSize(size + (k > 1 ? -1 : 1)); pinch.current = 0; skipClick.current = true }
      return
    }
    const d = drag.current
    if (!d || d.id !== e.pointerId) return
    if (!d.active) {
      const dx = Math.abs(e.clientX - d.x), dy = Math.abs(e.clientY - d.y)
      if (dx < 10 && dy < 10) return
      if (dx <= dy) { drag.current = null; return } // up or down is scrolling
      d.active = skipClick.current = true
      box.current?.setPointerCapture(e.pointerId)
    }
    const edge = 90, by = e.clientY < edge ? -14 : e.clientY > innerHeight - edge ? 14 : 0
    if (by) window.scrollBy(0, by)
    paint(e.clientX, e.clientY)
  }
  const up = (e: React.PointerEvent) => { touches.current.delete(e.pointerId); drag.current = null; pinch.current = 0 }

  const toggle = (list: Item[], on: boolean) => {
    onSelect((now) => { // from what is selected now: two quick taps can come before the page is drawn again
      const next = new Set(now)
      list.forEach((p) => (on ? next.add(p.id) : next.delete(p.id)))
      return next
    })
  }

  return (
    <div ref={box} onPointerDown={down} onPointerMove={move} onPointerUp={up} onPointerCancel={up} style={{ touchAction: 'pan-y' }} className="mx-[calc(var(--gut)*-1)] select-none [-webkit-touch-callout:none]">
      {months.map((m) => {
        const list = m.items.map((x) => x.p), group = list[0].group !== undefined
        const pick = group ? list.slice(1) : list // of similar ones the first is worth keeping
        const all = !!selected && pick.every((p) => selected.has(p.id)) && (!group || !selected.has(list[0].id))
        const title = group ? <><span className="font-bold">{list.length} similar</span> <span className="text-sm font-medium text-zinc-400">{bytes(weight(pick))} to free · {new Date(list[0].taken * 1000).toLocaleDateString(undefined, { dateStyle: 'medium' })}</span></>
          : <><span className="font-bold">{m.label}</span> <span className="font-medium text-zinc-400">{m.year}</span></>
        return (
          <section key={m.key} className="[contain-intrinsic-size:auto_600px] [content-visibility:auto]">
            <h2 className={cx('sticky z-10 bg-gradient-to-b from-ink/90 via-ink/60 to-transparent px-[var(--gut)] pb-5 pt-3 text-xl', top ? 'top-20 md:top-0' : 'top-0')}>
              {selected
                ? <button aria-pressed={all} onClick={() => { if (group) toggle([list[0]], false); toggle(pick, !all) }} className="flex cursor-pointer items-center gap-2 text-left"><span>{title}</span><span className="shrink-0 rounded-full bg-white/15 px-2.5 py-0.5 text-xs font-medium">{all ? 'Deselect' : group ? 'All but the first' : 'Select'}</span></button>
                : title}
            </h2>
            <div className="grid gap-[2px]" style={{ gridTemplateColumns: `repeat(${cols}, minmax(0, 1fr))` }}>
              {m.items.map(({ p, i }) => {
                const on = selected?.has(p.id)
                return (
                  <button key={p.id} data-i={i} data-id={p.id} aria-pressed={selected ? !!on : undefined}
                    aria-label={`${p.kind === 'video' ? 'Video' : 'Photo'}, ${new Date(p.taken * 1000).toLocaleDateString(undefined, { dateStyle: 'long' })}${p.fav ? ', favourite' : ''}`}
                    onClick={() => { if (skipClick.current) { skipClick.current = false; return } if (selected) toggle([p], !on); else onOpen(i) }}
                    className="relative aspect-square cursor-pointer overflow-hidden bg-white/5 focus-visible:z-10 focus-visible:outline-2 focus-visible:outline-blue-400">
                    <Photo src={source.pic(p, 'thumb')} alt="" lazy decoding="async" draggable={false} className={cx('size-full object-cover transition', on && 'scale-95 opacity-60')} />
                    {p.kind === 'video' && <Play className="absolute bottom-1.5 right-1.5 size-4 drop-shadow" fill="white" />}
                    {p.fav && <Heart className="absolute bottom-1.5 left-1.5 size-4 drop-shadow" fill="white" />}
                    {p.size !== undefined && <span className="absolute inset-x-0 bottom-0 bg-gradient-to-t from-black/70 pb-1 pt-4 text-center text-xs">{bytes(p.size)}</span>}
                    {p.days !== undefined && source.can.includes('purge') && <span className="absolute inset-x-0 bottom-0 bg-gradient-to-t from-black/70 pb-1 pt-4 text-center text-xs">{p.days} days</span>}
                    {selected && <span className={cx('absolute right-1.5 top-1.5 grid size-6 place-items-center rounded-full border-2 border-white shadow', on ? 'bg-blue-500' : 'bg-black/20')}>{on && <Check className="size-4" strokeWidth={3} />}</span>}
                  </button>
                )
              })}
            </div>
          </section>
        )
      })}
    </div>
  )
}
