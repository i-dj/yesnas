import { useEffect, useState } from 'react'
import { remoteInside, type MountInput } from '../../api/mounts'
import type { Inside } from '../../api/sharing'
import { Icon } from '../../components/Icon'
import { ICON } from '../../components/icons'
import { FileRows } from '../../components/PathPicker'
import { Dialog } from '../../components/overlay'
import { Button, Spinner } from '../../components/ui'
import { cn } from '../../lib/cn'
import { prompt } from '../../lib/confirm'
import { t } from '../../lib/i18n'

/** Choose a folder on the server: first list shares (or buckets), then you can go into subfolders. first is the first level already read; base is the starting point and you cannot go outside it.
 * rel in onPick is counted from the starting point; with create you can make new folders, which are really created only at backup, and made is the newly created part */
export function RemotePicker({
  open,
  server,
  input,
  first,
  base,
  create,
  action,
  onClose,
  onPick,
}: {
  open: boolean
  server: string
  input: () => MountInput
  first?: Inside
  base?: string
  create?: boolean
  action: string
  onClose: () => void
  onPick: (path: string, rel: string, made: string) => void
}) {
  const { kind } = input()
  // Record level by level: an NFS export path itself has several levels and cannot be split on /
  const [at, setAt] = useState<string[]>([])
  const [here, setHere] = useState<Inside | null>(null)
  const [error, setError] = useState('')
  const [again, setAgain] = useState(0)
  const [fresh, setFresh] = useState<string[]>([]) // Newly created, not yet on the server
  const [all, setAll] = useState(false) // also list hidden files and folders
  const top = base || (kind === 'nfs' || kind === 'sftp' ? '/' : '')
  const join = (list: string[]) => (list.length ? (top && !top.endsWith('/') ? `${top}/` : top) + list.join('/') : top)
  const path = join(at)
  const old = at.findIndex((_, i) => fresh.includes(join(at.slice(0, i + 1)))) // From which level on the folders are new

  useEffect(() => {
    if (!open) return
    setAt([])
    setFresh([])
    setAgain(0)
    setAll(false)
  }, [open])
  useEffect(() => {
    if (!open) return
    let live = true
    setError('')
    if (!at.length && !again && first) return setHere(first)
    if (old >= 0) return setHere({ dirs: [], files: [], more: 0 })
    setHere(null)
    remoteInside({ ...input(), path }).then(
      (r) => live && setHere(r),
      (e: Error) => live && setError(e.message),
    )
    return () => {
      live = false
    }
  }, [open, path, again])

  const need = !base && at.length === 0 && (kind === 'smb' || kind === 's3' || kind === 'nfs')
  const prefix = path && !path.endsWith('/') ? `${path}/` : path
  const added = fresh.filter((p) => p.startsWith(prefix) && !p.slice(prefix.length).includes('/')).map((p) => p.slice(prefix.length))
  const veiled = (n: string) => !!here?.hidden?.includes(n)
  const dirs = [...added, ...(here?.dirs ?? []).filter((d) => !added.includes(d) && (all || !veiled(d)))]
  const files = here ? here.files.filter((f) => all || !veiled(f)) : []
  const add = async () => {
    const name = (
      await prompt({
        title: t`New folder`,
        label: t`Name`,
        confirmText: t`New`,
        validate: (v) => (!v.trim() || /^\.+$/.test(v.trim()) ? t`Enter a name` : /[\\/:*?"<>|]/.test(v) ? t`Can't contain ${'\\'} / : * ? " < > |` : ''),
      })
    )?.trim()
    if (!name) return
    if (!dirs.includes(name)) setFresh((l) => [...l, join([...at, name])])
    setAt([...at, name])
  }
  return (
    <Dialog
      open={open}
      onClose={onClose}
      title={kind === 's3' ? t`Choose a bucket` : kind === 'smb' ? t`Choose shared folder` : t`Choose folder`}
      footer={
        <>
          <span className="mr-auto min-w-0 truncate font-mono text-xs text-sub" title={path}>
            {at.length > 0 && path}
          </span>
          <Button onClick={onClose}>{t`Cancel`}</Button>
          <Button variant="primary" disabled={need || !here} onClick={() => (onPick(path, at.join('/'), old < 0 ? '' : at.slice(old).join('/')), onClose())}>
            {action}
          </Button>
        </>
      }
    >
      <div className="-mx-6 -mb-6 flex h-[min(360px,50vh)] flex-col border-t border-edge">
        <div className="flex h-11 shrink-0 items-center gap-3 border-b border-edge px-4 text-[13px] whitespace-nowrap">
          <div className="flex min-w-0 flex-1 items-center gap-1 overflow-x-auto [scrollbar-width:none]">
            {[server, ...at].map((s, i) => (
              <span key={i} className="flex items-center gap-1">
                {i > 0 && <Icon d={ICON.chevronRight} size={12} stroke={2} className="text-mute" />}
                <button
                  type="button"
                  onClick={() => setAt(at.slice(0, i))}
                  className={cn('rounded px-1.5 py-1 transition-colors hover:bg-tint/[0.06]', i === at.length ? 'font-medium text-ink' : 'text-sub hover:text-ink')}
                >
                  {s}
                </button>
              </span>
            ))}
          </div>
          {!!here?.hidden?.length && (
            <button
              type="button"
              title={t`Show hidden files`}
              aria-label={t`Show hidden files`}
              aria-pressed={all}
              onClick={() => setAll(!all)}
              className={cn('flex size-7 shrink-0 items-center justify-center rounded-md transition-colors', all ? 'bg-track text-ink' : 'text-sub hover:text-ink')}
            >
              <Icon d={ICON.eye} size={14} stroke={1.8} />
            </button>
          )}
          {create && !need && here && (
            <button type="button" onClick={() => void add()} className="flex shrink-0 items-center gap-1.5 text-sub transition-colors hover:text-ink">
              <Icon d={ICON.plus} size={13} stroke={1.8} />
              {t`New folder`}
            </button>
          )}
        </div>
        {here && dirs.length + files.length > 0 ? (
          <ul className="min-h-0 flex-1 overflow-y-auto p-2" aria-label={t`Folder`}>
            {dirs.map((d) => (
              <li key={d}>
                <button
                  type="button"
                  onClick={() => setAt([...at, d])}
                  className="group flex h-9 w-full items-center gap-2.5 rounded-md px-2.5 text-left text-[13px] transition-colors hover:bg-tint/[0.05]"
                >
                  <Icon d={ICON.folder} size={15} stroke={1.7} className={cn('shrink-0', veiled(d) ? 'text-mute' : 'text-accent/80')} />
                  <span className={cn('flex-1 truncate', veiled(d) && 'text-sub')}>{d}</span>
                  <Icon d={ICON.chevronRight} size={13} stroke={2} className="text-mute opacity-0 transition-opacity group-hover:opacity-100" />
                </button>
              </li>
            ))}
            <FileRows {...here} files={files} />
          </ul>
        ) : (
          <div className="flex flex-1 flex-col items-center justify-center gap-3 px-6 text-center text-[13px] text-sub">
            {error ? (
              <>
                <span className="text-red-300">{error}</span>
                <Button size="sm" onClick={() => setAgain(again + 1)}>
                  {t`Try again`}
                </Button>
              </>
            ) : here ? (
              need ? (
                t`No accessible shares. Check the account`
              ) : (
                t`This folder is empty. You can choose it as is`
              )
            ) : (
              <Spinner />
            )}
          </div>
        )}
      </div>
    </Dialog>
  )
}
