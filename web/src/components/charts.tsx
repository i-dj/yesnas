import { useState, type ReactNode } from 'react'
import { cn } from '../lib/cn'
import { t } from '../lib/i18n'

export type Slice = { label: string; n: number; color: string }

/** Small tooltip that follows the mouse on hover */
function Tip({ at, children }: { at: { x: number; y: number } | null; children: ReactNode }) {
  if (!at) return null
  return (
    <div
      className="pointer-events-none absolute z-10 -translate-x-1/2 -translate-y-full rounded-md border border-edge bg-overlay/85 px-2.5 py-1.5 text-xs whitespace-nowrap shadow-lg backdrop-blur-xl backdrop-saturate-150"
      style={{ left: at.x, top: at.y - 8 }}
    >
      {children}
    </div>
  )
}

const arc = (r: number, a0: number, a1: number) => {
  const p = (a: number) => `${50 + r * Math.sin(a)} ${50 - r * Math.cos(a)}`
  return `M ${p(a0)} A ${r} ${r} 0 ${a1 - a0 > Math.PI ? 1 : 0} 1 ${p(a1)}`
}

/** Donut chart: segments are separated by the card background color, tiny segments stay at least a bit visible, the total is in the middle; hover can be driven by an outside legend */
export function Donut({
  slices,
  total,
  center,
  sub,
  size = 196,
  active,
  onActive,
}: {
  slices: Slice[]
  total: number
  center: ReactNode
  sub?: ReactNode
  size?: number
  active?: number
  onActive?: (i: number) => void
}) {
  const [own, setOwn] = useState(-1)
  const hover = active ?? own
  const set = onActive ?? setOwn
  const MIN = 0.08 // about 4.5°, so the color is still visible after subtracting the gap
  const raw = slices.map((s) => (total ? (s.n / total) * Math.PI * 2 : 0))
  const spans = raw.map((n) => (n > 0 ? Math.max(n, MIN) : 0))
  // take what small segments need from the largest one
  const big = raw.indexOf(Math.max(...raw))
  if (big >= 0) spans[big] -= spans.reduce((a, n) => a + n, 0) - raw.reduce((a, n) => a + n, 0)
  const parts = slices.map((s, i) => {
    const from = spans.slice(0, i).reduce((x, n) => x + n, 0)
    return { s, i, from, to: from + spans[i] }
  })
  const shown = parts.filter((p) => p.to - p.from > 0)
  const h = slices[hover]
  const tick = (a: number) => `M ${50 + 36 * Math.sin(a)} ${50 - 36 * Math.cos(a)} L ${50 + 48 * Math.sin(a)} ${50 - 48 * Math.cos(a)}`
  return (
    <div className="relative shrink-0" style={{ width: size, height: size }}>
      <svg viewBox="0 0 100 100" className="size-full" role="img" aria-label={t`Space breakdown`} onMouseLeave={() => set(-1)}>
        <circle cx="50" cy="50" r="42" fill="none" stroke="var(--color-track)" strokeWidth="8" />
        {shown.map((p) => (
          <path
            key={p.s.label}
            d={p.to - p.from >= Math.PI * 2 - 0.001 ? arc(42, 0, Math.PI * 2 - 0.0001) : arc(42, p.from, p.to)}
            fill="none"
            stroke={p.s.color}
            strokeWidth={hover === p.i ? 11 : 8}
            opacity={hover >= 0 && hover !== p.i ? 0.45 : 1}
            className="cursor-default transition-[stroke-width,opacity] duration-150"
            onMouseEnter={() => set(p.i)}
          />
        ))}
        {/* gaps between segments */}
        {shown.length > 1 && shown.map((p) => <path key={`g${p.i}`} d={tick(p.from)} stroke="var(--color-card)" strokeWidth="1.1" className="pointer-events-none" />)}
      </svg>
      <div className="pointer-events-none absolute inset-0 flex flex-col items-center justify-center text-center">
        {h ? (
          <>
            <span className="max-w-[60%] truncate text-xs text-sub">{h.label}</span>
            <span className="mt-0.5 text-xl font-light tabular-nums">{total ? Math.round((h.n / total) * 100) : 0}%</span>
          </>
        ) : (
          <>
            {center}
            {sub && <span className="mt-0.5 text-[11px] text-mute">{sub}</span>}
          </>
        )}
      </div>
    </div>
  )
}

/** Gauge ring: how much is used */
export function Ring({ pct, color, children, size = 96 }: { pct: number; color: string; children: ReactNode; size?: number }) {
  const from = -Math.PI * 0.75
  const to = from + Math.PI * 1.5 * Math.min(1, Math.max(0, pct / 100))
  return (
    <div className="relative shrink-0" style={{ width: size, height: size }}>
      <svg viewBox="0 0 100 100" className="size-full" aria-hidden>
        <path d={arc(40, from, Math.PI * 0.75)} fill="none" stroke="var(--color-track)" strokeWidth="8" strokeLinecap="round" />
        {pct > 0 && <path d={arc(40, from, Math.max(from + 0.02, to))} fill="none" stroke={color} strokeWidth="8" strokeLinecap="round" className="transition-all duration-700" />}
      </svg>
      <div className="absolute inset-0 flex flex-col items-center justify-center">{children}</div>
    </div>
  )
}

export type Stack = { label: string; parts: Slice[] }

/** Stacked bar chart: each bar has several segments, hover to see each amount */
/** With fill, fill the parent's height (the parent needs a height) instead of a fixed height */
export function Columns({ data, format, height = 168, fill }: { data: Stack[]; format: (n: number) => string; height?: number; fill?: boolean }) {
  const [tip, setTip] = useState<{ i: number; x: number; y: number } | null>(null)
  const sums = data.map((d) => d.parts.reduce((a, p) => a + p.n, 0))
  const top = nice(Math.max(1, ...sums))
  const ticks = [0, 0.5, 1].map((k) => top * k)
  return (
    <div className={cn('relative', fill && 'flex h-full flex-col')} onMouseLeave={() => setTip(null)}>
      <div className={cn('flex', fill && 'min-h-0 flex-1')} style={fill ? undefined : { height }}>
        <div className="relative w-12 shrink-0 text-[10px] text-mute tabular-nums">
          {ticks.map((t) => (
            <span key={t} className="absolute right-2 -translate-y-1/2" style={{ top: `${(1 - t / top) * 100}%` }}>
              {t ? format(t) : 0}
            </span>
          ))}
        </div>
        <div className="relative flex flex-1 items-end gap-[6px] border-b border-edge">
          {ticks.slice(1).map((t) => (
            <span key={t} className="absolute inset-x-0 border-t border-dashed border-edge" style={{ top: `${(1 - t / top) * 100}%` }} />
          ))}
          {data.map((d, i) => (
            <div
              key={d.label}
              className="relative flex h-full min-w-0 flex-1 cursor-default flex-col justify-end"
              onMouseMove={(e) => {
                const box = e.currentTarget.parentElement!.parentElement!.parentElement!.getBoundingClientRect()
                setTip({ i, x: e.clientX - box.left, y: e.clientY - box.top })
              }}
            >
              <div
                className={cn('flex flex-col-reverse gap-[2px] overflow-hidden rounded-t-[3px] transition-opacity', tip && tip.i !== i && 'opacity-50')}
                style={{ height: `${(sums[i] / top) * 100}%` }}
              >
                {d.parts.map((p) => (
                  <span key={p.label} style={{ flexGrow: p.n, background: p.color }} className="min-h-px" />
                ))}
              </div>
            </div>
          ))}
        </div>
      </div>
      <div className="mt-1.5 ml-12 flex gap-[6px] text-[10px] text-mute">
        {data.map((d, i) => (
          <span key={d.label} className="min-w-0 flex-1 text-center whitespace-nowrap">
            {i % 2 === data.length % 2 ? '' : d.label}
          </span>
        ))}
      </div>
      <Tip at={tip}>
        {tip && (
          <>
            <div className="mb-1 text-sub">
              {data[tip.i].label} · {format(sums[tip.i])}
            </div>
            {data[tip.i].parts
              .filter((p) => p.n > 0)
              .sort((a, b) => b.n - a.n)
              .map((p) => (
                <div key={p.label} className="flex items-center gap-2">
                  <span className="size-2 rounded-full" style={{ background: p.color }} />
                  <span className="flex-1">{p.label}</span>
                  <span className="ml-3 tabular-nums">{format(p.n)}</span>
                </div>
              ))}
          </>
        )}
      </Tip>
    </div>
  )
}

/** Horizontal bar chart */
/** With whole, bar length is the share of the total, not of the largest item */
export function Bars({ data, format, color, whole }: { data: { label: string; n: number; note?: string }[]; format: (n: number) => string; color: string; whole?: boolean }) {
  const total = data.reduce((a, d) => a + d.n, 0)
  const most = whole ? Math.max(1, total) : Math.max(1, ...data.map((d) => d.n))
  return (
    <ul className="space-y-3">
      {data.map((d) => (
        <li key={d.label} title={d.note}>
          <div className="flex items-baseline justify-between gap-3 text-xs">
            <span className="text-sub">{d.label}</span>
            <span className="tabular-nums">
              {format(d.n)}
              <span className="ml-2 inline-block w-9 text-right text-mute">{total ? Math.round((d.n / total) * 100) : 0}%</span>
            </span>
          </div>
          <div className="mt-1.5 h-2 overflow-hidden rounded-full bg-track">
            <div className={cn('h-full rounded-full transition-[width] duration-700', d.n > 0 && 'min-w-1')} style={{ width: `${(d.n / most) * 100}%`, background: color }} />
          </div>
        </li>
      ))}
    </ul>
  )
}

/** Round the tick to a nice number: 1, 2 or 5 times a power of 10 */
function nice(n: number) {
  const p = 10 ** Math.floor(Math.log10(n))
  return ([1, 2, 5, 10].find((k) => k * p >= n) ?? 10) * p
}
