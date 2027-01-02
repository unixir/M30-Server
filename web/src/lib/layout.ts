/** The arithmetic of photo grids. Everything is worked out for the size of the finished picture; the preview is the same, smaller. */
export type Plan = { by: 'rows' | 'cols'; counts: number[] }
/** How wide the rows (or columns) and the photos in them are, next to each other. */
export type Weights = { lines: number[]; cells: number[][] }
export type Rect = { x: number; y: number; w: number; h: number }
/** A border between two rows (at = -1) or between two photos of row `line`. `span` is what the two share, in pixels. */
export type Divider = Rect & { line: number; at: number; axis: 'x' | 'y'; span: number }
/** Which part of a photo is visible: the point in the middle (0 to 1) and how much it is enlarged. */
export type Crop = { fx: number; fy: number; z: number }

export const MAX_PHOTOS = 9
export const MAX_ZOOM = 6
const plan = (by: Plan['by'], ...counts: number[]): Plan => ({ by, counts })
const both = (...counts: number[]) => [plan('rows', ...counts), plan('cols', ...counts)]
export const PLANS: Record<number, Plan[]> = {
  2: [plan('cols', 1, 1), plan('rows', 1, 1)],
  3: [...both(1, 2), ...both(2, 1), ...both(1, 1, 1)],
  4: [plan('rows', 2, 2), ...both(1, 3), ...both(3, 1), ...both(1, 2, 1), ...both(1, 1, 1, 1)],
  5: [...both(2, 3), ...both(3, 2), ...both(1, 4), ...both(2, 1, 2), ...both(1, 2, 2)],
  6: [plan('rows', 3, 3), plan('rows', 2, 2, 2), ...both(1, 2, 3), ...both(2, 4), ...both(1, 4, 1)],
  7: [...both(2, 3, 2), ...both(3, 4), ...both(1, 3, 3), ...both(1, 2, 2, 2)],
  8: [plan('rows', 2, 2, 2, 2), plan('rows', 4, 4), ...both(3, 2, 3), ...both(2, 3, 3), ...both(1, 3, 4)],
  9: [plan('rows', 3, 3, 3), ...both(2, 3, 4), ...both(4, 5), ...both(1, 4, 4)],
}
export const even = (p: Plan): Weights => ({ lines: p.counts.map(() => 1), cells: p.counts.map((n) => Array<number>(n).fill(1)) })

const sum = (l: number[]) => l.reduce((a, b) => a + b, 0)
/** Divides `size` by weight with `gap` around and between the parts, and rounds so that neighbours always touch. */
function parts(weights: number[], size: number, gap: number) {
  const room = size - gap * (weights.length + 1), all = sum(weights)
  let at = gap
  return weights.map((w) => {
    const from = Math.round(at), to = Math.round(at + (room * w) / all)
    at += (room * w) / all + gap
    return { from, size: to - from }
  })
}

export function arrange(p: Plan, w: Weights, W: number, H: number, gap: number): { cells: Rect[]; dividers: Divider[] } {
  const rows = p.by === 'rows', cells: Rect[] = [], dividers: Divider[] = []
  const turn = (a: number, b: number, sa: number, sb: number): Rect => (rows ? { x: a, y: b, w: sa, h: sb } : { x: b, y: a, w: sb, h: sa })
  const along = rows ? W : H, across = rows ? H : W
  const lines = parts(w.lines, across, gap)
  lines.forEach((l, i) => {
    const inside = parts(w.cells[i], along, gap)
    inside.forEach((c, k) => {
      cells.push(turn(c.from, l.from, c.size, l.size))
      if (k) dividers.push({ ...turn(c.from - gap / 2, l.from, 0, l.size), line: i, at: k - 1, axis: rows ? 'x' : 'y', span: inside[k - 1].size + c.size })
    })
    if (i) dividers.push({ ...turn(0, l.from - gap / 2, along, 0), line: i - 1, at: -1, axis: rows ? 'y' : 'x', span: lines[i - 1].size + l.size })
  })
  return { cells, dividers }
}

/** Moves a border by `by` pixels. Neither neighbour gets smaller than a fifth of what they share. */
export function moveDivider(w: Weights, d: Divider, by: number): Weights {
  const shift = (l: number[], i: number) => {
    const both = l[i] + l[i + 1], first = Math.min(both * 0.8, Math.max(both * 0.2, l[i] + (by / d.span) * both))
    return l.map((v, k) => (k === i ? first : k === i + 1 ? both - first : v))
  }
  return d.at < 0 ? { ...w, lines: shift(w.lines, d.line) } : { ...w, cells: w.cells.map((c, i) => (i === d.line ? shift(c, d.at) : c)) }
}

/** The part of an iw x ih photo that fills a cell, and the crop corrected so that no edge of the photo shows. */
export function visible(iw: number, ih: number, cell: Rect, c: Crop) {
  const z = Math.min(MAX_ZOOM, Math.max(1, c.z)), scale = Math.max(cell.w / iw, cell.h / ih) * z
  const w = cell.w / scale, h = cell.h / scale
  const keep = (f: number, half: number) => Math.min(1 - half, Math.max(half, f))
  const fx = keep(c.fx, w / iw / 2), fy = keep(c.fy, h / ih / 2)
  return { x: fx * iw - w / 2, y: fy * ih - h / 2, w, h, scale, crop: { fx, fy, z } }
}

/** The upright box around a cell for a photo turned by a (radians). A photo that fills the box fills the cell. */
export function box(r: Rect, a: number): Rect {
  const c = Math.abs(Math.cos(a)), s = Math.abs(Math.sin(a))
  return { ...r, w: r.w * c + r.h * s, h: r.w * s + r.h * c }
}
