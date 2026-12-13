import { useEffect } from 'react'
import { CheckupBack } from '../components/CheckupBack'
import { disks, volumes } from '../api/live'
import { netMounts } from '../api/mounts'
import { loadSharing, sharing } from '../api/sharing'
import { ICON } from '../components/icons'
import { NavRow } from '../components/NavRow'
import { EmptyState, PageHead, Spinner, Tabs, UNDER_TITLE } from '../components/ui'
import { cn } from '../lib/cn'
import { t } from '../lib/i18n'
import { usePhone } from '../lib/device'
import { disk } from '../lib/format'
import { navigate, useHashTab, useQueryParam } from '../lib/router'
import { useStore } from '../lib/store'
import { Disks } from './nas/Disks'
import { Pools } from './nas/Pools'
import { Setup } from './nas/Setup'
import { Shares } from './nas/Shares'
import { SystemSettings } from './nas/SystemSettings'
import { SECTION_NAME, type SectionId } from './nas/system/Summary'
import { SsoApps } from './nas/SsoApps'
import { Users } from './nas/Users'
import { SystemTabs } from '../components/SystemTabs'
import { PowerButtons } from './nas/system/General'

const TABS = ['pools', 'disks', 'snaps', 'shares', 'users', 'backup', 'engine', 'system'] as const

const NAMES = { pools: t`Storage pools`, disks: t`Drives`, snaps: t`Snapshots`, shares: t`Shared folders`, users: t`Users`, backup: t`Backup`, engine: 'Docker', system: t`Settings@system` }

/** The pages under Storage have tabs */
const STORAGE = ['pools', 'disks', 'shares', 'backup', 'snaps']

export function Nas() {
  // on mobile it starts as a list, tap an item to go in
  const phone = usePhone()
  const inside = !!useQueryParam('tab')
  const section = useQueryParam('go')
  const [tab, setTab] = useHashTab(TABS, 'pools')
  const storage = STORAGE.includes(tab)
  const layout = useStore(disks)

  const files = useStore(sharing)
  useEffect(() => void loadSharing(), [tab])
  // space= is an old address: switch to the matching storage pool page, 1 means the most used one
  const space = useQueryParam('space')
  const mounted = (layout?.pools ?? []).filter((p) => p.mount)
  const asked = useQueryParam('pool')
  const mounts = useStore(netMounts)
  const vols = useStore(volumes)
  // network storage also opens as a full page, like local storage pools
  const netOpen = !!asked && (mounts.some((m) => m.id === asked) || !!vols?.some((v) => v.network && v.id === asked))
  const pool = asked ?? (space ? (mounted.find((p) => p.mount === space) ?? [...mounted].sort((a, b) => b.used - a.used)[0])?.id : undefined)
  useEffect(() => void (phone && window.scrollTo(0, 0)), [phone, inside, tab, section])

  const loading = (
    <div className="flex justify-center py-24 text-sub">
      <Spinner />
    </div>
  )
  const body = () => {
    if (tab === 'system') return <SystemSettings />
    if (tab === 'engine') {
      // old address: container service has moved to "System"
      setTimeout(() => navigate('#/nas?tab=system&go=engine'), 0)
      return loading
    }
    if (tab === 'shares' || tab === 'users') {
      if (!files) return loading
      return (
        <div className="space-y-6">
          <Setup command={files.setup} />
          {tab === 'shares' ? <Shares s={files} /> : <Users s={files} />}
          {tab === 'users' && <SsoApps s={files} />}
        </div>
      )
    }
    if (tab === 'backup') {
      // old address: backup has moved under Files
      setTimeout(() => navigate('#/files?place=backup'), 0)
      return loading
    }
    if (!layout) return loading
    if (tab === 'snaps') {
      // snapshots have moved into each storage pool's page
      const to = pool ?? layout.pools.find((p) => !p.system && p.fs === 'btrfs')?.id
      setTimeout(() => navigate(`#/nas?tab=pools${to ? `&pool=${encodeURIComponent(to)}` : ''}`), 0)
      return loading
    }
    if (!layout.disks.length) return <EmptyState title={t`No drives found`} />
    return tab === 'pools' ? <Pools layout={layout} /> : <Disks layout={layout} />
  }

  if (tab === 'pools' && layout && pool && (netOpen || layout.pools.some((p) => p.id === pool)))
    return (
      <main className="page pb-16">
        <Pools layout={layout} page={pool} />
      </main>
    )

  if (phone && !inside) {
    const warm = Math.max(0, ...(layout?.disks ?? []).map((d) => d.temp ?? 0))
    const free = (layout?.pools ?? []).reduce((a, p) => a + (p.mount ? p.free : 0), 0)
    const rows = [
      { id: 'pools', icon: ICON.layers, value: layout && t`${disk(free)} free` },
      { id: 'disks', icon: ICON.disk, value: layout && `${t`${layout.disks.length} drives`}${warm ? ` · ${t`Max ${warm}°C`}` : ''}` },
      { id: 'shares', icon: ICON.folder, value: files && files.shares.length + files.manual.length },
    ] as const
    return (
      <main className="page pb-16">
        <PageHead title={t`Storage`} />
        <nav aria-label={t`Storage`} className="mt-4">
          {rows.map((r) => (
            <NavRow key={r.id} icon={r.icon} name={NAMES[r.id]} value={'value' in r ? r.value : undefined} href={`#/nas?tab=${r.id}`} />
          ))}
        </nav>
      </main>
    )
  }

  return (
    <main className="page pb-16">
      {tab !== 'system' && <CheckupBack className="mt-2 md:mt-6" />}
      <PageHead title={phone ? (tab === 'system' && SECTION_NAME[section as SectionId]) || NAMES[tab] : storage ? t`Storage` : tab === 'users' || tab === 'system' ? t`System` : NAMES[tab]}>
        {tab === 'system' && !phone && <PowerButtons />}
      </PageHead>
      {storage && (
        <div className="mt-6 max-md:hidden">
          <Tabs
            label={t`Storage`}
            value={tab}
            onChange={setTab}
            items={[
              { id: 'pools', name: NAMES.pools, count: layout?.pools.length },
              { id: 'disks', name: NAMES.disks, count: layout?.disks.length },
              { id: 'shares', name: NAMES.shares, count: files && files.shares.length + files.manual.length },
            ]}
          />
        </div>
      )}
      {(tab === 'system' || tab === 'users') && <SystemTabs at={tab} />}
      <div className={cn('mt-4 md:mt-6', ['shares', 'users', 'backup'].includes(tab) && UNDER_TITLE)}>{body()}</div>
    </main>
  )
}
