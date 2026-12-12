import { md } from '../../../lib/format'
import { useEffect, useState, type ReactNode } from 'react'
import { sharing } from '../../../api/sharing'
import { snapAction, SNAP_TOP, snapDirs, type Snap, type SnapPolicy } from '../../../api/snaps'
import type { Pool } from '../../../api/types'
import { Checkbox, Field, Input, Select } from '../../../components/form'
import { Dialog } from '../../../components/overlay'
import { Badge, DialogActions } from '../../../components/ui'
import { cn } from '../../../lib/cn'
import { t } from '../../../lib/i18n'
import { mdhm } from '../../../lib/format'
import { useLast } from '../../../lib/hooks'
import { useStore } from '../../../lib/store'

export type PoolSnap = Snap & { pool: string }
type Kind = 'dirs' | 'clone' | 'pool'

/** Restore mode: only restore some folders (default), clone as a new folder (safest), roll back the whole storage pool */
export function RestoreDialog({ snap, pool, policy, onClose }: { snap: PoolSnap | null; pool?: Pool; policy: SnapPolicy; onClose: () => void }) {
  const s = useLast(snap ?? undefined)
  const p = useLast(pool)
  const shares = useStore(sharing)?.shares ?? []
  const [mine, setMine] = useState<string[] | null>(null)
  const [empty, setEmpty] = useState<string[]>([])
  const [files, setFiles] = useState<number>()
  const [kind, setKind] = useState<Kind>('dirs')
  const [picked, setPicked] = useState<string[]>([])
  const [src, setSrc] = useState('')
  const [clone, setClone] = useState('')
  const [preSnap, setPreSnap] = useState(true)
  const [typed, setTyped] = useState('')
  useEffect(() => {
    if (!snap) return
    setKind('dirs')
    setPicked([])
    setMine(null)
    setFiles(undefined)
    setSrc('')
    setTyped('')
    setPreSnap(policy.preSnap)
    let live = true
    snapDirs(snap.pool, snap.id)
      .catch(() => ({ dirs: [] as string[], empty: [] as string[], files: undefined }))
      .then(({ dirs: top, empty, files }) => {
        if (!live) return
        // A share may be one level deeper; list those too
        const deep = shares.filter((x) => pool && x.path.startsWith(`${pool.mount}/`)).map((x) => x.path.slice(pool!.mount.length + 1))
        const list = [...new Set([...top, ...deep])]
        setMine(list)
        setEmpty(empty)
        setFiles(files)
        setSrc(files !== undefined ? SNAP_TOP : (list.find((x) => !empty.includes(x)) ?? list[0] ?? ''))
      })
    return () => {
      live = false
    }
    // Initialize only on open (when the snapshot changes); after that the user edits
  }, [snap?.pool, snap?.id])
  useEffect(() => {
    if (s) setClone(`${src === SNAP_TOP ? t`Snapshots` : src.split('/').pop()}-${md(s.t)}`)
  }, [src, s?.id])

  const cloneTaken = !!mine?.includes(clone.trim()) || shares.some((x) => x.name === clone.trim())
  const ready = kind === 'dirs' ? picked.length > 0 : kind === 'clone' ? !!src && !!clone.trim() && !cloneTaken : typed === p?.name
  const submit = async () => {
    if (!s || !ready) return
    const body = { pool: s.pool, ids: [s.id], kind, dirs: kind === 'dirs' ? picked : kind === 'clone' ? [src] : [], name: kind === 'clone' ? clone.trim() : '', preSnap: preSnap && kind !== 'clone' }
    if (await snapAction('restore', body, kind === 'clone' ? t`Cloning started` : t`Restore started`)) onClose()
  }

  return (
    <Dialog
      open={!!snap}
      onClose={onClose}
      title={t`Restore from "${s?.name ?? ''}"`}
      desc={s && p ? t`${p.name} · data from ${mdhm(s.t)}` : undefined}
      footer={
        <DialogActions onCancel={onClose} variant={kind === 'pool' ? 'danger' : 'primary'} disabled={!ready} onClick={submit}>
          {kind === 'clone' ? t`Clone` : kind === 'pool' ? t`Roll back entire pool` : t`Restore@snapshot`}
        </DialogActions>
      }
    >
      <div className="space-y-2">
        <Choice on={kind === 'dirs'} onPick={() => setKind('dirs')} title={t`Restore folders`} desc={t`Selected folders go back to how they were in the snapshot. Others aren't affected`}>
          <div className="flex flex-wrap gap-x-4 gap-y-1">
            {!mine?.length && !files && <span className="text-xs text-mute">{mine ? t`No folders in this snapshot` : t`Loading…`}</span>}
            {mine?.map((x) => (
              <Checkbox key={x} checked={picked.includes(x)} onChange={(v) => setPicked((l) => (v ? [...l, x] : l.filter((n) => n !== x)))}>
                <span className="text-sm">{x}</span>
                {empty.includes(x) && <span className="ml-1.5 text-xs text-mute">{t`Empty@state`}</span>}
              </Checkbox>
            ))}
            {!!files && (
              <Checkbox checked={picked.includes(SNAP_TOP)} onChange={(v) => setPicked((l) => (v ? [...l, SNAP_TOP] : l.filter((n) => n !== SNAP_TOP)))}>
                <span className="text-sm">{t`Files outside folders`}</span>
                <span className="ml-1.5 text-xs text-mute">{t`${files} files; newer files are kept`}</span>
              </Checkbox>
            )}
          </div>
        </Choice>
        <Choice
          on={kind === 'clone'}
          onPick={() => setKind('clone')}
          title={t`Clone to a new folder`}
          desc={t`Puts the snapshot's contents in a new folder without changing existing data. If the original was shared, the new one is too`}
          tag={t`Safest`}
        >
          <div className="grid grid-cols-[1fr_1.3fr] gap-3">
            <Field label={t`Source`}>
              {(id) => (
                <Select
                  id={id}
                  value={src}
                  onChange={setSrc}
                  options={[
                    ...(files !== undefined ? [{ id: SNAP_TOP, name: t`Everything` }] : []),
                    ...(mine ?? []).map((x) => ({ id: x, name: x, hint: empty.includes(x) ? t`Empty@state` : undefined })),
                  ]}
                />
              )}
            </Field>
            <Field label={t`New folder name`} error={cloneTaken && t`A folder with this name already exists`}>
              {(id) => <Input id={id} value={clone} onChange={(e) => setClone(e.target.value)} invalid={cloneTaken} autoComplete="off" />}
            </Field>
          </div>
        </Choice>
        <Choice
          on={kind === 'pool'}
          onPick={() => setKind('pool')}
          title={t`Roll back entire pool`}
          desc={t`All folders go back to the snapshot. Files added or changed since then are lost. Stop containers that use the pool first`}
          danger
        >
          <Field label={t`Type "${p?.name ?? ''}" to confirm`}>{(id) => <Input id={id} value={typed} onChange={(e) => setTyped(e.target.value)} placeholder={p?.name} autoComplete="off" />}</Field>
        </Choice>
      </div>
      {kind !== 'clone' && (
        <div className="mt-4">
          <Checkbox checked={preSnap} onChange={setPreSnap}>
            <span className="text-sm">{t`Save the current state before restoring`}</span>
            <span className="block text-xs text-sub">{t`Takes a snapshot automatically so you can undo a wrong restore`}</span>
          </Checkbox>
        </div>
      )}
    </Dialog>
  )
}

function Choice({ on, onPick, title, desc, tag, danger, children }: { on: boolean; onPick: () => void; title: string; desc: string; tag?: string; danger?: boolean; children: ReactNode }) {
  return (
    <div className={cn('rounded-lg border transition-colors', on ? (danger ? 'border-dash bg-tint/[0.04]' : 'border-accent/55 bg-accent/[0.05]') : 'border-edge hover:border-dash')}>
      <button type="button" role="radio" aria-checked={on} onClick={onPick} className="flex w-full items-start gap-3 px-4 py-3 text-left">
        <span className={cn('mt-0.5 flex size-4 shrink-0 items-center justify-center rounded-full border', on ? (danger ? 'border-bad' : 'border-accent') : 'border-dash')}>
          {on && <span className={cn('size-2 rounded-full', danger ? 'bg-bad' : 'bg-accent')} />}
        </span>
        <span className="min-w-0">
          <span className="flex items-center gap-2 text-sm font-medium">
            {title}
            {tag && <Badge tone="ok">{tag}</Badge>}
          </span>
          <span className="mt-0.5 block text-xs leading-5 text-sub">{desc}</span>
        </span>
      </button>
      {on && <div className="px-4 pb-4 pl-11">{children}</div>}
    </div>
  )
}
