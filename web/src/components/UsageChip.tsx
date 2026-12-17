import { useRef, useState } from 'react'
import { cpuTemp, heat, HEAT, host, metrics, recent } from '../api/live'
import type { Sample } from '../api/types'
import { C1, C2 } from '../lib/colors'
import { cn } from '../lib/cn'
import { t } from '../lib/i18n'
import { useSelect, useStore } from '../lib/store'
import { AreaChart, type Series } from './Chart'
import { Popover } from './overlay'
import { FROSTED, PanelHead, Rule } from './PanelHead'

const PULSE = 'M3 12h4l3-7 4 14 3-7h4'

/** Top bar: how busy the CPU is; a click opens the system monitor */
export function UsageChip() {
  const [open, setOpen] = useState(false)
  const anchor = useRef<HTMLButtonElement>(null)
  // only the figure on the button, so it redraws when that changes and not every second
  const cpu = useSelect(metrics.live, (l) => (l.length ? Math.round(l[l.length - 1].cpu) : null))
  const tone = useSelect(metrics.live, (l) => heat(recent(l, 'cpu'), HEAT.cpu))
  return (
    <>
      <button
        ref={anchor}
        type="button"
        onClick={() => setOpen((o) => !o)}
        aria-expanded={open}
        aria-label={t`System usage`}
        className={cn(
          'flex h-8 w-[68px] shrink-0 items-center gap-1 rounded-md px-2 text-nav-fg transition-colors hover:bg-nav-chip max-md:w-9 max-md:justify-center max-md:rounded-[10px] max-md:bg-card max-md:px-0',
          open && 'bg-nav-chip',
        )}
      >
        <Pulse busy={!!tone} className={cn('max-md:size-[19px]', tone || 'text-accent')} />
        <span className="w-[4ch] text-left font-mono text-xs tabular-nums max-md:hidden">{cpu === null ? '—' : `${cpu}%`}</span>
      </button>
      <Popover open={open} onClose={() => setOpen(false)} anchor={anchor} width={332} grow className={FROSTED}>
        <Monitor onClose={() => setOpen(false)} />
      </Popover>
    </>
  )
}

/** A heartbeat line that keeps running across a faint copy of itself, faster when the CPU is busy */
function Pulse({ busy, className }: { busy: boolean; className: string }) {
  return (
    <svg width={17} height={17} viewBox="0 0 24 24" fill="none" stroke="currentColor" strokeWidth={1.8} strokeLinecap="round" strokeLinejoin="round" aria-hidden="true" className={className}>
      <path d={PULSE} opacity={0.3} />
      <path d={PULSE} pathLength={1} strokeDasharray="1 1" className="pulse-run" style={{ animationDuration: busy ? '1.1s' : '2.4s' }} />
    </svg>
  )
}

const fine = (v: number) => (v < 10 ? v.toFixed(1) : String(Math.round(v)))

function Monitor({ onClose }: { onClose: () => void }) {
  const live = useStore(metrics.live)
  const total = useStore(host)?.memTotal
  const now = live.at(-1)
  const temp = cpuTemp(live)
  const gpu = recent(live, 'gpu')
  const mem = now && total ? (now.mem / total) * 100 : 0
  return (
    <>
      <PanelHead title={t`System monitor`} href="#/" label={t`Overview`} onClose={onClose} />
      <div className="flex justify-around px-4 pb-2.5">
        <Gauge label="CPU" pct={now?.cpu} tone={heat(recent(live, 'cpu'), HEAT.cpu)} note={temp ? `${temp}°C` : ''} noteTone={heat(temp, HEAT.temp)} />
        <Gauge label={t`Memory`} pct={now && total ? mem : undefined} tone={total ? heat((recent(live, 'mem') / total) * 100, HEAT.mem) : ''} note={now && total ? `${now.mem.toFixed(1)} / ${Math.round(total)} GB` : ''} />
        {now?.gpu !== undefined && <Gauge label="GPU" pct={gpu} tone={heat(gpu, HEAT.gpu)} />}
      </div>
      <Trend
        label={t`Network`}
        live={live}
        unit="Mbps"
        series={[
          { key: 'down', label: t`Down`, color: C1 },
          { key: 'up', label: t`Up`, color: C2 },
        ]}
      >
        <Pair a="↓" b="↑" x={now ? fine(now.down) : '—'} y={now ? fine(now.up) : '—'} unit="Mbps" />
      </Trend>
      <Trend
        label={t`Disk I/O`}
        live={live}
        unit="MB/s"
        series={[
          { key: 'read', label: t`Read`, color: C1 },
          { key: 'write', label: t`Write`, color: C2 },
        ]}
      >
        <Pair a={t`Read`} b={t`Write`} x={now ? fine(now.read) : '—'} y={now ? fine(now.write) : '—'} unit="MB/s" />
      </Trend>
      <div className="h-2" />
    </>
  )
}

/** One ring; blue until it is busy enough to worry about */
function Gauge({ label, pct, tone, note, noteTone }: { label: string; pct?: number; tone?: string; note?: string; noteTone?: string }) {
  const round = 2 * Math.PI * 42
  return (
    <div className="flex w-[76px] flex-col items-center">
      <div className="relative size-[52px]">
        <svg viewBox="0 0 100 100" className={cn('size-full -rotate-90', tone || 'text-accent')} aria-hidden>
          <circle cx="50" cy="50" r="42" fill="none" stroke="var(--color-track)" strokeWidth="7" />
          {!!pct && <circle cx="50" cy="50" r="42" fill="none" stroke="currentColor" strokeWidth="7" strokeLinecap="round" strokeDasharray={`${(Math.min(100, pct) / 100) * round} ${round}`} className="transition-all duration-700" />}
        </svg>
        <span className="absolute inset-0 flex items-center justify-center font-mono text-xs tabular-nums">{pct === undefined ? '—' : `${Math.round(pct)}%`}</span>
      </div>
      <span className="mt-1 text-xs">{label}</span>
      <span className={cn('h-4 font-mono text-[11px] whitespace-nowrap text-sub', noteTone)}>{note}</span>
    </div>
  )
}

/** The two directions, each mark in the colour of its line in the chart */
function Pair({ a, b, x, y, unit }: { a: string; b: string; x: string; y: string; unit: string }) {
  return (
    <>
      <span style={{ color: C1 }}>{a}</span> {x}
      <span className="ml-2" style={{ color: C2 }}>
        {b}
      </span>{' '}
      {y} <span className="text-mute">{unit}</span>
    </>
  )
}

/** One line: what it is, a small curve, and the two figures */
function Trend({ label, live, series, unit, children }: { label: string; live: Sample[]; series: Series<Sample>[]; unit: string; children: React.ReactNode }) {
  return (
    <>
      <Rule />
      <div className="flex items-center gap-3 px-4 py-2.5 text-xs">
        <span className="min-w-[3.5rem] shrink-0 text-sub">{label}</span>
        <div className="h-[26px] min-w-0 flex-1">{live.length > 1 && <AreaChart bare height={26} data={live} series={series} format={fine} unit={unit} label={label} step={1} tipAbove />}</div>
        <span className="shrink-0 font-mono whitespace-nowrap tabular-nums">{children}</span>
      </div>
    </>
  )
}
