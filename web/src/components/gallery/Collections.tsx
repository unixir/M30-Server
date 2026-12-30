import { CalendarHeart, ChevronRight, Clock, Copy, EyeOff, Heart, Images, LayoutGrid, Lock, MapPin, Pencil, Play, Plus, Smartphone, Trash2, UserPlus, Users } from 'lucide-react'
import { useEffect, useMemo, useState, type ReactNode } from 'react'
import { createPortal } from 'react-dom'
import { api, useApi } from '../../lib/api'
import { act, albumPic, albumSource, plural, type Album, type Item, type Person } from '../../lib/gallery'
import { useUser } from '../../App'
import { Button, Empty, IconButton, Modal, PromptModal, Spinner, toast } from '../ui'
import { PhotoList } from './PhotoList'

const err = (e: unknown) => toast((e as Error).message, 'err')
const Top = ({ children }: { children: ReactNode }) => createPortal(children, document.body)

function Cover({ a, className }: { a: Album; className?: string }) {
  return a.cover
    ? <img src={albumPic(a.id, a.cover, 'thumb')} alt="" loading="lazy" className={`size-full object-cover ${className ?? ''}`} />
    : <span className="grid size-full place-items-center bg-white/5 text-zinc-500"><Images className="size-8" /></span>
}

/** The Collections page, in the order of the iPhone: own, shared, kinds, utilities. */
export function Collections({ go }: { go: (v: string) => void }) {
  const { data, error, reload } = useApi<Album[]>('/api/collections')
  const [naming, setNaming] = useState(false)
  const create = (name: string) => api<{ id: number }>('/api/collections', { body: { name } }).then((r) => { setNaming(false); go(`c${r.id}`) }).catch(err)
  if (!data) return error ? <Empty icon={<Images className="size-8" />} title="Collections can't be loaded"><Button onClick={reload}>Try again</Button></Empty> : <div className="grid place-items-center py-20"><Spinner /></div>
  const mine = data.filter((a) => a.role === 'owner'), shared = data.filter((a) => a.role !== 'owner')
  const cards = (l: Album[]) => (
    <div className="grid grid-cols-2 gap-4 sm:grid-cols-3 lg:grid-cols-4 xl:grid-cols-5">
      {l.map((a) => (
        <button key={a.id} onClick={() => go(`c${a.id}`)} className="group cursor-pointer text-left focus-visible:outline-none">
          <div className="relative aspect-square overflow-hidden rounded-2xl shadow-lg group-focus-visible:outline-2 group-focus-visible:outline-blue-400">
            <Cover a={a} className="transition duration-300 group-hover:scale-105" />
            {a.with > 0 && <span className="absolute right-2 top-2 rounded-full bg-black/60 p-1.5"><Users className="size-4" aria-label="Shared" /></span>}
          </div>
          <div className="mt-2 truncate text-sm font-semibold">{a.name}</div>
          <div className="text-xs text-zinc-400">{a.count.toLocaleString()}{a.role !== 'owner' && ` · from ${a.owner}`}</div>
        </button>
      ))}
    </div>
  )
  return (
    <div className="space-y-8">
      <section>
        <div className="mb-3 flex items-center justify-between"><h2 className="text-xl font-bold">My collections</h2><IconButton label="New collection" onClick={() => setNaming(true)}><Plus className="size-5" /></IconButton></div>
        {mine.length ? cards(mine) : <button onClick={() => setNaming(true)} className="w-full cursor-pointer rounded-2xl border border-dashed border-white/20 p-8 text-sm text-zinc-400 hover:bg-white/5">Make your first collection, for example “Goa 2026”</button>}
      </section>
      {shared.length > 0 && <section><h2 className="mb-3 text-xl font-bold">Shared with me</h2>{cards(shared)}</section>}
      <Rows title="Discover" go={go} rows={[['favorites', 'Favourites', <Heart />], ['recent', 'Recently added', <Clock />], ['onthisday', 'On this day', <CalendarHeart />], ['map', 'Places', <MapPin />], ['videos', 'Videos', <Play />], ['screenshots', 'Screenshots', <Smartphone />]]} />
      <Rows title="Create" go={go} rows={[['layouts', 'Photo grids', <LayoutGrid />]]} />
      <Rows title="Utilities" go={go} rows={[['similar', 'Similar photos', <Copy />], ['hidden', 'Hidden', <EyeOff />, true], ['deleted', 'Recently deleted', <Trash2 />]]} />
      <PromptModal open={naming} title="New collection" label="Name" onSubmit={create} onClose={() => setNaming(false)} />
    </div>
  )
}

function Rows({ title, rows, go }: { title: string; rows: [string, string, ReactNode, boolean?][]; go: (v: string) => void }) {
  return (
    <section>
      <h2 className="mb-3 text-xl font-bold">{title}</h2>
      <div className="divide-y divide-white/10 overflow-hidden rounded-2xl bg-white/[0.05]">
        {rows.map(([v, label, icon, lock]) => (
          <button key={v} onClick={() => go(v)} className="flex w-full cursor-pointer items-center gap-4 px-4 py-3.5 text-left hover:bg-white/5 focus-visible:bg-white/10 focus-visible:outline-none">
            <span className="text-blue-400 [&_svg]:size-5">{icon}</span><span className="flex-1">{label}</span>{lock && <Lock className="size-4 text-zinc-500" aria-label="Locked" />}<ChevronRight className="size-4 text-zinc-500" />
          </button>
        ))}
      </div>
    </section>
  )
}

export function AlbumPage({ id, back }: { id: number; back: () => void }) {
  const { user } = useUser()
  const { data, error, reload } = useApi<Album[]>('/api/collections')
  const a = data?.find((x) => x.id === id)
  const [dialog, setDialog] = useState<'name' | 'share' | 'end'>()
  // Only what changes the list of photos makes a new source; a new cover or name must not reload the page.
  const source = useMemo(() => (a ? albumSource(a) : undefined), [a?.id, a?.role]) // eslint-disable-line react-hooks/exhaustive-deps
  if (!a || !source) return data || error ? <Empty icon={<Images className="size-8" />} title={error ? "This collection can't be loaded" : "This collection doesn't exist any more"}><Button onClick={back}>All collections</Button></Empty> : <div className="grid place-items-center py-20"><Spinner /></div>
  const own = a.role === 'owner'
  const rename = (name: string) => api(`/api/collections/${id}`, { method: 'PUT', body: { name } }).then(() => { setDialog(undefined); reload() }).catch(err)
  const finish = () => api(own ? `/api/collections/${id}` : `/api/collections/${id}/members/${user.id}`, { method: 'DELETE' }).then(back).catch(err)
  return (
    <>
      <PhotoList source={source} albumId={id} onChange={reload}
        title={(n) => <><h1 className="truncate text-3xl font-bold tracking-tight">{a.name}</h1><p className="text-sm text-zinc-400">{plural(n)}{own ? a.with > 0 && ` · shared with ${a.with}` : ` · shared by ${a.owner}`}</p></>}
        buttons={() => <>
          {own && <IconButton label="Rename" onClick={() => setDialog('name')}><Pencil className="size-4" /></IconButton>}
          {own && <IconButton label="Share" onClick={() => setDialog('share')}><UserPlus className="size-5" /></IconButton>}
          <IconButton label={own ? 'Delete collection' : 'Leave collection'} onClick={() => setDialog('end')}><Trash2 className="size-4" /></IconButton>
        </>} />
      <Top><PromptModal open={dialog === 'name'} title="Rename collection" label="Name" initial={a.name} onSubmit={rename} onClose={() => setDialog(undefined)} /></Top>
      <Top>
        <Modal open={dialog === 'end'} onClose={() => setDialog(undefined)} title={own ? `Delete “${a.name}”?` : `Leave “${a.name}”?`}>
          <p className="mb-5 text-sm text-zinc-300">{own ? `The photos stay in your library.${a.with ? ' The people you share it with lose access.' : ''}` : 'You no longer see it, and the photos you added leave it too. They stay in your library.'}</p>
          <div className="flex justify-end gap-2"><Button onClick={() => setDialog(undefined)}>Cancel</Button><Button variant="danger" onClick={finish}>{own ? 'Delete collection' : 'Leave'}</Button></div>
        </Modal>
      </Top>
      <Top><Modal open={dialog === 'share'} onClose={() => { setDialog(undefined); reload() }} title={`Share “${a.name}”`}><Share a={a} changed={reload} /></Modal></Top>
    </>
  )
}

function Share({ a, changed }: { a: Album; changed: () => void }) {
  const [people, setPeople] = useState<Person[]>()
  useEffect(() => {
    Promise.all([api<Person[]>('/api/photos/people'), api<Person[]>(`/api/collections/${a.id}/members`)])
      .then(([all, in_]) => setPeople(all.map((p) => ({ ...p, role: in_.find((m) => m.id === p.id)?.role ?? '' })))).catch(err)
  }, [a.id])
  const set = async (p: Person, role: Person['role']) => {
    const url = `/api/collections/${a.id}/members/${p.id}`
    try {
      await (role ? api(url, { method: 'PUT', body: { role } }) : api(url, { method: 'DELETE' }))
      setPeople((l) => l?.map((x) => (x.id === p.id ? { ...x, role } : x)))
    } catch (e) { err(e) }
  }
  if (!people) return <Spinner />
  return (
    <div className="space-y-4 text-sm">
      {people.length ? people.map((p) => (
        <label key={p.id} className="flex items-center justify-between gap-3">
          <span className="font-medium">{p.name}</span>
          <select value={p.role} onChange={(e) => set(p, e.target.value as Person['role'])} className="h-10 cursor-pointer rounded-xl border border-white/10 bg-zinc-800 px-3">
            <option value="">No access</option><option value="view">Can look</option><option value="add">Can look and add</option>
          </select>
        </label>
      )) : <p className="text-zinc-400">There is nobody else on this server yet. An admin can add people in Settings.</p>}
      <label className="flex cursor-pointer items-start gap-3 border-t border-white/10 pt-4">
        <input type="checkbox" checked={a.place} onChange={(e) => api(`/api/collections/${a.id}`, { method: 'PUT', body: { place: e.target.checked } }).then(changed).catch(err)} className="mt-0.5 size-5 accent-blue-500" />
        <span>Share the original pictures<span className="mt-0.5 block text-xs text-zinc-400">They hold the place where they were taken. Without this, people get a smaller copy without it. Videos are always sent as they are and may contain the place.</span></span>
      </label>
    </div>
  )
}

/** "Add to…": pick a collection or make a new one. */
export function AddTo({ items, onClose }: { items?: Item[]; onClose: (added: boolean) => void }) {
  const { data } = useApi<Album[]>(items ? '/api/collections' : null)
  const [name, setName] = useState('')
  const [busy, setBusy] = useState(false)
  useEffect(() => setName(''), [items])
  const add = async (a?: Album) => {
    if (!items || busy) return
    setBusy(true)
    try {
      const id = a?.id ?? (await api<{ id: number }>('/api/collections', { body: { name } })).id
      await act(`/api/collections/${id}/photos`, items)
      toast(`${plural(items.length)} added to “${a?.name ?? name.trim()}”`)
      onClose(true)
    } catch (e) { err(e) } finally { setBusy(false) }
  }
  return (
    <Top>
      <Modal open={!!items} onClose={() => onClose(false)} title="Add to a collection">
        <form className="mb-4 flex gap-2" onSubmit={(e) => { e.preventDefault(); if (name.trim()) add() }}>
          <input aria-label="Name of a new collection" placeholder="New collection" maxLength={120} value={name} onChange={(e) => setName(e.target.value)} className="h-10 min-w-0 flex-1 rounded-xl border border-white/10 bg-white/5 px-3 text-base outline-none focus:border-blue-400" />
          <Button type="submit" variant="primary" disabled={!name.trim() || busy}>Create</Button>
        </form>
        {!data ? <Spinner /> : (
          <div className="max-h-[50vh] space-y-1 overflow-y-auto">
            {data.filter((a) => a.role !== 'view').map((a) => (
              <button key={a.id} disabled={busy} onClick={() => add(a)} className="flex w-full cursor-pointer items-center gap-3 rounded-xl p-2 text-left hover:bg-white/10 focus-visible:bg-white/10 focus-visible:outline-none">
                <span className="size-12 shrink-0 overflow-hidden rounded-lg"><Cover a={a} /></span>
                <span className="min-w-0"><span className="block truncate font-medium">{a.name}</span><span className="text-xs text-zinc-400">{plural(a.count)}{a.role !== 'owner' && ` · from ${a.owner}`}</span></span>
              </button>
            ))}
          </div>
        )}
      </Modal>
    </Top>
  )
}
