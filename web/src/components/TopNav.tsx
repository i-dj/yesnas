import { useCan, type Need } from '../api/access'
import { Tidy } from '../api/place'
import { useRef, useState } from 'react'
import { account, signOut } from '../api/auth'
import { home } from '../api/files'
import { host, tasks } from '../api/live'
import { uploading } from '../api/upload'
import { isRunning, useRunning } from '../api/tasks'
import { appById, type AppId } from '../lib/apps'
import { cn } from '../lib/cn'
import { confirm } from '../lib/confirm'
import { openPalette } from '../lib/palette'
import { navigate, useQueryParam, type Route } from '../lib/router'
import { useStore } from '../lib/store'
import { toast } from '../lib/toast'
import { Avatar } from './Avatar'
import { Icon } from './Icon'
import { ICON } from './icons'
import { Popover, SideMenu } from './overlay'
import { PrefRows } from './Prefs'
import { pctText, TaskBar } from './TaskBar'
import { pausedText, TaskPause } from './TaskControls'
import { Kbd } from './ui'
import { t } from '../lib/i18n'

/** The three pages under Storage; other nas pages are each a top-level nav item */
const STORAGE = ['pools', 'disks', 'shares', 'backup', 'snaps']

/** Top bar primary nav; tab tells apart the items within one page */
const LINKS: { name: string; href: string; route: Route; tab?: string; icon: string; need?: Need }[] = [
  { name: t`Overview`, href: '#/', route: 'home', icon: 'M4 11l8-7 8 7v9h-5.5v-6h-5v6H4z', need: 'home' },
  { name: t`Storage`, href: '#/nas', route: 'nas', tab: 'storage', icon: appById('nas').icon, need: 'storage' },
  { name: t`Files`, href: '#/files', route: 'files', icon: appById('files').icon, need: 'files' },
  { name: t`Apps`, href: '#/apps', route: 'apps', icon: appById('docker').icon, need: 'apps' },
  { name: t`Virtual machines`, href: '#/vm', route: 'vm', icon: appById('vm').icon, need: 'vm' },
  { name: t`Terminal`, href: '#/terminal', route: 'terminal', icon: appById('term').icon, need: 'terminal' },
  { name: t`System`, href: '#/tasks', route: 'nas', tab: 'system', icon: appById('settings').icon, need: 'system' },
]

/** Which item is current */
function useCurrent(route: Route) {
  const tab = useQueryParam('tab')
  // Users, background tasks, logs and settings are all under "System"
  const inSystem = route === 'tasks' || route === 'logs'
  const at = inSystem ? 'nas' : route
  const group = inSystem ? 'system' : route !== 'nas' ? undefined : !tab || STORAGE.includes(tab) ? 'storage' : ['users', 'engine'].includes(tab) ? 'system' : tab
  return (l: (typeof LINKS)[number]) => l.route === at && l.tab === group
}

const TOOLS: { name: string; id: AppId }[] = [
  { name: t`Users`, id: 'users' },
  { name: t`Tasks`, id: 'tasks' },
  { name: t`Logs`, id: 'logs' },
]

const leave = async () => {
  if (await confirm({ title: t`Sign out?`, confirmText: t`Sign out` })) {
    if (!(await signOut())) toast.error(t`Couldn't sign out. Can't connect to the server`)
  }
}

/** Mobile menu: destinations on top, tools and account at the bottom within thumb reach */
function MobileMenu({ route, me, avatar, open, onClose }: { route: Route; me: string; avatar?: string; open: boolean; onClose: () => void }) {
  const current = useCurrent(route)
  const can = useCan()
  const h = useStore(host)
  const dot = can('system') && h?.update ? (h.required ? 'bg-orange-300' : 'bg-accent') : ''
  const link = 'flex h-10 items-center text-[15px] text-sub active:opacity-50'
  return (
    <SideMenu open={open} onClose={onClose}>
      <a href="#/me" onClick={onClose} className="flex shrink-0 items-center gap-3.5 border-b border-edge px-6 pt-[calc(1.5rem+env(safe-area-inset-top))] pb-5 active:opacity-60">
        <Avatar value={avatar} name={me} className="size-11 text-base" />
        <span className="min-w-0">
          <span className="block truncate text-[17px] font-semibold">{me}</span>
          <span className="mt-0.5 block text-[13px] text-sub">{t`View account`}</span>
        </span>
      </a>
      <nav aria-label={t`Main navigation`} className="px-3 py-3">
        {LINKS.filter((l) => can(l.need)).map((l) => {
          const on = current(l)
          return (
            <a
              key={l.name}
              href={l.tab === 'system' ? '#/nas?tab=system' : l.href}
              onClick={onClose}
              aria-current={on ? 'page' : undefined}
              className={cn('flex h-12 items-center gap-4 rounded-[10px] px-3 text-base active:opacity-60', on ? 'bg-tint/[0.06] font-semibold text-ink' : 'text-ink/80')}
            >
              <Icon d={l.icon} size={21} stroke={1.5} className={cn('shrink-0', on ? 'text-accent' : 'text-sub')} />
              {l.name}
              {l.tab === 'system' && dot && <span role="img" aria-label={t`Update available`} className={cn('ml-auto size-2 rounded-full', dot)} />}
            </a>
          )
        })}
      </nav>
      <div className="mx-6 border-t border-edge" />
      <nav aria-label={t`Tools`} className="px-6 pt-2">
        {TOOLS.filter((l) => can(appById(l.id).need)).map((l) => (
          <a key={l.id} href={appById(l.id).href} onClick={onClose} className={link}>
            {l.name}
          </a>
        ))}
        <button type="button" className={link} onClick={() => (onClose(), void leave())}>
          {t`Sign out`}
        </button>
      </nav>
      <div className="mt-auto px-6 pt-6 pb-[calc(1.25rem+env(safe-area-inset-bottom))]">
        <PrefRows className="-mx-2.5 [&>div]:h-11 [&>div]:text-[14px] [&>div]:text-sub" />
        {h?.version && <div className="mt-2 font-mono text-[11px] text-mute">YesNAS {h.version}</div>}
      </div>
    </SideMenu>
  )
}

/** Where the top-left back button goes on mobile: a folder goes up one level, settings and VMs go back to the list, everything else goes home */
function useBack(route: Route) {
  const tab = useQueryParam('tab')
  const id = useQueryParam('id')
  const path = useQueryParam('path')
  const place = useQueryParam('place')
  const go = useQueryParam('go')
  const h = useStore(home)
  const places = h?.places ?? []
  const shared = h?.shared ?? []
  if (route === 'nas' && tab && STORAGE.includes(tab)) return '#/nas'
  if (route === 'nas' && tab === 'system' && go) return '#/nas?tab=system'
  if (route === 'vm' && id) return '#/vm'
  if (route === 'files' && path) {
    const up = path.slice(0, path.lastIndexOf('/'))
    // The top of a storage pool goes back to the storage list, the top of a shared folder goes back to shared folders
    if (places.some((p) => p.path === path)) return '#/files?place=storage'
    if (shared.some((e) => e.path === path)) return '#/files?place=shared'
    return !up ? '#/files' : `#/files?path=${encodeURIComponent(up).replaceAll('%2F', '/')}`
  }
  if (route === 'files' && place) return '#/files'
  return '#/'
}

export function TopNav({ route }: { route: Route }) {
  const acc = useStore(account)
  const me = acc?.name ?? ''
  const back = useBack(route)
  const h = useStore(host)
  const version = h?.version
  const current = useCurrent(route)
  const can = useCan()
  const update = can('system') ? h?.update : '' // only tell those who can manage the system
  const [menu, setMenu] = useState(false)
  const deeper = route !== 'home' && back !== '#/'
  const dot = update ? (h?.required ? 'bg-orange-300' : 'bg-accent') : ''
  const pad = 'flex size-9 items-center justify-center rounded-[10px] bg-card active:opacity-60 md:hidden'
  return (
    <header className="sticky top-0 z-40 border-b border-nav-line bg-nav text-nav-fg max-md:border-transparent">
      <div className="page grid min-h-14 grid-cols-[auto_1fr_auto] items-center gap-6 md:gap-4 lg:gap-8">
        <div className="flex shrink-0 items-center justify-self-start">
          {deeper ? (
            <a href={back} aria-label={t`Back`} className={pad}>
              <Icon d="M15 5l-7 7 7 7" size={20} stroke={1.7} />
            </a>
          ) : (
            <button type="button" aria-label={t`Open menu`} aria-expanded={menu} onClick={() => setMenu(true)} className={cn(pad, 'relative')}>
              <Icon d="M5 9h14M5 15h9" size={20} stroke={1.7} />
              {dot && <span aria-hidden="true" className={cn('absolute top-1.5 right-1.5 size-2 rounded-full ring-2 ring-card', dot)} />}
            </button>
          )}
          <a href={update ? '#/nas?tab=system&go=update' : '#/'} aria-label={update ? t`YesNAS ${update} available` : 'YesNAS'} className="flex items-center gap-2.5 max-md:hidden">
            <img src="/brand/logo.svg" alt="" className="hidden size-7 md:block" />
            {/* keep only the icon in small windows to leave room for the nav */}
            <span className="flex flex-col leading-none md:max-[860px]:hidden">
              <span className="text-sm font-semibold tracking-wide">YesNAS</span>
              {version && (
                <span className="mt-1 font-mono text-[10px] text-nav-sub max-md:hidden">
                  {version}
                  {update && <span className={cn('font-sans', h?.required ? 'text-orange-300' : 'text-accent')}> · {h?.required ? t`Update required` : t`Update available`}</span>}
                </span>
              )}
            </span>
          </a>
        </div>

        <nav aria-label={t`Main navigation`} className="invisible flex min-w-0 items-center overflow-x-auto lg:gap-1 [scrollbar-width:none] md:visible">
          {LINKS.filter((l) => can(l.need)).map((l) => {
            const on = current(l)
            return (
              <a
                key={l.name}
                href={l.href}
                aria-current={on ? 'page' : undefined}
                className={cn(
                  'flex h-8 items-center rounded-md px-2 text-[13px] lg:px-3 whitespace-nowrap transition-colors',
                  on ? 'bg-nav-chip font-medium text-nav-fg' : 'text-nav-sub hover:bg-tint/[0.04] hover:text-nav-fg',
                )}
              >
                {l.name}
              </a>
            )
          })}
        </nav>

        <div className="flex items-center gap-1 justify-self-end max-md:gap-2">
          <button
            type="button"
            onClick={openPalette}
            aria-label={t`Search (⌘K)`}
            className="group flex h-8 items-center gap-2 rounded-md px-2 text-nav-sub transition-colors hover:bg-nav-chip hover:text-nav-fg max-md:size-9 max-md:justify-center max-md:rounded-[10px] max-md:bg-card max-md:px-0 max-md:text-nav-fg max-md:active:opacity-60"
          >
            <Icon d={ICON.search} size={16} stroke={1.8} className="max-md:size-[19px] max-md:[stroke-width:1.7]" />
            <span className="hidden xl:flex">
              <Kbd>⌘K</Kbd>
            </span>
          </button>
          <TaskChip />
          <button type="button" aria-label={t`Open menu`} onClick={() => setMenu(true)} className="ml-2 rounded-full active:opacity-60 md:hidden">
            <Avatar value={acc?.avatar} name={me} className="size-9 text-sm" />
          </button>
          <MobileMenu route={route} me={me} avatar={acc?.avatar} open={menu} onClose={() => setMenu(false)} />
          <span className="contents max-md:hidden">
            <AccountMenu me={me} avatar={acc?.avatar} />
          </span>
        </div>
      </div>
    </header>
  )
}

/** Top-right avatar menu: own pages, theme and language, sign out */
function AccountMenu({ me, avatar }: { me: string; avatar?: string }) {
  const [open, setOpen] = useState(false)
  const anchor = useRef<HTMLSpanElement>(null)
  const item = 'flex h-9 w-full items-center gap-2.5 rounded-md px-2.5 text-left text-[13px] text-ink transition-colors hover:bg-tint/[0.06]'
  return (
    <span ref={anchor} className="inline-flex">
      <button
        type="button"
        aria-label={t`Account and system menu`}
        aria-haspopup="menu"
        aria-expanded={open}
        onClick={() => setOpen((o) => !o)}
        className="ml-1.5 flex size-7 items-center justify-center rounded-full text-xs transition-shadow hover:ring-2 hover:ring-nav-btn aria-expanded:ring-2 aria-expanded:ring-nav-btn"
      >
        <Avatar value={avatar} name={me} className="size-7" />
      </button>
      <Popover open={open} onClose={() => setOpen(false)} anchor={anchor} align="end" width={232}>
        <div role="menu" aria-label={t`Account and system menu`}>
          <button type="button" role="menuitem" className={item} onClick={() => (setOpen(false), navigate('#/me'))}>
            <Icon d={ICON.user} size={15} stroke={1.7} className="text-sub" />
            <span className="flex-1 truncate">{me}</span>
          </button>
          <div className="my-1 h-px bg-edge" />
          <PrefRows />
          <div className="my-1 h-px bg-edge" />
          <button type="button" role="menuitem" className={item} onClick={() => (setOpen(false), void leave())}>
            <Icon d={ICON.logout} size={15} stroke={1.7} className="text-sub" />
            <span className="flex-1 truncate">{t`Sign out`}</span>
          </button>
        </div>
      </Popover>
    </span>
  )
}

/** Background tasks: count badge + popover list */
function TaskChip() {
  const [open, setOpen] = useState(false)
  const anchor = useRef<HTMLButtonElement>(null)
  // the badge only needs the count; subscribe to the progress list only when it is open
  const going = useRunning()
  const can = useCan()
  return (
    <>
      <button
        ref={anchor}
        type="button"
        onClick={() => setOpen((o) => !o)}
        aria-expanded={open}
        aria-label={t`${going} background tasks running`}
        className={cn(
          'flex h-7 items-center gap-1.5 rounded-md bg-nav-chip px-2.5 font-mono text-xs transition-colors hover:bg-nav-btn max-md:h-11 max-md:bg-transparent! max-md:text-[13px]',
          open && 'bg-nav-btn',
          !going && 'max-md:hidden',
        )}
      >
        <span className={cn('size-1.5 rounded-full', going ? 'animate-pulse bg-accent' : 'bg-nav-sub')} />
        {going}
      </button>
      <Popover open={open} onClose={() => setOpen(false)} anchor={anchor} width={360} className="p-0">
        <div className="flex items-center justify-between border-b border-edge px-4 py-3">
          <span className="text-sm font-semibold">{t`Background tasks`}</span>
          <span className="font-mono text-xs text-sub">{t`${going} running`}</span>
        </div>
        <div className="max-h-[360px] overflow-y-auto py-1">
          <TaskRows />
        </div>
        {can('system') && (
          <a href="#/tasks" onClick={() => setOpen(false)} className="block border-t border-edge px-4 py-2.5 text-center text-[13px] text-sub hover:text-ink">
            {t`View all`}
          </a>
        )}
      </Popover>
    </>
  )
}

function TaskRows() {
  const up = useStore(uploading)
  // Without system permission you only see your own tasks; only uploads running in this page can be paused
  const can = useCan()
  const rows = useStore(tasks)?.filter(isRunning) ?? []
  if (!rows.length) return <p className="px-4 py-8 text-center text-sm text-sub">{t`No tasks in progress`}</p>
  return rows.map((t) => (
    <div key={t.id} className="px-4 py-2.5">
      <div className="flex items-center gap-1">
        <span className="min-w-0 flex-1 truncate text-[13px]">{t.name}</span>
        <span className="shrink-0 font-mono text-[11px] text-sub">{pctText(t)}</span>
        <span className="-my-1.5 -mr-2 empty:hidden">{(can('system') || up[t.ref ?? '']) && <TaskPause task={t} />}</span>
      </div>
      <TaskBar task={t} className="mt-1.5" />
      <div className="mt-1 truncate text-[11px] text-mute">
        <Tidy text={[pausedText(t, up), t.detail].filter(Boolean).join(' · ')} />
      </div>
    </div>
  ))
}
