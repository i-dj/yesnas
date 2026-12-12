import { useEdit } from '../../api/access'
import type { ReactNode } from 'react'
import type { Disk } from '../../api/types'
import { Icon } from '../../components/Icon'
import { ICON } from '../../components/icons'
import { Bar, Button, Dot } from '../../components/ui'
import { cn } from '../../lib/cn'
import { t } from '../../lib/i18n'
import { copyText } from '../../lib/copy'
import { ago, disk as size } from '../../lib/format'
import { Panel } from './Panel'
import { testDisk } from './poolActions'
import { isHot, rateText } from './poolUtils'

const RESULT = { ok: (n: string) => t`${n} passed`, failed: (n: string) => t`${n} found problems`, stopped: (n: string) => t`${n} stopped partway` }

/** Drive drawer content: first whether it is healthy, then tests, and finally hardware info */
export function DiskDetail({ disk: d, busy, onSmart }: { disk: Disk; busy: boolean; onSmart: () => void }) {
  const edit = useEdit()
  const s = d.smart
  const testing = s?.testing != null
  const warn = s?.warn || (isHot(d) ? t`Running hot. Check the cooling.` : '')
  const big: { k: string; v?: number; unit: string; warn: boolean }[] = [
    { k: t`Health`, v: s?.score, unit: t`@score`, warn: !!s?.warn },
    { k: t`Temperature`, v: d.temp || undefined, unit: '°C', warn: isHot(d) },
    d.kind === 'NVMe' ? { k: t`Life left`, v: s?.life, unit: '%', warn: !!s && s.life <= 10 } : { k: t`Reallocated sectors`, v: s?.realloc, unit: t`@pcs`, warn: !!s?.realloc },
  ]
  const [written, unit] = s ? size(s.written).split(' ') : []
  const used: { k: string; v?: string; unit: string }[] = [
    { k: t`Power-on time`, v: s?.hours.toLocaleString(), unit: t`hours` },
    { k: t`Power cycles`, v: s?.cycles.toLocaleString(), unit: t`@times` },
    ...(d.kind === 'NVMe' ? [{ k: t`Total written`, v: written, unit: unit ?? '' }] : []),
  ]
  const hardware: [string, ReactNode][] = [
    [t`Model`, d.model],
    [
      t`Serial number`,
      d.serial ? (
        <button type="button" title={t`Copy serial number`} onClick={() => copyText(d.serial, t`Serial number copied`)} className="group inline-flex items-center gap-2 font-mono text-xs">
          {d.serial}
          <Icon d={ICON.copy} size={13} className="text-sub transition-colors group-hover:text-ink" />
        </button>
      ) : (
        '—'
      ),
    ],
    [
      t`Interface`,
      <>
        {[d.iface || d.kind, rateText(d)].filter(Boolean).join(' · ')}
        {d.full && <span className="mt-0.5 block text-xs text-orange-300">{t`Slot is limiting speed. This drive supports ${d.full}`}</span>}
      </>,
    ],
    [t`Firmware`, <span className="font-mono text-xs">{s?.fw || '—'}</span>],
    [t`Device`, <span className="font-mono text-xs select-all">/dev/{d.id}</span>],
  ]

  return (
    <div className="divide-y divide-edge">
      {warn && (
        <div className={cn('flex gap-2 px-6 py-2.5 text-[13px] leading-5', s?.failed ? 'text-red-300' : 'text-orange-300')}>
          <span className="flex h-5 items-center">
            <Dot tone={s?.failed ? 'bad' : 'warn'} />
          </span>
          {warn}
        </div>
      )}

      <Panel title={t`Status`}>
        <dl className="grid grid-cols-3 gap-4">
          {big.map((x) => (
            <div key={x.k}>
              <dd className={cn('text-[28px] leading-none font-extralight tracking-tight tabular-nums', x.warn && 'text-orange-300')}>
                {x.v ?? '—'}
                {x.v != null && <span className="ml-0.5 text-[13px] font-normal tracking-normal opacity-60">{x.unit}</span>}
              </dd>
              <dt className="mt-2 text-xs text-sub">{x.k}</dt>
            </div>
          ))}
        </dl>
        <dl className="mt-5 grid grid-cols-3 gap-4 border-t border-edge pt-4">
          {used.map((x) => (
            <div key={x.k} className="whitespace-nowrap">
              <dd className="text-base leading-none tracking-tight tabular-nums">
                {x.v ?? '—'}
                {x.v != null && <span className="ml-1 text-xs tracking-normal text-sub">{x.unit}</span>}
              </dd>
              <dt className="mt-2 text-xs text-sub">{x.k}</dt>
            </div>
          ))}
        </dl>
      </Panel>

      <Panel title={t`Self-test`}>
        {testing ? (
          <>
            <div className="flex justify-between text-[13px]">
              <span>{t`Testing…`}</span>
              <span className="font-mono text-xs text-sub">{s.testing}%</span>
            </div>
            <Bar pct={s.testing!} tone="bg-accent" className="mt-2" />
          </>
        ) : (
          <div className="flex items-baseline justify-between gap-3 text-[13px]">
            <p className={cn('flex items-center gap-2', !s?.result && 'text-sub', s?.result && s.result !== 'ok' && (s.result === 'failed' ? 'text-red-300' : 'text-orange-300'))}>
              {s?.result && <Dot tone={s.result === 'ok' ? 'ok' : s.result === 'failed' ? 'bad' : 'warn'} />}
              {s?.result ? RESULT[s.result](s.full ? t`Full test` : t`Quick test`) : s ? t`Never tested` : t`Can't read test info`}
            </p>
            {/* A drive does not record dates itself; tests run elsewhere have no time */}
            {(s?.result || !!s?.lastTest) && <span className="text-xs text-sub">{t`Last test ${s.lastTest ? ago(s.lastTest) : t`time not recorded`}`}</span>}
          </div>
        )}
        <div className={cn('mt-3.5 grid gap-2', edit && 'grid-cols-2')}>
          {edit && (
            <Button disabled={testing || busy || !s} onClick={() => testDisk(d)}>
              {t`Quick test`}
            </Button>
          )}
          <Button disabled={!s} onClick={onSmart}>
            S.M.A.R.T.
          </Button>
        </div>
      </Panel>

      <Panel title={t`Hardware`}>
        <Rows list={hardware} />
      </Panel>
    </div>
  )
}

function Rows({ list }: { list: [string, ReactNode][] }) {
  return (
    <dl className="grid grid-cols-[72px_minmax(0,1fr)] gap-y-2.5 text-[13px]">
      {list.map(([k, v]) => (
        <div key={k} className="contents">
          <dt className="text-sub">{k}</dt>
          <dd className="min-w-0 break-words tabular-nums">{v}</dd>
        </div>
      ))}
    </dl>
  )
}
