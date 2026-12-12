import type { ReactNode } from 'react'
import { Icon } from '../../components/Icon'
import { ICON } from '../../components/icons'
import { usePlace } from '../../api/place'
import { SYS } from '../../api/backups'
import { cn } from '../../lib/cn'

/** Show the full content in a hover tooltip only when the text is truncated */
const tipIfCut = (e: { currentTarget: HTMLElement }) => {
  const el = e.currentTarget
  const cut = [el, ...el.querySelectorAll<HTMLElement>('*')].some((x) => x.scrollWidth > x.clientWidth && x.clientWidth > 0)
  el.title = cut ? (el.textContent ?? '') : ''
}

/** Name on top, path hanging below by lines: the vertical line starts right under the icon, the horizontal line meets the path */
export function PathTree({ icon, name, aside, paths }: { icon: string; name: string; aside?: ReactNode; paths: string[] }) {
  return (
    <div className="w-full min-w-0 text-[13px] leading-5">
      <div className="flex items-center gap-2.5">
        <Icon d={icon} size={15} stroke={1.6} className="shrink-0 text-sub" />
        <span className="min-w-0 truncate">{name}</span>
        {aside}
      </div>
      {paths.map((p, i) => (
        <div key={p} className="relative pl-[25px]">
          <span aria-hidden="true" className={cn('absolute top-0 left-[7px] w-px bg-dash', i === paths.length - 1 ? 'h-1/2' : 'h-full')} />
          <span aria-hidden="true" className="absolute top-1/2 left-[7px] h-px w-3 bg-dash" />
          <span className="block truncate text-xs leading-5 text-sub" onMouseEnter={tipIfCut}>
            {p}
          </span>
        </div>
      ))}
    </div>
  )
}

/** One backup item: write only the location, with the folder name emphasized. The name is the last segment of the path, so it is not written again */
export function SrcLine({ src }: { src: string }) {
  const shown = usePlace()(src)
  const cut = shown.lastIndexOf('/') + 1
  return (
    <div className="flex w-full min-w-0 items-center gap-2.5 text-[13px] leading-5">
      <Icon d={src === SYS ? ICON.gear : ICON.folder} size={15} stroke={1.6} className="shrink-0 text-sub" />
      <span className="flex min-w-0" onMouseEnter={tipIfCut}>
        <span className="min-w-0 truncate text-sub">{shown.slice(0, cut)}</span>
        <span className="max-w-full shrink-0 truncate">{shown.slice(cut)}</span>
      </span>
    </div>
  )
}
