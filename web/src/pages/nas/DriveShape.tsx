import type { Disk } from '../../api/types'
import { diskIO } from '../../api/live'
import { cn } from '../../lib/cn'
import { useSelect } from '../../lib/store'

/** Indicator blink: blinks when read/write MB/s is above 0, faster the busier */
const blinkStyle = (io: number, delay = 0) => (io > 0 ? { animation: `disk-blink ${io > 50 ? 0.18 : io > 5 ? 0.32 : 0.6}s steps(4) ${delay}s infinite` } : undefined)

/** Storage pool icon: two drives stacked; when any drive is reading or writing, both lights blink together */
export function PoolsIcon({ size, stroke }: { size: number; stroke: number }) {
  const io = useSelect(diskIO, (m) => Object.values(m).reduce((a, b) => a + b, 0))
  return (
    <svg viewBox="0 0 24 24" width={size} height={size} fill="none" stroke="currentColor" strokeWidth={stroke} strokeLinecap="round" strokeLinejoin="round" aria-hidden>
      <path d="M4 4h16v6H4zM4 14h16v6H4z" />
      <circle cx="8" cy="7" r="1.15" stroke="none" className="fill-ok" style={blinkStyle(io)} />
      <circle cx="8" cy="17" r="1.15" stroke="none" className="fill-ok" style={blinkStyle(io, 0.15)} />
    </svg>
  )
}

/** Drive icon (simple line art, uniformly 24×24): 3.5-inch HDD = vertical body + platter; M.2 SSD = horizontal board + two chips + gold fingers; USB = body with its plug on top. The small dot is the status light */
export function DriveShape({
  kind,
  tone,
  id,
  className,
}: {
  kind: Disk['kind']
  tone?: 'ok' | 'warn' | 'bad' | 'accent'
  /** Kernel name of the drive: the light blinks when this drive reads or writes, faster the busier */ id?: string
  className?: string
}) {
  // Watch only this drive: per-second read/write updates will not redraw every drive icon
  const io = useSelect(diskIO, (m) => (id && m[id]) || 0)
  const LED = { ok: 'fill-ok', warn: 'fill-warn', bad: 'fill-bad', accent: 'fill-accent animate-pulse' }
  const blink = tone !== 'accent' ? blinkStyle(io) : undefined
  return (
    <svg viewBox="0 0 24 24" fill="none" stroke="currentColor" strokeWidth="1.5" strokeLinecap="round" strokeLinejoin="round" className={cn('size-6 shrink-0', className)} aria-hidden>
      {kind === 'NVMe' ? (
        <>
          <path d="M2 6h16v4h1.5V6H22v12h-2.5v-4H18v4H2z" />
          <rect x="7" y="9" width="4.5" height="6" rx=".8" fill="currentColor" stroke="none" opacity=".6" />
          <rect x="13" y="9" width="3.5" height="6" rx=".8" fill="currentColor" stroke="none" opacity=".6" />
          {tone && <circle cx="4.5" cy="12" r="1.3" stroke="none" className={LED[tone]} style={blink} />}
        </>
      ) : kind === 'USB' ? (
        <>
          <path d="M8.5 8V2.5h7V8" />
          <path d="M10.5 4.75h.01M13.5 4.75h.01" strokeWidth="2" />
          <rect x="6" y="8" width="12" height="14" rx="2.5" />
          {tone && <circle cx="12" cy="17.5" r="1.25" stroke="none" className={LED[tone]} style={blink} />}
        </>
      ) : (
        <>
          <rect x="4.5" y="2" width="15" height="20" rx="2.5" />
          <circle cx="12" cy="9.5" r="4.25" />
          <circle cx="12" cy="9.5" r=".9" fill="currentColor" stroke="none" />
          <path d="M11.5 18h4.5" />
          {tone && <circle cx="8" cy="18" r="1.25" stroke="none" className={LED[tone]} style={blink} />}
        </>
      )}
    </svg>
  )
}
