import { appById, type AppId } from '../lib/apps'
import { HOUR, MIN } from '../lib/format'
import { useSelect } from '../lib/store'
import { toast } from '../lib/toast'
import { tasks } from './live'
import type { Task } from './types'
import { t } from '../lib/i18n'

const APP: Record<string, AppId> = { Storage: 'nas', Containers: 'docker', Backup: 'backup', Upload: 'files' }
export const appOf = (t: Task) => appById(APP[t.source] ?? 'settings')

export const isRunning = (t: Task) => t.state === 'run'

/** Number in progress, paused ones excluded; re-render only when the count changes */
export const useRunning = () => useSelect(tasks, (l) => l?.filter((t) => isRunning(t) && !t.paused).length ?? 0)

/** Time remaining: less than 1 min / 12 min / 1 h 20 min; empty when it can't be computed */
const hours = (m: number) => (m % 60 ? t`${Math.floor(m / 60)} hr ${m % 60} min` : t`${Math.floor(m / 60)} hours`)

export function leftText(task: Pick<Task, 'left'>) {
  if (task.left < 0) return ''
  if (task.left < 60) return t`Less than a minute`
  const m = Math.round(task.left / 60)
  if (m < 60) return t`${m} minutes`
  if (m < 1440) return hours(m)
  return t`${Math.round(m / 1440)} days`
}

export function took(task: Task) {
  const ms = task.end - task.start
  if (ms < MIN) return t`${Math.max(1, Math.round(ms / 1000))} seconds`
  const m = Math.round(ms / MIN)
  return ms < HOUR ? t`${m} minutes` : hours(m)
}

/** Delete one record, or clear all completed and failed ones */
export async function removeTask(id: number | 'done' | 'fail') {
  const res = await fetch(`/api/v1/tasks${typeof id === 'number' ? `/${id}` : `?state=${id}`}`, { method: 'DELETE' }).catch(() => null)
  if (!res?.ok) toast.error(t`Couldn't delete. Can't connect to the server`)
}
