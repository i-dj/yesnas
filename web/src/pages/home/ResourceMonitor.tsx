import { useMemo, useState } from 'react'
import { cpuTemp, heat, HEAT, host, loadMetrics, metrics, recent } from '../../api/live'
import type { Range, Sample } from '../../api/types'
import { AreaChart, type Series } from '../../components/Chart'
import { Segmented } from '../../components/form'
import { SectionHead } from '../../components/ui'
import { C1, C2 } from '../../lib/colors'
import { usePhone } from '../../lib/device'
import { usePoll } from '../../lib/hooks'
import { useStore } from '../../lib/store'
import { cn } from '../../lib/cn'
import { UNIT } from './styles'
import { t } from '../../lib/i18n'

type Panel = { label: string; unit: string; max?: number; format: (v: number) => string; series: Series<Sample>[]; note?: (now: Sample, live: Sample[]) => string }

const PURPLE = '#a78bfa'
const TEAL = '#14b8a6'

const int = (v: number) => String(Math.round(v))
/** Keep one decimal for small traffic, otherwise it is always 0 */
const rate = (v: number) => (v < 10 ? v.toFixed(1) : int(v))
/** Kept outside the component so the reference is stable and the chart can skip redrawing */
const PANELS: Panel[] = [
  { label: 'CPU', unit: '%', max: 100, format: int, series: [{ key: 'cpu', label: 'CPU', color: C1 }], note: (m, live) => (cpuTemp(live) || m.temp ? `${cpuTemp(live) || m.temp}°C` : '') },
  { label: t`Memory`, unit: 'GB', format: (v) => v.toFixed(1), series: [{ key: 'mem', label: t`Used`, color: PURPLE }] },
  { label: 'GPU', unit: '%', max: 100, format: int, series: [{ key: 'gpu', label: 'GPU', color: TEAL }] },
  {
    label: t`Network`,
    unit: 'Mbps',
    format: rate,
    series: [
      { key: 'down', label: t`Down`, color: C1 },
      { key: 'up', label: t`Up`, color: C2 },
    ],
  },
  {
    label: t`Disk I/O`,
    unit: 'MB/s',
    format: rate,
    series: [
      { key: 'read', label: t`Read`, color: C1 },
      { key: 'write', label: t`Write`, color: C2 },
    ],
  },
]

/** step: seconds between adjacent points */
const RANGES: Record<Range, { name: string; meta: string; step: number }> = {
  live: { name: t`Live`, meta: t`Past 60 seconds · Updates every second`, step: 1 },
  hour: { name: t`1 hour`, meta: t`Past hour · One point per minute`, step: 60 },
  day: { name: t`24 hours`, meta: t`Past 24 hours · One point every 10 minutes`, step: 600 },
}

export function ResourceMonitor() {
  const phone = usePhone() // no room beside the pointer, so the values go above the curve
  const [range, setRange] = useState<Range>('live')
  const live = useStore(metrics.live)
  const data = useStore(metrics[range])
  const memTotal = useStore(host)?.memTotal
  // The live curve is pushed by the server; other ranges are fetched once a minute
  usePoll(() => loadMetrics(range), range === 'live' ? 0 : 60_000, range)
  // The big number is always the current value; the chart shows the trend for the selected range
  const m = live.at(-1)
  const show = (p: Panel, key: Series<Sample>['key']) => (m ? p.format(key === 'gpu' ? recent(live, key) : (m[key] ?? 0)) : '—')
  // Orange when heavily used, red when nearly full: judged by the average of the last 5 seconds
  const tone = (p: Panel) => {
    if (p.label === 'CPU') return heat(recent(live, 'cpu'), HEAT.cpu)
    if (p.label === 'GPU') return heat(recent(live, 'gpu'), HEAT.gpu)
    return p.label === t`Memory` && memTotal ? heat((recent(live, 'mem') / memTotal) * 100, HEAT.mem) : ''
  }
  const tempTone = heat(cpuTemp(live), HEAT.temp)
  // Only where the graphics processor can tell how busy it is; minutes recorded without it are left out of its curve
  const gpu = m?.gpu !== undefined
  const gpuData = useMemo(() => data.filter((d) => d.gpu !== undefined), [data])
  const panels = gpu ? PANELS : PANELS.filter((p) => p.label !== 'GPU')
  return (
    <section aria-label={t`Resources`} className="relative z-10 @container mt-8">
      <SectionHead title={t`Resources`} meta={<span className="hidden sm:inline">{RANGES[range].meta}</span>}>
        <Segmented size="sm" label={t`Time range`} value={range} onChange={setRange} options={(Object.keys(RANGES) as Range[]).map((id) => ({ id, name: RANGES[id].name }))} />
      </SectionHead>
      {/* Not clipped: the values shown on hover are taller than the curve and reach below the card */}
      <div className="card @container">
        <div
          className={cn(
            'grid grid-cols-2',
            // all in one row from 820px; narrower, two per row with the last one full width
            gpu ? '@max-[820px]:[&>*:last-child]:col-span-2 @min-[820px]:grid-cols-5' : '@min-[820px]:grid-cols-4',
          )}
        >
          {panels.map((p) => {
            const single = p.series.length === 1
            // Top right: temperature, total memory, or the unit of the two-curve panels
            const aside = p.label === t`Memory` ? (memTotal ? t`${memTotal.toFixed(1)} GB total` : '') : single ? (m && p.note ? p.note(m, live) : '') : p.unit
            return (
              <div key={p.label} className="min-w-0 border-edge px-4 py-3.5 @max-[820px]:nth-[2n]:border-l @max-[820px]:nth-[n+3]:border-t @min-[820px]:not-first:border-l @min-[1100px]:px-5">
                <div className="flex items-baseline justify-between gap-2 text-xs">
                  <span className="text-sub">{p.label}</span>
                  <span className={cn('font-mono text-mute', p.label === 'CPU' && tempTone)}>{aside}</span>
                </div>
                {single ? (
                  <div className={cn('mt-2 flex h-9 items-baseline font-mono text-[28px] leading-9 font-light tracking-tight tabular-nums transition-colors', tone(p))}>
                    {show(p, p.series[0].key)}
                    <span className={UNIT}>{p.unit}</span>
                  </div>
                ) : (
                  <div className="mt-2 flex h-9 items-center gap-x-3 whitespace-nowrap @min-[820px]:gap-x-2 @min-[1100px]:gap-x-4">
                    {p.series.map((s, i) => (
                      <span key={s.key} className="flex items-baseline gap-1.5">
                        <span className="text-xs" style={{ color: s.color }}>
                          {p.label === t`Network` ? (i === 0 ? '↓' : '↑') : s.label}
                        </span>
                        <span className="font-mono text-[17px] font-light tabular-nums">{show(p, s.key)}</span>
                      </span>
                    ))}
                  </div>
                )}
                <div className="mt-2">
                  {(p.label === 'GPU' ? gpuData : data).length > 1 ? (
                    <AreaChart bare height={44} data={p.label === 'GPU' ? gpuData : data} series={p.series} max={p.label === t`Memory` ? memTotal : p.max} format={p.format} unit={p.unit} label={p.label} step={RANGES[range].step} tipAbove={phone} />
                  ) : (
                    <p className="flex h-11 items-center text-xs text-mute">{t`Collecting data…`}</p>
                  )}
                </div>
              </div>
            )
          })}
        </div>
      </div>
    </section>
  )
}
