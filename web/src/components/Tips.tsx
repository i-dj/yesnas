import { useEffect, useRef, useState } from 'react'
import { createPortal } from 'react-dom'

type Tip = { text: string; x: number; y: number; below: boolean; tone: string | null }

/** data-tip-tone: put a dot before the first line, in the same color as the dot in the line */
const TONE: Record<string, string> = { ok: 'bg-ok', warn: 'bg-warn', bad: 'bg-bad', accent: 'bg-accent', mute: 'bg-mute' }

const GAP = 8
const DELAY = 350

/**
 * Site-wide tooltips: any element with a title shows this style of tip after the mouse rests on it.
 * The browser's own tooltip is slow and ugly, so title is moved to data-tip and drawn here.
 */
export function Tips() {
  const [tip, setTip] = useState<Tip | null>(null)
  const timer = useRef(0)
  const box = useRef<HTMLDivElement>(null)

  useEffect(() => {
    let on: Element | null = null
    const hide = () => {
      clearTimeout(timer.current)
      on = null
      setTip(null)
    }
    const over = (e: MouseEvent) => {
      const el = (e.target as Element | null)?.closest?.('[title],[data-tip]')
      if (el === on) return
      hide()
      if (!el) return
      const t = el.getAttribute('title')
      if (t) {
        el.setAttribute('data-tip', t)
        el.removeAttribute('title') // stop the browser from showing its own
      }
      const text = el.getAttribute('data-tip')
      if (!text) return
      on = el
      timer.current = window.setTimeout(() => {
        if (on !== el || !el.isConnected) return
        const r = el.getBoundingClientRect()
        const below = r.top < 48
        setTip({ text, x: r.left + r.width / 2, y: below ? r.bottom + GAP : r.top - GAP, below, tone: el.getAttribute('data-tip-tone') })
      }, DELAY)
    }
    const out = (e: MouseEvent) => {
      if (on && !on.contains(e.relatedTarget as Node | null)) hide()
    }
    document.addEventListener('mouseover', over)
    document.addEventListener('mouseout', out)
    document.addEventListener('mousedown', hide, true)
    window.addEventListener('scroll', hide, true)
    window.addEventListener('blur', hide)
    return () => {
      document.removeEventListener('mouseover', over)
      document.removeEventListener('mouseout', out)
      document.removeEventListener('mousedown', hide, true)
      window.removeEventListener('scroll', hide, true)
      window.removeEventListener('blur', hide)
    }
  }, [])

  // keep within the window on both sides after measuring the width
  const [left, setLeft] = useState(0)
  useEffect(() => {
    if (!tip || !box.current) return
    const w = box.current.offsetWidth
    setLeft(Math.min(Math.max(8, tip.x - w / 2), window.innerWidth - w - 8))
  }, [tip])

  if (!tip) return null
  return createPortal(
    <div
      ref={box}
      role="tooltip"
      style={{ left, top: tip.y, transform: tip.below ? undefined : 'translateY(-100%)' }}
      className="pointer-events-none fixed z-[100] max-w-[320px] rounded-lg border border-edge bg-tip/95 px-2.5 py-1.5 text-xs leading-5 whitespace-pre-line [overflow-wrap:anywhere] text-ink shadow-lg shadow-black/40 backdrop-blur"
    >
      {tip.tone && TONE[tip.tone] && <span aria-hidden="true" className={`mr-1.5 mb-px inline-block size-[7px] rounded-full align-middle ${TONE[tip.tone]}`} />}
      {tip.text}
    </div>,
    document.body,
  )
}
