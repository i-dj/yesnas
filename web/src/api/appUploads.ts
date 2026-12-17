import type { Task } from './types'
import { bytes } from '../lib/format'
import { navigate } from '../lib/router'
import { createStore } from '../lib/store'
import { toast } from '../lib/toast'
import { t } from '../lib/i18n'

/**
 * Uploads running inside an embedded app (pages/WebApp.tsx), shown with YesNAS's own background tasks and messages.
 * They belong to this page: the server knows nothing about them, and the app's frame is kept open until they end.
 */
export const appTasks = createStore<Task[]>([])

/** What an app tells us (message app:uploads); null when it has nothing left to upload */
type Report = { state: 'run' | 'paused' | 'fail' | 'done'; count: number; name: string; sent: number; total: number; left: number; failed: number; existing: number; error: string; retry: boolean }
export type UploadOrder = 'pause' | 'resume' | 'cancel' | 'dismiss'

const orders = new Map<string, (order: UploadOrder) => void>()
/** Pause, resume (or retry), cancel, or forget the failed files */
export const orderUpload = (app: string, order: UploadOrder) => orders.get(app)?.(order)

const num = (x: unknown) => (typeof x === 'number' && Number.isFinite(x) ? x : 0)
const str = (x: unknown) => (typeof x === 'string' ? x.slice(0, 300) : '')

function read(x: unknown): Report | null {
  if (typeof x !== 'object' || !x) return null
  const r = x as Record<string, unknown>
  const state = (['run', 'paused', 'fail', 'done'] as const).find((s) => s === r.state)
  if (!state) return null
  return {
    state,
    count: num(r.count),
    name: str(r.name),
    sent: num(r.sent),
    total: num(r.total),
    left: num(r.left),
    failed: num(r.failed),
    existing: num(r.existing),
    error: str(r.error),
    retry: r.retry === true,
  }
}

let seq = 0
/** The app's uploads changed. send passes an order back to the app */
export function reportUploads(app: string, message: unknown, send: (order: UploadOrder) => void) {
  const r = read(message)
  const before = appTasks.get().find((x) => x.app === app)
  const others = appTasks.get().filter((x) => x.app !== app)
  if (!r) return forgetUploads(app)
  orders.set(app, send)
  const what = r.count === 1 ? r.name : t`${r.count} files`
  if (r.state === 'done') {
    const existing = r.existing ? t`${r.existing} items already exist` : ''
    if (r.existing === r.count) toast.info(existing)
    else toast.ok(t`Uploaded ${what}`, { desc: [bytes(r.total), existing].filter(Boolean).join(' · ') })
    return
  }
  const going = r.state !== 'fail'
  if (going && before?.state !== 'run') toast(t`Uploading ${what}`, { desc: t`You can switch pages, but keep this tab open`, action: { label: t`View`, onClick: () => navigate('#/tasks') } })
  if (!going && before?.state !== 'fail')
    toast.error(r.failed < r.count ? t`${r.failed} files weren't uploaded` : t`Upload failed`, {
      desc: r.error || undefined,
      duration: 10_000,
      action: r.retry ? { label: t`Retry`, onClick: () => orderUpload(app, 'resume') } : undefined,
    })
  const same = before && (before.state === 'run') === going
  const task: Task = {
    id: same ? before.id : --seq, // below 0, so never the id of a task on the server
    app,
    source: 'Upload',
    name: t`Upload ${what}`,
    detail: going ? `${bytes(r.sent)} / ${bytes(r.total)}` : r.failed < r.count ? t`${r.failed} files weren't uploaded` : bytes(r.total),
    state: going ? 'run' : 'fail',
    error: going ? '' : r.error || t`Upload failed`,
    start: before?.start ?? Date.now(),
    end: going ? 0 : same ? before.end : Date.now(),
    pct: r.total ? Math.min(100, (r.sent / r.total) * 100) : 0,
    left: r.state === 'run' && r.left > 0 ? r.left : -1,
    speed: 0,
    paused: r.state === 'paused',
    retry: r.retry,
  }
  appTasks.set([task, ...others])
}

/** The app has nothing left to upload, or its frame is gone */
export function forgetUploads(app: string) {
  orders.delete(app)
  if (appTasks.get().some((x) => x.app === app)) appTasks.set((l) => l.filter((x) => x.app !== app))
}
