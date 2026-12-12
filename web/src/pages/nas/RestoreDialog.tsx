import { useEffect, useState } from 'react'
import { PathPicker } from '../../components/PathPicker'
import { Field, Segmented, Select } from '../../components/form'
import { Dialog } from '../../components/overlay'
import { Button, Callout } from '../../components/ui'
import { place } from '../../api/place'
import { call, destPath, reachable, srcName, SYS, useBackupTargets, type BackupJob } from '../../api/backups'
import { sharing, volumeOf } from '../../api/sharing'
import { useStore } from '../../lib/store'
import { confirm } from '../../lib/confirm'
import { mdhm } from '../../lib/format'
import { useLast } from '../../lib/hooks'
import { t } from '../../lib/i18n'

/** Restore: choose where from and which version, then where to put it. By default it goes into a separate "Restore" folder, leaving existing files untouched */
export function RestoreDialog({ job, onClose }: { job: BackupJob | null; onClose: () => void }) {
  const targets = useStore(sharing)?.volumes ?? []
  const places = reachable(useBackupTargets())
  const j = useLast(job)
  const [from, setFrom] = useState('')
  const [what, setWhat] = useState('all')
  const [version, setVersion] = useState('0')
  const [target, setTarget] = useState<'origin' | 'new'>('new')
  const [dir, setDir] = useState('') // Empty means use the default "Restore" folder
  const [browsing, setBrowsing] = useState(false)
  useEffect(() => {
    if (job) (setFrom(''), setWhat('all'), setVersion('0'), setTarget('new'), setDir(''))
  }, [job])
  if (!j) return null
  // Restore only from locations that have backed up successfully and are reachable now
  const ready = j.dests.flatMap((d) => {
    const t = places.find((x) => x.pool === d.vol)
    return d.good && d.vers.length && t ? [{ id: d.vol, name: t.name, vers: d.vers, path: t.kind ? '' : destPath(t, d.dir) }] : []
  })
  const src = ready.find((x) => x.id === from) ?? ready[0]
  const items = what === 'all' ? j.srcs : [what]
  // The root of the system drive is not writable, so when the content is on the system drive, put it next to the backup
  const home = items.map((s) => volumeOf(s, targets)).find((t) => t && t.pool !== 'system')?.path ?? (src?.path || (targets[0]?.path ?? ''))
  const dest = target === 'origin' ? t`Original location` : dir || t`${home}/Restored`
  const sys = target === 'origin' && items.includes(SYS)
  const warn = sys ? t`System settings can only be restored to a separate folder.` : t`Files with the same name will be overwritten by this version.`
  const submit = async () => {
    const v = mdhm(src.vers[+version])
    if (
      target === 'origin' &&
      !(await confirm({
        title: t`Restore to the original location?`,
        desc: t`Restore ${items.map(srcName).join(t`, `)} with the version from ${v}. ${warn}`,
        confirmText: t`Overwrite and restore`,
        danger: true,
      }))
    )
      return
    if (await call(`/${j.id}/restore`, t`Restore started`, { vol: src.id, ver: src.vers[+version], what: items, dir: target === 'origin' ? '' : dest })) onClose()
  }
  return (
    <>
      <Dialog
        open={!!job}
        onClose={onClose}
        title={t`Restore ${j.name}`}
        footer={
          <>
            <Button onClick={onClose}>{src ? t`Cancel` : t`Close`}</Button>
            {src && (
              <Button variant={target === 'origin' ? 'danger' : 'primary'} disabled={sys} onClick={submit}>
                {t`Restore`}
              </Button>
            )}
          </>
        }
      >
        {!src ? (
          <Callout tone="warn" title={t`No backups to restore`}>
            {j.dests.some((d) => d.good) ? t`The storage holding the backups isn't connected. Connect it first.` : t`This task hasn't completed a backup yet.`}
          </Callout>
        ) : (
          <div className="grid gap-x-4 gap-y-5 sm:grid-cols-2">
            {j.srcs.length > 1 && (
              <Field label={t`What to restore`} className="sm:col-span-2">
                {(id) => (
                  <Select
                    id={id}
                    value={what}
                    onChange={setWhat}
                    options={[{ id: 'all', name: t`All`, hint: t`${j.srcs.length} items` }, ...j.srcs.map((s) => ({ id: s, name: srcName(s), hint: s === SYS ? undefined : place(s) }))]}
                  />
                )}
              </Field>
            )}
            <Field label={t`Restore from`} className="min-w-0">
              {(id) => <Select id={id} value={src.id} onChange={(v) => (setFrom(v), setVersion('0'))} options={ready.map((x) => ({ id: x.id, name: x.name }))} />}
            </Field>
            <Field label={t`Version`} className="min-w-0">
              {(id) => <Select id={id} value={version} onChange={setVersion} options={src.vers.map((v, i) => ({ id: String(i), name: mdhm(v), hint: i === 0 ? t`Latest` : undefined }))} />}
            </Field>
            <div className="sm:col-span-2">
              <div className="mb-1.5 text-[13px] font-medium">{t`Restore to`}</div>
              <Segmented
                label={t`Restore to`}
                value={target}
                onChange={setTarget}
                options={[
                  { id: 'new', name: t`Separate folder` },
                  { id: 'origin', name: t`Original location` },
                ]}
              />
              {/* Both cases are one row, so the height does not change when switching */}
              <div className="mt-2.5 flex h-5 items-center gap-2.5 text-xs">
                {target === 'new' ? (
                  <>
                    <span className="min-w-0 truncate text-sub" title={place(dest)}>
                      {place(dest)}
                    </span>
                    <button type="button" aria-label={t`Change restore folder`} onClick={() => setBrowsing(true)} className="shrink-0 text-ink transition-colors hover:underline">
                      {t`Change`}
                    </button>
                  </>
                ) : (
                  <span className="text-orange-300">{warn}</span>
                )}
              </div>
            </div>
          </div>
        )}
      </Dialog>
      <PathPicker vols={targets} open={browsing} value={dest} title={t`Choose a restore folder`} onPick={setDir} onClose={() => setBrowsing(false)} />
    </>
  )
}
