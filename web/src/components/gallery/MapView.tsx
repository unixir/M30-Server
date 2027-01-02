import L from 'leaflet'
import 'leaflet/dist/leaflet.css'
import { useEffect, useRef, useState } from 'react'
import type { Point } from '../../lib/gallery'
import { photo } from '../../lib/photocache'

const CELL = 60 // photos closer than this on the screen share one picture

/** The user's photos on a map. The map's pictures come through the own server. */
export default function MapView({ points, onOpen, mini }: { points: Point[]; onOpen?: (p: Point[]) => void; mini?: boolean }) {
  const box = useRef<HTMLDivElement>(null)
  const open = useRef(onOpen)
  open.current = onOpen
  const [broken, setBroken] = useState(false)
  useEffect(() => {
    const map = L.map(box.current!, { zoomControl: !mini, attributionControl: true, minZoom: 2, maxZoom: 19, worldCopyJump: true })
    map.attributionControl.setPrefix(false)
    const tiles = L.tileLayer('/api/photos/tile/{z}/{x}/{y}', { maxZoom: 19, attribution: '© OpenStreetMap contributors' }).addTo(map)
    tiles.on('tileerror', () => setBroken(true)).on('tileload', () => setBroken(false))
    if (points.length) map.fitBounds(L.latLngBounds(points.map((p) => [p.lat, p.lon])), { maxZoom: mini ? 13 : 15, padding: [50, 50] })
    else map.setView([20, 78], 4)
    const marks = L.layerGroup().addTo(map)
    const draw = () => {
      marks.clearLayers()
      const seen = map.getBounds().pad(0.3), groups = new Map<string, Point[]>()
      for (const p of points) {
        if (!seen.contains([p.lat, p.lon])) continue
        const at = map.project([p.lat, p.lon]), k = `${Math.floor(at.x / CELL)}:${Math.floor(at.y / CELL)}`
        const list = groups.get(k)
        if (list) list.push(p); else groups.set(k, [p])
      }
      for (const list of groups.values()) {
        const el = document.createElement('div')
        el.className = 'relative size-full rounded-lg border-2 border-white bg-zinc-700 shadow-lg'
        const img = el.appendChild(document.createElement('img'))
        void photo(`/api/photos/${list[0].id}/thumb?v=2`).then((u) => { img.onload = () => URL.revokeObjectURL(u); img.src = u })
        img.alt = ''
        img.className = 'size-full rounded-md object-cover'
        if (list.length > 1) {
          const n = el.appendChild(document.createElement('span'))
          n.textContent = String(list.length)
          n.className = 'absolute -right-2 -top-2 rounded-full bg-blue-500 px-1.5 text-xs font-semibold text-white'
        }
        const m = L.marker([list[0].lat, list[0].lon], {
          icon: L.divIcon({ html: el, className: '', iconSize: [48, 48] }), interactive: !mini, keyboard: !mini,
          title: mini ? '' : `${list.length} photo${list.length > 1 ? 's' : ''}`,
        })
        if (!mini) m.on('click', () => open.current?.(list))
        m.addTo(marks)
      }
    }
    draw()
    map.on('moveend zoomend', draw)
    const size = new ResizeObserver(() => map.invalidateSize())
    size.observe(box.current!)
    return () => { size.disconnect(); map.remove() }
  }, [points, mini])
  return (
    <div className="relative isolate size-full">
      <div ref={box} className="size-full !bg-zinc-800" />
      {broken && <div className="absolute inset-x-0 top-3 z-[1000] mx-auto w-fit rounded-full bg-black/75 px-4 py-2 text-sm">The map can't be loaded right now{!mini && ', your photos still work'}</div>}
    </div>
  )
}
