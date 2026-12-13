import { disks } from '../../api/live'
import { Icon } from '../../components/Icon'
import { ICON } from '../../components/icons'
import { useStore } from '../../lib/store'
import { t } from '../../lib/i18n'

type Problem = { key: string; title: string; text: string; href: string }

/** Serious problems at the very top of the home page, so they're seen before anything else: a degraded storage pool, a drive about to fail */
export function Alerts() {
  const l = useStore(disks)
  if (!l) return null
  const list: Problem[] = []
  for (const p of l.pools) {
    const href = `#/nas?tab=pools&pool=${encodeURIComponent(p.id)}`
    // a rebuild under way is already being handled, so only a pool still waiting for a new drive shows
    if (p.degraded && p.action !== 'recover')
      list.push({
        key: p.id,
        title: t`${p.name} is degraded`,
        text: t`A drive has failed or is missing. Data is still accessible, but there's no redundancy left. Replace the drive soon.`,
        href,
      })
  }
  for (const d of l.disks)
    if (d.smart?.failed)
      list.push({
        key: d.id,
        title: t`Drive ${d.bay} is about to fail`,
        text: t`Its self-test reported serious errors. Back up important data now, then replace the drive.`,
        href: '#/nas?tab=disks',
      })
  if (!list.length) return null
  return (
    <section aria-label={t`Problems`} className="space-y-2 pt-4 md:pt-8">
      {list.map((p) => (
        <a key={p.key} href={p.href} className="flex items-start gap-3.5 rounded-lg border border-red-500/25 bg-red-500/[0.07] px-5 py-3.5 transition-colors hover:bg-red-500/[0.1]">
          <Icon d={ICON.alert} size={18} stroke={1.8} className="mt-px shrink-0 text-red-300" />
          <span className="min-w-0 flex-1">
            <span className="block text-sm font-medium text-red-300">{p.title}</span>
            <span className="mt-0.5 block text-[13px] leading-5 text-sub">{p.text}</span>
          </span>
          <span className="shrink-0 self-center text-[13px] text-sub">{t`View`} ›</span>
        </a>
      ))}
    </section>
  )
}
