import { useEffect, useState } from 'react'
import { host } from '../../../api/live'
import { useStore } from '../../../lib/store'
import { renameDevice } from './rename'
import { probeIp, saveNetwork, type Iface } from '../../../api/system'
import { SettingRow, SettingsPanel } from '../../../components/Settings'
import { Field, Input, Segmented } from '../../../components/form'
import { Dialog } from '../../../components/overlay'
import { Button, Callout, DialogActions, Dot, Spinner, Toggle } from '../../../components/ui'
import { ifaceErrors, ipError, maskOf } from '../../../lib/net'
import { mono, speed, type Props } from './utils'
import { WifiDialog } from './WifiDialog'
import { FinderRow } from './Remote'
import { t } from '../../../lib/i18n'

/** The DNS and IPv6 switches change this network port; Wi-Fi never connected does not count */
const mainOf = (s: Props['s']) => s.ifaces.find((f) => !f.wifi || f.saved)

export function Network({ s }: Props) {
  const main = mainOf(s)
  const [wifi, setWifi] = useState<Iface | null>(null)
  const [editing, setEditing] = useState<Iface | null>(null)
  const [dns, setDns] = useState(false)
  const name = useStore(host)?.name ?? ''
  return (
    <SettingsPanel id="sys-network" title={t`Local network`}>
      <SettingRow
        title={t`Hostname`}
        desc={
          s.mdns && name && s.mdns !== `${name}.local`
            ? t`Another device on your local network has the same name, so this one is called ${s.mdns}`
            : t`The device name on your local network. Also shown in notifications`
        }
      >
        {mono(name)}
        <Button size="sm" onClick={() => void renameDevice(name)}>
          {t`Change`}
        </Button>
      </SettingRow>
      {s.ifaces.map((f) => (
        <SettingRow
          key={f.id}
          title={
            <span className="flex items-center gap-2">
              <Dot tone={f.link ? 'ok' : 'mute'} />
              {f.wifi ? 'Wi-Fi' : f.id}
              <span className="font-normal text-sub">{f.wifi ? f.ssid : f.link ? speed(f.speed) : t`No cable`}</span>
            </span>
          }
          desc={f.wifi && !f.ip ? (f.saved ? t`Couldn't connect. Check the password and signal` : t`Not connected`) : f.dhcp ? t`Automatic (DHCP)` : t`Manual`}
        >
          {f.ip && (
            <span className="mr-2 text-right text-[13px] leading-5">
              <span className="block font-mono text-ink-2">{f.ip}</span>
              {f.gateway && (
                <span className="block text-xs text-sub">
                  {t`Gateway`} <span className="font-mono">{f.gateway}</span>
                </span>
              )}
            </span>
          )}
          {f.wifi && (
            <Button size="sm" onClick={() => setWifi(f)}>
              {t`Choose network`}
            </Button>
          )}
          {(!f.wifi || f.saved) && (
            <Button size="sm" onClick={() => setEditing(f)}>
              {t`Configure`}
            </Button>
          )}
        </SettingRow>
      ))}
      <SettingRow title={t`DNS servers`} desc={<span className="font-mono">{s.dns.join(t`, `) || t`Not set`}</span>}>
        <span className="text-xs text-sub">{s.dnsAuto ? t`Automatic` : t`Manual`}</span>
        <Button size="sm" disabled={!main} onClick={() => setDns(true)}>
          {t`Change`}
        </Button>
      </SettingRow>
      <SettingRow title="IPv6" desc={main?.ipv6 ? main.addr6 ? <span className="font-mono">{main.addr6}</span> : t`The router didn't assign an address` : t`Off`}>
        {main && <Toggle on={main.ipv6} label="IPv6" onChange={(on) => void saveNetwork('ipv6', { iface: main.id, on })} />}
      </SettingRow>
      <WifiDialog iface={wifi} onClose={() => setWifi(null)} />
      <IfaceDialog s={s} iface={editing} onClose={() => setEditing(null)} />
      <DnsDialog s={s} open={dns} onClose={() => setDns(false)} />
      <FinderRow />
    </SettingsPanel>
  )
}

type Probe = { ip: string; state: 'checking' } | { ip: string; state: 'free' } | { ip: string; state: 'taken'; mac: string }

function IfaceDialog({ s, iface, onClose }: Props & { iface: Iface | null; onClose: () => void }) {
  const [f, setF] = useState<Iface | null>(iface)
  const [last, setLast] = useState(iface)
  const [orig, setOrig] = useState(iface)
  const [probe, setProbe] = useState<Probe | null>(null)
  if (iface !== last) {
    setLast(iface)
    if (iface) (setF(iface), setOrig(iface), setProbe(null))
  }
  // Keep the last content when closing so the dialog does not go empty during the exit animation
  const base = iface ?? orig
  const shown = f ?? base
  const manual = !!shown && !shown.dhcp
  const errs = shown && manual ? ifaceErrors(shown, s.ifaces) : { ip: '', prefix: '', gateway: '' }
  const ip = shown?.ip ?? ''
  // When the address format and subnet are fine and differ from the old address, run an ARP conflict check automatically (after input pauses for 0.5 seconds)
  const needProbe = !!iface && manual && !errs.ip && !errs.prefix && ip !== iface.ip
  useEffect(() => {
    if (!needProbe) return
    let live = true
    const t = setTimeout(() => {
      setProbe({ ip, state: 'checking' })
      void probeIp(ip).then(
        (mac) => live && setProbe(mac ? { ip, state: 'taken', mac } : { ip, state: 'free' }),
        () => live && setProbe({ ip, state: 'free' }),
      )
    }, 500)
    return () => {
      live = false
      clearTimeout(t)
    }
  }, [needProbe, ip])

  if (!shown || !base) return null
  const set = (p: Partial<Iface>) => setF({ ...shown, ...p })
  const p = needProbe && probe?.ip === ip ? probe : null
  const checking = needProbe && (!p || p.state === 'checking')
  const taken = p?.state === 'taken' ? p : null
  const current = location.hostname === base.ip
  const changed = base.dhcp !== shown.dhcp || base.ip !== shown.ip || base.prefix !== shown.prefix || base.gateway !== shown.gateway
  const blocked = !changed || !!(errs.ip || errs.prefix || errs.gateway) || checking || !!taken

  const ipHint = !manual ? (
    t`Assigned by the router`
  ) : !needProbe ? (
    ip === base.ip ? (
      t`Current address`
    ) : undefined
  ) : checking ? (
    <span className="inline-flex items-center gap-1.5">
      <Spinner size={11} />
      {t`Checking whether another device on the local network uses this address…`}
    </span>
  ) : (
    <span className="text-ok">{t`No other device on the local network uses this address`}</span>
  )

  const save = () => {
    if (blocked) return
    const dns = manual || !s.dnsAuto ? s.dns : []
    void saveNetwork('iface', { iface: shown.id, dhcp: shown.dhcp, ip: shown.ip, prefix: shown.prefix, gateway: shown.gateway, dns }, manual && current && shown.ip !== base.ip ? shown.ip : '')
    onClose()
  }

  return (
    <Dialog
      open={!!iface}
      onClose={onClose}
      title={t`Configure ${shown.wifi ? 'Wi-Fi' : shown.id}`}
      desc={[shown.wifi ? shown.ssid : speed(shown.speed), shown.link ? t`Connected` : t`Not connected`].filter(Boolean).join(' · ')}
      footer={
        <DialogActions onCancel={onClose} disabled={blocked} onClick={save}>
          {t`Apply`}
        </DialogActions>
      }
    >
      <div className="space-y-5">
        <Segmented
          label={t`Configure IP`}
          value={shown.dhcp ? 'dhcp' : 'static'}
          onChange={(v) => set({ dhcp: v === 'dhcp', prefix: shown.prefix || 24 })}
          options={[
            { id: 'dhcp', name: t`Automatic (DHCP)` },
            { id: 'static', name: t`Manual` },
          ]}
        />
        <div className="grid gap-5 sm:grid-cols-2">
          <Field label={t`IP address`} hint={ipHint} error={errs.ip || (taken ? t`Already used by another device (${taken.mac})` : '')}>
            {(id) => <Input id={id} value={shown.ip} disabled={!manual} onChange={(e) => set({ ip: e.target.value.trim() })} className="font-mono" invalid={!!errs.ip || !!taken} spellCheck={false} />}
          </Field>
          <Field label={t`Subnet prefix`} hint={t`Mask ${maskOf(Math.min(30, Math.max(8, shown.prefix || 24)))}`} error={errs.prefix}>
            {(id) => (
              <Input id={id} type="number" min={8} max={30} value={shown.prefix} disabled={!manual} onChange={(e) => set({ prefix: +e.target.value })} className="font-mono" invalid={!!errs.prefix} />
            )}
          </Field>
          <Field label={t`Gateway`} error={errs.gateway} className="sm:col-span-2">
            {(id) => (
              <Input id={id} value={shown.gateway} disabled={!manual} onChange={(e) => set({ gateway: e.target.value.trim() })} className="font-mono" invalid={!!errs.gateway} spellCheck={false} />
            )}
          </Field>
        </div>
        {changed && current && !blocked && (
          <Callout tone="warn" title={t`You're connected through this port`}>
            {manual
              ? shown.ip === base.ip
                ? t`You'll be disconnected for a few seconds when applying.`
                : t`After applying, open ${location.protocol}//${shown.ip}:${location.port} and sign in within 3 minutes.`
              : t`The address may change. If it does, find it on your router and sign in at the new address within 3 minutes.`}
            {t` If you can't reconnect, the change is undone automatically.`}
          </Callout>
        )}
        {manual && p?.state === 'free' && !current && (
          <p className="text-xs leading-5 text-sub">{t`Also reserve this address for the NAS on your router so it isn't given to another device later.`}</p>
        )}
      </div>
    </Dialog>
  )
}

function DnsDialog({ s, open, onClose }: Props & { open: boolean; onClose: () => void }) {
  const main = mainOf(s)
  const [auto, setAuto] = useState(s.dnsAuto)
  const [a, setA] = useState(s.dns[0] ?? '')
  const [b, setB] = useState(s.dns[1] ?? '')
  const [tried, setTried] = useState(false)
  const [last, setLast] = useState(open)
  if (open !== last) {
    setLast(open)
    if (open) (setAuto(s.dnsAuto), setA(s.dns[0] ?? ''), setB(s.dns[1] ?? ''), setTried(false))
  }
  const ea = auto ? '' : ipError(a)
  const eb = auto || !b ? '' : ipError(b)
  const save = () => {
    setTried(true)
    if (ea || eb) return
    if (main) void saveNetwork('dns', { iface: main.id, dhcp: main.dhcp, dns: auto ? [] : [a, b].filter(Boolean) })
    onClose()
  }
  return (
    <Dialog
      open={open}
      onClose={onClose}
      size="sm"
      title={t`DNS servers`}
      footer={
        <DialogActions onCancel={onClose} onClick={save}>
          {t`Save`}
        </DialogActions>
      }
    >
      <div className="space-y-5">
        {main && !main.dhcp && <p className="text-xs leading-5 text-sub">{t`${main.id} has a manual address, so DNS must be set manually too.`}</p>}
        {main?.dhcp && (
          <Segmented
            label="DNS"
            value={auto ? 'auto' : 'manual'}
            onChange={(v) => setAuto(v === 'auto')}
            options={[
              { id: 'auto', name: t`Automatic` },
              { id: 'manual', name: t`Manual` },
            ]}
          />
        )}
        <Field label={t`Primary`} error={tried && ea}>
          {(id) => <Input id={id} value={a} disabled={auto} onChange={(e) => setA(e.target.value.trim())} placeholder="223.5.5.5" className="font-mono" invalid={tried && !!ea} />}
        </Field>
        <Field label={t`Secondary`} hint={t`Optional`} error={tried && eb}>
          {(id) => <Input id={id} value={b} disabled={auto} onChange={(e) => setB(e.target.value.trim())} placeholder="119.29.29.29" className="font-mono" invalid={tried && !!eb} />}
        </Field>
      </div>
    </Dialog>
  )
}
