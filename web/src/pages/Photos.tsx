import { AnimatePresence, motion } from 'motion/react'
import { ChevronLeft, ChevronRight, Download, Images, Play, RefreshCw, Smartphone, Upload, X } from 'lucide-react'
import { useCallback, useEffect, useMemo, useRef, useState } from 'react'
import { useUser } from '../App'
import { Button, Card, copy, Empty, IconButton, PageHeader, Spinner, toast } from '../components/ui'
import { api, fileUrl, uploadFiles, type Photo } from '../lib/api'

const PAGE = 200

export default function Photos() {
  const { user } = useUser()
  const [photos, setPhotos] = useState<Photo[]>([])
  const [total, setTotal] = useState(0)
  const [done, setDone] = useState(false)
  const [loading, setLoading] = useState(false)
  const [open, setOpen] = useState<number>()
  const sentinel = useRef<HTMLDivElement>(null)
  const fileInput = useRef<HTMLInputElement>(null)
  const loadingRef = useRef(false)

  const load = useCallback(async (reset = false) => {
    if (loadingRef.current) return
    loadingRef.current = true
    setLoading(true)
    try {
      const last = reset ? undefined : photos[photos.length - 1]
      const qs = last ? `&before=${last.taken}&beforeId=${last.id}` : ''
      const r = await api<{ photos: Photo[]; total: number }>(`/api/photos?limit=${PAGE}${qs}`)
      setPhotos((p) => (reset ? r.photos : [...p, ...r.photos]))
      setTotal(r.total)
      setDone(r.photos.length < PAGE)
    } catch (e) {
      toast((e as Error).message, 'err')
    } finally {
      loadingRef.current = false
      setLoading(false)
    }
  }, [photos])

  useEffect(() => { load(true) }, []) // eslint-disable-line react-hooks/exhaustive-deps
  useEffect(() => {
    const el = sentinel.current
    if (!el || done) return
    const io = new IntersectionObserver((e) => e[0].isIntersecting && load(), { rootMargin: '800px' })
    io.observe(el)
    return () => io.disconnect()
  }, [load, done])

  const groups = useMemo(() => {
    const m = new Map<string, { label: string; items: { p: Photo; i: number }[] }>()
    photos.forEach((p, i) => {
      const d = new Date(p.taken * 1000)
      const key = `${d.getFullYear()}-${d.getMonth()}`
      if (!m.has(key)) m.set(key, { label: d.toLocaleDateString(undefined, { month: 'long', year: 'numeric' }), items: [] })
      m.get(key)!.items.push({ p, i })
    })
    return [...m.values()]
  }, [photos])

  const rescan = async () => {
    await api('/api/photos/rescan', { method: 'POST' })
    toast('Rescanning… new photos appear in about a minute')
    setTimeout(() => load(true), 30000)
  }
  const davUrl = `${location.origin}/dav/photos/`

  return (
    <div>
      <PageHeader title="Photos" subtitle={total ? `${total.toLocaleString()} memories` : 'Your private Google Photos'}>
        <Button icon={<RefreshCw className="size-4" />} onClick={rescan}>Rescan</Button>
        <Button variant="primary" icon={<Upload className="size-4" />} onClick={() => fileInput.current?.click()}>Upload</Button>
        <input ref={fileInput} type="file" multiple accept="image/*,video/*" hidden
          onChange={(e) => { if (e.target.files?.length) uploadFiles([...e.target.files], 'photos/Uploads', rescan); e.target.value = '' }} />
      </PageHeader>

      {!photos.length && !loading ? (
        <Card className="p-2">
          <Empty icon={<Images className="size-8" />} title="No photos yet">
            Set up automatic backup from your phones:
          </Empty>
          <div className="mx-auto mb-10 grid max-w-3xl gap-4 px-4 md:grid-cols-2">
            {[{ t: 'iPhone: PhotoSync', s: 'Settings → Configure → WebDAV → add server, then enable Autotransfer.' },
              { t: 'Android: FolderSync', s: 'Add account → WebDAV, then a folderpair: DCIM/Camera → /photos/S24, sync on Wi-Fi.' }].map((x) => (
              <div key={x.t} className="rounded-2xl bg-white/[0.04] p-4 text-sm">
                <div className="mb-1 flex items-center gap-2 font-medium"><Smartphone className="size-4 text-cyan-300" />{x.t}</div>
                <p className="text-zinc-400">{x.s}</p>
              </div>
            ))}
            <button onClick={() => copy(davUrl, 'WebDAV URL copied')} className="cursor-pointer rounded-2xl border border-dashed border-violet-400/40 p-4 text-left text-sm md:col-span-2">
              <div className="text-zinc-400">Server URL (tap to copy) · user <b className="text-zinc-200">{user.name}</b> · your password</div>
              <code className="mt-1 block break-all text-violet-200">{davUrl}</code>
            </button>
          </div>
        </Card>
      ) : (
        <div className="space-y-8">
          {groups.map((g) => (
            <section key={g.label}>
              <h2 className="sticky top-0 z-10 -mx-1 mb-3 px-1 py-2 text-sm font-semibold text-zinc-300 backdrop-blur-md">{g.label}</h2>
              <div className="grid grid-cols-3 gap-1 sm:grid-cols-4 md:grid-cols-6 xl:grid-cols-8">
                {g.items.map(({ p, i }) => (
                  <button key={p.id} onClick={() => setOpen(i)} className="group relative aspect-square overflow-hidden rounded-lg bg-white/5 cursor-pointer focus-visible:outline-2 focus-visible:outline-violet-400">
                    <img src={`/api/photos/${p.id}/thumb`} alt={p.path} loading="lazy" decoding="async"
                      className="size-full object-cover transition duration-300 group-hover:scale-105" />
                    {p.kind === 'video' && <span className="absolute right-1.5 top-1.5 rounded-full bg-black/60 p-1"><Play className="size-3" fill="white" /></span>}
                  </button>
                ))}
              </div>
            </section>
          ))}
          <div ref={sentinel} className="grid place-items-center py-6">{loading && <Spinner />}</div>
        </div>
      )}

      <Viewer photos={photos} index={open} setIndex={setOpen} />
    </div>
  )
}

function Viewer({ photos, index, setIndex }: { photos: Photo[]; index?: number; setIndex: (i?: number) => void }) {
  const p = index !== undefined ? photos[index] : undefined
  const startX = useRef<number>(null)
  const step = useCallback((d: number) => index !== undefined && setIndex(Math.max(0, Math.min(photos.length - 1, index + d))), [index, photos.length, setIndex])
  useEffect(() => {
    if (index === undefined) return
    const k = (e: KeyboardEvent) => {
      if (e.key === 'ArrowRight') step(1)
      if (e.key === 'ArrowLeft') step(-1)
      if (e.key === 'Escape') setIndex(undefined)
    }
    window.addEventListener('keydown', k)
    return () => window.removeEventListener('keydown', k)
  }, [index, step, setIndex])

  return (
    <AnimatePresence>
      {p && (
        <motion.div role="dialog" aria-label="Photo viewer" className="fixed inset-0 z-50 flex flex-col bg-black/95" initial={{ opacity: 0 }} animate={{ opacity: 1 }} exit={{ opacity: 0 }}
          onPointerDown={(e) => { startX.current = e.clientX }}
          onPointerUp={(e) => { if (startX.current !== null && Math.abs(e.clientX - startX.current) > 60) step(e.clientX < startX.current ? 1 : -1); startX.current = null }}>
          <div className="flex items-center justify-between p-4 text-sm text-zinc-300">
            <div>
              <div className="font-medium">{new Date(p.taken * 1000).toLocaleString(undefined, { dateStyle: 'full', timeStyle: 'short' })}</div>
              <div className="text-xs text-zinc-500">{p.path}</div>
            </div>
            <div className="flex gap-1">
              <a href={fileUrl(`photos/${p.path}`)} aria-label="Download original" title="Download original" className="inline-flex size-9 items-center justify-center rounded-xl hover:bg-white/10"><Download className="size-5" /></a>
              <IconButton label="Close" onClick={() => setIndex(undefined)}><X className="size-5" /></IconButton>
            </div>
          </div>
          <div className="relative flex min-h-0 flex-1 items-center justify-center">
            <IconButton label="Previous" className="absolute left-2 z-10 hidden md:inline-flex" onClick={() => step(-1)}><ChevronLeft className="size-6" /></IconButton>
            <motion.div key={p.id} initial={{ opacity: 0, scale: 0.98 }} animate={{ opacity: 1, scale: 1 }} className="flex size-full items-center justify-center px-2 pb-4">
              {p.kind === 'video'
                ? <video src={`/api/photos/${p.id}/view`} controls autoPlay playsInline className="max-h-full max-w-full" />
                : <img src={`/api/photos/${p.id}/view`} alt={p.path} className="max-h-full max-w-full select-none object-contain" draggable={false} />}
            </motion.div>
            <IconButton label="Next" className="absolute right-2 z-10 hidden md:inline-flex" onClick={() => step(1)}><ChevronRight className="size-6" /></IconButton>
          </div>
        </motion.div>
      )}
    </AnimatePresence>
  )
}
