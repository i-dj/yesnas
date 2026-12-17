/** A problem to report. app and version: set when it happened in an embedded app */
export interface Problem {
  kind: '404' | 'error'
  message: string
  detail?: string
  url?: string
  status?: number
  app?: string
  version?: string
}

const seen = new Set<string>()
// the page going away, a download cut off, layout chatter: nothing is wrong
const NOISE = /ResizeObserver loop|^Script error\.?$|AbortError|NotAllowedError|The operation was aborted|Load failed$|Failed to fetch|NetworkError/

/** Send a problem to the release center (through the server, which adds who and which version). The same one goes once per page load; failing is fine */
export function report(p: Problem) {
  const url = p.url ?? window.location.href
  const key = [p.app, p.kind, p.kind === '404' ? url : p.message].join('\n')
  if (!p.message || NOISE.test(p.message) || seen.has(key) || seen.size >= 50) return
  seen.add(key)
  void fetch('/api/v1/feedback', { method: 'POST', body: JSON.stringify({ ...p, detail: p.detail?.slice(0, 5000), url }), keepalive: true }).catch(() => {})
}

function thrown(e: unknown) {
  const err = e instanceof Error ? e : null
  report({ kind: 'error', message: err ? `${err.name}: ${err.message}` : String(e), detail: err?.stack })
}

/** Report errors nothing caught, the ones that break a page while drawing included */
export function watchErrors() {
  window.addEventListener('error', (e) => thrown(e.error ?? e.message))
  window.addEventListener('unhandledrejection', (e) => thrown(e.reason))
}
