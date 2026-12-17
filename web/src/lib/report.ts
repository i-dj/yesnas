import { useEffect } from 'react'
import { t } from './i18n'
import { createStore, useStore } from './store'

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

/** Hand over what a person wrote, with the page they are on. The server sends it on by itself, later when it is offline; throws only when the server can't be reached */
export async function sendFeedback(message: string) {
  const res = await fetch('/api/v1/feedback', { method: 'POST', body: JSON.stringify({ kind: 'feedback', message, url: window.location.href }) }).catch(() => null)
  if (res?.ok) return
  const out = (await res?.json().catch(() => null)) as { error?: string } | null
  throw new Error(out?.error || t`Can't connect to the server`)
}

const reach = createStore<boolean | null>(null)

/** Whether the NAS can reach the release center. Asked when the page loads and again each time the menu opens; no until the answer is in */
export function useOnline(open: boolean): boolean {
  useEffect(() => {
    if (!open && reach.get() !== null) return
    void fetch('/api/v1/feedback')
      .then((r) => (r.ok ? r.json() : null))
      .catch(() => null)
      .then((out: { online?: boolean } | null) => reach.set(!!out?.online))
  }, [open])
  return !!useStore(reach)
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
