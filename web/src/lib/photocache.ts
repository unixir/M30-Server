// The user's own photos, kept in this browser so that mobile data isn't spent twice on the same picture. Two rings of
// a fixed size: when one is full, its oldest pictures make room. (Service workers and CacheStorage need https.)
// A hidden or deleted photo must not stay: it is dropped at once here, and in other browsers by check().
import { api } from './api'

type Ring = 'thumb' | 'view'
type Kept = { url: string; tag: string; blob: Blob } // tag = id:mark:bytes, the mark changes with the picture
const MAX = { thumb: 150e6, view: 600e6 }
const OWN = /^\/api\/photos\/(\d+)\/(thumb|small|view)\?v=[0-9a-f]{8}$/ // not the shared, hidden and deleted ones
const CHECKED = 'm30-photos-checked'

let db: Promise<IDBDatabase> | undefined
const open = () => (db ??= new Promise((ok, fail) => {
  const r = indexedDB.open('m30-photos', 1)
  r.onupgradeneeded = () => {
    for (const ring of ['thumb', 'view']) {
      const s = r.result.createObjectStore(ring, { autoIncrement: true })
      s.createIndex('url', 'url', { unique: true })
      s.createIndex('tag', 'tag')
    }
  }
  r.onsuccess = () => ok(r.result)
  r.onerror = () => fail(r.error)
}))
const done = <T,>(r: IDBRequest<T>) => new Promise<T>((ok, fail) => { r.onsuccess = () => ok(r.result); r.onerror = () => fail(r.error) })
const finished = (t: IDBTransaction) => new Promise<void>((ok, fail) => { t.oncomplete = () => ok(); t.onabort = () => fail(t.error) })
const size = (tag: string) => Number(tag.split(':')[2])

/** The tags of all pictures of a ring, without reading the pictures. */
async function tags(ring: Ring) {
  const list: string[] = []
  const r = (await open()).transaction(ring).objectStore(ring).index('tag').openKeyCursor()
  await new Promise<void>((ok, fail) => {
    r.onsuccess = () => { if (r.result) { list.push(r.result.key as string); r.result.continue() } else ok() }
    r.onerror = () => fail(r.error)
  })
  return list
}

const total: Partial<Record<Ring, Promise<number>>> = {} // shortcut: another tab's additions count after the next page load
async function keep(ring: Ring, k: Kept) {
  let sum = await (total[ring] ??= tags(ring).then((l) => l.reduce((n, t) => n + size(t), 0)))
  const t = (await open()).transaction(ring, 'readwrite'), s = t.objectStore(ring), end = finished(t)
  const c = s.openCursor()
  c.onsuccess = () => {
    if (c.result && sum + k.blob.size > MAX[ring]) { sum -= size((c.result.value as Kept).tag); c.result.delete(); c.result.continue() } else s.add(k)
  }
  try { await end } catch (e) {
    delete total[ring] // counted again next time
    if ((e as Error)?.name === 'QuotaExceededError') MAX[ring] = Math.max(0, sum * 0.8) // this browser gives less room
    throw e
  }
  total[ring] = Promise.resolve(sum + k.blob.size)
}

let line: Promise<unknown> = Promise.resolve() // one picture is stored at a time, so the count stays right
const loading = new Map<string, Promise<Blob>>()
async function load(url: string, id: string, ring: Ring): Promise<Blob> {
  const hit = await open().then((d) => done<Kept | undefined>(d.transaction(ring).objectStore(ring).index('url').get(url))).catch(() => undefined)
  if (hit) return hit.blob
  const r = await fetch(url), mark = r.headers.get('X-Photo')
  if (!r.ok) throw new Error(`${r.status}`)
  const blob = await r.blob()
  if (mark && blob.size < MAX[ring] / 10) line = line.then(() => keep(ring, { url, tag: `${id}:${mark}:${blob.size}`, blob })).catch(() => { /* it was shown, just not kept */ })
  return blob
}

/** An address for an <img>; revoke it afterwards. Falls back to the normal address, which then shows or reports the error. */
export async function photo(url: string): Promise<string> {
  const m = OWN.exec(url)
  if (!m) return url
  void check()
  let p = loading.get(url)
  if (!p) loading.set(url, p = load(url, m[1], m[2] === 'thumb' ? 'thumb' : 'view').finally(() => loading.delete(url)))
  return p.then((b) => URL.createObjectURL(b), () => url)
}

/** Drops these photos from this browser. */
export async function forget(ids: number[]) {
  try {
    await line
    const gone = new Set(ids), t = (await open()).transaction(['thumb', 'view'], 'readwrite'), end = finished(t)
    for (const ring of ['thumb', 'view'] as const) {
      const r = t.objectStore(ring).index('tag').openKeyCursor()
      r.onsuccess = () => { if (!r.result) return; if (gone.has(parseInt(r.result.key as string))) t.objectStore(ring).delete(r.result.primaryKey); r.result.continue() }
      delete total[ring]
    }
    await end
  } catch { /* nothing is kept */ }
}

/** Drops everything, at logout. */
export async function forgetAll() {
  try {
    await line
    const t = (await open()).transaction(['thumb', 'view'], 'readwrite'), end = finished(t)
    for (const ring of ['thumb', 'view'] as const) { t.objectStore(ring).clear(); delete total[ring] }
    await end
  } catch { /* nothing is kept */ }
}

let checking = false
/** At most every 6 hours: asks which of the kept photos are gone, hidden or changed since, and drops those. */
async function check() {
  if (checking || Date.now() - Number(localStorage.getItem(CHECKED)) < 6 * 3600e3) return
  checking = true
  try {
    const have: Record<string, string> = {}
    for (const t of [...await tags('view'), ...await tags('thumb')]) { const [id, mark] = t.split(':'); have[id] = have[id] && have[id] !== mark ? '-' : mark }
    const l = Object.entries(have)
    for (let i = 0; i < l.length; i += 20000) await forget((await api<{ gone: number[] }>('/api/photos/kept', { body: { photos: Object.fromEntries(l.slice(i, i + 20000)) } })).gone)
    localStorage.setItem(CHECKED, String(Date.now()))
  } catch { checking = false /* with the next photo */ }
}
