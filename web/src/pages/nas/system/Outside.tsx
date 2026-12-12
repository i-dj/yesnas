import { useEffect, useState } from 'react'
import { loadSecurity, portChoices, security, setOutside, type PortChoice } from '../../../api/security'
import { Input } from '../../../components/form'
import { Dialog } from '../../../components/overlay'
import { SettingRow } from '../../../components/Settings'
import { Button, DialogActions, Toggle } from '../../../components/ui'
import { confirm } from '../../../lib/confirm'
import { useStore } from '../../../lib/store'
import { t } from '../../../lib/i18n'

/** A port reachable from the internet; admin is the admin page and follows when the port changes */
type Entry = { port: number; admin?: boolean }

const named = (e: Entry, choices: PortChoice[]) => (e.admin ? t`YesNAS admin page` : (choices.find((c) => c.port === e.port && !c.admin)?.name ?? t`Other`))

/** Restrict internet access: the switch decides whether to restrict, the row below decides which ports to allow */
export function OutsideRow() {
  const x = useStore(security)
  const [edit, setEdit] = useState(false)
  const [choices, setChoices] = useState<PortChoice[]>([])
  useEffect(() => {
    if (!security.get()) void loadSecurity()
    void portChoices().then(setChoices)
  }, [])
  if (!x) return null
  const entries: Entry[] = [...(x.adminOn && x.admin > 0 ? [{ port: x.admin, admin: true }] : []), ...x.open.filter((p) => !(x.adminOn && p === x.admin)).map((port) => ({ port }))]
  const summary = entries.map((e) => `${named(e, choices)} ${e.port}`).join(t`, `)
  const toggle = async (on: boolean) => {
    const ok =
      !on ||
      (await confirm({
        title: t`Restrict internet access?`,
        desc: entries.length
          ? t`The internet can reach only: ${summary}. Local network and Tailscale aren't affected.`
          : t`No ports are allowed yet, so nothing will be reachable from the internet. Local network and Tailscale aren't affected.`,
        confirmText: t`Restrict`,
      }))
    if (ok) void setOutside(on, x.open)
  }
  return (
    <>
      <SettingRow id="row-outside" title={t`Restrict internet access`} desc={t`When on, the internet can reach only the ports allowed below. Local network and Tailscale aren't affected`}>
        <Toggle on={x.outside} label={t`Restrict internet access`} onChange={(v) => void toggle(v)} />
      </SettingRow>
      <SettingRow title={t`Ports open to the internet`} desc={summary || t`No ports allowed yet`}>
        <Button size="sm" onClick={() => setEdit(true)}>
          {t`Manage`}
        </Button>
      </SettingRow>
      <Ports open={edit} entries={entries} choices={choices} onClose={() => setEdit(false)} />
    </>
  )
}

function Ports({ open, entries, choices, onClose }: { open: boolean; entries: Entry[]; choices: PortChoice[]; onClose: () => void }) {
  const x = useStore(security)
  const [list, setList] = useState<Entry[]>([])
  const [text, setText] = useState('')
  const [was, setWas] = useState(false)
  if (open !== was) {
    setWas(open)
    if (open) {
      setList(entries)
      setText('')
    }
  }
  const has = (c: { port: number; admin?: boolean }) => list.some((e) => (c.admin ? e.admin : !e.admin && e.port === c.port))
  const add = (e: Entry) => !has(e) && setList([...list, e])
  const n = Number(text)
  const bad = text !== '' && (!Number.isInteger(n) || n < 1 || n > 65535)
  const left = choices.filter((c) => !has(c))
  const groups = [...new Set(left.map((c) => c.group))]
  const save = async () => {
    const ports = [...new Set(list.filter((e) => !e.admin).map((e) => e.port))].sort((a, b) => a - b)
    if (
      await setOutside(
        !!x?.outside,
        ports,
        list.some((e) => e.admin),
      )
    )
      onClose()
  }
  return (
    <Dialog
      open={open}
      onClose={onClose}
      title={t`Ports open to the internet`}
      desc={t`When UPnP is on, these ports are also opened on the router automatically.`}
      footer={
        <DialogActions onCancel={onClose} onClick={() => void save()}>
          {t`Save`}
        </DialogActions>
      }
    >
      <div className="divide-y divide-edge rounded-lg border border-edge">
        {list.map((e) => (
          <div key={`${e.admin ? 'a' : ''}${e.port}`} className="flex h-11 items-center gap-3 pr-2 pl-4 text-sm">
            <span className="min-w-0 flex-1 truncate">{named(e, choices)}</span>
            <span className="font-mono text-[13px] text-sub">{e.port}</span>
            <Button size="sm" variant="ghost" onClick={() => setList(list.filter((v) => v !== e))}>
              {t`Remove`}
            </Button>
          </div>
        ))}
        {!list.length && <div className="px-4 py-3 text-sm text-sub">{t`No ports allowed yet`}</div>}
      </div>

      {groups.length > 0 && <div className="mt-5 mb-2 text-xs text-sub">{t`Add`}</div>}
      <div className="grid gap-3">
        {groups.map((g) => (
          <div key={g}>
            <div className="mb-1.5 text-xs text-mute">{g}</div>
            <div className="flex flex-wrap gap-2">
              {left
                .filter((c) => c.group === g)
                .map((c) => (
                  <button
                    key={`${c.admin ? 'a' : ''}${c.port}`}
                    type="button"
                    onClick={() => add({ port: c.port, admin: c.admin })}
                    className="inline-flex h-8 items-center gap-2 rounded-md border border-edge bg-field px-3 text-sm transition-colors hover:border-ink/30"
                  >
                    + {c.name}
                    <span className="font-mono text-xs text-sub">{c.port}</span>
                  </button>
                ))}
            </div>
          </div>
        ))}
      </div>
      <form
        className="mt-4 flex gap-2"
        onSubmit={(e) => {
          e.preventDefault()
          if (!text || bad) return
          add({ port: n })
          setText('')
        }}
      >
        <Input value={text} onChange={(e) => setText(e.target.value.trim())} placeholder={t`Other port, like 8443`} inputMode="numeric" invalid={bad} className="flex-1" />
        <Button type="submit" disabled={!text || bad}>
          {t`Add`}
        </Button>
      </form>
    </Dialog>
  )
}
