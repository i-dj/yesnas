import type { Sharing } from '../../api/sharing'
import { Icon } from '../../components/Icon'
import { ICON } from '../../components/icons'
import { copyText } from '../../lib/copy'
import { t } from '../../lib/i18n'

type Device = 'mac' | 'win' | 'phone' | 'linux'
const ua = navigator.userAgent
export const HERE: Device = /iPhone|iPad|Android/.test(ua) || (/Mac/.test(ua) && navigator.maxTouchPoints > 1) ? 'phone' : /Windows/.test(ua) ? 'win' : /Mac/.test(ua) ? 'mac' : 'linux'

/** LAN address; use the one in the URL when the NAS does not report one */
export const server = (s: Sharing) => s.addr || location.hostname
/** SMB address, written for the device in use: Windows is \\address\name, others use smb:// */
export const smbAddress = (s: Sharing, name = '', device = HERE) => (device === 'win' ? `\\\\${server(s)}${name && `\\${name}`}` : `smb://${server(s)}${name && `/${name}`}`)
/** Chinese characters and spaces in the URL must be encoded for Finder to recognize it */
export const copyAddress = (text: string) => void copyText(/^(smb|https?):/.test(text) ? encodeURI(text) : text, t`Address copied`, text)
/** WebDAV uses the same port as this web page; without a name it lists all shares */
export const davAddress = (s: Sharing, name = '') => `${location.protocol}//${server(s)}${location.port && `:${location.port}`}/dav/${name}`
export const nfsAddress = (s: Sharing, path: string) => `${server(s)}:${path}`

/** One address row; click to copy */
export const Address = ({ text }: { text: string }) => (
  <button
    type="button"
    title={t`Copy ${text}`}
    onClick={(e) => {
      e.stopPropagation()
      copyAddress(text)
    }}
    className="group/copy -mx-1.5 flex max-w-[calc(100%+12px)] min-w-0 items-center gap-2 rounded px-1.5 py-0.5 text-left font-mono text-xs text-ink-2 transition-colors hover:bg-tint/[0.06] hover:text-ink"
  >
    <span className="truncate">{text}</span>
    <Icon d={ICON.copy} size={12} stroke={1.8} className="shrink-0 text-mute group-hover/copy:text-ink" />
  </button>
)
