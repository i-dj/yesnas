import { createStore, useStore } from '../lib/store'
import { request } from '../lib/http'
import { usePoll } from '../lib/hooks'
import { t } from '../lib/i18n'

/** Space used by each file type on each local storage: mount point → type → bytes */
type Usage = { used: Record<string, Record<string, number>> | null; busy: boolean }
const usage = createStore<Usage>({ used: null, busy: false })
const load = () => request<Usage>('/api/v1/files/usage').then(usage.set, () => {})

/** Check every 3 seconds while still calculating */
export function useUsage() {
  const u = useStore(usage)
  usePoll(load, u.busy ? 3000 : 120_000)
  return u.used
}

const KINDS = [
  { id: 'image', label: t`Images@photos`, hex: '#338ced', cls: 'bg-[#338ced]' },
  { id: 'video', label: t`Videos`, hex: '#00a888', cls: 'bg-[#00a888]' },
  { id: 'audio', label: t`Audio`, hex: '#4f62c4', cls: 'bg-[#4f62c4]' },
  { id: 'doc', label: t`Documents`, hex: '#c9a33a', cls: 'bg-[#c9a33a]' },
  { id: 'vm', label: t`Virtual machines`, hex: '#8b7fd9', cls: 'bg-[#8b7fd9]' },
  { id: 'zip', label: t`Archives and disk images`, hex: '#a0804f', cls: 'bg-[#a0804f]' },
  { id: 'trash', label: t`Trash`, hex: '#9a7186', cls: 'bg-[#9a7186]' },
]

/** Color for a file type */
export const kindColor = (kind?: string) => KINDS.find((x) => x.id === kind)?.cls ?? 'bg-grey'
/** Colors used in SVG; system, Docker, snapshots etc. all count as Other */
export const kindHex = (kind?: string) => KINDS.find((x) => x.id === kind)?.hex ?? 'var(--color-grey)'
export const kindName = (kind: string) =>
  KINDS.find((x) => x.id === kind)?.label ?? ({ file: t`Other files`, docker: t`Docker data`, snaps: t`Snapshots`, system: t`System and other` } as Record<string, string>)[kind] ?? kind

/** Used space of a storage split by type; empty until statistics are ready */
export function byKind(kinds: Record<string, number> | undefined, used: number, system: boolean) {
  if (!kinds || !used) return null
  const sum = Object.values(kinds).reduce((a, n) => a + n, 0)
  // When the same data is shared by several files, the sum is larger than actual usage
  const k = sum > used ? used / sum : 1
  // Too small ones are merged into Other
  const least = Math.min(1e8, used / 100)
  const list = KINDS.map((x) => ({ label: x.label, n: (kinds[x.id] ?? 0) * k, cls: x.cls })).filter((x) => x.n >= least)
  const rest = used - list.reduce((a, x) => a + x.n, 0)
  return rest >= least ? [...list, { label: system ? t`System and other` : t`Other`, n: rest, cls: 'bg-rest' }] : list
}
