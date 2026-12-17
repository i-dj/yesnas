import { dayStart } from '../../lib/clock'
import { Tidy, tidy } from '../../api/place'
import { useEffect, useState } from 'react'
import { backups } from '../../api/backups'
import { loadSharing, sharing } from '../../api/sharing'
import { loadSystem, system } from '../../api/system'
import { useCan } from '../../api/access'
import { vms } from '../../api/vms'
import { containers, events } from '../../api/live'
import type { SysEvent } from '../../api/types'
import { Icon } from '../../components/Icon'
import { NET_KINDS } from '../../api/mounts'
import { Dot } from '../../components/ui'
import { cn } from '../../lib/cn'
import { usePhone } from '../../lib/device'
import { hm, md, mdhm } from '../../lib/format'
import { request } from '../../lib/http'
import { usePoll } from '../../lib/hooks'
import { useStore } from '../../lib/store'
import { isEn, t } from '../../lib/i18n'
import { CardHead, ICON_BOX, PANEL, PILL } from './CardHead'

const EVENT_TONE: Record<SysEvent['level'], 'ok' | 'warn' | 'mute' | 'bad'> = { ok: 'ok', warn: 'warn', info: 'mute', error: 'bad' }

/** What is running: containers first, then virtual machines, backups, file sharing and SSH */
export function Activity() {
  return <ServiceCard />
}

const CONTAINER = 'M12 3l8 4.5v9L12 21l-8-4.5v-9zM4 7.5l8 4.5 8-4.5M12 12v9'
const VM = 'M3 5h18v10H3zM8 19h8M12 15v4'
const BACKUP = 'M20 12a8 8 0 1 1-2.4-5.7M20 4v5h-5'
const FOLDER = 'M3 7h7l2 2h9v10H3z'
const UPLOAD = 'M12 16V5M7 9.5l5-5 5 5M5 19h14'
const TERMINAL = 'M4 5h16v14H4zM7.5 9.5l3 2.5-3 2.5M13 15h4'

/** sub: what it is, or where it listens */
type Service = { id: string; name: string; sub: string; icon: string; tone: 'ok' | 'warn' | 'mute' | 'bad'; text: string; href: string }

/** Whether the things the NAS runs are on: virtual machines, backups, file sharing (SMB, NFS, FTP) and SSH */

function ServiceCard() {
  const phone = usePhone()
  const can = useCan()
  const cts = useStore(containers)
  const vm = useStore(vms)
  const bk = useStore(backups)
  const share = useStore(sharing)
  const sys = useStore(system)
  usePoll(() => void Promise.all([loadSharing(), loadSystem()]), 60_000)
  const files = '#/nas?tab=system&go=files'
  const off = t`Off@service`
  const missing = t`Not installed@service`
  const failed = bk.filter((b) => b.dests.some((d) => d.state === 'fail')).length
  const on = vm?.filter((v) => v.state === 'running').length ?? 0
  const running = cts?.filter((c) => c.state === 'running').length ?? 0
  const list: Service[] = [
    // On phones container status is already shown at the top
    ...(phone || !cts || !can('apps')
      ? []
      : [
          {
            id: 'containers',
            name: t`Containers`,
            sub: 'Docker',
            icon: CONTAINER,
            href: '#/apps',
            tone: running ? 'ok' : 'mute',
            text: cts.length ? t`${running} / ${cts.length} running` : t`None yet`,
          } satisfies Service,
        ]),
    ...(can('vm')
      ? [
          {
            id: 'vm',
            name: t`Virtual machines`,
            sub: 'KVM',
            icon: VM,
            href: '#/vm',
            tone: on ? 'ok' : 'mute',
            text: !vm?.length ? t`None yet` : on ? t`${on} / ${vm.length} running` : t`Stopped@service`,
          } satisfies Service,
        ]
      : []),
    {
      id: 'backup',
      name: t`Auto backup@service`,
      sub: t`Files and folders`,
      icon: BACKUP,
      href: '#/files?place=backup',
      tone: !bk.length ? 'mute' : failed ? 'bad' : 'ok',
      text: !bk.length ? t`Not set up` : failed ? t`${failed} failed@count` : t('jobs', bk.length),
    },
    ...(['smb', 'nfs'] as const).map((k): Service => ({
      id: k,
      name: k.toUpperCase(),
      sub: NET_KINDS[k].desc,
      icon: FOLDER,
      href: files,
      tone: share?.service[k] ? 'ok' : 'mute',
      text: !share ? '' : !share.service.installed ? missing : share.service[k] ? t`Running@service` : off,
    })),
    {
      id: 'ftp',
      name: 'FTP',
      sub: sys?.ftp.on ? t`Port ${sys.ftp.port}` : t`File transfer`,
      icon: UPLOAD,
      href: files,
      tone: sys?.ftp.on ? 'ok' : 'mute',
      text: !sys ? '' : !sys.ftp.installed ? missing : sys.ftp.on ? t`Running@service` : off,
    },
    {
      id: 'ssh',
      name: 'SSH',
      sub: sys?.ssh ? t`Port ${sys.sshPort}` : t`Remote login`,
      icon: TERMINAL,
      href: files,
      tone: sys?.ssh ? 'ok' : 'mute',
      text: !sys ? '' : sys.ssh ? t`Running@service` : off,
    },
  ]
  return (
    <div className={cn(PANEL, '@min-[820px]:col-span-2')}>
      <CardHead title={t`Services@status`} href="#/nas?tab=system" link={t`Settings@system`} />
      <ul className="flex flex-1 flex-col">
        {list.map((s) => (
          <li key={s.id} className="border-t border-edge">
            <a href={s.href} className="flex h-15 items-center gap-3 transition-opacity hover:opacity-80">
              <span className={cn(ICON_BOX, s.tone === 'ok' ? 'text-ok' : s.tone === 'bad' ? 'text-red-300' : 'text-sub')}>
                <Icon d={s.icon} size={17} stroke={1.6} />
              </span>
              <span className="min-w-0 flex-1">
                <span className="block truncate text-sm">{s.name}</span>
                <span className="mt-0.5 block truncate text-xs text-sub">{s.sub}</span>
              </span>
              {s.text && (
                <span className={PILL}>
                  <Dot tone={s.tone} />
                  {s.text}
                </span>
              )}
            </a>
          </li>
        ))}
      </ul>
    </div>
  )
}

/** Full text on hover: the time on one line, each sentence on its own line, reason and fix in a separate paragraph */
const sentences = (s: string) => s.replace(/([\u3002\uff01\uff1f\uff1b])(?=\S)/g, '$1\n').trim() // full-width sentence ends
const full = (e: SysEvent) => [mdhm(e.t), sentences(tidy(e.msg)), e.hint && `\n${sentences(tidy(e.hint))}`].filter(Boolean).join('\n')

const LATEST = 8

/**
 * The latest warnings and errors; refetch when new activity is pushed.
 * Beside the storage card it takes that card's height and shows as many whole rows as fit: the rest wrap into a second column, which is cut off. Below it, five.
 */
export function Warnings() {
  const live = useStore(events)
  const [list, setList] = useState<SysEvent[] | null>(null)
  const latest = live?.[0]?.id
  useEffect(() => {
    let on = true
    request<{ list: SysEvent[] }>(`/api/v1/events?level=warn,error&limit=${LATEST}`).then(
      (r) => on && setList(r.list ?? []),
      () => {},
    )
    return () => {
      on = false
    }
  }, [latest])
  const today = dayStart()
  if (list?.length === 0) return <p className="flex h-11 items-center text-[13px] text-sub">{t`No warnings or errors`}</p>
  return (
    <div className="relative flex-1">
      <ul className="flex flex-col @min-[820px]:absolute @min-[820px]:inset-0 @min-[820px]:flex-wrap @min-[820px]:overflow-hidden">
        {list?.map((e) => (
          <li
            key={e.id}
            className={cn(
              'flex max-h-14 w-full shrink-0 grow basis-11 animate-fade-in items-center gap-3 border-t border-edge text-sm first:border-t-0 @max-[820px]:nth-[n+6]:hidden',
              e.level === 'error' ? 'text-red-300' : 'text-ink-2',
            )}
            title={full(e)}
            data-tip-tone={EVENT_TONE[e.level]}
          >
            <Dot tone={EVENT_TONE[e.level]} />
            <span className="min-w-0 flex-1 truncate">
              <Tidy text={e.msg} />
            </span>
            <span className="shrink-0 text-xs text-sub tabular-nums">{e.t >= today ? hm(e.t) : isEn ? md(e.t) : mdhm(e.t).slice(0, 5)}</span>
          </li>
        ))}
      </ul>
    </div>
  )
}
