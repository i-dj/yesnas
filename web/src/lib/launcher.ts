import type { AppId } from './apps'
import { account } from '../api/auth'
import { createStore } from './store'

/** Home "Quick menu": a system app id, or `stack:<project name>` for an installed container app */
export type FavKey = AppId | `stack:${string}`

export const MAX_FAV = 8
const KEY = 'nas.home.fav'
const DEFAULT: FavKey[] = ['docker', 'nas', 'logs']

function load(): FavKey[] {
  try {
    const v = JSON.parse(localStorage.getItem(KEY) ?? '')
    return Array.isArray(v) ? v : DEFAULT
  } catch {
    return DEFAULT
  }
}

export const favs = createStore<FavKey[]>(load())

/** Shortcuts are kept with the account on the server, so phone and computer show the same; this browser keeps a copy for the first paint */
let synced = '' // the account whose shortcuts are loaded
account.subscribe(() => {
  const a = account.get()
  if (!a?.name) return
  if (a.fav) {
    synced = a.name
    if (JSON.stringify(a.fav) !== JSON.stringify(favs.get())) favs.set(a.fav as FavKey[])
  } else if (synced !== a.name) {
    // Never saved on the server yet: keep what this browser had and save it there
    synced = a.name
    void save(favs.get())
  }
})

let saving = 0
async function save(list: FavKey[]) {
  const n = ++saving
  const res = await fetch('/api/v1/auth/fav', { method: 'POST', body: JSON.stringify(list) }).catch(() => null)
  if (n === saving && res?.ok) account.set((a) => (a ? { ...a, fav: list } : a))
}

favs.subscribe(() => {
  const list = favs.get()
  localStorage.setItem(KEY, JSON.stringify(list))
  const a = account.get()
  if (a?.name && synced === a.name && JSON.stringify(a.fav) !== JSON.stringify(list)) void save(list)
})

export const stackKey = (name: string): FavKey => `stack:${name}`

/** Add to the quick menu; returns false when full */
function pin(key: FavKey) {
  const l = favs.get()
  if (l.includes(key)) return true
  if (l.length >= MAX_FAV) return false
  favs.set([...l, key])
  return true
}

const unpin = (key: FavKey) => favs.set((l) => l.filter((k) => k !== key))

export const toggleFav = (key: FavKey) => (favs.get().includes(key) ? unpin(key) : pin(key))

/** Keep only those that still exist */
export const keepFavs = (keys: FavKey[]) => favs.set((l) => (l.every((k) => keys.includes(k)) ? l : l.filter((k) => keys.includes(k))))
