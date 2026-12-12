import type { Entry } from '../api/files'
import { createStore, uid } from './store'

/** docked: was minimized; its place at the bottom is kept, and the window grows from and shrinks back to it */
type Preview = { id: string; entry: Entry; state: 'open' | 'min' | 'closed'; docked: boolean }

/** Open and minimized files; kept when switching pages */
export const previews = createStore<Preview[]>([])

const min = (p: Preview): Preview => (p.state === 'open' ? { ...p, state: 'min', docked: true } : p)

/** One already opened is simply restored; only one window at a time, the rest go to the bottom */
export const showPreview = (entry: Entry) =>
  previews.set((list) => {
    const old = list.find((p) => p.entry.path === entry.path && p.state !== 'closed')
    const rest = list.map((p): Preview => (p === old ? { ...p, state: 'open' } : min(p)))
    return old ? rest : [...rest, { id: uid(), entry, state: 'open', docked: false }]
  })

export const minPreviews = () => previews.set((list) => (list.some((p) => p.state === 'open') ? list.map(min) : list))

export const closePreview = (id: string) => {
  previews.set((list) => list.map((p) => (p.id === id ? { ...p, state: 'closed', docked: false } : p)))
  // wait for the exit animation to finish
  setTimeout(() => previews.set((list) => list.filter((p) => p.id !== id)), 400)
}
