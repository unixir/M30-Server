import { EyeOff, FolderPlus, FolderMinus, Heart, Image as Cover, Images, RotateCcw, Trash2, ZoomIn, ZoomOut } from 'lucide-react'
import { useCallback, useEffect, useRef, useState, type ReactNode } from 'react'
import { createPortal } from 'react-dom'
import { api, ApiError, bytes } from '../../lib/api'
import { act as send, plural, weight, type Item, type Source } from '../../lib/gallery'
import { Button, cx, Empty, IconButton, Modal, Spinner, toast } from '../ui'
import { AddTo } from './Collections'
import { Grid, useSize } from './Grid'
import { Viewer, type Act } from './Viewer'

type Doing = Act | 'remove' | 'cover'
const ASK: Partial<Record<Doing, { title: (n: string) => string; text: string; yes: string }>> = {
  delete: { title: (n) => `Delete ${n}?`, text: 'You can get them back from Recently deleted for 30 days. After that, or when you delete them there too, their space is free.', yes: 'Delete' },
  purge: { title: (n) => `Delete ${n} forever?`, text: "This can't be undone.", yes: 'Delete forever' },
  hide: { title: (n) => `Hide ${n}?`, text: 'They move to the Hidden folder, which only opens with its password. They also disappear from collections, Drive and the map.', yes: 'Hide' },
}
const DONE: Partial<Record<Doing, string>> = { delete: 'moved to Recently deleted', purge: 'deleted', hide: 'hidden', restore: 'restored', unhide: 'back in the library', remove: 'removed from the collection' }

/** A grid of photos with selecting, the viewer and every action that is possible there. */
export function PhotoList({ source, title, buttons, albumId, onChange, onLocked, empty, start, pick }: {
  source: Source; title: (total: number) => ReactNode; buttons?: (reload: () => void) => ReactNode
  albumId?: number; onChange?: () => void; onLocked?: () => void; empty?: ReactNode; start?: ReactNode
  pick?: { min: number; max: number; done: (l: Item[]) => void } // only choosing photos, in the order they are tapped
}) {
  const [items, setItems] = useState<Item[]>([])
  const [total, setTotal] = useState(0)
  const [more, setMore] = useState(true)
  const [loading, setLoading] = useState(true)
  const [open, setOpen] = useState<number>()
  const [selected, setSelected] = useState<Set<number>>()
  const [ask, setAsk] = useState<{ what: Doing; list: Item[] }>()
  const [adding, setAdding] = useState<Item[]>()
  const [busy, setBusy] = useState(false)
  const [size, setSize] = useSize()
  const end = useRef<HTMLDivElement>(null)
  const run = useRef(0) // counts loads, so that a late answer of an earlier one is thrown away
  const running = useRef(false)

  const fail = useCallback((e: unknown) => {
    if (e instanceof ApiError && e.status === 423 && onLocked) onLocked()
    else toast((e as Error).message, 'err')
  }, [onLocked])

  const load = useCallback(async (last?: Item) => {
    if (last && running.current) return
    const n = ++run.current
    running.current = true
    setLoading(true)
    try {
      const r = await source.load(last)
      if (n !== run.current) return
      setItems((old) => { // a photo that arrived meanwhile must not show twice
        const have = new Set(last ? old.map((p) => p.id) : [])
        return [...(last ? old : []), ...r.items.filter((p) => !have.has(p.id))]
      })
      setTotal(r.total)
      setMore(r.more)
    } catch (e) {
      if (n === run.current) { setMore(false); fail(e) }
    } finally {
      if (n === run.current) { running.current = false; setLoading(false) }
    }
  }, [source, fail])
  const reload = useCallback(() => { load() }, [load])

  const picking = !!pick
  useEffect(() => { setItems([]); setSelected(picking ? new Set() : undefined); setOpen(undefined); load() }, [load, picking])
  const last = items.at(-1)
  useEffect(() => {
    if (!end.current || !more || !last) return
    const io = new IntersectionObserver((e) => { if (e[0].isIntersecting) load(last) }, { rootMargin: '1200px' })
    io.observe(end.current)
    return () => io.disconnect()
  }, [load, more, last])
  useEffect(() => { if (open !== undefined && more && last && open > items.length - 10) load(last) }, [open, items.length, more, last, load])
  useEffect(() => {
    if (!selected || picking) return
    const k = (e: KeyboardEvent) => { if (e.key === 'Escape' && !ask && !adding) setSelected(undefined) }
    window.addEventListener('keydown', k)
    return () => window.removeEventListener('keydown', k)
  }, [selected, ask, adding, picking])

  const gone = (list: Item[]) => {
    const ids = new Set(list.map((p) => p.id)), rest = items.filter((p) => !ids.has(p.id))
    const left = rest.filter((p, i) => p.group === undefined || rest[i - 1]?.group === p.group || rest[i + 1]?.group === p.group) // one alone is no group
    setItems(left)
    setTotal((t) => Math.max(0, t - (items.length - left.length)))
    if (open !== undefined) setOpen(left.length ? Math.min(open, left.length - 1) : undefined)
  }
  const go = async (what: Doing, list: Item[]) => {
    if (busy || !list.length) return
    setBusy(true)
    try {
      if (what === 'fav') {
        const on = !list.every((p) => p.fav)
        await send('/api/photos/favorite', list, { on })
        const ids = new Set(list.map((p) => p.id))
        if (!on && source.key.startsWith('tab:favorites')) gone(list)
        else setItems((old) => old.map((p) => (ids.has(p.id) ? { ...p, fav: on } : p)))
      } else if (what === 'cover') {
        await api(`/api/collections/${albumId}`, { method: 'PUT', body: { cover: list[0].id } })
        toast('Cover changed')
      } else {
        await send({ delete: '/api/photos/delete', hide: '/api/photos/hide', restore: '/api/photos/deleted/restore', unhide: '/api/photos/hidden/restore', purge: '/api/photos/deleted/purge', remove: `/api/collections/${albumId}/remove`, add: '' }[what], list)
        gone(list)
        toast(`${plural(list.length)} ${DONE[what]}`)
      }
      setAsk(undefined)
      setSelected(undefined)
      onChange?.()
    } catch (e) {
      setAsk(undefined)
      if (what === 'hide' && e instanceof ApiError && e.status === 409) toast('First set a password: Collections → Hidden', 'err')
      else fail(e)
      load() // part of it may have worked
    } finally {
      setBusy(false)
    }
  }
  const act = (what: Doing, list: Item[]) => {
    if (what === 'add') setAdding(list)
    else if (ASK[what]) setAsk({ what, list })
    else go(what, list)
  }
  const chosen = selected ? items.filter((p) => selected.has(p.id)) : []
  const choose = (change: (now: Set<number>) => Set<number>) => setSelected((now) => {
    if (!now || !pick) return now && change(now)
    const next = [...change(now)]
    return new Set(pick.max === 1 ? next.slice(-1) : next.slice(0, pick.max))
  })
  const picked = () => pick?.done([...selected ?? []].flatMap((id) => items.find((p) => p.id === id) ?? []))
  const can = (c: Source['can'][number]) => source.can.includes(c)

  return (
    <div className={cx(selected && 'pb-24')}>
      <div className="mb-2 flex flex-wrap items-center justify-between gap-3">
        <div className="min-w-0">{title(total)}</div>
        <div className="flex flex-wrap items-center gap-2">
          {items.length > 0 && !selected && <>
            <IconButton label="Smaller pictures" disabled={size === 3} onClick={() => setSize(size + 1)}><ZoomOut className="size-4" /></IconButton>
            <IconButton label="Larger pictures" disabled={size === 0} onClick={() => setSize(size - 1)}><ZoomIn className="size-4" /></IconButton>
          </>}
          {!selected && buttons?.(reload)}
          {items.length > 0 && !pick && source.can.some((c) => c !== 'info') && <Button className="!h-9 !rounded-full" onClick={() => setSelected(selected ? undefined : new Set())}>{selected ? 'Cancel' : 'Select'}</Button>}
        </div>
      </div>
      {start}
      {items.length ? <Grid {...{ items, source, size, setSize, selected }} onSelect={choose} onOpen={setOpen} />
        : !loading && (empty ?? <Empty icon={<Images className="size-8" />} title={source.empty[0]}>{source.empty[1]}</Empty>)}
      <div ref={end} className="grid place-items-center py-6">{loading && <Spinner />}</div>

      {selected && createPortal(
        <div role="toolbar" aria-label="Selected photos" className="fixed inset-x-0 bottom-0 z-[45] border-t border-white/10 bg-zinc-900/85 px-4 pb-[max(0.75rem,env(safe-area-inset-bottom))] pt-3 backdrop-blur-xl">
          {pick ? (
            <div className="mx-auto flex max-w-2xl items-center justify-between gap-3">
              <div aria-live="polite" className="text-sm font-semibold">{selected.size ? `${selected.size} of ${pick.max} chosen` : pick.max > 1 ? `Choose ${pick.min} to ${pick.max} photos` : 'Choose a photo'}</div>
              <Button variant="primary" disabled={selected.size < pick.min} onClick={picked}>Done</Button>
            </div>
          ) : <div className="mx-auto flex max-w-2xl items-center justify-between gap-1">
            {can('fav') && <Tool label="Favourite" disabled={!chosen.length || busy} onClick={() => act('fav', chosen)}><Heart className="size-6" fill={chosen.length && chosen.every((p) => p.fav) ? 'currentColor' : 'none'} /></Tool>}
            {can('add') && <Tool label="Add to" disabled={!chosen.length || busy} onClick={() => act('add', chosen.filter((p) => p.mine !== false))}><FolderPlus className="size-6" /></Tool>}
            {can('cover') && <Tool label="Cover" disabled={chosen.length !== 1 || busy} onClick={() => act('cover', chosen)}><Cover className="size-6" /></Tool>}
            {can('restore') && <Tool label="Restore" disabled={!chosen.length || busy} onClick={() => act('restore', chosen)}><RotateCcw className="size-6" /></Tool>}
            {can('unhide') && <Tool label="Unhide" disabled={!chosen.length || busy} onClick={() => act('unhide', chosen)}><RotateCcw className="size-6" /></Tool>}
            <div aria-live="polite" className="min-w-0 flex-1 text-center text-sm font-semibold">{chosen.length ? `${plural(chosen.length)} selected${weight(chosen) ? ` · ${bytes(weight(chosen))}` : ''}` : 'Select photos'}</div>
            {can('remove') && <Tool label="Remove" disabled={!chosen.length || busy} onClick={() => act('remove', chosen)}><FolderMinus className="size-6" /></Tool>}
            {can('hide') && <Tool label="Hide" disabled={!chosen.length || busy} onClick={() => act('hide', chosen)}><EyeOff className="size-6" /></Tool>}
            {can('delete') && <Tool label="Delete" disabled={!chosen.length || busy} onClick={() => act('delete', chosen)}><Trash2 className="size-6" /></Tool>}
            {can('purge') && <Tool label="Delete" disabled={!chosen.length || busy} onClick={() => act('purge', chosen)}><Trash2 className="size-6" /></Tool>}
          </div>}
        </div>, document.body)}
      <Viewer items={items} index={open} setIndex={setOpen} source={source} act={(a, p) => act(a, [p])} paused={!!ask || !!adding} />
      {createPortal(
        <Modal open={!!ask} onClose={() => setAsk(undefined)} title={ask && ASK[ask.what]?.title(plural(ask.list.length))}>
          <p className="mb-5 text-sm text-zinc-300">{ask && ASK[ask.what]?.text}</p>
          <div className="flex justify-end gap-2">
            <Button onClick={() => setAsk(undefined)}>Cancel</Button>
            <Button variant="danger" loading={busy} onClick={() => ask && go(ask.what, ask.list)}>{ask && ASK[ask.what]?.yes}</Button>
          </div>
        </Modal>, document.body)}
      <AddTo items={adding} onClose={(ok) => { setAdding(undefined); if (ok) { setSelected(undefined); onChange?.() } }} />
    </div>
  )
}

function Tool({ label, children, ...rest }: React.ButtonHTMLAttributes<HTMLButtonElement> & { label: string }) {
  return <button {...rest} className="flex min-w-14 cursor-pointer flex-col items-center gap-0.5 rounded-xl px-1 py-1 text-[11px] text-blue-400 hover:bg-white/10 focus-visible:outline-2 focus-visible:outline-blue-400 disabled:pointer-events-none disabled:text-zinc-600">{children}{label}</button>
}
