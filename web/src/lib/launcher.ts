import type { AppId } from './apps'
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
favs.subscribe(() => localStorage.setItem(KEY, JSON.stringify(favs.get())))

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
