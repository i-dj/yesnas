import { useRef, useSyncExternalStore } from 'react'

export type Store<T> = {
  get: () => T
  set: (next: T | ((prev: T) => T)) => void
  subscribe: (fn: () => void) => () => void
}

/** Minimal global state: module-level singleton + useSyncExternalStore subscription */
export function createStore<T>(initial: T): Store<T> {
  let state = initial
  const subs = new Set<() => void>()
  return {
    get: () => state,
    set(next) {
      const value = typeof next === 'function' ? (next as (prev: T) => T)(state) : next
      // don't notify when nothing changed, so subscribers don't re-render
      if (Object.is(value, state)) return
      state = value
      subs.forEach((fn) => fn())
    },
    subscribe(fn) {
      subs.add(fn)
      return () => subs.delete(fn)
    },
  }
}

/** Subscribe to the whole store (compute derived values in the component, to avoid returning a new reference and re-rendering) */
export function useStore<T>(store: Store<T>): T {
  return useSyncExternalStore(store.subscribe, store.get, store.get)
}

/** Shallow compare: arrays item by item, objects field by field; fields in skip aren't compared */
function shallow(a: unknown, b: unknown, skip: readonly string[] = []): boolean {
  if (Object.is(a, b)) return true
  if (typeof a !== 'object' || typeof b !== 'object' || !a || !b) return false
  const x = a as Record<string, unknown>
  const y = b as Record<string, unknown>
  const keys = Object.keys(x)
  return keys.length === Object.keys(y).length && keys.every((k) => skip.includes(k) || (k in y && Object.is(x[k], y[k])))
}

/** Subscribe to part of the store: no re-render if the select result is unchanged (shallow compare by default) */
export function useSelect<T, R>(store: Store<T>, select: (state: T) => R, equal: (a: R, b: R) => boolean = shallow): R {
  const last = useRef<{ v: R } | null>(null)
  const get = () => {
    const v = select(store.get())
    if (!last.current || !equal(last.current.v, v)) last.current = { v }
    return last.current.v
  }
  return useSyncExternalStore(store.subscribe, get, get)
}

let seq = 0
export const uid = (prefix = 'id') => `${prefix}-${Date.now().toString(36)}-${(seq++).toString(36)}`

export const sleep = (ms: number) => new Promise((r) => setTimeout(r, ms))
