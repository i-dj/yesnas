import type { Disk, Pool } from '../../api/types'
import { disk as size } from '../../lib/format'
import { t } from '../../lib/i18n'

/** Level name for a single disk, same as the server; display with t(level) */
export const SINGLE = 'Single drive'

export const LEVELS = [
  { id: SINGLE, min: 1, max: 1, desc: t`No redundancy` },
  { id: 'RAID 0', min: 2, max: 8, desc: t`Fastest, no redundancy` },
  { id: 'RAID 1', min: 2, max: 4, desc: t`Two copies; data stays readable if any drive fails` },
  { id: 'RAID 5', min: 3, max: 8, desc: t`Survives 1 drive failure` },
  { id: 'RAID 6', min: 4, max: 8, desc: t`Survives 2 drive failures` },
]

/** RAID type descriptions. RAID 1 keeps a copy on every disk, so 3 or 4 disks mean 3 or 4 copies */
export function levelDesc(level: string, disks: number) {
  const desc = LEVELS.find((l) => l.id === level)?.desc
  return level === 'RAID 1' && disks > 2 ? desc?.replace(t`Two`, disks === 3 ? t`Three` : t`Four`) : desc
}

/** Best choice for the number of disks selected: the largest capacity that survives a disk failure; RAID 6 from 6 disks */
export const suit = (n: number) => (n <= 1 ? SINGLE : n === 2 ? 'RAID 1' : n < 6 ? 'RAID 5' : 'RAID 6')

/** RAID 0 uses every disk fully; other levels are sized by the smallest disk */
export function poolCap(level: string, sizes: number[]) {
  if (!sizes.length) return 0
  if (level === 'RAID 0') return sizes.reduce((a, b) => a + b, 0)
  const n = level === SINGLE || level === 'RAID 1' ? 1 : sizes.length - (level === 'RAID 5' ? 1 : level === 'RAID 6' ? 2 : 0)
  return Math.min(...sizes) * Math.max(0, n)
}

/** Strip capacity and NVMe from the model, as both are shown nearby; the full model is in the disk details */
export const modelOf = (d: Disk) => d.model.replace(/\s+\d+(\.\d+)?\s?[TG]B$/i, '').replace(/\s+NVMe\b/i, '')

/** Sort disks by slot, NVMe 2 before NVMe 10 */
export const byBay = (a: Disk, b: Disk) => a.bay.localeCompare(b.bay, undefined, { numeric: true })

/** "NVMe 1" becomes "NVMe slot 1" */
export const slotOf = (d: Disk) => (d.kind === 'USB' ? d.bay : d.bay.replace(' ', t` slot `))

/** The largest layout that survives a disk failure; only disks of the same kind are grouped, RAID 6 from 6 disks. A single disk uses Single */
export function recommend(free: Disk[]) {
  const fixed = free.filter((d) => d.kind !== 'USB')
  const disks = [...(fixed.length ? fixed : free)].sort((a, b) => b.size - a.size)
  if (!disks.length) return null
  let best = { level: SINGLE, disks: [disks[0]], cap: 0 }
  for (const kind of new Set(disks.map((d) => d.kind))) {
    const same = disks.filter((d) => d.kind === kind)
    for (let n = 2; n <= Math.min(same.length, 8); n++) {
      const level = n === 2 ? 'RAID 1' : n < 6 ? 'RAID 5' : 'RAID 6'
      // When capacity is equal, use the smaller disks and keep the larger ones free
      const pick = same.filter((d) => d.size >= same[n - 1].size).slice(-n)
      const cap = poolCap(
        level,
        pick.map((d) => d.size),
      )
      if (cap > best.cap || (level === 'RAID 6' && cap === best.cap)) best = { level, disks: pick, cap }
    }
  }
  return { ...best, disks: best.disks.sort(byBay), cap: best.cap || disks[0].size }
}

export const FS_NAME: Record<string, string> = { btrfs: 'Btrfs', ntfs: 'NTFS', exfat: 'exFAT', xfs: 'XFS' }
export const fsName = (p: Pool) => FS_NAME[p.fs] ?? p.fs

export type DiskPick = { pool: Pool; mode: 'expand' | 'spare' | 'replace' } | null

const HOT = { NVMe: 70, SSD: 60, HDD: 50, USB: 60 }
export const isHot = (d: Disk) => d.temp >= HOT[d.kind]

/** Slot speed, e.g. "about 2 GB/s" */
export const rateText = (d: Disk) => (d.rate ? t`~${d.rate >= 10 ? Math.round(d.rate) : +d.rate.toFixed(1)} GB/s` : '')
/** The slot is much slower than the disk supports: it would slow down the whole pool */
export const slowSlot = (d: Disk) => !!d.full

export const diskTone = (d: Disk) => (d.smart?.testing != null ? 'accent' : d.smart?.failed ? 'bad' : d.smart?.warn || isHot(d) ? 'warn' : 'ok')

/** At 90% used, space counts as low and the bar turns orange */
export const isFull = (used: number, all: number) => all > 0 && used / all >= 0.9
export const barTone = (used: number, all: number) => (isFull(used, all) ? 'bg-warn' : 'bg-[#338ced]')

export type Seg = { label: string; n: number; cls: string }

const ACTION = { resync: t`Syncing`, recover: t`Rebuilding`, reshape: t`Expanding`, check: t`Scrubbing`, repair: t`Repairing` }

/** Display data for one pool, shared by the card and the details drawer */
export function poolInfo(p: Pool, ds: Disk[], doing?: string) {
  const weak = ds.filter((d) => d.smart?.warn).length
  const pct = p.used + p.free ? (p.used / (p.used + p.free)) * 100 : 0
  const at = (n: number) => ` ${Math.floor(n)}%`
  const health: { tone: 'ok' | 'bad' | 'warn' | 'accent' | 'mute'; text: string } = doing
    ? { tone: 'accent', text: doing }
    : p.degraded
      ? p.action === 'recover'
        ? { tone: 'warn', text: t`Rebuilding${at(p.pct)}` }
        : { tone: 'bad', text: t`Degraded. Replace the drive soon` }
      : p.action
        ? { tone: 'accent', text: ACTION[p.action] + at(p.pct) }
        : p.info?.scrubbing
          ? { tone: 'accent', text: t`Scrubbing${at(p.info.pct)}` }
          : !p.mount
            ? { tone: 'mute', text: t`Not mounted` }
            : isFull(p.used, p.used + p.free)
              ? { tone: 'warn', text: t`Low on space` }
              : weak
                ? { tone: 'warn', text: t`${weak} drives need attention` }
                : { tone: 'ok', text: t`Healthy` }
  const same = ds.length > 0 && ds.every((d) => size(d.size) === size(ds[0].size))
  const segs: Seg[] = p.mount ? [{ label: p.system ? t`System and data` : t`Data`, n: p.used, cls: barTone(p.used, p.used + p.free) }] : []
  return { health, weak, pct, segs, sizes: same ? `${ds.length} × ${size(ds[0].size)}` : t`${ds.length} drives` }
}

export const TONE_TEXT = { bad: 'text-red-300', warn: 'text-orange-300', accent: 'text-accent', ok: 'text-sub', mute: 'text-mute' }
