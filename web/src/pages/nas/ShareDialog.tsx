import { useEffect, useState } from 'react'
import { davAddress, smbAddress } from './Access'
import { change, grantable, groupMembers, listDirs, PERM_NAME, ROLE_NAME, volumeOf, type Ace, type Share, type Sharing } from '../../api/sharing'
import { Icon } from '../../components/Icon'
import { PathInput } from '../../components/PathPicker'
import { Checkbox, Field, Input, More, Segmented } from '../../components/form'
import { ICON } from '../../components/icons'
import { Dialog, Menu, type MenuItem } from '../../components/overlay'
import { DialogActions, IconButton } from '../../components/ui'
import { t } from '../../lib/i18n'

export function ShareDialog({ s, share, onClose }: { s: Sharing; share: Share | 'new' | null; onClose: () => void }) {
  const list = s.shares
  const vols = s.volumes
  const blank = { name: '', path: '', proto: ['SMB'], acl: [{ kind: 'group', id: 'everyone', perm: 'rw' }] as Ace[], hosts: '', recycle: true }
  const [f, setF] = useState(blank)
  const [tried, setTried] = useState(false)
  const [more, setMore] = useState(false)
  const [busy, setBusy] = useState(false)
  const [dirs, setDirs] = useState<string[]>([])
  const isNew = share === 'new'

  useEffect(() => {
    if (!share) return
    setF(share === 'new' ? blank : { name: share.name, path: share.path, proto: share.proto, acl: share.acl, hosts: share.hosts.join(' '), recycle: share.recycle })
    setTried(false)
    setMore(share !== 'new' && share.proto.some((p) => p !== 'SMB'))
  }, [share])

  const self = share && share !== 'new' ? share.id : undefined
  const path = f.path.trim().replace(/\/+$/, '')
  const vol = volumeOf(path, vols)
  const parent = path.slice(0, path.lastIndexOf('/'))
  const base = path.slice(path.lastIndexOf('/') + 1)
  const whole = !!vol && path === vol.path
  // Use the folder name if no name is given
  const name = f.name.trim() || (whole ? vol.name : base)
  const was = share && share !== 'new' ? share.path : ''
  useEffect(() => {
    setDirs([])
    if (!vol || whole || !parent.startsWith(vol.path)) return
    let live = true
    listDirs(parent).then(
      (l) => live && setDirs(l),
      () => {},
    )
    return () => {
      live = false
    }
  }, [parent, vol?.path, whole])
  const exists = !!vol && !whole && dirs.includes(base)
  // While saving it is already in the list, which does not count as a duplicate
  const used = !busy && list.find((s) => s.id !== self && s.path === path)
  const hosts = f.hosts.split(/[\s,\uff0c\u3001]+/).filter(Boolean) // also full-width comma and enumeration comma
  const errors = {
    name: !name
      ? t`Enter a name`
      : !/^[\p{L}\p{N}][\p{L}\p{N} _.-]{0,39}$/u.test(name)
        ? t`Use only letters, numbers, spaces and _ . -`
        : !busy && [...list.filter((x) => x.id !== self), ...s.manual].some((x) => x.name.toLowerCase() === name.toLowerCase())
          ? t`A share with this name already exists`
          : '',
    path:
      !isNew && path === was
        ? ''
        : !path
          ? t`Choose a folder`
          : !vol && !path.startsWith('/')
            ? t`Enter a full path that starts with /`
            : whole && vol.pool === 'system'
              ? t`On the system drive, choose a folder inside it`
              : used
                ? t`This folder is already shared as "${used.name}"`
                : '',
    proto: f.proto.length ? '' : t`Choose at least one protocol`,
    hosts: !f.proto.includes('NFS')
      ? ''
      : !hosts.length
        ? t`Enter the allowed addresses`
        : hosts.every((h) => /^[\da-fA-F.:]+(\/\d{1,3})?$/.test(h))
          ? ''
          : t`For example, 192.168.1.20 or 192.168.1.0/24`,
  }
  const submit = async () => {
    setTried(true)
    if (errors.proto || errors.hosts) setMore(true)
    if (Object.values(errors).some(Boolean) || busy) return
    setBusy(true)
    const ok = await change(
      'POST',
      'shares',
      { id: self ?? '', name, path, proto: f.proto, hosts, acl: f.acl, recycle: f.recycle },
      isNew ? t`Created share "${name}"` : t`Share saved`,
      !isNew ? undefined : f.proto.includes('SMB') ? smbAddress(s, name) : f.proto.includes('WebDAV') ? davAddress(s, name) : undefined,
    )
    setBusy(false)
    if (ok) onClose()
  }
  const pathHint = errors.path
    ? undefined
    : !vol
      ? !isNew && path === was
        ? undefined
        : t`Shares this folder on this machine as it is. It must already exist`
      : whole
        ? t`Shares all of "${vol.name}", including every folder in it`
        : !isNew && path === was
          ? undefined
          : `${exists ? t`Uses the existing folder` : t`Creates this folder in "${vol.name}"`}${isNew ? '' : t`. Files in the old folder won't be moved`}`
  return (
    <Dialog
      open={!!share}
      onClose={onClose}
      title={isNew ? t`New shared folder` : t`Edit share`}
      desc={isNew ? t`Share a folder from a storage pool with other devices over the network.` : undefined}
      footer={
        <DialogActions onCancel={onClose} form="share-form" loading={busy}>
          {isNew ? t`Create` : t`Save`}
        </DialogActions>
      }
    >
      <form
        id="share-form"
        className="space-y-5"
        onSubmit={(e) => {
          e.preventDefault()
          void submit()
        }}
      >
        <Field label={t`Folder`} hint={pathHint} error={(tried || !!path) && errors.path}>
          {(id) => (
            <PathInput
              vols={vols}
              check={(p) => (vols.some((v) => v.pool === 'system' && v.path === p) ? t`On the system drive, choose a folder inside it` : '')}
              id={id}
              title={t`Choose a folder to share`}
              value={f.path}
              placeholder={t`Enter a path, or click Browse`}
              invalid={(tried || !!path) && !!errors.path}
              onChange={(path) => setF({ ...f, path })}
            />
          )}
        </Field>
        <Field label={t`Name`} error={(tried || !!f.name) && errors.name}>
          {(id) => (
            <Input
              id={id}
              value={f.name}
              onChange={(e) => setF({ ...f, name: e.target.value })}
              placeholder={name || t`The name shown on the network`}
              invalid={tried && !!errors.name}
              autoComplete="off"
            />
          )}
        </Field>
        <div>
          <div className="mb-2 flex items-baseline justify-between gap-3">
            <span className="text-[13px] font-medium">{t`Access`}</span>
            <span className="text-xs text-mute">{t`Admins always have access`}</span>
          </div>
          <AclEditor s={s} value={f.acl} onChange={(acl) => setF({ ...f, acl })} />
        </div>
        <More open={more} onChange={setMore}>
          <div>
            <div className="mb-2 text-[13px] font-medium">{t`Protocols`}</div>
            <div className="flex flex-wrap gap-x-6 gap-y-2.5">
              {['SMB', 'NFS', 'WebDAV'].map((p) => (
                <Checkbox key={p} checked={f.proto.includes(p)} onChange={(on) => setF({ ...f, proto: on ? [...f.proto, p] : f.proto.filter((x) => x !== p) })}>
                  {p}
                </Checkbox>
              ))}
            </div>
            {tried && errors.proto && <p className="mt-2 text-xs text-red-300">{errors.proto}</p>}
          </div>
          {f.proto.includes('NFS') && (
            <Field label={t`Addresses allowed over NFS`} hint={t`NFS has no accounts: these devices can read and write regardless of the permissions above`} error={tried && errors.hosts}>
              {(id) => (
                <Input
                  id={id}
                  value={f.hosts}
                  onChange={(e) => setF({ ...f, hosts: e.target.value })}
                  placeholder="192.168.1.20 192.168.1.0/24"
                  className="font-mono text-[13px]"
                  invalid={tried && !!errors.hosts}
                  spellCheck={false}
                />
              )}
            </Field>
          )}
          <Checkbox checked={f.recycle} onChange={(v) => setF({ ...f, recycle: v })}>
            <span className="block">{t`Turn on Trash`}</span>
            <span className="mt-0.5 block text-xs text-sub">{t`Files deleted over the network are kept for 30 days`}</span>
          </Checkbox>
        </More>
      </form>
    </Dialog>
  )
}

/** Permission list: one user or group per row with read-write / read-only; add at the bottom */
function AclEditor({ s, value, onChange }: { s: Sharing; value: Ace[]; onChange: (v: Ace[]) => void }) {
  const gs = grantable(s)
  const us = s.users.filter((u) => u.role !== 'admin' || value.some((a) => a.kind === 'user' && a.id === String(u.id)))
  const groupSize = (g: (typeof gs)[number]) => groupMembers(g, s.users).length
  const has = (kind: Ace['kind'], id: string) => value.some((a) => a.kind === kind && a.id === id)
  const add = (kind: Ace['kind'], id: string) => onChange([...value, { kind, id, perm: 'rw' }])
  const restG = gs.filter((g) => !has('group', g.id))
  const restU = us.filter((u) => !has('user', String(u.id)))
  const items: MenuItem[] = [
    ...restG.map((g) => ({ label: g.name, icon: ICON.user, hint: t`Group · ${groupSize(g)} people`, onSelect: () => add('group', g.id) })),
    ...(restG.length && restU.length ? [{ divider: true as const }] : []),
    ...restU.map((u) => ({ label: u.name, hint: ROLE_NAME[u.role], onSelect: () => add('user', String(u.id)) })),
  ]
  return (
    <div className="rounded-lg border border-edge">
      {value.length === 0 && <div className="px-3.5 py-3 text-[13px] text-sub">{t`No users or groups added. Only admins have access.`}</div>}
      {value.map((a, i) => {
        const g = a.kind === 'group' ? gs.find((x) => x.id === a.id) : undefined
        const u = a.kind === 'user' ? us.find((x) => String(x.id) === a.id) : undefined
        const name = g?.name ?? u?.name ?? a.id
        return (
          <div key={`${a.kind}-${a.id}`} className="flex h-[52px] items-center gap-3 border-t border-edge pr-1.5 pl-3 first:border-t-0">
            {g ? (
              <span className="flex size-8 shrink-0 items-center justify-center rounded-md bg-field text-ink-2">
                <Icon d={ICON.user} size={15} stroke={1.7} />
              </span>
            ) : (
              <span className="flex size-8 shrink-0 items-center justify-center rounded-full bg-accent/15 text-[13px] font-medium text-accent">{name.slice(0, 1).toUpperCase()}</span>
            )}
            <div className="min-w-0 flex-1">
              <div className="truncate text-sm font-medium">{name}</div>
              <div className="truncate text-xs text-sub">{g ? t`Group · ${groupSize(g)} people` : t`User · ${u ? ROLE_NAME[u.role] : ''}`}</div>
            </div>
            <Segmented
              size="sm"
              label={t`Permissions for ${name}`}
              value={a.perm}
              onChange={(perm) => onChange(value.map((x, j) => (j === i ? { ...x, perm } : x)))}
              options={[
                { id: 'rw', name: PERM_NAME.rw },
                { id: 'ro', name: PERM_NAME.ro },
              ]}
            />
            <IconButton size="sm" label={t`Remove ${name}`} d={ICON.x} onClick={() => onChange(value.filter((_, j) => j !== i))} />
          </div>
        )
      })}
      {items.length > 0 && (
        <div className="border-t border-edge p-1.5">
          <Menu
            label={t`Add user or group`}
            align="start"
            width={260}
            items={items}
            trigger={(props) => (
              <button type="button" {...props} className="flex h-8 w-full items-center gap-2 rounded-md px-2 text-[13px] text-sub transition-colors hover:bg-tint/[0.05] hover:text-ink">
                <Icon d={ICON.plus} size={14} stroke={2} />
                {t`Add user or group`}
              </button>
            )}
          />
        </div>
      )}
    </div>
  )
}
