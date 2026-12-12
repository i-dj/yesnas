import { setZone } from '../lib/clock'
import { useEffect } from 'react'
import { checkFresh } from '../lib/fresh'
import { createStore, type Store } from '../lib/store'
import { loadAccount } from './auth'
import { backups } from './backups'
import { vms } from './vms'
import type { Container, Deploy, Host, Layout, Range, Sample, SysEvent, Task, Usage, Volume } from './types'

/** Live server status; null means nothing received yet */
export const host = createStore<Host | null>(null)
host.subscribe(() => setZone(host.get()?.zone ?? ''))
export const containers = createStore<Container[] | null>(null)
export const containerUsage = createStore<Usage>({})
export const volumes = createStore<Volume[] | null>(null)
export const disks = createStore<Layout | null>(null)
/** Compose project name → most recent deployment */
export const deploys = createStore<Record<string, Deploy>>({})
export const events = createStore<SysEvent[] | null>(null)
export const tasks = createStore<Task[] | null>(null)
/** Per-drive read/write over the last second (MB/s), for the drive indicator lights */
export const diskIO = createStore<Record<string, number>>({})
export const metrics: Record<Range, Store<Sample[]>> = { live: createStore<Sample[]>([]), hour: createStore<Sample[]>([]), day: createStore<Sample[]>([]) }
/** Whether the connection to the server is down */
export const offline = createStore(false)

const LIVE_POINTS = 60
const RETRY = 3000

/** Topic → how to update on receipt. Each topic pushes the full latest state, so no stitching is needed */
const TOPICS: Record<string, (data: never) => void> = {
  host: host.set,
  containers: containers.set,
  usage: containerUsage.set,
  volumes: volumes.set,
  disks: disks.set,
  deploys: deploys.set,
  events: events.set,
  tasks: tasks.set,
  backups: backups.set,
  vms: vms.set,
  // Live data gains an io entry: per-drive read/write for this second
  metrics: (s: Sample & { io?: Record<string, number> }) => (diskIO.set(s.io ?? {}), metrics.live.set((l) => merge(l, [s]))),
}

/** Append new points, drop duplicates, keep only the latest 60 */
const merge = (old: Sample[], next: Sample[]) => [...old.filter((s) => s.t < next[0].t), ...next].slice(-LIVE_POINTS)

export async function loadMetrics(range: Range) {
  const res = await fetch(`/api/v1/metrics?range=${range}`).catch(() => null)
  if (!res?.ok) return
  const list: Sample[] = await res.json()
  // New points pushed during the request go at the end
  metrics[range].set((cur) => {
    const newer = range === 'live' ? cur.filter((s) => s.t > (list.at(-1)?.t ?? 0)) : []
    return newer.length ? merge(list, newer) : list
  })
}

function connect() {
  let source: EventSource
  let timer = 0
  const open = () => {
    source = new EventSource('/api/v1/stream')
    source.onopen = () => {
      offline.set(false)
      loadMetrics('live')
      void checkFresh()
    }
    source.onerror = () => {
      offline.set(true)
      // The browser reconnects by itself on ordinary disconnects; it gives up when the server returns an error, so take over here
      if (source.readyState === EventSource.CLOSED) {
        timer = window.setTimeout(open, RETRY)
        loadAccount() // Could also be that the login expired
      }
    }
    for (const [topic, apply] of Object.entries(TOPICS)) source.addEventListener(topic, (e) => apply(JSON.parse(e.data) as never))
  }
  open()
  return () => {
    clearTimeout(timer)
    source.close()
  }
}

/** Keep the connection while the page is open; disconnect when in the background, so the server saves effort too */
export function useLive() {
  useEffect(() => {
    let close: (() => void) | undefined
    const sync = () => {
      if (document.hidden) close = void close?.()
      else close ??= connect()
    }
    sync()
    document.addEventListener('visibilitychange', sync)
    return () => {
      document.removeEventListener('visibilitychange', sync)
      close?.()
    }
  }, [])
}

/** CPU temperature: average of the last 5 seconds. Package temperature jumps tens of degrees under load and drops back at once; averaging keeps pages consistent */
export const cpuTemp = (live: Sample[]) => {
  const t = live
    .slice(-5)
    .map((s) => s.temp)
    .filter((v) => v > 0)
  return t.length ? Math.round(t.reduce((a, b) => a + b, 0) / t.length) : 0
}

/** Average of the last 5 seconds, used to pick the color so it doesn't flicker */
export const recent = (live: Sample[], key: 'cpu' | 'mem') => {
  const v = live.slice(-5).map((s) => s[key])
  return v.length ? v.reduce((a, b) => a + b, 0) / v.length : 0
}

/** Value at which the color changes: [orange, red]; CPU and memory are percentages, temperature is in ℃ */
export const HEAT = { cpu: [80, 95], mem: [80, 95], temp: [85, 95] } as const
export const heat = (v: number, [warn, bad]: readonly [number, number]) => (v >= bad ? 'text-red-300' : v >= warn ? 'text-orange-300' : '')
