import { ICON } from '../components/icons'
import { createStore, useStore } from '../lib/store'
import { netMounts, uploads } from './mounts'
import { place } from './place'
import { sharing, type Volume } from './sharing'
import { attempt, request } from '../lib/http'
import { t } from '../lib/i18n'

/** Where a backup is stored; each location records its own result, and one failing does not affect the others */
export type BackupDest = { vol: string; dir: string; name: string; state: 'new' | 'ok' | 'fail' | 'running'; good: number; vers: number[]; note: string; pct: number; size?: number }
/** One run, one entry per location; newest first */
export type BackupRun = { time: number; took: number; name: string; state: 'ok' | 'fail' | 'stop'; note: string }
export type BackupMode = 'inc' | 'full' | 'mirror'
export const BACKUP_MODES: Record<BackupMode, string> = { inc: t`Incremental`, full: t`Full`, mirror: t`Mirror` }
/** Special backup source item: this machine's settings, not a folder */
export const SYS = 'system-config'
export const MANUAL = 'Manual'
/** restoring is the restore progress, -1 when not restoring */
export type BackupJob = {
  id: string
  name: string
  srcs: string[]
  mode: BackupMode
  schedule: string
  versions: number
  paused: boolean
  created: number
  next: number
  dests: BackupDest[]
  restoring: number
  /** Speed of the backup or restore running now, in bytes per second */
  rate?: number
  runs: BackupRun[] | null
}

/** Updated from the event stream */
export const backups = createStore<BackupJob[]>([])

export const call = async (path: string, done?: string, body?: unknown, method: 'POST' | 'DELETE' = 'POST') => !!(await attempt(request(`/api/v1/backups${path}`, method, body), done))

/** Places a backup can go; why is the reason it can't be used now, off means not mounted and uploaded directly, vague means free space is unknown */
export type BackupTarget = Volume & { why?: string; off?: boolean; vague?: boolean }
export function useBackupTargets(): BackupTarget[] {
  const vols = useStore(sharing)?.volumes ?? []
  const nets = useStore(netMounts)
  return [
    ...vols,
    ...nets.map((m) => ({
      pool: m.id,
      path: m.mount,
      name: m.name,
      free: m.free,
      kind: m.kind,
      why: m.readonly ? t`Read-only` : m.status === 'on' || uploads(m.kind) ? undefined : t`Not connected`,
      off: m.status !== 'on' && uploads(m.kind),
      vague: !m.total,
    })),
  ]
}
/** Locations used by backups that are reachable now */
export const reachable = (list: BackupTarget[]) => list.filter((t) => !t.why)

export const inside = (path: string, dir: string) => path === dir || path.startsWith(`${dir}/`)
/** Location of the backup folder; for unmounted storage it is the path in the cloud drive */
export const destPath = (v: BackupTarget, dir: string) => (v.off ? `/${dir}` : dir ? `${v.path}/${dir}` : v.path)
/** The backup folder is inside the backup source, so the backup would back itself up */
export const nested = (srcs: string[], v: BackupTarget, dir: string) => !v.off && srcs.some((s) => inside(destPath(v, dir), s))
export const defaultDir = (srcs: string[], v: Volume) => (nested(srcs, v, t`Backup`) ? t`Backup copy` : t`Backup`)
export const sameVolume = (srcs: string[], v: Volume) => srcs.some((s) => inside(s, v.path))
export const srcName = (src: string) => place(src).split('/').pop()!

/** State of the whole job: running if any location is running, failed if any failed */
export function jobState(j: BackupJob): BackupDest['state'] {
  const has = (s: BackupDest['state']) => j.dests.some((d) => d.state === s)
  return has('running') ? 'running' : has('fail') ? 'fail' : has('ok') ? 'ok' : 'new'
}
export const jobLast = (j: BackupJob) => Math.max(0, ...j.dests.map((d) => d.good))
export function jobPct(j: BackupJob) {
  const run = j.dests.filter((d) => d.state === 'running')
  return run.length ? Math.round(run.reduce((a, d) => a + d.pct, 0) / run.length) : 0
}
const srcPath = (s: string) => (s === SYS ? t`System settings` : place(s))
/** The list shows at most three rows; the rest are in the details */
export const srcLines = (srcs: string[]) => (srcs.length > 3 ? [...srcs.slice(0, 2).map(srcPath), t`${srcs.length - 2} more items`] : srcs.map(srcPath))
export const targetIcon = (t?: Volume) => (!t?.kind ? ICON.disk : t.kind === 'smb' || t.kind === 'nfs' ? ICON.monitor : ICON.cloud)
