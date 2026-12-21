import { useSyncExternalStore } from 'react'

// Settings kept on this device only (localStorage), not on the account: a phone and a TV want different things.

const NAV_TOP = 'm30.navTop'
const CHANGED = 'm30:pref'

export const getNavTop = () => { try { return localStorage.getItem(NAV_TOP) === '1' } catch { return false } }
export const setNavTop = (v: boolean) => {
  try { localStorage.setItem(NAV_TOP, v ? '1' : '0') } catch { /* not kept */ }
  window.dispatchEvent(new Event(CHANGED))
}

/** The phone's tab bar at the top of the screen instead of the bottom. */
export const useNavTop = () => useSyncExternalStore((cb) => {
  window.addEventListener(CHANGED, cb)
  window.addEventListener('storage', cb)
  return () => { window.removeEventListener(CHANGED, cb); window.removeEventListener('storage', cb) }
}, getNavTop)
