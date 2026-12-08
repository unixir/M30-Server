import { motion } from 'motion/react'
import { Captions, Clapperboard, Copy, Film, Play, Trash2, Tv } from 'lucide-react'
import { useRef, useState } from 'react'
import { useUser } from '../App'
import { Button, Card, copy, Empty, IconButton, Modal, PageHeader, Spinner, toast } from '../components/ui'
import { api, bytes, date, useApi, type Movie } from '../lib/api'

export default function Movies() {
  const { user } = useUser()
  const { data, loading, reload } = useApi<Movie[]>('/api/movies')
  const [playing, setPlaying] = useState<Movie>()
  const subInput = useRef<HTMLInputElement>(null)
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
  const ftp = `ftp://${location.hostname}:2121`

  return (
    <div>
      <PageHeader title="Movies" subtitle={data ? `${data.length} titles · plays in VLC without transcoding` : 'Your movie library'} />

      <Card className="mb-6 flex flex-wrap items-center gap-4 p-5">
        <div className="rounded-2xl bg-gradient-to-br from-violet-500/30 to-cyan-500/30 p-3"><Tv className="size-6 text-cyan-200" /></div>
        <div className="min-w-0 flex-1">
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
                <div className="flex items-start gap-2 p-3">
                  <div className="min-w-0 flex-1">
                    <div className="line-clamp-2 text-sm font-medium leading-snug" title={m.path}>{m.name}</div>
                    <div className="text-xs text-zinc-500">{bytes(m.size)} · {date(m.mtime)}</div>
                  </div>
                  <IconButton label="Copy VLC link" onClick={() => copy(location.origin + m.short, 'VLC link copied')}><Copy className="size-4" /></IconButton>
                  {user.admin && (
                    <IconButton label="Delete movie" className="hover:text-rose-300" onClick={async () => {
                      if (!confirm(`Delete “${m.name}” from the server? This cannot be undone.`)) return
                      try { await api('/api/movies/delete', { body: { path: m.path } }); toast('Deleted'); reload() } catch (e) { toast((e as Error).message, 'err') }
                    }}><Trash2 className="size-4" /></IconButton>
                  )}
                </div>
              </Card>
            </motion.div>
          ))}
        </div>
      )}

      <Modal open={!!playing} onClose={() => setPlaying(undefined)} title={playing?.name} wide>
        {playing && (
          <div className="space-y-3">
            {/* key: remount when the track list changes, so a newly added subtitle shows up */}
            <video key={playing.path + playing.subs.length} src={playing.stream} controls autoPlay playsInline className="aspect-video w-full rounded-2xl bg-black">
              {playing.subs.map((t) => <track key={t.url} kind="subtitles" label={t.label} src={t.url} default={t.default} />)}
            </video>
            <p className="text-xs text-zinc-500">{playing.subs.length ? `${playing.subs.length} subtitle track${playing.subs.length > 1 ? 's' : ''} found: use the CC / ⋮ menu on the player to switch.` : 'No subtitles found for this movie.'}</p>
            <p className="text-xs text-zinc-500">Browsers can't play every format (MKV, AC3, DTS). If it doesn't play, copy the VLC link and open it in VLC → “Open network stream”.</p>
            <div className="rounded-2xl border border-white/10 bg-white/5 p-3 text-sm">
              <div className="mb-1 text-zinc-400">Type on the TV (VLC → Open network stream):</div>
              <div className="font-mono text-base text-violet-200 select-all break-all">{location.origin + playing.short}</div>
              <div className="text-xs text-zinc-500">VLC can't pick up subtitles from a stream link: add them in VLC (Subtitle menu) or play it here in the browser.</div>
            </div>
            <div className="flex flex-wrap gap-2">
              <Button icon={<Copy className="size-4" />} onClick={() => copy(location.origin + playing.short, 'VLC link copied')}>Copy VLC link</Button>
              {user.admin && (
                <>
                  <input ref={subInput} type="file" accept=".srt,.vtt" multiple hidden onChange={(e) => { addSubs(playing, e.target.files); e.target.value = '' }} />
                  <Button icon={<Captions className="size-4" />} onClick={() => subInput.current?.click()}>Upload subtitle file</Button>
                </>
              )}
            </div>
          </div>
        )}
      </Modal>
    </div>
  )
}
