import { useEffect, useRef, useState, type ImgHTMLAttributes } from 'react'
import { photo } from '../../lib/photocache'

const near = new WeakMap<Element, () => void>()
const eye = new IntersectionObserver((l) => l.forEach((e) => { if (e.isIntersecting) { eye.unobserve(e.target); near.get(e.target)?.() } }), { rootMargin: '800px' })

/** An <img> that keeps its picture in this browser. lazy: loads when it comes near the screen. */
export function Photo({ src, lazy, ...img }: ImgHTMLAttributes<HTMLImageElement> & { src: string; lazy?: boolean }) {
  const el = useRef<HTMLImageElement>(null)
  const [url, setUrl] = useState<string>()
  useEffect(() => {
    let on = true, made = ''
    const go = () => void photo(src).then((u) => { made = u; if (on) setUrl(u); else URL.revokeObjectURL(u) })
    const e = el.current
    if (lazy && e) { near.set(e, go); eye.observe(e) } else go()
    return () => { on = false; if (e) eye.unobserve(e); setUrl(undefined); URL.revokeObjectURL(made) }
  }, [src, lazy])
  return <img ref={el} {...img} src={url} />
}
