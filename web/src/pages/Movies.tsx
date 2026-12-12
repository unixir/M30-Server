import { motion } from 'motion/react'
import { Captions, Clapperboard, Copy, Film, Play, Trash2, Tv } from 'lucide-react'
import { useEffect, useRef, useState } from 'react'
import { useUser } from '../App'
import { Button, Card, copy, Empty, IconButton, Modal, PageHeader, Spinner, toast } from '../components/ui'
import { api, bytes, date, useApi, type Movie } from '../lib/api'

const hms = (sec: number) => {
  const s = Math.floor(sec)
  const h = Math.floor(s / 3600), m = Math.floor((s % 3600) / 60), r = s % 60
  return [h, m, r].map((n) => String(n).padStart(2, '0')).join(':')
}

type Link = { stream: string; short: string; expires: number }

export default function Movies() {
  const { user } = useUser()
  const { data, loading, reload } = useApi<Movie[]>('/api/movies')
  const [playing, setPlaying] = useState<Movie>()
  const subInput = useRef<HTMLInputElement>(null)
  const video = useRef<HTMLVideoElement>(null)
  const lastSave = useRef(0)
  const [offer, setOffer] = useState(0) // seconds to offer "Resume from" for
  const [link, setLink] = useState<Link>()
  // Signed, expiring VLC links are made on demand, per user.
  const getLink = (m: Movie) => api<Link>('/api/movies/link', { body: { path: m.path } })
  const copyLink = async (m: Movie) => {
    try { copy(location.origin + (await getLink(m)).short, 'VLC link copied') } catch (e) { toast((e as Error).message, 'err') }
  }
  useEffect(() => {
    setLink(undefined)
    setEmbedSub('')
    setOffer(playing?.resume ?? 0)
    lastSave.current = 0
    if (playing) getLink(playing).then(setLink).catch(() => {})
  }, [playing?.path]) // eslint-disable-line react-hooks/exhaustive-deps
  // About every 10 s of playback, and on pause/close, tell the server where this user is.
  const savePos = (force = false) => {
    const v = video.current
    if (!v || !playing || !isFinite(v.duration) || v.currentTime < 1) return
    if (!force && Math.abs(v.currentTime - lastSave.current) < 10) return
    lastSave.current = v.currentTime
    api('/api/movies/progress', { body: { path: playing.path, pos: v.currentTime, dur: v.duration } }).catch(() => {})
  }
  const closePlayer = () => { savePos(true); setPlaying(undefined); reload() }
  const continueRow = (data ?? []).filter((m) => m.resume > 0).sort((a, b) => b.watched - a.watched)
  const addSubs = async (m: Movie, files: FileList | null) => {
    if (!files?.length) return
    try {
      for (const f of files) await api(`/api/movies/subtitle?path=${encodeURIComponent(m.path)}&name=${encodeURIComponent(f.name)}`, { method: 'PUT', raw: f })
      const fresh = (await api<Movie[]>('/api/movies')).find((x) => x.path === m.path)
      if (fresh) setPlaying(fresh)
      reload()
      toast('Subtitles added')
    } catch (e) { toast((e as Error).message, 'err') }
  }
  // Embedding runs on the phone for a few minutes; refresh until it finishes.
  const running = data?.some((m) => m.embed === 'running')
  useEffect(() => {
    if (!running) return
    const t = setInterval(reload, 5000)
    return () => clearInterval(t)
  }, [running]) // eslint-disable-line react-hooks/exhaustive-deps
  const [embedSub, setEmbedSub] = useState('')
  const live = data?.find((m) => m.path === playing?.path) ?? playing // fresh embed state for the open movie
  const embed = async (m: Movie) => {
    const sub = embedSub || (m.subs.find((x) => x.default) ?? m.subs[0]).path
    try { await api('/api/movies/embed', { body: { path: m.path, sub } }); toast('Adding the subtitle to the movie file…'); reload() } catch (e) { toast((e as Error).message, 'err') }
  }
  const ftp = `ftp://${location.hostname}:2121`

  return (
    <div>
      <PageHeader title="Movies" subtitle={data ? `${data.length} titles · plays in VLC without transcoding` : 'Your movie library'} />

      <Card className="mb-6 flex flex-wrap items-center gap-4 p-5">
        <div className="rounded-2xl bg-gradient-to-br from-violet-500/30 to-cyan-500/30 p-3"><Tv className="size-6 text-cyan-200" /></div>
        <div className="min-w-0 flex-1 basis-56">
          <div className="font-medium">Watch on your TV with VLC</div>
          <div className="text-sm text-zinc-400">VLC → Browsing → <b>Add server</b> → FTP → <code className="text-violet-200">{ftp}</code> · user <b className="text-zinc-200">{user.name}</b></div>
        </div>
        <Button icon={<Copy className="size-4" />} onClick={() => copy(ftp, 'FTP address copied')}>Copy FTP</Button>
      </Card>

      {loading && !data ? (
        <div className="grid place-items-center py-20"><Spinner /></div>
      ) : !data?.length ? (
        <Card><Empty icon={<Clapperboard className="size-8" />} title="No movies yet">Add a magnet link on the Torrents page, or upload video files into the movies folder.</Empty></Card>
      ) : (
        <>
        {continueRow.length > 0 && (
          <section className="mb-8">
            <h2 className="mb-3 text-sm font-semibold text-zinc-300">Continue watching</h2>
            <div className="flex gap-4 overflow-x-auto pb-2">
              {continueRow.map((m) => (
                <button key={m.path} onClick={() => setPlaying(m)} className="group w-56 shrink-0 cursor-pointer text-left" aria-label={`Continue ${m.name}`}>
                  <div className="relative aspect-video overflow-hidden rounded-2xl bg-gradient-to-br from-violet-900/40 to-cyan-900/40">
                    <img src={`/api/movies/poster?path=${encodeURIComponent(m.path)}`} alt="" loading="lazy" className="size-full object-cover" onError={(e) => { e.currentTarget.style.display = 'none' }} />
                    <span className="absolute inset-0 grid place-items-center bg-black/0 opacity-0 transition group-hover:bg-black/40 group-hover:opacity-100"><span className="rounded-full bg-white/90 p-3 text-black"><Play className="size-5" fill="black" /></span></span>
                    <div className="absolute inset-x-0 bottom-0 h-1 bg-white/20"><div className="h-full bg-violet-400" style={{ width: `${m.duration ? Math.min(100, (m.resume / m.duration) * 100) : 0}%` }} /></div>
                  </div>
                  <div className="mt-1 line-clamp-1 text-sm font-medium">{m.name}</div>
                  <div className="text-xs text-zinc-500">at {hms(m.resume)}</div>
                </button>
              ))}
            </div>
          </section>
        )}
        <div className="grid grid-cols-2 gap-4 sm:grid-cols-3 lg:grid-cols-4 2xl:grid-cols-5">
          {data.map((m, i) => (
            <motion.div key={m.path} initial={{ opacity: 0, y: 12 }} animate={{ opacity: 1, y: 0 }} transition={{ delay: Math.min(i * 0.03, 0.5) }}>
              <Card className="group overflow-hidden">
                <button onClick={() => setPlaying(m)} className="relative block aspect-video w-full overflow-hidden bg-gradient-to-br from-violet-900/40 to-cyan-900/40 cursor-pointer" aria-label={`Play ${m.name}`}>
                  <img src={`/api/movies/poster?path=${encodeURIComponent(m.path)}`} alt="" loading="lazy" className="size-full object-cover transition duration-500 group-hover:scale-105"
                    onError={(e) => { e.currentTarget.style.display = 'none' }} />
                  <Film className="absolute inset-0 m-auto size-8 text-white/20 -z-0" />
                  <span className="absolute inset-0 grid place-items-center bg-black/0 opacity-0 transition group-hover:bg-black/40 group-hover:opacity-100">
                    <span className="rounded-full bg-white/90 p-3 text-black"><Play className="size-5" fill="black" /></span>
                  </span>
                </button>
                <div className="flex flex-col gap-1 p-3 sm:flex-row sm:items-start sm:gap-2">
                  <div className="min-w-0 flex-1">
                    <div className="line-clamp-2 text-sm font-medium leading-snug" title={m.path}>{m.name}</div>
                    <div className="text-xs text-zinc-500">{bytes(m.size)} · {date(m.mtime)}</div>
                    {m.embed === 'running' && <div className="text-xs text-violet-300">Adding subtitles…</div>}
                  </div>
                  <div className="-ml-2 flex sm:ml-0">{/* under the title on phones, so the title keeps the width */}
                    <IconButton label="Copy VLC link" onClick={() => copyLink(m)}><Copy className="size-4" /></IconButton>
                  {m.write && (
                    <IconButton label="Delete movie" className="hover:text-rose-300" onClick={async () => {
                      if (!confirm(`Delete “${m.name}” from the server? This cannot be undone.`)) return
                      try { await api('/api/movies/delete', { body: { path: m.path } }); toast('Deleted'); reload() } catch (e) { toast((e as Error).message, 'err') }
                    }}><Trash2 className="size-4" /></IconButton>
                  )}
                  </div>
                </div>
              </Card>
            </motion.div>
          ))}
        </div>
        </>
      )}

      <Modal open={!!playing} onClose={closePlayer} title={playing?.name} wide>
        {playing && (
          <div className="space-y-3">
            {/* key: remount when the track list changes, so a newly added subtitle shows up */}
            {offer > 0 && (
              <div className="flex flex-wrap items-center gap-2 rounded-2xl border border-white/10 bg-white/5 p-3 text-sm">
                <span className="flex-1">You stopped at <b>{hms(offer)}</b>.</span>
                <Button variant="primary" onClick={() => { if (video.current) { video.current.currentTime = offer; void video.current.play() } setOffer(0) }}>Resume from {hms(offer)}</Button>
                <Button onClick={() => setOffer(0)}>Start over</Button>
              </div>
            )}
            <video ref={video} key={playing.path + playing.subs.length} src={playing.stream} controls autoPlay playsInline onTimeUpdate={() => savePos()} onPause={() => savePos(true)} className="aspect-video w-full rounded-2xl bg-black">
              {playing.subs.map((t) => <track key={t.url} kind="subtitles" label={t.label} src={t.url} default={t.default} />)}
            </video>
            <p className="text-xs text-zinc-500">{playing.subs.length ? `${playing.subs.length} subtitle track${playing.subs.length > 1 ? 's' : ''} found: use the CC / ⋮ menu on the player to switch.` : 'No subtitles found for this movie.'}</p>
            <p className="text-xs text-zinc-500">Browsers can't play every format (MKV, AC3, DTS). If it doesn't play, copy the VLC link and open it in VLC → “Open network stream”.</p>
            <div className="rounded-2xl border border-white/10 bg-white/5 p-3 text-sm">
              <div className="mb-1 text-zinc-400">Type on the TV (VLC → Open network stream):</div>
              <div className="font-mono text-base text-violet-200 select-all break-all">{link ? location.origin + link.short : '…'}</div>
              <div className="text-xs text-zinc-500">VLC can't pick up subtitles from a stream link or FTP. “Embed subtitles for TV” puts the subtitle inside the movie file, then pick it in VLC's Subtitle menu.</div>
            </div>
            <div className="flex flex-wrap gap-2">
              <Button icon={<Copy className="size-4" />} onClick={() => copyLink(playing)}>Copy VLC link</Button>
              {playing.write && (
                <>
                  <input ref={subInput} type="file" accept=".srt,.vtt" multiple hidden onChange={(e) => { addSubs(playing, e.target.files); e.target.value = '' }} />
                  <Button icon={<Captions className="size-4" />} onClick={() => subInput.current?.click()}>Upload subtitle file</Button>
                  {playing.subs.length > 1 && (
                    <select aria-label="Subtitle to embed" value={embedSub} onChange={(e) => setEmbedSub(e.target.value)} className="h-10 rounded-2xl border border-white/[0.08] bg-white/[0.06] px-3 text-sm">
                      <option value="">{(playing.subs.find((x) => x.default) ?? playing.subs[0]).label}</option>
                      {playing.subs.filter((x) => !x.default).map((x) => <option key={x.path} value={x.path}>{x.label}</option>)}
                    </select>
                  )}
                  {playing.subs.length > 0 && (
                    <Button icon={<Tv className="size-4" />} loading={live?.embed === 'running'} disabled={running} onClick={() => embed(playing)}>
                      {live?.embed === 'running' ? 'Embedding…' : 'Embed subtitles for TV'}
                    </Button>
                  )}
                </>
              )}
            </div>
            {live?.embed?.startsWith('failed') && <p className="text-xs text-rose-300">Embedding {live.embed}. The original movie was not changed.</p>}
          </div>
        )}
      </Modal>
    </div>
  )
}
