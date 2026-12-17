import type { Dict } from '../../lib/i18n'

/** Files, overview, logs, background tasks, sign-in page */
export default {
  jobs: (n: number) => (n === 1 ? 'job' : 'jobs'),
  pools: (n: number) => (n === 1 ? 'pool' : 'pools'),
  '{0} locations': (n: number | string) => `${n} ${String(n) === '1' ? 'location' : 'locations'}`,
  'Kept for 1 year · {0} entries': (n: string) => `Kept for 1 year · ${n} ${n === '1' ? 'entry' : 'entries'}`,
  'Past {0}': (r: string) => (r === '1 year' ? 'Past year' : `Past ${r}`),
  '{0}@month': (m: number) => ['Jan', 'Feb', 'Mar', 'Apr', 'May', 'Jun', 'Jul', 'Aug', 'Sep', 'Oct', 'Nov', 'Dec'][m - 1] ?? String(m),
  'Restored {0} items': (n: number) => `Restored ${n} ${n === 1 ? 'item' : 'items'}`,
  '{0} items · Deleted automatically after 30 days': (n: number) => `${n} ${n === 1 ? 'item' : 'items'} · Deleted automatically after 30 days`,
  'Added {0} items to Favorites': (n: number) => `Added ${n} ${n === 1 ? 'item' : 'items'} to Favorites`,
  'Removed {0} items from Favorites': (n: number) => `Removed ${n} ${n === 1 ? 'item' : 'items'} from Favorites`,
  'Permanently delete {0} items?': (n: number) => `Permanently delete ${n} ${n === 1 ? 'item' : 'items'}?`,
  'Permanently deleted {0} items': (n: number) => `Permanently deleted ${n} ${n === 1 ? 'item' : 'items'}`,
  '{0} items': (n: number | string) => `${n} ${String(n) === '1' ? 'item' : 'items'}`,
  '{0} items to move': (n: number) => `${n} ${n === 1 ? 'item' : 'items'} to move`,
  '{0} items to copy': (n: number) => `${n} ${n === 1 ? 'item' : 'items'} to copy`,
  '{0} photos': (n: number) => `${n} ${n === 1 ? 'photo' : 'photos'}`,
  '{0} videos': (n: number) => `${n} ${n === 1 ? 'video' : 'videos'}`,
  'Its {0} photos leave Photos. The files stay where they are.': (n: number) => `${n === 1 ? 'Its photo leaves' : `Its ${n} photos leave`} Photos. The files stay where they are.`,
} satisfies Dict
