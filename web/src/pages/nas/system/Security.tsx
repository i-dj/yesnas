import { useState } from 'react'
import { sharing } from '../../../api/sharing'
import { saveSystem } from '../../../api/system'
import { TwoDialog } from '../../../components/Account'
import { SettingRow, SettingsPanel } from '../../../components/Settings'
import { Field, Input } from '../../../components/form'
import { Dialog } from '../../../components/overlay'
import { Button, DialogActions, Toggle } from '../../../components/ui'
import { confirm } from '../../../lib/confirm'
import { useStore } from '../../../lib/store'
import { portError } from '../../../lib/net'
import type { Props } from './utils'
import { t } from '../../../lib/i18n'

/** Reopen the current page with the new protocol or port */
const reopen = (scheme: string, port: number) => setTimeout(() => location.replace(`${scheme}://${location.hostname}:${port}/${location.hash}`), 1000)

export function Security({ s }: Props) {
  const [ports, setPorts] = useState(false)
  const [two, setTwo] = useState(false)
  const [sshPort, setSshPort] = useState(false)
  const all = useStore(sharing)
  const me = all?.users.find((u) => u.name === all.me)
  const force = async (v: boolean) => {
    const ok =
      !v ||
      (await confirm({
        title: t`Require HTTPS?`,
        desc: t`The certificate is self-signed, so the first time your browser will show a security warning. Just choose to continue. You'll need to sign in again afterward.`,
        confirmText: t`Turn on`,
      }))
    if (!ok) return
    const web = { ...s.web, force: v }
    if ((await saveSystem('web', web, v ? t`Require HTTPS turned on` : t`Require HTTPS turned off`, { web })) && v && location.protocol === 'http:') reopen('https', s.web.https)
  }
  const ssh = async (v: boolean) => {
    const ok =
      v ||
      (await confirm({
        title: t`Turn off SSH?`,
        desc: t`You won't be able to sign in from the command line until you turn it back on here. Existing sessions aren't affected.`,
        confirmText: t`Turn off`,
        danger: true,
      }))
    if (ok) void saveSystem('ssh', { on: v }, v ? t`SSH on` : t`SSH turned off`, { ssh: v })
  }
  return (
    <SettingsPanel id="sys-security" title={t`Access & security`}>
      <SettingRow title={t`YesNAS admin page ports`}>
        <span className="font-mono text-[13px] text-ink-2">
          HTTP {s.web.http} · HTTPS {s.web.https || t`Not running`}
        </span>
        <Button size="sm" onClick={() => setPorts(true)}>
          {t`Change`}
        </Button>
      </SettingRow>
      <SettingRow title={t`Require HTTPS`} desc={t`HTTP visits are redirected to a secure connection`}>
        <Toggle on={s.web.force} label={t`Require HTTPS`} onChange={(v) => void force(v)} />
      </SettingRow>
      <SettingRow title="SSH" desc={t`Port ${s.sshPort} · Sign in with a system account`}>
        {s.ssh && (
          <Button size="sm" onClick={() => setSshPort(true)}>
            {t`Change`}
          </Button>
        )}
        <Toggle on={s.ssh} label="SSH" onChange={(v) => void ssh(v)} />
      </SettingRow>
      {me && (
        <SettingRow id="row-two" title={t`Two-factor authentication`} desc={t`Signing in as ${me.name} also asks for a code from your phone`}>
          <Toggle on={me.two} label={t`Two-factor authentication`} onChange={() => setTwo(true)} />
        </SettingRow>
      )}
      <TwoDialog open={two} onClose={() => setTwo(false)} on={!!me?.two} />
      <PortsDialog s={s} open={ports} onClose={() => setPorts(false)} />
      <SshPortDialog s={s} open={sshPort} onClose={() => setSshPort(false)} />
    </SettingsPanel>
  )
}

function PortsDialog({ s, open, onClose }: Props & { open: boolean; onClose: () => void }) {
  const [http, setHttp] = useState('')
  const [https, setHttps] = useState('')
  const [busy, setBusy] = useState(false)
  const [last, setLast] = useState(false)
  if (open !== last) {
    setLast(open)
    if (open) (setHttp(String(s.web.http)), setHttps(String(s.web.https || 8443)))
  }
  const e1 = portError(http, [s.sshPort], 80)
  const e2 = portError(https, [s.sshPort, +http], 443)
  const save = async () => {
    setBusy(true)
    const ok = await saveSystem('web', { ...s.web, http: +http, https: +https }, t`Admin page ports changed`)
    setBusy(false)
    if (!ok) return
    onClose()
    const tls = location.protocol === 'https:'
    const [was, now] = tls ? [s.web.https, +https] : [s.web.http, +http]
    if (was !== now && +location.port === was) reopen(tls ? 'https' : 'http', now)
  }
  return (
    <Dialog
      open={open}
      onClose={onClose}
      size="sm"
      title={t`YesNAS admin page ports`}
      footer={
        <DialogActions onCancel={onClose} disabled={!!(e1 || e2) || (+http === s.web.http && +https === s.web.https)} loading={busy} onClick={() => void save()}>
          {t`Save`}
        </DialogActions>
      }
    >
      <div className="space-y-5">
        <Field label="HTTP" error={e1}>
          {(id) => <Input id={id} value={http} onChange={(e) => setHttp(e.target.value.trim())} inputMode="numeric" className="font-mono" invalid={!!e1} />}
        </Field>
        <Field label="HTTPS" error={e2}>
          {(id) => <Input id={id} value={https} onChange={(e) => setHttps(e.target.value.trim())} inputMode="numeric" className="font-mono" invalid={!!e2} />}
        </Field>
        <p className="text-xs leading-5 text-sub">{t`The page reopens on the new port automatically.`}</p>
      </div>
    </Dialog>
  )
}

function SshPortDialog({ s, open, onClose }: Props & { open: boolean; onClose: () => void }) {
  const [port, setPort] = useState('')
  const [busy, setBusy] = useState(false)
  const [last, setLast] = useState(false)
  if (open !== last) {
    setLast(open)
    if (open) setPort(String(s.sshPort))
  }
  const e = portError(port, [s.web.http, s.web.https, s.ftp?.port ?? 21, 445, 139, 2049], 22)
  const save = async () => {
    setBusy(true)
    const ok = await saveSystem('ssh-port', { port: +port }, t`SSH port changed to ${port}`)
    setBusy(false)
    if (ok) onClose()
  }
  return (
    <Dialog
      open={open}
      onClose={onClose}
      size="sm"
      title={t`SSH port`}
      desc={t`After saving, sign in with ssh -p ${port || t`Port`} username@${s.mdns || location.hostname}. Existing connections stay open.`}
      footer={
        <DialogActions onCancel={onClose} disabled={!!e || +port === s.sshPort} loading={busy} onClick={() => void save()}>
          {t`Save`}
        </DialogActions>
      }
    >
      <Field label={t`Port`} error={e}>
        {(id) => <Input id={id} value={port} onChange={(x) => setPort(x.target.value.trim())} inputMode="numeric" className="font-mono" invalid={!!e} />}
      </Field>
    </Dialog>
  )
}
