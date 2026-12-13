import { useState } from 'react'
import { manage, poolBusy } from '../../api/pools'
import type { Disk } from '../../api/types'
import { Field, Select } from '../../components/form'
import { Dialog } from '../../components/overlay'
import { Callout, DialogActions } from '../../components/ui'
import { disk as size } from '../../lib/format'
import { useStore } from '../../lib/store'
import { t } from '../../lib/i18n'
import { modelOf, type DiskPick } from './poolUtils'

/** Expand, replace a drive, set a hot spare; remounted on every open */
export function PickDiskDialog({ state: { pool: p, mode }, disks, onClose }: { state: NonNullable<DiskPick>; disks: Disk[]; onClose: () => void }) {
  const members = disks.filter((d) => p.disks.includes(d.id))
  const idle = disks.filter((d) => d.empty)
  // Leave a 1 MiB margin like the server, otherwise a chosen drive would still be reported too small
  const free = idle.filter((d) => d.size >= p.need + 2 ** 20)
  const [slot, setSlot] = useState(free[0]?.id ?? '')
  // By default replace the one with the lowest health; if a drive is already missing, fill that in
  const [from, setFrom] = useState(() => (p.degraded ? '' : ([...members].sort((a, b) => (a.smart?.score ?? 100) - (b.smart?.score ?? 100))[0]?.id ?? '')))
  const busy = !!useStore(poolBusy)[p.id]
  const bay = (id: string) => disks.find((d) => d.id === id)?.bay ?? id
  const option = (d: Disk, hint: string) => ({ id: d.id, name: d.bay, sub: modelOf(d), hint })
  const copy = {
    expand: {
      title: t`Expand ${p.name}@pool`,
      desc: t`Once the new drive joins, data is redistributed automatically. This may take a few hours, and you can keep using the pool. Capacity grows when it's done.`,
      ok: t`Expand`,
      done: t`Expanding ${p.name}…`,
    },
    spare: {
      title: p.spare ? t`Change hot spare for ${p.name}` : t`Set up a hot spare for ${p.name}`,
      desc: p.spare ? t`Currently ${bay(p.spare)}. After the change, it becomes unassigned.` : t`If a drive fails, the hot spare takes over and rebuilding starts automatically.`,
      ok: t`Set as hot spare`,
      done: t`Hot spare set`,
    },
    replace: {
      title: t`Replace a drive in ${p.name}`,
      desc: p.degraded
        ? t`The array is missing a drive. Rebuilding starts automatically once you add a new one.`
        : t`Data is copied to the new drive first, then the old drive is removed and erased, keeping redundancy the whole time. Once all drives are larger, capacity grows automatically.`,
      ok: t`Replace`,
      done: t`Replacing a drive in ${p.name}`,
    },
  }[mode]
  // After a replacement, if every drive is clearly larger, the array uses the extra space automatically; consistent with the server's rule
  const least = Math.min(...disks.filter((d) => d.id === slot || d.id === p.spare || (p.disks.includes(d.id) && d.id !== from)).map((d) => d.size))
  const after = mode === 'expand' ? p.size + p.need : mode === 'replace' && p.need && least >= p.need * 1.1 ? (p.size * least) / p.need : 0
  const submit = async () => {
    if (await manage(mode, copy.done, { pool: p.id, disks: [slot], from })) onClose()
  }

  return (
    <Dialog
      open
      onClose={onClose}
      title={copy.title}
      desc={copy.desc}
      footer={
        <DialogActions onCancel={onClose} disabled={!slot} loading={busy} onClick={submit}>
          {copy.ok}
        </DialogActions>
      }
    >
      <div className="space-y-5">
        {mode === 'replace' && !p.degraded && (
          <Field label={t`Drive to replace`}>
            {(id) => <Select id={id} value={from} onChange={setFrom} options={members.map((d) => option(d, size(d.size) + (d.smart ? t` · Health ${d.smart.score}` : '')))} />}
          </Field>
        )}
        {free.length === 0 ? (
          <Callout tone="warn" title={idle.length ? t`No suitable drives` : t`No available drives`}>
            {p.degraded ? t`Plug in an empty drive of ${size(p.need)} or larger. It shows up here once it's detected.` : t`You need an empty drive of ${size(p.need)} or larger.`}
          </Callout>
        ) : (
          <Field label={mode === 'replace' ? t`New drive` : t`Drive`}>{(id) => <Select id={id} value={slot} onChange={setSlot} options={free.map((d) => option(d, size(d.size)))} />}</Field>
        )}
        {after > 0 && slot && (
          <p className="flex items-baseline justify-between text-[13px] text-sub">
            {mode === 'expand' ? t`Capacity after expanding` : t`Capacity after replacing`}
            <span className="tabular-nums">
              {size(p.size)} → <span className="text-ink">{size(after)}</span>
            </span>
          </p>
        )}
      </div>
    </Dialog>
  )
}
