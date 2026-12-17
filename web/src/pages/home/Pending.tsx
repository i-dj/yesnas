import { useLayoutEffect, useRef, useState } from 'react'
import { disks, volumes } from '../../api/live'
import { NET_KINDS, netMounts } from '../../api/mounts'
import { usage } from '../../api/types'
import { Ring } from '../../components/charts'
import { Strip } from '../../components/Strip'
import { cn } from '../../lib/cn'
import { disk } from '../../lib/format'
import { useStore } from '../../lib/store'
import { t } from '../../lib/i18n'
import { Warnings } from './Activity'
import { CardHead, PANEL } from './CardHead'

/** One colour per kind of storage, used for its dot and its share of the overall bar */
const COLOR = { system: '#3b82f6', pool: '#22c55e', usb: '#a78bfa', net: '#f59e0b' }
type Group = keyof typeof COLOR

type Row = { id: string; page?: string; name: string; detail: string; group: Group; kind?: string; online: boolean; pct: number; free: number; total: number; used: number; tip?: string }

/** Every storage the NAS can use: system drive, pools, USB drives and network storage, one row each. `page` is the id its own page opens with */
function useRows(): Row[] | null {
  const vols = useStore(volumes)
  const layout = useStore(disks)
  const mounts = useStore(netMounts)
  if (!vols) return null
  const usb = (mount: string) => {
    const p = layout?.pools.find((x) => x.mount === mount)
    return !!p && p.disks.some((id) => layout?.disks.find((d) => d.id === id)?.kind === 'USB')
  }
  const local = vols
    .filter((v) => !v.network)
    .map((v): Row => {
      const group: Group = usb(v.id) ? 'usb' : layout?.pools.some((p) => p.mount === v.id && !p.system) ? 'pool' : 'system'
      const page = layout?.pools.find((p) => p.mount === v.id)?.id
      return {
        id: v.id,
        page,
        name: v.name,
        detail: v.fs,
        group,
        online: v.online,
        pct: Math.round(usage(v) * 100),
        free: v.free,
        total: v.total,
        used: v.used,
        tip: `${v.name}\n${v.source} · ${v.fs}`,
      }
    })
  const net: Row[] = [
    ...mounts.map((m): Row => ({
      id: m.id,
      page: m.id,
      // often named host · share: the host is on the next line already
      name: m.host && m.name.startsWith(`${m.host} · `) ? m.name.slice(m.host.length + 3) : m.name,
      detail: m.host || NET_KINDS[m.kind].name,
      group: 'net',
      kind: NET_KINDS[m.kind].name,
      online: m.status === 'on',
      pct: m.total > 0 ? Math.round((m.used / m.total) * 100) : 0,
      free: m.free,
      total: m.total,
      used: m.used,
    })),
    // A share mounted by the system is named host · share
    ...vols
      .filter((v) => v.network && !mounts.some((m) => m.mount === v.id))
      .map((v): Row => {
        const [host, share] = v.name.includes(' · ') ? v.name.split(' · ') : ['', v.name]
        return {
          id: v.id,
          page: v.id,
          name: share,
          detail: host || v.fs.toUpperCase().replace('CIFS', 'SMB'),
          group: 'net',
          kind: v.fs.toUpperCase().replace('CIFS', 'SMB'),
          online: v.online,
          pct: Math.round(usage(v) * 100),
          free: v.free,
          total: v.total,
          used: v.used,
        }
      }),
  ]
  return [...local, ...net]
}

/** Overall size and fullness, then one card per storage; next to it the latest warnings and errors */
export function Pending() {
  const rows = useRows()
  const live = rows?.filter((r) => r.online && r.total > 0) ?? []
  const total = live.reduce((a, r) => a + r.total, 0)
  const used = live.reduce((a, r) => a + r.used, 0)
  const free = live.reduce((a, r) => a + r.free, 0)
  const kinds = [...new Set(rows?.filter((r) => r.group === 'net').map((r) => r.kind))]
  const label: Record<Group, string> = { system: t`Local disk@space`, pool: t`Pool@space`, usb: t`USB drive@space`, net: kinds.length === 1 && kinds[0] ? kinds[0] : t`Network@space` }
  const groups = (Object.keys(COLOR) as Group[]).filter((g) => rows?.some((r) => r.group === g))

  return (
    <section aria-label={t`Storage overview`} className="@container mt-8 max-md:hidden">
      <div className="grid grid-cols-1 gap-3 @min-[820px]:grid-cols-5 @min-[1100px]:gap-4">
        <div className={cn(PANEL, '@min-[820px]:col-span-3')}>
          <CardHead title={t`Storage overview`} meta={rows ? t`${rows.length} spaces` : undefined} href="#/nas" link={t`View storage`} />
          <div className="flex flex-wrap items-end justify-between gap-x-4 gap-y-2">
            <div className="flex min-w-0 items-baseline gap-2.5">
              <span className="text-[36px] leading-none font-medium tracking-tight tabular-nums">{rows ? disk(free) : '—'}</span>
              {rows && total > 0 && (
                <span className="truncate text-[13px] text-sub">
                  {t`Free@space`} · {t`${disk(total)} total`} · {t`${Math.round((used / total) * 100)}% used`}
                </span>
              )}
            </div>
            <ul className="flex flex-wrap gap-x-4 gap-y-1 text-xs text-sub">
              {groups.map((g) => (
                <li key={g} className="flex items-center gap-1.5 whitespace-nowrap">
                  <span className="size-2 rounded-full" style={{ background: COLOR[g] }} />
                  {label[g]}
                </li>
              ))}
            </ul>
          </div>
          <div className="mt-4 flex h-2 shrink-0 gap-0.5 overflow-hidden rounded-full bg-track">
            {live.map((r) => (
              <span
                key={r.id}
                title={`${r.name} ${disk(r.used)}`}
                style={{ width: `${(r.used / total) * 100}%`, background: COLOR[r.group] }}
                className="h-full min-w-0.5 transition-[width] duration-700"
              />
            ))}
          </div>
          <Tiles rows={rows ?? []} />
        </div>

        <div className={cn(PANEL, '@min-[820px]:col-span-2')}>
          <CardHead title={t`Warnings and errors`} href="#/logs?level=warn,error" link={t`More logs`} />
          <Warnings />
        </div>
      </div>
    </section>
  )
}

const GAP = 12
const MIN = 190 // px, the narrowest tile
const PEEK = 44 // px, how much of the next tile shows at the fading edge

/** One tile per storage, two rows at most: when there are more, the rows scroll sideways with an arrow at the fading edge */
function Tiles({ rows }: { rows: Row[] }) {
  const box = useRef<HTMLDivElement>(null)
  const [cols, setCols] = useState(3)
  useLayoutEffect(() => {
    const el = box.current!
    const fit = () => setCols(Math.max(1, Math.floor((el.clientWidth + GAP) / (MIN + GAP))))
    fit()
    const o = new ResizeObserver(fit)
    o.observe(el)
    return () => o.disconnect()
  }, [])
  const tiles = rows.map((r) => (
    <li key={r.id} className="min-w-0 snap-start">
      <Tile row={r} />
    </li>
  ))
  return (
    <div ref={box} className="mt-5 border-t border-edge pt-4">
      {rows.length > cols * 2 ? (
        <Strip className="snap-x snap-mandatory scroll-pl-11">
          <ul className="grid w-full shrink-0 grid-flow-col grid-rows-2 gap-3" style={{ gridAutoColumns: `calc((100% - ${cols * GAP + PEEK}px) / ${cols})` }}>
            {tiles}
          </ul>
        </Strip>
      ) : (
        <ul className="grid grid-cols-[repeat(auto-fit,minmax(190px,1fr))] gap-3">{tiles}</ul>
      )}
    </div>
  )
}

const Tile = ({ row: r }: { row: Row }) => (
  <a
    href={r.page ? `#/nas?tab=pools&pool=${encodeURIComponent(r.page)}` : '#/nas'}
    title={r.tip ?? r.name}
    className="flex items-center gap-3 rounded-xl border border-edge bg-tint/[0.02] px-4 py-3.5 transition-colors hover:bg-hover"
  >
    <span className="min-w-0 flex-1">
      <span className="flex items-center gap-2">
        <span className="size-2 shrink-0 rounded-full" style={{ background: COLOR[r.group] }} />
        <span className="truncate text-sm font-medium">{r.name}</span>
      </span>
      <span className="mt-1 block truncate text-xs text-sub">{r.detail}</span>
      <span className="mt-1 block truncate text-xs text-ink-2">{r.online ? t`${disk(r.free)} remaining` : t`Offline`}</span>
    </span>
    {/* The same ring as on the pool's own page */}
    {r.online && (
      <Ring pct={r.pct} color={r.pct >= 90 ? 'var(--color-orange-300)' : 'var(--color-accent)'} size={54}>
        <span className="text-xs tabular-nums">{r.pct}%</span>
      </Ring>
    )}
  </a>
)
