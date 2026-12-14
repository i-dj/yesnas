import { change, deploy, isUp, loadLeftovers, openWeb, pending, pendingOf, SELF, updateContainer, webPort } from '../../api/docker'
import { containers, deploys } from '../../api/live'
import type { Container, Project } from '../../api/types'
import { ICON } from '../../components/icons'
import type { MenuItem } from '../../components/overlay'
import { choose } from '../../lib/confirm'
import { copyText } from '../../lib/copy'
import { t } from '../../lib/i18n'
import { navigate } from '../../lib/router'
import { toast } from '../../lib/toast'
import { projectTarget, run, targetOf } from './actions'

/** First see what can be deleted together, then confirm */
async function removeWith(path: string, name: string, desc: string, project = false) {
  const left = await loadLeftovers(path).catch((e: Error) => void toast.error(t`Something went wrong`, { desc: e.message }))
  if (!left) return
  const data = [...left.dirs.map((d) => t`Folder ${d}`), ...left.volumes.map((v) => (/^[0-9a-f]{64}$/.test(v) ? t`Anonymous volume ${v.slice(0, 12)}` : t`Volume ${v}`))]
  const picked = await choose({
    title: project ? t`Delete project ${name}?` : t`Delete container ${name}?`,
    desc,
    confirmText: t`Delete`,
    danger: true,
    requireText: name,
    options: [
      {
        id: 'data',
        label: t`Also delete data`,
        disabled: !data.length,
        hint: data.length ? `${data.join('\n')}\n${t`Everything in it will be deleted and can't be recovered.`}` : t`No data used only by it`,
      },
      ...(project ? [] : [{ id: 'network', label: t`Also delete networks`, disabled: !left.networks.length, hint: left.networks.join(t`, `) || t`No networks used only by it` }]),
      {
        id: 'image',
        label: left.images.length > 1 ? t`Also delete images` : t`Also delete image`,
        disabled: !left.images.length,
        hint: left.images.length ? `${left.images.join(t`, `)}\n${t`Download it again to use it later.`}` : t`Other containers still use its image`,
      },
    ],
  })
  if (!picked) return
  const query = picked.map((k) => `${k}=1`).join('&')
  await change('DELETE', path + (query && `?${query}`), undefined, project ? t`Deleted project ${name}` : t`Deleted container ${name}`)
}

/** compact: actions that already have buttons in the details drawer are not repeated */
export function containerMenu(c: Container, onShell: () => void, onEdit: () => void, compact = false): MenuItem[] {
  const busy = !!pendingOf(pending.get(), c)
  const own = c.project === SELF
  const port = webPort(c)
  return [
    ...(compact
      ? []
      : ([
          { label: t`Edit settings`, icon: ICON.edit, disabled: busy || own, onSelect: onEdit },
          { label: t`Open Terminal`, icon: ICON.terminal, disabled: c.state !== 'running', onSelect: onShell },
          ...(port ? [{ label: t`Open web UI`, icon: ICON.external, onSelect: () => openWeb(port) }] : []),
          { divider: true },
        ] as MenuItem[])),
    { label: t`Restart`, icon: ICON.refresh, disabled: busy || !isUp(c), onSelect: () => run(targetOf(c), 'restart') },
    { label: t`Update image`, icon: ICON.download, disabled: busy || own, onSelect: async () => void ((await updateContainer(c)) && navigate(`#/apps?tab=containers&id=${c.id}`)) },
    { label: t`Copy container ID`, icon: ICON.copy, onSelect: () => copyText(c.id.slice(0, 12), t`Container ID copied`) },
    { divider: true },
    {
      label: own ? t`Delete (system database)` : t`Delete container`,
      icon: ICON.trash,
      danger: true,
      disabled: busy || own,
      onSelect: () =>
        removeWith(
          `containers/${c.id}`,
          c.name,
          c.project
            ? t`This container belongs to the Compose project ${c.project} and will be recreated when the project is redeployed.`
            : t`The container will be stopped and removed. This can't be undone.`,
        ),
    },
  ]
}

/** Compose project menu, shared by list rows and the details drawer */
export function projectMenu(p: Project, onEdit: (name: string) => void, compact = false): MenuItem[] {
  const cs = (containers.get() ?? []).filter((c) => c.project === p.name)
  const d = deploys.get()[p.name]
  const busy = !!pending.get()[p.name] || (!!d && !d.done)
  const up = cs.some(isUp)
  return [
    ...(compact
      ? []
      : ([
          { label: t`Edit Compose file`, icon: ICON.edit, disabled: busy || !!p.reason, onSelect: () => onEdit(p.name) },
          // A partly running project can also start the rest
          ...(up && !cs.every(isUp) ? [{ label: t`Start all services`, icon: ICON.play, disabled: busy, onSelect: () => run(projectTarget(p.name), 'start') }] : []),
          { label: t`Restart all services`, icon: ICON.refresh, disabled: busy || !up, onSelect: () => run(projectTarget(p.name), 'restart') },
        ] as MenuItem[])),
    { label: t`Pull and redeploy`, icon: ICON.download, disabled: busy || !!p.reason, onSelect: () => deploy(p.name, '', true) },
    { label: t`Copy project path`, icon: ICON.copy, disabled: !p.dir, onSelect: () => copyText(p.dir, t`Path copied`) },
    { divider: true },
    {
      label: p.name === SELF ? t`Delete (system database)` : t`Delete project`,
      icon: ICON.trash,
      danger: true,
      disabled: busy || p.name === SELF,
      onSelect: () => removeWith(`projects/${encodeURIComponent(p.name)}`, p.name, t`The project's containers and networks will be removed. This can't be undone.`, true),
    },
  ]
}
