import { useEffect, useState } from 'react'
import { restarting } from '../api/system'
import { useStore } from '../lib/store'
import { Button, Spinner } from './ui'
import { t } from '../lib/i18n'

/** Covers the whole page on restart or shutdown, dimming and blurring the page behind: restart waits for the NAS to stop, then to come back, then refreshes automatically */
export function RebootScreen() {
  const r = useStore(restarting)
  const [now, setNow] = useState(() => Date.now())
  useEffect(() => {
    if (!r) return
    const t = setInterval(() => setNow(Date.now()), 1000)
    return () => clearInterval(t)
  }, [r])
  if (!r) return null
  const s = Math.max(0, Math.floor((now - r.since) / 1000))
  const clock = `${Math.floor(s / 60)}:${String(s % 60).padStart(2, '0')}`
  const off = r.state === 'off' || r.state === 'halted'
  const waiting = r.state !== 'failed' && r.state !== 'halted'
  const title = { failed: t`Haven't reconnected yet`, down: t`Starting up…`, up: t`Stopping services…`, off: t`Shutting down…`, halted: t`Shut down@state` }[r.state]
  return (
    <div
      role="alertdialog"
      aria-live="polite"
      aria-label={title}
      className="fixed inset-0 z-[200] flex animate-fade-in flex-col items-center justify-center gap-5 bg-black/70 px-6 text-center text-white backdrop-blur-md"
    >
      {waiting && <Spinner size={28} className="text-accent" />}
      <div>
        <h1 className="text-xl font-semibold tracking-tight">{title}</h1>
        <p className="mt-2 text-sm text-white/60">
          {off
            ? t`Press the power button on the device to turn it back on`
            : r.state === 'failed'
              ? t`Check the power and network cable, or try again later`
              : t`This usually takes 1 to 3 minutes. The page reopens when done`}
        </p>
      </div>
      {waiting && <span className="font-mono text-sm text-white/40 tabular-nums">{clock}</span>}
      {(r.state === 'failed' || r.state === 'halted') && <Button onClick={() => location.reload()}>{t`Reconnect`}</Button>}
    </div>
  )
}
