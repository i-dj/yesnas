import { ymdhm } from '../../../lib/format'
import type { System } from '../../../api/system'
import { t } from '../../../lib/i18n'

export type Props = { s: System }

export const mono = (s: string) => <span className="font-mono text-[13px] text-ink-2">{s}</span>

/** Features not yet wired up: no fake switch, just say so */
export const soon = <span className="text-xs text-mute">{t`Not available yet`}</span>

export const day = (t: number) => ymdhm(t).slice(0, 10)

/** 2500 → 2.5GbE */
export const speed = (mbps: number) => (!mbps ? '' : mbps >= 1000 ? `${mbps / 1000}GbE` : `${mbps}M`)
