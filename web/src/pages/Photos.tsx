import { ChevronLeft, Images, RefreshCw, Smartphone, Upload } from 'lucide-react'
import { lazy, Suspense, useCallback, useEffect, useMemo, useRef, useState, type ReactNode } from 'react'
import { useSearchParams } from 'react-router-dom'
import { useUser } from '../App'
import { AlbumPage, Collections } from '../components/gallery/Collections'
import { Hidden } from '../components/gallery/Hidden'
import { Layouts } from '../components/gallery/Layouts'
import { PhotoList } from '../components/gallery/PhotoList'
import { Card, copy, cx, Empty, IconButton, Spinner, toast } from '../components/ui'
import { api, uploadFiles, useApi } from '../lib/api'
import { Photo } from '../components/gallery/Photo'
import { fixedSource, own, plural, similarSource, timeline, vaultSource, type Point, type Source } from '../lib/gallery'

const MapView = lazy(() => import('../components/gallery/MapView'))
type Month = { year: number; month: number; count: number; cover: number; v: string; last: number }
const TABS: Record<string, [title: string, empty: Source['empty']]> = {
  favorites: ['Favourites', ['No favourites yet', 'Tap the heart on a photo you love.']],
  recent: ['Recently added', ['Nothing here yet', '']],
  onthisday: ['On this day', ['Nothing from this day', 'Photos taken on today’s date in earlier years show up here.']],
  videos: ['Videos', ['No videos yet', '']],
  screenshots: ['Screenshots', ['No screenshots yet', '']],
}

const Title = ({ children, sub }: { children: ReactNode; sub?: ReactNode }) => <><h1 className="truncate text-3xl font-bold tracking-tight">{children}</h1>{sub && <p className="text-sm text-zinc-400">{sub}</p>}</>

/** ?v= is what is open: nothing = library, collections, map, similar, layouts, hidden, deleted, a tab, or c<id> for a collection. */
export default function Photos() {
  const [q, setQ] = useSearchParams()
  const v = q.get('v') ?? ''
  const go = useCallback((to: string) => { setQ(to ? { v: to } : {}); window.scrollTo(0, 0) }, [setQ])
  const inside = v !== '' && v !== 'collections'
  return (
    <div>
      {inside
        ? <button onClick={() => go('collections')} className="-ml-1.5 mb-2 flex cursor-pointer items-center text-blue-400 hover:underline"><ChevronLeft className="size-5" />Collections</button>
        : <Switch options={[['', 'Library'], ['collections', 'Collections']]} value={v} onChange={go} label="Gallery" />}
      {v === '' ? <Library />
        : v === 'collections' ? <Collections go={go} />
        : v === 'map' ? <Places />
        : v === 'hidden' ? <Hidden />
        : v === 'deleted' ? <Deleted />
        : v === 'similar' ? <Similar />
        : v === 'layouts' ? <Layouts />
        : TABS[v] ? <Tab key={v} tab={v} />
        : <AlbumPage key={v} id={Number(v.slice(1))} back={() => go('collections')} />}
    </div>
  )
}

function Switch({ options, value, onChange, label }: { options: [string, string][]; value: string; onChange: (v: string) => void; label: string }) {
  return (
    <div role="group" aria-label={label} className="mb-4 flex w-fit rounded-full bg-white/[0.07] p-1">
      {options.map(([v, text]) => <button key={v} aria-pressed={v === value} onClick={() => onChange(v)} className={cx('cursor-pointer rounded-full px-4 py-1.5 text-sm font-medium transition focus-visible:outline-2 focus-visible:outline-blue-400', v === value ? 'bg-white/20 text-white' : 'text-zinc-400 hover:text-white')}>{text}</button>)}
    </div>
  )
}

function Library() {
  const [zoom, setZoom] = useState('all')
  const [until, setUntil] = useState<number>() // jumped to a month: photos from there on
  const source = useMemo(() => timeline('', ['No photos yet', ''], until), [until])
  const file = useRef<HTMLInputElement>(null)
  const jump = (m: Month) => { setUntil(m.last); setZoom('all'); window.scrollTo(0, 0) }
  const range = <Switch label="Show" value={zoom} onChange={setZoom} options={[['years', 'Years'], ['months', 'Months'], ['all', 'All']]} />
  if (zoom !== 'all') return <>{range}<Months years={zoom === 'years'} open={jump} /></>
  return (
    <PhotoList source={source} empty={until ? undefined : <Setup />}
      title={(n) => <Title sub={n > 0 && plural(n)}>Library</Title>}
      start={<div className="flex flex-wrap items-start gap-3">{range}{until && <button onClick={() => setUntil(undefined)} className="cursor-pointer rounded-full bg-blue-500/20 px-4 py-2.5 text-sm font-medium text-blue-300 hover:bg-blue-500/30">Back to the newest</button>}</div>}
      buttons={(reload) => {
        const rescan = () => api('/api/photos/rescan', { method: 'POST' }).then(() => { toast('New photos appear in about a minute'); setTimeout(reload, 30000) }).catch((e) => toast((e as Error).message, 'err'))
        return <>
          <IconButton label="Look for new photos" onClick={rescan}><RefreshCw className="size-4" /></IconButton>
          <IconButton label="Upload" onClick={() => file.current?.click()}><Upload className="size-5" /></IconButton>
          <input ref={file} type="file" multiple accept="image/*,video/*" hidden onChange={(e) => { if (e.target.files?.length) uploadFiles([...e.target.files], 'photos/Uploads', rescan); e.target.value = '' }} />
        </>
      }} />
  )
}

function Months({ years, open }: { years: boolean; open: (m: Month) => void }) {
  const { data, error } = useApi<Month[]>('/api/photos/months')
  const list = useMemo(() => {
    if (!data || !years) return data
    const m = new Map<number, Month>()
    for (const x of data) { const y = m.get(x.year); if (y) y.count += x.count; else m.set(x.year, { ...x }) }
    return [...m.values()]
  }, [data, years])
  if (!list) return error ? <p className="py-20 text-center text-zinc-400">{error}</p> : <div className="grid place-items-center py-20"><Spinner /></div>
  return (
    <div className="grid gap-4 sm:grid-cols-2 xl:grid-cols-3">
      {list.map((m) => (
        <button key={`${m.year}-${m.month}`} onClick={() => open(m)} className="group relative aspect-[4/3] cursor-pointer overflow-hidden rounded-3xl bg-white/5 text-left focus-visible:outline-2 focus-visible:outline-blue-400">
          <Photo src={own({ id: m.cover, v: m.v }, 'thumb')} alt="" lazy className="size-full object-cover transition duration-500 group-hover:scale-105" />
          <span className="absolute inset-x-0 top-0 bg-gradient-to-b from-black/60 to-transparent p-4 pb-12">
            <span className="block text-2xl font-bold">{years ? m.year : new Date(m.year, m.month - 1).toLocaleDateString(undefined, { month: 'long', year: 'numeric' })}</span>
            <span className="text-sm text-zinc-200">{plural(m.count)}</span>
          </span>
        </button>
      ))}
    </div>
  )
}

function Tab({ tab }: { tab: string }) {
  const [title, empty] = TABS[tab]
  const source = useMemo(() => timeline(tab, empty), [tab, empty])
  return <PhotoList source={source} title={(n) => <Title sub={plural(n, tab === 'videos' ? 'video' : 'photo')}>{title}</Title>} />
}

function Deleted() {
  const source = useMemo(() => vaultSource('deleted'), [])
  return <PhotoList source={source} title={() => <Title sub="Deleted for good after the days shown on each photo.">Recently deleted</Title>} />
}

function Similar() {
  const [waiting, setWaiting] = useState(0)
  const source = useMemo(() => similarSource(setWaiting), [])
  return <PhotoList source={source} title={() => <Title sub={<>The first photo of each group is a favourite or the largest file. Look before you delete: similar isn’t the same.{waiting > 0 && <span className="block text-amber-300">{plural(waiting)} still to be compared. The server does this little by little.</span>}</>}>Similar photos</Title>} />
}

function Places() {
  const { data, error } = useApi<Point[]>('/api/photos/map')
  const [near, setNear] = useState<Point[]>()
  const source = useMemo(() => near && fixedSource('place', near), [near])
  const list = useRef<HTMLDivElement>(null)
  useEffect(() => { if (near) list.current?.scrollIntoView({ behavior: 'smooth' }) }, [near])
  if (!data) return error ? <p className="py-20 text-center text-zinc-400">{error}</p> : <div className="grid place-items-center py-20"><Spinner /></div>
  if (!data.length) return <Empty icon={<Images className="size-8" />} title="No places yet">Photos with a location show up here. The server looks for them little by little after each scan.</Empty>
  return (
    <>
      <div className="mb-3"><Title sub={`${plural(data.length)} with a place`}>Places</Title></div>
      <div className="h-[65dvh] overflow-hidden rounded-3xl"><Suspense fallback={<Spinner />}><MapView points={data} onOpen={setNear} /></Suspense></div>
      <div ref={list} className="scroll-mt-4 pt-6">{source && <PhotoList source={source} title={(n) => <h2 className="text-xl font-bold">{plural(n)} here</h2>} />}</div>
    </>
  )
}

function Setup() {
  const { user } = useUser()
  const davUrl = `${location.origin}/dav/photos/`
  return (
    <Card className="p-2">
      <Empty icon={<Images className="size-8" />} title="No photos yet">Set up automatic backup from your phones:</Empty>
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
  )
}
