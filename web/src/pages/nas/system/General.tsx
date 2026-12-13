import { useEffect, useMemo, useState, type CSSProperties, type ReactNode } from 'react'
import { useEdit } from '../../../api/access'
import { cpuTemp, disks, heat, HEAT, host, metrics } from '../../../api/live'
import { remote } from '../../../api/remote'
import { driveJob, rebootNow, runMode, setupInfo, toDrive, type Mode, type RunMode, type SetupInfo, type SetupJob } from '../../../api/setup'
import { sharing } from '../../../api/sharing'
import { power, saveSystem } from '../../../api/system'
import { Icon } from '../../../components/Icon'
import { ICON } from '../../../components/icons'
import { SettingRow, SettingsPanel } from '../../../components/Settings'
import { Checkbox, Field, Segmented, Select } from '../../../components/form'
import { Dialog } from '../../../components/overlay'
import { Button, Callout, DialogActions, IconButton, Toggle } from '../../../components/ui'
import { confirm, prompt } from '../../../lib/confirm'
import { attempt, request } from '../../../lib/http'
import { copyText } from '../../../lib/copy'
import { toast } from '../../../lib/toast'
import { ago, bytes, disk as size, dur } from '../../../lib/format'
import { useMinute, usePoll } from '../../../lib/hooks'
import { cn } from '../../../lib/cn'
import { useStore } from '../../../lib/store'
import { locale, t } from '../../../lib/i18n'
import { timeZones } from '../../../lib/timezones'
import { nfsAddress, smbAddress } from '../Access'
import { byBay, modelOf } from '../poolUtils'
import { PersonalRow } from './Personal'
import { mono, type Props } from './utils'

type Stats = { load: number; diskUsed: number; diskTotal: number; diskFree: number; mem: number; swap: number; temp: number; procs: number }

export function General({ s }: Props) {
  const h = useStore(host)
  useMinute()
  const cpu = h?.cpu
    .replace(/\((R|TM)\)|\bCPU\b|\d+th Gen|@.*$/g, '')
    .replace(/\s+/g, ' ')
    .trim()
  const facts: [string, string | undefined][] = [
    [t`Model`, s.model],
    [t`Processor`, cpu],
    [t`Serial number`, s.serial],
  ]
  // Running status, refreshed every 5 seconds; turns orange above the threshold
  const [st, setSt] = useState<Stats | null>(null)
  usePoll(async () => {
    const r = await fetch('/api/v1/system/stats').catch(() => null)
    if (r?.ok) setSt(await r.json())
  }, 5000)
  const pct = (v: number) => `${Math.round(v * 100)}`
  // Temperature uses the same per-second push as the overview, so both show the same; until it arrives, use its own read
  const temp = cpuTemp(useStore(metrics.live)) || st?.temp || 0
  const state: { k: string; v: string; unit?: string; sub?: string; hot?: boolean; tone?: string }[] = st
    ? [
        { k: t`Load`, v: st.load.toFixed(2), sub: h ? t`${h.cores} cores` : undefined, hot: st.load > (h?.cores ?? 4) },
        // Computed as "used ÷ (used + available)" like the storage pool page and df; space reserved for root does not count as available
        { k: t`System drive`, v: pct(st.diskUsed / (st.diskUsed + st.diskFree)), unit: '%', sub: t`${bytes(st.diskTotal)} total`, hot: st.diskUsed / (st.diskUsed + st.diskFree) > 0.9 },
        { k: t`Memory`, v: pct(st.mem), unit: '%', sub: h ? t`${Math.ceil(h.memTotal)} GB total` : undefined, tone: heat(st.mem * 100, HEAT.mem) },
        ...(st.swap >= 0 ? [{ k: t`Swap`, v: pct(st.swap), unit: '%', hot: st.swap > 0.5 }] : []),
        ...(temp > 0 ? [{ k: t`Temperature`, v: temp.toFixed(0), unit: '℃', sub: 'CPU', tone: heat(temp, HEAT.temp) }] : []),
        { k: t`Processes`, v: String(st.procs) },
      ]
    : []
  const name = h?.name ?? ''
  const r = useStore(remote)
  // Available connection methods; ones not enabled are not listed
  const share = useStore(sharing)
  const ip = s.ifaces.find((f) => f.ip)?.ip
  // Whether LAN addresses are written as IP or .local name
  const [named, setNamed] = useState(false)
  const both = !!(ip && s.mdns)
  const addr = (named && both ? s.mdns : ip) || s.mdns || (name && `${name}.local`)
  const port = (n: number, def: number) => (n === def ? '' : `:${n}`)
  const web = location.protocol === 'https:' && s.web.https ? `https://${addr}${port(s.web.https, 443)}` : `http://${addr}${port(s.web.http, 80)}`
  const lan: [string, string][] = !addr ? [] : [['YesNAS', web]]
  if (r?.my.on && r.my.ready) lan.push(['YesNAS · Go', 'https://go.yesnas.com'])
  const wan: [string, string][] = []
  // Remote access works only if the router has the port open and there is a public IP
  if (r?.ddns.enabled && !r.ddns.error && r.upnp.on && r.upnp.port && !r.upnp.error && (!r.wan.ip || r.wan.public) && s.web.https)
    wan.push(['YesNAS · DDNS', `https://${r.ddns.domain}${port(s.web.https, 443)}`])
  if (r?.tunnel.state === 'on' && r.tunnel.url) wan.push(['YesNAS · Tailscale', r.tunnel.url])
  if (addr && share) {
    const at = { ...share, addr }
    const has = (p: string) => share.shares.filter((x) => x.proto.includes(p) && x.path)
    if (share.service.smb) lan.push(['SMB · Mac', smbAddress(at, '', 'mac')], ['SMB · Windows', smbAddress(at, '', 'win')])
    if (share.service.nfs) for (const x of has('NFS')) lan.push(['NFS', nfsAddress(at, x.path)])
    if (has('WebDAV').length) lan.push(['WebDAV', `${web}/dav/`])
    if (s.ftp.installed && s.ftp.on) lan.push(['FTP', `ftp://${addr}${port(s.ftp.port, 21)}`])
    const me = share.users.find((u) => u.name === share.me)?.account
    if (s.ssh && me) lan.push(['SSH', `ssh ${s.sshPort === 22 ? '' : `-p ${s.sshPort} `}${me}@${addr}`])
  }
  const zone = s.timezone === 'Etc/UTC' ? 'UTC' : s.timezone
  const zones = useMemo(() => {
    const list = timeZones().map((z) => ({ id: z.id, name: z.city, sub: z.name, hint: z.utc, group: z.region, keywords: z.keywords }))
    // The command line may have set a time zone not in the list
    return list.some((z) => z.id === zone) ? list : [...list, { id: zone, name: zone, sub: '', hint: '', group: t`Other`, keywords: zone.toLowerCase() }]
  }, [zone])
  const time = new Intl.DateTimeFormat(locale, { timeZone: s.timezone || 'UTC', dateStyle: 'medium', timeStyle: 'short' }).format(new Date())

  const setServer = async () => {
    const v = await prompt({
      title: t`Time server`,
      label: t`Address`,
      value: s.ntpServer,
      placeholder: 'ntp.aliyun.com',
      confirmText: t`Save`,
      validate: (x) => (/^[a-z0-9-]+(\.[a-z0-9-]+)+$/i.test(x.trim()) ? '' : t`Enter a domain, like ntp.aliyun.com`),
    })
    if (v && v.trim() !== s.ntpServer) void saveSystem('ntp-server', { value: v.trim() }, t`Time server changed`)
  }
  const resetServer = async () => {
    if (await confirm({ title: t`Reset time server to default?`, desc: t`Uses Ubuntu's built-in time servers.`, confirmText: t`Reset@default` }))
      void saveSystem('ntp-server', { value: '' }, t`Time server reset to default`)
  }

  const panel = (
    <SettingsPanel id="sys-general" title={t`General`}>
      <div className="grid grid-cols-1 border-b border-edge sm:grid-cols-3">
        {facts.map(([k, v]) => (
          <div key={k} className="min-w-0 px-5 py-3 max-sm:border-t max-sm:first:border-t-0 sm:border-l sm:first:border-l-0 border-edge">
            <div className="text-xs text-mute">{k}</div>
            <div title={v} className={cn('mt-1 line-clamp-2 text-[13px] break-words text-ink-2 select-all', k === t`Serial number` && 'font-mono')}>
              {v || '—'}
            </div>
          </div>
        ))}
      </div>
      {state.length > 0 && (
        // On a computer all fit in one row, as many columns as items, leaving no gaps
        <div className="grid grid-cols-3 lg:grid-cols-[repeat(var(--n),minmax(0,1fr))]" style={{ '--n': state.length } as CSSProperties}>
          {state.map((x) => (
            <div key={x.k} className="min-w-0 border-edge px-5 py-3 [&:not(:first-child)]:border-l max-lg:[&:nth-child(3n+1)]:border-l-0 max-lg:[&:nth-child(n+4)]:border-t">
              <div className="text-xs text-mute">{x.k}</div>
              <div className={cn('mt-1 text-xl font-light tabular-nums', x.tone || (x.hot ? 'text-orange-300' : 'text-ink'))}>
                {x.v}
                {x.unit && <span className="ml-0.5 text-xs text-sub">{x.unit}</span>}
              </div>
              {x.sub && <div className="truncate text-[11px] text-mute">{x.sub}</div>}
            </div>
          ))}
        </div>
      )}
      <Addresses title={t`Local network access`} list={lan}>
        {both && (
          <Segmented
            size="sm"
            label={t`Local network access`}
            value={named ? 'name' : 'ip'}
            onChange={(v) => setNamed(v === 'name')}
            options={[
              { id: 'ip', name: ip },
              { id: 'name', name: s.mdns },
            ]}
          />
        )}
      </Addresses>
      <Addresses title={t`Remote access`} list={wan} />
      <SettingRow title={t`Time zone`} desc={t`Server time: ${time}`}>
        <Select
          size="sm"
          label={t`Time zone`}
          searchable
          placeholder={t`Search city, country or UTC offset`}
          value={zone}
          onChange={(timezone) => void saveSystem('timezone', { value: timezone }, t`Time zone changed`, { timezone })}
          options={zones}
          width={340}
          className="w-56"
        />
      </SettingRow>
      <SettingRow title={t`Set time automatically`} desc={!s.ntp ? t`Off. The clock may drift over time` : s.ntpAt ? t`Last synced ${ago(s.ntpAt)}` : t`Syncing`}>
        <Toggle on={s.ntp} label={t`Set time automatically`} onChange={(ntp) => void saveSystem('ntp', { on: ntp }, ntp ? t`Automatic time turned on` : t`Automatic time turned off`, { ntp })} />
      </SettingRow>
      <SettingRow title={t`Time server`} desc="NTP">
        {s.ntpServer ? mono(s.ntpServer) : <span className="text-xs text-sub">{t`System default`}</span>}
        {s.ntpServer && (
          <Button size="sm" variant="ghost" onClick={() => void resetServer()}>
            {t`Reset to default`}
          </Button>
        )}
        <Button size="sm" disabled={!s.ntp} onClick={() => void setServer()}>
          {t`Change`}
        </Button>
      </SettingRow>
      <RunModeRow />
      <PersonalRow />
    </SettingsPanel>
  )
  return (
    <div className="space-y-6">
      {panel}
      <Processes />
    </div>
  )
}

const MODE_NAME: Record<Mode, string> = { memory: t`Memory`, usb: t`USB stick`, disk: t`Internal drive@system` }
const MODE_DESC: Record<Mode, string> = {
  memory: t`Loaded into memory at startup. Fastest to run; the stick is not read while running.`,
  usb: t`Runs from the USB stick. Uses the least memory.`,
  disk: t`Installed on an internal drive.`,
}

/** How the system runs, shown only. Running from memory or the USB stick, it can be installed on an internal drive; that can't be undone */
function RunModeRow() {
  const [m, setM] = useState<RunMode | null>(null)
  const [install, setInstall] = useState(false)
  const kept = useStore(disks)?.pools.find((p) => p.kept)
  useEffect(() => {
    runMode().then(setM, () => setM(null))
  }, [])
  if (!m?.now) return null
  return (
    <SettingRow title={t`Run mode@system`} desc={MODE_DESC[m.now]}>
      <span className="text-[13px] text-sub">{kept && m.now !== 'disk' ? t`${MODE_NAME[m.now]} · saved on ${kept.name}` : MODE_NAME[m.now]}</span>
      {m.now !== 'disk' && (
        <Button size="sm" onClick={() => setInstall(true)}>
          {t`Install to internal drive…`}
        </Button>
      )}
      {install && <InstallDrive kept={m.kept} onClose={() => setInstall(false)} />}
    </SettingRow>
  )
}

const STEP: Record<string, string> = { prepare: t`Preparing the drive`, copy: t`Copying the system`, save: t`Saving your account and settings` }

/** Make an internal drive the boot drive: pick an unused drive, erase it, copy the system, then restart without the USB stick */
function InstallDrive({ kept, onClose }: { kept: boolean; onClose: () => void }) {
  const [info, setInfo] = useState<SetupInfo | null>(null)
  const [disk, setDisk] = useState('')
  const [rest, setRest] = useState(true)
  const [job, setJob] = useState<SetupJob | null>(null)
  const [err, setErr] = useState('')
  useEffect(() => {
    setupInfo().then(
      (x) => {
        setInfo(x)
        const list = x.disks.filter((d) => d.install || d.room).sort(byBay)
        setDisk((list.find((d) => d.empty) ?? list[0])?.id ?? '')
      },
      (e: Error) => setErr(e.message),
    )
  }, [])
  const running = !!job && !job.done && !job.error
  usePoll(async () => {
    if (!running) return
    const j = await driveJob().catch(() => null)
    if (j?.steps.length) setJob(j)
  }, 1000)
  const list = (info?.disks ?? []).filter((d) => d.install || d.room).sort(byBay)
  const picked = list.find((d) => d.id === disk)
  const start = async () => {
    if (!picked) return
    setErr('')
    try {
      await toDrive(picked.id, 'System drive', kept ? rest : true)
      setJob({ mode: 'disk', steps: ['prepare', 'copy', 'save'], step: 0, pct: 0, done: false })
    } catch (e) {
      setErr((e as Error).message)
    }
  }
  const restart = async () => {
    try {
      await rebootNow()
      toast.ok(t`Restarting. Unplug the USB stick once the screen goes dark`)
      onClose()
    } catch (e) {
      toast.error((e as Error).message)
    }
  }
  const failed = job?.error || err
  const pct = job?.done ? 100 : job ? ((job.step + job.pct / 100) / job.steps.length) * 100 : 0

  if (job?.done)
    return (
      <Dialog
        open
        onClose={onClose}
        title={t`Installed on the internal drive`}
        desc={t`Restart, then unplug the USB stick. YesNAS will start from the drive.`}
        footer={
          <>
            <Button onClick={onClose}>{t`Later`}</Button>
            <Button variant="primary" onClick={() => void restart()}>
              {t`Restart now`}
            </Button>
          </>
        }
      />
    )
  return (
    <Dialog
      open
      onClose={running ? () => {} : onClose}
      title={t`Install to internal drive`}
      desc={
        kept
          ? t`After installing, the boot USB stick can be removed. Accounts, settings and data stay where they are, and it can't go back to running from the USB stick or memory.`
          : t`Installs the system on the drive and keeps your accounts, settings and data there. Once installed, it can't go back to running from the USB stick or memory.`
      }
      footer={
        running ? undefined : info && list.length === 0 ? (
          <Button onClick={onClose}>{t`Close`}</Button>
        ) : (
          <DialogActions onCancel={onClose} disabled={!picked} variant={picked?.room ? 'primary' : 'danger'} onClick={start}>
            {picked?.room ? t`Install` : t`Erase and install`}
          </DialogActions>
        )
      }
    >
      {running ? (
        <div className="py-2">
          <div className="flex items-baseline justify-between text-[13px]">
            <span className="text-sub">{STEP[job.steps[job.step]]}</span>
            <span className="text-ink tabular-nums">{Math.floor(pct)}%</span>
          </div>
          <div role="progressbar" aria-valuenow={Math.floor(pct)} aria-valuemin={0} aria-valuemax={100} aria-label={t`Install progress`} className="mt-2 h-1 overflow-hidden rounded-full bg-track">
            <div className="h-full rounded-full bg-accent transition-[width] duration-500" style={{ width: `${pct}%` }} />
          </div>
          <p className="mt-3 text-[12px] text-mute">{t`Don't turn off or unplug the USB stick`}</p>
        </div>
      ) : !info && !err ? null : list.length === 0 ? (
        (() => {
          const why = info?.disks.find((d) => d.why)?.why
          return why ? (
            <Callout tone="warn" title={t`Can't install on this drive`}>
              {t`${why}. Write the boot USB stick again and choose Start fresh. Starting fresh erases this drive.`}
            </Callout>
          ) : (
            <Callout tone="warn" title={t`No drive can be used`}>
              {t`Plug in an unused drive. The system takes about 4 GB.`}
            </Callout>
          )
        })()
      ) : (
        <div className="space-y-5">
          <Field label={t`Drive`}>{(id) => <Select id={id} value={disk} onChange={setDisk} options={list.map((d) => ({ id: d.id, name: d.bay, sub: modelOf(d), hint: size(d.size) }))} />}</Field>
          {picked?.room ? (
            <Callout tone="info" title={t`The storage pool on this drive makes room for the system`}>
              {t`It gives up about 4 GB of free space at the end of the drive. Its files, accounts and settings stay. Don't turn off the power while installing.`}
            </Callout>
          ) : (
            <>
              {kept && (
                <Checkbox checked={rest} onChange={setRest}>
                  {t`Make a storage pool in the space left on the drive`}
                </Checkbox>
              )}
              <Callout tone="warn" title={t`Everything on this drive will be erased`}>
                {picked && !picked.empty ? (picked.old?.what ? t`${picked.old.what}, will be erased` : t`Existing data will be erased`) : t`This can't be undone.`}
              </Callout>
            </>
          )}
        </div>
      )}
      {failed && <p className="mt-4 text-[13px] text-red-300">{failed}</p>}
    </Dialog>
  )
}

/** Connection method icon, found by the names before and after " · ", the latter taking priority */
const WAY: Record<string, string> = {
  YesNAS: ICON.monitor,
  Go: ICON.link,
  SMB: ICON.folder,
  NFS: ICON.disk,
  WebDAV: ICON.cloud,
  FTP: ICON.upload,
  SSH: ICON.terminal,
  DDNS: ICON.globe,
  Tailscale: ICON.shield,
}

/** A group of access addresses: the title is like other settings rows, columns below; click a cell to copy */
function Addresses({ title, list, children }: { title: string; list: [string, string][]; children?: ReactNode }) {
  if (!list.length) return null
  return (
    <div className="border-t border-edge">
      <SettingRow title={title}>{children}</SettingRow>
      <div className="grid grid-cols-1 gap-y-1 px-3 pb-4 sm:grid-cols-2 lg:grid-cols-3">
        {list.map(([what, u]) => {
          const [name, kind] = what.split(' · ')
          return (
            <button
              key={what + u}
              type="button"
              title={t`Copy ${u}`}
              onClick={() => void copyText(u, t`Address copied`)}
              className="group flex min-w-0 items-center gap-3 rounded-lg p-2 text-left transition-colors hover:bg-tint/[0.05]"
            >
              <span className="relative flex size-9 shrink-0 items-center justify-center rounded-lg bg-tint/[0.05] text-sub transition-colors group-hover:bg-accent/15 group-hover:text-accent">
                <Icon d={WAY[kind] ?? WAY[name]} size={17} className="transition-opacity group-hover:opacity-0" />
                <Icon d={ICON.copy} size={16} className="absolute opacity-0 transition-opacity group-hover:opacity-100" />
              </span>
              <span className="min-w-0 flex-1">
                <span className="block text-[13px] font-medium">
                  {name}
                  {kind && <span className="ml-1.5 font-normal text-mute">{kind}</span>}
                </span>
                {/* URLs are shown without http://, but the full one is copied */}
                <span className="mt-0.5 block truncate font-mono text-xs text-sub transition-colors group-hover:text-ink-2">{u.replace(/^https?:\/\//, '')}</span>
              </span>
            </button>
          )
        })}
      </div>
    </div>
  )
}

type Risk = 'normal' | 'unknown' | 'suspect' | 'danger' | 'trusted' | 'isolated'
type Proc = { pid: number; name: string; cmd: string; user: string; cpu: number; mem: number; exe?: string; hash?: string; class?: Risk; /** Basis for the judgment */ why?: string }
type SortKey = 'name' | 'user' | 'cpu' | 'mem' | 'pid'
const FEW = 10
// Pill: color goes from calm to striking
const RISK: Record<Risk, [string, string]> = {
  normal: [t`Normal`, 'bg-emerald-400/10 text-emerald-300/90'],
  unknown: [t`Unverified`, 'bg-tint/[0.07] text-sub'],
  suspect: [t`Suspicious`, 'bg-orange-300/10 text-orange-300'],
  danger: [t`Dangerous`, 'bg-red-400/15 text-red-300'],
  trusted: [t`Trusted`, 'bg-sky-400/10 text-sky-300/90'],
  isolated: [t`Isolated`, 'bg-violet-400/10 text-violet-300'],
}

/** Active processes: sorted by CPU by default, refreshed every 5 seconds; each process is marked with a risk, and uneasy ones can be trusted or isolated */
function Processes() {
  const [list, setList] = useState<Proc[] | null>(null)
  const [sort, setSort] = useState<{ by: SortKey; up: boolean }>({ by: 'cpu', up: false })
  const [all, setAll] = useState(false)
  const [busy, setBusy] = useState(0)
  const load = async () => {
    const r = await fetch('/api/v1/system/procs').catch(() => null)
    if (r?.ok) setList(await r.json())
  }
  usePoll(load, 5000)
  if (!list) return null
  const dir = sort.up ? 1 : -1
  const rows = [...list]
    .sort((a, b) => {
      const x = a[sort.by]
      const y = b[sort.by]
      const d = typeof x === 'number' && typeof y === 'number' ? x - y : String(x).localeCompare(String(y), locale)
      return d * dir || a.pid - b.pid
    })
    .slice(0, all ? undefined : FEW)
  // Text columns default to ascending, number columns to descending; click again to reverse
  const head = (k: SortKey, label: string) => (
    <button
      type="button"
      onClick={() => setSort((s) => (s.by === k ? { by: k, up: !s.up } : { by: k, up: k === 'name' || k === 'user' || k === 'pid' }))}
      className={cn('transition-colors hover:text-ink', sort.by === k ? 'text-ink-2' : 'text-mute')}
    >
      {label}
      {sort.by === k && (sort.up ? ' ↑' : ' ↓')}
    </button>
  )
  const act = async (p: Proc, what: 'trust' | 'isolate', on: boolean) => {
    if (on && what === 'isolate') {
      const ok = await confirm({
        title: t`Isolate ${p.name}?`,
        desc: t`The process will be paused. It won't run or read and write files. You can undo this anytime. ` + (p.why ? t`Reason: ${p.why}.` : ''),
        confirmText: t`Isolate`,
        danger: true,
      })
      if (!ok) return
    }
    if (on && what === 'trust' && p.class === 'danger') {
      const ok = await confirm({
        title: t`Trust ${p.name}?`,
        desc: t`${p.why}. Only trust it if you installed it yourself. It's checked again if the program file changes.`,
        confirmText: t`Trust`,
        danger: true,
      })
      if (!ok) return
    }
    setBusy(p.pid)
    const done = { trust: on ? t`${p.name} trusted` : t`${p.name} no longer trusted`, isolate: on ? t`${p.name} isolated` : t`${p.name} released` }[what]
    const out = await attempt(request(`/api/v1/system/procs/${p.pid}/${what}`, 'POST', { exe: p.exe, hash: p.hash, name: p.name, on }), done)
    setBusy(0)
    if (out) void load()
  }
  // Actions use small icons with a tooltip on hover; normal processes have no actions
  const actions = (p: Proc) => {
    const btn = (label: string, d: string, what: 'trust' | 'isolate', on: boolean, danger = false) => (
      <IconButton size="sm" label={label} d={d} danger={danger} disabled={!!busy} onClick={() => void act(p, what, on)} />
    )
    switch (p.class) {
      case 'unknown':
      case 'suspect':
      case 'danger':
        return (
          <>
            {btn(t`Trust`, ICON.shield, 'trust', true)}
            {btn(t`Isolate (pause)`, ICON.pause, 'isolate', true, true)}
          </>
        )
      case 'trusted':
        return btn(t`Stop trusting`, ICON.restore, 'trust', false)
      case 'isolated':
        return btn(t`Release`, ICON.play, 'isolate', false)
    }
    return null
  }
  return (
    <SettingsPanel title={t`Processes`}>
      <table className="w-full table-fixed text-[13px]">
        <thead>
          <tr className="border-b border-edge text-left text-xs text-mute">
            <th className="px-5 py-2.5 font-normal">{head('name', t`Name`)}</th>
            <th className="w-28 py-2.5 font-normal max-sm:hidden">{head('user', t`User`)}</th>
            <th className="w-20 py-2.5 text-right font-normal">{head('cpu', 'CPU')}</th>
            <th className="w-24 py-2.5 text-right font-normal">{head('mem', t`Memory`)}</th>
            <th className="w-24 py-2.5 text-right font-normal max-sm:hidden">{head('pid', 'PID')}</th>
            <th className="w-24 py-2.5 pr-4 max-sm:hidden" aria-label={t`Actions`} />
          </tr>
        </thead>
        <tbody>
          {rows.map((p) => (
            <tr key={p.pid} className="border-b border-edge last:border-b-0">
              <td className="py-2 pl-5" title={p.cmd}>
                <span className="flex min-w-0 items-center gap-2">
                  <span className="truncate text-ink-2">{p.name}</span>
                  {p.class && p.class !== 'normal' && (
                    <span title={p.why} className={cn('shrink-0 rounded-full px-2 py-px text-[11px] leading-[18px]', RISK[p.class][1])}>
                      {RISK[p.class][0]}
                    </span>
                  )}
                </span>
              </td>
              <td className="truncate py-2 text-sub max-sm:hidden">{p.user}</td>
              <td className={cn('py-2 text-right tabular-nums', p.cpu >= 50 ? 'text-orange-300' : 'text-ink-2')}>{p.cpu < 0.05 ? '0' : p.cpu.toFixed(1)}%</td>
              <td className="py-2 text-right text-ink-2 tabular-nums">{bytes(p.mem)}</td>
              <td className="py-2 text-right font-mono text-xs text-sub max-sm:hidden">{p.pid}</td>
              <td className="py-0.5 pr-4 max-sm:hidden">
                <span className="flex justify-end gap-0.5">{actions(p)}</span>
              </td>
            </tr>
          ))}
        </tbody>
      </table>
      {list.length > FEW && (
        <button type="button" onClick={() => setAll(!all)} className="w-full border-t border-edge py-2.5 text-[13px] text-sub transition-colors hover:text-ink">
          {all ? t`Show less` : t`Show all ${list.length}`}
        </button>
      )}
    </SettingsPanel>
  )
}

/** On a computer, placed under the secondary menu: uptime and power actions; the phone's list page already has these */
export function Device() {
  const edit = useEdit()
  const h = useStore(host)
  useMinute()
  const up = h ? dur(Date.now() - h.bootAt) : ''
  return (
    <section className="flex flex-wrap items-center justify-between gap-x-6 gap-y-3">
      <div className="flex min-w-0 items-center gap-3">
        <span className="flex items-center gap-1.5 text-xs whitespace-nowrap text-sub">
          <span aria-hidden="true" className="size-1.5 rounded-full bg-ok" />
          {t`Running for ${up}`}
        </span>
      </div>
      <div className={cn('flex shrink-0 items-center gap-2', !edit && 'hidden')}>
        <Button size="sm" icon={ICON.refresh} onClick={() => void power('reboot')}>
          {t`Restart`}
        </Button>
        <Button size="sm" icon={ICON.power} variant="danger" onClick={() => void power('shutdown')}>
          {t`Shut down`}
        </Button>
      </div>
    </section>
  )
}
