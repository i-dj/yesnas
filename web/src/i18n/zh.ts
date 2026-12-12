import type { Dict } from '../lib/i18n'

/** Chinese, keyed by the English in the code. Each area has its own file under zh/; this merges them */
const files = import.meta.glob<{ default: Dict }>('./zh/*.ts', { eager: true })
export const ZH: Dict = Object.assign({}, ...Object.values(files).map((m) => m.default))
