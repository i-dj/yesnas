import { FILLER as FILLER_WORDS, SYNONYMS } from '../i18n/zh/keywords'

/** Words that mean the same: searching one finds text with another. English here, Chinese in i18n/zh/keywords.ts; both languages always count */
const SAME_EN: Record<keyof typeof SYNONYMS, string> = {
  drive: 'drive ssd hdd nvme disk',
  storage: 'storage space capacity',
  pool: 'pool raid array',
  user: 'user account member',
  password: 'password passcode',
  share: 'share sharing',
  folder: 'folder directory file',
  container: 'container docker',
  app: 'app application software program',
  vm: 'vm virtual',
  network: 'network nic ethernet',
  wifi: 'wifi wi-fi wireless',
  ip: 'ip address',
  remote: 'remote internet public',
  backup: 'backup',
  restore: 'restore recover',
  snapshot: 'snapshot',
  update: 'update upgrade',
  notification: 'notification alert message push',
  reboot: 'reboot restart',
  shutdown: 'shutdown poweroff',
  power: 'power energy',
  sleep: 'sleep standby hibernate spindown',
  security: 'security protection',
  log: 'log history',
  task: 'task job progress',
  photo: 'photo picture',
  video: 'video movie film',
  cloud: 'cloud',
  recognition: 'recognition ocr ai',
  temperature: 'temperature heat overheating',
  health: 'health',
  time: 'time date clock',
  name: 'name rename',
  settings: 'settings preferences options config',
  terminal: 'terminal shell ssh console command',
  store: 'store market',
  delete: 'delete remove clean',
}
const SAME = Object.entries(SAME_EN).map(([k, en]) => `${en} ${SYNONYMS[k as keyof typeof SYNONYMS]}`.split(' '))

/** In a query typed as one run of words, these don't change what is looked for */
const FILLER = FILLER_WORDS.split(' ')

const ascii = /^[a-z0-9-]+$/
/** Short English words must match the start of a word, otherwise ai finds tailscale */
export const has = (text: string, w: string) => (ascii.test(w) && w.length < 4 ? text.split(/[^a-z0-9-]+/).some((x) => x.startsWith(w)) : text.includes(w))
const means = (text: string, w: string) => has(text, w) || SAME.some((g) => g.includes(w) && g.some((x) => has(text, x)))

/** Whether text (lower case) means word: the word itself, a synonym, or every piece of it once split up */
export function matches(text: string, word: string): boolean {
  if (means(text, word)) return true
  if (word.length > 16) return false
  // real: at least one piece is about the thing, not all filler like 'how to set'
  const split = (at: number, real: boolean): boolean => {
    if (at === word.length) return real
    for (let end = word.length; end > at; end--) {
      const part = word.slice(at, end)
      if (part.length < word.length && part.length > 1 && means(text, part) && split(end, real || !FILLER.includes(part))) return true
      if (FILLER.includes(part) && split(end, real)) return true
    }
    return false
  }
  return split(0, false)
}
