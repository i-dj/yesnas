import { useCan } from '../../api/access'
import { PoolsIcon } from '../nas/DriveShape'
import { useState } from 'react'
import { openWeb, webPort } from '../../api/docker'
import { containers } from '../../api/live'
import type { Container } from '../../api/types'
import { Icon } from '../../components/Icon'
import { ICON } from '../../components/icons'
import { Button, Dot } from '../../components/ui'
import { favs, keepFavs, MAX_FAV, stackKey, toggleFav, type FavKey } from '../../lib/launcher'
import { APPS, READY } from '../../lib/apps'
import { projectIcon } from '../../lib/catalog'
import { cn } from '../../lib/cn'
import { usePhone } from '../../lib/device'
import { useStore } from '../../lib/store'
import { AppIcon } from '../apps/AppIcon'
import { t } from '../../lib/i18n'

type Tile = { key: FavKey; kind: 'sys' | 'stack'; name: string; meta: string; href: string; icon?: string; dot?: 'ok' | 'warn' | 'bad' | 'accent' | 'mute'; onOpen?: () => void }

const isOn = (c: Container) => c.state === 'running'

/** One tile per Compose project or standalone container; opens the web page if it has a web port, otherwise its details */
function projectTile(name: string, list: Container[]): Tile {
  const on = list.filter(isOn)
  const port = on.map(webPort).find(Boolean)
  return {
    key: stackKey(name),
    kind: 'stack',
    name,
    icon: projectIcon(list),
    meta: !on.length ? t`Stopped` : on.length < list.length ? t`${on.length} / ${list.length} running` : port ? t`Web :${port}` : t`Running`,
    dot: !on.length ? 'mute' : on.length < list.length ? 'warn' : 'ok',
    href: list[0]?.project ? `#/apps?stack=${encodeURIComponent(name)}` : `#/apps?id=${list[0]?.id ?? ''}`,
    onOpen: port ? () => openWeb(port) : undefined,
  }
}

/** Quick menu: system apps + Compose projects and containers on the server */
export function AppTiles() {
  const fav = useStore(favs)
  const phone = usePhone()
  const [editing, setEditing] = useState(false)
  const can = useCan()
  // Without access to Apps there are no containers here, not even ones this browser still remembers
  const apps = can('apps')
  const known = useStore(containers)
  const cts = apps ? known : []
  const on = cts?.filter(isOn).length ?? 0

  const tiles: Tile[] = [
    ...APPS.filter((a) => READY.includes(a.id) && can(a.need)).map((a): Tile => ({
      key: a.id,
      kind: 'sys',
      name: a.name,
      icon: a.icon,
      href: a.href,
      meta: a.id === 'docker' && cts ? t`${on} / ${cts.length} running` : a.meta,
      dot: a.id === 'docker' && cts ? (on ? 'ok' : 'mute') : undefined,
    })),
    ...Object.entries(Object.groupBy(cts ?? [], (c) => c.project ?? c.name)).map(([name, list]) => projectTile(name, list!)),
  ]
  // Deleted projects may still be remembered in the quick menu; do not show or count them
  const shown = fav.map((k) => tiles.find((t) => t.key === k)).filter((t) => t != null)
  // Until containers are read, their places in the quick menu are reserved and filled in place once read, so the content below is not pushed down
  const waiting = cts ? 0 : fav.length - shown.length
  const full = shown.length + waiting >= MAX_FAV
  const groups = editing
    ? [
        { name: t`System@menu`, list: tiles.filter((t) => t.kind === 'sys') },
        { name: t`Docker containers`, list: tiles.filter((t) => t.kind === 'stack') },
      ].filter((g) => g.list.length)
    : [{ name: '', list: shown }]
  const toggle = (key: FavKey) => {
    if (!apps || cts?.length) keepFavs(tiles.map((t) => t.key))
    toggleFav(key)
  }

  return (
    <>
      {/* On a desktop the section has no title: the dashed tile adds, and with all slots used Edit shows on hover */}
      {(editing || phone) && (
        <div className="mt-8 mb-3 flex min-h-8 items-center justify-between">
          <h2 className="text-[15px] font-medium">{t`Shortcuts`}</h2>
          {editing ? (
            <Button size="sm" variant="primary" onClick={() => setEditing(false)}>
              {t`Done`}
            </Button>
          ) : (
            <button type="button" onClick={() => setEditing(true)} className="py-1 text-[13px] text-sub hover:text-ink">
              {t`Edit`}
            </button>
          )}
        </div>
      )}
      {editing && (
        <p className="-mt-0.5 mb-5 animate-fade-in text-[13px] text-sub">
          {t`Click to add or remove shortcuts, up to ${MAX_FAV}. ${shown.length} selected.`}
          {full && ` ${t`Remove one to add another.`}`}
        </p>
      )}
      <div className={cn('group/sc relative space-y-7', !editing && !phone && 'mt-8')}>
        {!editing && !phone && full && (
          <button
            type="button"
            onClick={() => setEditing(true)}
            className="absolute -top-6 right-0 py-0.5 text-xs text-sub opacity-0 transition-opacity group-hover/sc:opacity-100 hover:text-ink focus-visible:opacity-100"
          >
            {t`Edit`}
          </button>
        )}
        {groups.map((g) => (
          <div key={g.name}>
            {g.name && (
              <h3 className="mb-3 text-sm font-medium">
                {g.name} <span className="ml-1 text-[13px] font-normal text-sub">{g.list.length}</span>
              </h3>
            )}
            <section
              className={cn(
                'grid gap-2',
                !editing
                  ? 'grid-cols-4 gap-x-1 gap-y-3 md:grid-cols-[repeat(auto-fill,minmax(200px,1fr))] md:gap-3'
                  : 'grid-cols-[repeat(auto-fill,minmax(150px,1fr))] md:grid-cols-[repeat(auto-fill,minmax(200px,1fr))] md:gap-3',
              )}
            >
              {g.list.map((t) => {
                const on = fav.includes(t.key)
                const cls = 'group flex h-16 items-center gap-3.5 rounded-lg border border-edge bg-card px-4 text-left transition-colors hover:border-dash hover:bg-hover'
                const body = (
                  <>
                    {t.kind === 'stack' ? (
                      <AppIcon key={t.icon} slug={t.icon} name={t.name} size={34} />
                    ) : (
                      <span className="flex size-[34px] shrink-0 items-center justify-center rounded-md bg-field text-ink-2">
                        {t.key === 'nas' ? <PoolsIcon size={16} stroke={1.7} /> : <Icon d={t.icon!} size={16} stroke={1.7} />}
                      </span>
                    )}
                    <span className="min-w-0 flex-1">
                      <span className="block truncate text-[13px] leading-[18px] font-medium">{t.name}</span>
                      <span className="mt-1 flex items-center gap-1.5 text-xs leading-4 text-sub">
                        {t.dot && <Dot tone={t.dot} />}
                        <span className="truncate">{t.meta}</span>
                      </span>
                    </span>
                    {!editing && t.onOpen && <Icon d={ICON.external} size={13} stroke={1.8} className="shrink-0 text-mute opacity-0 transition-opacity group-hover:opacity-100" />}
                  </>
                )
                if (!editing && phone)
                  return (
                    <a key={t.key} href={t.href} onClick={t.onOpen && ((e) => (e.preventDefault(), t.onOpen!()))} className="flex min-w-0 flex-col items-center gap-2 py-2.5 active:opacity-50">
                      <span className="flex size-9 items-center justify-center">
                        {t.kind === 'stack' ? (
                          <AppIcon key={t.icon} slug={t.icon} name={t.name} size={32} />
                        ) : t.key === 'nas' ? (
                          <PoolsIcon size={27} stroke={1.2} />
                        ) : (
                          <Icon d={t.icon!} size={27} stroke={1.2} />
                        )}
                      </span>
                      <span className="w-full truncate text-center text-xs text-sub">{t.name}</span>
                    </a>
                  )
                if (!editing)
                  return (
                    <a key={t.key} href={t.href} onClick={t.onOpen && ((e) => (e.preventDefault(), t.onOpen!()))} title={`${t.name} · ${t.meta}`} className={cls}>
                      {body}
                    </a>
                  )
                return (
                  <button
                    key={t.key}
                    type="button"
                    onClick={() => toggle(t.key)}
                    aria-pressed={on}
                    disabled={full && !on}
                    className={cn(cls, !on && 'opacity-55', full && !on && 'pointer-events-none opacity-30')}
                  >
                    {body}
                    <span aria-hidden="true" className={cn('flex size-[18px] shrink-0 items-center justify-center rounded-full border-[1.5px] text-canvas', on ? 'border-ink bg-ink' : 'border-dash')}>
                      {on && <Icon d={ICON.check} size={10} stroke={3.2} />}
                    </span>
                  </button>
                )
              })}
              {!editing && Array.from({ length: waiting }, (_, i) => <div key={`wait${i}`} aria-hidden="true" className={phone ? 'h-[78px]' : 'h-16 rounded-lg border border-edge bg-card'} />)}
              {!editing && !phone && !full && (
                <button
                  type="button"
                  onClick={() => setEditing(true)}
                  className="h-16 rounded-lg border border-dashed border-dash text-[13px] text-sub transition-colors hover:border-sub hover:text-ink"
                >
                  {t`+ Add shortcut`}
                </button>
              )}
            </section>
          </div>
        ))}
      </div>
    </>
  )
}
