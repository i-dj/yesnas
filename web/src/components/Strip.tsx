import { useEffect, useRef, useState, type ReactNode } from 'react'
import { cn } from '../lib/cn'
import { Icon } from './Icon'
import { ICON } from './icons'

/** Scroll sideways when a row doesn't fit: the end with more content fades out and a small arrow appears. When current changes, the selected item (aria-current) slides into view */
export function Strip({ current, className, children }: { current?: string; className?: string; children: ReactNode }) {
  const ref = useRef<HTMLDivElement>(null)
  const [more, setMore] = useState({ left: false, right: false })
  const check = () => {
    const el = ref.current
    if (!el) return
    const left = el.scrollLeft > 1
    const right = el.scrollLeft + el.clientWidth < el.scrollWidth - 1
    setMore((m) => (m.left === left && m.right === right ? m : { left, right }))
  }
  useEffect(check)
  useEffect(() => {
    const o = new ResizeObserver(check)
    o.observe(ref.current!)
    return () => o.disconnect()
  }, [])
  useEffect(() => {
    const el = ref.current
    const on = el?.querySelector<HTMLElement>('[aria-current]')
    if (!el || !on) return
    const a = el.getBoundingClientRect()
    const b = on.getBoundingClientRect()
    if (b.left < a.left + 28 || b.right > a.right - 28) el.scrollBy({ left: b.left + b.width / 2 - a.left - a.width / 2, behavior: 'smooth' })
  }, [current])
  const go = (way: 1 | -1) => ref.current?.scrollBy({ left: way * ref.current.clientWidth * 0.7, behavior: 'smooth' })
  const arrow = (way: 1 | -1, show: boolean) => (
    <button
      type="button"
      tabIndex={-1}
      aria-hidden="true"
      onClick={() => go(way)}
      className={cn('absolute inset-y-0 flex w-6 items-center text-sub transition hover:text-ink', way > 0 ? 'right-0 justify-end' : 'left-0', !show && 'pointer-events-none opacity-0')}
    >
      <Icon d={ICON.chevronRight} size={13} stroke={2} className={cn(way < 0 && 'rotate-180')} />
    </button>
  )
  const mask = `linear-gradient(to right, ${more.left ? 'transparent 16px, #000 44px' : '#000 0'}, ${more.right ? '#000 calc(100% - 44px), transparent calc(100% - 16px)' : '#000 100%'})`
  return (
    <div className="relative min-w-0">
      <div ref={ref} onScroll={check} style={{ maskImage: mask, WebkitMaskImage: mask }} className={cn('flex overflow-x-auto overscroll-x-contain [scrollbar-width:none]', className)}>
        {children}
      </div>
      {arrow(-1, more.left)}
      {arrow(1, more.right)}
    </div>
  )
}
