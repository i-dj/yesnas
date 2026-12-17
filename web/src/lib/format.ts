import { daysOff, local } from './clock'
import { isEn, t } from './i18n'

const pad = (n: number) => String(n).padStart(2, '0')

/** HH:mm */
export const hm = (t: number) => {
  const d = local(t)
  return `${pad(d.getUTCHours())}:${pad(d.getUTCMinutes())}`
}

/** HH:mm:ss */
export const hms = (t: number) => `${hm(t)}:${pad(local(t).getUTCSeconds())}`

/** Short date: Dec 7 */
export const md = (at: number) => t`${local(at).getUTCMonth() + 1}/${local(at).getUTCDate()}`

/** MM-DD HH:mm (English: Dec 7, 13:30) */
export const mdhm = (t: number) => {
  const d = local(t)
  return isEn ? `${md(t)}, ${hm(t)}` : `${pad(d.getUTCMonth() + 1)}-${pad(d.getUTCDate())} ${hm(t)}`
}

/** YYYY-MM-DD HH:mm */
export const ymd = (t: number) => {
  const d = local(t)
  return `${d.getUTCFullYear()}-${pad(d.getUTCMonth() + 1)}-${pad(d.getUTCDate())}`
}

export const ymdhm = (t: number) => {
  const d = local(t)
  return `${d.getUTCFullYear()}-${pad(d.getUTCMonth() + 1)}-${pad(d.getUTCDate())} ${hm(t)}`
}

/** Relative time: just now / 5 minutes ago / today 14:20 / yesterday / MM-DD */
export function ago(at: number) {
  const s = (Date.now() - at) / 1000
  if (s < 60) return t`Just now`
  if (s < 3600) return t`${Math.floor(s / 60)} min ago`
  const n = daysOff(at)
  return n === 0 ? t`Today ${hm(at)}` : n === -1 ? t`Yesterday ${hm(at)}` : mdhm(at)
}

const UNITS = ['KB', 'MB', 'GB', 'TB']
function scale(n: number, k: number, text: (n: number, i: number) => string | number) {
  if (n < k) return `${n} B`
  let i = -1
  do {
    n /= k
    i++
  } while (n >= k && i < UNITS.length - 1)
  return `${text(n, i)} ${UNITS[i]}`
}

/** File sizes and network speed, written like macOS: base 1000, 12 KB / 17.8 MB / 4.15 GB */
export const bytes = (n: number) => scale(n, 1000, (x, i) => +x.toFixed(Math.min(i, 2)))

/** Live network speed: under 1 KB counts as none; fixed digits so it doesn't jitter */
export const rate = (n: number) => (n < 1000 ? '0' : `${scale(n, 1000, (x, i) => x.toFixed(i && x < 100 ? 1 : 0))}/s`)

/** Memory size: base 1024 */
export const mem = (n: number) => scale(n, 1024, (x) => (x >= 100 ? Math.round(x) : x.toFixed(1)))

/** Cloud drive sites use base 1024, drive makers use 1000 */
const step = (kind?: string) => (kind === 'drive' || kind === 'onedrive' || kind === 'dropbox' ? 1024 : 1000)

/** Capacity without extra zeros: 30 GB / 512 GB / 4 TB. kind is the network storage type; cloud drives are written as on their site */
export function disk(n: number, kind?: string) {
  const k = step(kind)
  const g = n / k ** 3
  return g >= k ? `${+(g / k).toFixed(2)} TB` : `${g >= 100 ? Math.round(g) : +g.toFixed(2)} GB`
}

/** Used space, always two decimals: 4.17 GB / 360.41 GB */
export const diskUsed = (n: number, kind?: string) => (n >= step(kind) ** 4 || !n ? disk(n, kind) : `${(n / step(kind) ** 3).toFixed(2)} GB`)

export const MIN = 60_000
export const HOUR = 3_600_000
export const DAY = 86_400_000

/** Duration, written the same everywhere: 42s / 12m / 7h 28m / 2d 4h */
export function dur(ms: number) {
  if (ms < MIN) return `${Math.max(1, Math.floor(ms / 1000))}s`
  const m = Math.floor(ms / MIN)
  const h = Math.floor(m / 60)
  const two = (a: number, x: string, b: number, y: string) => (b ? `${a}${x} ${b}${y}` : `${a}${x}`)
  return h >= 24 ? two(Math.floor(h / 24), 'd', h % 24, 'h') : h ? two(h, 'h', m % 60, 'm') : `${m}m`
}

const WEEK = [t`Sun`, t`Mon`, t`Tue`, t`Wed`, t`Thu`, t`Fri`, t`Sat`]
const NEXT_WEEK = [t`Next Sun`, t`Next Mon`, t`Next Tue`, t`Next Wed`, t`Next Thu`, t`Next Fri`, t`Next Sat`]

/** Future time: today 23:00 / tomorrow 03:00 / Sun 02:00 (within a week) */
export function soon(at: number) {
  const n = daysOff(at)
  const day = local(at).getUTCDay()
  return `${n === 0 ? t`Today` : n === 1 ? t`Tomorrow` : n < 7 ? WEEK[day] : NEXT_WEEK[day]} ${hm(at)}`
}
