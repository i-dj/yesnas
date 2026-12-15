import { useEffect, useRef, useState } from 'react'
import { FolderRequest, type Wanted } from '../components/FolderRequest'
import { webApps } from '../api/webapps'
import { useStore } from '../lib/store'
import { t } from '../lib/i18n'

/** The app id and the page inside it from #/app/<id>/<path> */
function where() {
  const rest = window.location.hash.replace(/^#\/?app\/?/, '')
  const i = rest.indexOf('/')
  return i < 0 ? { id: rest, path: '/' } : { id: rest.slice(0, i), path: rest.slice(i) }
}

/**
 * An embedded web app (internal/webapps) in a frame that fills the page under the navigation.
 * It is on the same site, so it shares YesNAS's look (it follows data-theme and lang on <html>).
 * The app tells us which page it is on (message app:path), and we keep that in our address so a refresh lands there;
 * when our address changes from outside (⌘K results), we ask the app to go there (app:navigate) instead of reloading it.
 * The frame runs under the see-through navigation, so the app's pages scroll up behind it; we tell the app how tall the navigation is (app:inset)
 * so it leaves that room at the top. While the app shows something that fills the window (a photo, a slideshow), it says so (app:immersive)
 * and the frame goes over the navigation.
 * The app can ask the user for a folder on the NAS (app:pick-folder); it only gets the path (app:folder-picked, null when cancelled).
 */
export function WebApp() {
  const apps = useStore(webApps)
  const frame = useRef<HTMLIFrameElement>(null)
  const shown = useRef(where().path) // the page the app is on now
  const [start] = useState(where) // the app and page when opened; later moves happen inside the frame
  const app = apps.find((a) => a.id === start.id)
  const [immersive, setImmersive] = useState(false)
  // Hidden until the app's page has loaded: before that Safari paints the empty frame white, which flashes on every reload
  const [loaded, setLoaded] = useState(false)
  const [wanted, setWanted] = useState<Wanted | null>(null)
  const asked = useRef<string | null>(null) // the request still to be answered
  const answer = (path: string | null) => {
    if (asked.current === null) return
    frame.current?.contentWindow?.postMessage({ type: 'app:folder-picked', id: asked.current, path }, location.origin)
    asked.current = null
    setWanted(null)
  }

  // The frame fills the window, so the page behind it has nothing to scroll; give up its scrollbar and the room kept for it,
  // otherwise the app's own scrollbar sits a strip away from the window's edge (the frame is fixed to the window and
  // doesn't care). The navigation is laid out in the page, though, and would grow wider by that strip and move its
  // right-hand buttons, so the page keeps the same width with padding instead
  useEffect(() => {
    const root = document.documentElement
    // the width kept for the scrollbar now (0 where scrollbars float over the content); the body is as wide as the page's content,
    // which is what the navigation is laid out in (the root's clientWidth doesn't count a reserved but empty strip)
    const strip = Math.max(0, Math.round(window.innerWidth - document.body.getBoundingClientRect().width))
    const before = [root.style.overflow, root.style.scrollbarGutter, root.style.paddingRight]
    root.style.overflow = 'hidden'
    root.style.scrollbarGutter = 'auto'
    root.style.paddingRight = `${strip}px`
    return () => {
      root.style.overflow = before[0]
      root.style.scrollbarGutter = before[1]
      root.style.paddingRight = before[2]
    }
  }, [])

  useEffect(() => {
    const nav = document.querySelector('header')
    const inset = () => frame.current?.contentWindow?.postMessage({ type: 'app:inset', top: nav?.offsetHeight ?? 0 }, location.origin)
    const sized = new ResizeObserver(inset)
    if (nav) sized.observe(nav)
    return () => sized.disconnect()
  }, [])

  useEffect(() => {
    const onMessage = (e: MessageEvent) => {
      const m = e.data as { type?: string; path?: unknown; on?: unknown; id?: unknown; title?: unknown } | null
      if (e.origin !== location.origin || e.source !== frame.current?.contentWindow) return
      if (m?.type === 'app:immersive') return setImmersive(m.on === true)
      if (m?.type === 'app:pick-folder' && typeof m.id === 'string') {
        answer(null) // one at a time: a new request cancels the one before
        asked.current = m.id
        return setWanted({ id: m.id, title: typeof m.title === 'string' ? m.title.slice(0, 80) : '' })
      }
      if (m?.type === 'app:hello') {
        const top = document.querySelector('header')?.offsetHeight ?? 0
        return frame.current?.contentWindow?.postMessage({ type: 'app:inset', top }, location.origin)
      }
      if (m?.type !== 'app:path' || typeof m.path !== 'string') return
      shown.current = m.path
      const hash = `#/app/${start.id}${m.path === '/' ? '' : m.path}`
      if (hash !== window.location.hash) history.replaceState(null, '', hash)
    }
    const onHash = () => {
      const { id, path } = where()
      if (id !== start.id || path === shown.current) return
      frame.current?.contentWindow?.postMessage({ type: 'app:navigate', path }, location.origin)
    }
    window.addEventListener('message', onMessage)
    window.addEventListener('hashchange', onHash)
    return () => {
      window.removeEventListener('message', onMessage)
      window.removeEventListener('hashchange', onHash)
    }
  }, [start])

  if (!app) return apps.length ? <p className="page py-16 text-center text-sm text-sub">{t`This app isn't set up`}</p> : null
  return (
    <>
      <iframe
        ref={frame}
        title={app.name}
        src={`/apps/${app.id}${start.path}`}
        allow="fullscreen"
        onLoad={() => setLoaded(true)}
        className={`fixed inset-0 block h-dvh w-full border-0 transition-opacity duration-200 ${immersive ? 'z-50 bg-black' : 'bg-transparent'} ${loaded ? '' : 'opacity-0'}`}
      />
      <FolderRequest wanted={wanted} onAnswer={answer} />
    </>
  )
}
