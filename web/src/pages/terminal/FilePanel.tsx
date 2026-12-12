import { useRef, useState } from 'react'
import { Icon } from '../../components/Icon'
import { ICON } from '../../components/icons'
import { Menu } from '../../components/overlay'
import { Strip } from '../../components/Strip'
import { cn } from '../../lib/cn'
import { confirm } from '../../lib/confirm'
import { ago, bytes } from '../../lib/format'
import { act, KIND_ICON, kindOf, type Entry, type Listing, type Place } from '../../api/files'
import { locale, t } from '../../lib/i18n'
import { toast } from '../../lib/toast'

export const quote = (s: string) => (/^[\w@%+=:,./\u4e00-\u9fff-]+$/.test(s) && !s.startsWith('-') ? s : `'${s.replace(/'/g, "'\\''")}'`)
/** Names starting with - are treated as command options */
const cd = (name: string) => `cd ${quote(name.startsWith('-') ? `./${name}` : name)}`
const fileIcon = (name: string) => KIND_ICON[kindOf({ name })]
const badName = (n: string) => (!n ? t`Name can't be empty` : n.includes('/') || n === '.' || n === '..' ? t`Name can't contain /` : '')

/** Inline rename input: shared by new folder and rename; by default only the part of the file name before the extension is selected */
function NameEditor({
  initial,
  icon,
  iconCls,
  label,
  validate,
  onDone,
}: {
  initial: string
  icon: string
  iconCls: string
  label: string
  validate: (n: string) => string
  onDone: (n: string | null) => void
}) {
  const [v, setV] = useState(initial)
  const [err, setErr] = useState('')
  const done = useRef(false)
  const finish = (n: string | null) => {
    if (done.current) return
    if (n !== null) {
      n = n.trim()
      if (!n || n === initial) n = null
      else {
        const e = validate(n)
        if (e) return setErr(e)
      }
    }
    done.current = true
    onDone(n)
  }
  return (
    <div className="pb-1">
      <div className="flex h-8 items-center gap-2.5 rounded-md bg-tint/[0.04] pr-1 pl-2">
        <Icon d={icon} size={15} stroke={1.6} className={cn('shrink-0', iconCls)} />
        <input
          autoFocus
          value={v}
          aria-label={label}
          onFocus={(e) => {
            const dot = initial.lastIndexOf('.')
            e.target.setSelectionRange(0, dot > 0 && !iconCls.includes('accent') ? dot : initial.length)
          }}
          onChange={(e) => (setV(e.target.value), setErr(''))}
          onKeyDown={(e) => {
            if (e.key === 'Enter') finish(v)
            else if (e.key === 'Escape') finish(null)
          }}
          onBlur={() => finish(err ? null : v)}
          className={cn('h-6 min-w-0 flex-1 rounded border bg-term px-1.5 text-[13px] outline-none', err ? 'border-tint/30' : 'border-accent/70')}
        />
      </div>
      {err && <p className="mt-1 pl-8 text-[11px] text-red-300">{err}</p>}
    </div>
  )
}

/** File sidebar: shows the directory of the current tab; click a folder to run cd in the terminal, files can insert the path or be downloaded */
type Props = {
  /** Current directory, home written as ~ */
  cwd: string
  dir: Listing | null
  gone: boolean
  places: Place[]
  reload: () => void
  onRun: (cmd: string) => void
  onInsert: (text: string) => void
  onDownload: (f: Entry) => void
  onUpload: () => void
}

export function FilePanel({ cwd, dir: here, gone, places, reload, onRun, onInsert, onDownload, onUpload }: Props) {
  const [sel, setSel] = useState<string | null>(null)
  const [naming, setNaming] = useState<string | null>(null)
  const [renaming, setRenaming] = useState<string | null>(null)
  const sorted = [...(here?.entries ?? [])].sort((a, b) => a.name.localeCompare(b.name, locale, { numeric: true }))
  const subs = sorted.filter((e) => e.dir).map((e) => e.name)
  const list = sorted.filter((e) => !e.dir)
  const canWrite = !!here?.write
  const taken = (n: string) => sorted.some((e) => e.name === n)
  const at = (name: string) => `${here?.path === '/' ? '' : here?.path}/${name}`

  const startNew = () => {
    let n = t`New folder`
    for (let i = 2; taken(n); i++) n = t`New folder ${i}`
    setRenaming(null)
    setNaming(n)
  }
  const check = (n: string) => badName(n) || (taken(n) ? t`A file or folder with this name already exists` : '')
  const editor = (name: string, dir: boolean) => (
    <NameEditor
      key={`rename-${name}`}
      initial={name}
      label={t`Rename ${name}`}
      icon={dir ? ICON.folder : fileIcon(name)}
      iconCls={dir ? 'text-accent' : 'text-sub'}
      validate={check}
      onDone={(n) => {
        setRenaming(null)
        if (n) {
          void act('rename', { path: at(name), name: n }).then(reload)
          if (sel === name) setSel(n)
        }
      }}
    />
  )
  const rowMenu = (name: string, dir: boolean, f?: Entry) => (
    <Menu
      label={t`More actions for ${name}`}
      width={180}
      items={[
        ...(dir
          ? [{ label: t`Open`, icon: ICON.folder, onSelect: () => onRun(cd(name)) }]
          : [
              { label: t`Insert path into command line`, icon: ICON.terminal, onSelect: () => onInsert(quote(name)) },
              { label: t`Download to this computer`, icon: ICON.download, onSelect: () => onDownload(f!) },
            ]),
        { label: t`Rename`, icon: ICON.edit, hint: 'F2', disabled: !canWrite, onSelect: () => (setNaming(null), setRenaming(name)) },
        { divider: true },
        { label: t`Delete`, icon: ICON.trash, danger: true, disabled: !canWrite, onSelect: () => del(name, dir) },
      ]}
      trigger={(p) => (
        <button type="button" {...p} className={cn(iconBtn, p['aria-expanded'] && 'flex bg-tint/[0.08] text-ink')}>
          <Icon d={ICON.more} size={14} stroke={2.2} />
        </button>
      )}
    />
  )
  const onKey = (e: React.KeyboardEvent, name: string) => {
    if (e.key === 'F2' && canWrite) (e.preventDefault(), setNaming(null), setRenaming(name))
    else if ((e.key === 'Delete' || (e.key === 'Backspace' && e.metaKey)) && canWrite) (e.preventDefault(), del(name, subs.includes(name)))
  }
  const del = async (name: string, dir: boolean) => {
    if (
      !(await confirm({
        title: t`Delete "${name}"?`,
        desc: dir
          ? t`The folder and everything in it will move to Trash. You can restore it from Files within 30 days.`
          : t`The file will move to Trash. You can restore it from Files within 30 days.`,
        confirmText: t`Delete`,
        danger: true,
      }))
    )
      return
    if (await act('trash', { paths: [at(name)] })) toast(t`Moved to Trash`, { desc: name })
    reload()
  }
  const iconBtn = 'flex size-6 items-center justify-center rounded text-sub hover:bg-tint/[0.08] hover:text-ink'
  const total = list.reduce((a, f) => a + f.size, 0)
  // Breadcrumbs: ~/scripts → [~, scripts]; /pool1/Photos → [/, pool1, Photos]
  const crumbs = (cwd.startsWith('~') ? ['~', ...cwd.slice(2).split('/')] : ['/', ...cwd.slice(1).split('/')]).filter(Boolean)
  const crumbPath = (i: number) => (crumbs[0] === '~' ? ['~', ...crumbs.slice(1, i + 1)].join('/') : `/${crumbs.slice(1, i + 1).join('/')}`)
  const row = 'group flex h-8 w-full items-center gap-2.5 rounded-md px-2 text-left text-[13px] transition-colors'

  return (
    <div className="flex min-h-0 flex-1 flex-col">
      <div className="flex h-10 shrink-0 items-center gap-1 border-b border-edge pr-1.5 pl-2">
        <button
          type="button"
          title={t`Parent folder`}
          aria-label={t`Parent folder`}
          disabled={cwd === '/'}
          onClick={() => onRun('cd ..')}
          className="flex size-7 shrink-0 items-center justify-center rounded-md text-sub transition-colors hover:bg-tint/[0.06] hover:text-ink disabled:opacity-30"
        >
          <Icon d={ICON.arrowLeft} size={14} stroke={2} />
        </button>
        <nav aria-label={t`Current path`} className="flex min-w-0 flex-1 items-center overflow-hidden font-mono text-xs">
          {crumbs.map((c, i) => {
            const last = i === crumbs.length - 1
            return (
              <span key={i} className={cn('flex items-center', last ? 'min-w-0' : 'shrink-0')}>
                {i > 0 && crumbs[i - 1] !== '/' && <span className="px-0.5 text-mute">/</span>}
                <button
                  type="button"
                  onClick={() => !last && onRun(`cd ${crumbPath(i).startsWith('~') ? `~${quote(crumbPath(i).slice(1) || '/')}` : quote(crumbPath(i))}`)}
                  className={cn('truncate rounded px-1 py-0.5', last ? 'text-ink' : 'text-sub hover:bg-tint/[0.06] hover:text-ink')}
                >
                  {c}
                </button>
              </span>
            )
          })}
        </nav>
        <button
          type="button"
          title={canWrite ? t`New folder` : t`No write permission`}
          aria-label={t`New folder`}
          disabled={!canWrite || gone}
          onClick={startNew}
          className="flex size-7 shrink-0 items-center justify-center rounded-md text-sub transition-colors hover:bg-tint/[0.06] hover:text-ink disabled:opacity-30"
        >
          <Icon d={ICON.folderPlus} size={15} stroke={1.8} />
        </button>
      </div>

      <div className="shrink-0 border-b border-edge px-2 py-2">
        <Strip current={here?.path} className="gap-1">
          {places.map((p) => {
            const on = here?.path === p.path || !!here?.path.startsWith(`${p.path}/`)
            return (
              <button
                key={p.path}
                type="button"
                title={p.name}
                aria-current={on || undefined}
                onClick={() => here?.path !== p.path && onRun(`cd ${quote(p.path)}`)}
                className={cn('h-6 max-w-40 shrink-0 grow truncate rounded px-2.5 text-[11px] transition-colors', on ? 'bg-accent/15 text-accent' : 'text-sub hover:bg-tint/[0.05] hover:text-ink')}
              >
                {p.name}
              </button>
            )
          })}
        </Strip>
      </div>

      <div role="list" className="min-h-0 flex-1 overflow-y-auto p-1.5">
        {cwd !== '/' && (
          <button type="button" role="listitem" onClick={() => onRun('cd ..')} className={cn(row, 'text-sub hover:bg-tint/[0.04]')}>
            <Icon d={ICON.folder} size={15} stroke={1.6} className="text-mute" />
            <span className="font-mono">..</span>
          </button>
        )}
        {naming !== null && (
          <NameEditor
            key="new"
            initial={naming}
            label={t`New folder name`}
            icon={ICON.folder}
            iconCls="text-accent"
            validate={check}
            onDone={(n) => {
              setNaming(null)
              void act('mkdir', { path: here!.path, name: n ?? naming }).then(reload)
            }}
          />
        )}
        {subs.map((d) =>
          renaming === d ? (
            editor(d, true)
          ) : (
            <div
              key={d}
              role="listitem"
              tabIndex={0}
              onClick={() => onRun(cd(d))}
              onKeyDown={(e) => (e.key === 'Enter' ? onRun(cd(d)) : onKey(e, d))}
              className={cn(row, 'cursor-pointer outline-none hover:bg-tint/[0.04] focus-visible:bg-tint/[0.06]')}
            >
              <Icon d={ICON.folder} size={15} stroke={1.6} className="text-accent" />
              <span className="min-w-0 flex-1 truncate">{d}</span>
              <span className="hidden group-hover:flex pointer-coarse:flex has-[[aria-expanded=true]]:flex">{rowMenu(d, true)}</span>
              <Icon d={ICON.chevronRight} size={12} stroke={2} className="text-mute group-hover:hidden" />
            </div>
          ),
        )}
        {list.map((f) =>
          renaming === f.name ? (
            editor(f.name, false)
          ) : (
            <div
              key={f.name}
              role="listitem"
              tabIndex={0}
              title={`${f.name}\n${bytes(f.size)} · ${ago(f.modified)}\n${t`Double-click to insert path · F2 to rename`}`}
              onClick={() => setSel(f.name)}
              onDoubleClick={() => onInsert(quote(f.name))}
              onKeyDown={(e) => onKey(e, f.name)}
              className={cn(row, 'cursor-default outline-none', sel === f.name ? 'bg-accent/[0.12]' : 'hover:bg-tint/[0.04]')}
            >
              <Icon d={fileIcon(f.name)} size={15} stroke={1.6} className="shrink-0 text-sub" />
              <span className="min-w-0 flex-1 truncate">{f.name}</span>
              <span className="shrink-0 font-mono text-[11px] text-mute group-hover:hidden group-has-[[aria-expanded=true]]:hidden">{bytes(f.size)}</span>
              <span className="hidden shrink-0 items-center group-hover:flex pointer-coarse:flex group-has-[[aria-expanded=true]]:flex">
                <button type="button" title={t`Download to this computer`} aria-label={t`Download ${f.name}`} onClick={(e) => (e.stopPropagation(), onDownload(f))} className={iconBtn}>
                  <Icon d={ICON.download} size={13} stroke={1.8} />
                </button>
                {rowMenu(f.name, false, f)}
              </span>
            </div>
          ),
        )}
        {gone ? (
          <div className="mt-2 flex flex-col items-center gap-2 py-8 text-xs text-mute">
            {t`Can't open this folder`}
            <button type="button" onClick={() => onRun('cd ~')} className="text-accent hover:underline">
              {t`Go to home folder`}
            </button>
          </div>
        ) : (
          here &&
          canWrite &&
          !subs.length &&
          !list.length &&
          naming === null && (
            <button
              type="button"
              onClick={onUpload}
              className="mt-2 flex w-full flex-col items-center gap-2 rounded-lg border border-dashed border-edge py-8 text-xs text-mute transition-colors hover:border-dash hover:text-sub"
            >
              <Icon d={ICON.upload} size={18} stroke={1.7} />
              {t`Empty folder · Click or drop files to upload`}
            </button>
          )
        )}
      </div>

      <div className="flex h-8 shrink-0 items-center justify-between border-t border-edge px-3 text-[11px] text-mute">
        <span>
          {subs.length ? `${t`${subs.length} folders`} · ` : ''}
          {t`${list.length} files`}
        </span>
        {total > 0 && <span className="font-mono">{bytes(total)}</span>}
      </div>
    </div>
  )
}
