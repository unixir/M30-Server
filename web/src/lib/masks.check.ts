// Run it with: node src/lib/masks.check.ts
import { MASKS } from './masks.ts'

for (const [id, m] of Object.entries(MASKS)) for (const [w, h] of [[300, 300], [1080, 200], [90, 700]]) {
  const p = m.points(w, h)
  if (p.length < 4 || p.some(([x, y]) => !(Math.abs(x) <= w / 2 + 0.01 && Math.abs(y) <= h / 2 + 0.01))) throw new Error(`${id} leaves a cell of ${w} x ${h}`)
  const area = Math.abs(p.reduce((a, [x, y], i) => { const [u, v] = p[(i + 1) % p.length]; return a + x * v - u * y }, 0)) / 2
  if (area < 0.25 * Math.min(w, h) ** 2) throw new Error(`${id} shows too little of ${w} x ${h}: ${area}`)
}
console.log(`masks: ${Object.keys(MASKS).length} all right`)
