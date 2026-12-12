import { request } from '../lib/http'
import { createStore } from '../lib/store'
import { account } from './auth'
import type { Disk, Pool } from './types'

/** Setup wizard of the USB stick system */
export type Mode = 'disk' | 'memory' | 'usb'
/** install means the system can be installed on this drive, used means it has content and must be erased before use; spare is unused space on the boot USB stick */
export type SetupInfo = { disks: (Disk & { install: boolean; used: boolean })[]; pools: Pool[]; parts: Disk[]; usb: boolean; spare: number; mem: number }
export type Choice = { mode: Mode; disk?: string; where?: 'stick' | 'pool' | 'new'; pool?: string; name?: string; level?: string; disks?: string[] }
export type SetupJob = { mode: Mode; steps: string[]; step: number; pct: number; done: boolean; error?: string }

/** The wizard is open: after creating the admin the user is already signed in but should stay in the wizard; closed means chose to try it first */
export const wizard = createStore<'' | 'open' | 'closed'>('')

/** Once accounts exist, only an admin can view */
export const setupInfo = () => request<SetupInfo>(account.get()?.name ? '/api/v1/setup/info' : '/api/v1/auth/wizard')
export const startSetup = (c: Choice) => request('/api/v1/setup', 'POST', c)
export const setupJob = () => request<SetupJob>('/api/v1/setup')
export const rebootNow = () => request('/api/v1/system/reboot', 'POST', {})

/** Set the time zone to match the computer in use, before the system saves it; if it fails, ignore it, it can be changed later in settings */
export const sameZone = () => request('/api/v1/system/timezone', 'POST', { value: Intl.DateTimeFormat().resolvedOptions().timeZone }).catch(() => {})
