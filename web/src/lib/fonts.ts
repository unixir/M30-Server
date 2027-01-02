import { useCallback, useEffect, useState } from 'react'
import { toast } from '../components/ui'
import { api, fileUrl, uploadFiles, type Entry } from './api'

// The fonts of Grid Maker. To build one into the app, put its .woff2 into src/assets/fonts ("Name.woff2", or
// "Name.var.woff2" when one file has all weights). Everybody can add their own: they are the files in Drive > Fonts.
export type Font = { name: string; url: string; weight: string; mine: boolean }
const OWN = 'drive/Fonts'
const TYPES = /\.(woff2?|ttf|otf)$/i
export const FONT_TYPES = '.ttf,.otf,.woff,.woff2'

const made = (file: string, url: string, mine: boolean): Font => ({
  name: file.replace(TYPES, '').replace(/\.var$|\[.*\]|[-_ ]?variablefont.*$/gi, '').replace(/[-_]/g, ' ').replace(/["\\]/g, '').trim() || file, url, mine,
  weight: /\.var\.|\[.*wght|variable/i.test(file) ? '100 900' : 'normal',
})
const BUILT_IN = Object.entries(import.meta.glob<string>('../assets/fonts/*.woff2', { eager: true, query: '?url', import: 'default' }))
  .map(([p, url]) => made(p.split('/').pop()!, url, false)).sort((a, b) => a.name.localeCompare(b.name))

const loaded = new Map<string, Promise<unknown>>()
const load = (f: Font) => {
  let p = loaded.get(f.url)
  if (!p) loaded.set(f.url, p = new FontFace(f.name, `url("${f.url}")`, { weight: f.weight }).load().then((x) => document.fonts.add(x)))
  return p
}

/** All fonts that can be used, loaded once they are wanted. */
export function useFonts(wanted: boolean) {
  const [fonts, setFonts] = useState<Font[]>()
  const reload = useCallback(async () => {
    const own = await api<Entry[]>(`/api/files?path=${encodeURIComponent(OWN)}`).catch(() => []) // no such folder yet
    const mine = own.filter((e) => !e.dir && TYPES.test(e.name)).map((e) => made(e.name, fileUrl(`${OWN}/${e.name}`, true), true))
    const all = [...mine, ...BUILT_IN.filter((b) => !mine.some((m) => m.name === b.name))]
    const good = await Promise.all(all.map((f) => load(f).then(() => true, () => { loaded.delete(f.url); return false })))
    setFonts(all.filter((_, i) => good[i]))
  }, [])
  useEffect(() => { if (wanted) void reload() }, [wanted, reload])
  const add = (files: File[]) => {
    const good = files.filter((f) => TYPES.test(f.name))
    if (good.length < files.length) toast('A font is a .ttf, .otf, .woff or .woff2 file', 'err')
    if (good.length) void uploadFiles(good, OWN, () => void reload())
  }
  return { fonts, add }
}
