import { request } from '../lib/http'
import { useStore } from '../lib/store'
import { webApps } from './webapps'

// The Photos app's own settings. YesNAS passes these on to the app for the signed-in user (see internal/webapps/manage.go)

/** The Photos app, when it is set up and lets YesNAS change its settings */
export const usePhotos = () => useStore(webApps).find((a) => a.id === 'photos' && a.canImport)

const call = <T>(path: string, method?: string, body?: unknown) => request<T>(`/api/v1/webapps/photos/api/${path}`, method, body)

/** A folder on its way to host_path; files_total is 0 until they are counted, and error is why it stopped by itself */
export type Move = { from: string; files: number; files_total: number; bytes: number; bytes_total: number; paused: boolean; error: string }
/** A folder whose photos one user sees in Photos; auto: their own photos folder, which can only be paused */
export type Source = {
  id: string
  host_path: string
  label: string
  enabled: boolean
  read_only: boolean
  last_scan_at: string | null
  last_error: string
  /** Photos and videos together */
  photos: number
  /** An older Photos app doesn't tell these two */
  videos?: number
  bytes?: number
  auto: boolean
  move: Move | null
}
export const listSources = () => call<Source[]>('sources')
export const addSource = (path: string, label = '') => call<Source>('sources', 'POST', { path, label })
export const pauseSource = (id: string, enabled: boolean) => call<Source>(`sources/${id}`, 'PATCH', { enabled })
export const removeSource = (id: string) => call(`sources/${id}`, 'DELETE')
/** Moves the folder into another one, in the background */
export const moveSource = (id: string, path: string) => call<Source>(`sources/${id}/move`, 'POST', { path })
export const pauseMove = (id: string, move_paused: boolean) => call<Source>(`sources/${id}`, 'PATCH', { move_paused })
/** Files that were not moved yet stay behind, as a photo folder of their own */
export const stopMove = (id: string) => call<Source>(`sources/${id}/move`, 'DELETE')
export const scanSource = (id: string) => call(`sources/${id}/scan`, 'POST')

export type Setting = {
  key: string
  label: string
  description: string
  kind: 'path' | 'choice' | 'text'
  choices?: { value: string; label: string; hint?: string }[]
  value: unknown
  is_default: boolean
}
/** Not the network, which is YesNAS's own, nor the upload folder, a path inside the app that says nothing here */
export const listSettings = () => call<Setting[]>('settings').then((l) => l.filter((s) => !s.key.startsWith('net.') && s.key !== 'storage.upload_dir'))
export const saveSetting = (key: string, value: unknown) => call(`settings/${key}`, 'PUT', value)
export const resetSetting = (key: string) => call(`settings/${key}`, 'DELETE')

/** How much is done at once */
export type Work = { workers: number }
/** faces is how far looking for faces got, and how many a minute lately (0 when not known); missing in an app that can't stop it */
export type Perf = { settings: Work; workers_auto: number; workers_max: number; faces?: { done: number; left: number; pace?: number } | null }
export const loadPerf = () => call<Perf>('perf')
export const savePerf = (change: Work) => call<Perf>('perf', 'PUT', change)
