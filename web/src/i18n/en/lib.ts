import type { Dict } from '../../lib/i18n'

const MONTHS = ['Jan', 'Feb', 'Mar', 'Apr', 'May', 'Jun', 'Jul', 'Aug', 'Sep', 'Oct', 'Nov', 'Dec']
const plural = (n: number, one: string, many: string) => `${n} ${n === 1 ? one : many}`

/** lib: time formats, network validation, global search menus, time zones and so on */
export default {
  '{0}/{1}': (m: number, d: number) => `${MONTHS[m - 1]} ${d}`,
  '{0} minutes': (n: number) => plural(n, 'minute', 'minutes'),
  '{0} hours': (n: number) => plural(n, 'hour', 'hours'),
  '{0} days': (n: number) => plural(n, 'day', 'days'),
} satisfies Dict
