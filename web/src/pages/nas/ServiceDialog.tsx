import { useEffect, useState } from 'react'
import { change, type Options, type Sharing } from '../../api/sharing'
import { Checkbox } from '../../components/form'
import { Dialog } from '../../components/overlay'
import { DialogActions } from '../../components/ui'
import { Setup } from './Setup'
import { t } from '../../lib/i18n'

export type ServiceId = 'smb' | 'nfs'

/** Settings of one file service */
export function ServiceDialog({ s, id, onClose }: { s: Sharing; id: ServiceId | null; onClose: () => void }) {
  const [shown, setShown] = useState<ServiceId>('smb')
  const [o, setO] = useState<Options>(s.options)
  const [busy, setBusy] = useState(false)
  useEffect(() => {
    if (!id) return
    setShown(id)
    setO(s.options)
  }, [id])
  const smb = shown === 'smb'
  const locked = !!(s.setup || s.update)
  const rows: { on: boolean; set: Partial<Options>; title: string; desc: string }[] = smb
    ? [
        {
          on: !o.hidden && !locked,
          set: { hidden: !o.hidden },
          title: t`Show in the Windows Network folder`,
          desc: t`Find this NAS without typing an address. It always appears in the Finder on a Mac`,
        },
        { on: o.smb3, set: { smb3: !o.smb3 }, title: t`SMB 3 only`, desc: t`More secure. Windows 7 and some older TVs and media players won't be able to connect` },
        {
          on: o.encrypt,
          set: { encrypt: !o.encrypt },
          title: t`Require encryption`,
          desc: t`Keeps others on the same network from snooping. It's a little slower, and devices without encryption support won't connect`,
        },
      ]
    : [
        { on: o.nfs4, set: { nfs4: !o.nfs4 }, title: t`NFS 4 only`, desc: t`Uses only port 2049. Older devices won't connect. The service restarts briefly when you save` },
        { on: o.async, set: { async: !o.async }, title: t`Faster writes`, desc: t`Confirms writes before they reach the drive. A sudden power loss may corrupt files written in the last few seconds` },
      ]
  const save = async () => {
    setBusy(true)
    const ok = await change('PUT', 'services', o, t`${shown.toUpperCase()} settings saved`)
    setBusy(false)
    if (ok) onClose()
  }
  return (
    <Dialog
      open={!!id}
      onClose={onClose}
      title={t`${shown.toUpperCase()} settings`}
      footer={
        <DialogActions onCancel={onClose} onClick={() => void save()} loading={busy} disabled={locked}>
          {t`Save`}
        </DialogActions>
      }
    >
      <div className="space-y-6">
        <Setup command={s.setup || s.update} />
        <div className="space-y-4">
          {rows.map((r) => (
            <Checkbox key={r.title} checked={r.on} disabled={locked} onChange={() => setO({ ...o, ...r.set })}>
              <span className="block">{r.title}</span>
              <span className="mt-0.5 block text-xs leading-5 text-sub">{r.desc}</span>
            </Checkbox>
          ))}
        </div>
      </div>
    </Dialog>
  )
}
