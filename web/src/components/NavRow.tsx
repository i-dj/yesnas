import type { ReactNode } from 'react'
import { Icon } from './Icon'
import { ICON } from './icons'

/** A row in a phone list card: name, current status, chevron; tap to go in. Put rows in NavCard */
export function NavRow({ name, value, href }: { name: string; value?: ReactNode; href: string }) {
  return (
    <a href={href} className="flex h-13 items-center gap-3 px-4 active:bg-hover">
      <span className="shrink-0 text-[16px]">{name}</span>
      <span className="min-w-0 flex-1 truncate text-right text-[14px] text-sub tabular-nums">{value}</span>
      <Icon d={ICON.chevronRight} size={15} stroke={1.8} className="-mr-1 shrink-0 text-mute/70" />
    </a>
  )
}

/** The card that holds NavRows, with thin lines between them */
export function NavCard({ label, className, children }: { label: string; className?: string; children: ReactNode }) {
  return (
    <nav aria-label={label} className={'divide-y divide-edge overflow-hidden rounded-lg bg-card ' + (className ?? '')}>
      {children}
    </nav>
  )
}
