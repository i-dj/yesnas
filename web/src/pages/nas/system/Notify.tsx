import { useState, type ReactNode } from 'react'
import { channelCount, notify, PUSH_KINDS, pushKey, saveNotify, testNotify, type MailSettings, type Notify as Config, type PushKind } from '../../../api/notify'
import { CheckRow, SettingRow } from '../../../components/Settings'
import { Field, Input, Select } from '../../../components/form'
import { Dialog } from '../../../components/overlay'
import { Button, Callout, CardTitle, Toggle } from '../../../components/ui'
import { prompt } from '../../../lib/confirm'
import { emailError } from '../../../lib/net'
import { useStore } from '../../../lib/store'
import { t } from '../../../lib/i18n'

export function Notify() {
  const n = useStore(notify)
  const [push, setPush] = useState(false)
  const [mail, setMail] = useState(false)
  const [testing, setTesting] = useState(false)
  if (!n) return null
  const channels = channelCount(n)
  // If the last send failed, show the reason in the description
  const note = (name: string, text: ReactNode) => (n.errors[name] ? <span className="text-red-300">{t`Couldn't send: ${n.errors[name]}`}</span> : text)
  const test = async () => {
    setTesting(true)
    await testNotify()
    setTesting(false)
  }
  const ev = (k: keyof typeof n.events, title: string, desc: string) => (
    <CheckRow title={title} desc={desc} checked={n.events[k]} onChange={(v) => void saveNotify({ events: { ...n.events, [k]: v } }, v ? t`${title} turned on` : t`${title} turned off`)} />
  )
  const kind = PUSH_KINDS.find((k) => k.id === n.push.kind)!
  const editWebhook = async () => {
    const v = await prompt({
      title: 'Webhook',
      desc: t`Events are sent to this address as a JSON POST.`,
      label: t`Address`,
      value: n.webhook.url || 'https://',
      confirmText: t`Save`,
      validate: (x) => (/^https?:\/\/[\w.-]+/.test(x.trim()) ? '' : t`Must start with http:// or https://`),
    })
    if (v) void saveNotify({ webhook: { enabled: true, url: v.trim() } }, t`Webhook saved`)
  }

  return (
    <section id="sys-notify" className="card scroll-mt-20">
      <CardTitle title={t`Notifications`} />
      <SettingRow title={t`Test notification`} desc={channels ? t`${channels} channels on` : t`No channels turned on yet`}>
        <Button size="sm" disabled={!channels} loading={testing} onClick={() => void test()}>
          {t`Send test`}
        </Button>
      </SettingRow>
      <div className="divide-y divide-edge">
        <div>
          <div className="px-5 py-2.5 text-xs text-sub">{t`Channels`}</div>
          <CheckRow
            title={t`Push services`}
            desc={note('Push service', n.push.saved ? kind.name : t`Supports Bark, ServerChan, WeCom and Telegram`)}
            checked={n.push.enabled}
            onChange={(v) => (n.push.saved ? void saveNotify({ push: { ...n.push, enabled: v } }, v ? t`Push services turned on` : t`Push services turned off`) : setPush(true))}
          >
            <Button size="sm" onClick={() => setPush(true)}>
              {t`Configure`}
            </Button>
          </CheckRow>
          <CheckRow
            title={t`Email@channel`}
            desc={note('Email', n.mail.saved ? t`${n.mail.to || n.mail.from || n.mail.user} · via ${n.mail.host}` : t`Send via SMTP`)}
            checked={n.mail.enabled}
            onChange={(v) => (n.mail.saved ? void saveNotify({ mail: { ...n.mail, enabled: v } }, v ? t`Email notifications turned on` : t`Email notifications turned off`) : setMail(true))}
          >
            <Button size="sm" onClick={() => setMail(true)}>
              {t`Configure`}
            </Button>
          </CheckRow>
          <CheckRow
            title="Webhook"
            desc={note('Webhook', n.webhook.url ? <span className="font-mono">{n.webhook.url}</span> : t`Connect to Home Assistant and other automation platforms`)}
            checked={n.webhook.enabled}
            onChange={(v) => void (n.webhook.url ? saveNotify({ webhook: { ...n.webhook, enabled: v } }, v ? t`Webhook turned on` : t`Webhook turned off`) : editWebhook())}
          >
            <Button size="sm" onClick={() => void editWebhook()}>
              {t`Configure`}
            </Button>
          </CheckRow>
        </div>
        <div className="border-t border-edge md:border-t-0">
          <div className="px-5 py-2.5 text-xs text-sub">{t`Notify me about`}</div>
          {ev('disk', t`Drive and pool problems`, t`Declining health, degraded arrays, low space`)}
          {ev('security', t`Security alerts`, t`Intrusion detection changes, viruses found, possible ransomware, blocked IPs`)}
          {ev('login', t`Sign-ins from new devices`, t`When the web page or SSH is signed in from a new address`)}
          {ev('backup', t`Backups`, t`When a backup starts, finishes or fails, with times and sizes, and when an automatic snapshot fails`)}
          {ev('apps', t`Container and VM problems`, t`Unexpected stops, failures to start`)}
          {ev('remote', t`Remote access problems`, t`Failed DDNS updates, certificate renewals or port mappings`)}
          {ev('update', t`Updates and restarts`, t`New updates, updates installed, NAS restarted`)}
          <CheckRow title={t`Critical alerts`} desc={t`Drive failures, pool errors and serious security events. Always sent, even during Do Not Disturb`} checked disabled />
        </div>
        <div>
          <SettingRow title={t`Do Not Disturb`} desc={t`23:00–07:00, only critical alerts are sent. Others wait until morning`}>
            <Toggle on={n.quiet} label={t`Do Not Disturb`} onChange={(v) => void saveNotify({ quiet: v }, v ? t`Do Not Disturb turned on` : t`Do Not Disturb turned off`)} />
          </SettingRow>
        </div>
      </div>
      <PushDialog n={n} open={push} onClose={() => setPush(false)} />
      <MailDialog n={n} open={mail} onClose={() => setMail(false)} />
    </section>
  )
}

function PushDialog({ n, open, onClose }: { n: Config; open: boolean; onClose: () => void }) {
  const [busy, setBusy] = useState(false)
  const [kind, setKind] = useState<PushKind>(n.push.kind)
  const [key, setKey] = useState('')
  const [tried, setTried] = useState(false)
  const [last, setLast] = useState(open)
  if (open !== last) {
    setLast(open)
    if (open) (setKind(n.push.kind), setKey(''), setTried(false))
  }
  const k = PUSH_KINDS.find((x) => x.id === kind)!
  const keep = n.push.saved && kind === n.push.kind
  const err = !key && !keep ? t`Enter ${k.field}` : ''
  const push = { enabled: true, kind, key, saved: false }
  const save = async () => {
    setTried(true)
    if (!err && (await saveNotify({ push }, t`${k.name} push turned on`))) onClose()
  }
  const test = async () => {
    setBusy(true)
    await testNotify({ push })
    setBusy(false)
  }
  return (
    <Dialog
      open={open}
      onClose={onClose}
      title={t`Push services`}
      footer={
        <>
          <Button className="mr-auto" disabled={!!err} loading={busy} onClick={() => void test()}>
            {t`Send test`}
          </Button>
          <Button onClick={onClose}>{t`Cancel`}</Button>
          <Button variant="primary" onClick={() => void save()}>
            {t`Save`}
          </Button>
        </>
      }
    >
      <div className="space-y-5">
        <Field label={t`Service`}>{(id) => <Select id={id} value={kind} onChange={(v) => (setKind(v), setKey(''))} options={PUSH_KINDS} />}</Field>
        <div className="flex items-center gap-5 rounded-lg border border-edge p-4">
          <div className="min-w-0 flex-1">
            <div className="flex items-center gap-3">
              <img src={`/push/${k.icon}`} alt="" className="size-10 shrink-0 rounded-[9px]" />
              <div className="min-w-0">
                <div className="text-sm font-medium">{k.app}</div>
                <div className="text-xs text-sub">{k.note}</div>
              </div>
            </div>
            <ol className="mt-3 space-y-1 text-[13px] leading-5 text-sub">
              {k.steps.map((s, i) => (
                <li key={s} className="flex gap-2">
                  <span className="w-2 shrink-0 text-mute tabular-nums">{i + 1}</span>
                  {s}
                </li>
              ))}
            </ol>
          </div>
          <a href={k.url} target="_blank" rel="noreferrer" className="shrink-0 text-center text-xs text-sub hover:text-ink">
            <img src={`/push/${k.id}-qr.svg`} alt={t`${k.app} QR code`} className="mb-1.5 size-28 rounded-md" />
            {k.scan}
          </a>
        </div>
        <Field label={k.field} hint={keep ? t`Leave blank to keep the current setting` : undefined} error={tried && err}>
          {(id) => (
            <Input
              id={id}
              type={kind === 'wecom' ? 'url' : 'password'}
              value={key}
              onChange={(e) => setKey(pushKey(kind, e.target.value))}
              placeholder={keep ? '••••••••' : k.placeholder}
              className="font-mono"
              autoComplete="off"
              invalid={tried && !!err}
              spellCheck={false}
            />
          )}
        </Field>
      </div>
    </Dialog>
  )
}

const MAIL_PRESETS: Record<string, { port: number; security: MailSettings['security'] }> = {
  'smtp.qq.com': { port: 465, security: 'ssl' },
  'smtp.163.com': { port: 465, security: 'ssl' },
  'smtp.gmail.com': { port: 587, security: 'starttls' },
  'smtp.office365.com': { port: 587, security: 'starttls' },
}

/** sender: only set up the sender email, without turning on email notifications */
export function MailDialog({ n, open, onClose, sender }: { n: Config; open: boolean; onClose: () => void; sender?: boolean }) {
  const [busy, setBusy] = useState(false)
  const [m, setM] = useState<MailSettings>(n.mail)
  const [pass, setPass] = useState('')
  const [tried, setTried] = useState(false)
  const [last, setLast] = useState(open)
  if (open !== last) {
    setLast(open)
    if (open) (setM(n.mail), setPass(''), setTried(false))
  }
  const set = (p: Partial<MailSettings>) => setM((x) => ({ ...x, ...p }))
  // Changing the server or account requires entering the password again
  const hadPass = n.mail.saved && m.host === n.mail.host && m.user === n.mail.user && (m.security !== 'none' || n.mail.security === 'none')
  const errs = {
    host: /^[\w.-]+\.[a-z]{2,}$/i.test(m.host) ? '' : t`Enter a server address`,
    port: m.port > 0 && m.port < 65536 ? '' : t`Port must be 1–65535`,
    user: m.user ? '' : t`Enter an account`,
    pass: pass || hadPass ? '' : t`Enter a password or app password`,
    to: m.to ? emailError(m.to) : '',
  }
  const bad = Object.values(errs).some(Boolean)
  const next = { ...m, enabled: true, pass }
  const save = async () => {
    setTried(true)
    if (
      !bad &&
      (await (sender
        ? saveNotify({ mail: { ...next, enabled: n.mail.enabled } }, t`Sender email saved`)
        : saveNotify({ mail: next }, t`Email notifications turned on`, t`Sending to ${m.to || m.from || m.user}`)))
    )
      onClose()
  }
  const test = async () => {
    setTried(true)
    if (bad) return
    setBusy(true)
    await testNotify({ mail: next })
    setBusy(false)
  }
  // Clear the sender email, which turns off email notifications and sending by email
  const remove = async () => {
    if (await saveNotify({ mail: { ...n.mail, enabled: false, host: '', user: '', pass: '', from: '', to: '', port: 465, security: 'ssl' } }, t`Sender email deleted`)) onClose()
  }
  const e = (k: keyof typeof errs) => (tried ? errs[k] : '')
  return (
    <Dialog
      open={open}
      onClose={onClose}
      size="lg"
      title={sender ? t`Set up sender email` : t`Email notifications`}
      footer={
        <>
          <div className="mr-auto flex gap-2">
            <Button loading={busy} onClick={() => void test()}>
              {t`Send test email`}
            </Button>
            {n.mail.saved && (
              <Button variant="ghost" className="text-red-300 hover:text-red-300" onClick={() => void remove()}>
                {t`Delete`}
              </Button>
            )}
          </div>
          <Button onClick={onClose}>{t`Cancel`}</Button>
          <Button variant="primary" onClick={() => void save()}>
            {t`Save`}
          </Button>
        </>
      }
    >
      <div className="grid gap-5 sm:grid-cols-[minmax(0,1fr)_96px_140px]">
        <Field label={t`SMTP server`} error={e('host')}>
          {(id) => (
            <Input
              id={id}
              value={m.host}
              onChange={(ev) => {
                const host = ev.target.value.trim()
                set({ host, ...(MAIL_PRESETS[host] ?? {}) })
              }}
              list="smtp-hosts"
              placeholder="smtp.example.com"
              className="font-mono"
              invalid={!!e('host')}
              spellCheck={false}
            />
          )}
        </Field>
        <Field label={t`Port`} error={e('port')}>
          {(id) => <Input id={id} type="number" value={m.port} onChange={(ev) => set({ port: +ev.target.value })} className="font-mono" invalid={!!e('port')} />}
        </Field>
        <Field label={t`Security@encryption`}>
          {(id) => (
            <Select<MailSettings['security']>
              id={id}
              value={m.security}
              onChange={(security) => set({ security })}
              options={[
                { id: 'ssl', name: 'SSL/TLS' },
                { id: 'starttls', name: 'STARTTLS' },
                { id: 'none', name: t`None@encryption` },
              ]}
            />
          )}
        </Field>
        <datalist id="smtp-hosts">
          {Object.keys(MAIL_PRESETS).map((h) => (
            <option key={h} value={h} />
          ))}
        </datalist>
      </div>
      <div className="mt-5 grid gap-5 sm:grid-cols-2">
        <Field label={t`Account`} error={e('user')}>
          {(id) => <Input id={id} value={m.user} onChange={(ev) => set({ user: ev.target.value.trim() })} placeholder="name@example.com" autoComplete="off" invalid={!!e('user')} spellCheck={false} />}
        </Field>
        <Field label={t`Password or app password`} hint={hadPass ? t`Leave blank to keep the current password` : undefined} error={e('pass')}>
          {(id) => <Input id={id} type="password" value={pass} onChange={(ev) => setPass(ev.target.value)} placeholder={hadPass ? '••••••••' : ''} autoComplete="new-password" invalid={!!e('pass')} />}
        </Field>
        <Field label={t`From`} hint={t`Leave blank to use the account`}>
          {(id) => <Input id={id} value={m.from} onChange={(ev) => set({ from: ev.target.value.trim() })} placeholder={m.user || 'nas@example.com'} spellCheck={false} />}
        </Field>
        {!sender && (
          <Field label={t`To`} hint={t`Leave blank to send to yourself`} error={e('to')}>
            {(id) => <Input id={id} value={m.to} onChange={(ev) => set({ to: ev.target.value.trim() })} placeholder={m.from || m.user || 'you@example.com'} invalid={!!e('to')} spellCheck={false} />}
          </Field>
        )}
      </div>
      {m.security === 'none' && (
        <div className="mt-5">
          <Callout tone="warn" title={t`Without encryption, the password is sent in plain text`}>
            {t`Choose SSL/TLS or STARTTLS unless the mail server is on your local network.`}
          </Callout>
        </div>
      )}
    </Dialog>
  )
}
