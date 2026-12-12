import { useEffect, useMemo, useRef, useState, type KeyboardEvent, type RefObject } from 'react'
import { cn } from '../lib/cn'
import { highlight, type Tone } from '../lib/highlight'
import { t } from '../lib/i18n'

const TONE: Record<Tone, string> = { com: 'text-sub italic', str: 'text-syn-str', num: 'text-syn-num', kw: 'text-syn-kw', key: 'text-syn-key', tag: 'text-syn-tag' }

/**
 * Code editor: a transparent input over the colored text. Draws only the visible few dozen lines, so files with tens of thousands of lines don't lag.
 * Tab indents, Enter keeps the indentation. The input on phones is fixed at 16px (see index.css), and the text layer scales with it.
 */
export function CodeEditor({
  name,
  value,
  onChange,
  editor,
  height,
  className,
}: {
  name: string
  value: string
  onChange?: (v: string) => void
  /** For outside code to replace all content, undoable with ⌘Z */ editor?: RefObject<((text: string) => void) | null>
  /** Height on desktop */ height?: string
  className?: string
}) {
  const [big] = useState(() => matchMedia('(width < 48rem)').matches)
  const row = big ? 24 : 20
  const font = { fontSize: big ? 16 : 12.5, lineHeight: `${row}px`, tabSize: 4 }
  const box = useRef<HTMLTextAreaElement>(null)
  const [at, setAt] = useState({ x: 0, y: 0, h: 800 })
  const lines = useMemo(() => highlight(value, name), [value, name])
  const first = Math.max(0, Math.floor(at.y / row) - 5)
  const shown = lines.slice(first, first + Math.ceil(at.h / row) + 10)
  const sync = () => box.current && setAt({ x: box.current.scrollLeft, y: box.current.scrollTop, h: box.current.clientHeight })
  useEffect(() => {
    const o = new ResizeObserver(sync)
    o.observe(box.current!)
    return () => o.disconnect()
  }, [])

  if (editor)
    editor.current = (text) => {
      const el = box.current
      // Inserting very long text is slow in the browser, so replace directly when too long
      if (!el || value.length + text.length > 300_000) return onChange?.(text)
      el.focus()
      el.select()
      if (!document.execCommand('insertText', false, text)) onChange?.(text)
      el.setSelectionRange(0, 0)
      el.scrollTop = 0
    }

  const onKey = (e: KeyboardEvent<HTMLTextAreaElement>) => {
    if (!onChange || e.nativeEvent.isComposing || e.metaKey || e.ctrlKey || e.altKey) return
    const el = e.currentTarget
    const indent = value.slice(value.lastIndexOf('\n', el.selectionStart - 1) + 1, el.selectionStart).match(/^[ \t]*/)![0]
    const add = e.key === 'Tab' && !e.shiftKey ? (/^\t/m.test(value) ? '\t' : '  ') : e.key === 'Enter' && indent ? `\n${indent}` : ''
    if (!add) return
    e.preventDefault()
    // Use the browser's insert so ⌘Z can undo
    document.execCommand('insertText', false, add)
  }

  const gutter = `${String(lines.length).length + 2}ch`
  return (
    <div style={{ height: big ? undefined : height }} className={cn('relative flex overflow-hidden bg-canvas/50 font-mono', className)}>
      <div aria-hidden="true" style={{ ...font, width: gutter }} className="relative shrink-0 overflow-hidden text-right text-mute select-none">
        <div className="absolute inset-x-0 top-3 pr-[1ch]" style={{ transform: `translateY(${first * row - at.y}px)` }}>
          {shown.map((_, i) => (
            <div key={i}>{first + i + 1}</div>
          ))}
        </div>
      </div>
      <div className="relative min-w-0 flex-1">
        <div aria-hidden="true" className="pointer-events-none absolute inset-0 overflow-hidden">
          <div style={{ ...font, transform: `translate(${-at.x}px, ${first * row - at.y}px)` }} className="w-max px-2 pt-3 whitespace-pre text-ink-2">
            {shown.map((l, i) => (
              <div key={first + i} style={{ height: row }}>
                {l.map((p, j) => (
                  <span key={j} className={p.tone && TONE[p.tone]}>
                    {p.text}
                  </span>
                ))}
              </div>
            ))}
          </div>
        </div>
        <textarea
          ref={box}
          aria-label={t`File contents`}
          value={value}
          readOnly={!onChange}
          onChange={(e) => onChange?.(e.target.value)}
          onKeyDown={onKey}
          onScroll={sync}
          spellCheck={false}
          autoCapitalize="off"
          autoComplete="off"
          autoCorrect="off"
          wrap="off"
          style={font}
          className="relative block size-full resize-none overflow-auto bg-transparent px-2 py-3 whitespace-pre text-transparent caret-ink outline-none selection:bg-accent/30"
        />
      </div>
    </div>
  )
}
