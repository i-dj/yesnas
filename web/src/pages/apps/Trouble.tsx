import { useEffect, useState } from 'react'
import { useEdit } from '../../api/access'
import { fixContainer, fixPerms, fixProject, loadTrouble, type Trouble } from '../../api/docker'
import type { Container, Deploy, Fix } from '../../api/types'
import { Button, Callout } from '../../components/ui'
import { confirm } from '../../lib/confirm'
import { t } from '../../lib/i18n'

const ask = (name: string, fixes: Fix[], confirmText: string, project: boolean) =>
  confirm({
    title: t`Fix settings for ${name}`,
    desc:
      t`Only environment variable names change, values stay the same: ${fixes.map((f) => `${f.from} → ${f.to}`).join(t`, @clause`)}.` +
      (project ? t` A .bak copy of the original Compose file is kept.` : '') +
      t` The new version may upgrade your data, so back up anything important first.`,
    confirmText,
  })

/** Explain why a container won't start; when the log says how to fix it, offer a direct fix */
export function ContainerTrouble({ c, onLogs }: { c: Container; onLogs: () => void }) {
  const edit = useEdit()
  const [tr, setTr] = useState<Trouble | null>(null)
  const [busy, setBusy] = useState(false)
  useEffect(() => {
    let on = true
    setTr(null)
    loadTrouble(c).then(
      (x) => on && setTr(x),
      () => {},
    )
    return () => void (on = false)
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, [c.id, c.exitCode, c.health])
  if (!tr) return null

  const fix = async () => {
    if (!(await ask(c.name, tr.fixes, t`Fix and restart`, !!c.project))) return
    setBusy(true)
    await fixContainer(c, tr.fixes)
    setBusy(false)
  }
  const own = async () => {
    const ok = await confirm({
      title: t`Fix permissions for ${c.name}`,
      desc: `${t`The folders below will be given to its run-as user, then it restarts. Their contents stay the same, and other folders aren't affected.`}\n${tr.dirs.join('\n')}`,
      confirmText: t`Fix and restart`,
    })
    if (!ok) return
    setBusy(true)
    await fixPerms(c, tr.dirs)
    setBusy(false)
  }
  return (
    <Callout tone="bad" title={tr.reason}>
      {tr.lines.length > 0 && <div className="mt-2 max-h-32 overflow-y-auto font-mono text-[11px] leading-4 break-all whitespace-pre-wrap text-mute">{tr.lines.join('\n')}</div>}
      <div className="mt-3 flex gap-2">
        {edit && tr.fixes.length > 0 && (
          <Button size="sm" loading={busy} onClick={fix}>
            {t`Fix and restart`}
          </Button>
        )}
        {edit && tr.dirs.length > 0 && (
          <Button size="sm" loading={busy} onClick={own}>
            {t`Fix permissions`}
          </Button>
        )}
        <Button size="sm" onClick={onLogs}>
          {t`View logs`}
        </Button>
      </div>
    </Callout>
  )
}

/** This sentence at the end of backend errors repeats the title, so drop it */
const BACK = ['. Rolled back to the previous version.', t`. Rolled back to the previous version.`]

/** Reason the last deploy failed, kept until the next deploy */
export function DeployTrouble({ name, d }: { name: string; d: Deploy }) {
  const edit = useEdit()
  const [busy, setBusy] = useState(false)
  if (!d.done || !d.error) return null
  const fixes = d.back ? (d.fixes ?? []) : []
  const fix = async () => {
    if (!(await ask(name, fixes, t`Fix and upgrade`, true))) return
    setBusy(true)
    await fixProject(name)
    setBusy(false)
  }
  return (
    <Callout
      tone={d.back ? 'warn' : 'bad'}
      title={d.back ? t`The new version failed to start and was rolled back` : t`Deployment failed`}
      action={
        edit &&
        fixes.length > 0 && (
          <Button size="sm" loading={busy} onClick={fix}>
            {t`Fix and upgrade`}
          </Button>
        )
      }
    >
      <div className="break-all">{BACK.reduce((e, b) => (e.endsWith(b) ? e.slice(0, -b.length) : e), d.error)}</div>
    </Callout>
  )
}
