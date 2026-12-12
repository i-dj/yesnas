import { useEffect, useState } from 'react'
import type { Sharing } from '../../api/sharing'
import { Icon } from '../../components/Icon'
import { Field, Input } from '../../components/form'
import { ICON } from '../../components/icons'
import { Dialog, Menu } from '../../components/overlay'
import { Button, CardTitle, DialogActions } from '../../components/ui'
import { confirm } from '../../lib/confirm'
import { copyText } from '../../lib/copy'
import { attempt, request } from '../../lib/http'
import { t } from '../../lib/i18n'
import { GroupChip, PersonPick } from './People'

type Client = { id: string; name: string; redirects: string[]; groups: string[]; users?: number[]; created: number }
type List = { clients: Client[]; issuer: string }
/** Just created or key just changed: the key is shown only this once */
type Made = { name: string; id: string; secret: string }

const API = '/api/v1/oidc/clients'

/** Single sign-on: apps like photo albums sign in with the NAS account */
export function SsoApps({ s }: { s: Sharing }) {
  const [list, setList] = useState<List | null>(null)
  const [editing, setEditing] = useState<Client | 'new' | null>(null)
  const [made, setMade] = useState<Made | null>(null)
  const load = () => void request<List>(API).then(setList, () => setList({ clients: [], issuer: location.origin }))
  useEffect(load, [])

  const groupName = (id: string) => s.groups.find((g) => g.id === id)?.name ?? id
  const who = (c: Client) => [...c.groups.map(groupName), ...(c.users ?? []).map((id) => s.users.find((u) => u.id === id)?.name ?? '')].filter(Boolean).join(t`, `) || t`All users`
  const renew = async (c: Client) => {
    if (!(await confirm({ title: t`Regenerate the secret for ${c.name}?`, desc: t`The old secret stops working right away. Enter the new one in the app.`, confirmText: t`Regenerate` }))) return
    const r = await attempt(request<{ secret: string }>(`${API}/${c.id}/secret`, 'POST'))
    if (r) setMade({ name: c.name, id: c.id, secret: r.secret })
  }
  const remove = async (c: Client) => {
    if (!(await confirm({ title: t`Delete ${c.name}?`, desc: t`This app won't be able to sign in with NAS accounts anymore.`, confirmText: t`Delete`, danger: true }))) return
    if (await attempt(request(`${API}/${c.id}`, 'DELETE'), t`${c.name} deleted`)) load()
  }

  return (
    <section className="card">
      <CardTitle title={t`Single sign-on`} meta={list ? t`${list.clients.length} apps` : null}>
        <Button size="sm" icon={ICON.plus} onClick={() => setEditing('new')}>
          {t`Add app`}
        </Button>
      </CardTitle>
      {list && !list.clients.length && (
        <p className="px-5 py-6 text-[13px] text-sub">{t`Apps such as photo libraries can use OpenID Connect to sign in with NAS accounts, so nobody needs a separate account.`}</p>
      )}
      {list?.clients.map((c) => (
        <div key={c.id} onClick={() => setEditing(c)} className="flex h-13 cursor-pointer items-center gap-3 border-t border-edge px-5 transition-colors first:border-t-0 hover:bg-tint/[0.025]">
          <Icon d={ICON.lock} size={15} stroke={1.7} className="shrink-0 text-sub" />
          <span className="shrink-0 text-sm">{c.name}</span>
          <span className="min-w-0 flex-1 truncate text-xs text-mute">{who(c)}</span>
          <span onClick={(e) => e.stopPropagation()}>
            <Menu
              label={t`More actions for ${c.name}`}
              items={[
                { label: t`Edit`, icon: ICON.edit, onSelect: () => setEditing(c) },
                { label: t`Regenerate secret`, icon: ICON.refresh, onSelect: () => void renew(c) },
                { label: t`Delete`, icon: ICON.trash, danger: true, onSelect: () => void remove(c) },
              ]}
            />
          </span>
        </div>
      ))}
      {editing && (
        <AppDialog
          key={editing === 'new' ? 'new' : editing.id}
          s={s}
          app={editing}
          onClose={() => setEditing(null)}
          onSaved={(m) => {
            setEditing(null)
            load()
            if (m) setMade(m)
          }}
        />
      )}
      <MadeDialog made={made} issuer={list?.issuer ?? location.origin} onClose={() => setMade(null)} />
    </section>
  )
}

/** Remounted on every open, the form is filled from app */
function AppDialog({ s, app, onClose, onSaved }: { s: Sharing; app: Client | 'new'; onClose: () => void; onSaved: (m?: Made) => void }) {
  const [f, setF] = useState(() =>
    app === 'new' ? { name: '', redirects: '', groups: [] as string[], users: [] as number[] } : { name: app.name, redirects: app.redirects.join('\n'), groups: app.groups, users: app.users ?? [] },
  )
  const [tried, setTried] = useState(false)
  const [busy, setBusy] = useState(false)
  const isNew = app === 'new'
  // Admins are always allowed; people in selected groups follow the group, no need to pick them separately
  const picked = f.groups.length + f.users.length > 0
  const people = [...s.users]
    .sort((a, b) => Number(b.role === 'admin') - Number(a.role === 'admin'))
    .map((u) => {
      const via = s.groups.find((g) => f.groups.includes(g.id) && g.members.includes(u.id))
      const note = u.role === 'admin' ? t`Admin` : via ? t`${via.name} group` : undefined
      return { user: u, note, on: !!note || f.users.includes(u.id) }
    })
  const redirects = f.redirects
    .split('\n')
    .map((x) => x.trim())
    .filter(Boolean)
  const err = { name: f.name.trim() ? '' : t`Enter a name`, redirects: redirects.length ? '' : t`Enter a redirect URI` }
  const submit = async () => {
    setTried(true)
    if (err.name || err.redirects || busy) return
    setBusy(true)
    const body = { name: f.name.trim(), redirects, groups: f.groups, users: f.users }
    if (isNew) {
      const r = await attempt(request<{ id: string; secret: string }>(API, 'POST', body), t`Added ${body.name}`)
      setBusy(false)
      if (r) onSaved({ name: body.name, ...r })
    } else {
      const ok = await attempt(request(`${API}/${app.id}`, 'PUT', body), t`Saved`)
      setBusy(false)
      if (ok) onSaved()
    }
  }
  return (
    <Dialog
      open
      onClose={onClose}
      title={app === 'new' ? t`Add app` : t`Edit ${app.name}`}
      footer={
        <DialogActions onCancel={onClose} form="sso-form" loading={busy}>
          {isNew ? t`Add` : t`Save`}
        </DialogActions>
      }
    >
      <form
        id="sso-form"
        className="space-y-5"
        onSubmit={(e) => {
          e.preventDefault()
          void submit()
        }}
      >
        <Field label={t`Name`} error={tried && err.name}>
          {(id) => <Input id={id} value={f.name} onChange={(e) => setF({ ...f, name: e.target.value })} placeholder={t`e.g. Photos`} invalid={tried && !!err.name} autoComplete="off" />}
        </Field>
        <Field label={t`Redirect URIs`} hint={t`One per line. You'll find them in the app's single sign-on settings`} error={tried && err.redirects}>
          {(id) => (
            <textarea
              id={id}
              rows={3}
              value={f.redirects}
              onChange={(e) => setF({ ...f, redirects: e.target.value })}
              placeholder={'https://' + t`photos.example.com` + '/auth/login\napp.immich:///oauth-callback'}
              spellCheck={false}
              className="field h-auto resize-none py-2 font-mono text-[13px] leading-5"
            />
          )}
        </Field>
        <div>
          <div className="mb-3 flex items-baseline justify-between gap-3">
            <span className="text-[13px] font-medium">{t`Who can sign in`}</span>
            <span className="text-xs text-mute">{picked ? t`${people.filter((p) => p.on).length} people can sign in` : t`Everyone, if none are selected`}</span>
          </div>
          {s.groups.length > 0 && (
            <div className="mb-3 flex flex-wrap gap-2">
              {s.groups.map((g) => (
                <GroupChip
                  key={g.id}
                  group={g}
                  count={g.members.length}
                  on={f.groups.includes(g.id)}
                  onChange={(on) => setF({ ...f, groups: on ? [...f.groups, g.id] : f.groups.filter((x) => x !== g.id) })}
                />
              ))}
            </div>
          )}
          <div className="flex flex-wrap gap-x-2 gap-y-1">
            {people.map((p) => (
              <PersonPick
                key={p.user.id}
                user={p.user}
                on={p.on}
                disabled={!!p.note}
                note={p.note}
                onChange={(on) => setF({ ...f, users: on ? [...f.users, p.user.id] : f.users.filter((x) => x !== p.user.id) })}
              />
            ))}
          </div>
        </div>
      </form>
    </Dialog>
  )
}

/** The three items to fill into the app; the key is shown only this once */
function MadeDialog({ made, issuer, onClose }: { made: Made | null; issuer: string; onClose: () => void }) {
  const rows = made
    ? [
        { name: t`Issuer URL`, value: issuer },
        { name: t`Client ID`, value: made.id },
        { name: t`Client secret`, value: made.secret },
      ]
    : []
  return (
    <Dialog
      open={!!made}
      onClose={onClose}
      title={t`Enter these in ${made?.name ?? ''}`}
      desc={t`The secret is shown only once. If you lose it, you can regenerate it.`}
      footer={
        <Button variant="primary" onClick={onClose}>
          {t`Done`}
        </Button>
      }
    >
      <div className="rounded-lg border border-edge">
        {rows.map((r) => (
          <div key={r.name} className="flex h-13 items-center gap-3 border-t border-edge pr-1.5 pl-3.5 first:border-t-0">
            <span className="w-20 shrink-0 text-[13px] text-sub">{r.name}</span>
            <span className="min-w-0 flex-1 truncate font-mono text-[13px]">{r.value}</span>
            <Button size="sm" variant="ghost" icon={ICON.copy} onClick={() => void copyText(r.value, t`${r.name} copied`, '')}>
              {t`Copy`}
            </Button>
          </div>
        ))}
      </div>
    </Dialog>
  )
}
