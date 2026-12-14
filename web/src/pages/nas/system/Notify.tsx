import { useState, type ReactNode } from 'react'
import { channelCount, CHANNELS, notify, PUSH_KINDS, pushKey, saveNotify, testNotify, type Channel, type MailSettings, type Notify as Config, type PushKind } from '../../../api/notify'
import { Field, Input, Select } from '../../../components/form'
import { Dialog } from '../../../components/overlay'
import { Button, Callout, SectionHead, Toggle } from '../../../components/ui'
import { Icon } from '../../../components/Icon'
import { ICON } from '../../../components/icons'
import { prompt } from '../../../lib/confirm'
import { emailError } from '../../../lib/net'
import { useStore } from '../../../lib/store'
import { t } from '../../../lib/i18n'
import { cn } from '../../../lib/cn'

/** A phone, for push services */
const PHONE = 'M7 3h10v18H7zM11 18h2'

export function Notify() {
  const n = useStore(notify)
  const [push, setPush] = useState(false)
  const [mail, setMail] = useState(false)
  const [testing, setTesting] = useState(false)
  if (!n) return null
  const channels = channelCount(n)
  const test = async () => {
    setTesting(true)
    await testNotify()
    setTesting(false)
  }
  type Kind = keyof typeof n.events
  const kind = PUSH_KINDS.find((k) => k.id === n.push.kind)!
  const chan = { push: n.push, mail: n.mail, webhook: n.webhook }
  const ready = { push: n.push.saved, mail: n.mail.saved, webhook: !!n.webhook.url }
  const off = n.off ?? {}
  const on = (k: Kind, c: Channel) => n.events[k] && chan[c].enabled && !off[k]?.includes(c)
  // Ticking a box turns that event on for that channel only; a channel that was off is turned on for this event alone
  const flip = (k: Kind, c: Channel, v: boolean, title: string) => {
    const events = { ...n.events }
    const next = { ...off }
    const patch: Partial<Config> = {}
    if (v) {
      next[k] = events[k] ? (next[k] ?? []).filter((x) => x !== c) : CHANNELS.filter((x) => x !== c)
      events[k] = true
      if (!chan[c].enabled) {
        Object.assign(patch, { [c]: { ...chan[c], enabled: true } })
        for (const o of Object.keys(events) as Kind[]) if (o !== k && events[o] && !next[o]?.includes(c)) next[o] = [...(next[o] ?? []), c]
      }
    } else {
      next[k] = [...new Set([...(next[k] ?? []), c])]
      // nothing left gets it: the event is off
      if (CHANNELS.every((x) => !chan[x].enabled || next[k]!.includes(x))) {
        events[k] = false
        delete next[k]
      }
    }
    void saveNotify({ ...patch, events, off: next }, v ? t`${title} turned on` : t`${title} turned off`)
  }
  const columns: { id: Channel; icon: string; name: string; detail: ReactNode; edit: () => void }[] = [
    { id: 'push', icon: PHONE, name: t`Push services`, detail: n.push.saved && kind.name, edit: () => setPush(true) },
    { id: 'mail', icon: ICON.mail, name: t`Email@channel`, detail: n.mail.saved && (n.mail.to || n.mail.from || n.mail.user), edit: () => setMail(true) },
    { id: 'webhook', icon: ICON.link, name: 'Webhook', detail: n.webhook.url && new URL(n.webhook.url).host, edit: () => void editWebhook() },
  ]
  const errorKey = { push: 'Push service', mail: 'Email', webhook: 'Webhook' }
  const groups: { title: string; rows: { k?: Kind; title: string; desc: string }[] }[] = [
    {
      title: t`Storage and backups`,
      rows: [
        { k: 'disk', title: t`Drive and pool problems`, desc: t`Declining health, degraded arrays, low space` },
        { k: 'backup', title: t`Backups`, desc: t`When a backup starts, finishes or fails, with times and sizes, and when an automatic snapshot fails` },
      ],
    },
    {
      title: t`Security`,
      rows: [
        { k: 'security', title: t`Security alerts`, desc: t`Intrusion detection changes, viruses found, possible ransomware, blocked IPs` },
        { k: 'login', title: t`Sign-ins from new devices`, desc: t`When the web page or SSH is signed in from a new address` },
        { title: t`Critical alerts`, desc: t`Drive failures, pool errors and serious security events. Always sent, even during Do Not Disturb` },
      ],
    },
    {
      title: t`System and apps`,
      rows: [
        { k: 'apps', title: t`Container and VM problems`, desc: t`Unexpected stops, failures to start` },
        { k: 'remote', title: t`Remote access problems`, desc: t`Failed DDNS updates, certificate renewals or port mappings` },
        { k: 'update', title: t`Updates and restarts`, desc: t`New updates, updates installed, NAS restarted` },
      ],
    },
  ]
  const grid = 'grid grid-cols-[minmax(0,1fr)_repeat(3,64px)] gap-x-3 sm:grid-cols-[minmax(0,1fr)_repeat(3,168px)]'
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
    // One card like the other groups: the title and the channels across the top, then each group's events with a switch per channel.
    // Hierarchy comes from type, not lines: the group name is the strongest, each event has a quieter description, and rows are split by faint lines
    // The title sits above the card like the other pages with several sections; hidden on phones, where the page title says it
    <section id="sys-notify" className="scroll-mt-20">
      <div data-head>
        <SectionHead title={t`Notifications`} />
      </div>
      <div className="card px-5 pt-5 pb-2 md:px-6 md:pt-6">
        <div className={cn(grid, 'items-end')}>
          <div className="min-w-0 self-start">
            <p className="text-[13px] leading-5 text-sub">{t`Choose which notifications you get, and how.`}</p>
            <button
              type="button"
              disabled={!channels || testing}
              onClick={() => void test()}
              className="mt-3 text-[13px] text-sub underline decoration-dash underline-offset-4 hover:text-ink hover:decoration-sub disabled:opacity-40"
            >
              {t`Send test`}
            </button>
          </div>
          {columns.map((c) => {
            const err = n.errors[errorKey[c.id]]
            return (
              <div key={c.id} className="min-w-0">
                <span className="flex size-8 items-center justify-center rounded-lg bg-tint/[0.06] text-sub">
                  <Icon d={c.icon} size={16} stroke={1.6} />
                </span>
                <div className="mt-3 truncate text-sm font-medium">{c.name}</div>
                <button
                  type="button"
                  onClick={c.edit}
                  title={err || t`Change`}
                  className={cn(
                    'mt-0.5 block max-w-full truncate text-xs leading-5',
                    err ? 'text-red-300' : c.detail ? 'text-sub hover:text-ink' : 'text-accent underline decoration-accent/40 underline-offset-4 hover:decoration-accent',
                  )}
                >
                  {err ? t`Couldn't send: ${err}` : c.detail || t`Set up`}
                </button>
              </div>
            )
          })}
        </div>
        {groups.map((g) => (
          <div key={g.title} className="pt-11">
            <h3 className="pb-3 text-[15px] font-semibold">{g.title}</h3>
            <div className="border-t border-edge">
              {g.rows.map((r) => (
                <div key={r.title} className={cn(grid, 'items-center border-b border-edge/60 py-[18px] last:border-edge')}>
                  <div className="min-w-0 pr-4">
                    <div className="text-sm">{r.title}</div>
                    <div className="mt-1 text-xs leading-5 text-mute">{r.desc}</div>
                  </div>
                  {CHANNELS.map((c) => (
                    <div key={c}>
                      {!ready[c] ? (
                        <span className="text-mute/60">—</span>
                      ) : r.k ? (
                        <Toggle on={on(r.k, c)} onChange={(v) => flip(r.k!, c, v, r.title)} label={`${r.title} · ${columns.find((x) => x.id === c)!.name}`} />
                      ) : (
                        <span className="text-xs text-sub">{chan[c].enabled ? t`Always on` : '—'}</span>
                      )}
                    </div>
                  ))}
                </div>
              ))}
            </div>
          </div>
        ))}
        <div className="pt-11">
          <div className={cn(grid, 'items-center border-y border-edge py-[18px]')}>
            <div className="min-w-0 pr-4">
              <div className="text-[15px] font-semibold">{t`Do Not Disturb`}</div>
              <div className="mt-1 text-xs leading-5 text-mute">{t`23:00–07:00, only critical alerts are sent. Others wait until morning`}</div>
            </div>
            <div className="col-span-3">
              <Toggle on={n.quiet} label={t`Do Not Disturb`} onChange={(v) => void saveNotify({ quiet: v }, v ? t`Do Not Disturb turned on` : t`Do Not Disturb turned off`)} />
            </div>
          </div>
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
