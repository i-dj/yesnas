import { containers, host } from '../../../api/live'
import { channelCount, notify } from '../../../api/notify'
import { remote } from '../../../api/remote'
import { power } from '../../../api/system'
import { Icon } from '../../../components/Icon'
import { NavRow } from '../../../components/NavRow'
import { usePhone } from '../../../lib/device'
import { ICON } from '../../../components/icons'
import { Button } from '../../../components/ui'
import { cn } from '../../../lib/cn'
import { useStore } from '../../../lib/store'
import { dur } from '../../../lib/format'
import { useMinute } from '../../../lib/hooks'
import { sharing } from '../../../api/sharing'
import { security } from '../../../api/security'
import type { Props } from './utils'
import { t } from '../../../lib/i18n'

export type SectionId = 'general' | 'network' | 'remote' | 'security' | 'protect' | 'files' | 'engine' | 'notify' | 'update' | 'power' | 'ai'

/** Page title on a phone */
export const SECTION_NAME: Record<SectionId, string> = {
  general: t`General`,
  network: t`Network`,
  remote: t`Remote access`,
  security: t`Access & security`,
  protect: t`Protection`,
  files: t`File services`,
  engine: 'Docker',
  notify: t`Notifications`,
  update: t`System update`,
  power: t`Power management`,
  ai: t`Smart recognition`,
}

type Tone = 'on' | 'off' | 'info' | 'warn'

const TONE: Record<Tone, string> = { on: 'bg-ok/10 text-ok', off: 'bg-field text-mute', info: 'bg-accent/10 text-accent', warn: 'bg-warn/15 text-orange-300' }

/** Overview: device info and power actions; each small block below is a miniature of a settings group, click to jump to it */
export function Summary({ s, onPick, active }: Props & { onPick: (id: SectionId) => void; active?: SectionId }) {
  const h = useStore(host)
  const n = useStore(notify)
  const r = useStore(remote)
  const share = useStore(sharing)
  const guard = useStore(security)
  const tn = r?.tunnel
  const phone = usePhone()
  useMinute()
  const u = s.updates
  const channels = n ? channelCount(n) : 0
  // Only hardware under the title; the system version goes to the "System version" status block, and uptime becomes a status next to the title
  const name = h?.name ?? ''
  const up = h ? dur(Date.now() - h.bootAt) : ''
  const cpu = h?.cpu
    .replace(/\((R|TM)\)|\bCPU\b|\d+th Gen|@.*$/g, '')
    .replace(/\s+/g, ' ')
    .trim()
  const hw = [s.model, cpu, h && `${Math.ceil(h.memTotal)} GB`].filter(Boolean).join(' · ')

  const out: { value: string; tone: Tone } =
    tn?.state === 'on'
      ? { value: 'Tailscale', tone: 'on' }
      : tn?.on
        ? { value: tn.state === 'login' ? t`Sign-in required` : tn.state === 'starting' ? t`Connecting…` : t`Not connected`, tone: 'warn' }
        : r?.ddns.enabled
          ? { value: 'DDNS', tone: 'on' }
          : { value: t`Off`, tone: 'off' }

  const cts = useStore(containers)
  const live = cts?.filter((c) => c.state === 'running').length ?? 0
  const net = s.ifaces[0]
  const services = [share?.service.smb && 'SMB', share?.service.nfs && 'NFS'].filter(Boolean).join(t`, `)
  const items: { id: SectionId; icon: string; label: string; value: string; tone: Tone }[] = [
    { id: 'general', icon: ICON.gear, label: SECTION_NAME.general, value: `${s.timezone.split('/').pop()!.replace(/_/g, ' ')} · ${s.ntp ? t`Auto time` : t`Manual time`}`, tone: s.ntp ? 'on' : 'warn' },
    { id: 'network', icon: ICON.globe, label: SECTION_NAME.network, value: net?.ip || t`Not connected`, tone: net?.ip ? 'on' : 'warn' },
    { id: 'remote', icon: ICON.cloud, label: SECTION_NAME.remote, value: out.value + (r?.upnp.on ? ' · UPnP' : ''), tone: out.tone },
    { id: 'security', icon: ICON.shield, label: SECTION_NAME.security, value: s.ssh ? t`SSH on` : s.web.force ? t`Require HTTPS` : t`HTTPS not required`, tone: s.web.force && !s.ssh ? 'on' : 'warn' },
    {
      id: 'protect',
      icon: ICON.lock,
      label: SECTION_NAME.protect,
      value: guard?.incidents.some((i) => !i.done) ? t`Possible ransomware` : guard?.check ? t`Score ${guard.check.score}` : guard?.ransom ? t`Ransomware protection on` : t`No checkup yet`,
      tone: guard?.incidents.some((i) => !i.done) ? 'warn' : guard?.ransom && (guard.check?.score ?? 100) >= 90 ? 'on' : 'warn',
    },
    { id: 'files', icon: ICON.folder, label: SECTION_NAME.files, value: services || t`Off`, tone: services ? 'on' : 'off' },
    { id: 'engine', icon: ICON.box, label: SECTION_NAME.engine, value: cts ? t`${live} of ${cts.length} running` : 'Docker', tone: live ? 'on' : 'off' },
    { id: 'notify', icon: ICON.alert, label: SECTION_NAME.notify, value: channels ? t`${channels} channels` : t`Not set up`, tone: channels ? 'on' : 'warn' },
    {
      id: 'update',
      icon: ICON.download,
      label: SECTION_NAME.update,
      value: s.release.latest ? t`YesNAS ${s.release.latest.version} available` : u.running ? t`Installing` : u.reboot ? t`Restart to finish updating` : u.packages.length ? t`${u.packages.length} updates available` : t`Up to date`,
      tone: s.release.latest || u.running || u.reboot || u.packages.length ? 'info' : 'on',
    },
    { id: 'power', icon: ICON.bolt, label: SECTION_NAME.power, value: t`No UPS connected`, tone: 'off' },
  ]

  if (phone)
    return (
      <div>
        <p className="text-[15px] leading-6 text-sub">
          {name} · {t`Running for ${up}`}
          <br />
          {hw}
        </p>
        <nav aria-label={t`System`} className="mt-4">
          {[...items, { id: 'ai' as const, icon: ICON.search, value: '', tone: 'on' as Tone }].map((it) => (
            <NavRow key={it.id} icon={it.icon} name={SECTION_NAME[it.id]} value={it.value} href={`#/nas?tab=system&go=${it.id}`} />
          ))}
        </nav>
        <div className="mt-6 grid grid-cols-2 gap-3">
          <Button className="h-12! text-[15px]!" onClick={() => void power('reboot')}>
            {t`Restart`}
          </Button>
          <Button className="h-12! text-[15px]!" onClick={() => void power('shutdown')}>
            {t`Shut down`}
          </Button>
        </div>
      </div>
    )

  // On a computer: the menu on the left; device and power actions are at the top of "General"
  return (
    <aside className="card md:sticky md:top-20">
      <nav aria-label={t`Settings@system`} className="p-2">
        {[...items, { id: 'ai' as const, icon: ICON.search, label: SECTION_NAME.ai, value: '', tone: 'off' as Tone }].map((it) => (
          <button
            key={it.id}
            type="button"
            aria-current={active === it.id ? 'page' : undefined}
            onClick={() => onPick(it.id)}
            className={cn('flex w-full min-w-0 items-center gap-3 rounded-lg px-2.5 py-2 text-left transition-colors', active === it.id ? 'bg-tint/[0.07]' : 'hover:bg-tint/[0.035]')}
          >
            <span className={cn('flex size-7 shrink-0 items-center justify-center rounded-md', TONE[it.tone])}>
              <Icon d={it.icon} size={15} stroke={1.7} />
            </span>
            <span className="min-w-0 flex-1">
              <span className={cn('block truncate text-[13px]', active === it.id ? 'font-medium text-ink' : 'text-ink-2')}>{it.label}</span>
              {it.value && <span className="block truncate text-xs text-sub">{it.value}</span>}
            </span>
          </button>
        ))}
      </nav>
    </aside>
  )
}
