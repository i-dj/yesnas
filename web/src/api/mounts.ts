import { createStore } from '../lib/store'
import type { Inside } from './sharing'
import { attempt, request } from '../lib/http'
import { t } from '../lib/i18n'

export type NetKind = 'smb' | 'nfs' | 'webdav' | 'ftp' | 'sftp' | 's3' | 'drive' | 'onedrive' | 'dropbox'
/** Signed in on the cloud drive's web page */
export const isCloud = (k: NetKind) => k === 'drive' || k === 'onedrive' || k === 'dropbox'
/** SFTP login method: empty is password, key is YesNAS's key, own is an imported private key */
export type NetAuth = '' | 'key' | 'own'
/** Network storage: mounts a remote share under /mnt. total of 0 means the server did not report capacity */
export type NetMount = {
  id: string
  name: string
  kind: NetKind
  host: string
  port: number
  path: string
  user: string
  auth: NetAuth
  mount: string
  readonly: boolean
  auto: boolean
  status: 'on' | 'off' | 'error'
  error: string
  total: number
  used: number
  free: number
  created?: number
  account?: string
}
export type MountInput = Omit<NetMount, 'id' | 'status' | 'error' | 'total' | 'used' | 'free' | 'created' | 'account'> & { id?: string; pass?: string; key?: string }

export const NET_KINDS: Record<NetKind, { name: string; desc: string; port?: number }> = {
  smb: { name: 'SMB', desc: t`Windows / macOS sharing` },
  nfs: { name: 'NFS', desc: t`Linux / NAS sharing` },
  webdav: { name: 'WebDAV', desc: t`Nextcloud, Jianguoyun and more` },
  ftp: { name: 'FTP', desc: t`Classic file server`, port: 21 },
  sftp: { name: 'SFTP', desc: t`Encrypted over SSH`, port: 22 },
  s3: { name: 'S3', desc: t`S3-compatible object storage` },
  drive: { name: 'Google Drive', desc: t`Cloud drive` },
  onedrive: { name: 'OneDrive', desc: t`Cloud drive` },
  dropbox: { name: 'Dropbox', desc: t`Cloud drive` },
}

/** Types backed up by direct upload, no mount needed; SMB and NFS must be mounted */
export const uploads = (k: NetKind) => k !== 'smb' && k !== 'nfs'
/** Locations added in backups: used only for backup, not mounted. The mount point is just a placeholder name */
/** Locations used only for backup and not mounted: /mnt/backup1, backup2... (formerly /mnt/backup-<cloud drive name>) */
export const BACKUP_MOUNT = '/mnt/backup'
export const backupOnly = (m: NetMount) => m.status === 'off' && !m.auto && m.mount.startsWith(BACKUP_MOUNT)

type Reply = { mounts: NetMount[] }
export const netMounts = createStore<NetMount[]>([])
export const loadMounts = () =>
  request<Reply>('/api/v1/mounts').then(
    (r) => netMounts.set(r.mounts),
    () => {},
  )

export async function mountAction(action: 'save' | 'save?mount=0' | 'on' | 'off' | 'remove', body: object, done: string, desc?: string) {
  const now = await attempt(request<Reply>(`/api/v1/mounts/${action}`, 'POST', body), done, desc)
  if (now) netMounts.set(now.mounts)
  // On success, capacity is only readable a bit later
  setTimeout(loadMounts, now ? 1500 : 0)
  return now ? now.mounts : null
}

/** A share or folder on the server and the files in it; throws the reason on failure */
export const remoteInside = (m: MountInput) =>
  request<Partial<Inside>>('/api/v1/mounts/dirs', 'POST', m).then((r): Inside => ({ dirs: r.dirs ?? [], files: r.files ?? [], more: r.more ?? 0, hidden: r.hidden ?? [] }))

/** Which account the cloud drive is signed in as; the server remembers it once known */
export const loadAccount = (id: string) => request('/api/v1/mounts/account', 'POST', { id }).then(loadMounts, () => {})

/** YesNAS's SSH public key */
export const publicKey = () => request<{ public: string }>('/api/v1/mounts/pubkey', 'POST', {}).then((r) => r.public)

/** Speed test result: bytes per second, 0 if it could not be measured; ping is in milliseconds */
export type Speed = { write: number; read: number; ping: number; note?: string; at: number }
export const speedTest = (path: string) => request<Speed>('/api/v1/mounts/speed', 'POST', { path })
/** Latest speed test result for each mount point, stored on the server */
export const speedStep = (path: string) => request<{ step: '' | 'ping' | 'write' | 'read' }>(`/api/v1/mounts/speed/step?path=${encodeURIComponent(path)}`)
export const lastSpeeds = () => request<Record<string, Speed>>('/api/v1/mounts/speed')
