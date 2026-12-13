import { useEffect } from 'react'
import { t } from '../lib/i18n'
import { useQueryParam } from '../lib/router'
import { Icon } from './Icon'
import { ICON } from './icons'

/**
 * Shown at the top of a page opened from a Fix link in the security checkup: a way back to the checkup,
 * and the setting to change scrolled into view and lit up once it has rendered.
 */
export function CheckupBack({ className }: { className?: string }) {
  const from = useQueryParam('from')
  const fix = useQueryParam('fix')
  useEffect(() => {
    if (from !== 'checkup' || !fix) return
    let tries = 0
    const timer = setInterval(() => {
      const row = document.getElementById(`row-${fix}`)
      if (!row && ++tries < 30) return
      clearInterval(timer)
      if (!row) return
      row.scrollIntoView({ behavior: 'smooth', block: 'center' })
      row.animate([{ backgroundColor: 'rgb(255 255 255 / 0.1)' }, { backgroundColor: 'rgb(255 255 255 / 0.1)', offset: 0.5 }, { backgroundColor: 'transparent' }], {
        duration: 2400,
        easing: 'ease-out',
      })
    }, 100)
    return () => clearInterval(timer)
  }, [from, fix])
  if (from !== 'checkup') return null
  return (
    <a href="#/nas?tab=system&go=protect" className={`-ml-1 inline-flex h-8 w-fit items-center gap-1 text-[13px] text-sub transition-colors hover:text-ink ${className ?? ''}`}>
      <Icon d={ICON.arrowLeft} size={14} stroke={1.8} />
      {t`Protection`}
    </a>
  )
}
