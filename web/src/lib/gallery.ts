import { api, fileUrl, type Photo } from './api'
import { forget } from './photocache'

/** One picture or video, wherever it comes from. Of somebody else's photo there is no path. */
export type Item = Pick<Photo, 'id' | 'taken' | 'kind' | 'v'> & { path?: string; fav?: boolean; mine?: boolean; by?: string; days?: number; size?: number; group?: number }
export type Album = { id: number; name: string; count: number; cover: number; owner: string; with: number; role: 'owner' | 'add' | 'view'; place: boolean }
export type Point = Item & { lat: number; lon: number }
export type Person = { id: number; name: string; role: '' | 'view' | 'add' }
type Can = 'fav' | 'add' | 'hide' | 'delete' | 'restore' | 'unhide' | 'purge' | 'remove' | 'cover' | 'info'

/** thumb: 400 px; small: 2048 px, for looking; view: the original, for zooming in. */
type Size = 'thumb' | 'small' | 'view'
/** Where a grid of photos comes from, and what can be done with them there. */
export type Source = {
  key: string
  load: (last?: Item) => Promise<{ items: Item[]; total: number; more: boolean }>
  pic: (p: Item, size: Size) => string
  can: Can[]
  empty: [title: string, text: string]
}

const PAGE = 200
const OWN: Can[] = ['fav', 'add', 'hide', 'delete', 'info']
// v: the picture's mark; without one (v=2) it is asked for again each time.
// The server makes a HEIC photo 2048 px in any case: one address, so it isn't loaded twice.
export const own = (p: Pick<Item, 'id' | 'v' | 'path'>, size: Size) => `/api/photos/${p.id}/${size === 'small' && /\.hei[cf]$/i.test(p.path ?? '') ? 'view' : size}?v=${p.v ?? 2}`

export const timeline = (tab: string, empty: Source['empty'], until?: number): Source => ({
  key: `tab:${tab}:${until ?? ''}`, can: OWN, pic: own, empty,
  load: async (last) => {
    const from = last ? `&before=${last.taken}&beforeId=${last.id}` : until ? `&before=${until + 1}` : ''
    const r = await api<{ photos: Item[]; total: number }>(`/api/photos?limit=${PAGE}${tab && `&tab=${tab}`}${from}`)
    return { items: r.photos, total: r.total, more: tab !== 'recent' && r.photos.length === PAGE }
  },
})

export const albumPic = (cid: number, pid: number, size: Size) => `/api/collections/${cid}/photos/${pid}/${size === 'small' ? 'view' : size}`

export const albumSource = (a: Album): Source => ({
  key: `album:${a.id}`, pic: (p, size) => (p.mine ? own(p, size) : albumPic(a.id, p.id, size)),
  can: a.role === 'owner' ? ['remove', 'cover', 'add', 'info'] : a.role === 'add' ? ['remove', 'info'] : ['info'],
  empty: ['No photos in here yet', a.role === 'view' ? `${a.owner} hasn't added any.` : 'Select photos in the library and tap “Add to”.'],
  load: async () => {
    const r = await api<{ photos: Item[] }>(`/api/collections/${a.id}/photos`)
    return { items: r.photos, total: r.photos.length, more: false }
  },
})

export const vaultSource = (box: 'hidden' | 'deleted'): Source => ({
  key: box, pic: (p, size) => `/api/photos/${box}/${p.id}/${size === 'small' ? 'view' : size}`,
  can: box === 'hidden' ? ['unhide'] : ['restore', 'purge'],
  empty: box === 'hidden' ? ['Nothing hidden', 'Select photos in the library and tap “Hide”.'] : ['Nothing deleted', 'Deleted photos stay here for 30 days.'],
  load: async () => {
    const r = await api<{ photos: Item[] }>(`/api/photos/${box}`)
    return { items: r.photos, total: r.photos.length, more: false }
  },
})

/** Groups of photos that look alike, the best one of each first. */
export const similarSource = (waiting: (n: number) => void): Source => ({
  key: 'similar', can: OWN, pic: own, empty: ['No similar photos', 'Photos that look alike show up here.'],
  load: async () => {
    const r = await api<{ groups: Item[][]; waiting: number }>('/api/photos/similar')
    waiting(r.waiting)
    const items = r.groups.flatMap((g) => g.map((p) => ({ ...p, group: g[0].id })))
    return { items, total: items.length, more: false }
  },
})

export const fixedSource = (key: string, items: Item[]): Source => ({
  key, can: OWN, pic: own, empty: ['No photos', ''], load: async () => ({ items, total: items.length, more: false }),
})

/** Sends ids in groups: the server takes 1000 at a time. */
export async function act(path: string, items: Item[], extra: object = {}) {
  if (/^\/api\/photos\/(hide|delete)$/.test(path)) void forget(items.map((p) => p.id)) // before it is asked: part of it may work
  for (let i = 0; i < items.length; i += 1000) await api(path, { body: { ids: items.slice(i, i + 1000).map((p) => p.id), ...extra } })
}

export const download = (s: Source, p: Item) => (p.path ? fileUrl(`photos/${p.path}`) : s.pic(p, 'view'))
export const weight = (l: Item[]) => l.reduce((n, p) => n + (p.size ?? 0), 0)
export const plural = (n: number, one = 'photo') => `${n.toLocaleString()} ${one}${n === 1 ? '' : 's'}`
