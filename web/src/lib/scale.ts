// Per-device display sizes, kept in localStorage: ui scales everything (the root rem), font only text.
export type ScaleKey = 'ui' | 'font'

export const getScale = (k: ScaleKey) => Number(localStorage.getItem(`scale.${k}`)) || 1

export function setScale(k: ScaleKey, v: number) {
  localStorage.setItem(`scale.${k}`, String(v))
  document.documentElement.style.setProperty(`--${k}-scale`, String(v))
}

for (const k of ['ui', 'font'] as const) setScale(k, getScale(k))
