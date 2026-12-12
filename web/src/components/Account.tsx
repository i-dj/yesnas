import { cn } from '../lib/cn'
import { useEffect, useState, type FormEvent, type ReactNode } from 'react'
import { account, changePassword, post } from '../api/auth'
import { loadSharing } from '../api/sharing'
import { confirm } from '../lib/confirm'
import { copyText } from '../lib/copy'
import { qr } from '../lib/qr'
import { useStore } from '../lib/store'
import { toast } from '../lib/toast'
import { Field, Input } from './form'
import { ICON } from './icons'
import { Dialog } from './overlay'
import { Button, DialogActions } from './ui'
import { t } from '../lib/i18n'

const MIN = 8
type Props = { open: boolean; onClose: () => void }

/** Password managers recognize the account by username */
const Name = ({ value }: { value: string }) => <input type="text" name="username" autoComplete="username" value={value} readOnly hidden />

/** Change own password */
export function PasswordDialog({ open, onClose }: Props) {
  const me = useStore(account)?.name ?? ''
  const [f, setF] = useState({ old: '', next: '', again: '' })
  const [err, setErr] = useState<{ at: 'old' | 'next' | 'again'; text: string } | null>(null)
  const [busy, setBusy] = useState(false)
  useEffect(() => {
    if (open) (setF({ old: '', next: '', again: '' }), setErr(null))
  }, [open])
  const send = async (e: FormEvent) => {
    e.preventDefault()
    if (busy) return
    if (!f.old) return setErr({ at: 'old', text: t`Enter your current password` })
    if ([...f.next].length < MIN) return setErr({ at: 'next', text: t`Password must be at least ${MIN} characters` })
    if (f.next !== f.again) return setErr({ at: 'again', text: t`Passwords don't match` })
    setBusy(true)
    const text = await changePassword(me, f.old, f.next)
    setBusy(false)
    if (text) return setErr({ at: 'old', text })
    toast.ok(t`Password changed`, { desc: t`Other devices need to sign in again` })
    onClose()
  }
  const field = (at: 'old' | 'next' | 'again', label: string, hint?: string) => (
    <Field label={label} hint={hint} error={err?.at === at && err.text}>
      {(id) => (
        <Input
          id={id}
          type="password"
          value={f[at]}
          autoFocus={at === 'old'}
          maxLength={128}
          invalid={err?.at === at}
          autoComplete={at === 'old' ? 'current-password' : 'new-password'}
          onChange={(e) => (setF({ ...f, [at]: e.target.value }), setErr(null))}
        />
      )}
    </Field>
  )
  return (
    <Dialog
      open={open}
      onClose={onClose}
      size="sm"
      title={t`Change password`}
      footer={
        <DialogActions onCancel={onClose} form="password-form" loading={busy}>
          {t`Change`}
        </DialogActions>
      }
    >
      <form id="password-form" onSubmit={send} className="space-y-5">
        <Name value={me} />
        {field('old', t`Current password`)}
        {field('next', t`New password`, t`At least ${MIN} characters. Also used for shared folders`)}
        {field('again', t`Confirm`)}
      </form>
    </Dialog>
  )
}

/** Turn two-step verification on or off; on is whether it is currently on */
/** Save the recovery codes as a text file */
function saveRecovery(name: string, code: string) {
  const text = [
    t`YesNAS two-factor authentication recovery code`,
    t`Account: ${name}`,
    t`Recovery code: ${code}`,
    '',
    t`If you lose or replace your phone, use it instead of a verification code when signing in. Two-factor authentication turns off after you use it, so turn it back on.`,
    '',
  ].join('\n')
  const a = document.createElement('a')
  a.href = URL.createObjectURL(new Blob([text], { type: 'text/plain;charset=utf-8' }))
  a.download = t`YesNAS recovery code ${name}.txt`
  a.click()
  setTimeout(() => URL.revokeObjectURL(a.href), 1000)
}

export function TwoDialog({ open, onClose, on }: Props & { on: boolean }) {
  const me = useStore(account)?.name ?? ''
  const [off, setOff] = useState(on) // Fixed when opened; after enabling, the recovery codes still need to be shown
  const [pass, setPass] = useState('')
  const [code, setCode] = useState('')
  const [secret, setSecret] = useState('')
  const [recovery, setRecovery] = useState('')
  const [err, setErr] = useState('')
  const [busy, setBusy] = useState(false)
  useEffect(() => {
    if (open) (setOff(on), setPass(''), setCode(''), setSecret(''), setRecovery(''), setErr(''))
  }, [open])

  const send = async (e: FormEvent) => {
    e.preventDefault()
    if (busy) return
    setBusy(true)
    const r = await post<{ secret?: string; recovery?: string }>(off ? 'two-off' : 'two-on', { password: pass, secret, code })
    setBusy(false)
    if (typeof r === 'string') return setErr(r)
    setErr('')
    if (off) (toast.ok(t`Two-factor authentication turned off`), onClose())
    else if (r.secret) return setSecret(r.secret)
    else setRecovery(r.recovery ?? '')
    void loadSharing()
  }

  // Ask first when clicking outside, as the recovery codes won't be shown again
  const leave = async () => {
    if (await confirm({ title: t`Saved your recovery code?`, desc: t`You won't see it again after closing.`, confirmText: t`Saved` })) onClose()
  }
  const password = (
    <Field label={t`Password`} error={!off && !secret && err}>
      {(id) => <Input id={id} type="password" value={pass} autoFocus autoComplete="current-password" onChange={(e) => (setPass(e.target.value), setErr(''))} />}
    </Field>
  )
  const digits = (hint?: ReactNode) => (
    <Field label={off ? t`Verification code` : t`Enter the 6-digit code shown in the app`} hint={hint} error={err}>
      {(id) => (
        <Input
          id={id}
          value={code}
          autoFocus={!off}
          autoComplete="one-time-code"
          inputMode={off ? undefined : 'numeric'}
          maxLength={off ? 24 : 6}
          placeholder={off ? t`6-digit code` : '000000'}
          className={cn('font-mono', !off && 'text-center text-base tracking-[0.5em] placeholder:tracking-[0.5em]')}
          onChange={(e) => (setCode(off ? e.target.value : e.target.value.replace(/\D/g, '')), setErr(''))}
        />
      )}
    </Field>
  )
  if (recovery)
    return (
      <Dialog
        open={open}
        onClose={leave}
        size="sm"
        title={t`Two-factor authentication turned on`}
        desc={t`If you lose or replace your phone, sign in with this recovery code instead of a verification code. It's shown only once, so keep it safe.`}
        footer={<Button variant="primary" onClick={onClose}>{t`Saved`}</Button>}
      >
        <div className="rounded-lg bg-field px-5 pt-6 pb-4 text-center">
          <div className="text-xs text-sub">{t`Recovery code`}</div>
          <div className="mt-2 flex justify-center gap-3 font-mono text-xl tracking-[0.12em] select-all">
            {recovery.split('-').map((g, i) => (
              <span key={i}>{g}</span>
            ))}
          </div>
          <div className="mt-5 flex justify-center gap-2">
            <Button size="sm" variant="ghost" icon={ICON.copy} onClick={() => void copyText(recovery, t`Recovery code copied`, '')}>
              {t`Copy`}
            </Button>
            <Button size="sm" variant="ghost" icon={ICON.download} onClick={() => saveRecovery(me, recovery)}>
              {t`Download`}
            </Button>
          </div>
        </div>
      </Dialog>
    )
  return (
    <Dialog
      open={open}
      onClose={onClose}
      size="sm"
      title={off ? t`Turn off two-factor authentication` : t`Turn on two-factor authentication`}
      desc={off || secret ? undefined : t`Signing in will also ask for a code from the authenticator on your phone. Other devices will be signed out.`}
      footer={
        <DialogActions onCancel={onClose} form="two-form" loading={busy} disabled={!pass || ((off || !!secret) && !code)}>
          {off ? t`Turn off` : secret ? t`Turn on` : t`Next`}
        </DialogActions>
      }
    >
      <form key={secret} id="two-form" onSubmit={send} className="space-y-5">
        <Name value={me} />
        {off ? (
          <>
            {password}
            {digits(t`You can also enter a recovery code`)}
          </>
        ) : secret ? (
          <>
            <Scan secret={secret} name={me} />
            {digits()}
          </>
        ) : (
          password
        )}
      </form>
    </Dialog>
  )
}

/** QR code; on a phone, a tap opens the authenticator directly */
function Scan({ secret, name }: { secret: string; name: string }) {
  const who = encodeURIComponent(name)
  const url = `otpauth://totp/YesNAS${who.length < 24 ? `:${who}` : ''}?secret=${secret}&issuer=YesNAS`
  const path = qr(url)
    .flatMap((row, y) => row.map((on, x) => (on ? `M${x} ${y}h1v1h-1z` : '')))
    .join('')
  return (
    <div className="flex items-center gap-5 max-sm:flex-col max-sm:text-center">
      <a href={url} aria-label={t`Open in authenticator`} className="shrink-0 rounded-lg bg-white p-2.5">
        <svg viewBox="0 0 37 37" className="size-36" shapeRendering="crispEdges" aria-hidden="true">
          <path d={path} fill="#000" />
        </svg>
      </a>
      <div className="min-w-0 text-[13px]">
        <p className="font-medium">{t`Scan with an authenticator app on your phone`}</p>
        <p className="mt-1.5 leading-relaxed text-sub">{t`The built-in Passwords app on iPhone, Google Authenticator, Microsoft Authenticator, 1Password and Authy all work.`}</p>
        <button type="button" onClick={() => void copyText(secret, t`Key copied`, '')} className="mt-3 text-accent hover:underline">
          {t`Can't scan? Copy the key`}
        </button>
      </div>
    </div>
  )
}
