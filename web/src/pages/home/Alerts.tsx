import { disks } from '../../api/live'
import { Icon } from '../../components/Icon'
import { ICON } from '../../components/icons'
import { cn } from '../../lib/cn'
import { useStore } from '../../lib/store'
import { t } from '../../lib/i18n'

type Problem = { key: string; bad: boolean; title: string; text: string; href: string }

/** Serious problems at the very top of the home page, so they're seen before anything else: a degraded or rebuilding storage pool, a drive about to fail */
export function Alerts() {
  const l = useStore(disks)
  if (!l) return null
  const list: Problem[] = []
  for (const p of l.pools) {
    const href = `#/nas?tab=pools&pool=${encodeURIComponent(p.id)}`
    if (p.action === 'recover')
      list.push({
        key: p.id,
        bad: false,
        title: t`${p.name} is rebuilding · ${Math.floor(p.pct)}%`,
        text: t`Data is still accessible. Redundancy comes back when the rebuild finishes; don't remove any drives until then.`,
        href,
      })
    else if (p.degraded)
      list.push({
        key: p.id,
        bad: true,
        title: t`${p.name} is degraded`,
        text: t`A drive has failed or is missing. Data is still accessible, but there's no redundancy left. Replace the drive soon.`,
        href,
      })
  }
  for (const d of l.disks)
    if (d.smart?.failed)
      list.push({
        key: d.id,
        bad: true,
        title: t`Drive ${d.bay} is about to fail`,
        text: t`Its self-test reported serious errors. Back up important data now, then replace the drive.`,
        href: '#/nas?tab=disks',
      })
  if (!list.length) return null
  return (
    <section aria-label={t`Problems`} className="space-y-2 pt-4 md:pt-8">
      {list.map((p) => (
        <a
          key={p.key}
          href={p.href}
          className={cn(
            'flex items-start gap-3.5 rounded-lg border px-5 py-3.5 transition-colors',
            p.bad ? 'border-red-500/25 bg-red-500/[0.07] hover:bg-red-500/[0.1]' : 'border-orange-300/20 bg-orange-300/[0.06] hover:bg-orange-300/[0.09]',
          )}
        >
          <Icon d={ICON.alert} size={18} stroke={1.8} className={cn('mt-px shrink-0', p.bad ? 'text-red-300' : 'text-orange-300')} />
          <span className="min-w-0 flex-1">
            <span className={cn('block text-sm font-medium', p.bad ? 'text-red-300' : 'text-orange-300')}>{p.title}</span>
            <span className="mt-0.5 block text-[13px] leading-5 text-sub">{p.text}</span>
          </span>
          <span className="shrink-0 self-center text-[13px] text-sub">{t`View`} ›</span>
        </a>
      ))}
    </section>
  )
}
