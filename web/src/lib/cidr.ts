/* IPv4 subnet calculation */

const toNum = (ip: string) => ip.split('.').reduce((a, o) => a * 256 + +o, 0)
const toIp = (n: number) => [24, 16, 8, 0].map((s) => Math.floor(n / 2 ** s) % 256).join('.')

export const isIp = (s: string) => /^\d{1,3}(\.\d{1,3}){3}$/.test(s) && s.split('.').every((o) => +o <= 255)
export const isCidr = (s: string) => {
  const [ip, bits] = s.split('/')
  return !!bits && isIp(ip) && /^\d+$/.test(bits) && +bits >= 8 && +bits <= 30
}
/** [start, end] (numeric) */
const range = (cidr: string): [number, number] => {
  const [ip, bits] = cidr.split('/')
  const size = 2 ** (32 - +bits)
  const start = Math.floor(toNum(ip) / size) * size
  return [start, start + size - 1]
}
export const inCidr = (ip: string, cidr: string) => {
  const [a, b] = range(cidr)
  return toNum(ip) >= a && toNum(ip) <= b
}
export const overlaps = (x: string, y: string) => range(x)[0] <= range(y)[1] && range(y)[0] <= range(x)[1]
export const within = (x: string, y: string) => range(x)[0] >= range(y)[0] && range(x)[1] <= range(y)[1]
export const ipAt = (cidr: string, offset: number) => toIp(range(cidr)[0] + offset)
export const sizeOf = (cidr: string) => 2 ** (32 - +cidr.split('/')[1])

/** The first unused address in a range */
export function freeIp(cidr: string, used: Set<string>) {
  for (let i = 0; i < sizeOf(cidr); i++) if (!used.has(ipAt(cidr, i))) return ipAt(cidr, i)
  return ''
}
