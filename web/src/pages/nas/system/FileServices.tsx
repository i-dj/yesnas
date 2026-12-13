import { useState } from 'react'
import { change, sharing } from '../../../api/sharing'
import { saveSystem, system, type System } from '../../../api/system'
import { Field, Input } from '../../../components/form'
import { Dialog } from '../../../components/overlay'
import { portError } from '../../../lib/net'
import { ICON } from '../../../components/icons'
import { CardTitle, DialogActions, IconButton, Toggle } from '../../../components/ui'
import { confirm } from '../../../lib/confirm'
import { useStore } from '../../../lib/store'
import { ServiceDialog, type ServiceId } from '../ServiceDialog'
import { t } from '../../../lib/i18n'

const SERVICES: { id: ServiceId; name: string; desc: string }[] = [
  { id: 'smb', name: 'SMB', desc: t`Access shared folders from Windows, Mac and phones` },
  { id: 'nfs', name: 'NFS', desc: t`Mount shared folders from Linux and other NAS devices` },
]

/** File services: switches take effect immediately; addresses are under "General" */
export function FileServices() {
  const s = useStore(sharing)
  const [open, setOpen] = useState<ServiceId | null>(null)
  const [ftp, setFtp] = useState(false)
  const sys = useStore(system)
  const f = sys?.ftp
  if (!s) return null
  const toggle = async (x: (typeof SERVICES)[number], on: boolean) => {
    const manual = x.id === 'smb' && s.manual.length ? t`, including the manually configured ${s.manual.map((m) => m.name).join(t`, `)}` : ''
    const ok =
      on ||
      (await confirm({ title: t`Turn off ${x.name}?`, desc: t`Devices using it will disconnect, and all ${x.name} shares will be unavailable${manual}.`, confirmText: t`Turn off`, danger: true }))
    if (ok) void change('POST', `services/${x.name}`, { on }, on ? t`${x.name} is turned on` : t`${x.name} is turned off`)
  }
  const noNfs = s.service.nfs && !s.shares.some((x) => x.proto.includes('NFS') && x.path)
  return (
    <section className="card">
      <CardTitle title={t`File services`} />
      <div className="divide-y divide-edge">
        {SERVICES.map((x) => (
          <div key={x.id} className="flex min-h-[60px] items-center gap-3 px-5 py-3">
            <div className="min-w-0 flex-1">
              <div className="text-sm font-medium">{x.name}</div>
              <div className="mt-0.5 truncate text-xs text-sub">{x.id === 'nfs' && noNfs ? t`No shares use NFS yet. Edit a shared folder and select NFS under Protocols.` : x.desc}</div>
            </div>
            <IconButton label={t`${x.name} settings`} d={ICON.gear} onClick={() => setOpen(x.id)} />
            <Toggle on={s.service[x.id]} label={t`${x.name} service`} onChange={(v) => void toggle(x, v)} />
          </div>
        ))}
        {f?.installed && (
          <div id="row-ftp" className="flex min-h-[60px] items-center gap-3 px-5 py-3">
            <div className="min-w-0 flex-1">
              <div className="text-sm font-medium">FTP</div>
              <div className="mt-0.5 truncate text-xs text-sub">{f.on ? t`Unencrypted, local network only` : t`File transfer for older devices and apps. Unencrypted`}</div>
            </div>
            <IconButton label={t`FTP settings`} d={ICON.gear} onClick={() => setFtp(true)} />
            <Toggle on={f.on} label={t`FTP service`} onChange={(v) => void toggleFtp(f, v)} />
          </div>
        )}
      </div>
      <ServiceDialog s={s} id={open} onClose={() => setOpen(null)} />
      {sys && <FtpDialog s={sys} open={ftp} onClose={() => setFtp(false)} />}
    </section>
  )
}

const toggleFtp = async (f: System['ftp'], on: boolean) => {
  const ok = await confirm(
    on
      ? {
          title: t`Turn on FTP?`,
          desc: t`FTP passwords and files are not encrypted, so others on the same network can see them. System accounts sign in with their own password and see the shared folders. Port ${f.port}.`,
          confirmText: t`Turn on`,
        }
      : { title: t`Turn off FTP?`, desc: t`Devices using FTP will disconnect.`, confirmText: t`Turn off`, danger: true },
  )
  if (ok) void saveSystem('ftp', { on, port: f.port, from: f.from, to: f.to }, on ? t`FTP turned on` : t`FTP turned off`)
}

function FtpDialog({ s, open, onClose }: { s: System; open: boolean; onClose: () => void }) {
  const [port, setPort] = useState('')
  const [from, setFrom] = useState('')
  const [to, setTo] = useState('')
  const [busy, setBusy] = useState(false)
  const [last, setLast] = useState(false)
  if (open !== last) {
    setLast(open)
    if (open) {
      setPort(String(s.ftp.port))
      setFrom(s.ftp.from ? String(s.ftp.from) : '')
      setTo(s.ftp.to ? String(s.ftp.to) : '')
    }
  }
  const taken = [s.sshPort, s.web.http, s.web.https, 445, 139, 2049]
  const e1 = portError(port, taken, 21)
  const range = from !== '' || to !== ''
  const e2 = range && (!(+from >= 1024 && +to <= 65535 && +from <= +to) || +to - +from > 2000) ? t`Must be between 1024 and 65535, up to 2000 ports` : ''
  const save = async () => {
    setBusy(true)
    const ok = await saveSystem('ftp', { on: s.ftp.on, port: +port, from: range ? +from : 0, to: range ? +to : 0 }, t`FTP settings saved`)
    setBusy(false)
    if (ok) onClose()
  }
  return (
    <Dialog
      open={open}
      onClose={onClose}
      size="sm"
      title={t`FTP settings`}
      desc={t`System accounts sign in with their own password and see the shared folders. 3 wrong passwords in a row disconnects.`}
      footer={
        <DialogActions onCancel={onClose} disabled={!!(e1 || e2)} loading={busy} onClick={() => void save()}>
          {t`Save`}
        </DialogActions>
      }
    >
      <div className="space-y-5">
        <Field label={t`Port`} error={e1}>
          {(id) => <Input id={id} value={port} onChange={(e) => setPort(e.target.value.trim())} inputMode="numeric" className="font-mono" invalid={!!e1} />}
        </Field>
        <Field label={t`Passive ports`} hint={t`To use FTP from the internet, forward these ports on your router. Leave blank to let the system choose`} error={e2}>
          {(id) => (
            <div className="flex items-center gap-2">
              <Input id={id} value={from} onChange={(e) => setFrom(e.target.value.trim())} placeholder="50000" inputMode="numeric" className="font-mono" invalid={!!e2} />
              <span className="text-sub">–</span>
              <Input value={to} onChange={(e) => setTo(e.target.value.trim())} placeholder="50100" inputMode="numeric" className="font-mono" invalid={!!e2} aria-label={t`Passive port range end`} />
            </div>
          )}
        </Field>
      </div>
    </Dialog>
  )
}
