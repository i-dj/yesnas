import type { Dict } from '../../lib/i18n'

/** Apps: containers, images, volumes, networks, Compose and the App Center */
export default {
  '{0} containers': (n: number) => `${n} ${n === 1 ? 'container' : 'containers'}`,
  '{0} Compose projects': (n: number) => `${n} Compose ${n === 1 ? 'project' : 'projects'}`,
  '{0} ports': (n: number) => `${n} ${n === 1 ? 'port' : 'ports'}`,
  '{0} mounts': (n: number) => `${n} ${n === 1 ? 'mount' : 'mounts'}`,
  '{0} variables': (n: number) => `${n} ${n === 1 ? 'variable' : 'variables'}`,
  'Used by {0} containers': (n: number) => `Used by ${n} ${n === 1 ? 'container' : 'containers'}`,
  'Clean up {0} unused volumes?': (n: number) => `Clean up ${n} unused ${n === 1 ? 'volume' : 'volumes'}?`,
  'Cleaned up {0} volumes': (n: number) => `Cleaned up ${n} ${n === 1 ? 'volume' : 'volumes'}`,
  'Delete (used by {0} containers)': (n: number) => `Delete (used by ${n} ${n === 1 ? 'container' : 'containers'})`,
  '{0} folders': (n: number) => `${n} ${n === 1 ? 'folder' : 'folders'}`,
  '{0} services: {1}': (n: number, list: string) => `${n} ${n === 1 ? 'service' : 'services'}: ${list}`,
  '{0} lines': (n: number) => `${n} ${n === 1 ? 'line' : 'lines'}`,
  'Search {0} apps': (n: number) => `Search ${n} apps`,
} satisfies Dict
