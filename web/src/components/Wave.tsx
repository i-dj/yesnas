import { useEffect, useRef } from 'react'

const COLS = 104
const ROWS = 48

/** A slowly undulating field of light dots fading into the distance; still when the system asks for reduced motion */
export function Wave({ className }: { className?: string }) {
  const ref = useRef<HTMLCanvasElement>(null)
  useEffect(() => {
    const el = ref.current
    const g = el?.getContext('2d')
    if (!el || !g) return
    const still = matchMedia('(prefers-reduced-motion: reduce)').matches
    const tilt = { x: 0, to: 0 } // tilt slightly left and right following the mouse
    let frame = 0
    const draw = (ms: number) => {
      const dpr = Math.min(devicePixelRatio, 2)
      const w = el.clientWidth
      const h = el.clientHeight
      if (el.width !== Math.round(w * dpr) || el.height !== Math.round(h * dpr)) [el.width, el.height] = [Math.round(w * dpr), Math.round(h * dpr)]
      g.setTransform(dpr, 0, 0, dpr, 0, 0)
      g.clearRect(0, 0, w, h)
      const time = ms / 1800
      tilt.x += (tilt.to - tilt.x) * 0.04
      for (let r = ROWS - 1; r >= 0; r--) {
        // rows farther away are packed denser and dimmer
        const z = r / (ROWS - 1)
        const depth = 1 + z * z * 5
        for (let c = 0; c < COLS; c++) {
          const x = (c / (COLS - 1)) * 2 - 1
          const y = Math.sin(x * 4.2 + time + z * 3) * 0.6 + Math.cos(z * 7 - time * 1.3 + x * 1.6) * 0.4
          const px = w / 2 + ((x + tilt.x * z * 0.5) * Math.max(w, 900) * 1.1) / depth
          if (px < -4 || px > w + 4) continue
          const py = h * 0.3 + (h * 0.7 - y * h * 0.1) / depth
          const glow = (y + 1) / 2 // wave crests are brighter
          const edge = 1 - Math.min(1, Math.abs(px / w - 0.5) * 1.7)
          const a = (1 - z * 0.85) * (0.2 + glow * 0.8) * (0.4 + edge * 0.6)
          const s = (1 + glow * 1.8) / Math.sqrt(depth)
          g.globalAlpha = a
          g.fillStyle = glow > 0.78 ? '#a9c8ff' : glow > 0.45 ? '#6ea3ff' : '#4c6fff'
          g.beginPath()
          g.arc(px, py, s, 0, 7)
          g.fill()
        }
      }
      if (!still) frame = requestAnimationFrame(draw)
    }
    const move = (e: PointerEvent) => (tilt.to = e.clientX / innerWidth - 0.5)
    const again = () => still && draw(0)
    addEventListener('pointermove', move)
    addEventListener('resize', again)
    frame = requestAnimationFrame(draw)
    return () => {
      cancelAnimationFrame(frame)
      removeEventListener('pointermove', move)
      removeEventListener('resize', again)
    }
  }, [])
  return <canvas ref={ref} aria-hidden className={className} />
}
