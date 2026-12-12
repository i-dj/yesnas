import { engine, setAuto } from '../../api/docker'
import { Toggle } from '../../components/ui'
import { t } from '../../lib/i18n'
import { useStore } from '../../lib/store'

/** Auto-update switch, shared by containers and Compose projects; project is the project the container belongs to */
export function AutoUpdate({ kind, name, path, project }: { kind: 'container' | 'project'; name: string; path: string; project?: string }) {
  const docker = useStore(engine)
  const key = `${kind}:${name}`
  const on = !!docker?.auto.includes(key)
  if (project && docker?.auto.includes(`project:${project}`)) return <span className="text-sub">{t`On, follows the project`}</span>
  return (
    <span className="flex items-center justify-end gap-3">
      {on && <span className="truncate text-xs text-sub">{t`Checks daily at 4:00, rolls back if it won't start`}</span>}
      <Toggle on={on} label={t`Auto-update ${name}`} onChange={(v) => void setAuto(key, path, v)} />
    </span>
  )
}
