import { usePoll } from '../lib/hooks'
import { attempt, request } from '../lib/http'
import { createStore, useStore } from '../lib/store'

export type AdvisorConfig = { kind: '' | 'claude' | 'openai'; url: string; key: string; saved: boolean; model: string; weekly: boolean; zone: string }
export type Ref = { id: string; kind: 'dir' | 'file' | 'dupes' | 'builds' | 'images' | 'trash' | 'snaps' | 'logs'; path?: string; paths?: string[]; bytes: number }
/** When safe is true it can be cleaned up without worry; otherwise review it first */
export type Advice = { name: string; why: string; safe: boolean; bytes: number; refs: Ref[] }
export type Week = { at: number; by?: 'rules'; title: string; summary: string; points: { level: 'ok' | 'warn' | 'bad'; title: string; text: string; go: string }[] }
type What = 'clean' | 'week'
export type Advisor = {
  config: AdvisorConfig
  busy: Partial<Record<What, boolean>>
  errors: Partial<Record<What, string>>
  clean: { at: number; summary: string; items: Advice[] } | null
  weeks: Week[]
}

const PATH = '/api/v1/advisor'
const advisor = createStore<Advisor | null>(null)
export const loadAdvisor = () => request<Advisor>(PATH).then(advisor.set, () => {})

/** Check every 3 seconds while the AI is thinking */
export function useAdvisor() {
  const a = useStore(advisor)
  usePoll(loadAdvisor, a?.busy.clean || a?.busy.week ? 3000 : 60_000)
  return a
}

export const think = (what: What) => attempt(request(`${PATH}/${what}`, 'POST')).then(loadAdvisor)
export const listModels = (c: AdvisorConfig) => attempt(request<string[]>(`${PATH}/models`, 'POST', c))

export async function saveAdvisor(c: AdvisorConfig | null, done: string, desc?: string) {
  const r = await attempt(c ? request<Advisor>(PATH, 'PUT', c) : request<Advisor>(PATH, 'DELETE'), done, desc)
  if (r) advisor.set(r)
  return !!r
}
