import { useState, type FormEvent } from 'react'
import { failed } from '../lib/http'
import { t } from '../lib/i18n'
import { sendFeedback } from '../lib/report'
import { toast } from '../lib/toast'
import { Dialog } from './overlay'
import { Icon } from './Icon'
import { ICON } from './icons'
import { Button } from './ui'

const MAX = 1000
const SEND_KEY = /Mac|iPhone|iPad/.test(navigator.userAgent) ? '⌘ Enter' : 'Ctrl Enter'

/** Write to the people who make YesNAS. Closing it keeps the draft; only sending clears it */
export function FeedbackDialog({ open, onClose }: { open: boolean; onClose: () => void }) {
  const [text, setText] = useState('')
  const [busy, setBusy] = useState(false)
  const send = async (e?: FormEvent) => {
    e?.preventDefault()
    if (busy || !text.trim()) return
    setBusy(true)
    try {
      await sendFeedback(text.trim())
      toast.ok(t`Thanks for your feedback`)
      setText('')
      onClose()
    } catch (err) {
      failed(err, t`Couldn't send the feedback`)
    }
    setBusy(false)
  }
  return (
    <Dialog
      open={open}
      onClose={onClose}
      title={
        <span className="flex items-center gap-2.5">
          <Icon d={ICON.chatText} size={20} stroke={1.7} className="shrink-0 text-accent" />
          {t`Send feedback`}
        </span>
      }
      desc={t`Did you run into a problem with YesNAS, or do you have a suggestion?`}
    >
      <form onSubmit={send}>
        <div className="relative">
          <textarea
            data-autofocus
            rows={6}
            value={text}
            maxLength={MAX}
            onChange={(e) => setText(e.target.value)}
            onKeyDown={(e) => e.key === 'Enter' && (e.metaKey || e.ctrlKey) && !e.nativeEvent.isComposing && void send()}
            placeholder={t`Write down your thoughts…`}
            aria-label={t`Send feedback`}
            className="field block h-auto resize-none rounded-xl bg-canvas px-4 pt-3.5 pb-9 text-sm leading-6"
          />
          <span className="pointer-events-none absolute right-4 bottom-3 text-xs text-sub">{text.length < MAX - 100 ? t`${text.length} characters` : `${text.length} / ${MAX}`}</span>
        </div>
        <div className="mt-5 flex items-center justify-end gap-2">
          <span className="mr-auto text-xs text-sub max-sm:hidden">{t`${SEND_KEY} to send`}</span>
          <Button variant="ghost" onClick={onClose}>{t`Cancel`}</Button>
          <Button variant={text.trim() ? 'primary' : 'secondary'} type="submit" icon={ICON.send} loading={busy} disabled={!text.trim()}>
            {t`Send feedback@button`}
          </Button>
        </div>
      </form>
    </Dialog>
  )
}
