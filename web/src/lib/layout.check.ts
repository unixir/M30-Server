// Run it with: node src/lib/layout.check.ts
import { arrange, box, even, moveDivider, PLANS, visible } from './layout.ts'

const ok = (is: boolean, what: string) => { if (!is) throw new Error(what) }
for (const [n, plans] of Object.entries(PLANS)) for (const p of plans) for (const [W, H] of [[1080, 1080], [1920, 1080], [1081, 1919]]) for (const gap of [0, 7, 54]) {
  const name = `${n} ${p.by} ${p.counts} ${W}x${H} gap ${gap}`
  let w = even(p)
  for (const d of arrange(p, w, W, H, gap).dividers) w = moveDivider(w, d, 37)
  const { cells, dividers } = arrange(p, w, W, H, gap)
  ok(cells.length === Number(n) && dividers.length === Number(n) - 1, `${name}: number of photos`)
  ok(cells.every((c) => c.w > 20 && c.h > 20 && c.x >= Math.floor(gap) && c.y >= Math.floor(gap) && c.x + c.w <= W - gap + 1 && c.y + c.h <= H - gap + 1), `${name}: inside the picture`)
  if (!gap) ok(cells.reduce((a, c) => a + c.w * c.h, 0) === W * H, `${name}: no holes and no overlap`)
}
const two = PLANS[2][0], d = arrange(two, even(two), 1000, 500, 0).dividers[0]
ok(arrange(two, moveDivider(even(two), d, 100), 1000, 500, 0).cells[0].w === 600, 'a border follows the finger')
ok(arrange(two, moveDivider(even(two), d, 9999), 1000, 500, 0).cells[1].w === 200, 'a photo never disappears')
for (const c of [{ fx: 0.5, fy: 0.5, z: 1 }, { fx: -3, fy: 9, z: 0.1 }, { fx: 1, fy: 0, z: 99 }]) for (const [iw, ih] of [[4000, 3000], [100, 900]]) {
  const v = visible(iw, ih, { x: 0, y: 0, w: 540, h: 300 }, c), e = 1e-6
  ok(v.x >= -e && v.y >= -e && v.x + v.w <= iw + e && v.y + v.h <= ih + e, 'never past the edge of the photo')
  ok(Math.abs(v.w / v.h - 540 / 300) < e, 'never stretched')
}
console.log('layout: all right')

// A turned photo still fills its cell: every corner of the cell, turned back, is on the photo.
for (const a of [0, 0.3, Math.PI / 2, -0.7, 2.5]) for (const c of [{ fx: 0.5, fy: 0.5, z: 1 }, { fx: 0, fy: 1, z: 1 }, { fx: 1, fy: 0, z: 2 }]) {
  const cell = { x: 0, y: 0, w: 300, h: 500 }, b = box(cell, a), v = visible(4000, 3000, b, c)
  for (const x of [-150, 150]) for (const y of [-250, 250]) {
    const px = v.x + v.w / 2 + (x * Math.cos(a) + y * Math.sin(a)) / v.scale, py = v.y + v.h / 2 + (y * Math.cos(a) - x * Math.sin(a)) / v.scale
    if (px < -0.01 || py < -0.01 || px > 4000.01 || py > 3000.01) throw new Error(`a gap at ${a}: ${px}, ${py}`)
  }
}
