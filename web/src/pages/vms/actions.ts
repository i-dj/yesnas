import { vmCall, type Vm, type VmInfo, type VmState } from '../../api/vms'
import { ICON } from '../../components/icons'
import { type MenuItem } from '../../components/overlay'
import { confirm } from '../../lib/confirm'
import { DAY, disk as size, dur, HOUR } from '../../lib/format'
import { createStore } from '../../lib/store'
import { t } from '../../lib/i18n'
import { toast } from '../../lib/toast'

/** Which VM's console is being viewed */
export const consoleOf = createStore('')

export const STATE: Record<VmState, { label: string; tone: 'ok' | 'muted' | 'info' | 'warn' }> = {
  running: { label: t`Running`, tone: 'ok' },
  stopped: { label: t`Stopped@vm`, tone: 'muted' },
  paused: { label: t`Paused@vm`, tone: 'warn' },
  preparing: { label: t`Preparing`, tone: 'info' },
  failed: { label: t`Not ready`, tone: 'warn' },
  starting: { label: t`Starting`, tone: 'info' },
  stopping: { label: t`Shutting down`, tone: 'info' },
}
export const busy = (s: VmState) => s === 'starting' || s === 'stopping' || s === 'preparing'
/** Once over a day, add hours: 1 day 4 hours */
export const uptime = (ms: number) => (ms >= DAY && ms % DAY >= HOUR ? t`${dur(ms - (ms % DAY))} ${Math.floor((ms % DAY) / HOUR)} hours` : dur(ms))
export const gb = (mb: number) => `${+(mb / 1024).toFixed(1)} GB`
/** In the shared network QEMU fixes this address for the VM, valid only inside the VM */
export const vmIp = (v: Vm) => v.ip || (v.net === 'nat' ? '10.0.2.15' : '—')
/** IPs of all network cards */
export const allIps = (v: Vm) => [vmIp(v), ...v.nics.map((n) => v.ips?.[n.id])].filter(Boolean).join(' · ')
export const ipLabel = (v: Vm) => (v.net === 'nat' ? t`Internal IP` : t`IP address`)
export const NET = { nat: t`Share the NAS's network`, lan: t`Own IP on local network` }
export const NET_HINT = {
  nat: t`Can reach the internet and the NAS. Other devices can't connect to this VM directly.`,
  lan: t`Gets its own IP from the router. Can reach and be reached by this NAS and other devices.`,
}
export const NET_OPTIONS: { id: Vm['net']; name: string }[] = [
  { id: 'nat', name: NET.nat },
  { id: 'lan', name: NET.lan },
]

/** Selectable core counts and memory; now is the current value, always among them */
const pick = (all: number[], fits: (n: number) => boolean, now: number) => [...new Set([...all.filter(fits), now])].sort((a, b) => a - b)
export const coreOptions = (i: VmInfo | null, now: number) => pick([1, 2, 4, 6, 8], (n) => n <= (i?.cores ?? 1), now).map((n) => ({ id: String(n), name: t`${n} cores` }))
export const ramOptions = (i: VmInfo | null, now: number) =>
  pick([512, 1024, 2048, 3072, 4096, 6144, 8192, 12288, 16384, 32768], (n) => n < (i?.memory ?? 0) - 1024, now).map((n) => ({ id: String(n), name: n < 1024 ? `${n} MB` : gb(n) }))

export const OS_GLYPH: Record<Vm['kind'], string> = {
  windows: 'M4 5.5l7-1v7H4zM13 4.2l7-1.2v8.5h-7zM4 12.5h7v7l-7-1zM13 12.5h7V21l-7-1.2z',
  linux: 'M12 3c-2 0-3 2-3 4.5 0 1.5-.6 2.6-1.6 4C6 13.4 5 15.5 6 17.5c.7 1.4 2.4 2 3.5 1.5.8.6 1.6 1 2.5 1s1.7-.4 2.5-1c1.1.5 2.8-.1 3.5-1.5 1-2-.1-4.1-1.4-6-1-1.4-1.6-2.5-1.6-4C15 5 14 3 12 3z',
}

/** Desktop wallpaper, shared by the card and the console */
export const WALL: Record<Vm['kind'], string> = {
  linux: 'radial-gradient(90% 80% at 85% 5%, #f9803d, transparent 60%), radial-gradient(90% 90% at 10% 100%, #5b2a86, transparent 65%), linear-gradient(150deg, #3b1238, #a3304f)',
  windows: 'radial-gradient(90% 80% at 80% 10%, #6cc7ff, transparent 60%), radial-gradient(90% 90% at 10% 100%, #3730a3, transparent 65%), linear-gradient(150deg, #0b1f4d, #1d5fd1)',
}

/** Hint after changing hardware; if running, a restart is needed to take effect, so it stays longer */
export const added = (v: Vm, what: string) => (v.state === 'stopped' ? what : () => void toast.warn(t`${what}. Restart the VM to apply.`, { duration: 9000 }))

export const SETTLED: VmState[] = ['running', 'paused', 'stopped']
const removable = (v: Vm) => ['stopped', 'preparing', 'failed'].includes(v.state)

export async function snapshot(v: Vm, name = '') {
  toast(t`Taking snapshot…`, { desc: v.state === 'stopped' ? v.name : t`Memory is saved too. The VM pauses briefly.` })
  return vmCall(`${v.id}/snapshot`, { name }, t`Snapshot taken`)
}

export async function restart(v: Vm) {
  if (
    await confirm({
      title: t`Restart ${v.name}?`,
      desc: v.pending ? t`The VM will power off and back on to apply changes. Unsaved data will be lost.` : t`Like pressing the reset button. Unsaved data will be lost.`,
      confirmText: t`Restart`,
    })
  )
    await vmCall(`${v.id}/restart`, {}, t`Restarting…`)
}

export async function stop(v: Vm) {
  if (await confirm({ title: t`Shut down ${v.name}?`, desc: t`The operating system will be asked to shut down normally.`, confirmText: t`Shut down` }))
    await vmCall(`${v.id}/stop`, {}, t`Shutdown signal sent`)
}
export const start = (v: Vm) => vmCall(`${v.id}/${v.state === 'failed' ? 'retry' : v.state === 'paused' ? 'resume' : 'start'}`)
export const preparing = (v: Vm) => (v.import ? t`Importing` : t`Downloading system`)
export const startText = (v: Vm) => (v.state === 'paused' ? t`Resume` : v.state === 'failed' ? (v.import ? t`Import again` : t`Download again`) : t`Start`)

/** Start, shut down, restart and console have buttons next to the menu; details edit directly, do not pass onEdit */
export function vmMenu(v: Vm, onEdit?: () => void): MenuItem[] {
  return [
    { label: t`Pause@vm`, icon: ICON.pause, disabled: v.state !== 'running', onSelect: () => void vmCall(`${v.id}/pause`, {}, t`Paused@vm`) },
    { label: t`Take snapshot`, icon: ICON.camera, disabled: !SETTLED.includes(v.state), onSelect: () => void snapshot(v) },
    ...(onEdit ? [{ label: t`Edit`, icon: ICON.edit, onSelect: onEdit }] : []),
    {
      label: t`Force shut down`,
      icon: ICON.power,
      disabled: ['stopped', 'preparing', 'failed'].includes(v.state),
      onSelect: async () => {
        if (await confirm({ title: t`Force shut down ${v.name}?`, desc: t`Like pulling the plug. Unsaved data will be lost.`, confirmText: t`Force shut down`, danger: true }))
          void vmCall(`${v.id}/kill`, {}, t`Forced to shut down`)
      },
    },
    { divider: true },
    {
      label: t`Delete VM`,
      icon: ICON.trash,
      danger: true,
      disabled: !removable(v),
      hint: removable(v) ? undefined : t`Shut down first`,
      onSelect: async () => {
        if (
          await confirm({
            title: t`Delete ${v.name}?`,
            desc: t`The virtual disk (${size(v.used)} used) and all ${v.snapshots.length} snapshots will be permanently deleted.`,
            confirmText: t`Delete`,
            danger: true,
            requireText: v.name,
          })
        )
          void vmCall(`${v.id}/remove`, {}, t`VM deleted`)
      },
    },
  ]
}

/** Background color of the console window (also the small window in the card) and the three dots at top left */
export const SCREEN_BG = 'bg-[#181b25]'
export const LIGHTS = ['bg-[#ff5f57]', 'bg-[#febc2e]', 'bg-[#28c840]']
/** Black becomes transparent, showing the window's background color; the filter is in the VM page */
export const CLEAR = '[filter:url(#vm-clear)]'

/** Only this small a block at the top left has content, the rest is all black (a text interface just after boot) */
export function inCorner(from: HTMLCanvasElement | HTMLImageElement, part: number) {
  const c = document.createElement('canvas')
  c.width = 320
  c.height = 200
  const g = c.getContext('2d')
  if (!g || !from.width || !from.height) return false
  g.imageSmoothingQuality = 'high'
  g.drawImage(from, 0, 0, 320, 200)
  const px = g.getImageData(0, 0, 320, 200).data
  for (let i = 0; i < px.length; i += 4) if (px[i] + px[i + 1] + px[i + 2] >= 60 && ((i >> 2) % 320 >= 320 * part || (i >> 2) / 320 >= 200 * part)) return false
  return true
}

/** Mostly black background: a text interface. Only it uses CLEAR, a graphical desktop is shown as is. All black can't be told, return blank */
export function isText(from: HTMLCanvasElement | HTMLImageElement, blank = true) {
  const c = document.createElement('canvas')
  c.width = 64
  c.height = 40
  const g = c.getContext('2d')
  if (!g || !from.width || !from.height) return blank
  g.imageSmoothingEnabled = false
  g.drawImage(from, 0, 0, 64, 40)
  const px = g.getImageData(0, 0, 64, 40).data
  let n = 0
  for (let i = 0; i < px.length; i += 4) if (px[i] + px[i + 1] + px[i + 2] < 60) n++
  return n === 64 * 40 ? blank : n > 64 * 40 * 0.5
}
