import { useState } from 'react'
import { account, loadAccount } from '../../api/auth'
import { disks as live } from '../../api/live'
import { manage, poolBusy } from '../../api/pools'
import { snapAction } from '../../api/snaps'
import type { Layout } from '../../api/types'
import { Checkbox, Field, Input, More } from '../../components/form'
import { Dialog } from '../../components/overlay'
import { Button, Callout } from '../../components/ui'
import { cn } from '../../lib/cn'
import { t } from '../../lib/i18n'
import { disk as size } from '../../lib/format'
import { useStore } from '../../lib/store'
import { backupKey, nameError, wipeDisk } from './poolActions'
import { RaidPicker } from './RaidPicker'
import { byBay, LEVELS, modelOf, poolCap, rateText, recommend, SINGLE, slowSlot, suit } from './poolUtils'

/** Remounted on every open, so the last choice is not kept. Choose drives first, then pick from the RAID levels those drives can form */
export function CreatePoolDialog({ layout, onClose }: { layout: Layout; onClose: () => void }) {
  // Drives and storage pools change during creation (new pool appears, drives are no longer free); show them as at submit time to avoid "same name" / "choose a drive" errors
  const [sent, setSent] = useState<Layout | null>(null)
  const { disks, pools } = sent ?? layout
  const free = disks.filter((d) => d.empty).sort(byBay)
  const best = recommend(free)
  const [name, setName] = useState(() => {
    let n = 1
    while (pools.some((p) => p.name === t`Pool ${n}`)) n++
    return t`Pool ${n}`
  })
  const [chosen, setChosen] = useState('') // RAID chosen by the user; reverts to the recommended one when a change in drive count makes it unsuitable
  const [picked, setPicked] = useState(() => best?.disks.map((d) => d.id) ?? [])
  const [enc, setEnc] = useState(false)
  const [snap, setSnap] = useState(false)
  const [more, setMore] = useState(false)
  // The USB stick system is still in temporary mode: after creating, also save the system here
  const temporary = (['temporary', 'unavailable'] as (string | undefined)[]).includes(useStore(account)?.storage)
  const [keep, setKeep] = useState(true)
  const [tried, setTried] = useState(false)
  const doing = useStore(poolBusy)
  const busy = !!doing.new
  const old = disks.filter((d) => d.old).sort(byBay)

  const sel = free.filter((d) => picked.includes(d.id))
  const sizes = sel.map((d) => d.size)
  const fits = LEVELS.filter((l) => sel.length >= l.min && sel.length <= l.max)
  const level = fits.some((l) => l.id === chosen) ? chosen : suit(sel.length)
  const errors = { name: sent ? '' : nameError(name, 'btrfs'), disks: !sel.length ? t`Select drives` : !fits.length ? t`Up to ${Math.max(...LEVELS.map((l) => l.max))} drives` : '' }
  const mixed = level !== SINGLE && new Set(sizes.map((n) => size(n))).size > 1
  // Some chosen drives are in slow slots and some are fast: the whole storage pool will be slowed down
  const slow = sel.filter(slowSlot)
  const drag = slow.length > 0 && slow.length < sel.length ? t`Slot speed limited for ${slow.map((d) => d.bay).join(t`, `)} (${rateText(slow[0])}), slowing down the whole pool.` : ''
  const note =
    tried && errors.disks
      ? errors.disks
      : drag
        ? drag
        : !mixed
          ? ''
          : level === 'RAID 0'
            ? t`Drive sizes differ. All capacity is usable, but speed drops once the smaller drives fill up.`
            : t`Drive sizes differ. Capacity is based on the smallest (${size(Math.min(...sizes))}).`

  const submit = () => {
    setTried(true)
    if (busy || errors.name || errors.disks) return
    // Close only on success: on failure keep the chosen name, drives and level so a small change can retry
    setSent(layout)
    const system = temporary && keep && !enc
    void manage('create', t`Created ${name.trim()}`, { name: name.trim(), level, disks: sel.map((d) => d.id), fs: 'btrfs', enc, system }).then((ok) => {
      if (!ok) return setSent(null)
      onClose()
      if (system) void loadAccount()
      const made = live.get()?.pools.find((p) => p.name === name.trim())
      // Daily snapshots kept 30 days, the same as the snapshot page suggests; a failure shows its own toast
      if (snap && made) void snapAction('policy', { pool: made.id, policy: { on: true, every: 'day', at: '03:00', weekday: 0, keep: 30, preSnap: true, browse: false } }, '')
      // Show the key right away for encrypted pools: if the system drive fails it is the only way to open them
      if (enc && made) void backupKey(made)
    })
  }

  return (
    <Dialog
      open
      onClose={onClose}
      size="lg"
      title={t`Create storage pool`}
      footer={
        <>
          <span className="mr-auto font-mono text-[13px] text-sub">{t`Usable capacity ≈ ${errors.disks ? '—' : size(poolCap(level, sizes))}`}</span>
          <Button onClick={onClose}>{t`Cancel`}</Button>
          <Button variant="primary" type="submit" form="create-pool" loading={busy}>
            {t`Create`}
          </Button>
        </>
      }
    >
      <form id="create-pool" className="space-y-5" onSubmit={(e) => (e.preventDefault(), submit())}>
        <Field label={t`Name`} error={tried && errors.name}>
          {(id) => <Input id={id} value={name} onChange={(e) => setName(e.target.value)} invalid={tried && !!errors.name} autoComplete="off" />}
        </Field>
        <div>
          <div className="mb-2 flex items-baseline justify-between">
            <span className="text-[13px] font-medium">{t`Drives`}</span>
            <span className="text-xs text-sub">{t`${sel.length} selected · ${free.length} available`}</span>
          </div>
          {free.length === 0 ? (
            <Callout tone="warn" title={t`No unassigned drives`}>
              {old.length ? t`The drives below have old data. Erase them to use them.` : t`Insert a new drive, or delete a pool you no longer use.`}
            </Callout>
          ) : (
            <div className="grid gap-2 sm:grid-cols-2">
              {free.map((d) => (
                <div key={d.id} className={cn('rounded-md border px-3.5 py-3 transition-colors', picked.includes(d.id) ? 'border-accent/60 bg-accent/[0.06]' : 'border-edge')}>
                  <Checkbox checked={picked.includes(d.id)} onChange={(on) => setPicked((x) => (on ? [...x, d.id] : x.filter((s) => s !== d.id)))}>
                    <span className="block truncate text-sm">
                      {d.bay} · {modelOf(d)}
                    </span>
                    <span className="mt-0.5 block font-mono text-xs text-sub">
                      {size(d.size)}
                      {d.smart && t` · Health ${d.smart.score}`}
                    </span>
                    {slowSlot(d) && <span className="mt-0.5 block text-xs text-orange-300">{t`Slot speed limited, ${rateText(d)}`}</span>}
                  </Checkbox>
                </div>
              ))}
            </div>
          )}
          {old.length > 0 && (
            <div className="mt-2 grid gap-2 sm:grid-cols-2">
              {old.map((d) => (
                <div key={d.id} className="flex items-center gap-3 rounded-md border border-dashed border-edge px-3.5 py-3">
                  <span className="min-w-0 flex-1">
                    <span className="block truncate text-sm text-sub">
                      {d.bay} · {modelOf(d)}
                    </span>
                    <span className="mt-0.5 block truncate text-xs text-orange-300">
                      {size(d.size)} · {d.old!.what}
                    </span>
                  </span>
                  <Button size="sm" loading={!!doing[d.id]} onClick={() => void wipeDisk(d)}>
                    {t`Erase`}
                  </Button>
                </div>
              ))}
            </div>
          )}
          <p className={cn('mt-2 min-h-4 text-xs', tried && errors.disks ? 'text-red-300' : 'text-orange-300')}>{note}</p>
        </div>
        <div>
          <div className="mb-2 text-[13px] font-medium">{t`RAID level`}</div>
          <RaidPicker sizes={sizes} level={level} onChange={setChosen} />
        </div>
        <More open={more} onChange={setMore} label={more ? t`Show less` : t`Show more`}>
          <Checkbox checked={snap} onChange={setSnap}>
            <span className="block">{t`Automatic snapshots`}</span>
            <span className="mt-0.5 block text-xs leading-5 text-sub">{t`One a day at 03:00, kept for 30 days. Recovers files deleted by mistake or encrypted by ransomware`}</span>
          </Checkbox>
          <Checkbox checked={enc} onChange={setEnc}>
            <span className="block">{t`Encrypt pool`}</span>
            <span className="mt-0.5 block text-xs leading-5 text-sub">{t`Data stays unreadable if a drive is lost or sent for repair. Back up the key after creating the pool`}</span>
          </Checkbox>
        </More>
        {temporary && (
          <Checkbox checked={keep && !enc} onChange={setKeep} disabled={enc}>
            <span className="block">{t`Keep the system on this pool`}</span>
            <span className="mt-0.5 block text-xs leading-5 text-sub">
              {enc
                ? t`An encrypted pool isn't unlocked at startup, so it can't keep the system`
                : t`Running in temporary mode. Accounts, settings and the database are copied here and kept after restarts`}
            </span>
          </Checkbox>
        )}
      </form>
    </Dialog>
  )
}
