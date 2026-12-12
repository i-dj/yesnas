import { act, type Action, type Target } from '../../api/docker'
import type { Container } from '../../api/types'
import { confirm } from '../../lib/confirm'
import { t } from '../../lib/i18n'

export const targetOf = (c: Container): Target => ({ kind: 'containers', id: c.id, name: c.name })
export const projectTarget = (name: string): Target => ({ kind: 'projects', id: name, name })

/** Stop and restart interrupt the service, so confirm first; start runs directly */
export async function run(target: Target, action: Action) {
  if (action !== 'start') {
    const word = action === 'stop' ? t`Stop` : t`Restart`
    const own = /^yesnas(-postgres)?$/.test(target.name)
    const desc = own
      ? t`This is YesNAS's own database. While it's stopped, history charts and system activity won't be saved.`
      : target.kind === 'projects'
        ? action === 'stop'
          ? t`All containers in the project will stop. Data is kept.`
          : t`All containers in the project will be briefly interrupted.`
        : action === 'stop'
          ? t`The container will stop. Data is kept.`
          : t`The container will be briefly interrupted.`
    if (!(await confirm({ title: action === 'stop' ? t`Stop ${target.name}?` : t`Restart ${target.name}?`, desc, confirmText: word, danger: own }))) return
  }
  await act(target, action)
}
