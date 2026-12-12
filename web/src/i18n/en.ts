import type { Dict } from '../lib/i18n'

/** English forms that change with a number (plurals and the like), keyed by the English in the code */
const files = import.meta.glob<{ default: Dict }>('./en/*.ts', { eager: true })
export const EN: Dict = Object.assign({}, ...Object.values(files).map((m) => m.default))
