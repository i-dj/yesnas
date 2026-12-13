import { KIND_ICON, kindOf } from '../../api/files'
import type { ReactNode } from 'react'
import { Place, usePlace } from '../../api/place'
import type { Item, Root } from '../../api/space'
import { byKind } from '../../api/usage'
import { Icon } from '../../components/Icon'
import { ICON } from '../../components/icons'
import { cn } from '../../lib/cn'
import { t } from '../../lib/i18n'
import { disk, bytes } from '../../lib/format'
import { UsageBar } from './StorageCard'

/** One item per row, separated by thin lines */
const LINE = 'flex w-full items-center gap-3 border-t border-tint/[0.05] py-2.5 text-left transition-opacity first:border-t-0 hover:opacity-80 active:opacity-50'
export const ROW = 'flex w-full items-center gap-4 py-3 text-left transition-opacity hover:opacity-80 active:opacity-50'
const YEAR = 365 * 86400_000
export const folderLink = (p: string) => `#/files?path=${encodeURIComponent(p).replaceAll('%2F', '/')}`
export const parentOf = (p: string) => p.slice(0, p.lastIndexOf('/')) || '/'
export const nameOf = (p: string) => p.slice(p.lastIndexOf('/') + 1) || p
export const inside = (p: string, dir: string) => p.startsWith(dir === '/' ? '/' : dir + '/')
export const fileLink = (p: string) => `${folderLink(parentOf(p))}&file=${encodeURIComponent(nameOf(p))}`

/** How long since last modified; said only for over a year */
function idle(mod?: string) {
  const y = (Date.now() - (mod ? Date.parse(mod) : NaN)) / YEAR
  return y >= 1 ? t`Unchanged for ${Math.floor(y)} years` : ''
}

/** How much each kind of file takes in one storage */
export function Overview({ root }: { root: Root }) {
  const segs = byKind(root.kinds, root.used, !!root.system)
  if (!segs?.length) return null
  return (
    <>
      <UsageBar segs={segs} cap={root.used + root.free} />
      <ul className="mt-4 grid grid-cols-2 gap-x-6 gap-y-2 md:grid-cols-4">
        {[...segs]
          .sort((a, b) => b.n - a.n)
          .map((s) => (
            <li key={s.label} className="flex items-center gap-2 text-xs">
              <span className={cn('size-2 shrink-0 rounded-full', s.cls)} />
              <span className="min-w-0 flex-1 truncate text-sub">{s.label}</span>
              <span className="tabular-nums md:mr-6">{disk(s.n)}</span>
            </li>
          ))}
      </ul>
    </>
  )
}

/** Folders and large files one level below a folder */
export const children = (dir: string, folders: Item[], files: Item[]) => [...folders, ...files].filter((f) => parentOf(f.path!) === dir).sort((a, b) => b.bytes - a.bytes)

/** Long unmodified ones: list only the outermost level, without counting what is inside again */
export function stale(folders: Item[], files: Item[]) {
  const old = (x: Item) => !!idle(x.mod)
  const dirs = folders.filter((f) => old(f) && !folders.some((u) => u !== f && old(u) && inside(f.path!, u.path!)))
  const list = [...dirs, ...files.filter((f) => old(f) && !dirs.some((d) => inside(f.path!, d.path!)))]
  return list.sort((a, b) => b.bytes - a.bytes)
}

/** One row of a folder or file; click a folder to see the next level, a file goes to where it is */
/** Share: a small pill whose fill is as full as the share; the larger the share, the deeper the blue and the brighter the text, using only one color */
function Share({ n, total }: { n: number; total: number }) {
  const f = Math.min(1, n / total)
  const deep = Math.min(1, f * 2.5) // 40% or more is the deepest
  return (
    <span
      title={t`${pct(n, total)} of total usage`}
      className={cn('relative flex h-5 w-12 shrink-0 items-center justify-center overflow-hidden rounded-full bg-tint/[0.05] text-[11px] tabular-nums', f >= 0.2 ? 'text-ink' : 'text-sub')}
    >
      <span className="absolute inset-y-0 left-0" style={{ width: `${f * 100}%`, background: `rgba(76, 141, 255, ${0.22 + deep * 0.48})` }} />
      <span className="relative">{pct(n, total)}</span>
    </span>
  )
}

/** Percentage of the total: write <1% when under 1% */
const pct = (n: number, total: number) => (n / total < 0.01 ? '<1%' : `${Math.round((n / total) * 100)}%`)

/** A folder inside the storage pool being looked at, without the pool's own name in front */
function Inner({ path }: { path: string }) {
  const name = usePlace()(path)
  const cut = name.indexOf('/')
  return <>{cut > 0 ? name.slice(cut + 1) : name}</>
}

function ItemRow({ x, total, where, onOpen }: { x: Item; total?: number; where?: boolean | string; onOpen: (p: string) => void }) {
  const dir = x.kind === 'dir'
  // where names the folder each item is in; as a path it is the storage pool being looked at, whose name says nothing there:
  // only the folders inside it are shown, and nothing for its top level
  const folder = parentOf(x.path!)
  const note = [where && folder !== where && (typeof where === 'string' ? <Inner key="p" path={folder} /> : <Place key="p" path={folder} />), idle(x.mod)].filter(Boolean)
  // No progress bar: file type icon on the left, size and share on the right
  const inner = (
    <>
      <Icon d={dir ? ICON.folder : KIND_ICON[kindOf({ name: nameOf(x.path!) })]} size={16} stroke={1.6} className="shrink-0 text-sub" />
      <span className="min-w-0 flex-1">
        <span className="block truncate text-sm">{nameOf(x.path!)}</span>
        {note.length > 0 && (
          <span className="mt-0.5 flex gap-2 truncate text-xs text-mute">
            {note.map((n, i) => (
              <span key={i} className="truncate">
                {n}
              </span>
            ))}
          </span>
        )}
      </span>
      {/* Under 1 GB, write in MB or KB, so small files are not all 0 GB */}
      <span className="shrink-0 text-sm tabular-nums">{x.bytes < 1e9 ? bytes(x.bytes) : disk(x.bytes)}</span>
      {!!total && <Share n={x.bytes} total={total} />}
      {dir ? <Icon d={ICON.chevronRight} size={14} stroke={1.8} className="-ml-1 shrink-0 text-mute" /> : <span className="-ml-1 w-[14px] shrink-0" />}
    </>
  )
  return dir ? (
    <button type="button" onClick={() => onOpen(x.path!)} className={LINE}>
      {inner}
    </button>
  ) : (
    <a href={fileLink(x.path!)} className={LINE}>
      {inner}
    </a>
  )
}

/** total is the total used for the percentage, e.g. how much this level or the whole storage pool uses */
export function ItemList({ list, total, where, onOpen, more }: { list: Item[]; total?: number; where?: boolean | string; onOpen: (p: string) => void; more?: ReactNode }) {
  return (
    <>
      {list.map((x) => (
        <ItemRow key={x.path} x={x} total={total} where={where} onOpen={onOpen} />
      ))}
      {more}
    </>
  )
}

/** Click in level by level: path on top, this level's content below */
export function Explorer({ root, dir, folders, files, onOpen }: { root: Root; dir: string; folders: Item[]; files: Item[]; onOpen: (p: string) => void }) {
  const me = dir === root.path ? { bytes: root.used, files: 0 } : folders.find((f) => f.path === dir)
  const list = children(dir, folders, files)
  const total = me?.bytes ?? 0
  // At the top level, list snapshots separately; only the rest count as small files
  const snaps = dir === root.path ? (root.kinds.snaps ?? 0) : 0
  const rest = total - list.reduce((a, x) => a + x.bytes, 0) - snaps
  const steps = [root.path]
  for (let p = dir; p !== root.path && p.length > root.path.length; p = parentOf(p)) steps.splice(1, 0, p)
  return (
    <>
      {/* At the top level, do not write the path and size: the page title and the cards above already have them; the path shows after going in, to make going back easy */}
      {steps.length > 1 && (
        <div className="flex items-center gap-3">
          <nav aria-label={t`Location`} className="flex min-w-0 flex-wrap items-center gap-x-1.5 gap-y-1 text-[13px]">
            {steps.map((p, i) => (
              <span key={p} className="flex items-center gap-1.5">
                {i > 0 && <Icon d={ICON.chevronRight} size={12} stroke={1.8} className="text-mute" />}
                {i === steps.length - 1 ? (
                  <span className="text-ink">{i ? nameOf(p) : root.name}</span>
                ) : (
                  <button type="button" onClick={() => onOpen(p)} className="text-sub transition-colors hover:text-ink">
                    {i ? nameOf(p) : root.name}
                  </button>
                )}
              </span>
            ))}
          </nav>
          <a
            href={folderLink(dir)}
            title={t`Open in Files`}
            aria-label={t`Open in Files`}
            className="ml-auto grid size-7 shrink-0 place-items-center rounded-md text-sub transition-colors hover:bg-tint/[0.06] hover:text-ink"
          >
            <Icon d={ICON.external} size={15} stroke={1.7} />
          </a>
        </div>
      )}
      <div className={cn(steps.length > 1 && 'mt-3')}>
        <ItemList list={list.slice(0, 60)} total={root.used} onOpen={onOpen} />
        {snaps > 0 && <Extra icon={ICON.camera} name={t`Snapshots`} n={snaps} total={root.used} />}
        {rest > total / 100 && (
          <div className="flex items-center gap-3 border-t border-tint/[0.05] py-2.5 text-sm text-sub">
            <Icon d={ICON.file} size={16} stroke={1.6} className="shrink-0 text-mute" />
            <span className="flex-1">{dir === root.path ? (root.system ? t`System and small files` : t`Small files`) : list.length ? t`Other small files` : t`All small files`}</span>
            <span className="tabular-nums">{disk(rest)}</span>
            <Share n={rest} total={root.used} />
            <span className="-ml-1 w-[14px]" />
          </div>
        )}
      </div>
    </>
  )
}

/** A row that is neither a folder nor a single file, such as a snapshot */
function Extra({ icon, name, n, total }: { icon: string; name: string; n: number; total: number }) {
  return (
    <div className="flex items-center gap-3 border-t border-tint/[0.05] py-2.5 text-sm first:border-t-0">
      <Icon d={icon} size={16} stroke={1.6} className="shrink-0 text-sub" />
      <span className="flex-1">{name}</span>
      <span className="tabular-nums">{disk(n)}</span>
      <Share n={n} total={total} />
      <span className="-ml-1 w-[14px]" />
    </div>
  )
}
