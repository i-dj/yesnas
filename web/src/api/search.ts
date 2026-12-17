import type { When } from './types'
import { attempt, request } from '../lib/http'
import { createStore } from '../lib/store'
import type { Entry } from './files'

/** text is the matched text in the file with surrounding context */
export type Hit = { path: string; name: string; dir: boolean; size: number; modified: number; text?: string }
export const entryOf = (h: Hit): Entry => ({ path: h.path, name: h.name, dir: h.dir, size: h.size, items: -1, modified: h.modified, shared: false, starred: false })

export const findFiles = (q: string) => request<{ names: Hit[]; texts: Hit[] }>(`/api/v1/search?q=${encodeURIComponent(q)}`)
/** Search by image; waiting means the model is still loading */
export const findLook = (q: string) => request<{ items: Hit[]; waiting: boolean }>(`/api/v1/search/look?q=${encodeURIComponent(q)}`)

type Progress = { state: string; done: number; total: number; error: string }
export type AiModel = { id: string; kind: 'clip' | 'face'; size_mb: number; downloaded: boolean; progress: Progress | null }
export type Ai = {
  state: 'none' | 'stopped' | 'starting' | 'on'
  setup: { busy: boolean; pct: number; step: string; error: string }
  /** What it computes with */ device: string
  /** What the user chose to compute with */ use: 'auto' | 'gpu' | 'cpu'
  /** A graphics card it can use is there */ gpu: boolean
  /** The graphics card model */ card: string
  /** The processor model */ cpu: string
  /** How it is connected, e.g. PCIe 4.0 ×16; empty for built-in graphics */ link: string
  /** Average milliseconds per image on each, once measured */ speed: { gpu?: number; cpu?: number } | null
  /** What to do if the graphics driver isn't installed properly */ hint: string
  driver: Driver | null
  model: string
  /** The face model that goes with it, for apps */ face: string
  off: boolean
  /** Apps look for faces */ faces: boolean
  when: When
  /** Why nothing is being recognized now */ hold: string
  models: AiModel[]
  memory: number
  done: number
  left: number
  /** Items recognized a minute lately, 0 when not known */
  pace: number
  files: number
}

/** Graphics card driver that can be downloaded for recognition; kept is false on a USB-stick system that isn't saved */
export type Driver = { card: 'nvidia' | 'intel'; size: number; kept: boolean; busy: boolean; pct: number; step: string; error: string; done: boolean; restart: boolean }

export const ai = createStore<Ai | null>(null)
export const loadAi = () => request<Ai>('/api/v1/search/ai').then(ai.set, () => {})
export async function installDriver() {
  const ok = !!(await attempt(request('/api/v1/system/gpu', 'POST', {})))
  await loadAi()
  return ok
}
export async function changeModel(id: string, method: 'POST' | 'DELETE') {
  const ok = !!(await attempt(request(`/api/v1/search/ai/models/${id}`, method)))
  await loadAi()
  return ok
}
export async function saveAi(body: { model?: string; off?: boolean; faces?: boolean; when?: When; start?: boolean; use?: 'gpu' | 'cpu' }, done = '') {
  const ok = !!(await attempt(request('/api/v1/search/ai', 'POST', body), done))
  await loadAi()
  return ok
}
