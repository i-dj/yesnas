import { disks } from '../../../api/live'
import { SettingRow, SettingsPanel } from '../../../components/Settings'
import { Dot } from '../../../components/ui'
import { useSelect } from '../../../lib/store'
import { soon } from './utils'
import { t } from '../../../lib/i18n'

const note = (s: string) => <span className="text-xs text-mute">{s}</span>

export function PowerSettings() {
  const hdd = useSelect(disks, (l) => l?.disks.some((d) => d.kind === 'HDD'))
  return (
    <SettingsPanel id="sys-power" title={t`Power management`}>
      <SettingRow
        title={
          <span className="flex items-center gap-2">
            <Dot tone="mute" />
            UPS
          </span>
        }
        desc={t`Keeps power on during outages and tells the NAS to shut down safely`}
      >
        {soon}
      </SettingRow>
      <SettingRow title={t`Shut down on power loss`} desc={t`Shuts down safely when UPS battery falls below a set level`}>
        {note(t`Requires a UPS`)}
      </SettingRow>
      <SettingRow title={t`Drive sleep`} desc={t`Spins down after a period of inactivity and wakes when accessed`}>
        {hdd ? soon : note(t`No hard drives, not needed`)}
      </SettingRow>
      <SettingRow title={t`Start after power failure`} desc={t`Starts the NAS automatically when power returns`}>
        {note(t`Set in the motherboard BIOS`)}
      </SettingRow>
    </SettingsPanel>
  )
}
