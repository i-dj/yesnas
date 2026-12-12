import type { Volume } from '../../api/types'
import { backupOnly, mountAction, type NetMount } from '../../api/mounts'
import { ICON } from '../../components/icons'
import type { MenuItem } from '../../components/overlay'
import { confirm } from '../../lib/confirm'
import { copyText } from '../../lib/copy'
import { t } from '../../lib/i18n'

export const NET_STATUS = { on: { tone: 'ok' as const, text: t`Connected` }, off: { tone: 'mute' as const, text: t`Disconnected` }, error: { tone: 'bad' as const, text: t`Couldn't connect` } }

export const netStatus = (m: NetMount) => (backupOnly(m) ? { tone: 'ok' as const, text: t`Backup only` } : NET_STATUS[m.status])
export const linkWord = (m: NetMount) => (backupOnly(m) ? t`Mount` : m.status === 'off' ? t`Connect` : t`Disconnect`)

export const switchMount = (m: NetMount) => mountAction(m.status === 'off' ? 'on' : 'off', { id: m.id, name: m.name }, m.status === 'off' ? t`Connected to ${m.name}` : t`Disconnected from ${m.name}`)

/** Network storage menu: shared by the card's ⋯, right-click and details */
export const mountItems = (m: NetMount, onEdit: () => void): MenuItem[] => [
  { label: t`Edit`, icon: ICON.edit, onSelect: onEdit },
  { label: linkWord(m), icon: m.status === 'off' ? ICON.link : ICON.stop, onSelect: () => void switchMount(m) },
  ...(backupOnly(m) ? [] : [{ label: t`Copy mount path`, icon: ICON.copy, onSelect: () => copyText(m.mount, t`Path copied`) }]),
  { divider: true },
  {
    label: t`Remove`,
    icon: ICON.trash,
    danger: true,
    onSelect: async () => {
      if (
        await confirm({
          title: t`Remove ${m.name}?`,
          desc: backupOnly(m)
            ? t`Backup tasks that use it will fail. Backed-up data won't be deleted.`
            : t`${m.mount} will be unmounted from this NAS. Remote files won't be deleted. Containers using this path will lose access.`,
          confirmText: t`Remove`,
          danger: true,
        })
      )
        void mountAction('remove', { id: m.id, name: m.name }, t`Removed ${m.name}`, t`Remote files aren't affected`)
    },
  },
]

export const netKind = (v: Volume) => (v.fs.startsWith('nfs') ? 'NFS' : v.fs === 'cifs' || v.fs === 'smb3' ? 'SMB' : v.fs)
