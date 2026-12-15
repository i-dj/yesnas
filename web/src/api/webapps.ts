import { createStore } from '../lib/store'
import { request } from '../lib/http'

/** A web app shown inside YesNAS under /apps/<id>/ (see internal/webapps); search is its ⌘K search path; canImport: folders on the NAS can be copied into it */
export type WebApp = { id: string; name: string; upstream?: string; search?: string; canImport?: boolean }

export const webApps = createStore<WebApp[]>([])

export const loadWebApps = () =>
  request<WebApp[]>('/api/v1/webapps').then(
    (list) => webApps.set(list ?? []),
    () => {},
  )

/** The YesNAS address of a page inside an app, e.g. #/app/photos/album/1 */
export const appHref = (id: string, path = '/') => `#/app/${id}${path === '/' ? '' : path}`

/** One group of results from an app's ⌘K search; thumb, path and more are addresses inside the app */
export type AppGroup = { kind: string; tile?: boolean; total?: number; more?: string; items: { id: string; title?: string; count?: number; thumb?: string; path: string }[] }

/** Ask each app that can search, at the same time; an app that is slow or not running just gives nothing */
export const searchApps = (apps: WebApp[], q: string, signal: AbortSignal) =>
  Promise.all(
    apps
      .filter((a) => a.search)
      .map((app) =>
        fetch(`/apps/${app.id}${app.search}?${new URLSearchParams({ q })}`, { signal: AbortSignal.any([signal, AbortSignal.timeout(4000)]) })
          .then((r) => (r.ok ? (r.json() as Promise<{ groups?: AppGroup[] }>) : { groups: [] }))
          .then((r) => (r.groups ?? []).map((g) => ({ app, group: g })))
          .catch(() => []),
      ),
  ).then((l) => l.flat())
