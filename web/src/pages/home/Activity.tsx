import { dayStart } from '../../lib/clock'
import { Tidy, tidy } from '../../api/place'
import { useEffect, useState, type ReactNode } from 'react'
import { statusOf } from '../../api/docker'
import { NET_KINDS, netMounts } from '../../api/mounts'
import { containers, containerUsage, events, volumes } from '../../api/live'
import { usage, type SysEvent } from '../../api/types'
import { Bar, Dot, SectionHead } from '../../components/ui'
import { cn } from '../../lib/cn'
import { usePhone } from '../../lib/device'
import { hm, md, mdhm } from '../../lib/format'
import { request } from '../../lib/http'
import { useStore } from '../../lib/store'
import { isEn, t } from '../../lib/i18n'

const ROW = 'flex h-11 items-center gap-3 border-t border-edge text-sm first:border-t-0'
const EVENT_TONE: Record<SysEvent['level'], 'ok' | 'warn' | 'mute' | 'bad'> = { ok: 'ok', warn: 'warn', info: 'mute', error: 'bad' }

/** Containers · Storage · Activity: single-line rows throughout. On a tablet the first two share a row and activity takes the next */
export function Activity() {
  const phone = usePhone()
  return (
    <section className="mt-8 grid grid-cols-1 gap-x-4 gap-y-8 md:grid-cols-2 lg:grid-cols-3">
      {/* On phones container status is already shown at the top */}
      {!phone && <ContainerCard />}
      <VolumeCard />
      <EventCard />
    </section>
  )
}

/** Fixed height of five rows; more scroll inside the card */
function Card({ title, meta, href, link, empty, wide, children }: { title: string; meta?: string; href: string; link: string; empty?: string | false; wide?: boolean; children: ReactNode }) {
  return (
    <div className={cn('flex min-w-0 flex-col', wide && 'md:col-span-2 lg:col-span-1')}>
      <SectionHead title={title} meta={meta}>
        <a href={href} className="text-sub hover:text-ink">
          {link} ›
        </a>
      </SectionHead>
      <ul className="card scroll-hover h-[230px] overflow-y-auto overscroll-contain px-5 py-1">{empty ? <li className={cn(ROW, 'text-[13px] text-sub')}>{empty}</li> : children}</ul>
    </div>
  )
}

/** One decimal place below 1% */
const cpu = (n: number) => (n >= 0.95 ? Math.round(n) : +n.toFixed(1))
/** 23 MB / 1.2 GB */
const memory = (n: number) => (n >= 1000 * 2 ** 20 ? { value: (n / 2 ** 30).toFixed(1), unit: 'GB' } : { value: Math.round(n / 2 ** 20), unit: 'MB' })

/** Right-aligned number with a dimmer unit */
const Num = ({ title, value, unit, className }: { title: string; value: ReactNode; unit: string; className: string }) => (
  <span title={title} className={cn('shrink-0 text-right text-[13px] whitespace-nowrap text-ink-2 tabular-nums', className)}>
    {value}
    <span className="ml-0.5 text-[11px] text-mute">{unit}</span>
  </span>
)

function ContainerCard() {
  const list = useStore(containers)
  const use = useStore(containerUsage)
  return (
    <Card
      title={t`Containers`}
      meta={list ? t`${list.filter((c) => c.state === 'running').length} / ${list.length} running` : undefined}
      href="#/apps"
      link={t`Containers`}
      empty={list?.length === 0 && t`No containers`}
    >
      {list?.map((c) => {
        const on = c.state === 'running'
        return (
          <li key={c.id} className={ROW} title={c.name} data-tip-tone={statusOf(c).dot}>
            <Dot tone={statusOf(c).dot} />
            <span className={cn('min-w-0 flex-1 truncate', !on && 'text-sub')}>{c.name}</span>
            {on ? (
              <>
                <Num title="CPU" className="w-11" value={cpu(use[c.id]?.cpu ?? 0)} unit="%" />
                <Num title={t`Memory`} className="w-14" {...memory(use[c.id]?.mem ?? 0)} />
              </>
            ) : (
              <span className="shrink-0 text-xs text-sub">{statusOf(c).label}</span>
            )}
          </li>
        )
      })}
    </Card>
  )
}

/** Same as the "Storage" page: pools plus all network storage (cloud drives are not in the system mount list, so take them from the mount settings) */
function VolumeCard() {
  const vols = useStore(volumes)
  const mounts = useStore(netMounts)
  type Row = { id: string; name: string; kind?: string; online: boolean; pct: number; title?: string }
  const list: Row[] | null = vols && [
    ...vols.filter((v) => !v.network).map((v) => ({ id: v.id, name: v.name, online: v.online, pct: Math.round(usage(v) * 100), title: `${v.name}\n${v.source} · ${v.fs}` })),
    ...mounts.map((m) => ({
      id: m.id,
      name: m.name,
      kind: NET_KINDS[m.kind].name,
      online: m.status === 'on',
      pct: m.total > 0 ? Math.round((m.used / m.total) * 100) : 0,
      title: `${m.name}\n${NET_KINDS[m.kind].name}${m.status === 'error' && m.error ? `\n${m.error}` : ''}`,
    })),
    ...vols.filter((v) => v.network && !mounts.some((m) => m.mount === v.id)).map((v) => ({ id: v.id, name: v.name, kind: t`Network`, online: v.online, pct: Math.round(usage(v) * 100) })),
  ]
  return (
    <Card title={t`Storage`} meta={list ? t`${list.length} locations` : undefined} href="#/nas" link={t`All`} empty={list?.length === 0 && t`No mounted storage`}>
      {list?.map((v) => {
        const high = v.pct >= 90
        return (
          <li key={v.id} className={ROW} title={v.title} data-tip-tone={!v.online ? 'mute' : v.pct >= 90 ? 'warn' : 'ok'}>
            <Dot tone={!v.online ? 'mute' : high ? 'warn' : 'ok'} />
            <span className="min-w-0 flex-1 truncate">
              {v.name}
              {v.kind && v.kind !== v.name && <span className="ml-2 text-xs text-mute">{v.kind}</span>}
            </span>
            {v.online ? (
              <>
                <Bar pct={v.pct} tone={high ? 'bg-warn' : 'bg-accent'} className="w-20 shrink-0" thin />
                <span className={cn('w-9 shrink-0 text-right font-mono text-xs', high ? 'text-orange-300' : 'text-sub')}>{v.pct}%</span>
              </>
            ) : (
              <span className="text-xs text-sub">{t`Offline`}</span>
            )}
          </li>
        )
      })}
    </Card>
  )
}

/** Full text on hover: the time on one line, each sentence on its own line, reason and fix in a separate paragraph */
const sentences = (s: string) => s.replace(/([\u3002\uff01\uff1f\uff1b])(?=\S)/g, '$1\n').trim() // full-width sentence ends
const full = (e: SysEvent) => [mdhm(e.t), sentences(tidy(e.msg)), e.hint && `\n${sentences(tidy(e.hint))}`].filter(Boolean).join('\n')

/** Only warnings and errors; refetch when new activity is pushed */
function EventCard() {
  const live = useStore(events)
  const [list, setList] = useState<SysEvent[] | null>(null)
  const latest = live?.[0]?.id
  useEffect(() => {
    let on = true
    request<{ list: SysEvent[] }>('/api/v1/events?level=warn,error&limit=20').then(
      (r) => on && setList(r.list ?? []),
      () => {},
    )
    return () => {
      on = false
    }
  }, [latest])
  const today = dayStart()
  return (
    <Card title={t`Warnings and errors`} href="#/logs" link={t`Logs`} wide empty={list?.length === 0 && t`No warnings or errors`}>
      {list?.map((e) => (
        <li key={e.id} className={cn(ROW, 'animate-fade-in')} title={full(e)} data-tip-tone={EVENT_TONE[e.level]}>
          <span className="w-10 shrink-0 font-mono text-xs text-mute">{e.t >= today ? hm(e.t) : isEn ? md(e.t) : mdhm(e.t).slice(0, 5)}</span>
          <span className="min-w-0 flex-1 truncate text-ink-2">
            <Tidy text={e.msg} />
          </span>
          <Dot tone={EVENT_TONE[e.level]} />
        </li>
      ))}
    </Card>
  )
}
