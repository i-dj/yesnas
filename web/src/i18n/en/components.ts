import type { Dict } from '../../lib/i18n'

const plural = (n: number | string, one: string, many: string) => `${n} ${+n === 1 ? one : many}`
const DAYS: Record<string, string> = { Mon: 'Monday', Tue: 'Tuesday', Wed: 'Wednesday', Thu: 'Thursday', Fri: 'Friday', Sat: 'Saturday', Sun: 'Sunday' }

/** Shared components (top bar, global search, dialogs, pickers, charts and so on) and messages in api/ */
export default {
  '{0} characters': (n: number) => plural(n, 'character', 'characters'),
  '{0} seconds': (n: number) => plural(n, 'second', 'seconds'),
  '{0} matches': (n: number) => plural(n, 'match', 'matches'),
  '{0} lines': (n: number) => plural(n, 'line', 'lines'),
  '{0} more files': (n: number) => `${plural(n, 'more file', 'more files')}`,
  'Moved {0} items': (n: number) => `Moved ${plural(n, 'item', 'items')}`,
  'Copied {0} items': (n: number) => `Copied ${plural(n, 'item', 'items')}`,
  'Downloading {0} items': (n: number) => `Downloading ${plural(n, 'item', 'items')}`,
  "{0} files weren't uploaded": (n: number) => `${plural(n, "file wasn't", "files weren't")} uploaded`,
  '{0} files · {1}': (n: number, size: string) => `${plural(n, 'file', 'files')} · ${size}`,
  '{0} more items': (n: number) => plural(n, 'more item', 'more items'),
  'Sent to {0} channels': (n: number) => `Sent to ${plural(n, 'channel', 'channels')}`,
  '{0} and {1} more': (list: string, n: number) => `${list} and ${n - 2} more`,
  'Every {0} at {1}': (day: string, at: string) => `Every ${DAYS[day] ?? day} at ${at}`,
  '{0} · Keep {1} days': (plan: string, n: number) => `${plan} · Keep ${plural(n, 'day', 'days')}`,
} satisfies Dict
