import type { Access } from './access'
import { applyPrefs, t, type Prefs } from '../lib/i18n'
import { createStore } from '../lib/store'

/** An empty name means not signed in; setup means there is no admin yet and one must be created first */
export type Account = {
  name: string
  setup: boolean
  /** The fixed username used when creating the admin (from config.ini on the USB stick system) */ admin_name?: string
  /** USB stick system: changes are only in memory, no storage pool found, or saved and waiting for reboot */ storage?: 'temporary' | 'unavailable' | 'pending'
  /** When signed out: password recovery by email is available */ recover?: boolean
  /** Empty for none; preset:name is a cartoon avatar; data: is an uploaded image */ avatar?: string
  /** Theme and language; empty follows the system */ ui?: UI
  /** Home page shortcuts, the same on every device; missing means never saved */ fav?: string[]
  /** Open the USB stick system setup wizard */ wizard?: boolean
  /** ID used by go.yesnas.com; after sign-in also the URL that lets the browser remember this device */ my?: { tag: string; link?: string }
  admin?: boolean
  /** Features actually available, including those from the user's groups */ perm?: Access
}

/** An empty theme means dark (default); an empty language follows the system */
type UI = { theme: '' | 'light' | 'dark' | 'system'; lang: '' | 'zh' | 'en' }
const toPrefs = (u: UI): Prefs => ({ theme: u.theme || 'dark', lang: u.lang || 'system' })

/** null means the server has not been asked yet */
export const account = createStore<Account | null>(null)

const PATH = '/api/v1/auth'

/** Address to return to after sign-in, when arriving from another app for single sign-on or opening WebDAV in the browser */
export const oidcNext = (() => {
  const v = new URLSearchParams(location.search).get('oidc') ?? ''
  return v.startsWith('/oidc/authorize?') || v === '/dav' || v.startsWith('/dav/') ? v : ''
})()
const RETRY = 3000

/** Ask the server who is currently signed in; if unreachable, ask again shortly */
export async function loadAccount() {
  const res = await fetch(PATH).catch(() => null)
  if (res?.ok) {
    const a = (await res.json()) as Account
    // If the theme or language was changed on another device, switch to the server's
    if (a.ui) applyPrefs(toPrefs(a.ui))
    account.set(a)
  } else if (!account.get()) setTimeout(loadAccount, RETRY)
}

/** Change own theme or language; returns empty on success, the reason on failure */
export async function saveUI(p: Prefs) {
  const ui: UI = { theme: p.theme === 'dark' ? '' : p.theme, lang: p.lang === 'system' ? '' : p.lang }
  const r = await post<UI>('ui', ui)
  if (typeof r === 'string') return r
  account.set((a) => (a ? { ...a, ui } : a))
  applyPrefs(p)
  return ''
}

/** Returns the content on success, the reason on failure */
export async function post<T>(action: string, body: unknown): Promise<T | string> {
  const res = await fetch(`${PATH}/${action}`, { method: 'POST', body: JSON.stringify(body) }).catch(() => null)
  const out = await res?.json().catch(() => null)
  return res?.ok && out ? (out as T) : (out?.error ?? t`Can't connect to the server`)
}

/** Sign in or create the admin. code means a verification code is also needed, member means a member who can only access shared folders, anything else is the failure reason */
export async function submit(action: 'login' | 'setup', form: { name: string; password: string; remember: boolean; code?: string }): Promise<{ next?: 'code' | 'member'; error?: string }> {
  const r = await post<Account & { code?: boolean; member?: boolean }>(action, { ...form, oidc: !!oidcNext })
  if (typeof r === 'string') return { error: r }
  if (r.code || r.member) return { next: r.code ? 'code' : 'member' }
  await finishSignIn(r)
  return {}
}

/** After signing in, by password or passkey */
export async function finishSignIn(r: Account) {
  // Return to the previous app or WebDAV; members who can only use shared folders cannot use the web UI, but are sent back too
  if (oidcNext) return location.replace(oidcNext)
  // The sign-in response contains only the name; ask again to get permissions so the menu can show by permission immediately
  const res = await fetch(PATH).catch(() => null)
  account.set(res?.ok ? await res.json() : r)
}

/** Returns empty on success, the reason on failure */
export async function changePassword(name: string, password: string, next: string) {
  const r = await post('password', { name, password, next })
  return typeof r === 'string' ? r : ''
}

export async function signOut() {
  const res = await fetch(`${PATH}/logout`, { method: 'POST' }).catch(() => null)
  if (res?.ok) account.set(await res.json())
  return !!res?.ok
}
