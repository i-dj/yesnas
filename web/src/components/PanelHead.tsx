import { Icon } from './Icon'

/** A top bar panel has no padding of its own (the blur comes from the shared panel style) */
export const FROSTED = 'p-0 overflow-x-hidden'

/** Title of a top bar panel, with a link to the page that shows all of it */
export function PanelHead({ title, href, label, onClose }: { title: string; href?: string; label: string; onClose: () => void }) {
  return (
    <div className="flex h-11 items-center justify-between px-4">
      <span className="text-sm font-semibold">{title}</span>
      {href && (
        <a href={href} onClick={onClose} aria-label={label} title={label} className="-mr-1.5 flex size-7 items-center justify-center rounded-md text-sub transition-colors hover:bg-tint/[0.06] hover:text-ink">
          {/* two arrows pointing apart: open it full size */}
          <Icon d="M14 4h6v6M20 4l-6.5 6.5M10 20H4v-6M4 20l6.5-6.5" size={15} stroke={1.6} />
        </a>
      )}
    </div>
  )
}

/** A hairline between the parts of a panel */
export function Rule() {
  return <div aria-hidden="true" className="mx-4 h-px shrink-0 bg-tint/5" />
}
