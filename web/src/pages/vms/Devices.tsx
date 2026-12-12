import { useState } from 'react'
import { loadDevices, vmCall, type HostDevice, type Vm, type VmDevice } from '../../api/vms'
import { Icon } from '../../components/Icon'
import { ICON } from '../../components/icons'
import { Dialog } from '../../components/overlay'
import { Blank, List } from '../../components/ui'
import { confirm } from '../../lib/confirm'
import { usePoll } from '../../lib/hooks'
import { t } from '../../lib/i18n'

export const DEVICE: Record<VmDevice['kind'], { label: string; icon: string }> = {
  usb: { label: t`USB device`, icon: ICON.link },
  gpu: { label: t`Graphics card`, icon: ICON.monitor },
  disk: { label: t`Drives`, icon: ICON.disk },
  net: { label: t`Network adapter`, icon: ICON.globe },
  audio: { label: t`Sound card`, icon: ICON.bolt },
  other: { label: t`Other device`, icon: ICON.bolt },
}
export const isPci = (d: VmDevice) => d.id.startsWith('pci:')
const LOSES: Partial<Record<VmDevice['kind'], string>> = {
  disk: t`The VM can read and write the entire drive. Existing data on it may be erased.`,
  gpu: t`While the VM is on, displays connected to the NAS go dark and apps can't use it for transcoding.`,
  net: t`While the VM is on, the NAS can't use this network adapter.`,
}

export function AddDeviceDialog({ vm: v, open, onClose }: { vm: Vm; open: boolean; onClose: () => void }) {
  const [list, setList] = useState<HostDevice[] | null>(null)
  const [error, setError] = useState('')
  // Look again every few seconds, so a plugged-in USB device appears automatically
  const load = () =>
    loadDevices().then(
      (l) => (setList(l), setError('')),
      (e: Error) => setError(e.message),
    )
  usePoll(load, open ? 3000 : 0)
  const off = v.state === 'stopped'
  const live = v.snapshots.some((s) => s.live)
  const why = (d: HostDevice) => d.busy || (isPci(d) && !off ? t`Shut down first` : isPci(d) && live ? t`Delete snapshots that include memory first` : '')
  const add = async (d: HostDevice) => {
    const loses = isPci(d) && LOSES[d.kind]
    if (
      loses &&
      !(await confirm({ title: t`Pass through the ${DEVICE[d.kind].label}?`, desc: t`${d.name}. ${loses} It returns to the NAS when the VM shuts down.`, confirmText: t`Pass through`, danger: true }))
    )
      return
    if (await vmCall(`${v.id}/attach`, { dev: d.id }, isPci(d) ? t`Added. Takes effect on next start.` : t`Added`)) onClose()
  }
  const rows = (pci: boolean) => (list ?? []).filter((d) => isPci(d) === pci).sort((a, b) => +!!a.busy - +!!b.busy)
  return (
    <Dialog open={open} onClose={onClose} title={t`Add passthrough device`} desc={t`The VM uses the device directly. The NAS can't use it in the meantime.`}>
      {!list ? (
        <p className="py-8 text-center text-sm text-sub">{error || t`Searching…`}</p>
      ) : (
        <div className="space-y-5">
          {[
            { title: t`USB device`, hint: t`Add or remove anytime. Reconnects automatically when replugged.`, items: rows(false), none: t`No USB devices connected` },
            {
              title: t`Graphics cards, drives and network adapters`,
              hint: t`Add while the VM is off. Afterward, snapshots can only be taken while it's off.`,
              items: rows(true),
              none: t`No devices available for passthrough, or VT-d is off in the BIOS`,
            },
          ].map((g) => (
            <section key={g.title}>
              <h3 className="text-sm font-medium">{g.title}</h3>
              <p className="mt-0.5 mb-2.5 text-xs text-sub">{g.hint}</p>
              {g.items.length === 0 ? (
                <Blank>{g.none}</Blank>
              ) : (
                <List>
                  {g.items.map((d) => {
                    const no = why(d)
                    return (
                      <li key={d.id}>
                        <button
                          type="button"
                          disabled={!!no}
                          onClick={() => void add(d)}
                          className="flex w-full items-center gap-3 px-3.5 py-2.5 text-left transition-colors hover:bg-hover disabled:pointer-events-none disabled:opacity-45"
                        >
                          <Icon d={DEVICE[d.kind].icon} size={15} stroke={1.7} className="shrink-0 text-sub" />
                          <span className="min-w-0 flex-1">
                            <span className="block truncate text-sm">{d.name || DEVICE[d.kind].label}</span>
                            <span className="block text-[11px] text-mute">{[isPci(d) && DEVICE[d.kind].label, no || (!isPci(d) && d.id.slice(4).split('/')[0])].filter(Boolean).join(' · ')}</span>
                          </span>
                          {!no && <Icon d={ICON.plus} size={15} stroke={1.8} className="shrink-0 text-sub" />}
                        </button>
                      </li>
                    )
                  })}
                </List>
              )}
            </section>
          ))}
        </div>
      )}
    </Dialog>
  )
}
