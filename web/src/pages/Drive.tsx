import { motion } from 'motion/react'
import { ChevronRight, Download, File, FileText, Film, Folder, FolderPlus, Home, Image as ImageIcon, Music, Pencil, Search, Trash2, Upload, X } from 'lucide-react'
import { useEffect, useRef, useState } from 'react'
import { useSearchParams } from 'react-router-dom'
import { Button, Card, Empty, IconButton, Input, Modal, PageHeader, PromptModal, Spinner, toast } from '../components/ui'
import { api, bytes, date, fileUrl, joinPath, uploadFiles, useApi, type Entry } from '../lib/api'

const ext = (n: string) => n.split('.').pop()?.toLowerCase() ?? ''
const isImg = (n: string) => ['jpg', 'jpeg', 'png', 'gif', 'webp', 'svg', 'avif'].includes(ext(n))
const isVid = (n: string) => ['mp4', 'webm', 'mov', 'm4v'].includes(ext(n))
const isAud = (n: string) => ['mp3', 'm4a', 'aac', 'flac', 'wav', 'ogg', 'opus'].includes(ext(n))
const isDoc = (n: string) => ['pdf', 'txt', 'md', 'json', 'log', 'csv'].includes(ext(n))

function FileIcon({ e }: { e: Entry }) {
  const c = 'size-5'
  if (e.dir) return <Folder className={`${c} text-amber-300`} fill="currentColor" fillOpacity={0.2} />
  if (isImg(e.name)) return <ImageIcon className={`${c} text-pink-300`} />
  if (isVid(e.name) || ['mkv', 'avi'].includes(ext(e.name))) return <Film className={`${c} text-violet-300`} />
  if (isAud(e.name)) return <Music className={`${c} text-emerald-300`} />
  if (isDoc(e.name)) return <FileText className={`${c} text-sky-300`} />
  return <File className={`${c} text-zinc-400`} />
}

export default function Drive() {
  const [params, setParams] = useSearchParams()
  const path = params.get('path') ?? 'drive'
  const q = params.get('q') ?? ''
  const [search, setSearch] = useState(q)
  const { data, loading, error, reload } = useApi<Entry[]>(q ? `/api/files/search?q=${encodeURIComponent(q)}` : `/api/files?path=${encodeURIComponent(path)}`)
  const [preview, setPreview] = useState<Entry & { full: string }>()
  const [rename, setRename] = useState<string>()
  const [mkdir, setMkdir] = useState(false)
  const [drag, setDrag] = useState(false)
  const fileInput = useRef<HTMLInputElement>(null)

  useEffect(() => {
    if (params.get('upload') === '1') {
      fileInput.current?.click()
      params.delete('upload')
      setParams(params, { replace: true })
    }
  }, [params, setParams])
  useEffect(() => setSearch(q), [q])

  const go = (p: string) => setParams({ path: p })
  const crumbs = path.split('/').filter(Boolean)
  const full = (e: Entry) => e.path ?? joinPath(path, e.name)
  const upload = (files: FileList | File[] | null) => {
    if (!files?.length) return
    uploadFiles([...files], q ? 'drive' : path, reload)
  }
  const act = async (fn: () => Promise<unknown>, ok: string) => {
    try { await fn(); toast(ok); reload() } catch (e) { toast((e as Error).message, 'err') }
  }

  return (
    <div
      onDragOver={(e) => { e.preventDefault(); setDrag(true) }}
      onDragLeave={(e) => { if (e.currentTarget === e.target) setDrag(false) }}
      onDrop={(e) => { e.preventDefault(); setDrag(false); upload(e.dataTransfer.files) }}
      className="relative min-h-[70vh]"
    >
      <PageHeader title="Drive" subtitle="Your private files. Drop anything here to upload.">
        <form onSubmit={(e) => { e.preventDefault(); setParams(search.trim() ? { q: search.trim() } : { path }) }} className="relative">
          <Search className="pointer-events-none absolute left-3 top-1/2 size-4 -translate-y-1/2 text-zinc-500" />
          <Input aria-label="Search files" placeholder="Search files" value={search} onChange={(e) => setSearch(e.target.value)} className="h-10 w-48 pl-9 md:w-64" />
        </form>
        <Button icon={<FolderPlus className="size-4" />} onClick={() => setMkdir(true)}>Folder</Button>
        <Button variant="primary" icon={<Upload className="size-4" />} onClick={() => fileInput.current?.click()}>Upload</Button>
        <input ref={fileInput} type="file" multiple hidden onChange={(e) => { upload(e.target.files); e.target.value = '' }} />
      </PageHeader>

      <div className="mb-4 flex flex-wrap items-center gap-1 text-sm">
        {q ? (
          <span className="flex items-center gap-2 text-zinc-300">Results for “{q}” <IconButton label="Clear search" onClick={() => setParams({ path })}><X className="size-4" /></IconButton></span>
        ) : (
          <>
            <button onClick={() => go('')} className="flex items-center gap-1 rounded-lg px-2 py-1 text-zinc-400 hover:bg-white/10 hover:text-white cursor-pointer"><Home className="size-4" /></button>
            {crumbs.map((c, i) => (
              <span key={i} className="flex items-center">
                <ChevronRight className="size-4 text-zinc-600" />
                <button onClick={() => go(crumbs.slice(0, i + 1).join('/'))} className="rounded-lg px-2 py-1 text-zinc-300 hover:bg-white/10 hover:text-white cursor-pointer">{c}</button>
              </span>
            ))}
          </>
        )}
      </div>

      <Card className="overflow-hidden">
        {loading && !data ? (
          <div className="grid place-items-center py-20"><Spinner /></div>
        ) : error ? (
          <Empty icon={<Folder className="size-8" />} title="Can't open this folder">{error}</Empty>
        ) : !data?.length ? (
          <Empty icon={<Upload className="size-8" />} title={q ? 'Nothing found' : 'This folder is empty'}>{!q && 'Drag files here or press Upload.'}</Empty>
        ) : (
          <ul className="divide-y divide-white/[0.05]">
            {data.map((e, i) => (
              <motion.li key={full(e)} initial={{ opacity: 0 }} animate={{ opacity: 1 }} transition={{ delay: Math.min(i * 0.015, 0.3) }}
                className="group flex items-center gap-3 px-4 py-3 hover:bg-white/[0.04]">
                <button className="flex min-w-0 flex-1 items-center gap-3 text-left cursor-pointer"
                  onClick={() => (e.dir ? go(full(e)) : setPreview({ ...e, full: full(e) }))}>
                  <FileIcon e={e} />
                  <span className="min-w-0">
                    <span className="block truncate text-sm">{e.name}</span>
                    <span className="block text-xs text-zinc-500">{e.path ? e.path : e.dir ? 'Folder' : bytes(e.size)} · {date(e.mtime)}</span>
                  </span>
                </button>
                <div className="flex shrink-0 gap-1 opacity-100 transition md:opacity-0 md:group-hover:opacity-100 md:group-focus-within:opacity-100">
                  {!e.dir && <a href={fileUrl(full(e))} aria-label="Download" title="Download" className="inline-flex size-9 items-center justify-center rounded-xl text-zinc-300 hover:bg-white/10 hover:text-white"><Download className="size-4" /></a>}
                  <IconButton label="Rename" onClick={() => setRename(full(e))}><Pencil className="size-4" /></IconButton>
                  <IconButton label="Delete" className="hover:text-rose-300" onClick={() => act(() => api('/api/files/delete', { body: { paths: [full(e)] } }), 'Moved to trash')}><Trash2 className="size-4" /></IconButton>
                </div>
              </motion.li>
            ))}
          </ul>
        )}
      </Card>

      <div className="mt-4 flex justify-end">
        <button className="text-xs text-zinc-500 hover:text-rose-300 cursor-pointer" onClick={() => confirm('Permanently delete everything in the trash? This cannot be undone.') && act(() => api('/api/files/trash/empty', { method: 'POST' }), 'Trash emptied')}>Empty trash</button>
      </div>

      {drag && (
        <div className="pointer-events-none absolute inset-0 grid place-items-center rounded-3xl border-2 border-dashed border-violet-400/70 bg-violet-500/10 backdrop-blur-sm">
          <div className="flex flex-col items-center gap-2 text-violet-200"><Upload className="size-10" /><span className="font-medium">Drop to upload into {q ? 'drive' : path || 'home'}</span></div>
        </div>
      )}

      <PromptModal open={mkdir} title="New folder" label="Folder name" onClose={() => setMkdir(false)}
        onSubmit={(n) => { setMkdir(false); act(() => api('/api/files/mkdir', { body: { path: joinPath(path, n) } }), 'Folder created') }} />
      <PromptModal open={!!rename} title="Rename" label="New name" initial={rename?.split('/').pop()} onClose={() => setRename(undefined)}
        onSubmit={(n) => { const from = rename!; setRename(undefined); act(() => api('/api/files/move', { body: { from, to: joinPath(from.split('/').slice(0, -1).join('/'), n) } }), 'Renamed') }} />

      <Modal open={!!preview} onClose={() => setPreview(undefined)} title={preview?.name} wide>
        {preview && (
          <div className="space-y-4">
            <div className="grid max-h-[70vh] place-items-center overflow-auto rounded-2xl bg-black/40">
              {isImg(preview.name) ? <img src={fileUrl(preview.full, true)} alt={preview.name} className="max-h-[70vh] object-contain" />
                : isVid(preview.name) ? <video src={fileUrl(preview.full, true)} controls autoPlay className="max-h-[70vh] w-full" />
                : isAud(preview.name) ? <audio src={fileUrl(preview.full, true)} controls autoPlay className="m-10 w-full max-w-md" />
                : ext(preview.name) === 'pdf' ? <iframe title={preview.name} src={fileUrl(preview.full, true)} className="h-[70vh] w-full" />
                : isDoc(preview.name) ? <TextPreview url={fileUrl(preview.full, true)} />
                : <div className="py-16 text-sm text-zinc-400">No preview for this file type.</div>}
            </div>
            <div className="flex items-center justify-between text-sm text-zinc-400">
              <span>{bytes(preview.size)} · {date(preview.mtime)}</span>
              <a href={fileUrl(preview.full)}><Button variant="primary" icon={<Download className="size-4" />}>Download</Button></a>
            </div>
          </div>
        )}
      </Modal>
    </div>
  )
}

function TextPreview({ url }: { url: string }) {
  const [text, setText] = useState<string>()
  useEffect(() => { fetch(url).then((r) => r.text()).then((t) => setText(t.slice(0, 200_000))) }, [url])
  return <pre className="w-full whitespace-pre-wrap p-4 text-left text-xs text-zinc-300">{text ?? 'Loading…'}</pre>
}
