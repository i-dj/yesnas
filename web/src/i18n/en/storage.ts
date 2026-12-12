import type { Dict } from '../../lib/i18n'

const plural = (n: number | string, one: string, many: string) => `${n} ${String(n) === '1' ? one : many}`

/** Storage: storage pools, drives, snapshots, backups, network storage */
export default {
  '{0} pools degraded': (n: number) => `${plural(n, 'pool', 'pools')} degraded`,
  '{0} drives need attention': (n: number) => `${plural(n, 'drive needs', 'drives need')} attention`,
  'about {0} months': (n: number) => `about ${plural(n, 'month', 'months')}`,
  'about {0} years': (n: number) => `about ${plural(n, 'year', 'years')}`,
  'Down this much in the last {0} days': (n: number) => `Down this much in the last ${plural(n, 'day', 'days')}`,
  'Almost no change in the last {0} days': (n: number) => `Almost no change in the last ${plural(n, 'day', 'days')}`,
  "A full test scans the entire drive. For {0} it takes about {1} hours. Performance drops meanwhile; data isn't affected.": (s: string, h: number) =>
    `A full test scans the entire drive. For ${s} it takes about ${plural(h, 'hour', 'hours')}. Performance drops meanwhile; data isn't affected.`,
  '{0} attributes need attention': (n: number) => `${plural(n, 'attribute needs', 'attributes need')} attention`,
  'Unchanged for {0} years': (n: number) => `Unchanged for ${plural(n, 'year', 'years')}`,
  'Delete {0} snapshots?': (n: number) => `Delete ${plural(n, 'snapshot', 'snapshots')}?`,
  'Deleted {0} snapshots': (n: number) => `Deleted ${plural(n, 'snapshot', 'snapshots')}`,
  '{0} years': (n: number) => plural(n, 'year', 'years'),
  '{0} files; newer files are kept': (n: number) => `${plural(n, 'file', 'files')}; newer files are kept`,
  '{0} versions': (n: number) => plural(n, 'version', 'versions'),
  "{0} items couldn't be read (no permission)": (n: number) => `${plural(n, 'item', 'items')} couldn't be read (no permission)`,
  ' and {0} more': (n: number) => ` and ${n - 1} more`,
} satisfies Dict
