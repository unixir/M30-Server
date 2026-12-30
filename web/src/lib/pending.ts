// Files that are still being uploaded, kept in this browser so that a refresh or a crash doesn't lose them.
// The files are in IndexedDB; how far each one is, in localStorage (small, and written at once even while the page closes).
export type Pending = { key: string; user: number; dir: string; file: File }
type Mark = { sent: number; beat: number } // beat = when a page last worked on it; 0 = that page was closed

const MARK = 'm30-upload:'
const STALE = 150_000 // browsers slow timers of background tabs down to one a minute
const MAX = 1 << 30 // shortcut: bigger files aren't copied (the page asks before it closes instead), raise it if needed

const store = (mode: IDBTransactionMode) => new Promise<IDBObjectStore>((ok, fail) => {
  const r = indexedDB.open('m30-uploads', 1)
  r.onupgradeneeded = () => r.result.createObjectStore('files', { keyPath: 'key' })
  r.onsuccess = () => {
    const tx = r.result.transaction('files', mode)
    tx.oncomplete = tx.onabort = () => r.result.close()
    ok(tx.objectStore('files'))
  }
  r.onerror = () => fail(r.error)
})

const read = (key: string): Mark | null => {
  try { return JSON.parse(localStorage.getItem(MARK + key) ?? 'null') } catch { return null }
}
const write = (key: string, m: Mark) => { try { localStorage.setItem(MARK + key, JSON.stringify(m)) } catch { /* full: it starts again from 0 */ } }

/** Resolves to false when this browser can't store the file (private window, no space, too big). */
export async function keep(p: Pending): Promise<boolean> {
  if (p.file.size > MAX) return false
  try {
    const s = await store('readwrite')
    return await new Promise((ok) => {
      s.put(p)
      s.transaction.oncomplete = () => { s.transaction.db.close(); ok(true) }
      s.transaction.onabort = () => { s.transaction.db.close(); ok(false) }
    })
  } catch {
    return false
  }
}

export function mark(key: string, sent: number) { write(key, { sent, beat: Date.now() }) }
export function release(key: string) { write(key, { sent: read(key)?.sent ?? 0, beat: 0 }) }
export async function forget(key: string) {
  localStorage.removeItem(MARK + key)
  try { (await store('readwrite')).delete(key) } catch { /* nothing was stored */ }
}

/** Takes over this user's files that no open page is working on any more. */
export async function claim(user: number): Promise<(Pending & { sent: number })[]> {
  try {
    const s = await store('readonly')
    const all = await new Promise<Pending[]>((ok, fail) => {
      const r = s.getAll()
      r.onsuccess = () => ok(r.result)
      r.onerror = () => fail(r.error)
    })
    return all.filter((p) => p.user === user && Date.now() - (read(p.key)?.beat ?? 0) > STALE).map((p) => {
      const sent = read(p.key)?.sent ?? 0
      mark(p.key, sent)
      return { ...p, sent }
    })
  } catch {
    return []
  }
}
