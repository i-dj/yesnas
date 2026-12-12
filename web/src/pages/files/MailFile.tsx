import { useEffect, useState } from 'react'
import type { Entry } from '../../api/files'
import { loadNotify, notify } from '../../api/notify'
import { Field, Input } from '../../components/form'
import { Dialog } from '../../components/overlay'
import { DialogActions } from '../../components/ui'
import { attempt, request } from '../../lib/http'
import { emailError } from '../../lib/net'
import { useStore } from '../../lib/store'
import { MailDialog } from '../nas/system/Notify'
import { t } from '../../lib/i18n'

const LAST = 'files.mailTo'

/** Send files as attachments; set up the sender email first if there is none */
export function MailFile({ entry: e, open, onClose }: { entry: Entry; open: boolean; onClose: () => void }) {
  const n = useStore(notify)
  const [to, setTo] = useState('')
  const [note, setNote] = useState('')
  const [tried, setTried] = useState(false)
  const [busy, setBusy] = useState(false)
  useEffect(() => {
    if (!open) return
    void loadNotify()
    setTo(localStorage.getItem(LAST) ?? '')
    setNote('')
    setTried(false)
  }, [open])
  if (!n) return null
  const list = to.split(/[,\uff0c;\uff1b\u3001\s]+/).filter(Boolean) // also full-width separators
  const error = list.length ? (list.map(emailError).find(Boolean) ?? '') : t`Enter a recipient`
  const send = async () => {
    setTried(true)
    if (error || busy) return
    setBusy(true)
    const ok = await attempt(request('/api/v1/files/mail', 'POST', { path: e.path, to: list.join(','), note }), t`Sent`)
    setBusy(false)
    if (!ok) return
    localStorage.setItem(LAST, list.join(', '))
    onClose()
  }
  return (
    <>
      <MailDialog n={n} open={open && !n.mail.saved} onClose={() => notify.get()?.mail.saved || onClose()} sender />
      <Dialog
        open={open && n.mail.saved}
        onClose={onClose}
        size="sm"
        title={t`Send by email`}
        desc={e.name}
        footer={
          <DialogActions onCancel={onClose} form="mail-file" loading={busy}>
            {t`Send`}
          </DialogActions>
        }
      >
        <form
          id="mail-file"
          className="space-y-4"
          onSubmit={(x) => {
            x.preventDefault()
            void send()
          }}
        >
          <Field label={t`To`} error={tried && error}>
            {(id) => (
              <Input id={id} inputMode="email" value={to} onChange={(x) => setTo(x.target.value)} placeholder="name@example.com" autoCapitalize="off" spellCheck={false} invalid={tried && !!error} />
            )}
          </Field>
          <Field label={t`Message`}>{(id) => <Input id={id} value={note} onChange={(x) => setNote(x.target.value)} placeholder={t`Optional`} autoComplete="off" />}</Field>
        </form>
      </Dialog>
    </>
  )
}
