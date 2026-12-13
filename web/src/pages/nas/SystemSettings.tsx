import { useEffect, useState, type ReactNode } from 'react'
import { CheckupBack } from '../../components/CheckupBack'
import { ReadOnly } from '../../components/ui'
import { useEdit } from '../../api/access'
import { useRunning } from '../../api/tasks'
import { loadRemote } from '../../api/remote'
import { loadNotify } from '../../api/notify'
import { loadSecurity } from '../../api/security'
import { loadSystem, system } from '../../api/system'
import { Icon } from '../../components/Icon'
import { Spinner, UNDER_TITLE } from '../../components/ui'
import { cn } from '../../lib/cn'
import { usePhone } from '../../lib/device'
import { usePoll } from '../../lib/hooks'
import { navigate, useQueryParam } from '../../lib/router'
import { useStore } from '../../lib/store'
import { ContainerSettings } from './ContainerSettings'
import { Setup } from './Setup'
import { FileServices } from './system/FileServices'
import { General } from './system/General'
import { Network } from './system/Network'
import { Notify } from './system/Notify'
import { PowerSettings } from './system/PowerSettings'
import { Remote } from './system/Remote'
import { SmartLook } from './system/SmartLook'
import { Security } from './system/Security'
import { Protect } from './system/Protect'
import { Summary, type SectionId } from './system/Summary'
import { Updates } from './system/Updates'
import { t } from '../../lib/i18n'

/*
 * System tab: on a computer the menu is on the left and the right shows only the selected group; go in the URL is the selected group, so it can be opened directly and back works.
 * Items that need input are edited in a dialog; switches take effect immediately.
 */
export function SystemSettings() {
  const edit = useEdit()
  const s = useStore(system)
  const running = useRunning()
  // Also reload when a task starts or ends (checking, installing updates)
  usePoll(loadSystem, 60_000, running)
  usePoll(loadRemote, 60_000)
  usePoll(loadSecurity, 30_000)
  useEffect(() => void loadNotify(), [])
  // Which group was opened from search
  const target = useQueryParam('go')
  const phone = usePhone()
  // Return to the top when switching groups
  useEffect(() => void (!phone && window.scrollTo({ top: 0 })), [target, phone])
  if (!s)
    return (
      <div className="flex justify-center py-24 text-sub">
        <Spinner />
      </div>
    )
  const sections: Record<SectionId, ReactNode> = {
    general: <General s={s} />,
    network: <Network s={s} />,
    remote: <Remote s={s} />,
    security: <Security s={s} />,
    protect: <Protect s={s} />,
    files: <FileServices />,
    engine: <ContainerSettings />,
    notify: <Notify />,
    update: <Updates s={s} />,
    power: <PowerSettings />,
    ai: <SmartLook />,
  }
  const active: SectionId = target && target in sections ? (target as SectionId) : 'general'
  const pick = (id: SectionId) => navigate(`#/nas?tab=system&go=${id}`)
  // On a phone it starts as a list; tap a group to see only that group
  if (phone)
    return (
      <div className={cn('space-y-6', UNDER_TITLE)}>
        <Setup command={s.setup} />
        {target && target in sections ? (
          <>
            <CheckupBack className="-mb-4" />
            <ReadOnly on={!edit}>{sections[target as SectionId]}</ReadOnly>
          </>
        ) : (
          <Summary s={s} onPick={pick} />
        )}
      </div>
    )
  return (
    <div className="space-y-6">
      <Setup command={s.setup} />
      {/* Laid out like the Files page: the menu on the left, the selected group in cards on the right */}
      <div className="grid items-start gap-4 md:grid-cols-[208px_minmax(0,1fr)] lg:grid-cols-[220px_minmax(0,1fr)]">
        <Summary s={s} onPick={pick} active={active} />
        <div key={active} className="grid min-w-0 animate-fade-in grid-cols-[minmax(0,1fr)] gap-4">
          <CheckupBack className="-mb-2" />
          <ReadOnly on={!edit}>{sections[active]}</ReadOnly>
        </div>
      </div>
      <BackToTop />
    </div>
  )
}

/** Appears at the bottom right after scrolling down a screen */
function BackToTop() {
  const [show, setShow] = useState(false)
  useEffect(() => {
    const on = () => setShow(window.scrollY > window.innerHeight * 0.6)
    on()
    window.addEventListener('scroll', on, { passive: true })
    return () => window.removeEventListener('scroll', on)
  }, [])
  if (!show) return null
  return (
    <button
      type="button"
      aria-label={t`Back to top`}
      title={t`Back to top`}
      onClick={() => window.scrollTo({ top: 0, behavior: 'smooth' })}
      className="panel fixed right-4 bottom-[calc(max(1rem,env(safe-area-inset-bottom))+var(--dock,0px))] z-30 flex size-11 animate-fade-in items-center justify-center !rounded-full text-sub transition-colors hover:text-ink md:right-6 md:bottom-6"
    >
      <Icon d="M12 19V5M6 11l6-6 6 6" size={18} stroke={1.8} />
    </button>
  )
}
