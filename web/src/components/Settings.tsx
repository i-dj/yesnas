import type { ReactNode } from 'react'
import { Checkbox } from './form'
import { CardTitle, SectionHead } from './ui'

/** Settings row: title and description on the left, control on the right; row height matches table rows (60px). Description wraps when it doesn't fit; on phones the control moves to the next line if too wide */
export function SettingRow({ id, title, desc, children }: { id?: string; title: ReactNode; desc?: ReactNode; children?: ReactNode }) {
  return (
    <div id={id} className="flex scroll-mt-24 min-h-[60px] flex-wrap items-center justify-between gap-x-5 gap-y-2 border-t border-edge px-5 py-3 first:border-t-0 sm:flex-nowrap">
      <div className="min-w-0 flex-1 basis-28">
        <div className="wrap-anywhere text-sm font-medium sm:truncate">{title}</div>
        {desc && <div className="mt-0.5 wrap-anywhere text-xs text-sub">{desc}</div>}
      </div>
      {children && <div className="flex shrink-0 items-center gap-2">{children}</div>}
    </div>
  )
}

/** A group of settings rows in a dialog, with a border around it */
export function SettingGroup({ children }: { children: ReactNode }) {
  return <div className="overflow-hidden rounded-lg border border-edge bg-canvas/40">{children}</div>
}

/** Checkbox row: for multi-select (e.g. notification channels), clicking the whole row toggles it; buttons such as "Configure" can go on the right */
export function CheckRow({
  title,
  desc,
  checked,
  onChange,
  disabled,
  children,
}: {
  title: string
  desc?: ReactNode
  checked: boolean
  onChange?: (v: boolean) => void
  disabled?: boolean
  children?: ReactNode
}) {
  const flip = () => !disabled && onChange?.(!checked)
  return (
    <div className="flex min-h-[60px] items-center gap-3.5 border-t border-edge px-5 py-3 first:border-t-0">
      <span className={disabled ? 'pointer-events-none opacity-50' : undefined}>
        <Checkbox checked={checked} onChange={flip} label={title} />
      </span>
      <div className={disabled ? 'min-w-0 flex-1' : 'min-w-0 flex-1 cursor-pointer select-none'} onClick={flip}>
        <div className="wrap-anywhere text-sm font-medium sm:truncate">{title}</div>
        {desc && <div className="mt-0.5 wrap-anywhere text-xs text-sub sm:truncate">{desc}</div>}
      </div>
      {children && <div className="flex shrink-0 items-center gap-2">{children}</div>}
    </div>
  )
}

/** Settings card: title bar + several settings rows; equal height when side by side in a grid */
/** outside puts the title above the card, for a page with several cards; on phones it is hidden like the one inside */
export function SettingsPanel({ id, title, outside, children }: { id?: string; title: string; outside?: boolean; children: ReactNode }) {
  if (outside)
    return (
      <section id={id} className="flex scroll-mt-20 flex-col">
        <div data-head>
          <SectionHead title={title} />
        </div>
        <div className="card flex-1">{children}</div>
      </section>
    )
  return (
    <section id={id} className="card flex scroll-mt-20 flex-col">
      <CardTitle title={title} />
      <div className="flex-1">{children}</div>
    </section>
  )
}
