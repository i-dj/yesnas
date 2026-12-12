import { createStore } from './store'

/*
 * Times on the web page all use the server's time zone, so they look the same on any device.
 * clock is the server's wall-clock time treated as UTC milliseconds, for easy arithmetic; get year/month/day/hour/minute with the getUTC family on local(t).
 */
const DAY = 86_400_000
const KEY = 'nas.zone'

/** The server's time zone; use the last one until connected */
export const zone = createStore(localStorage.getItem(KEY) || Intl.DateTimeFormat().resolvedOptions().timeZone)

let format: Intl.DateTimeFormat
let known = new Map<number, number>()
function prepare() {
  const make = (timeZone: string) => new Intl.DateTimeFormat('en-US', { timeZone, hourCycle: 'h23', year: 'numeric', month: 'numeric', day: 'numeric', hour: 'numeric', minute: 'numeric' })
  try {
    format = make(zone.get())
  } catch {
    format = make('UTC') // a time zone the browser doesn't recognize
  }
  known = new Map()
}
prepare()

export function setZone(z: string) {
  if (!z || z === zone.get()) return
  localStorage.setItem(KEY, z)
  zone.set(z)
}
zone.subscribe(prepare)

/** Offset from UTC; the offset only changes on quarter hours, so it is cached instead of recomputed each time */
function offset(t: number) {
  const at = Math.floor(t / 900_000) * 900_000
  if (!(Math.abs(at) < 8e15)) return 0
  let o = known.get(at)
  if (o === undefined) {
    const p = Object.fromEntries(format.formatToParts(at).map((x) => [x.type, +x.value]))
    o = Date.UTC(p.year, p.month - 1, p.day, p.hour, p.minute) - at
    known.set(at, o)
  }
  return o
}

export const clock = (t: number) => t + offset(t)
export const local = (t = Date.now()) => new Date(clock(t))
/** Wall-clock time back to real time; computed again because the offset differs before and after DST */
export const real = (c: number) => c - offset(c - offset(c))
/** Midnight of the wall-clock day */
export const dayOf = (c: number) => Math.floor(c / DAY) * DAY
/** Midnight today */
export const dayStart = (t = Date.now()) => real(dayOf(clock(t)))
export const addDays = (t: number, n: number) => real(clock(t) + n * DAY)
/** Days from today: 0 today, 1 tomorrow, -1 yesterday */
export const daysOff = (t: number) => (dayOf(clock(t)) - dayOf(clock(Date.now()))) / DAY
