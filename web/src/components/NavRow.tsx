import type { ReactNode } from 'react'
import { Icon } from './Icon'
import { ICON } from './icons'

/** A row entry on phones: icon, name, current status; tap to go in */
export function NavRow({ icon, name, value, href }: { icon: string; name: string; value?: ReactNode; href: string }) {
  return (
    <a href={href} className="flex h-15 items-center gap-4 active:opacity-50">
      <Icon d={icon} size={22} stroke={1.4} className="shrink-0 text-sub" />
      <span className="shrink-0 text-[17px]">{name}</span>
      <span className="min-w-0 flex-1 truncate text-right text-[15px] text-sub tabular-nums">{value}</span>
      <Icon d={ICON.chevronRight} size={16} stroke={1.8} className="-ml-2 shrink-0 text-mute/70" />
    </a>
  )
}
