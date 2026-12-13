import { useCan } from '../../api/access'
import { disks, volumes } from '../../api/live'
import { home } from '../../api/files'
import { backupOnly, loadMounts, netMounts } from '../../api/mounts'
import { shortName } from '../../api/place'
import { manage, poolBusy } from '../../api/pools'
import type { Pool } from '../../api/types'
import { Icon } from '../../components/Icon'
import { ICON } from '../../components/icons'
import { cn } from '../../lib/cn'
import { disk, diskUsed } from '../../lib/format'
import { usePoll } from '../../lib/hooks'
import { useStore } from '../../lib/store'
import { switchMount } from '../nas/mountUtils'
import { eject, isRemovable, ready } from '../nas/poolActions'
import { isFull } from '../nas/poolUtils'
import { t } from '../../lib/i18n'

type Item = {
  id: string
  name: string
  icon: string
  path: string
  used: number
  cap: number
  note?: string
  title?: string
  kind?: string
  full?: boolean
  connect?: () => void
  eject?: () => void
}

/** All storage in the sidebar: click to see the files inside; click an unmounted one to mount it first */
export function Storages({ at, onOpen }: { at: string; onOpen: (path: string) => void }) {
  const layout = useStore(disks)
  const h = useStore(home)
  const busy = useStore(poolBusy)
  const all = useStore(netMounts)
  const mounts = all.filter((m) => !backupOnly(m))
  const can = useCan()
  const admin = can('admin')
  usePoll(() => (admin ? loadMounts() : undefined), 20_000)
  // Network storage mounted manually in the system: visible but not managed by YesNAS
  const others = useStore(volumes)?.filter((v) => v.network && !mounts.some((m) => m.mount === v.id)) ?? []
  const usb = (p: Pool) => p.disks.some((id) => layout?.disks.find((d) => d.id === id)?.kind === 'USB')

  const local = (p: Pool): Item => ({
    id: p.id,
    name: p.name,
    icon: ICON.disk,
    path: p.system ? (h?.places.find((x) => x.kind === 'system')?.path ?? '') : p.mount, // same as poolFolder
    used: p.used,
    cap: p.mount ? p.used + p.free : 0,
    note: p.mount ? undefined : busy[p.id] || p.doing || t`Not mounted`,
    full: !!p.mount && isFull(p.used, p.used + p.free),
    eject: p.mount && isRemovable(p) && !busy[p.id] && !p.doing ? () => void eject(p) : undefined,
    // Only an unmounted pool is mounted on click. The system drive is always mounted; its folder is known once the list of places has loaded
    connect:
      p.mount || p.system
        ? undefined
        : async () => {
            if (p.doing || busy[p.id] || !(await ready()) || !(await manage('mount', t`${p.name} mounted`, { pool: p.id }))) return
            const now = disks.get()?.pools.find((x) => x.id === p.id)?.mount
            if (now) onOpen(now)
          },
  })
  const pools = layout?.pools ?? []
  // Members see only the folders the admin gave them
  const mine = (h?.places ?? []).map((p): Item => ({
    id: p.path,
    name: p.name,
    title: `${p.name}\n${t`${disk(p.free)} free`}`,
    icon: ICON.folder,
    path: p.path,
    used: 0,
    cap: 0,
    note: p.free > 0 ? disk(p.free) : undefined,
  }))
  const groups: { name: string; list: Item[] }[] = !admin
    ? [{ name: t`Folder`, list: mine }]
    : [
        {
          name: t`Storage pools`,
          list: pools.filter((p) => !usb(p) || p.system).map(local),
        },
        {
          name: t`External storage`,
          list: pools.filter((p) => usb(p) && !p.system).map(local),
        },
        {
          name: t`Network storage`,
          list: [
            ...mounts.map((m): Item => ({
              id: m.id,
              name: shortName(m),
              title: m.name,
              kind: m.kind,
              full: m.status === 'on' && isFull(m.used, m.total),
              icon: ICON.cloud,
              path: m.status === 'on' ? m.mount : '',
              used: m.used,
              cap: m.status === 'on' ? m.total : 0,
              note: m.status === 'off' ? t`Disconnected` : m.status === 'error' ? t`Couldn't connect` : undefined,
              connect: m.status === 'off' ? () => void switchMount(m) : undefined,
            })),
            ...others.map((v): Item => ({
              id: v.id,
              full: v.online && isFull(v.used, v.used + v.free),
              name: v.name,
              icon: ICON.cloud,
              path: v.online ? v.id : '',
              used: v.used,
              cap: v.used + v.free,
              note: v.online ? undefined : t`Offline`,
            })),
          ],
        },
      ]
  const paths = groups.flatMap((g) => g.list.map((x) => x.path)).filter((p) => p && (at === p || at.startsWith(`${p}/`)))
  // Paths not in any storage (/, /etc, etc.) are all on the system drive; the sidebar highlights the system drive, not "My files"
  const sys = pools.find((p) => p.system)
  const here = paths.sort((a, b) => b.length - a.length)[0] ?? (admin && at.startsWith('/') && sys ? local(sys).path : undefined)

  return (
    <div className="mt-4 hidden space-y-4 border-t border-edge pt-4 lg:block">
      {groups
        .filter((g) => g.list.length)
        .map((g) => (
          <section key={g.name} aria-label={g.name}>
            <h2 className="px-3 pb-1 text-xs text-mute">{g.name}</h2>
            {g.list.map((x) => (
              <div key={x.id} className="group relative">
                <button
                  type="button"
                  title={[x.title ?? x.name, x.cap > 0 && t`${diskUsed(x.used, x.kind)} used of ${disk(x.cap, x.kind)}, ${disk(x.cap - x.used, x.kind)} free`].filter(Boolean).join('\n')}
                  disabled={!x.path && !x.connect}
                  onClick={() => (x.path ? onOpen(x.path) : x.connect?.())}
                  aria-current={x.path && x.path === here ? 'page' : undefined}
                  className={cn(
                    'flex h-9 w-full items-center gap-2.5 rounded-md px-3 text-left transition-colors',
                    x.path && x.path === here ? 'bg-tint/[0.06] text-ink' : 'text-sub hover:bg-tint/[0.04] hover:text-ink',
                    // Disconnected ones are greyed out
                    !x.path && x.note && 'opacity-45',
                  )}
                >
                  <Icon d={x.icon} size={16} stroke={1.7} className="shrink-0" />
                  <span className="min-w-0 flex-1 truncate text-sm">{x.name}</span>
                  <span className={cn('shrink-0 text-xs tabular-nums', x.full ? 'text-orange-300' : 'text-sub', x.eject && 'group-hover:invisible group-focus-within:invisible')}>
                    {x.note ?? (x.cap > 0 ? disk(x.cap - x.used, x.kind) : '')}
                  </span>
                </button>
                {x.eject && (
                  <button
                    type="button"
                    aria-label={t`Eject ${x.name}`}
                    title={t`Eject`}
                    onClick={x.eject}
                    className="absolute inset-y-0 right-1.5 my-auto flex size-7 items-center justify-center rounded-md text-sub opacity-0 transition-opacity hover:bg-tint/[0.06] hover:text-ink focus-visible:opacity-100 group-hover:opacity-100"
                  >
                    <Icon d={ICON.eject} size={15} stroke={1.7} />
                  </button>
                )}
              </div>
            ))}
          </section>
        ))}
    </div>
  )
}
