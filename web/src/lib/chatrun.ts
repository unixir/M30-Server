import { useSyncExternalStore } from 'react'

// Answers are written on the M30 (server/internal/localai/runs.go), not here. This file hands questions over and
// watches: a question waits in the outbox until the M30 confirms it, and a watch connects again whenever it breaks.

export type Attach = { name: string; text?: string; url?: string } // text: file contents; url: image as a data: URL
// A 'summary' message stands in for the n older messages that compaction replaced; it is always first.
export type Msg = { role: 'user' | 'assistant' | 'summary'; content: string; by?: 'pc' | 'mini'; attach?: Attach[]; think?: string; thinkS?: number; stats?: string; error?: string; n?: number; log?: string[]; sure?: number; web?: Web; key?: string; pending?: boolean } // log: what got in the way of an answer
/** What was searched on the web for an answer. */
export type Web = { queries: string[]; sources: { title: string; url: string }[] | null }
export type Step = { k: 'compact' | 'connect' | 'check' | 'search' | 'rate' | 'read' | 'think' | 'write'; t0: number; t1?: number }
export type Live = { pct?: number; read?: number; words?: number; wrote?: number; tps?: number }
/** What the M30 says about an answer in the making. quiet: seconds since the model last sent something; next: questions waiting for their turn; lost: this page is cut off from the M30. */
export type RunState = { content: string; think: string; steps: Step[]; live: Live; note: string; quiet: number; lost: boolean; log: string[]; web?: Web; next: { key: string; text: string; files?: number }[] }

/** A question (msg) or "answer that again", not confirmed by the M30 yet. error: the M30 won't take it. */
export type Out = { user: number; id: string; key: string; title: string; by: 'pc' | 'mini'; system: string; web: boolean; think?: boolean; msg?: Msg; again?: boolean; error?: string }

// Not crypto.randomUUID(): browsers only offer it over HTTPS, and M30 is reached over plain HTTP.
export const newId = () => `${Date.now().toString(36)}-${Math.random().toString(36).slice(2)}`

// ---------- outbox ----------
const BOX = 'homeai.outbox'
let box: Out[] = (() => { try { return JSON.parse(localStorage.getItem(BOX) || '[]') } catch { return [] } })()
const subs = new Set<() => void>()
const accepted = new Set<(o: Out) => void>()
function setBox(next: Out[]) {
  box = next
  try { localStorage.setItem(BOX, JSON.stringify(box)) } catch { /* big pictures don't fit: kept while this page is open */ }
  subs.forEach((f) => f())
}
export const useOutbox = () => useSyncExternalStore((f) => { subs.add(f); return () => subs.delete(f) }, () => box)
export const post = (o: Out) => { setBox([...box, o]); flush() }
export const unpost = (key: string) => setBox(box.filter((o) => o.key !== key))
/** Calls f for each question the M30 has taken. */
export const onAccepted = (f: (o: Out) => void) => { accepted.add(f); return () => { accepted.delete(f) } }

let wake: (() => void) | undefined // ends the pause between two tries
let going = false
/** Hands over what is in the outbox, trying until it works. */
export async function flush() {
  if (going) return wake?.()
  going = true
  for (let tries = 0; ; tries++) {
    const held = new Set<string>() // a chat's messages stay in order
    for (const o of box.filter((x) => !x.error)) {
      if (held.has(o.id) || !box.some((x) => x.key === o.key)) continue
      const { key, title, by, system, web, think, msg, again } = o
      const body = JSON.stringify({ key, title, by, system, web, think, msg, again })
      const stop = new AbortController()
      const late = setTimeout(() => stop.abort(), 20_000 + body.length / 20) // a dead connection on a phone can hang forever
      const res = await fetch(`/api/localai/chats/${o.id}/run`, { method: 'POST', credentials: 'same-origin', signal: stop.signal, headers: { 'Content-Type': 'application/json' }, body }).catch(() => null)
      if (res?.ok) {
        clearTimeout(late); tries = 0
        accepted.forEach((f) => f(o))
        unpost(key)
        continue
      }
      if (res && [404, 413, 422].includes(res.status)) {
        const error = await res.json().then((j) => j.error).catch(() => '') || 'The M30 refused this message'
        setBox(box.map((x) => (x.key === key ? { ...x, error } : x)))
      }
      clearTimeout(late)
      if (res?.status === 401) window.dispatchEvent(new Event('m30:unauthorized'))
      held.add(o.id)
    }
    if (!box.some((x) => !x.error)) break
    await new Promise<void>((r) => { wake = r; setTimeout(r, Math.min(15_000, 1000 * 2 ** tries)) })
    wake = undefined
  }
  going = false
}
const back = () => { if (document.visibilityState === 'visible' && box.some((o) => !o.error)) flush() }
window.addEventListener('online', back)
document.addEventListener('visibilitychange', back)

// ---------- watching ----------
/** Follows the answer being written in a chat. end is called once, when it is finished and saved. Returns a function that stops watching. */
export function watchRun(id: string, on: (s: RunState) => void, end: (note: string) => void) {
  let es: EventSource | undefined, heard = Date.now(), retry = 0
  let s: RunState = { content: '', think: '', steps: [], live: {}, note: '', quiet: 0, lost: false, log: [], next: [] }
  const lost = () => { if (!s.lost) on((s = { ...s, lost: true })) }
  const open = () => {
    es?.close()
    clearTimeout(retry)
    heard = Date.now()
    es = new EventSource(`/api/localai/chats/${id}/run`)
    es.onmessage = (e) => {
      heard = Date.now()
      const d = JSON.parse(e.data)
      if (d.done) { close(); return end(d.note ?? '') }
      const skew = Date.now() - d.now // the M30's clock and this one may differ
      on((s = {
        content: (d.reset ? '' : s.content) + d.c, think: (d.reset ? '' : s.think) + d.t, live: d.live, note: d.note, quiet: d.quiet, lost: false, log: d.log ?? [], web: d.web ?? undefined, next: d.next ?? [],
        steps: (d.steps ?? []).map((x: Step) => ({ ...x, t0: x.t0 + skew, t1: x.t1 && x.t1 + skew })),
      }))
    }
    es.onerror = () => { lost(); es?.close(); clearTimeout(retry); retry = window.setTimeout(open, 2000) }
  }
  // The M30 says something every 10 s. Silence means a dead connection, which a phone often doesn't report.
  const check = (max: number) => { if (Date.now() - heard > max) { lost(); open() } }
  const t = setInterval(() => check(25_000), 5000)
  const woke = () => { if (document.visibilityState === 'visible') check(11_000) }
  document.addEventListener('visibilitychange', woke)
  window.addEventListener('online', woke)
  const close = () => {
    es?.close(); clearInterval(t); clearTimeout(retry)
    document.removeEventListener('visibilitychange', woke)
    window.removeEventListener('online', woke)
  }
  open()
  return close
}
