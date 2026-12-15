import { disks, volumes } from '../../api/live'
import { NET_KINDS, netMounts } from '../../api/mounts'
import { usage } from '../../api/types'
import { Amount } from '../../components/Amount'
import { Icon } from '../../components/Icon'
import { ICON } from '../../components/icons'
import { SectionHead } from '../../components/ui'
import { cn } from '../../lib/cn'
import { disk } from '../../lib/format'
import { useStore } from '../../lib/store'
import { t } from '../../lib/i18n'
import { Warnings } from './Activity'

const CARD = 'card min-w-0 flex-1 px-5 py-4'
const POOL = 'M4 6.5h16v5H4zM4 12.5h16v5H4zM7.5 9h.01M7.5 15h.01'
const DISK = 'M3 14.5h18V19H3zM3 14.5l2.4-8h13.2l2.4 8M17.5 16.8h.01'
const USB = 'M9 3h6v5H9zM7 8h10v11a2 2 0 0 1-2 2H9a2 2 0 0 1-2-2zM11 5.5h.01M13 5.5h.01'
const NETWORK = 'M9 3h6v5H9zM3 16h6v5H3zM15 16h6v5h-6zM12 8v4M6 16v-4h12v4'
const CLOUD_KINDS = ['drive', 'onedrive', 'dropbox', 's3']

/** One colour per kind of storage, used for its icon, its bar and its share of the overall bar */
const COLOR = { system: '#3b82f6', pool: '#22c55e', usb: '#a78bfa', net: '#f59e0b' }
type Group = keyof typeof COLOR

type Row = { id: string; name: string; detail: string; group: Group; kind?: string; icon: string; online: boolean; pct: number; free: number; total: number; used: number; tip?: string }

/** Every storage the NAS can use: system drive, pools, USB drives and network storage, one row each */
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
      return { id: v.id, name: v.name, detail: v.fs, group, icon: group === 'usb' ? USB : group === 'pool' ? POOL : DISK, online: v.online, pct: Math.round(usage(v) * 100), free: v.free, total: v.total, used: v.used, tip: `${v.name}\n${v.source} · ${v.fs}` }
    })
  const net: Row[] = [
    ...mounts.map((m): Row => ({
      id: m.id,
      name: m.name,
      detail: m.host || NET_KINDS[m.kind].name,
      group: 'net',
      kind: NET_KINDS[m.kind].name,
      icon: CLOUD_KINDS.includes(m.kind) ? ICON.cloud : NETWORK,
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
        return { id: v.id, name: share, detail: host || v.fs.toUpperCase().replace('CIFS', 'SMB'), group: 'net', kind: v.fs.toUpperCase().replace('CIFS', 'SMB'), icon: NETWORK, online: v.online, pct: Math.round(usage(v) * 100), free: v.free, total: v.total, used: v.used }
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
      <div className="grid grid-cols-2 gap-2 @min-[560px]:gap-3 @min-[820px]:grid-cols-5 @min-[1100px]:gap-4">
        <div className="flex min-w-0 flex-col @min-[820px]:col-span-3">
          <SectionHead title={t`Storage overview`} meta={rows ? t`${rows.length} spaces` : undefined}>
            <a href="#/nas" className="text-sub hover:text-ink">
              {t`View storage`} ›
            </a>
          </SectionHead>
          <div className="flex flex-1 flex-col gap-2 @min-[560px]:gap-3">
            <div className={cn(CARD, 'flex-none')}>
              <div className="flex items-end justify-between gap-4">
                <div className="min-w-0">
                  <div className="flex items-baseline gap-2">
                    <span className="font-mono text-[34px] leading-none font-light tracking-tight tabular-nums">{rows ? <Amount text={disk(free)} /> : '—'}</span>
                    {rows && <span className="text-sm font-medium">{t`Free@space`}</span>}
                  </div>
                  {rows && total > 0 && (
                    <div className="mt-1.5 text-xs text-sub">
                      {t`${disk(total)} total`} · {t`${Math.round((used / total) * 100)}% used`}
                    </div>
                  )}
                </div>
                <ul className="flex shrink-0 flex-wrap justify-end gap-x-4 gap-y-1 text-xs text-sub">
                  {groups.map((g) => (
                    <li key={g} className="flex items-center gap-1.5 whitespace-nowrap">
                      <span className="size-2 rounded-full" style={{ background: COLOR[g] }} />
                      {label[g]}
                    </li>
                  ))}
                </ul>
              </div>
              <div className="mt-4 flex h-2 gap-px overflow-hidden rounded-full bg-track">
                {live.map((r) => (
                  <span key={r.id} title={`${r.name} ${disk(r.used)}`} style={{ width: `${(r.used / total) * 100}%`, background: COLOR[r.group] }} className="h-full min-w-0.5 transition-[width] duration-700" />
                ))}
              </div>
            </div>

            <ul className="grid grid-cols-1 gap-2 @min-[560px]:grid-cols-3 @min-[560px]:gap-3">
              {rows?.map((r) => {
                const high = r.pct >= 90
                const color = high ? 'var(--color-warn)' : COLOR[r.group]
                return (
                  <li key={r.id} className="min-w-0">
                    <a href="#/nas" title={r.tip ?? r.name} className="card block px-4 py-3.5 transition-colors hover:bg-hover">
                      <div className="flex items-start justify-between gap-2">
                        <span className="grid size-9 place-items-center rounded-[10px]" style={{ color: COLOR[r.group], background: `${COLOR[r.group]}1f` }}>
                          <Icon d={r.icon} size={18} stroke={1.6} />
                        </span>
                        {r.online ? (
                          <span className={cn('rounded-full bg-tint/[0.08] px-2 py-0.5 text-xs tabular-nums', high ? 'text-orange-300' : 'text-ink-2')}>{r.pct}%</span>
                        ) : (
                          <span className="rounded-full bg-tint/[0.08] px-2 py-0.5 text-xs text-sub">{t`Offline`}</span>
                        )}
                      </div>
                      <div className="mt-3 truncate text-[15px] font-medium">{r.name}</div>
                      <div className="mt-0.5 truncate text-xs text-sub">{r.online ? `${r.detail} · ${t`${disk(r.free)} remaining`}` : r.detail}</div>
                      <div className="mt-3 h-1 overflow-hidden rounded-full bg-track">
                        <div className="h-full rounded-full transition-[width] duration-700" style={{ width: `${r.online ? r.pct : 0}%`, background: color }} />
                      </div>
                    </a>
                  </li>
                )
              })}
            </ul>
          </div>
        </div>

        <div className="flex min-w-0 flex-col @min-[820px]:col-span-2">
          <SectionHead title={t`Warnings and errors`}>
            <a href="#/logs?level=warn,error" className="text-sub hover:text-ink">
              {t`More logs`} ›
            </a>
          </SectionHead>
          <div className={CARD}>
            <Warnings />
          </div>
        </div>
      </div>
    </section>
  )
}
