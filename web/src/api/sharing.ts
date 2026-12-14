import type { Access, Own } from './access'
import { createStore } from '../lib/store'
import type { NetKind } from './mounts'
import { attempt, request } from '../lib/http'
import { t } from '../lib/i18n'

export type Perm = 'rw' | 'ro'
export type Ace = { kind: 'group' | 'user'; id: string; perm: Perm }
export const PERM_NAME: Record<Perm, string> = { rw: t`Read & write`, ro: t`Read-only` }

/** An empty path means the storage pool is not mounted; gone means the folder is missing; known means the size has been calculated */
export type Share = { id: string; name: string; path: string; proto: string[]; hosts: string[]; acl: Ace[]; recycle: boolean; size: number; known: boolean; gone: boolean }
export type Role = 'admin' | 'member'
export const ROLE_NAME: Record<Role, string> = { admin: t`Admin`, member: t`Member` }
/** ready means a share password is already set; member can only access shares, not sign in to the web UI */
export type User = {
  id: number
  name: string
  fullName?: string
  email?: string
  role: Role
  on: boolean
  lastAt: number
  lastFrom: string
  ready: boolean
  two: boolean
  /** How many passkeys */ keys?: number
  /** Own permission settings; unset ones follow the group */ perm?: Own
  /** Admin created on first setup; the username cannot be changed */ fixed?: boolean
  /** System account name, used to sign in over SSH */ account?: string
  /** preset:name, or a link to the uploaded image */
  avatar?: string
  /** Most recent SSH sign-in, in milliseconds */ sshAt?: number
  sshFrom?: string
}
/** Built-in groups everyone and admins are added by allGroups; the server stores only self-created ones */
export type Group = { id: string; name: string; desc: string; members: number[]; builtin?: boolean; perm?: Access }
/** kind is the network storage type; absent for local ones */
export type Volume = { pool: string; path: string; name: string; free: number; kind?: NetKind }

export type Sharing = {
  me: string
  users: User[]
  groups: Group[]
  shares: Share[]
  manual: { name: string; path: string }[]
  volumes: Volume[]
  service: { smb: boolean; nfs: boolean; installed: boolean }
  setup: string
  options: Options
  /** Update command when the component is too old to change service settings */
  update: string
  addr: string
  host: string
  /** The .local name actually used on the LAN, empty if unknown */
  mdns?: string
}
/** File service settings; all false is the default */
export type Options = { hidden: boolean; smb3: boolean; encrypt: boolean; nfs4: boolean; async: boolean }

export const sharing = createStore<Sharing | null>(null)
export const loadSharing = () => request<Sharing>('/api/v1/sharing').then(sharing.set, () => {})

/** Run a change; on success sharing is already up to date, on failure show the reason */
export async function change(method: 'POST' | 'PUT' | 'DELETE', path: string, body: unknown, done: string, desc?: string) {
  const now = await attempt(request<Sharing>(`/api/v1/${path}`, method, body), done, desc)
  if (now) sharing.set(now)
  else void loadSharing()
  return !!now
}

const ADMINS: Group = { id: 'admins', name: t`Admin`, desc: '', members: [], builtin: true }
const EVERYONE: Group = { id: 'everyone', name: t`All users`, desc: '', members: [], builtin: true }
export const BUILTIN = { admins: ADMINS, everyone: EVERYONE }
/** Groups that can be granted access: admins always have it, so they are not listed */
export const grantable = (s: Sharing) => [EVERYONE, ...s.groups]

export const groupMembers = (g: Group, users: User[]) => (g.id === 'everyone' ? users : g.id === 'admins' ? users.filter((u) => u.role === 'admin') : users.filter((u) => g.members.includes(u.id)))
export const groupShares = (id: string, shares: Share[]) => (id === 'admins' ? shares : shares.filter((s) => s.acl.some((a) => a.kind === 'group' && a.id === id)))

/** Permission summary in the table: at most two items, the rest collapsed into "and N more" */
export function aclSummary(acl: Ace[], s: Sharing) {
  if (!acl.length) return t`Admins only`
  const name = (a: Ace) => (a.kind === 'group' ? grantable(s).find((g) => g.id === a.id)?.name : s.users.find((u) => String(u.id) === a.id)?.name) ?? a.id
  const parts = acl.slice(0, 2).map((a) => `${name(a)} ${PERM_NAME[a.perm]}`)
  return acl.length > 2 ? t`${parts.join(t`, `)} and ${acl.length} more` : parts.join(t`, `)
}

/** Files are for people only; more is the number of files not listed */
/** hidden: the folders in dirs that are hidden (dot folders and system folders), listed only with all */
export type Inside = { dirs: string[]; files: string[]; more: number; hidden?: string[] }
/** ext such as .iso or .img,.raw; only list these files */
export const listInside = (path: string, ext = '', all = false) => request<Inside>(`/api/v1/dirs?path=${encodeURIComponent(path)}&ext=${ext}${all ? '&all=1' : ''}`)
export const listDirs = (path: string) => listInside(path).then((r) => r.dirs)
export const makeDir = (path: string) => request<{ path: string }>('/api/v1/dirs', 'POST', { path }).then((r) => r.path)
export const volumeOf = (path: string, vols: Volume[]) => vols.find((v) => path === v.path || path.startsWith(`${v.path}/`))

/** Random password easy to read out and type: omit easily confused 0 O 1 l I */
export function newPassword() {
  const set = 'abcdefghjkmnpqrstuvwxyz23456789'
  const raw = crypto.getRandomValues(new Uint32Array(12))
  return [...raw].map((n, i) => (i && i % 4 === 0 ? '-' : '') + set[n % set.length]).join('')
}

/** An online person; NFS has no accounts, so name is empty and it counts by device */
export type Person = { name: string; ip: string[]; proto: string[] }
/** up is upload to the NAS, down is download from the NAS, per second; Day is the last 24 hours */
export type ShareUsage = { people: Person[]; up: number; down: number; upDay: number; downDay: number }
/** When smb is false, SMB connections can't be queried */
export type Usage = { smb: boolean; shares: Record<string, ShareUsage> }
export const usage = createStore<Usage | null>(null)
export const loadUsage = () => request<Usage>('/api/v1/shares/usage').then(usage.set, () => {})

/** Username rules are the same as system accounts: SSH and shared folders sign in with this name */
export const nameError = (name: string) => (/^[A-Za-z][A-Za-z0-9_-]{1,23}$/.test(name) ? '' : t`Use 2–24 letters, digits, _ or -, starting with a letter. Try another name`)
