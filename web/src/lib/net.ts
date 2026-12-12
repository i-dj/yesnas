import { t } from './i18n'

export const hostnameError = (v: string) =>
  !v ? t`Enter a name` : !/^[a-zA-Z0-9]([a-zA-Z0-9-]{0,61}[a-zA-Z0-9])?$/.test(v) ? t`Use only letters, numbers and hyphens, and don't start or end with a hyphen` : ''
/** own is this service's standard port; below 1024 is also allowed */
export const portError = (v: string, taken: number[] = [], own = 0) => {
  const n = +v
  if (!/^\d+$/.test(v) || n < 1 || n > 65535) return t`Port must be 1–65535`
  if (n < 1024 && n !== own) return t`Use port 1024 or higher`
  return taken.includes(n) ? t`Port is already in use` : ''
}
export const emailError = (v: string) => (/^[^\s@]+@[^\s@]+\.[^\s@]+$/.test(v) ? '' : t`Enter a valid email address`)

const isIp = (s: string) => /^(\d{1,3})(\.\d{1,3}){3}$/.test(s) && s.split('.').every((o) => +o <= 255)
export const ipError = (v: string) => (isIp(v) ? '' : t`Enter a valid IPv4 address`)

const num = (ip: string) => ip.split('.').reduce((n, o) => n * 256 + +o, 0)
const text = (n: number) => [24, 16, 8, 0].map((s) => Math.floor(n / 2 ** s) % 256).join('.')
/** First and last address of a subnet */
const range = (ip: string, prefix: number): [number, number] => {
  const size = 2 ** (32 - prefix)
  const start = Math.floor(num(ip) / size) * size
  return [start, start + size - 1]
}

/** Subnet prefix → mask */
export const maskOf = (prefix: number) => text(2 ** 32 - 2 ** (32 - prefix))

type Addr = { id: string; ip: string; prefix: number; gateway: string }

/** Problems that can be detected locally: subnet, gateway, conflicts with other network ports */
export function ifaceErrors(f: Addr, all: Addr[]) {
  const e = { ip: ipError(f.ip), prefix: f.prefix >= 8 && f.prefix <= 30 ? '' : t`Must be 8–30`, gateway: ipError(f.gateway) }
  if (e.ip || e.prefix) return e
  const [lo, hi] = range(f.ip, f.prefix)
  const within = (ip: string) => isIp(ip) && num(ip) >= lo && num(ip) <= hi
  const other = all.find((o) => o.id !== f.id && within(o.ip))
  if (num(f.ip) === lo) e.ip = t`This is the network address and can't be assigned to a device`
  else if (num(f.ip) === hi) e.ip = t`This is the broadcast address and can't be assigned to a device`
  else if (f.ip === f.gateway) e.ip = t`Can't be the same as the gateway`
  else if (other) e.ip = t`On the same subnet as ${other.id} (${other.ip}), which breaks routing`
  if (!e.gateway && !within(f.gateway)) e.gateway = t`Not in the ${text(lo)}/${f.prefix} subnet`
  return e
}
