import { useRef, type KeyboardEvent, type ReactNode } from 'react'
import { cn } from '../lib/cn'

/* —— YAML syntax highlighting (a lightweight implementation enough for Compose, no third-party library) —— */

const C = {
  top: 'font-semibold text-ink',
  service: 'text-syn-kw',
  key: 'text-syn-key',
  str: 'text-syn-str',
  num: 'text-syn-num',
  vari: 'text-syn-tag',
  punct: 'text-mute',
  comment: 'italic text-mute',
  plain: 'text-ink-2',
}

/** Role of each line: top-level key / service name / ordinary key; needs context to decide */
function roles(lines: string[]) {
  let inServices = false
  let svcIndent = -1
  return lines.map((l) => {
    const t = l.trim()
    if (!t || t.startsWith('#')) return 'key'
    const ind = l.length - l.trimStart().length
    if (ind === 0) {
      inServices = /^services:/.test(t)
      svcIndent = -1
      return 'top'
    }
    if (inServices && svcIndent < 0) svcIndent = ind
    return inServices && ind === svcIndent ? 'service' : 'key'
  })
}

function Value({ v }: { v: string }) {
  if (!v) return null
  const hash = v.search(/(^|\s)#/)
  const body = hash >= 0 ? v.slice(0, hash) : v
  const rest = hash >= 0 ? v.slice(hash) : ''
  const t = body.trim()
  let node: ReactNode
  if (/^(["']).*\1$/.test(t)) node = <span className={C.str}>{body}</span>
  else if (/^-?\d+(\.\d+)?$/.test(t) || /^(true|false|yes|no|on|off|null|~)$/i.test(t)) node = <span className={C.num}>{body}</span>
  else if (body.includes('${'))
    node = body.split(/(\$\{[^}]*\})/).map((p, i) =>
      p.startsWith('${') ? (
        <span key={i} className={C.vari}>
          {p}
        </span>
      ) : (
        <span key={i} className={C.plain}>
          {p}
        </span>
      ),
    )
  else node = <span className={C.plain}>{body}</span>
  return (
    <>
      {node}
      {rest && <span className={C.comment}>{rest}</span>}
    </>
  )
}

function Line({ l, role }: { l: string; role: string }) {
  const t = l.trimStart()
  const indent = l.slice(0, l.length - t.length)
  if (t.startsWith('#'))
    return (
      <>
        {indent}
        <span className={C.comment}>{t}</span>
      </>
    )
  const dash = t.match(/^-\s*/)?.[0] ?? ''
  const after = t.slice(dash.length)
  const kv = after.match(/^([\w.-]+|"[^"]*"|'[^']*')(\s*):(\s|$)(.*)$/)
  return (
    <>
      {indent}
      {dash && <span className={C.punct}>{dash}</span>}
      {kv ? (
        <>
          <span className={dash ? C.key : C[role as 'top' | 'service' | 'key']}>{kv[1]}</span>
          {kv[2]}
          <span className={C.punct}>:</span>
          {kv[3]}
          <Value v={kv[4]} />
        </>
      ) : (
        <Value v={after} />
      )}
    </>
  )
}

/** Read-only highlighted code block (with line numbers) */
export function YamlView({ code, className }: { code: string; className?: string }) {
  const lines = code.replace(/\n$/, '').split('\n')
  const rs = roles(lines)
  return (
    <pre className={cn('overflow-auto rounded-lg border border-edge bg-canvas py-3 font-mono text-[12px] leading-[1.7]', className)}>
      {lines.map((l, i) => (
        <div key={i} className="flex">
          <span className="w-10 shrink-0 pr-3 text-right text-mute select-none">{i + 1}</span>
          <span className="pr-4 whitespace-pre">
            <Line l={l} role={rs[i]} />
          </span>
        </div>
      ))}
    </pre>
  )
}

const BOX = 'px-3 py-2.5 font-mono text-[12px] leading-[1.7] whitespace-pre'

/**
 * Editable YAML: a transparent textarea over the highlight layer, scroll-synced.
 * Tab inserts two spaces, Enter keeps the indent (one more level after a trailing colon).
 */
export function YamlEditor({
  id,
  value,
  onChange,
  errorLine,
  invalid,
  onFormat,
}: {
  id?: string
  value: string
  onChange: (v: string) => void
  errorLine?: number
  invalid?: boolean
  onFormat?: () => void
}) {
  const layer = useRef<HTMLDivElement>(null)
  const gutter = useRef<HTMLDivElement>(null)
  const lines = value.split('\n')
  const rs = roles(lines)

  const insert = (el: HTMLTextAreaElement, text: string) => {
    const { selectionStart: a, selectionEnd: b } = el
    onChange(value.slice(0, a) + text + value.slice(b))
    requestAnimationFrame(() => el.setSelectionRange(a + text.length, a + text.length))
  }

  const onKey = (e: KeyboardEvent<HTMLTextAreaElement>) => {
    const el = e.currentTarget
    if (onFormat && e.shiftKey && e.altKey && e.code === 'KeyF') {
      e.preventDefault()
      onFormat()
    } else if (e.key === 'Tab' && !e.shiftKey) {
      e.preventDefault()
      insert(el, '  ')
    } else if (e.key === 'Enter' && !e.nativeEvent.isComposing) {
      e.preventDefault()
      const cur = value.slice(0, el.selectionStart).split('\n').pop() ?? ''
      const ind = cur.match(/^\s*/)![0]
      const item = /^\s*- /.test(cur) && !/:\s*$/.test(cur) ? '- ' : ''
      insert(el, '\n' + ind + (/:\s*$/.test(cur) ? '  ' : '') + item)
    }
  }

  const sync = (el: HTMLTextAreaElement) => {
    if (layer.current) layer.current.style.transform = `translate(${-el.scrollLeft}px, ${-el.scrollTop}px)`
    if (gutter.current) gutter.current.style.transform = `translateY(${-el.scrollTop}px)`
  }

  return (
    // Fixed height that fits the window (the dialog never grows past the screen); the file scrolls inside
    <div style={{ height: 'clamp(12rem, calc(100dvh - 32rem), 26rem)' }} className={cn('flex overflow-hidden rounded-md border bg-canvas transition-colors focus-within:border-accent', invalid ? 'border-tint/30' : 'border-edge')}>
      <div aria-hidden="true" className="w-10 shrink-0 overflow-hidden border-r border-edge select-none">
        <div ref={gutter} className="py-2.5 text-right font-mono text-[12px] leading-[1.7] text-mute">
          {lines.map((_, i) => (
            <div key={i} className={cn('pr-2.5', errorLine === i + 1 && 'text-red-300')}>
              {i + 1}
            </div>
          ))}
        </div>
      </div>
      <div className="relative min-w-0 flex-1">
        <div aria-hidden="true" className="pointer-events-none absolute inset-0 overflow-hidden">
          <div ref={layer} className={cn(BOX, 'min-w-full w-max')}>
            {lines.map((l, i) => (
              <div key={i} className={cn('-mx-3 px-3', errorLine === i + 1 && 'bg-tint/[0.07]')}>
                <Line l={l} role={rs[i]} />
                {'​'}
              </div>
            ))}
          </div>
        </div>
        <textarea
          id={id}
          value={value}
          onChange={(e) => onChange(e.target.value)}
          onKeyDown={onKey}
          onScroll={(e) => sync(e.currentTarget)}
          spellCheck={false}
          autoCapitalize="off"
          autoComplete="off"
          wrap="off"
          rows={1}
          // No horizontal scrollbar (long lines still scroll sideways with the trackpad or shift + wheel)
          className={cn(BOX, 'relative block size-full resize-none overflow-auto bg-transparent text-transparent caret-ink outline-none selection:bg-accent/30 [&::-webkit-scrollbar:horizontal]:hidden')}
        />
      </div>
    </div>
  )
}
