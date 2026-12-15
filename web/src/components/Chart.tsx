import { memo, useId, useState, type KeyboardEvent, type PointerEvent } from 'react'
import { cn } from '../lib/cn'
import { hm } from '../lib/format'
import { t } from '../lib/i18n'

export type Series<T> = { key: keyof T & string; label: string; color: string }

/** Round up to 1 / 2 / 2.5 / 5 × 10ⁿ so ticks are easy to read */
function niceMax(v: number) {
  if (v <= 0) return 1
  const p = 10 ** Math.floor(Math.log10(v))
  return ([1, 2, 2.5, 5, 10].find((m) => m * p >= v) ?? 10) * p
}

/** How long ago: seconds → minutes → hours */
const ago = (s: number) => (s <= 0 ? t`Now` : s <= 60 ? t`${s} sec ago` : s < 3600 ? t`${Math.round(s / 60)} min ago` : t`${Math.round(s / 3600)} hr ago`)
/** A duration: seconds → minutes → hours */
const span = (s: number) => (s <= 60 ? t`${s} seconds` : s < 3600 ? t`${Math.round(s / 60)} minutes` : t`${Math.round(s / 3600)} hours`)

/**
 * Live area chart: single y axis, muted grid, 2px line, hover crosshair + tooltip.
 * Uses a percentage-coordinate SVG (preserveAspectRatio="none" + non-scaling-stroke) to fill the container;
 * dots, ticks and tooltip are HTML overlays so they aren't stretched.
 */
function Chart<T extends { t: number }>({
  data,
  series,
  max,
  format,
  unit,
  height = 92,
  label,
  step = 1,
  bare,
  tipAbove,
}: {
  data: T[]
  series: Series<T>[]
  /** Fixed upper limit (e.g. CPU 100%); if omitted, rounded automatically from the data */
  max?: number
  format: (v: number) => string
  unit: string
  height?: number
  label: string
  /** Seconds between adjacent points; at 1 minute or more the tooltip shows the time of day */
  step?: number
  /** Draw only the curve, with no ticks, grid or time axis; hovering still shows values */
  bare?: boolean
  /** Put the values above the chart, for one near the bottom of a panel that would otherwise start to scroll */
  tipAbove?: boolean
}) {
  const gid = useId()
  const [hover, setHover] = useState<number | null>(null)
  const n = data.length
  const val = (d: T, k: keyof T) => d[k] as unknown as number
  const top = max ?? niceMax(Math.max(...data.flatMap((d) => series.map((s) => val(d, s.key)))) * 1.1)
  const x = (i: number) => (n > 1 ? (i / (n - 1)) * 100 : 0)
  const y = (v: number) => 100 - (Math.min(v, top) / top) * 100
  const line = (k: keyof T) => data.map((d, i) => `${i ? 'L' : 'M'}${x(i).toFixed(2)},${y(val(d, k)).toFixed(2)}`).join('')
  const last = data[n - 1]
  const at = hover != null ? data[hover] : null

  const onMove = (e: PointerEvent<HTMLDivElement>) => {
    const r = e.currentTarget.getBoundingClientRect()
    setHover(Math.max(0, Math.min(n - 1, Math.round(((e.clientX - r.left) / r.width) * (n - 1)))))
  }
  const onKey = (e: KeyboardEvent) => {
    if (e.key !== 'ArrowLeft' && e.key !== 'ArrowRight') return
    e.preventDefault()
    setHover((h) => Math.max(0, Math.min(n - 1, (h ?? n - 1) + (e.key === 'ArrowLeft' ? -1 : 1))))
  }

  return (
    <div>
      {/* Leave a tick column on the left so tick labels don't overlap the curve */}
      <div className={cn('relative', !bare && 'pl-8')} style={{ height }}>
        {!bare &&
          [top, top / 2, 0].map((v, i) => (
            <span key={i} className="pointer-events-none absolute left-0 w-6 -translate-y-1/2 text-right font-mono text-[10px] leading-none text-mute" style={{ top: `${i * 50}%` }}>
              {format(v)}
            </span>
          ))}
        <div
          role="img"
          tabIndex={0}
          aria-label={t`${label}, last ${span(n * step)}, now ${series.map((s) => `${s.label} ${format(val(last, s.key))} ${unit}`).join(t`, @clause`)}. Use the left and right arrow keys to see earlier values`}
          className="relative h-full rounded-sm outline-offset-4"
          onPointerMove={onMove}
          onPointerLeave={() => setHover(null)}
          onFocus={() => setHover(n - 1)}
          onBlur={() => setHover(null)}
          onKeyDown={onKey}
        >
          <svg viewBox="0 0 100 100" preserveAspectRatio="none" className="absolute inset-0 size-full overflow-visible" aria-hidden="true">
            <defs>
              {series.map((s) => (
                <linearGradient key={s.key} id={`${gid}-${s.key}`} x1="0" x2="0" y1="0" y2="1">
                  <stop offset="0" stopColor={s.color} stopOpacity={series.length > 1 ? 0.14 : 0.22} />
                  <stop offset="1" stopColor={s.color} stopOpacity="0" />
                </linearGradient>
              ))}
            </defs>
            {!bare &&
              [0, 50, 100].map((g) => (
                <line key={g} x1="0" x2="100" y1={g} y2={g} stroke="var(--color-edge)" strokeWidth="1" vectorEffect="non-scaling-stroke" strokeDasharray={g === 100 ? undefined : '2 3'} />
              ))}
            {series.map((s) => (
              <path key={`a-${s.key}`} d={`${line(s.key)}L100,100L0,100Z`} fill={`url(#${gid}-${s.key})`} />
            ))}
            {series.map((s) => (
              <path key={s.key} d={line(s.key)} fill="none" stroke={s.color} strokeWidth={bare ? 1.5 : 2} strokeLinejoin="round" strokeLinecap="round" vectorEffect="non-scaling-stroke" />
            ))}
          </svg>

          {at && hover != null && (
            <>
              <div className="pointer-events-none absolute inset-y-0 w-px bg-dash" style={{ left: `${x(hover)}%` }} />
              {series.map((s) => (
                <span
                  key={s.key}
                  className="pointer-events-none absolute size-2 -translate-x-1/2 -translate-y-1/2 rounded-full ring-2 ring-card"
                  style={{ left: `${x(hover)}%`, top: `${y(val(at, s.key))}%`, background: s.color }}
                />
              ))}
              <div
                className={cn(
                  'pointer-events-none absolute z-10 min-w-[120px] whitespace-nowrap rounded-md border border-edge bg-overlay/85 px-2.5 py-2 text-xs shadow-lg shadow-black/40 backdrop-blur-xl backdrop-saturate-150',
                  !tipAbove && x(hover) > 55 ? '-translate-x-full' : '',
                  tipAbove ? 'bottom-full mb-1' : 'top-0',
                )}
                // above the chart it slides from the left edge to the right one with the pointer, so it never sticks out of either
                style={tipAbove ? { left: `${x(hover)}%`, translate: `-${x(hover)}% 0` } : { left: `calc(${x(hover)}% ${x(hover) > 55 ? '- 8px' : '+ 8px'})` }}
              >
                <div className="mb-1 text-[11px] text-mute">{step < 60 ? ago((n - 1 - hover) * step) : t`${hm(at.t)} · ${step >= 600 ? t`10-minute` : t`1-minute`} average`}</div>
                {series.map((s) => (
                  <div key={s.key} className="flex items-center gap-2 leading-5">
                    <span className="h-0.5 w-2.5 rounded-full" style={{ background: s.color }} />
                    <span className="font-mono text-ink tabular-nums">
                      {format(val(at, s.key))}
                      <span className="ml-1 font-sans text-sub">{unit}</span>
                    </span>
                    {series.length > 1 && <span className="ml-auto pl-3 text-sub">{s.label}</span>}
                  </div>
                ))}
              </div>
            </>
          )}
        </div>
      </div>
      {!bare && (
        <div className="mt-1.5 flex justify-between pl-8 text-[10px] text-mute">
          <span>{ago(n * step)}</span>
          <span>{t`Now`}</span>
        </div>
      )}
    </div>
  )
}

/** Don't redraw if the data hasn't changed (the "1 hour" and "24 hours" views needn't recompute every second); pass stable references for series and format */
export const AreaChart = memo(Chart) as typeof Chart
