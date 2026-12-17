import { useCallback, useEffect, useState } from 'react'

export type Route = 'home' | 'files' | 'apps' | 'vm' | 'nas' | 'terminal' | 'logs' | 'tasks' | 'me' | 'app' | 'missing'

const ROUTES: Route[] = ['home', 'files', 'apps', 'vm', 'nas', 'terminal', 'logs', 'tasks', 'me', 'app']

export const currentRoute = (): Route => {
  const { hash, pathname } = window.location
  const p = hash.replace(/^#\/?/, '').split(/[/?]/)[0]
  if (ROUTES.includes(p as Route)) return p as Route
  // reset is the link in the password email, opened while already signed in
  if (p === 'reset') return 'home'
  return p ? 'missing' : pathname === '/' || hash ? 'home' : 'missing'
}

const query = () => new URLSearchParams(window.location.hash.split('?')[1] ?? '')

/** When leaving an address, remember where it was scrolled to (the page and scroll areas with data-keep), and restore it on return (e.g. back from file manager) */
type Spot = { y: number; boxes: Record<string, number> }
const spots = new Map<string, Spot>()

function remember(hash: string) {
  const boxes: Record<string, number> = {}
  document.querySelectorAll<HTMLElement>('[data-keep]').forEach((el) => {
    if (el.scrollTop > 0) boxes[el.dataset.keep!] = el.scrollTop
  })
  if (window.scrollY > 0 || Object.keys(boxes).length) spots.set(hash, { y: window.scrollY, boxes })
}

/** Content loads asynchronously and the previous page's unmount may scroll back to top: wait until the content is tall enough before scrolling there, and hold it for 0.3 s, at most 3 s; stop if the user scrolls */
function restore({ y, boxes }: Spot) {
  const start = Date.now()
  let held = 0
  let done = false
  // trackpad horizontal swipe-back also produces wheel events; only vertical scrolling counts as the user taking over
  const wheel = (e: WheelEvent) => Math.abs(e.deltaY) > Math.abs(e.deltaX) && Math.abs(e.deltaY) > 4 && stop()
  const stop = () => {
    done = true
    window.removeEventListener('wheel', wheel)
  }
  window.addEventListener('wheel', wheel, { passive: true })
  window.addEventListener('touchstart', stop, { once: true })
  window.addEventListener('keydown', stop, { once: true })
  const put = (el: { scrollTop: number; scrollHeight: number; clientHeight: number } | null, to: number) => {
    if (!el) return false
    if (Math.abs(el.scrollTop - to) < 2) return true
    if (el.scrollHeight - el.clientHeight >= to) el.scrollTop = to
    return false
  }
  const step = () => {
    if (done) return
    let ok = put(document.scrollingElement as HTMLElement, y)
    for (const [k, to] of Object.entries(boxes)) ok = put(document.querySelector<HTMLElement>(`[data-keep="${k}"]`), to) && ok
    if (ok) {
      if (++held >= 6) return stop()
    } else held = 0
    if (Date.now() - start < 3000) setTimeout(step, 50)
    else stop()
  }
  setTimeout(step, 0)
}

// Refreshing the page also returns to the same place: remember in sessionStorage before leaving, scroll there once the content appears after loading
const RELOAD = 'nas.scroll'
window.addEventListener('pagehide', () => {
  remember(window.location.hash)
  const spot = spots.get(window.location.hash)
  if (spot) sessionStorage.setItem(RELOAD, JSON.stringify({ hash: window.location.hash, ...spot }))
  else sessionStorage.removeItem(RELOAD)
})
{
  const saved = JSON.parse(sessionStorage.getItem(RELOAD) ?? 'null') as (Spot & { hash: string }) | null
  sessionStorage.removeItem(RELOAD)
  if (saved && saved.hash === window.location.hash) {
    history.scrollRestoration = 'manual' // when the browser restores it itself the content hasn't loaded and it lands at the top
    restore(saved)
  }
}

/** Minimal hash router: #/<route>?k=v */
export function useRoute(): Route {
  const [route, setRoute] = useState<Route>(currentRoute)
  useEffect(() => {
    const on = (e: HashChangeEvent) => {
      const next = currentRoute()
      // a hashchange emitted by the page itself (e.g. removing a param) has no oldURL and doesn't count as leaving
      if (!e.oldURL) return
      remember(new URL(e.oldURL).hash)
      const back = spots.get(window.location.hash)
      spots.delete(window.location.hash)
      setRoute((prev) => {
        if (back) restore(back)
        else if (prev !== next) window.scrollTo(0, 0)
        return next
      })
    }
    window.addEventListener('hashchange', on)
    return () => window.removeEventListener('hashchange', on)
  }, [])
  return route
}

/**
 * Go to an in-page address. Uses history instead of setting location.hash: Safari 27 sometimes reloads the whole page
 * right after a hash change when the tab was opened from an address (not after a refresh), which flashes and drops all state.
 */
export function navigate(hash: string) {
  move(hash, false)
}

/** Like navigate, but replaces the current history entry */
export function replaceHash(hash: string) {
  move(hash, true)
}

function move(hash: string, replace: boolean) {
  if (!hash.startsWith('#')) hash = `#${hash}`
  if (hash === window.location.hash) return
  const oldURL = window.location.href
  const to = window.location.pathname === '/' ? hash : `/${hash}` // away from a path that doesn't exist
  if (replace) history.replaceState(null, '', to)
  else history.pushState(null, '', to)
  window.dispatchEvent(new HashChangeEvent('hashchange', { oldURL, newURL: window.location.href }))
}

/** Follow plain clicks on in-page links (href="#/...") with navigate; opening in a new tab or window is left to the browser */
export function followLinks() {
  window.addEventListener('click', (e) => {
    if (e.defaultPrevented || e.button !== 0 || e.metaKey || e.ctrlKey || e.shiftKey || e.altKey) return
    const a = e.target instanceof Element ? e.target.closest('a') : null
    const href = a?.getAttribute('href')
    if (!a || !href?.startsWith('#/') || (a.target && a.target !== '_self') || a.hasAttribute('download')) return
    e.preventDefault()
    navigate(href)
  })
}

/** In-page secondary tab, synced to the address bar ?tab= */
export function useHashTab<T extends string>(valid: readonly T[], fallback: T): [T, (t: T) => void] {
  const read = useCallback((): T => {
    const t = query().get('tab') as T | null
    return t && valid.includes(t) ? t : fallback
  }, [valid, fallback])
  const [tab, setTab] = useState<T>(read)
  useEffect(() => {
    const on = () => setTab(read())
    window.addEventListener('hashchange', on)
    return () => window.removeEventListener('hashchange', on)
  }, [read])
  const pick = (t: T) => {
    setTab(t)
    const base = window.location.hash.split('?')[0] || '#/'
    history.replaceState(null, '', `${base}?tab=${t}`)
  }
  return [tab, pick]
}

/** Read address bar params (e.g. #/apps?id=xxx) */
export const readQuery = (key: string) => query().get(key)

/** Subscribe to address bar params: also updates when the hash changes within the same page */
export function useQueryParam(key: string) {
  const [v, setV] = useState(() => readQuery(key))
  useEffect(() => {
    const on = () => setV(readQuery(key))
    window.addEventListener('hashchange', on)
    return () => window.removeEventListener('hashchange', on)
  }, [key])
  return v
}

/** Remove a param from the address bar (doesn't trigger a route change) */
export function dropQuery(key: string) {
  const [base, qs = ''] = window.location.hash.split('?')
  const q = new URLSearchParams(qs)
  if (!q.has(key)) return
  q.delete(key)
  const rest = q.toString()
  history.replaceState(null, '', rest ? `${base}?${rest}` : base)
  // notify subscribers (replaceState itself doesn't fire hashchange)
  window.dispatchEvent(new HashChangeEvent('hashchange'))
}
