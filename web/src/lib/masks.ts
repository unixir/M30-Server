// Shapes for the photos in a grid, as corner points around the middle of a cell of w by h. Nothing may leave the cell.
type Pt = [number, number]
const TAU = Math.PI * 2
/** n points around the middle; r gives how far out each one is: 1 = the edge of the cell (or of the largest circle in it). */
const round = (w: number, h: number, n: number, r: (a: number, i: number) => number): Pt[] =>
  Array.from({ length: n }, (_, i) => { const a = (i / n) * TAU - Math.PI / 2, k = r(a, i); return [(Math.cos(a) * w * k) / 2, (Math.sin(a) * h * k) / 2] })
/** Walks along the four edges in steps of about `step` and pushes each point inwards by depth(i). */
function edges(w: number, h: number, step: number, depth: (i: number) => number): Pt[] {
  const out: Pt[] = []
  let i = 0
  for (const [x, y, dx, dy, len] of [[-w / 2, -h / 2, 1, 0, w], [w / 2, -h / 2, 0, 1, h], [w / 2, h / 2, -1, 0, w], [-w / 2, h / 2, 0, -1, h]]) {
    const n = Math.max(2, Math.round(len / step / 2) * 2)
    for (let k = 0; k < n; k++) {
      const at = (k / n) * len, d = k ? depth(i) : 0, inward = Math.min(d, at, len - at)
      out.push([x + dx * at - dy * inward, y + dy * at + dx * inward])
      i++
    }
  }
  return out
}
const noise = (i: number) => { const x = Math.sin(i * 127.1 + 11.7) * 43758.5453; return x - Math.floor(x) } // the same jags every time
const rounded = (w: number, h: number, r: number): Pt[] => [[1, -1, -1], [1, 1, 0], [-1, 1, 1], [-1, -1, 2]].flatMap(([x, y, q]) =>
  Array.from({ length: 13 }, (_, i): Pt => { const a = ((q + i / 12) * Math.PI) / 2; return [x * (w / 2 - r) + r * Math.cos(a), y * (h / 2 - r) + r * Math.sin(a)] }))

export const MASKS: Record<string, { name: string; points: (w: number, h: number) => Pt[] }> = {
  none: { name: 'Square', points: (w, h) => [[-w / 2, -h / 2], [w / 2, -h / 2], [w / 2, h / 2], [-w / 2, h / 2]] },
  rounded: { name: 'Rounded', points: (w, h) => rounded(w, h, Math.min(w, h) * 0.14) },
  squircle: { name: 'Squircle', points: (w, h) => round(w, h, 96, (a) => (Math.abs(Math.cos(a)) ** 4 + Math.abs(Math.sin(a)) ** 4) ** -0.25) },
  circle: { name: 'Circle', points: (w, h) => round(Math.min(w, h), Math.min(w, h), 96, () => 1) },
  oval: { name: 'Oval', points: (w, h) => round(w, h, 96, () => 1) },
  arch: { name: 'Arch', points: (w, h) => { const r = Math.min(w / 2, h); return [...Array.from({ length: 49 }, (_, i): Pt => { const a = Math.PI + (i / 48) * Math.PI; return [(Math.cos(a) * w) / 2, -h / 2 + r + Math.sin(a) * r] }), [w / 2, h / 2], [-w / 2, h / 2]] } },
  hexagon: { name: 'Hexagon', points: (w, h) => round(Math.min(w, h), Math.min(w, h), 6, () => 1) },
  diamond: { name: 'Diamond', points: (w, h) => round(w, h, 4, () => 1) },
  star: { name: 'Star', points: (w, h) => round(Math.min(w, h), Math.min(w, h), 10, (_, i) => (i % 2 ? 0.5 : 1)) },
  heart: { name: 'Heart', points: (w, h) => { const s = Math.min(w, h); return Array.from({ length: 96 }, (_, i): Pt => { const a = (i / 96) * TAU; return [(s / 2) * Math.sin(a) ** 3, (-s / 34) * (13 * Math.cos(a) - 5 * Math.cos(2 * a) - 2 * Math.cos(3 * a) - Math.cos(4 * a) + 2.5)] }) } },
  flower: { name: 'Flower', points: (w, h) => round(Math.min(w, h), Math.min(w, h), 160, (a) => 0.88 + 0.12 * Math.cos(8 * a)) },
  blob: { name: 'Blob', points: (w, h) => round(w, h, 120, (a) => 0.87 + 0.07 * Math.sin(2 * a + 1) + 0.06 * Math.sin(3 * a + 4)) },
  burst: { name: 'Burst', points: (w, h) => round(Math.min(w, h), Math.min(w, h), 48, (_, i) => (i % 2 ? 0.84 : 1)) },
  stamp: { name: 'Stamp', points: (w, h) => { const s = Math.min(w, h) / 90; return edges(w, h, s, (i) => 2.2 * s * Math.max(0, Math.sin((i * TAU) / 8))) } },
  zigzag: { name: 'Zigzag', points: (w, h) => { const s = Math.min(w, h) / 22; return edges(w, h, s, (i) => (i % 2 ? s : 0)) } },
  torn: { name: 'Torn paper', points: (w, h) => { const s = Math.min(w, h); return edges(w, h, s / 60, (i) => s * (0.012 + 0.035 * noise(Math.floor(i / 5)) + 0.022 * noise(i + 500))) } },
}

/** Adds the shape to the path, `by` times its size in each direction. */
export function trace(g: CanvasRenderingContext2D, mask: string, w: number, h: number, dx = 0, bx = 1, by = 1) {
  g.beginPath()
  MASKS[mask].points(w, h).forEach(([x, y], i) => g[i ? 'lineTo' : 'moveTo'](x * bx + dx, y * by))
  g.closePath()
}

export type Edge = { mask: string; soft: number; size: number } // soft: how blurred (0 to 1); size: of the shape, 1 = as large as fits

/** Fills the shape in white with soft edges that end inside the cell; g has its zero in the middle and k pixels per unit. */
export function stencil(g: CanvasRenderingContext2D, { mask, soft, size }: Edge, w: number, h: number, k: number) {
  g.fillStyle = '#fff'
  if (!soft) { trace(g, mask, w, h, 0, size, size); g.fill(); return }
  // The blurred shadow of a shape outside the picture: Safari has no blur filter.
  const sigma = (soft * size * Math.min(w, h)) / 10, far = 3 * w
  g.shadowColor = '#fff'
  g.shadowBlur = 2 * sigma * k
  g.shadowOffsetX = far * k
  trace(g, mask, w, h, -far, size - (4 * sigma) / w, size - (4 * sigma) / h)
  g.fill()
  g.shadowColor = 'transparent'
}
