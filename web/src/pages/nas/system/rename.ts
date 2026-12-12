import { saveSystem } from '../../../api/system'
import { prompt } from '../../../lib/confirm'
import { hostnameError } from '../../../lib/net'
import { t } from '../../../lib/i18n'

/** Rename host: the device name on the LAN, also shown in the web page and notifications */
export async function renameDevice(name: string) {
  const v = (
    await prompt({
      title: t`Hostname`,
      desc: t`The device name on your local network. Also shown on the web page and in notifications.`,
      label: t`Hostname`,
      value: name,
      confirmText: t`Save`,
      validate: (x) => hostnameError(x.trim()),
    })
  )?.trim()
  if (v && v !== name) void saveSystem('hostname', { value: v }, t`Hostname changed`)
}
