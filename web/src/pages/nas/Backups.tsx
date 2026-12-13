import { useEdit } from '../../api/access'
import { useEffect, useState } from 'react'
import { DataTable, type Column } from '../../components/DataTable'
import { ICON } from '../../components/icons'
import { Menu, Sheet } from '../../components/overlay'
import { Bar, Button, Callout, CardTitle, Dot, IconButton, Toggle } from '../../components/ui'
import {
  BACKUP_MODES,
  backups,
  call,
  jobLast,
  jobPct,
  jobState,
  MANUAL,
  reachable,
  srcLines,
  SYS,
  targetIcon,
  useBackupTargets,
  type BackupDest,
  type BackupJob,
  type BackupRun,
  type BackupTarget,
} from '../../api/backups'
import { loadMounts } from '../../api/mounts'
import { loadSharing } from '../../api/sharing'
import { usePoll } from '../../lib/hooks'
import { cn } from '../../lib/cn'
import { t } from '../../lib/i18n'
import { confirm } from '../../lib/confirm'
import { ago, bytes, DAY, disk, dur, hm, mdhm, MIN, rate, ymdhm } from '../../lib/format'
import { useStore } from '../../lib/store'
import { BackupDialog } from './BackupDialog'
import { Panel } from './Panel'
import { PathTree, SrcLine } from './PathTree'
import { RestoreDialog } from './RestoreDialog'

/** Backups: one row per job; click to see details on the right */
export function Backups() {
  const jobs = useStore(backups)
  useEffect(() => void loadSharing(), [])
  usePoll(loadMounts, 20_000)
  const targets = reachable(useBackupTargets())
  const restoreOf = (j: BackupJob) => j.restoring >= 0
  const pauseBackup = (j: BackupJob, on: boolean) => void call(`/${j.id}/pause?on=${on ? 1 : 0}`, on ? t`Paused schedule for ${j.name}` : t`Resumed schedule for ${j.name}`)
  const run = (j: BackupJob) => void call(`/${j.id}/run`)
  /** What it is doing now; the schedule when not running. Success or failure is under "Last backup" */
  const status = (j: BackupJob): Now & { tone: 'accent' | 'ok' | 'mute' } => {
    // backups send data out, restores bring it back
    const speed = (arrow: string) => (j.rate ? `${arrow} ${rate(j.rate)}` : undefined)
    if (restoreOf(j)) return { name: t`Restoring…`, tone: 'accent', pct: Math.round(j.restoring), speed: speed('↓') }
    if (jobState(j) === 'running') return { name: jobPct(j) === 0 ? t`Preparing` : jobPct(j) >= 99 ? t`Finishing…` : t`Backing up…`, tone: 'accent', pct: jobPct(j), speed: speed('↑') }
    if (j.schedule === MANUAL) return { name: t`Manual`, tone: 'mute' }
    return j.paused ? { name: t`Paused`, tone: 'mute' } : { name: t`Scheduled`, tone: 'ok' }
  }
  const [editing, setEditing] = useState<BackupJob | 'new' | null>(null)
  const edit = useEdit()
  const del = useEdit(3)
  const [restoring, setRestoring] = useState<BackupJob | null>(null)
  // Keep the last job while closing so content does not change during the exit animation; close the drawer when the job is deleted
  const [selId, setSelId] = useState('')
  const [open, setOpen] = useState(false)
  const sel = jobs.find((j) => j.id === selId)
  const nameOf = (d: BackupDest) => targets.find((x) => x.pool === d.vol)?.name ?? d.name

  const remove = async (j: BackupJob) => {
    if (await confirm({ title: t`Delete backup task "${j.name}"?`, desc: t`Backed-up data won't be deleted.`, confirmText: t`Delete`, danger: true }))
      void call(`/${j.id}`, t`${j.name} deleted`, undefined, 'DELETE')
  }
  const busy = (j: BackupJob) => jobState(j) === 'running' || restoreOf(j)
  const halt = (j: BackupJob) => void call(`/${j.id}/stop`)
  const menu = (j: BackupJob) => (
    <Menu
      label={t`More actions for ${j.name}`}
      items={[
        { label: t`Back up now`, icon: ICON.play, disabled: busy(j), onSelect: () => run(j) },
        { label: t`Restore`, icon: ICON.restore, disabled: busy(j), onSelect: () => setRestoring(j) },
        ...(j.schedule === MANUAL ? [] : [{ label: j.paused ? t`Resume schedule` : t`Pause schedule`, icon: j.paused ? ICON.clock : ICON.pause, onSelect: () => pauseBackup(j, !j.paused) }]),
        { label: t`Edit`, icon: ICON.edit, onSelect: () => setEditing(j) },
        ...(busy(j) ? [{ label: t`Stop`, icon: ICON.stop, onSelect: () => halt(j) }] : []),
        { divider: true },
        { label: t`Delete task`, icon: ICON.trash, danger: true, onSelect: () => remove(j) },
      ]}
    />
  )

  const columns: Column<BackupJob>[] = [
    { key: 'name', header: t`Task`, width: 'minmax(0,1fr)', cell: (j) => <PathTree icon={j.srcs.every((s) => s === SYS) ? ICON.gear : ICON.folder} name={j.name} paths={srcLines(j.srcs)} /> },
    {
      key: 'dests',
      header: t`Back up to`,
      width: 'minmax(0,1.3fr)',
      show: 'sm',
      cell: (j) => (
        <div className="w-full min-w-0 space-y-2">
          {j.dests.map((d) => {
            const tg = targets.find((x) => x.pool === d.vol)
            return <PathTree key={d.vol} icon={targetIcon(tg)} name={nameOf(d)} paths={[tg ? `/${d.dir}` : t`Storage not connected`]} />
          })}
        </div>
      ),
    },
    {
      key: 'status',
      header: t`Status`,
      width: '136px',
      show: 'sm',
      cell: (j) => {
        const { name, tone, pct, speed } = status(j)
        return (
          <div className="w-full text-[13px] whitespace-nowrap text-sub">
            <span className="flex items-center gap-2">
              <Dot tone={tone} />
              {name}
              {pct != null && <span className="ml-auto text-xs tabular-nums">{pct}%</span>}
            </span>
            {/* Progress is on the second line; every row is already two lines tall, so nothing jumps when it appears or goes */}
            {pct != null && (
              <span className="flex h-5 items-center gap-2">
                <Bar pct={pct} tone="bg-accent" className="flex-1" thin />
                {speed && <span className="text-xs text-mute tabular-nums">{speed}</span>}
              </span>
            )}
          </div>
        )
      },
    },
    { key: 'mode', header: t`Type`, width: '84px', show: 'lg', cell: (j) => <span className="text-[13px] text-sub">{BACKUP_MODES[j.mode]}</span> },
    {
      key: 'plan',
      header: t`Schedule@backup`,
      width: '112px',
      show: 'lg',
      cell: (j) => (
        <span className={cn('text-[13px] whitespace-nowrap tabular-nums', j.paused || j.schedule === MANUAL ? 'text-mute' : 'text-sub')}>{j.schedule === MANUAL ? '—' : t(j.schedule)}</span>
      ),
    },
    {
      key: 'last',
      header: t`Last backup`,
      width: '128px',
      align: 'right',
      cell: (j) => {
        const bad = j.dests.filter((d) => d.state === 'fail')
        const { name, pct, speed } = status(j)
        return (
          <div className="w-full min-w-0 text-right text-[13px]">
            {bad.length ? (
              <span className="block truncate text-red-300">{bad.length > 1 ? t`${bad.length} failed@count` : t`${nameOf(bad[0])} failed`}</span>
            ) : (
              <span className="block whitespace-nowrap text-sub tabular-nums">{jobLast(j) ? ago(jobLast(j)) : t`Never backed up`}</span>
            )}
            {/* Phones have no status column, so it goes on the second line */}
            <span className="flex h-5 items-center justify-end gap-2 text-xs whitespace-nowrap text-mute sm:hidden">
              {!speed && name}
              {pct != null && (
                <>
                  <Bar pct={pct} tone="bg-accent" className="w-12 shrink-0" thin />
                  <span className="tabular-nums">{speed ?? `${pct}%`}</span>
                </>
              )}
            </span>
          </div>
        )
      },
    },
    { key: 'menu', header: '', width: '32px', align: 'right', cell: (j) => <span className="-my-1.5 flex">{menu(j)}</span> },
  ]

  return (
    <>
      <section className="card">
        <CardTitle title={t`Backup`} meta={jobs.length}>
          {edit && (
            <Button size="sm" icon={ICON.plus} onClick={() => setEditing('new')}>
              {t`New task`}
            </Button>
          )}
        </CardTitle>
        <DataTable
          columns={columns}
          rows={jobs}
          rowKey={(j) => j.id}
          dense
          gap="gap-x-4 lg:gap-x-6"
          rowClassName={() => 'items-start! py-3.5! leading-5'}
          selected={(j) => open && j.id === selId}
          onRowClick={(j) => (setSelId(j.id), setOpen(true))}
          empty={<p className="text-center text-sm text-sub">{t`No backup tasks yet`}</p>}
        />
      </section>

      {sel && (
        <Sheet
          open={open}
          onClose={() => setOpen(false)}
          width={440}
          title={sel.name}
          meta={
            <span className="flex items-center gap-2">
              <Dot tone={status(sel).tone} />
              {status(sel).name}
              {sel.next > 0 && !busy(sel) && <span className="text-mute tabular-nums">{t`Next ${sel.next - Date.now() < DAY ? hm(sel.next) : mdhm(sel.next)}`}</span>}
            </span>
          }
          actions={
            busy(sel) ? edit && <IconButton d={ICON.stop} label={t`Stop`} onClick={() => halt(sel)} /> : del && <IconButton d={ICON.trash} label={t`Delete task`} onClick={() => void remove(sel)} />
          }
        >
          <div className="divide-y divide-edge">
            <Failed job={sel} />
            {edit && (
              <div className="grid grid-cols-2 gap-2 px-6 py-5">
                <Button variant="primary" loading={jobState(sel) === 'running'} disabled={restoreOf(sel)} onClick={() => run(sel)}>
                  {jobState(sel) === 'running' ? t`Backing up…` : t`Back up now`}
                </Button>
                <Button loading={restoreOf(sel)} disabled={jobState(sel) === 'running'} onClick={() => setRestoring(sel)}>
                  {restoreOf(sel) ? t`Restoring…` : t`Restore`}
                </Button>
              </div>
            )}
            <Figures job={sel} now={status(sel)} />
            <Panel title={t`Contents`}>
              <ul className="space-y-2.5">
                {sel.srcs.map((s) => (
                  <li key={s}>
                    <SrcLine src={s} />
                  </li>
                ))}
              </ul>
            </Panel>
            <Panel title={t`Back up to`}>
              <ul className="space-y-4">
                {sel.dests.map((d) => (
                  <DestRow key={d.vol} job={sel} dest={d} target={targets.find((t) => t.pool === d.vol)} />
                ))}
              </ul>
            </Panel>
            <Panel
              title={t`Settings`}
              aside={
                edit && (
                  <button type="button" onClick={() => setEditing(sel)} className="text-xs text-sub transition-colors hover:text-ink">
                    {t`Edit`}
                  </button>
                )
              }
            >
              <dl className="space-y-2 text-[13px] leading-[22px]">
                <div className="flex justify-between gap-3">
                  <dt className="text-sub">{t`Automatic backup`}</dt>
                  <dd className="flex items-center gap-3 tabular-nums">
                    {sel.schedule === MANUAL ? (
                      t`Off, manual only`
                    ) : (
                      <>
                        <span className={cn(sel.paused && 'text-mute')}>{t(sel.schedule)}</span>
                        <Toggle on={!sel.paused} label={t`Automatic backup`} onChange={(v) => pauseBackup(sel, !v)} />
                      </>
                    )}
                  </dd>
                </div>
                {[[t`Type`, BACKUP_MODES[sel.mode]], ...(sel.created ? [[t`Created`, ymdhm(sel.created)]] : [])].map(([k, v]) => (
                  <div key={k} className="flex justify-between gap-3">
                    <dt className="text-sub">{k}</dt>
                    <dd>{v}</dd>
                  </div>
                ))}
              </dl>
            </Panel>
            {!!sel.runs?.length && <Runs key={sel.id} runs={sel.runs} many={sel.dests.length > 1} />}
          </div>
        </Sheet>
      )}
      <BackupDialog job={editing} onClose={() => setEditing(null)} />
      <RestoreDialog job={restoring} onClose={() => setRestoring(null)} />
    </>
  )
}

// The server sends the note in English; match its start, in English or translated
const unreadable = (note: string) => note.startsWith("Couldn't read ") || note.startsWith(t("Couldn't read {0}", ''))

/** Failures are shown once at the top: reason, what to do, and retry; the locations below do not repeat them */
function Failed({ job: j }: { job: BackupJob }) {
  const edit = useEdit()
  const fails = j.dests.filter((d) => d.state === 'fail')
  if (!fails.length) return null
  const many = j.dests.length > 1
  const busy = j.restoring >= 0 || jobState(j) === 'running'
  return (
    <div className="grid gap-2 px-6 py-5">
      {fails.map((d) => (
        <Callout
          key={d.vol}
          tone="bad"
          title={many ? t`Backup to ${d.name} failed` : t`Last backup failed`}
          // With only one location, "Back up now" below is the retry, so no extra button
          action={
            many &&
            edit && (
              <Button size="sm" disabled={busy} onClick={() => void call(`/${j.id}/run?vol=${d.vol}`)}>
                {t`Try again`}
              </Button>
            )
          }
        >
          {noteText(d.note)}
          {unreadable(d.note) && t`. The folder may have been deleted or renamed, or its pool isn't mounted. Edit the backup to choose it again.`}
        </Callout>
      ))}
    </div>
  )
}

/** The three key numbers: how long ago, how big, how many versions. During backup or restore the first becomes progress */
type Now = { name: string; pct?: number; speed?: string }

function Figures({ job: j, now }: { job: BackupJob; now: Now }) {
  const d = j.dests.reduce((a, b) => (b.good > a.good ? b : a))
  const items = [
    now.pct == null ? [d.good ? ago(d.good) : '—', t`Last backup`] : [`${now.pct}%`, [now.name, now.speed].filter(Boolean).join(' · ')],
    [d.good && d.size != null ? bytes(d.size) : '—', t`Size`],
    [String(d.vers.length), j.mode === 'mirror' ? t`Versions` : t`Versions (max ${j.versions})`],
  ]
  return (
    <section className="relative px-6 py-5">
      <dl className="grid grid-cols-[1.3fr_1fr_1fr] gap-x-4">
        {items.map(([v, k], i) => (
          <div key={i} className="flex min-w-0 flex-col-reverse gap-1">
            <dt className="truncate text-xs text-sub">{k}</dt>
            <dd className="truncate text-xl leading-7 font-medium tracking-tight tabular-nums">{v}</dd>
          </div>
        ))}
      </dl>
      {now.pct != null && (
        <span className="absolute inset-x-0 -bottom-px flex">
          <Bar pct={now.pct} tone="bg-accent" className="flex-1" thin />
        </span>
      )}
    </section>
  )
}

const took = (ms: number) => (ms < MIN ? t`${Math.max(1, Math.round(ms / 1000))} seconds` : dur(ms))

/** Merge consecutive runs with no new content into one row; notes come from the server in English */
const QUIET = 'No new content'
const parts = (note: string) => note.split(', ')
const UNREAD = /^(\d+) unreadable$/
const NOREAD = "Couldn't read "
const KINDS: Record<string, string> = { Incremental: t`Incremental`, Full: t`Full@backup`, Mirror: t`Mirror` }
/** Translate the server note: "No new content", "Incremental 1.2 GB", "3 unreadable", "Couldn't read x" */
function noteText(s: string) {
  if (s === QUIET) return t`Nothing new`
  const n = UNREAD.exec(s)
  if (n) return t`${+n[1]} items couldn't be read (no permission)`
  if (s.startsWith(NOREAD)) return t`Can't read ${s.slice(NOREAD.length)}`
  const [kind, ...rest] = s.split(' ')
  // "Mirror" has its own key here; elsewhere the same word can mean a container image
  return rest.length && KINDS[kind] ? [KINDS[kind], ...rest].join(' ') : t(s)
}
const quiet = (r: BackupRun) => r.state === 'ok' && r.note === QUIET
function merge(runs: BackupRun[]) {
  const out: { run: BackupRun; times: number }[] = []
  for (const run of runs) {
    const last = out.at(-1)
    if (last && quiet(run) && quiet(last.run) && run.name === last.run.name) last.times++
    else out.push({ run, times: 1 })
  }
  return out
}

/** Run history: the latest five rows first, runs with no new content dimmed. Failure reasons and skipped content go on the second line */
function Runs({ runs, many }: { runs: BackupRun[]; many: boolean }) {
  const [all, setAll] = useState(false)
  const list = merge(runs)
  return (
    <Panel
      title={t`History@runs`}
      aside={
        list.length > 5 && (
          <button type="button" onClick={() => setAll(!all)} className="text-xs text-sub transition-colors hover:text-ink">
            {all ? t`Show less` : t`More`}
          </button>
        )
      }
    >
      <ul className="space-y-2 text-[13px] leading-5">
        {list.slice(0, all ? undefined : 5).map(({ run: r, times }) => {
          const [head, ...rest] = r.state === 'ok' ? parts(r.note) : r.state === 'stop' ? [t`Stopped`] : [t`Failed`, r.note]
          return (
            <li key={`${r.time}${r.name}`}>
              <div className="grid grid-cols-[minmax(0,1fr)_auto_5.5rem] items-baseline tabular-nums">
                <span className={cn('truncate', r.state === 'fail' ? 'text-red-300' : quiet(r) || r.state === 'stop' ? 'text-mute' : 'text-ink')}>
                  {noteText(head)}
                  {times > 1 && t` ×${times}`}
                  {many && <span className="ml-2 text-mute">{r.name}</span>}
                </span>
                <span className="text-xs text-mute">{times > 1 ? '' : took(r.took)}</span>
                <span className="text-right text-xs whitespace-nowrap text-sub">{ago(r.time)}</span>
              </div>
              {rest.length > 0 && <p className="text-xs leading-5 break-words text-mute">{rest.map(noteText).join(t`, @clause`)}</p>}
            </li>
          )
        })}
      </ul>
    </Panel>
  )
}
/** One backup location: name and path on the left, result on the right. With only one location, progress and result are in the numbers above and not repeated here. Failure reason and retry are at the top */
function DestRow({ job: j, dest: d, target: tg }: { job: BackupJob; dest: BackupDest; target?: BackupTarget }) {
  const pct = Math.round(d.pct)
  const many = j.dests.length > 1
  const low = !!tg && tg.free < Math.max(2e9, d.size ?? 0) // Another full backup would not fit
  return (
    <li className="flex items-start gap-3 text-[13px] leading-5">
      <div className="min-w-0 flex-1">
        <PathTree
          icon={targetIcon(tg)}
          name={tg?.name ?? d.name}
          aside={
            tg &&
            !tg.vague && (
              <span className={cn('shrink-0 text-xs tabular-nums', low ? 'text-orange-300' : 'text-mute')}>
                {t`${disk(tg.free, tg.kind)} free`}
                {low && t`, low on space`}
              </span>
            )
          }
          paths={[tg ? `/${d.dir}` : t`Storage not connected`]}
        />
      </div>
      <span className="shrink-0 text-right">
        {!many && (d.state === 'running' || d.state === 'ok') ? null : d.state === 'running' ? (
          <>
            <span className="block text-sub tabular-nums">{pct === 0 ? t`Preparing` : pct >= 99 ? t`Finishing…` : t`Backing up ${pct}%`}</span>
            <span className="ml-auto flex h-5 w-24 items-center">
              <Bar pct={pct} tone="bg-accent" className="flex-1" thin />
            </span>
          </>
        ) : d.state === 'fail' ? (
          many && <span className="text-red-300">{t`Failed`}</span>
        ) : d.state === 'new' ? (
          <span className="text-sub">{t`Never backed up`}</span>
        ) : (
          <>
            <span className="block text-sub tabular-nums">{ago(d.good)}</span>
            <span className="block text-xs leading-5 text-mute tabular-nums">{[d.size ? bytes(d.size) : '', j.mode === 'mirror' ? '' : t`${d.vers.length} versions`].filter(Boolean).join(' · ')}</span>
          </>
        )}
      </span>
    </li>
  )
}
