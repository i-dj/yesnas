import { useState } from 'react'
import { DDNS_PROVIDERS, loadRemote, remote, saveRemote, type Ddns, type Remote as State } from '../../../api/remote'
import { Field, Input, Select } from '../../../components/form'
import { Icon } from '../../../components/Icon'
import { ICON } from '../../../components/icons'
import { Dialog } from '../../../components/overlay'
import { SettingRow, SettingsPanel } from '../../../components/Settings'
import { Button, DialogActions, Toggle } from '../../../components/ui'
import { usePoll } from '../../../lib/hooks'
import { confirm } from '../../../lib/confirm'
import { copyText } from '../../../lib/copy'
import { useStore } from '../../../lib/store'
import { toast } from '../../../lib/toast'
import { OutsideRow } from './Outside'
import { day, type Props } from './utils'
import { t } from '../../../lib/i18n'

const bad = (s: string) => <span className="text-red-300">{s}</span>
const addr = (s: string) => <span className="font-mono">{s}</span>

const ACT = { my: t`Couldn't change go.yesnas.com`, tunnel: t`Couldn't set up Tailscale`, logout: t`Couldn't sign out`, upnp: t`Couldn't set up UPnP`, cert: t`Couldn't get a certificate` }

async function act(action: 'my' | 'tunnel' | 'logout' | 'upnp' | 'cert', body: object) {
  const err = await saveRemote(action, body)
  if (err) toast.error(ACT[action], { desc: err })
}

function tunnelDesc({ state, error }: State['tunnel']) {
  if (state === 'login') return t`Not signed in. Use the same account on your phone`
  if (state === 'approve') return t`Approve this device in the Tailscale admin console`
  if (state === 'error') return bad(error)
  return state === 'starting' ? t`Connecting…` : t`Access from the internet through an encrypted tunnel. No public IP needed`
}

/** The first request requires agreeing to the terms of service */
async function askCert(domain: string, again = false) {
  const ok =
    again ||
    (await confirm({
      title: t`Get an HTTPS certificate?`,
      desc: t`With a certificate, browsers won't show a security warning. Let's Encrypt issues it for free. By continuing, you agree to its terms of service (letsencrypt.org/repository). ${domain} will appear in public certificate logs. It renews automatically before it expires.`,
      confirmText: t`Agree and continue`,
    }))
  if (ok) await act('cert', {})
}

/** go.yesnas.com: one link that finds this NAS; it belongs with the local network, since from outside it needs DDNS or Tailscale */
export function FinderRow() {
  const r = useStore(remote)
  return (
    <SettingRow
      title="go.yesnas.com"
      desc={
        r?.my.on && r.my.error ? (
          bad(r.my.error)
        ) : (
          <>
            {t`Use one link to access this NAS. Shares its name and network addresses.`}
            <span className="mt-1 block">{t`For remote access, set up DDNS or Tailscale, then sign in once through it on the local network. Other VPNs or proxies may interfere.`}</span>
          </>
        )
      }
    >
      {r?.my.on && (
        <Button size="sm" variant="ghost" icon={ICON.copy} onClick={() => copyText('https://go.yesnas.com', t`Address copied`)}>
          {t`Copy`}
        </Button>
      )}
      {r && <Toggle on={r.my.on} label="go.yesnas.com" onChange={(on) => void act('my', { on })} />}
    </SettingRow>
  )
}

export function Remote({ s }: Props) {
  const r = useStore(remote)
  const [ddns, setDdns] = useState(false)
  // Check more often while it is changing
  const busy =
    !!r && ((r.my.on && !r.my.ready && !r.my.error) || (r.tunnel.on && r.tunnel.state !== 'on') || r.cert.busy || (r.ddns.enabled && !r.ddns.at) || (r.upnp.on && !r.upnp.port && !r.upnp.error))
  usePoll(loadRemote, busy ? 2000 : 30_000)

  const tn = r?.tunnel
  const d = r?.ddns
  const site = d?.enabled ? `https://${d.domain}${s.web.https === 443 ? '' : `:${s.web.https}`}` : ''
  const upnp = async (on: boolean) => {
    const ok =
      !on ||
      (await confirm({
        title: t`Open ports on the router?`,
        desc: t`Anyone on the internet will be able to open this NAS's sign-in page (HTTPS, port ${s.web.https}). Make sure admin passwords are strong. If it's just for you, the encrypted tunnel above is safer.`,
        confirmText: t`Open ports`,
        danger: true,
      }))
    if (ok) await act('upnp', { on })
  }
  const logout = async () => {
    const ok = await confirm({
      title: t`Sign out of Tailscale?`,
      desc: t`You won't be able to reach this NAS from the internet, and devices connected through Tailscale will disconnect. To sign in again, open this page on your local network. The address may change after you sign in again.`,
      confirmText: t`Sign out`,
      danger: true,
    })
    if (ok) await act('logout', {})
  }
  const c = r?.cert

  const account = !tn ? (
    t`Loading…`
  ) : (
    <>
      {tn.state === 'on' ? (
        <button type="button" title={t`Copy address`} onClick={() => copyText(tn.url, t`Address copied`)} className="flex max-w-full items-center gap-1.5 text-left transition-colors hover:text-ink">
          <span className="min-w-0 font-mono wrap-anywhere sm:truncate">{tn.url}</span>
          <Icon d={ICON.copy} size={13} className="shrink-0" />
        </button>
      ) : (
        tunnelDesc(tn)
      )}
      {!!tn.user && (
        <div className="mt-1 flex flex-wrap items-center gap-x-2">
          <span className="min-w-0 wrap-anywhere sm:truncate">{tn.user}</span>
          <button type="button" onClick={() => void logout()} className="shrink-0 text-accent hover:underline">
            {t`Sign out`}
          </button>
        </div>
      )}
    </>
  )

  return (
    <>
      <SettingsPanel id="sys-remote" title={t`Remote access`}>
        {r?.wan.ip && (
          <SettingRow title={t`Public IPv4`} desc={r.wan.public ? undefined : t`Behind carrier NAT. The internet can't reach it`}>
            <span className="font-mono text-[13px] text-ink-2">{r.wan.public ? r.wan.ip : t`None`}</span>
          </SettingRow>
        )}
        <SettingRow title="Tailscale" desc={account}>
          {!!tn?.auth && (
            <Button size="sm" onClick={() => window.open(tn.auth, '_blank', 'noopener')}>
              {tn.state === 'login' ? t`Sign in` : t`Approve`}
            </Button>
          )}
          {tn && <Toggle on={tn.on} label="Tailscale" onChange={(on) => void act('tunnel', { on })} />}
        </SettingRow>
        <SettingRow title="DDNS" desc={d?.enabled ? (d.error ? bad(d.error) : addr(site)) : t`Use a fixed domain when you have a public IP`}>
          {d?.enabled && !d.error && (
            <Button size="sm" variant="ghost" icon={ICON.copy} onClick={() => copyText(site, t`Address copied`)}>
              {t`Copy`}
            </Button>
          )}
          <Button size="sm" disabled={!d} onClick={() => setDdns(true)}>
            {t`Configure`}
          </Button>
        </SettingRow>
        {d?.enabled && c && (
          <SettingRow
            title={t`HTTPS certificate`}
            desc={
              c.error
                ? bad(c.error)
                : c.busy
                  ? t`Requesting. This takes a few minutes…`
                  : c.ends
                    ? t`Let's Encrypt · Renews automatically`
                    : t`No certificate yet. Browsers will show a security warning`
            }
          >
            {c.ends > 0 && !c.busy && <span className="text-[13px] text-ink-2">{t`Expires ${day(c.ends)}`}</span>}
            {(c.busy || !c.ends || !!c.error) && (
              <Button size="sm" loading={c.busy} onClick={() => void askCert(d.domain, !!c.ends)}>
                {c.busy ? t`Requesting@busy` : c.error ? t`Try again` : t`Get certificate`}
              </Button>
            )}
          </SettingRow>
        )}
      </SettingsPanel>
      <SettingsPanel id="sys-ports" title={t`Internet ports`}>
        <SettingRow
          title={t`UPnP port mapping`}
          desc={
            r?.upnp.on && r.upnp.error ? (
              bad(r.upnp.error)
            ) : r?.upnp.on && r.upnp.port ? (
              <>
                {t`Ports ${[r.upnp.port, ...(r.upnp.extra ?? [])].join(t`, `)} open on the router`}
                {r.wan.ip && !r.wan.public ? t`, but there's no public IP, so the internet can't reach it` : ''}
                {r.upnp.failed && bad(t`; couldn't open: ${r.upnp.failed}`)}
              </>
            ) : (
              t`Automatically open the admin page port and the ports added below on your router`
            )
          }
        >
          {r && <Toggle on={r.upnp.on} label={t`UPnP port mapping`} onChange={(v) => void upnp(v)} />}
        </SettingRow>
        <OutsideRow />
      </SettingsPanel>
      {d && <DdnsDialog open={ddns} now={d} onClose={() => setDdns(false)} />}
    </>
  )
}

function DdnsDialog({ open, now, onClose }: { open: boolean; now: State['ddns']; onClose: () => void }) {
  const start = (): Ddns => ({ enabled: now.enabled || !now.saved, provider: now.provider, domain: now.domain, key: '' })
  const [d, setD] = useState(start)
  const [tried, setTried] = useState(false)
  const [saving, setSaving] = useState(false)
  const [error, setError] = useState('')
  const [last, setLast] = useState(open)
  if (open !== last) {
    setLast(open)
    if (open) (setD(start()), setTried(false), setError(''))
  }
  const p = DDNS_PROVIDERS.find((x) => x.id === d.provider) ?? DDNS_PROVIDERS[0]
  const kept = now.saved && d.provider === now.provider
  const duck = d.provider === 'duckdns'
  const domainErr = !/^([\w-]+\.)+[a-z][\w-]*$/i.test(d.domain)
    ? t`Enter a full domain, like nas.example.com`
    : duck && !/\.duckdns\.org$/i.test(d.domain)
      ? t`The domain must end with .duckdns.org`
      : ''
  const keyErr = !kept && !d.key ? t`Required the first time` : ''
  const save = async () => {
    setTried(true)
    if (d.enabled && (domainErr || keyErr)) return
    setSaving(true)
    const err = await saveRemote('ddns', d, d.enabled ? t`DDNS turned on` : t`DDNS turned off`)
    setSaving(false)
    setError(err)
    if (err) return
    onClose()
    // After adding the domain, go on to request the certificate
    const c = remote.get()?.cert
    if (d.enabled && c && !c.ends && !c.busy) await askCert(d.domain)
  }
  return (
    <Dialog
      open={open}
      onClose={onClose}
      title="DDNS"
      desc={t`Updates your domain automatically when your public IP changes. Your internet connection needs a public IP.`}
      footer={
        <DialogActions onCancel={onClose} disabled={saving} onClick={save}>
          {saving ? t`Checking…` : t`Save`}
        </DialogActions>
      }
    >
      <div className="space-y-5">
        <label className="flex items-center justify-between gap-4">
          <span className="text-sm font-medium">{t`Turn on DDNS`}</span>
          <Toggle on={d.enabled} label={t`Turn on DDNS`} onChange={(enabled) => setD({ ...d, enabled })} />
        </label>
        <div className={d.enabled ? 'space-y-5' : 'pointer-events-none space-y-5 opacity-45'}>
          <Field label={t`Provider`}>
            {(id) => <Select id={id} value={d.provider} onChange={(provider) => setD({ ...d, provider, key: '' })} options={DDNS_PROVIDERS.map((x) => ({ id: x.id, name: x.name }))} />}
          </Field>
          <Field label={t`Domain`} error={tried && domainErr}>
            {(id) => (
              <Input
                id={id}
                value={d.domain}
                onChange={(e) => setD({ ...d, domain: e.target.value.trim() })}
                placeholder={duck ? 'nas.duckdns.org' : 'nas.example.com'}
                className="font-mono"
                invalid={tried && !!domainErr}
                spellCheck={false}
                autoCapitalize="none"
              />
            )}
          </Field>
          <Field label={p.field} hint={kept ? t`Leave blank to keep the current key` : p.hint} error={(tried && keyErr) || error}>
            {(id) => <Input id={id} type="password" value={d.key} onChange={(e) => setD({ ...d, key: e.target.value })} autoComplete="new-password" invalid={(tried && !!keyErr) || !!error} />}
          </Field>
        </div>
      </div>
    </Dialog>
  )
}
