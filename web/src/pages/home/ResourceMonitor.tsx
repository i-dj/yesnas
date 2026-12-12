import { useState } from 'react'
import { cpuTemp, heat, HEAT, host, loadMetrics, metrics, recent } from '../../api/live'
import type { Range, Sample } from '../../api/types'
import { AreaChart, type Series } from '../../components/Chart'
import { Segmented } from '../../components/form'
import { SectionHead } from '../../components/ui'
import { C1, C2 } from '../../lib/colors'
import { usePoll } from '../../lib/hooks'
import { useStore } from '../../lib/store'
import { cn } from '../../lib/cn'
import { UNIT } from './styles'
import { t } from '../../lib/i18n'

type Panel = { label: string; unit: string; max?: number; format: (v: number) => string; series: Series<Sample>[]; note?: (now: Sample, live: Sample[]) => string }

const int = (v: number) => String(Math.round(v))
/** Keep one decimal for small traffic, otherwise it is always 0 */
const rate = (v: number) => (v < 10 ? v.toFixed(1) : int(v))
/** Kept outside the component so the reference is stable and the chart can skip redrawing */
const PANELS: Panel[] = [
  { label: 'CPU', unit: '%', max: 100, format: int, series: [{ key: 'cpu', label: 'CPU', color: C1 }], note: (m, live) => (cpuTemp(live) || m.temp ? `${cpuTemp(live) || m.temp}°C` : '') },
  { label: t`Memory`, unit: 'GB', format: (v) => v.toFixed(1), series: [{ key: 'mem', label: t`Used`, color: C1 }] },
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
  const [range, setRange] = useState<Range>('live')
  const live = useStore(metrics.live)
  const data = useStore(metrics[range])
  const memTotal = useStore(host)?.memTotal
  // The live curve is pushed by the server; other ranges are fetched once a minute
  usePoll(() => loadMetrics(range), range === 'live' ? 0 : 60_000, range)
  // The big number is always the current value; the chart shows the trend for the selected range
  const m = live.at(-1)
  const show = (p: Panel, key: Series<Sample>['key']) => (m ? p.format(m[key]) : '—')
  // Orange when heavily used, red when nearly full: judged by the average of the last 5 seconds
  const tone = (p: Panel) => (p.label === 'CPU' ? heat(recent(live, 'cpu'), HEAT.cpu) : p.label === t`Memory` && memTotal ? heat((recent(live, 'mem') / memTotal) * 100, HEAT.mem) : '')
  const tempTone = heat(cpuTemp(live), HEAT.temp)
  return (
    <section aria-label={t`Resources`} className="@container mt-8">
      <SectionHead title={t`Resources`} meta={<span className="hidden sm:inline">{RANGES[range].meta}</span>}>
        <Segmented size="sm" label={t`Time range`} value={range} onChange={setRange} options={(Object.keys(RANGES) as Range[]).map((id) => ({ id, name: RANGES[id].name }))} />
      </SectionHead>
      <div className="grid grid-cols-2 gap-2 @min-[560px]:gap-3 @min-[860px]:grid-cols-4 @min-[1100px]:gap-4">
        {PANELS.map((p) => (
          <div key={p.label} className="card min-w-0 px-3 py-2.5 @min-[560px]:px-4 @min-[560px]:py-3.5 @min-[1100px]:px-5">
            <div className="flex items-baseline justify-between text-xs">
              <span className="text-sub">{p.label}</span>
              <span className={cn('font-mono text-mute', p.label === 'CPU' && tempTone)}>
                {p.label === t`Memory` ? memTotal && t`${memTotal.toFixed(1)} GB total` : p.series.length > 1 ? p.unit : m && p.note?.(m, live)}
              </span>
            </div>
            {p.series.length === 1 ? (
              <div className={cn('mt-0.5 font-mono text-[22px] leading-8 font-light tracking-tight tabular-nums transition-colors', tone(p))}>
                {show(p, p.series[0].key)}
                <span className={UNIT}>{p.unit}</span>
              </div>
            ) : (
              // Two curves: the legend doubles as the current value, color is used only on the short lines; the unit is at the top right
              <div className="mt-0.5 flex h-8 items-center justify-between gap-1 text-xs @min-[560px]:justify-start @min-[560px]:gap-3 @min-[1100px]:gap-4">
                {p.series.map((s) => (
                  <span key={s.key} className="flex items-center gap-1 whitespace-nowrap @min-[560px]:gap-1.5">
                    <span className="h-0.5 w-2 rounded-full @min-[560px]:w-2.5" style={{ background: s.color }} />
                    <span className="text-sub">
                      {s.label[0]}
                      <span className="hidden @min-[560px]:inline">{s.label.slice(1)}</span>
                    </span>
                    <span className="font-mono text-[13px] text-ink @min-[560px]:text-[15px] tabular-nums">{show(p, s.key)}</span>
                  </span>
                ))}
              </div>
            )}
            <div className="mt-1 @min-[560px]:mt-2">
              {data.length > 1 ? (
                <AreaChart bare height={44} data={data} series={p.series} max={p.label === t`Memory` ? memTotal : p.max} format={p.format} unit={p.unit} label={p.label} step={RANGES[range].step} />
              ) : (
                <p className="flex h-11 items-center text-xs text-mute">{t`Collecting data…`}</p>
              )}
            </div>
          </div>
        ))}
      </div>
    </section>
  )
}
