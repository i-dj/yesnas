import { useEffect, useState } from 'react'
import { joinWifi, scanWifi, type Iface, type Wifi } from '../../../api/system'
import { Icon } from '../../../components/Icon'
import { ICON } from '../../../components/icons'
import { Input } from '../../../components/form'
import { Dialog } from '../../../components/overlay'
import { Button, Spinner } from '../../../components/ui'
import { cn } from '../../../lib/cn'
import { useLast } from '../../../lib/hooks'
import { t } from '../../../lib/i18n'

/** Search and connect to wireless networks */
export function WifiDialog({ iface, onClose }: { iface: Iface | null; onClose: () => void }) {
  const f = useLast(iface)
  const [list, setList] = useState<Wifi[] | null>(null)
  const [error, setError] = useState('')
  const [picked, setPicked] = useState('')
  const [pass, setPass] = useState('')
  const [round, setRound] = useState(0)
  const id = iface?.id
  useEffect(() => {
    if (!id) return
    let live = true
    setList(null)
    setError('')
    setPicked('')
    setPass('')
    scanWifi(id).then(
      (l) => live && setList(l),
      (e: Error) => live && (setList([]), setError(e.message)),
    )
    return () => {
      live = false
    }
  }, [id, round])

  const join = (w: Wifi) => {
    if (!f || (w.lock === 'psk' && pass.length < 8)) return
    void joinWifi(f.id, w.ssid, w.lock === 'psk' ? pass : '')
    onClose()
  }

  return (
    <Dialog
      open={!!iface}
      onClose={onClose}
      size="sm"
      title={t`Choose Wi-Fi`}
      desc={t`When a cable is also connected, the cable is used first`}
      footer={
        <>
          {f?.saved && (
            <Button
              className="mr-auto"
              onClick={() => {
                void joinWifi(f.id, '')
                onClose()
              }}
            >
              {t`Disconnect and forget`}
            </Button>
          )}
          <Button icon={ICON.refresh} disabled={!list} onClick={() => setRound((n) => n + 1)}>
            {t`Scan again`}
          </Button>
        </>
      }
    >
      {!list ? (
        <p className="flex items-center justify-center gap-2 py-12 text-[13px] text-sub">
          <Spinner size={14} />
          {t`Scanning`}
        </p>
      ) : !list.length ? (
        <p className={cn('py-12 text-center text-[13px]', error ? 'text-red-300' : 'text-sub')}>{error || t`No wireless networks found nearby`}</p>
      ) : (
        <ul className="max-h-[340px] divide-y divide-edge overflow-y-auto rounded-lg border border-edge">
          {list.map((w) => {
            const on = f?.ssid === w.ssid
            const open = picked === w.ssid
            return (
              <li key={w.ssid}>
                <button
                  type="button"
                  disabled={w.lock === 'other'}
                  aria-expanded={open}
                  onClick={() => (setPicked(open ? '' : w.ssid), setPass(''))}
                  className="flex h-11 w-full items-center gap-3 px-3.5 text-left text-sm transition-colors enabled:hover:bg-hover disabled:text-mute"
                >
                  <span className="min-w-0 flex-1 truncate">{w.ssid}</span>
                  {on && <span className="text-xs text-ok">{t`Connected`}</span>}
                  {w.lock === 'other' && <span className="text-xs">{t`Unsupported security`}</span>}
                  {w.lock === 'psk' && <Icon d={ICON.lock} size={13} className="text-sub" />}
                  <Signal dbm={w.signal} />
                </button>
                {open && (
                  <form
                    className="flex gap-2 px-3.5 pb-3"
                    onSubmit={(e) => {
                      e.preventDefault()
                      join(w)
                    }}
                  >
                    {w.lock === 'psk' ? (
                      <Input
                        autoFocus
                        type="password"
                        autoComplete="off"
                        aria-label={t`Password for ${w.ssid}`}
                        placeholder={t`Password, at least 8 characters`}
                        value={pass}
                        maxLength={63}
                        onChange={(e) => setPass(e.target.value)}
                        className="min-w-0 flex-1"
                      />
                    ) : (
                      <span className="flex-1 self-center text-xs text-orange-300">{t`Open network. Others may be able to see your traffic`}</span>
                    )}
                    <Button type="submit" variant="primary" disabled={w.lock === 'psk' && pass.length < 8}>
                      {t`Join`}
                    </Button>
                  </form>
                )}
              </li>
            )
          })}
        </ul>
      )}
    </Dialog>
  )
}

/** Signal: 4 bars */
function Signal({ dbm }: { dbm: number }) {
  const n = dbm >= -55 ? 4 : dbm >= -65 ? 3 : dbm >= -75 ? 2 : 1
  return (
    <span role="img" aria-label={t`Signal: ${n} of 4 bars`} className="flex h-3 items-end gap-[2px]">
      {[1, 2, 3, 4].map((i) => (
        <span key={i} style={{ height: i * 3 }} className={cn('w-[3px] rounded-[1px]', i <= n ? 'bg-ink' : 'bg-track')} />
      ))}
    </span>
  )
}
