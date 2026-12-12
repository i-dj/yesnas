import type { Dict } from '../../lib/i18n'

/** Virtual machines and terminal pages */
export default {
  '{0} / {1} cores · {2} / {3} allocated': (a: number, b: number, c: string, d: string) => `${a} / ${b} cores · ${c} / ${d} allocated`,
  '{0} {1} hours': (d: string, h: number | string) => `${d} ${h} ${+h === 1 ? 'hour' : 'hours'}`,
  '{0} cores': (n: number | string) => `${n} ${+n === 1 ? 'core' : 'cores'}`,
  'The virtual disk ({0} used) and all {1} snapshots will be permanently deleted.': (used: string, n: number) =>
    n === 0 ? `The virtual disk (${used} used) will be permanently deleted.` : `The virtual disk (${used} used) and ${n === 1 ? 'its snapshot' : `all ${n} snapshots`} will be permanently deleted.`,
  'CPU · {0} cores': (n: number | string) => `CPU · ${n} ${+n === 1 ? 'core' : 'cores'}`,
  'Pass through the {0}?': (label: string) => `Pass through the ${label.toLowerCase()}?`,
  '{0} sessions': (n: number | string) => `${n} ${+n === 1 ? 'session' : 'sessions'}`,
  '{0} folders': (n: number | string) => `${n} ${+n === 1 ? 'folder' : 'folders'}`,
  '{0} files': (n: number | string) => `${n} ${+n === 1 ? 'file' : 'files'}`,
} satisfies Dict
