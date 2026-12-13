import type { MouseEvent, ReactNode } from 'react'
import { Menu, type MenuItem } from '../../components/overlay'
import { cn } from '../../lib/cn'
import { t } from '../../lib/i18n'
import { diskUsed } from '../../lib/format'
import type { Seg } from './poolUtils'

/** Below this share of the capacity a part is too small to see; drawn at its smallest width it would look like data on an empty pool */
const SPECK = 0.003

export function UsageBar({ segs, cap, kind }: { segs: Seg[]; cap: number; kind?: string }) {
  const shown = cap ? segs.filter((x) => x.n / cap >= SPECK) : []
  return (
    <div className="flex h-1.5 overflow-hidden rounded-full bg-track">
      {shown.map((x) => (
        <span
          key={x.label}
          title={`${x.label} ${diskUsed(x.n, kind)}`}
          style={{ width: `${cap ? (x.n / cap) * 100 : 0}%` }}
          className={cn('h-full min-w-1 border-r border-card transition-[width] duration-700', x.cls)}
        />
      ))}
    </div>
  )
}

type Props = {
  name: string
  dot: ReactNode
  title?: ReactNode
  note?: ReactNode
  value: ReactNode
  aside: ReactNode
  bar: ReactNode
  items: MenuItem[]
  onOpen: () => void
  onMenu: (e: MouseEvent, items: MenuItem[]) => void
}

/** Shared shell of storage cards, three rows: status dot + name; used / total; progress bar. Other info is shown on click */
export function StorageCard({ name, dot, title, note, value, aside, bar, items, onOpen, onMenu }: Props) {
  return (
    <article
      role="button"
      tabIndex={0}
      aria-label={t`${name} details`}
      onClick={onOpen}
      onContextMenu={(e) => onMenu(e, items)}
      onKeyDown={(e) => e.key === 'Enter' && e.target === e.currentTarget && onOpen()}
      className="card group min-w-0 cursor-pointer px-5 pt-3 pb-5 transition-colors hover:border-dash"
    >
      <div className="flex items-center gap-2.5">
        {dot}
        <h3 className="flex min-w-0 items-center gap-2 text-sm font-medium">
          <span className="truncate">{name}</span>
          {title}
        </h3>
        {/* When the name is too long, shorten the name; the status must be fully visible */}
        <span className="max-w-[60%] shrink-0 grow truncate text-xs text-mute">{note}</span>
        <div className="-mr-2 ml-auto shrink-0 opacity-60 transition-opacity group-hover:opacity-100">
          <Menu label={t`More actions for ${name}`} items={items} />
        </div>
      </div>
      <div className="mt-1 mb-3 flex items-baseline justify-between gap-3 text-xs text-mute">
        <span className="shrink-0 text-[13px] text-sub">{value}</span>
        <span className="truncate">{aside}</span>
      </div>
      {bar}
    </article>
  )
}

export const CARD_NUM = 'mr-1.5 text-2xl leading-8 font-light tracking-tight tabular-nums'
