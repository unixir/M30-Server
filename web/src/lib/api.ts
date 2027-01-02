import { useCallback, useEffect, useState, useSyncExternalStore } from 'react'
import { claim, forget, keep, mark, release } from './pending'

export type User = { id: number; name: string; admin: boolean; guest: boolean }
export type Entry = { name: string; dir: boolean; size: number; mtime: number; path?: string }
export type Photo = { id: number; path: string; taken: number; kind: 'image' | 'video'; v?: string }
export type Sub = { label: string; url: string; path: string; default?: boolean }
export type Movie = {
  path: string; name: string; size: number; mtime: number; stream: string; subs: Sub[]
  write: boolean; resume: number; duration: number; watched: number // resume = seconds where this user stopped
  embed?: string // subtitle embedding: "running" or "failed: ..."
}
export type Grant = { path: string; write: boolean }
export type Torrent = {
  id: number; name: string; status: 'queued' | 'downloading' | 'seeding' | 'paused' | 'done' | 'error'
  error?: string; size: number; done: number; progress: number; speed: number; uploaded: number
  peers: number; eta: number; added: number; lowSpace?: boolean
}
export type SystemInfo = {
  hostname: string; uptime: number; load: [number, number, number]; cpus: number
  memTotal: number; memAvail: number; diskTotal: number; diskFree: number; cpuTempC: number
  battery: { present: boolean; capacity: number; status: string; tempC: number }
}

export class ApiError extends Error {
  status: number
  constructor(status: number, message: string) {
    super(message)
    this.status = status
  }
}

export async function api<T = unknown>(path: string, init: { method?: string; body?: unknown; raw?: BodyInit } = {}): Promise<T> {
  const res = await fetch(path, {
    method: init.method ?? (init.body !== undefined || init.raw !== undefined ? 'POST' : 'GET'),
    headers: init.body !== undefined ? { 'Content-Type': 'application/json' } : undefined,
    body: init.raw ?? (init.body !== undefined ? JSON.stringify(init.body) : undefined),
    credentials: 'same-origin',
  })
  if (res.status === 401 && !path.startsWith('/api/auth')) window.dispatchEvent(new Event('m30:unauthorized'))
  if (!res.ok) {
    const msg = await res.json().then((j) => j.error).catch(() => res.statusText)
    throw new ApiError(res.status, msg || res.statusText)
  }
  if (res.status === 204 || res.status === 201 || res.status === 202) return undefined as T
  return res.json()
}

/** Fetches `path` (null = skip) and re-fetches on reload() or every `pollMs`. */
export function useApi<T>(path: string | null, pollMs?: number) {
  const [data, setData] = useState<T>()
  const [error, setError] = useState<string>()
  const [loading, setLoading] = useState(!!path)
  const load = useCallback(async () => {
    if (!path) return
    try {
      setData(await api<T>(path))
      setError(undefined)
    } catch (e) {
      setError((e as Error).message)
    } finally {
      setLoading(false)
    }
  }, [path])
  useEffect(() => {
    setLoading(!!path)
    load()
    if (!pollMs) return
    const t = setInterval(load, pollMs)
    return () => clearInterval(t)
  }, [load, pollMs, path])
  return { data, error, loading, reload: load, setData }
}

// ---------- formatting ----------
export function bytes(n: number, digits = 1) {
  if (!n) return '0 B'
  const u = ['B', 'KB', 'MB', 'GB', 'TB']
  const i = Math.min(u.length - 1, Math.floor(Math.log(n) / Math.log(1024)))
  return `${(n / 1024 ** i).toFixed(i === 0 ? 0 : digits)} ${u[i]}`
}
export function duration(s: number) {
  if (s < 0 || !isFinite(s)) return '∞'
  const d = Math.floor(s / 86400), h = Math.floor((s % 86400) / 3600), m = Math.floor((s % 3600) / 60)
  if (d) return `${d}d ${h}h`
  if (h) return `${h}h ${m}m`
  if (m) return `${m}m`
  return `${Math.floor(s)}s`
}
export const date = (unix: number) =>
  new Date(unix * 1000).toLocaleDateString(undefined, { day: 'numeric', month: 'short', year: 'numeric' })
export const joinPath = (...p: string[]) => p.filter(Boolean).join('/').replace(/\/+/g, '/').replace(/^\//, '')
export const fileUrl = (path: string, inline = false) =>
  `/api/files/download?path=${encodeURIComponent(path)}${inline ? '&inline=1' : ''}`

// ---------- uploads (chunked, resumable, global tray) ----------
export type Upload = { id: number; key: string; at: string; name: string; size: number; sent: number; state: 'uploading' | 'done' | 'error'; error?: string; stop: AbortController }
type Job = { f: File; u: Upload; dir: string; again?: boolean }
let uploads: Upload[] = []
const listeners = new Set<() => void>()
const emit = () => { uploads = [...uploads]; listeners.forEach((l) => l()) }
let nextId = 1
/** Throws away the pieces of an upload on the server. */
const drop = (u: Upload) => fetch(`/api/files/upload?${u.at}`, { method: 'DELETE', credentials: 'same-origin' }).catch(() => null)
let owner = 0 // whose uploads these are: the logged-in user
const kept = new Set<string>() // stored in this browser: these survive a refresh
const CHUNK = 8 << 20

export function useUploads() {
  return useSyncExternalStore(
    (l) => { listeners.add(l); return () => listeners.delete(l) },
    () => uploads,
  )
}
export function clearUploads() {
  uploads.filter((u) => u.state === 'error').forEach((u) => { forget(u.key); drop(u) })
  uploads = uploads.filter((u) => u.state === 'uploading')
  emit()
}
/** Stops everything that is still uploading. Files that already arrived stay. */
export function cancelUploads() {
  active().forEach((u) => u.stop.abort())
  uploads = uploads.filter((u) => u.state === 'error')
  emit()
}

const job = (f: File, dir: string, key: string, sent = 0): Job =>
  ({ f, dir, again: false, u: { id: nextId++, key, at: `path=${encodeURIComponent(joinPath(dir, f.name))}&id=${key}`, name: f.name, size: f.size, sent, state: 'uploading', stop: new AbortController() } })

/** Uploads files into `dir` (relative to the user's home). Resolves when all are finished. */
export async function uploadFiles(files: File[], dir: string, onDone?: () => void) {
  const user = owner
  const jobs = files.map((f) => job(f, dir, `${Date.now()}-${Math.random().toString(36).slice(2)}`))
  jobs.forEach(({ u }) => mark(u.key, 0))
  void (async () => { // one after the other: storing a hundred photos at once would stall a phone
    for (const { f, u } of jobs) {
      if (u.state === 'done' || u.stop.signal.aborted) continue
      if (await keep({ key: u.key, user, dir, file: f })) kept.add(u.key)
      if ((u.state as Upload['state']) === 'done' || u.stop.signal.aborted) forget(u.key) // it was faster than the disk, or cancelled
    }
  })()
  await send(jobs)
  onDone?.()
}

/** Goes on with what a refresh, a crash or a closed tab interrupted. Call it once somebody is logged in. */
export function resumeUploads(user: number) {
  owner = user
  const look = async () => {
    const found = (await claim(user)).filter((p) => owner === user && !uploads.some((u) => u.key === p.key && u.state === 'uploading'))
    if (!found.length) return
    uploads = uploads.filter((u) => !found.some((p) => p.key === u.key))
    found.forEach((p) => kept.add(p.key))
    await send(found.map((p) => ({ ...job(p.file, p.dir, p.key, p.sent), again: true })))
  }
  look()
  const t = setInterval(look, 60_000)
  return () => clearInterval(t)
}

const active = () => uploads.filter((u) => u.state === 'uploading')
setInterval(() => active().forEach((u) => mark(u.key, u.sent)), 20_000)
window.addEventListener('pagehide', () => active().forEach((u) => release(u.key)))
window.addEventListener('beforeunload', (e) => { if (active().some((u) => !kept.has(u.key))) e.preventDefault() })

async function send(jobs: Job[]) {
  uploads.push(...jobs.map((j) => j.u))
  emit()
  for (const { f, u, dir, again } of jobs) {
    if (u.stop.signal.aborted && !u.sent) { forget(u.key); continue } // cancelled before its turn
    let offset = u.sent
    let retries = 0
    try {
      // The page may have closed after the last piece arrived but before it heard so: don't upload it twice.
      const there = again && await api<Entry[]>(`/api/files?path=${encodeURIComponent(dir)}`).then((l) => l.some((e) => !e.dir && e.name === f.name && e.size === f.size)).catch(() => false)
      if (!there) do {
        u.stop.signal.throwIfAborted()
        const end = Math.min(f.size, offset + CHUNK)
        const final = end >= f.size ? '&final=1' : ''
        const res = await fetch(`/api/files/upload?${u.at}&offset=${offset}${final}`, {
          method: 'PUT', body: f.slice(offset, end), credentials: 'same-origin', signal: u.stop.signal,
        }).catch(() => null)
        u.stop.signal.throwIfAborted()
        if (res?.status === 409) { offset = (await res.json()).offset ?? 0; continue }
        if (!res?.ok) {
          if (++retries > 5) throw new Error(res ? (await res.json().catch(() => ({}))).error ?? res.statusText : 'network error')
          await new Promise((r) => setTimeout(r, 1000 * retries))
          continue
        }
        retries = 0
        offset = end
        u.sent = offset
        mark(u.key, offset)
        emit()
      } while (offset < f.size)
      u.state = 'done'
      forget(u.key)
    } catch (e) {
      if (u.stop.signal.aborted) {
        forget(u.key)
        // The pieces that arrived are of no use any more.
        await drop(u)
        continue
      }
      u.state = 'error'
      u.error = (e as Error).message
      release(u.key) // tried again after the next refresh or login
    }
    emit()
  }
}

const AS_IS = ['image/png', 'image/jpeg', 'image/webp', 'image/gif']

/** Shrinks an image to at most `max` px on the long side, as JPEG. Claude reads screenshots at 1568 px.
 *  An image already small enough is sent as it is: some browsers (privacy modes) hand back a blank canvas. */
export const shrink = (f: File, max = 1568) => new Promise<{ type: string; data: string; url: string }>((done, fail) => {
  const img = new Image()
  const src = URL.createObjectURL(f)
  img.onload = () => {
    URL.revokeObjectURL(src)
    const k = Math.min(1, max / Math.max(img.width, img.height))
    if (k === 1 && AS_IS.includes(f.type) && f.size <= 3.5e6) { // 4 of these, base64, stay under the server's 24 MB
      const r = new FileReader()
      r.onload = () => { const url = r.result as string; done({ type: f.type, data: url.split(',')[1], url }) }
      r.onerror = () => fail(new Error(`couldn't read ${f.name}`))
      return r.readAsDataURL(f)
    }
    try {
      const c = document.createElement('canvas')
      c.width = Math.round(img.width * k); c.height = Math.round(img.height * k)
      const g = c.getContext('2d')!
      g.drawImage(img, 0, 0, c.width, c.height)
      const px = g.getImageData(0, 0, c.width, c.height).data
      if (px.every((v, i) => v === px[i % 4])) throw new Error('blank')
      const url = c.toDataURL('image/jpeg', 0.85)
      done({ type: 'image/jpeg', data: url.split(',')[1], url })
    } catch {
      fail(new Error(`Your browser gave a blank copy of ${f.name} (a privacy setting may block reading images). Try a smaller screenshot or another browser.`))
    }
  }
  img.onerror = () => { URL.revokeObjectURL(src); fail(new Error(`${f.name} is not an image`)) }
  img.src = src
})

/** UniSense-1 (US-1), the LLM on the owner's PC: 'none' when this server has it turned off (404). Admins only. */
export type US1 = 'checking' | 'ok' | 'loading' | 'off' | 'none' | 'disabled' // disabled = switched off in Settings (Mini)
export function useUS1(enabled = true, base = '/api/localai'): US1 {
  const [h, setH] = useState<US1>('checking')
  useEffect(() => {
    if (!enabled) return
    const check = () => fetch(`${base}/health`, { credentials: 'same-origin' })
      .then((r) => setH(r.ok ? 'ok' : r.status === 503 ? 'loading' : r.status === 404 ? 'none' : r.status === 409 ? 'disabled' : 'off'))
      .catch(() => setH('off'))
    check()
    const t = setInterval(check, 15000)
    return () => clearInterval(t)
  }, [enabled, base])
  return h
}
