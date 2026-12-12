import { useEffect, useRef, useState } from 'react'

/** Keep returning the last value after it becomes empty: content doesn't vanish during dialog/drawer close animations. Uses a ref, so no extra render */
export function useLast<T>(v: T | null | undefined): T | null {
  const last = useRef<T | null>(v ?? null)
  useEffect(() => {
    if (v) last.current = v
  }, [v])
  return v ?? last.current
}

/**
 * Run once immediately, then every ms; restart when key changes, don't run when ms is 0.
 * Pauses while the page is in the background; on return, runs at once if it has expired.
 */
export function usePoll(work: () => unknown, ms: number, key?: unknown) {
  const run = useRef(work)
  useEffect(() => {
    run.current = work
  })
  useEffect(() => {
    if (!ms) return
    let last = 0
    const tick = () => {
      if (document.hidden) return
      last = Date.now()
      void run.current()
    }
    const back = () => Date.now() - last >= ms && tick()
    tick()
    const t = setInterval(tick, ms)
    document.addEventListener('visibilitychange', back)
    return () => {
      clearInterval(t)
      document.removeEventListener('visibilitychange', back)
    }
  }, [ms, key])
}

/**
 * Show a long list in batches, adding one when scrolled to the end. Returns how many to show now and a ref for the element to put at the end of the list.
 * Starts over when key changes (new folder, new filter).
 */
export function useMore(total: number, step: number, key: string) {
  const [at, setAt] = useState({ key, limit: step })
  const limit = at.key === key ? at.limit : step
  const end = useRef<HTMLDivElement>(null)
  useEffect(() => {
    if (!end.current || limit >= total) return
    const o = new IntersectionObserver((e) => e[0].isIntersecting && setAt({ key, limit: limit + step }), { rootMargin: '800px' })
    o.observe(end.current)
    return () => o.disconnect()
  }, [key, limit, step, total])
  /** show at least this many items */
  const reach = (n: number) => setAt({ key, limit: Math.max(limit, n) })
  return [limit, end, reach] as const
}

/** Re-render every half minute: keeps relative times like "5 minutes ago" accurate */
export function useMinute() {
  const [, tick] = useState(0)
  usePoll(() => tick((n) => n + 1), 30_000)
}
