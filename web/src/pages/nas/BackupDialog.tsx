import { useEffect, useState, type ReactNode } from 'react'
import { Icon } from '../../components/Icon'
import { PathPicker } from '../../components/PathPicker'
import { Field, Input, Select } from '../../components/form'
import { ICON } from '../../components/icons'
import { Dialog, Menu, type MenuItem } from '../../components/overlay'
import { DialogActions, IconButton } from '../../components/ui'
import { BACKUP_MODES, call, defaultDir, destPath, inside, MANUAL, nested, sameVolume, srcName, targetIcon, useBackupTargets, type BackupJob, type BackupMode } from '../../api/backups'
import { backupOnly, netMounts } from '../../api/mounts'
import { sharing, type Volume } from '../../api/sharing'
import { bytes, disk } from '../../lib/format'
import { cn } from '../../lib/cn'
import { t } from '../../lib/i18n'
import { useLast } from '../../lib/hooks'
import { useStore } from '../../lib/store'
import { AddMountDialog } from './AddMountDialog'
import { RemotePicker } from './RemotePicker'
import { PathTree, SrcLine } from './PathTree'

// Values stored on the server; display with t(s)
const SCHEDULES = ['Hourly', 'Daily at 02:00', 'Daily at 03:00', 'Daily at 23:00', 'Sundays at 03:00', MANUAL]

const MODE_DESC: Record<BackupMode, (n: string) => string> = {
  inc: () => t`The first backup is full; after that only changes are sent. Each version can be restored on its own.`,
  full: (n) => t`Copies all files every time, using up to ${n}× the original space. Best for small data.`,
  mirror: () => t`Matches the original and keeps only the latest copy. Files deleted from the original are deleted from the backup too.`,
}

const MODE_HINT: Record<BackupMode, string> = { inc: t`Recommended`, full: t`Uses the most space`, mirror: t`One copy only` }

/** Create / edit a backup job: the source can be any number of folders; several destinations can be checked, and other storage can be added on the spot */
/** Selected list + add: the whole block is clickable when empty; height fits two items so the dialog does not jump while choosing */
function PickBox({
  title,
  add,
  hint,
  items,
  width,
  count,
  invalid,
  children,
}: {
  title: string
  add: string
  hint: string
  items: MenuItem[]
  width: number
  count: number
  invalid?: boolean
  children: ReactNode
}) {
  return (
    <div className="flex min-w-0 flex-col">
      <div className="mb-1.5 text-[13px] font-medium">{title}</div>
      <div className={cn('flex flex-1 flex-col rounded-lg border transition-colors sm:min-h-[163px]', invalid ? 'border-tint/30' : 'border-edge')}>
        {count > 0 && <ul className="max-h-[232px] overflow-y-auto py-1">{children}</ul>}
        <div className={cn('flex flex-1 [&>span]:flex [&>span]:flex-1', count > 0 && 'border-t border-edge')}>
          <Menu
            label={add}
            align="start"
            width={width}
            items={items}
            trigger={(props) => (
              <button
                type="button"
                {...props}
                className={cn('flex flex-1 flex-col items-center justify-center gap-1.5 text-[13px] text-sub transition-colors hover:text-ink', count > 0 ? 'min-h-10' : 'min-h-24')}
              >
                <span className="flex items-center gap-2">
                  <Icon d={ICON.plus} size={14} stroke={1.8} />
                  {add}
                </span>
                {!count && <span className="text-xs text-mute">{hint}</span>}
              </button>
            )}
          />
        </div>
      </div>
    </div>
  )
}

export function BackupDialog({ job, onClose }: { job: BackupJob | 'new' | null; onClose: () => void }) {
  const all = useStore(sharing)
  const shareList = (all?.shares ?? []).filter((s) => s.path && !s.gone)
  const targets = useBackupTargets()
  const [adding, setAdding] = useState<'src' | 'dest' | null>(null) // Which side a cloud drive or NAS is being added to
  const shown = useLast(job)
  const old = shown && shown !== 'new' ? shown : null
  const [f, setF] = useState({ name: '', srcs: [] as string[], mode: 'inc' as BackupMode, schedule: SCHEDULES[1], versions: '30' })
  const [picked, setPicked] = useState<{ vol: string; dir: string; touched?: boolean }[]>([])
  const [choosing, setChoosing] = useState<string | null>(null) // Which storage a folder is being chosen for
  const [browsing, setBrowsing] = useState<string | null>(null) // Choosing source folders; the value is the storage to start from
  const nets = useStore(netMounts).filter((m) => !backupOnly(m))
  const online = nets.filter((m) => m.status === 'on').map((m) => ({ pool: m.id, path: m.mount, name: m.name, free: m.free, kind: m.kind }))
  const [placing, setPlacing] = useState(false) // Choosing the destination folder
  const [saving, setSaving] = useState(false)
  const [tried, setTried] = useState(false)
  useEffect(() => {
    if (!job) return
    const e = job === 'new' ? null : job
    setF({ name: e?.name ?? '', srcs: e?.srcs ?? [], mode: e?.mode ?? 'inc', schedule: e?.schedule ?? SCHEDULES[1], versions: String(e?.versions ?? 30) })
    setPicked(e?.dests.map((d) => ({ vol: d.vol, dir: d.dir, touched: true })) ?? [])
    setTried(false)
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, [job])

  const autoName = !f.srcs.length ? t`Backup` : srcName(f.srcs[0]) + (f.srcs.length > 1 ? t` and ${f.srcs.length} more` : '')
  // Skip it if a selected parent folder contains it; adding a parent replaces selected folders inside it
  const covered = (p: string) => f.srcs.find((s) => inside(p, s))
  const addSrc = (p: string) => setF((x) => ({ ...x, srcs: [...x.srcs.filter((s) => !inside(s, p)), p] }))
  const has = (id: string) => picked.some((p) => p.vol === id)
  // Use the default folder until one is chosen by hand, following the backup source
  const dirOf = (t: Volume) => {
    const p = picked.find((x) => x.vol === t.pool)
    return p?.touched ? p.dir : defaultDir(f.srcs, t)
  }
  const on = targets.filter((t) => has(t.pool))
  const same = on.filter((t) => sameVolume(f.srcs, t))
  const loop = on.find((t) => nested(f.srcs, t, dirOf(t)))
  const moved = on.some((t) => old?.srcs.some((s) => f.srcs.includes(s)) && old.dests.some((d) => d.vol === t.pool && d.good && d.dir !== dirOf(t)))
  const toggle = (id: string, v: boolean) => setPicked((l) => (v ? [...l, { vol: id, dir: '' }] : l.filter((x) => x.vol !== id)))
  const lastChoosing = useLast(choosing)
  const lastAdding = useLast(adding)
  const choice = targets.find((t) => t.pool === lastChoosing)
  const remote = choice?.off ? netMounts.get().find((m) => m.id === choice.pool) : undefined // Not mounted: browse the folders in the cloud drive directly
  const setDir = (vol: string, dir: string) => setPicked((l) => l.map((x) => (x.vol === vol ? { ...x, dir, touched: true } : x)))
  const errors = {
    srcs: f.srcs.length ? '' : t`Add at least one item`,
    dests: !picked.length ? t`Choose at least one destination` : loop ? t`The backup folder on ${loop.name} is inside what's being backed up. Choose another one` : '',
    versions: f.mode === 'mirror' ? '' : +f.versions >= 1 && +f.versions <= 365 && Number.isInteger(+f.versions) ? '' : '1 – 365',
  }
  // Show only the most important issue at a time
  const err = (tried && errors.srcs) || ((tried || loop) && errors.dests)
  const note = err
    ? { tone: 'text-red-300', text: err }
    : same.length
      ? { tone: 'text-orange-300', text: t`${same[0].name} also holds the originals. If it fails, both copies are lost.` }
      : moved
        ? { tone: 'text-sub', text: t`Changing the folder starts a new full backup. The old backup stays where it is.` }
        : { tone: 'text-sub', text: on.length > 1 ? t`Backing up to ${on.length} places, so the others survive if one fails.` : t`Back up to at least two places.` }
  const submit = async () => {
    setTried(true)
    if (saving || errors.srcs || errors.dests || errors.versions) return
    const dests = picked.map((p) => {
      const t = targets.find((x) => x.pool === p.vol)
      return { vol: p.vol, dir: t ? dirOf(t) : p.dir }
    })
    const name = f.name.trim() || autoName
    // This tries a test write first; cloud drives take a few seconds
    setSaving(true)
    const ok = await call('', old ? t`Backup task saved` : t`Backup task created`, { id: old?.id ?? '', name, srcs: f.srcs, mode: f.mode, dests, schedule: f.schedule, versions: +f.versions || 30 })
    setSaving(false)
    if (ok) onClose()
  }
  return (
    <>
      <Dialog
        open={!!job}
        onClose={onClose}
        size="lg"
        title={old ? t`Edit ${old.name}` : t`New backup task`}
        footer={
          <DialogActions onCancel={onClose} form="backup-form" loading={saving}>
            {old ? t`Save` : t`Create`}
          </DialogActions>
        }
      >
        <form
          id="backup-form"
          // On open keep focus at the top of the form, otherwise it lands on "Keep versions" below and scrolls the dialog down
          data-autofocus
          tabIndex={-1}
          className="grid scroll-mt-5 gap-5 outline-none"
          onSubmit={(e) => {
            e.preventDefault()
            void submit()
          }}
        >
          <div>
            {/* Left: where from; right: where to */}
            <div className="grid gap-x-4 gap-y-5 sm:grid-cols-2">
              <PickBox
                title={t`Contents`}
                add={t`Add items`}
                hint={t`Pools, another NAS or cloud drives. Pick as many as you like`}
                width={320}
                count={f.srcs.length}
                invalid={tried && !!errors.srcs}
                items={[
                  { label: t`Choose folder…`, icon: ICON.folder, onSelect: () => setBrowsing('') },
                  ...(shareList.length ? [{ divider: true as const, title: t`Shared folders` }] : []),
                  ...shareList.map((s) => ({
                    label: s.name,
                    icon: ICON.folder,
                    hint: covered(s.path) ? t`Added` : s.known ? bytes(s.size) : undefined,
                    disabled: !!covered(s.path),
                    onSelect: () => addSrc(s.path),
                  })),
                  ...(nets.length ? [{ divider: true as const, title: t`Cloud drives and NAS` }] : []),
                  ...nets.map((m) => ({
                    label: m.name,
                    icon: targetIcon({ pool: m.id, path: m.mount, name: m.name, free: m.free, kind: m.kind }),
                    hint: m.status === 'on' ? undefined : t`Not connected`,
                    disabled: m.status !== 'on',
                    onSelect: () => setBrowsing(m.mount),
                  })),
                  { divider: true },
                  { label: t`Add cloud drive or NAS…`, icon: ICON.plus, onSelect: () => setAdding('src') },
                ]}
              >
                {f.srcs.map((s) => (
                  <li key={s} className="flex items-center gap-2 py-0.5 pr-1.5 pl-3.5">
                    <SrcLine src={s} />
                    <IconButton size="sm" d={ICON.close} label={t`Remove ${srcName(s)}`} onClick={() => setF({ ...f, srcs: f.srcs.filter((x) => x !== s) })} />
                  </li>
                ))}
              </PickBox>
              <PickBox
                title={t`Back up to`}
                add={t`Add destination`}
                hint={t`Pools, another NAS or cloud drives. Pick as many as you like`}
                width={320}
                count={picked.length}
                invalid={(tried && !!errors.dests) || !!loop}
                items={[
                  { label: t`Choose folder…`, icon: ICON.folder, onSelect: () => setPlacing(true) },
                  ...(targets.length ? [{ divider: true as const, title: t`Storage` }] : []),
                  ...targets.map((tg) => ({
                    label: tg.name,
                    icon: targetIcon(tg),
                    hint: has(tg.pool) ? t`Added` : (tg.why ?? (tg.free || !tg.kind ? t`${disk(tg.free, tg.kind)} free` : undefined)),
                    disabled: has(tg.pool) || !!tg.why,
                    onSelect: () => toggle(tg.pool, true),
                  })),
                  { divider: true },
                  { label: t`Add cloud drive or NAS…`, icon: ICON.plus, onSelect: () => setAdding('dest') },
                ]}
              >
                {picked.map((p) => {
                  // When the storage was deleted there is no t; still list it so it can be removed
                  const tg = targets.find((x) => x.pool === p.vol)
                  const name = tg?.name ?? old?.dests.find((d) => d.vol === p.vol)?.name ?? p.vol
                  return (
                    <li key={p.vol} className="flex items-center gap-2 py-2 pr-1.5 pl-3.5">
                      <PathTree icon={targetIcon(tg)} name={name} paths={[tg?.why ?? (tg ? `/${dirOf(tg)}` : t`Storage not connected`)]} />
                      {tg && !tg.why && (
                        <button
                          type="button"
                          aria-label={t`Change backup folder on ${name}`}
                          onClick={() => setChoosing(tg.pool)}
                          className="shrink-0 text-xs text-sub transition-colors hover:text-ink"
                        >
                          {t`Change`}
                        </button>
                      )}
                      <IconButton size="sm" d={ICON.close} label={t`Remove ${name}`} onClick={() => toggle(p.vol, false)} />
                    </li>
                  )
                })}
              </PickBox>
            </div>
            {/* Always one line tall so nothing jumps when a warning appears */}
            <p className={cn('mt-2 text-xs leading-5', note.tone)} aria-live="polite">
              {note.text}
            </p>
          </div>

          <div>
            <div className="grid grid-cols-2 gap-x-4 gap-y-5 sm:grid-cols-3">
              <Field label={t`Backup type`} className="max-sm:col-span-2">
                {(id) => (
                  <Select
                    id={id}
                    value={f.mode}
                    onChange={(mode) => setF({ ...f, mode })}
                    options={(Object.keys(BACKUP_MODES) as BackupMode[]).map((m) => ({ id: m, name: BACKUP_MODES[m], hint: MODE_HINT[m] }))}
                  />
                )}
              </Field>
              <Field label={t`Schedule@backup`}>
                {(id) => (
                  <Select id={id} value={f.schedule} onChange={(schedule) => setF({ ...f, schedule })} options={SCHEDULES.map((s) => ({ id: s, name: s === MANUAL ? t`Run manually` : t(s) }))} />
                )}
              </Field>
              {/* A mirror keeps one copy, so versions cannot be changed; keep the cell so the layout does not jump when switching */}
              <Field label={t`Versions to keep`} error={tried && errors.versions}>
                {(id) => (
                  <Input
                    id={id}
                    type="number"
                    disabled={f.mode === 'mirror'}
                    value={f.mode === 'mirror' ? '1' : f.versions}
                    onChange={(e) => setF({ ...f, versions: e.target.value })}
                    suffix={t`versions`}
                    invalid={tried && !!errors.versions}
                  />
                )}
              </Field>
            </div>
            {f.mode === 'mirror' && old && old.mode !== 'mirror' && old.dests.some((d) => d.good) ? (
              <p className="mt-2 text-xs leading-5 text-orange-300">{t`Mirror keeps only the latest copy. Old versions will be removed on the next backup.`}</p>
            ) : (
              <p className="mt-2 text-xs leading-5 text-sub">{MODE_DESC[f.mode](f.versions || '1')}</p>
            )}
          </div>

          <Field label={t`Name`}>{(id) => <Input id={id} value={f.name} onChange={(e) => setF({ ...f, name: e.target.value })} placeholder={autoName} autoComplete="off" />}</Field>
        </form>
      </Dialog>
      <PathPicker
        vols={[...(all?.volumes ?? []), ...online]}
        open={browsing !== null}
        value={browsing || undefined}
        title={t`Choose a folder to back up`}
        check={(p) => {
          const c = covered(p)
          return c ? (c === p ? t`Already added` : t`Already included in ${srcName(c)}`) : ''
        }}
        onPick={addSrc}
        onClose={() => setBrowsing(null)}
      />
      <PathPicker
        open={placing}
        vols={targets.filter((t) => !t.why && !t.off)}
        title={t`Choose a backup folder`}
        check={(p) => (f.srcs.some((x) => inside(p, x)) ? t`This folder is being backed up, so the backup can't go here` : '')}
        onPick={(p) => {
          const t = targets.filter((x) => !x.why && !x.off && inside(p, x.path)).sort((a, b) => b.path.length - a.path.length)[0]
          if (t) setPicked((l) => [...l.filter((x) => x.vol !== t.pool), { vol: t.pool, dir: p.slice(t.path.length + 1), touched: true }])
        }}
        onClose={() => setPlacing(false)}
      />
      <PathPicker
        open={!!choosing && !remote}
        vols={choice ? [choice] : []}
        value={choice && destPath(choice, dirOf(choice))}
        title={choice ? t`Backup folder on ${choice.name}` : ''}
        check={(p) => (choice && nested(f.srcs, choice, p.slice(choice.path.length + 1)) ? t`This folder is being backed up, so the backup can't go here` : '')}
        onPick={(p) => choice && setDir(choice.pool, p.slice(choice.path.length + 1))}
        onClose={() => setChoosing(null)}
      />
      {remote && (
        <RemotePicker
          open={!!choosing}
          server={remote.name}
          input={() => remote}
          base={remote.path}
          create
          action={t`Select`}
          onPick={(_, dir) => setDir(remote.id, dir)}
          onClose={() => setChoosing(null)}
        />
      )}
      <AddMountDialog
        backup={lastAdding === 'dest'}
        open={!!adding}
        edit={null}
        onSaved={(mount, dir) => {
          if (adding === 'src') return setBrowsing(mount)
          const m = netMounts.get().find((x) => x.mount === mount)
          if (m) setPicked((l) => [...l, { vol: m.id, dir: dir ?? '', touched: dir !== undefined }])
        }}
        onClose={() => setAdding(null)}
      />
    </>
  )
}
