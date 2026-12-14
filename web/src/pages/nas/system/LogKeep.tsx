import { useEffect, useState } from 'react'
import { useEdit } from '../../../api/access'
import { SettingRow, SettingsPanel } from '../../../components/Settings'
import { Select } from '../../../components/form'
import { confirm } from '../../../lib/confirm'
import { attempt, request } from '../../../lib/http'
import { t } from '../../../lib/i18n'

type Keep = { days: number; choices: number[] }
const PATH = '/api/v1/events/retention'

/** How many days logs are kept; shortening deletes the older ones right away, so it asks first */
export function LogKeep() {
  const full = useEdit(3)
  const [keep, setKeep] = useState<Keep | null>(null)
  useEffect(() => void request<Keep>(PATH).then(setKeep, () => {}), [])
  if (!keep) return null
  const change = async (days: number) => {
    if (days < keep.days && !(await confirm({ title: t`Keep logs for only ${days} days?`, desc: t`Logs older than ${days} days will be deleted now.`, confirmText: t`Delete`, danger: true }))) return
    const next = await attempt(request<Keep>(PATH, 'POST', { days }), t`Saved`)
    if (next) setKeep(next)
  }
  return (
    <SettingsPanel title={t`Logs`}>
      <SettingRow title={t`Keep logs for`} desc={t`Older logs are deleted automatically`}>
        <Select
          size="sm"
          label={t`Keep logs for`}
          disabled={!full}
          value={String(keep.days)}
          onChange={(d) => void change(+d)}
          options={keep.choices.map((n) => ({ id: String(n), name: t`${n} days` }))}
          className="w-28"
        />
      </SettingRow>
    </SettingsPanel>
  )
}
