import { AnimatePresence, motion } from 'motion/react'
import { ArrowDown, ArrowUp, FileUp, Magnet, Pause, Play, Plus, Trash2, Users } from 'lucide-react'
import { useEffect, useRef, useState } from 'react'
import { useSearchParams } from 'react-router-dom'
import { Button, Card, cx, Empty, IconButton, Input, Modal, PageHeader, Progress, toast } from '../components/ui'
import { api, bytes, duration, type Torrent } from '../lib/api'

const STATUS: Record<Torrent['status'], { label: string; cls: string }> = {
  queued: { label: 'Queued', cls: 'bg-zinc-500/20 text-zinc-300' },
  downloading: { label: 'Downloading', cls: 'bg-violet-500/20 text-violet-200' },
  seeding: { label: 'Seeding', cls: 'bg-cyan-500/20 text-cyan-200' },
  paused: { label: 'Paused', cls: 'bg-amber-500/20 text-amber-200' },
  done: { label: 'In library', cls: 'bg-emerald-500/20 text-emerald-200' },
  error: { label: 'Error', cls: 'bg-rose-500/20 text-rose-200' },
}

export default function Torrents() {
  const [list, setList] = useState<Torrent[]>([])
  const [magnet, setMagnet] = useState('')
  const [busy, setBusy] = useState(false)
  const [removing, setRemoving] = useState<Torrent>()
  const [params, setParams] = useSearchParams()
  const input = useRef<HTMLInputElement>(null)
  const fileInput = useRef<HTMLInputElement>(null)

  useEffect(() => {
    const es = new EventSource('/api/torrents/events')
    es.onmessage = (e) => setList(JSON.parse(e.data))
    return () => es.close()
  }, [])
  useEffect(() => {
    if (params.get('add') === '1') { input.current?.focus(); params.delete('add'); setParams(params, { replace: true }) }
  }, [params, setParams])

  const add = async (raw: BodyInit) => {
    setBusy(true)
    try { await api('/api/torrents', { raw }); setMagnet(''); toast('Added to the queue') } catch (e) { toast((e as Error).message, 'err') } finally { setBusy(false) }
  }
  const act = (t: Torrent, action: string) => api(`/api/torrents/${t.id}/${action}`, { method: 'POST' }).catch((e) => toast(e.message, 'err'))
  const down = list.reduce((a, t) => a + (t.status === 'downloading' ? t.speed : 0), 0)

  return (
    <div onDragOver={(e) => e.preventDefault()} onDrop={(e) => { e.preventDefault(); const f = e.dataTransfer.files[0]; if (f) add(f) }}>
      <PageHeader title="Torrents" subtitle={<>Finished downloads move into Movies automatically · <ArrowDown className="inline size-3" /> {bytes(down)}/s</>} />

      <Card className="mb-6 p-4">
        <form onSubmit={(e) => { e.preventDefault(); if (magnet.trim()) add(magnet.trim()) }} className="flex flex-col gap-2 sm:flex-row">
          <div className="relative flex-1">
            <Magnet className="pointer-events-none absolute left-3.5 top-1/2 size-4 -translate-y-1/2 text-violet-300" />
            <Input ref={input} aria-label="Magnet link" placeholder="Paste a magnet link…" value={magnet} onChange={(e) => setMagnet(e.target.value)} className="pl-10" />
          </div>
          <Button type="submit" variant="primary" className="h-11" loading={busy} icon={<Plus className="size-4" />}>Add</Button>
          <Button type="button" className="h-11" icon={<FileUp className="size-4" />} onClick={() => fileInput.current?.click()}>.torrent</Button>
          <input ref={fileInput} type="file" accept=".torrent,application/x-bittorrent" hidden onChange={(e) => { const f = e.target.files?.[0]; if (f) add(f); e.target.value = '' }} />
        </form>
      </Card>

      {!list.length ? (
        <Card><Empty icon={<Magnet className="size-8" />} title="Queue is empty">Paste a magnet link above or drop a .torrent file anywhere on this page.</Empty></Card>
      ) : (
        <div className="space-y-3">
          <AnimatePresence initial={false}>
            {list.map((t) => (
              <motion.div key={t.id} layout initial={{ opacity: 0, y: -8 }} animate={{ opacity: 1, y: 0 }} exit={{ opacity: 0, x: -20 }}>
                <Card className="p-4">
                  <div className="flex items-start gap-3">
                    <div className="min-w-0 flex-1">
                      <div className="flex flex-wrap items-center gap-2">
                        <span className="truncate font-medium">{t.name}</span>
                        <span className={cx('rounded-full px-2 py-0.5 text-[11px] font-medium', STATUS[t.status].cls)}>{t.lowSpace ? 'Paused: disk almost full' : STATUS[t.status].label}</span>
                      </div>
                      {t.error && <div className="mt-1 text-xs text-rose-300">{t.error}</div>}
                    </div>
                    <div className="flex shrink-0 gap-1">
                      {['queued', 'downloading', 'seeding'].includes(t.status) && <IconButton label="Pause" onClick={() => act(t, 'pause')}><Pause className="size-4" /></IconButton>}
                      {['paused', 'error'].includes(t.status) && <IconButton label="Resume" onClick={() => act(t, 'resume')}><Play className="size-4" /></IconButton>}
                      <IconButton label="Remove" className="hover:text-rose-300" onClick={() => setRemoving(t)}><Trash2 className="size-4" /></IconButton>
                    </div>
                  </div>
                  {t.status !== 'done' && (
                    <>
                      <Progress value={t.progress} className="mt-3" />
                      <div className="mt-2 flex flex-wrap gap-x-4 gap-y-1 text-xs text-zinc-400">
                        <span>{(t.progress * 100).toFixed(1)}%{t.size ? ` of ${bytes(t.size)}` : ''}</span>
                        {t.status === 'downloading' && <span className="flex items-center gap-1"><ArrowDown className="size-3" />{bytes(t.speed)}/s</span>}
                        {(t.status === 'downloading' || t.status === 'seeding') && <span className="flex items-center gap-1"><ArrowUp className="size-3" />{bytes(t.uploaded)}</span>}
                        {t.peers > 0 && <span className="flex items-center gap-1"><Users className="size-3" />{t.peers}</span>}
                        {t.status === 'downloading' && <span>ETA {duration(t.eta)}</span>}
                      </div>
                    </>
                  )}
                </Card>
              </motion.div>
            ))}
          </AnimatePresence>
        </div>
      )}

      <Modal open={!!removing} onClose={() => setRemoving(undefined)} title="Remove torrent?">
        {removing && (
          <div className="space-y-4">
            <p className="text-sm text-zinc-400">“{removing.name}”{removing.status === 'done' ? ' stays in your Movies library.' : ''}</p>
            <div className="flex flex-wrap justify-end gap-2">
              <Button onClick={() => { act(removing, 'remove'); setRemoving(undefined) }}>Remove from list</Button>
              {removing.status !== 'done' && <Button variant="danger" onClick={() => { act(removing, 'remove-data'); setRemoving(undefined) }}>Remove + delete download</Button>}
            </div>
          </div>
        )}
      </Modal>
    </div>
  )
}
