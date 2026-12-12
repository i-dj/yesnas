import { FitAddon } from '@xterm/addon-fit'
import { Terminal } from '@xterm/xterm'
import '@xterm/xterm/css/xterm.css'
import { useEffect, useRef, useState, type RefObject } from 'react'
import { cn } from '../lib/cn'
import { t, theme } from '../lib/i18n'

export type TermApi = {
  /** Send to the terminal as if typed on a keyboard */
  send: (text: string) => void
  /** Show on screen only, don't send to the server */
  print: (text: string) => void
  focus: () => void
  /** A program holds the terminal (vim, top, etc.), commands can't be entered now */
  busy: () => boolean
}

export const THEME = {
  background: '#0c0d11',
  foreground: '#d5d8df',
  cursor: '#d5d8df',
  cursorAccent: '#0c0d11',
  selectionBackground: '#3b82f64d',
  black: '#1b1e26',
  red: '#f28b82',
  green: '#7ddc9a',
  yellow: '#e8c872',
  blue: '#82b7ff',
  magenta: '#c3a6ff',
  cyan: '#7fd6e0',
  white: '#d5d8df',
  brightBlack: '#6f7582',
  brightRed: '#ff9e96',
  brightGreen: '#9beeb3',
  brightYellow: '#f5da8c',
  brightBlue: '#a5ccff',
  brightMagenta: '#d6c1ff',
  brightCyan: '#a0e8f0',
  brightWhite: '#ffffff',
}
/** Terminal for the light theme: white background, darker colors */
const LIGHT = {
  background: '#fbfbfc',
  foreground: '#1d1d1f',
  cursor: '#1d1d1f',
  cursorAccent: '#fbfbfc',
  selectionBackground: '#2f72f033',
  black: '#1d1d1f',
  red: '#c62f25',
  green: '#21803f',
  yellow: '#946200',
  blue: '#1f62c4',
  magenta: '#8a3fc8',
  cyan: '#127a8a',
  white: '#8a8e97',
  brightBlack: '#63666e',
  brightRed: '#e0453a',
  brightGreen: '#2b9a50',
  brightYellow: '#ad7a00',
  brightBlue: '#2f72f0',
  brightMagenta: '#a052e0',
  brightCyan: '#1693a6',
  brightWhite: '#b6bac2',
}
const termTheme = () => (theme() === 'light' ? LIGHT : THEME)
/** Message printed in the terminal after disconnecting */
const lost = (why: string) => t`${why || t`Disconnected`}. Press Return to reconnect.`

/** A real terminal connected to the server; reconnects when path changes */
export function Term({
  path,
  active = true,
  api,
  onCwd,
  onExit,
  className,
}: {
  path: string
  active?: boolean
  api?: RefObject<TermApi | null>
  onCwd?: (dir: string) => void
  onExit?: () => void
  className?: string
}) {
  const box = useRef<HTMLDivElement>(null)
  const focus = useRef(() => {})
  const [round, setRound] = useState(0)
  const on = useRef({ onCwd, onExit })
  on.current = { onCwd, onExit }

  useEffect(() => {
    const t = new Terminal({ theme: termTheme(), fontFamily: 'ui-monospace, SFMono-Regular, Menlo, Consolas, monospace', fontSize: 13, lineHeight: 1.25, cursorBlink: true, scrollback: 5000 })
    const fitter = new FitAddon()
    t.loadAddon(fitter)
    t.open(box.current!)
    // Switch along with the theme change
    const recolor = new MutationObserver(() => (t.options.theme = termTheme()))
    recolor.observe(document.documentElement, { attributes: true, attributeFilter: ['data-theme'] })
    const ws = new WebSocket(`${location.protocol === 'https:' ? 'wss' : 'ws'}://${location.host}/api/v1/terminal/${path}`)
    ws.binaryType = 'arraybuffer'
    const enc = new TextEncoder()
    const send = (text: string) => ws.readyState === WebSocket.OPEN && ws.send(enc.encode(text))
    const resize = () => ws.readyState === WebSocket.OPEN && ws.send(JSON.stringify({ cols: t.cols, rows: t.rows }))
    // Hidden tabs have no size; compute after they are shown
    const fit = () => box.current?.clientWidth && fitter.fit()
    let gone = false
    let busy = true

    ws.onopen = () => (fit(), resize(), t.focus())
    ws.onmessage = (e) => {
      if (typeof e.data === 'string') {
        const m: { cwd: string; busy: boolean } = JSON.parse(e.data)
        busy = m.busy
        if (m.cwd) on.current.onCwd?.(m.cwd)
      } else t.write(new Uint8Array(e.data))
    }
    ws.onclose = (e) => {
      if (gone) return
      if (e.code === 1000) on.current.onExit?.()
      else t.write(`\r\n\x1b[90m${lost(e.reason)}\x1b[0m\r\n`)
    }
    t.onData((d) => {
      if (ws.readyState === WebSocket.CLOSED && d === '\r') setRound((n) => n + 1)
      else send(d)
    })
    t.onBinary((d) => ws.readyState === WebSocket.OPEN && ws.send(Uint8Array.from(d, (c) => c.charCodeAt(0))))
    t.onResize(resize)
    const watch = new ResizeObserver(fit)
    watch.observe(box.current!)
    focus.current = () => t.focus()
    if (api) api.current = { send, print: (s) => t.write(s), focus: () => t.focus(), busy: () => busy || ws.readyState !== WebSocket.OPEN }
    return () => {
      gone = true
      watch.disconnect()
      ws.close()
      recolor.disconnect()
      t.dispose()
    }
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, [path, round])
  useEffect(() => {
    if (active) focus.current()
  }, [active])

  return (
    <div className={cn('min-h-0 bg-term py-3 pr-1 pl-4', !active && 'hidden', className)}>
      <div ref={box} className="size-full overflow-hidden" />
    </div>
  )
}
