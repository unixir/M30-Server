import { api, ApiError } from './api'

// The Python course on a bad connection. Lessons, answers to mcq/output questions and the model answers travel with the
// page, so those questions are marked in the browser at once. What the server has to know (answers, a retried quiz)
// is queued here in localStorage and sent when the connection is back, in order. Pages already opened are kept too.

export type Op = { op: 'answer'; topic: string; id: string; given: string } | { op: 'retry'; topic: string }

export function get<T>(key: string, fallback: T): T {
  try { const v = localStorage.getItem(key); return v ? (JSON.parse(v) as T) : fallback } catch { return fallback }
}
export function put(key: string, value: unknown) {
  try { if (value === undefined || value === '') localStorage.removeItem(key); else localStorage.setItem(key, JSON.stringify(value)) } catch { /* full or blocked: it just isn't kept */ }
}

const QUEUE = 'py.queue'
export const queued = () => get<Op[]>(QUEUE, [])
export const enqueue = (o: Op) => put(QUEUE, [...queued(), o])

let busy = false
/** Sends the queued operations, oldest first. Stops at the first one that can't reach the server. True if any went through. */
export async function flush(): Promise<boolean> {
  if (busy) return false
  busy = true
  let sent = false
  try {
    for (let q = queued(); q.length; q = queued()) {
      const o = q[0]
      try {
        if (o.op === 'answer') await api('/api/python/answer', { body: { topic: o.topic, id: o.id, given: o.given } })
        else await api(`/api/python/topics/${o.topic}/retry`, { method: 'POST' })
        sent = true
      } catch (e) {
        // the server refused it for good (bad request, gone topic): drop it; anything else (offline, 5xx, logged out): keep it
        if (!(e instanceof ApiError) || ![400, 404, 409, 422].includes(e.status)) break
      }
      put(QUEUE, queued().slice(1))
    }
  } finally { busy = false }
  return sent
}

/** The server's Normalize: trailing spaces off every line, blank lines off both ends. */
export const normalize = (s: string) => s.replace(/\r\n/g, '\n').split('\n').map((l) => l.replace(/[ \t]+$/, '')).join('\n').replace(/^\n+|\n+$/g, '')

/** The server's Loose: also forgives spacing around punctuation, so {'a':1} matches {'a': 1}. */
export const loose = (s: string) => normalize(s).split('\n').map((l) => l.split(/\s+/).filter(Boolean).join(' ').replace(/ ?([,:{}[\]()]) ?/g, '$1')).join('\n')
