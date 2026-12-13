import { defaultName } from '../../api/snaps'
import { useEffect, useState, type ReactNode } from 'react'
import { useEdit } from '../../api/access'
import { loadUsage, vmCall, vmInfo, type Vm, type VmPoint, type VmUsage } from '../../api/vms'
import { AreaChart, type Series } from '../../components/Chart'
import { Field, Input, Select } from '../../components/form'
import { Icon } from '../../components/Icon'
import { ICON } from '../../components/icons'
import { Dialog, Menu } from '../../components/overlay'
import { Button, DialogActions, IconButton, Toggle } from '../../components/ui'
import { cn } from '../../lib/cn'
import { C1, C2 } from '../../lib/colors'
import { confirm } from '../../lib/confirm'
import { ago, disk as size, mem, rate } from '../../lib/format'
import { usePoll } from '../../lib/hooks'
import { t } from '../../lib/i18n'
import { useStore } from '../../lib/store'
import { added, allIps, coreOptions, ipLabel, NET_HINT, NET_OPTIONS, preparing, ramOptions, restart, SETTLED, snapshot, STATE, stop, uptime, vmMenu } from './actions'
import { Group, Item, PLAIN } from './Group'
import { Hardware as HardwareList, IpDialog, type IpTarget } from './Hardware'
import { Figure, Stage, StateDot } from './VmCard'

type Hardware = Pick<Vm, 'vcpu' | 'ram' | 'net'>
const save = (v: Vm, p: Partial<Hardware & { name: string }>, done: string | (() => void) = t`Saved`) => vmCall(`${v.id}/edit`, { name: v.name, vcpu: v.vcpu, ram: v.ram, net: v.net, ...p }, done)

/** Two rows use the same columns, left and right edges aligned */
const COLUMNS = 'grid lg:grid-cols-[minmax(0,1.25fr)_minmax(0,1fr)]'

/** Page title, click to edit: Enter or click elsewhere saves, Esc restores */
function Name({ vm: v }: { vm: Vm }) {
  return (
    <h1 className="text-2xl font-semibold tracking-tight md:text-[28px]">
      <label className="group -ml-2 flex items-center gap-1">
        <input
          key={v.name}
          defaultValue={v.name}
          aria-label={t`Name`}
          autoComplete="off"
          spellCheck={false}
          className="field-sizing-content h-10 max-w-full min-w-0 rounded-lg bg-transparent px-2 text-[length:inherit]! outline-none hover:bg-tint/[0.04] focus:bg-tint/[0.06]"
          onKeyDown={(e) => {
            if (e.nativeEvent.isComposing || (e.key !== 'Enter' && e.key !== 'Escape')) return
            if (e.key === 'Escape') e.currentTarget.value = v.name
            e.currentTarget.blur()
          }}
          onBlur={async (e) => {
            const el = e.currentTarget
            const name = el.value.trim()
            if (!name || name === v.name || !(await save(v, { name }))) el.value = v.name
          }}
        />
        <Icon d={ICON.edit} size={14} stroke={1.7} className="shrink-0 text-mute transition-colors group-hover:text-ink" />
      </label>
    </h1>
  )
}

/** One resource: name and settings on top, current usage below */
function Tile({ label, set, wide, children }: { label: string; set: ReactNode; wide?: boolean; children: ReactNode }) {
  return (
    <section className={cn('card flex min-w-0 flex-col justify-between gap-1 rounded-2xl px-4 pt-2.5 pb-4', wide && 'max-sm:col-span-2')}>
      <div className="flex h-8 items-center justify-between gap-2 text-[13px]">
        <h2 className="shrink-0">{label}</h2>
        <div className="-mr-2 min-w-0 text-sub">{set}</div>
      </div>
      <div className="min-w-0">{children}</div>
    </section>
  )
}

const percent = (n: number) => `${Math.round(n)}%`
const speed = (n: number) => rate(n).replace(/^0$/, '0 KB/s')
/** Kept outside the component so the reference is stable and the chart can skip redrawing */
const CPU: Series<VmPoint>[] = [{ key: 'cpu', label: 'CPU', color: C1 }]
const MEM: Series<VmPoint>[] = [{ key: 'mem', label: t`Memory`, color: C1 }]
const DISK: Series<VmPoint>[] = [
  { key: 'read', label: t`Read`, color: C1 },
  { key: 'write', label: t`Write`, color: C2 },
]
const NETWORK: Series<VmPoint>[] = [
  { key: 'down', label: t`Down`, color: C1 },
  { key: 'up', label: t`Up`, color: C2 },
]
const NETS = NET_OPTIONS.map((x) => ({ ...x, sub: NET_HINT[x.id] }))

/** The legend doubles as the current speed */
const Speeds = ({ now, series }: { now?: VmPoint; series: Series<VmPoint>[] }) => (
  <div className="flex h-5 items-center gap-x-4 overflow-hidden text-xs whitespace-nowrap tabular-nums lg:max-xl:gap-x-2">
    {series.map((s) => (
      <span key={s.key} className="flex items-center gap-1.5">
        <span className="h-0.5 w-2 rounded-full" style={{ background: s.color }} />
        <span className="text-sub lg:max-xl:hidden">{s.label}</span>
        {now ? speed(now[s.key]) : '—'}
      </span>
    ))}
  </div>
)

/** Keep a baseline when there is no data, so the card height does not change */
const UsageChart = ({ points = [], ...p }: { points?: VmPoint[]; label: string; series: Series<VmPoint>[]; max?: number; format: (n: number) => string; height: number }) => (
  <div className="mt-1.5">{points.length > 1 ? <AreaChart bare data={points} unit="" step={3} {...p} /> : <div className="border-b border-track" style={{ height: p.height }} />}</div>
)

function SnapshotDialog({ vm: v, open, onClose }: { vm: Vm; open: boolean; onClose: () => void }) {
  const [name, setName] = useState('')
  useEffect(() => void (open && setName('')), [open])
  return (
    <Dialog
      open={open}
      onClose={onClose}
      size="sm"
      title={t`Take snapshot`}
      footer={
        <DialogActions onCancel={onClose} form="vm-snap">
          {t`Create`}
        </DialogActions>
      }
    >
      <form
        id="vm-snap"
        onSubmit={(e) => {
          e.preventDefault()
          void snapshot(v, name.trim())
          onClose()
        }}
      >
        <Field label={t`Name`}>{(id) => <Input id={id} value={name} onChange={(e) => setName(e.target.value)} autoComplete="off" placeholder={t`Optional`} />}</Field>
      </form>
    </Dialog>
  )
}

/** Page of one VM; changes save immediately, hardware changes take effect after a restart while it is running */
export function VmPage({ vm: v, onConsole }: { vm: Vm; onConsole: () => void }) {
  const edit = useEdit()
  const del = useEdit(3)
  const info = useStore(vmInfo)
  const [snapping, setSnapping] = useState(false)
  const [ip, setIp] = useState<IpTarget | null>(null)
  useEffect(() => void window.scrollTo(0, 0), [])
  const on = v.state === 'running'
  const [usage, setUsage] = useState<VmUsage | null>(null)
  usePoll(() => loadUsage(v.id).then(setUsage, () => {}), on ? 3000 : 0)
  if (!on && usage) setUsage(null)
  const set = (p: Partial<Hardware>) => void save(v, p, added(v, t`Saved`))
  const locked = !SETTLED.includes(v.state)
  const up = on && v.startedAt ? t`Running for ${uptime(Date.now() - v.startedAt)}` : ''
  const shownIp = on ? allIps(v) : (v.net === 'lan' && v.fixed) || '—'
  return (
    <main className="page pb-10">
      <a href="#/vm" className="mt-3 -ml-1.5 hidden h-9 items-center gap-1 pr-2 text-[13px] text-sub transition-colors hover:text-ink md:mt-5 md:inline-flex">
        <Icon d={ICON.arrowLeft} size={16} stroke={1.8} />
        {t`Virtual machines`}
      </a>
      <header>
        <Name vm={v} />
        <p className="mt-0.5 flex items-center gap-2 text-[13px] text-sub">
          <StateDot vm={v} />
          <span className="min-w-0 truncate">
            {STATE[v.state].label} · {v.error || v.os}
            {up && <span className="sm:hidden"> · {up}</span>}
          </span>
        </p>
      </header>

      <div className={cn('mt-6', COLUMNS, 'gap-3 sm:gap-4')}>
        <div className="card flex min-w-0 flex-col overflow-hidden rounded-2xl">
          <Stage vm={v} large onConsole={onConsole} />
          {/* Start and console are clicked on the screen */}
          <div className="flex h-12 shrink-0 items-center gap-4 pr-2 pl-4 text-[13px] sm:pr-3 sm:pl-5">
            <span className="min-w-0 flex-1 truncate text-sub tabular-nums max-sm:hidden">{v.state === 'preparing' ? `${preparing(v)} ${Math.floor(v.pct)}%` : up || STATE[v.state].label}</span>
            <label className={cn('flex shrink-0 items-center gap-3 max-sm:flex-1', !edit && 'hidden')}>
              {t`Autostart`}
              <Toggle on={v.autostart} label={t`Autostart`} onChange={(x) => void vmCall(`${v.id}/autostart`, { on: x }, x ? t`Autostart turned on` : t`Autostart turned off`)} />
            </label>
            <div className="flex shrink-0 items-center border-l border-edge pl-2 sm:pl-3">
              {on && edit && (
                <>
                  <IconButton d={ICON.refresh} label={t`Restart`} onClick={() => void restart(v)} />
                  <IconButton d={ICON.power} label={t`Shut down`} onClick={() => void stop(v)} />
                </>
              )}
              <Menu label={t`More actions`} items={vmMenu(v)} />
            </div>
          </div>
        </div>

        <div className="grid min-w-0 grid-cols-2 gap-3 sm:gap-4">
          <Tile
            label="CPU"
            set={<Select size="sm" className={PLAIN} label="CPU" disabled={locked || !edit} value={String(v.vcpu)} onChange={(n) => set({ vcpu: +n })} options={coreOptions(info, v.vcpu)} />}
          >
            <Figure text={on ? `${v.cpu} %` : '—'} className="text-2xl leading-8" />
            <UsageChart points={usage?.points} label="CPU" series={CPU} max={100} format={percent} height={52} />
          </Tile>
          <Tile
            label={t`Memory`}
            set={<Select size="sm" className={PLAIN} label={t`Memory`} disabled={locked || !edit} value={String(v.ram)} onChange={(n) => set({ ram: +n })} options={ramOptions(info, v.ram)} />}
          >
            <Figure text={on ? mem(v.mem) : '—'} className="text-2xl leading-8" />
            <UsageChart points={usage?.points} label={t`Memory`} series={MEM} max={v.ram * 2 ** 20} format={mem} height={52} />
          </Tile>
          <Tile wide label={t`Disk`} set={<span className="px-2">{v.disk} GB</span>}>
            <Figure text={size(v.used)} className={cn('text-2xl leading-8', v.used / 2 ** 30 / v.disk >= 0.9 && 'text-warn')} />
            <Speeds now={on ? usage?.points.at(-1) : undefined} series={DISK} />
            <UsageChart points={usage?.points} label={t`Disk I/O`} series={DISK} format={speed} height={32} />
          </Tile>
          <Tile wide label={t`Network`} set={<Select size="sm" className={PLAIN} label={t`Network`} disabled={locked || !edit} value={v.net} onChange={(net) => set({ net })} options={NETS} />}>
            <div className="flex h-8 items-center gap-2">
              <span
                title={`${ipLabel(v)} ${shownIp}`}
                className={cn(
                  'font-light tracking-tight tabular-nums',
                  shownIp.includes('·') ? 'line-clamp-2 text-[13px] leading-4 whitespace-pre-line' : 'truncate text-lg leading-7 lg:max-xl:text-base',
                )}
              >
                {shownIp.replaceAll(' · ', '\n')}
              </span>
              {v.net === 'lan' && (
                <button
                  type="button"
                  aria-label={t`Set IP address`}
                  title={t`Set IP address`}
                  disabled={locked}
                  onClick={() => setIp({ nic: '', fixed: v.fixed })}
                  className="-m-2 shrink-0 p-2 text-mute transition-colors hover:text-ink disabled:opacity-40"
                >
                  <Icon d={ICON.edit} size={14} stroke={1.7} />
                </button>
              )}
            </div>
            {usage && !usage.net ? <p className="h-5 text-xs leading-5 text-sub">{t`No traffic stats for this network type`}</p> : <Speeds now={usage?.points.at(-1)} series={NETWORK} />}
            <UsageChart points={usage?.net ? usage.points : undefined} label={t`Network`} series={NETWORK} format={speed} height={32} />
          </Tile>
        </div>
      </div>

      <div className={cn('mt-6 items-start gap-6 sm:mt-8 lg:gap-4', COLUMNS)}>
        <HardwareList vm={v} onIp={setIp} />
        <Group
          title={t`Snapshots`}
          action={
            edit && (
              <Button size="sm" variant="ghost" icon={ICON.plus} disabled={locked} onClick={() => setSnapping(true)}>
                {t`Create`}
              </Button>
            )
          }
        >
          {v.snapshots.length === 0 && <li className="flex min-h-14 items-center px-5 text-[13px] text-sub">{t`Take one before changing the system, so you can go back if something goes wrong`}</li>}
          {v.snapshots.map((s) => (
            <Item key={s.id} icon={ICON.camera} name={defaultName(s.name)} sub={ago(s.t) + (s.live ? ` · ${t`With memory`}` : '')}>
              {edit && (
                <Button
                  size="sm"
                  variant="ghost"
                  onClick={async () => {
                    if (
                      await confirm({
                        title: t`Revert to "${defaultName(s.name)}"?`,
                        desc: t`The current state will be replaced with the snapshot. Changes made since then will be lost.`,
                        confirmText: t`Revert@vm`,
                        danger: true,
                      })
                    )
                      void vmCall(`${v.id}/revert`, { snap: s.id }, t`Reverted`)
                  }}
                >
                  {t`Revert@vm`}
                </Button>
              )}
              {del && (
                <IconButton
                  size="sm"
                  danger
                  d={ICON.trash}
                  label={t`Delete snapshot ${defaultName(s.name)}`}
                  onClick={async () => {
                    if (await confirm({ title: t`Delete snapshot?`, desc: t`"${defaultName(s.name)}" will be permanently deleted.`, confirmText: t`Delete`, danger: true }))
                      void vmCall(`${v.id}/unsnap`, { snap: s.id }, t`Snapshot deleted`)
                  }}
                />
              )}
            </Item>
          ))}
        </Group>
      </div>

      <IpDialog vm={v} target={ip} onClose={() => setIp(null)} />
      <SnapshotDialog vm={v} open={snapping} onClose={() => setSnapping(false)} />
    </main>
  )
}
