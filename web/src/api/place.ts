import { createElement, Fragment } from 'react'
import { useSelect, useStore } from '../lib/store'
import { home } from './files'
import { netMounts, type NetMount } from './mounts'
import { sharing } from './sharing'
import { t } from '../lib/i18n'

/** Auto-generated names are "server · path"; keep only the last folder */
export const shortName = (m: NetMount) => (m.name.startsWith(`${m.host} · `) ? (m.path.split('/').filter(Boolean).pop() ?? m.name) : m.name)

// Show your own personal folder as "My Files"; it is inside a pool with a longer path, so it sorts first and matches first
const roots = () =>
  [
    ...(sharing.get()?.volumes ?? []).map((v) => [v.path, v.name]),
    ...netMounts.get().map((m) => [m.mount, shortName(m)]),
    ...(home.get()?.places ?? []).map((p) => [p.path, p.name]),
    ...(home.get()?.mine ? [[home.get()!.mine, t`My Files`]] : []),
  ].sort((a, b) => b[0].length - a[0].length)

/** Human-readable path: /mnt/pool-1/Photos becomes Pool 1/Photos. Paths outside storage are unchanged */
export function place(path: string) {
  const r = roots().find(([p]) => path === p || path.startsWith(`${p}/`))
  return r ? r[1] + path.slice(r[0].length) : path
}

/** Paths inside a sentence. The system disk's /data is not replaced: containers often have a folder with the same name */
export function tidy(text: string) {
  // Always show your own personal folder as "My Files", wherever it is
  const mine = home.get()?.mine
  if (mine && text.includes(mine)) text = text.split(mine).reduce((a, b) => a + (/^($|[/\s\uff0c\u3002\u3001\uff1b\uff1a\uff09\u300d"'])/.test(b) ? t`My Files` : mine) + b)
  if (!text.includes('/mnt/')) return text
  return roots().reduce((s, [p, name]) => {
    if (!p.startsWith('/mnt/')) return s
    const parts = s.split(p)
    // More text after it means a folder with a longer name; a path before it means somewhere else
    return parts.reduce((a, b) => a + (/^($|[/\s\uff0c\u3002\u3001\uff1b\uff1a\uff09\u300d"'])/.test(b) && !/[\w./-]$/.test(a) ? name : p) + b)
  }, text)
}

/** Update when names change or are first loaded */
export function usePlace() {
  useStore(sharing)
  useStore(netMounts)
  useSelect(home, (h) => h?.mine)
  return place
}
export function Place({ path }: { path: string }) {
  return createElement(Fragment, null, usePlace()(path))
}
export function Tidy({ text }: { text: string }) {
  usePlace()
  return createElement(Fragment, null, tidy(text))
}
