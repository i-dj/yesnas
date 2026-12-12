import type { Dict } from '../../lib/i18n'

const plural = (n: number, one: string, many: string) => `${n} ${n === 1 ? one : many}`
/** Lower-case a noun inside an English sentence (as in 'Change registry mirror?'); abbreviations like IPv6 stay as they are */
const lower = (w: string) => (/^[A-Z][a-z]/.test(w) ? w[0].toLowerCase() + w.slice(1) : w)

/** Storage navigation, users and groups, permissions, shared folders, single sign-on, container service settings */
export default {
  '{0} drives': (n: number) => plural(n, 'drive', 'drives'),
  '{0} folders': (n: number) => plural(n, 'folder', 'folders'),
  '{0} users · {1} custom groups · {2} enabled': (a: number, b: number, c: number) => `${plural(a, 'user', 'users')} · ${plural(b, 'custom group', 'custom groups')} · ${c} enabled`,
  '{0} people': (n: number) => plural(n, 'person', 'people'),
  '{0} items': (n: number) => plural(n, 'item', 'items'),
  'Group · {0} people': (n: number) => `Group · ${plural(n, 'person', 'people')}`,
  '{0} apps': (n: number) => plural(n, 'app', 'apps'),
  '{0} people can sign in': (n: number) => `${plural(n, 'person', 'people')} can sign in`,
  'Change {0}?': (w: string) => `Change ${lower(w)}?`,
} satisfies Dict
