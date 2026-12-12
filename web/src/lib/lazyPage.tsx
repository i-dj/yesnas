import { useEffect, useState, type ComponentType } from 'react'
import { t } from './i18n'

/**
 * Lazily loaded page. Unlike React.lazy: when the code is already downloaded it shows synchronously, so switching pages doesn't flash blank.
 * preload is for downloading ahead when idle.
 */
const STUCK = 8000
const RELOADED = 'nas.page-reloaded'

export function lazyPage(load: () => Promise<ComponentType>) {
  let Page: ComponentType | null = null
  let pending: Promise<void> | null = null
  const preload = () =>
    (pending ??= load().then(
      (c) => {
        Page = c
      },
      (e) => {
        pending = null // allow retry after a failure
        throw e
      },
    ))

  function LazyPage() {
    const [, loaded] = useState(false)
    const [failed, setFailed] = useState(false)
    useEffect(() => {
      // the code wasn't there at render but has arrived by now: draw again, or it stays blank
      if (Page) return void (sessionStorage.removeItem(RELOADED), loaded(true))
      let done = false
      preload().then(
        () => ((done = true), sessionStorage.removeItem(RELOADED), loaded(true)),
        () => ((done = true), setFailed(true)),
      )
      // the page code request sometimes hangs, neither succeeding nor failing, leaving the page blank: wait a while and refresh once automatically, then show a notice if it still fails
      const timer = setTimeout(() => {
        if (done) return
        console.warn('page code timed out', location.hash)
        if (sessionStorage.getItem(RELOADED)) return setFailed(true)
        sessionStorage.setItem(RELOADED, '1')
        location.reload()
      }, STUCK)
      return () => clearTimeout(timer)
    }, [])
    if (Page) return <Page />
    if (!failed) return <main className="page min-h-svh" aria-busy="true" />
    return (
      <main className="page flex min-h-[60svh] flex-col items-center justify-center gap-3 text-sm text-sub">
        {t`Couldn't load the page. The system may have just been updated.`}
        <button type="button" onClick={() => location.reload()} className="text-ink hover:underline">
          {t`Refresh page`}
        </button>
      </main>
    )
  }
  return Object.assign(LazyPage, { preload })
}
