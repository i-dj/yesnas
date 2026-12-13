import { useEdit } from '../../api/access'
import { useState } from 'react'
import { byKind, useUsage } from '../../api/usage'
import { volumes } from '../../api/live'
import { Amount } from '../../components/Amount'
import { loadMounts, NET_KINDS, netMounts, type NetMount } from '../../api/mounts'
import { poolBusy } from '../../api/pools'
import type { Layout, Pool, Volume } from '../../api/types'
import { Icon } from '../../components/Icon'
import { ICON } from '../../components/icons'
import { Menu, useContextMenu, type MenuItem } from '../../components/overlay'
import { Stats } from '../../components/Stats'
import { Badge, Button, Dot } from '../../components/ui'
import { usePoll } from '../../lib/hooks'
import { cn } from '../../lib/cn'
import { t } from '../../lib/i18n'
import { copyText } from '../../lib/copy'
import { disk as size, diskUsed } from '../../lib/format'
import { navigate } from '../../lib/router'
import { useStore } from '../../lib/store'
import { AddMountDialog } from './AddMountDialog'
import { CreatePoolDialog } from './CreatePoolDialog'
import { mountItems, netStatus, netKind } from './mountUtils'
import { NetPage } from './NetPage'
import { PickDiskDialog } from './PickDiskDialog'
import { poolItems, ready } from './poolActions'
import { PoolPage } from './PoolPage'
import { barTone, isFull, poolInfo, TONE_TEXT, type DiskPick } from './poolUtils'
import { CARD_NUM, StorageCard, UsageBar } from './StorageCard'

/** When page is given a storage pool id, the whole page shows that storage pool */
export function Pools({ layout, page }: { layout: Layout; page?: string }) {
  const { pools, disks } = layout
  const mounts = useStore(netMounts)
  usePoll(loadMounts, 20_000)
  const [mounting, setMounting] = useState<NetMount | 'new' | null>(null)
  // Not mounted here (such as written into the system by hand): display only
  const net = useStore(volumes)?.filter((v) => v.network && !mounts.some((m) => m.mount === v.id)) ?? []
  const busy = useStore(poolBusy)
  const kinds = useUsage()
  const [creating, setCreating] = useState(false)
  const [picking, setPicking] = useState<DiskPick>(null)
  const { show, menu } = useContextMenu()
  const edit = useEdit()

  const doing = (p: Pool) => p.doing || busy[p.id]
  const opened = pools.find((p) => p.id === page)
  const mounted = pools.filter((p) => p.mount)
  const sum = (k: 'size' | 'used' | 'free') => mounted.reduce((a, p) => a + p[k], 0)
  const hurt = pools.filter((p) => p.degraded).length
  const off = pools.filter((p) => !p.mount && !doing(p)).length
  const weak = disks.filter((d) => d.smart?.warn).length
  const known = disks.every((d) => d.smart)
  const itemsOf = (p: Pool): MenuItem[] => [...poolItems(p, !!(p.doing || busy[p.id]), setPicking)]
  const netItems = (v: Volume): MenuItem[] => [{ label: t`Copy mount path`, icon: ICON.copy, onSelect: () => copyText(v.id, t`Path copied`) }]
  const pct = sum('used') + sum('free') ? Math.round((sum('used') / (sum('used') + sum('free'))) * 100) : 0

  const dialogs = (
    <>
      {creating && <CreatePoolDialog layout={layout} onClose={() => setCreating(false)} />}
      {picking && <PickDiskDialog state={picking} disks={disks} onClose={() => setPicking(null)} />}
    </>
  )
  const openMount = mounts.find((m) => m.id === page)
  const openNet = net.find((v) => v.id === page)
  const look = (id: string) => navigate(`#/nas?tab=pools&pool=${encodeURIComponent(id)}`)
  if (openMount || openNet) return <NetPage m={openMount} v={openNet} items={openNet ? netItems(openNet) : []} />
  if (opened)
    return (
      <>
        <PoolPage
          pool={{ ...opened, doing: doing(opened) }}
          pools={pools}
          disks={disks}
          items={itemsOf(opened)}
          onSpare={async () => (await ready()) && setPicking({ pool: opened, mode: 'spare' })}
          onReplace={async () => (await ready()) && setPicking({ pool: opened, mode: 'replace' })}
        />
        {dialogs}
      </>
    )

  const onUsb = (p: Pool) => p.disks.some((id) => disks.find((d) => d.id === id)?.kind === 'USB')
  const local = pools.filter((p) => !onUsb(p))
  const usb = pools.filter(onUsb)
  const poolCard = (p: Pool) => {
    const { health, segs } = poolInfo(
      p,
      disks.filter((d) => p.disks.includes(d.id)),
      p.doing || busy[p.id],
    )
    return (
      <StorageCard
        key={p.id}
        name={p.name}
        onOpen={() => navigate(`#/nas?tab=pools&pool=${encodeURIComponent(p.id)}`)}
        items={itemsOf(p)}
        onMenu={show}
        dot={<Dot tone={health.tone} />}
        title={
          <>
            {p.enc && <Icon d={ICON.lock} size={12} stroke={1.9} className="shrink-0 text-mute" />}
            {p.kept && <Badge>{t`System`}</Badge>}
          </>
        }
        // Only a green dot when normal; the reason is written only when abnormal
        note={health.tone === 'ok' ? <span className="sr-only">{health.text}</span> : <span className={TONE_TEXT[health.tone]}>{health.text}</span>}
        value={
          <>
            <span className={cn(CARD_NUM, !p.mount ? 'text-sub' : isFull(p.used, p.used + p.free) ? 'text-orange-300' : 'text-ink')}>
              <Amount text={p.mount ? diskUsed(p.used) : size(p.size)} />
            </span>
            {p.mount && t`Used`}
          </>
        }
        aside={p.mount ? t`${size(p.free)} free` : t(p.level)}
        bar={<UsageBar segs={byKind(kinds?.[p.mount], p.used, p.system) ?? segs} cap={p.used + p.free} />}
      />
    )
  }

  return (
    <div className="space-y-8">
      <div className="md:hidden">
        <div className="text-[52px] leading-none font-light tracking-tight tabular-nums">
          <Amount text={size(sum('free'))} />
        </div>
        <p className="mt-2.5 text-[15px] text-sub tabular-nums">{t`free · ${size(sum('size'))} total, ${pct}% used`}</p>
        {!!(hurt || off || weak) && (
          <p className="mt-1 text-[15px] text-orange-300">
            {[hurt && t`${hurt} pools degraded`, off && t`${off} not mounted`, weak && t`${weak} drives need attention`].filter(Boolean).join(t`, @clause`)}
          </p>
        )}
      </div>
      <Stats
        items={[
          { label: t`Free · ${size(sum('size'))} total`, value: <Amount text={size(sum('free'))} /> },
          { label: t`Used`, value: pct, unit: '%' },
          { label: t`Storage pools`, value: pools.length, unit: hurt ? t`· ${hurt} degraded` : off ? t`· ${off} not mounted` : t`@pcs`, tone: hurt ? 'text-orange-300' : undefined },
          { label: t`Drives`, value: disks.length, unit: weak ? t`· ${weak} need attention` : known ? t`· All healthy` : t`@drives`, tone: weak ? 'text-orange-300' : undefined },
        ]}
      />

      <section>
        <div className="mb-4 flex items-center justify-between gap-3">
          <h2 className="text-[15px] font-medium tracking-tight">
            <span className="max-md:hidden">{t`Storage pools`}</span>
            <span className="md:hidden">{t`This NAS`}</span> <span className="ml-1 font-normal text-mute">{local.length}</span>
          </h2>
          <Menu
            label={t`Add storage`}
            width={280}
            trigger={(tp) => (
              <Button size="sm" icon={ICON.plus} {...tp}>
                {t`Add`}
              </Button>
            )}
            items={[
              { label: t`New storage pool (local drives)`, icon: ICON.disk, onSelect: async () => setCreating(await ready()) },
              { label: t`Mount network storage`, icon: ICON.cloud, hint: t`Cloud · SMB`, onSelect: async () => (await ready()) && setMounting('new') },
            ]}
          />
        </div>
        <div className="grid gap-4 md:grid-cols-2 lg:grid-cols-3">{local.map(poolCard)}</div>
      </section>

      <section>
        <div className="mb-4 flex items-center justify-between gap-3">
          <h2 className="text-[15px] font-medium tracking-tight">
            {t`Network storage`} <span className="ml-1 font-normal text-mute">{mounts.length + net.length}</span>
          </h2>
          {edit && mounts.length + net.length > 0 && (
            <Button size="sm" variant="ghost" icon={ICON.plus} className="max-md:hidden" onClick={async () => (await ready()) && setMounting('new')}>
              {t`Mount`}
            </Button>
          )}
        </div>
        {mounts.length + net.length > 0 ? (
          <div className="grid gap-4 md:grid-cols-2 lg:grid-cols-3">
            {mounts.map((m) => {
              const on = m.status === 'on'
              const known = on && m.total > 0
              const full = known && isFull(m.used, m.total)
              return (
                <StorageCard
                  key={m.id}
                  name={m.name}
                  onOpen={() => look(m.id)}
                  items={mountItems(m, () => setMounting(m))}
                  onMenu={show}
                  dot={<Dot tone={full ? 'warn' : netStatus(m).tone} />}
                  note={
                    <>
                      {!full && NET_KINDS[m.kind].name}
                      <span className={on ? 'sr-only' : m.status === 'error' ? 'text-red-300' : undefined}> · {netStatus(m).text}</span>
                      {full && <span className="text-orange-300">{t`Low on space`}</span>}
                    </>
                  }
                  value={
                    <span className={cn(!on && 'opacity-40')}>
                      <span className={cn(CARD_NUM, full ? 'text-orange-300' : 'text-ink')}>
                        <Amount text={known ? diskUsed(m.used, m.kind) : '—'} />
                      </span>
                      {known && t`Used`}
                    </span>
                  }
                  aside={known ? t`${size(m.free, m.kind)} free` : ''}
                  bar={<UsageBar segs={known ? [{ label: t`Used`, n: m.used, cls: barTone(m.used, m.total) }] : []} cap={m.total} kind={m.kind} />}
                />
              )
            })}
            {net.map((v) => {
              const full = v.online && isFull(v.used, v.used + v.free)
              return (
                <StorageCard
                  key={v.id}
                  name={v.name}
                  onOpen={() => look(v.id)}
                  items={netItems(v)}
                  onMenu={show}
                  dot={<Dot tone={!v.online ? 'bad' : full ? 'warn' : 'ok'} />}
                  note={
                    <>
                      {!full && netKind(v)}
                      {!v.online && <span className="text-red-300"> · {t`Offline`}</span>}
                      {full && <span className="text-orange-300">{t`Low on space`}</span>}
                    </>
                  }
                  value={
                    <>
                      <span className={cn(CARD_NUM, full ? 'text-orange-300' : 'text-ink')}>
                        <Amount text={v.online ? diskUsed(v.used) : '—'} />
                      </span>
                      {v.online && t`Used`}
                    </>
                  }
                  aside={v.online ? t`${size(v.free)} free` : <span className="font-mono">{v.source}</span>}
                  bar={<UsageBar segs={v.online ? [{ label: t`Used`, n: v.used, cls: barTone(v.used, v.used + v.free) }] : []} cap={v.used + v.free} />}
                />
              )
            })}
          </div>
        ) : !edit ? (
          <p className="text-[13px] text-sub">{t`No network storage yet.`}</p>
        ) : (
          <button
            type="button"
            onClick={async () => (await ready()) && setMounting('new')}
            className="flex w-full flex-col items-center gap-2 rounded-xl border border-dashed border-edge px-6 py-10 text-center transition-colors hover:border-dash hover:bg-tint/[0.02]"
          >
            <Icon d={ICON.cloud} size={20} stroke={1.6} className="text-mute" />
            <span className="text-sm">{t`Mount network storage`}</span>
            <span className="text-xs text-sub">{t`Cloud drives, SMB, NFS, WebDAV, FTP, SFTP or S3`}</span>
          </button>
        )}
      </section>

      {/* Pools on USB drives in a group of their own: they come and go, and are ejected rather than deleted */}
      {usb.length > 0 && (
        <section>
          <h2 className="mb-4 text-[15px] font-medium tracking-tight">
            {t`External storage`} <span className="ml-1 font-normal text-mute">{usb.length}</span>
          </h2>
          <div className="grid gap-4 md:grid-cols-2 lg:grid-cols-3">{usb.map(poolCard)}</div>
        </section>
      )}

      <AddMountDialog open={!!mounting} edit={mounting === 'new' ? null : mounting} onClose={() => setMounting(null)} />
      {dialogs}
      {menu}
    </div>
  )
}
