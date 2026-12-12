import { statusOf } from '../../api/docker'
import type { Container } from '../../api/types'
import { Dot } from '../../components/ui'
import { t } from '../../lib/i18n'
import { navigate } from '../../lib/router'

/** Small container tag: status dot + name + extra info (mount path / IP); click to open container details */
export function ContainerChips({ items, empty = t`Not in use` }: { items: { c: Container; sub?: string }[]; empty?: string }) {
  if (!items.length) return <span className="text-xs text-mute">{empty}</span>
  return (
    <div className="flex min-w-0 flex-wrap gap-1.5 py-1">
      {items.map(({ c, sub }) => (
        <button
          key={c.id + (sub ?? '')}
          type="button"
          title={sub ? `${c.name} · ${sub}` : c.name}
          onClick={() => navigate(`#/apps?tab=containers&id=${c.id}`)}
          className="inline-flex h-7 max-w-full items-center gap-2 rounded-md bg-field px-2 text-xs text-ink-2 transition-colors hover:bg-hover hover:text-ink"
        >
          <Dot tone={statusOf(c).dot} />
          <span className="truncate">{c.name}</span>
          {sub && <span className="hidden truncate font-mono text-[10.5px] text-mute xl:inline">{sub}</span>}
        </button>
      ))}
    </div>
  )
}
