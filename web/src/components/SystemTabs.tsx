import { useCan } from '../api/access'
import { navigate } from '../lib/router'
import { Tabs } from './ui'
import { t } from '../lib/i18n'

const PAGES = { users: '#/nas?tab=users', tasks: '#/tasks', logs: '#/logs', system: '#/nas?tab=system' }

/** Second-level menu under "System"; hidden on phones, which reach it from the menu */
export function SystemTabs({ at }: { at: keyof typeof PAGES }) {
  const can = useCan()
  return (
    <div className="mt-6 max-md:hidden">
      <Tabs
        label={t`System`}
        value={at}
        onChange={(t) => navigate(PAGES[t])}
        items={(
          [
            { id: 'tasks', name: t`Background tasks` },
            { id: 'logs', name: t`Logs` },
            { id: 'users', name: t`Users` },
            { id: 'system', name: t`Settings` },
          ] as { id: keyof typeof PAGES; name: string }[]
        ).filter((t) => t.id !== 'users' || can('admin'))}
      />
    </div>
  )
}
