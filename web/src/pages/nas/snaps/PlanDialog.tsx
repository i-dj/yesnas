import { useEffect, useState } from 'react'
import { snapAction, SNAP_EVERY, WEEKDAYS, type SnapPolicy } from '../../../api/snaps'
import { loadSystem, system } from '../../../api/system'
import type { Pool } from '../../../api/types'
import { Select } from '../../../components/form'
import { Dialog } from '../../../components/overlay'
import { SettingGroup, SettingRow } from '../../../components/Settings'
import { DialogActions, Toggle } from '../../../components/ui'
import { cn } from '../../../lib/cn'
import { t } from '../../../lib/i18n'
import { useStore } from '../../../lib/store'

/** Storage pools not yet set up */
export const DEFAULT_POLICY: SnapPolicy = { on: false, every: 'day', at: '03:00', weekday: 1, keep: 30, preSnap: true, browse: false }

const HOURS = Array.from({ length: 24 }, (_, h) => `${String(h).padStart(2, '0')}:00`)

/** When the NAS time zone differs from this computer's, explain what time this is here */
function zoneNote(zone: string, at: string) {
  try {
    const now = new Date()
    const there = new Date(now.toLocaleString('en-US', { timeZone: zone }))
    const here = new Date(now.toLocaleString('en-US'))
    const diff = Math.round((here.getTime() - there.getTime()) / 60_000)
    if (!diff) return ''
    const [h, m] = at.split(':').map(Number)
    const mins = (h * 60 + m + diff + 2880) % 1440
    return t`The NAS time zone is ${zone.replace('Etc/', '')}; ${at} there is ${String(Math.floor(mins / 60)).padStart(2, '0')}:${String(mins % 60).padStart(2, '0')} for you. `
  } catch {
    return ''
  }
}

const KEEPS = [1, 3, 7, 14, 30, 60, 90, 180, 365, 730]
const keepName = (d: number) => (d % 365 === 0 ? t`${d / 365} years` : t`${d} days`)

export function PlanDialog({ pool: p, enabling, policy, onClose }: { pool: Pool | null; enabling: boolean; policy: SnapPolicy; onClose: () => void }) {
  const [f, setF] = useState(DEFAULT_POLICY)
  useEffect(() => {
    if (!p) return
    void loadSystem()
    setF({ ...policy, on: policy.on || enabling, weekday: Math.max(policy.weekday, 1) })
    // Fill in only on open; later refreshes do not overwrite what is being edited
  }, [p?.id])
  const set = (patch: Partial<SnapPolicy>) => setF((x) => ({ ...x, ...patch }))
  const badKeep = !Number.isInteger(f.keep) || f.keep < 1 || f.keep > 3650
  const zone = useStore(system)?.timezone
  const note = zone && f.every !== 'hour' ? zoneNote(zone, f.at) : ''
  return (
    <Dialog
      open={!!p}
      onClose={onClose}
      title={t`Snapshot settings for ${p?.name ?? ''}`}
      footer={
        <DialogActions
          onCancel={onClose}
          disabled={f.on && badKeep}
          onClick={async () =>
            p &&
            (await snapAction(
              'policy',
              { pool: p.id, policy: badKeep ? { ...f, keep: policy.keep } : f },
              f.on && !policy.on ? t`Scheduled snapshots turned on for ${p.name}` : t`Snapshot settings saved`,
            )) &&
            onClose()
          }
        >
          {f.on && !policy.on ? t`Save and turn on` : t`Save`}
        </DialogActions>
      }
    >
      <div className="space-y-6">
        <SettingGroup>
          <SettingRow title={t`Scheduled snapshots`} desc={f.on ? t`Keeps copies automatically so you can recover from mistakes` : t`When off, only manual snapshots are kept`}>
            <Toggle on={f.on} label={t`Scheduled snapshots`} onChange={(on) => set({ on })} />
          </SettingRow>
          {f.on && (
            <>
              <div className="flex min-h-[60px] items-center gap-2 border-t border-edge px-5 py-3">
                <span className="flex-1 text-sm font-medium">{t`Frequency`}</span>
                <Select
                  label={t`Frequency`}
                  size="sm"
                  className="w-[92px]"
                  value={f.every}
                  onChange={(every) => set({ every })}
                  options={(Object.keys(SNAP_EVERY) as SnapPolicy['every'][]).map((k) => ({ id: k, name: SNAP_EVERY[k] }))}
                />
                {f.every === 'week' && (
                  <Select
                    label={t`Day`}
                    size="sm"
                    className="w-[84px]"
                    value={String(f.weekday)}
                    onChange={(d) => set({ weekday: +d })}
                    options={WEEKDAYS.map((name, i) => ({ id: String(i + 1), name }))}
                  />
                )}
                {f.every !== 'hour' && (
                  <Select label={t`Time`} size="sm" className="w-[92px]" value={f.at} onChange={(at) => set({ at })} options={HOURS.includes(f.at) ? HOURS : [f.at, ...HOURS]} mono />
                )}
              </div>
              <div className="flex min-h-[60px] items-center gap-2 border-t border-edge px-5 py-3">
                <span className="flex-1 text-sm font-medium">{t`Keep`}</span>
                <Select
                  label={t`Keep`}
                  size="sm"
                  className="w-[92px]"
                  value={String(f.keep)}
                  onChange={(d) => set({ keep: +d })}
                  options={(KEEPS.includes(f.keep) ? KEEPS : [...KEEPS, f.keep].sort((x, y) => x - y)).map((d) => ({ id: String(d), name: keepName(d) }))}
                />
              </div>
            </>
          )}
        </SettingGroup>
        {f.on && (
          <p className={cn('-mt-3.5 px-1 text-xs leading-5', badKeep ? 'text-red-300' : 'text-sub')}>
            {badKeep
              ? t`Keep 1–3650 days`
              : t`Up to about ${(f.every === 'hour' ? f.keep * 24 : f.every === 'day' ? f.keep : Math.ceil(f.keep / 7)).toLocaleString()} snapshots. Expired ones are deleted automatically, except locked ones.`}
            {note && (
              <span className="block text-orange-300">
                {note}
                <a href="#/nas?tab=system" className="text-accent hover:underline">
                  {t`Change time zone`}
                </a>
              </span>
            )}
          </p>
        )}
        <SettingGroup>
          <SettingRow title={t`Snapshot before restoring`} desc={t`Lets you undo a wrong restore`}>
            <Toggle on={f.preSnap} label={t`Snapshot before restoring`} onChange={(preSnap) => set({ preSnap })} />
          </SettingRow>
          <SettingRow title={t`Browse snapshots in Files`} desc={t`Also available as "Previous Versions" on Windows`}>
            <Toggle on={f.browse} label={t`Browse snapshots in Files`} onChange={(browse) => set({ browse })} />
          </SettingRow>
        </SettingGroup>
      </div>
    </Dialog>
  )
}
