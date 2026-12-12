import { Terminal } from '@xterm/xterm'
import '@xterm/xterm/css/xterm.css'
import { useEffect, useRef } from 'react'
import { THEME } from '../../components/Term'

// Rows and columns are fixed; when the window changes only the font size changes: the virtual serial port cannot tell the system the terminal got bigger
const LINE = 1.08

/** Linux text console, the font is shown by the browser */
export default function VmTerm({ id, onState }: { id: string; onState: (on: boolean) => void }) {
  const box = useRef<HTMLDivElement>(null)
  const state = useRef(onState)
  state.current = onState
  useEffect(() => {
    const el = box.current!
    // A monospace font's character width is about 0.6 of the font size; on a phone not below 11, scroll sideways to see
    const probe = document.createElement('canvas').getContext('2d')!
    const fontFamily = 'ui-monospace, SFMono-Regular, Menlo, Consolas, monospace'
    probe.font = `100px ${fontFamily}`
    const ratio = probe.measureText('0').width / 100 || 0.6
    let size = { cols: 120, rows: 36 }
    // Old systems have fewer rows and columns, and the font size is still based on 120 columns, otherwise it is too big
    const fit = () => Math.max(11, Math.floor(Math.min(el.clientWidth / Math.max(size.cols, 120) / ratio, el.clientHeight / Math.max(size.rows, 36) / LINE / 1.2) * 4) / 4)
    const t = new Terminal({ ...size, theme: { ...THEME, background: '#00000000' }, allowTransparency: true, fontFamily, fontSize: fit(), lineHeight: LINE, cursorBlink: true, scrollback: 5000 })
    t.open(el)
    const ws = new WebSocket(`${location.origin.replace(/^http/, 'ws')}/api/v1/vms/${id}/terminal`)
    ws.binaryType = 'arraybuffer'
    const enc = new TextEncoder()
    // When replaying earlier output, the terminal would answer the queries in it again; this must not be sent out
    let ready = false
    let first = true
    const type = (s: string) => ready && ws.readyState === WebSocket.OPEN && ws.send(enc.encode(s))
    ws.onmessage = (e) => {
      if (typeof e.data === 'string') {
        size = JSON.parse(e.data)
        t.resize(size.cols, size.rows)
        t.options.fontSize = fit()
        return
      }
      const b = new Uint8Array(e.data as ArrayBuffer)
      if (!first) return t.write(b)
      first = false
      t.write(b, () => {
        ready = true
        state.current(true)
        t.focus()
      })
    }
    let gone = false
    ws.onclose = () => !gone && state.current(false)
    t.onData(type)
    const watch = new ResizeObserver(() => {
      if (el.clientWidth) t.options.fontSize = fit()
    })
    watch.observe(el)
    return () => {
      gone = true
      watch.disconnect()
      ws.close()
      t.dispose()
    }
  }, [id])
  return <div ref={box} className="size-full overflow-x-auto overflow-y-hidden [&_.xterm-viewport]:bg-transparent!" />
}
