import { useState, type ReactNode } from 'react'
import { BUILTIN, change, groupMembers, groupShares, newPassword, ROLE_NAME, type Group, type Sharing, type User } from '../../api/sharing'
import { DataTable, type Column } from '../../components/DataTable'
import { Icon } from '../../components/Icon'
import { Segmented } from '../../components/form'
import { ICON } from '../../components/icons'
import { Menu } from '../../components/overlay'
import { Badge, Button, CardTitle, Toggle } from '../../components/ui'
import { cn } from '../../lib/cn'
import { usePhone } from '../../lib/device'
import { confirm, prompt } from '../../lib/confirm'
import { ago } from '../../lib/format'
import { isEn, t } from '../../lib/i18n'
import { accessText, merge, NO_ACCESS, over, usesWeb, type Access } from '../../api/access'
import { Avatar } from '../../components/Avatar'
import { GroupDialog } from './GroupDialog'
import { UserDialog } from './UserDialog'
import { PersonalRow } from './system/Personal'

// Last login: the newer of web and SSH
const lastText = (u: User, web: boolean) => {
  if (!u.ready) return t`Reset the password to access shared folders`
  const ssh = (u.sshAt ?? 0) > (u.lastAt ?? 0)
  if (ssh) return t`Signed in over SSH ${ago(u.sshAt!)} · ${u.sshFrom}`
  if (u.lastAt) return t`Signed in ${ago(u.lastAt)} · ${u.lastFrom}`
  return web ? t`Never signed in` : ''
}
const toggleUser = (u: User, on: boolean) => void change('PUT', `users/${u.id}`, { name: u.name, role: u.role, on }, on ? t`${u.name} enabled` : t`${u.name} disabled`)

export function Users({ s }: { s: Sharing }) {
  const list = s.users
  const sh = s.shares
  const userGroups = (u: User) => [...(u.role === 'admin' ? [BUILTIN.admins] : []), ...s.groups.filter((g) => g.members.includes(u.id))]
  const [editing, setEditing] = useState<User | 'new' | null>(null)
  const [editingGroup, setEditingGroup] = useState<Group | 'new' | null>(null)
  const [view, setView] = useState<'group' | 'list'>('group')
  // Effective permissions: your own plus those of your groups
  const accessOf = (u: User) =>
    over(
      u.perm,
      s.groups.filter((g) => g.members.includes(u.id)).reduce<Access>((a, g) => merge(a, g.perm), NO_ACCESS),
    )
  const webOf = (u: User) => u.role === 'admin' || usesWeb(accessOf(u))
  const permOf = (u: User) => accessText(accessOf(u), u.role === 'admin')

  const userMenu = (u: User) => (
    <Menu
      label={t`More actions for ${u.name}`}
      items={[
        { label: t`Edit`, icon: ICON.edit, onSelect: () => setEditing(u) },
        {
          label: t`Reset password`,
          icon: ICON.refresh,
          onSelect: async () => {
            const password = await prompt({
              title: t`Reset password for ${u.name}`,
              desc:
                u.role === 'admin'
                  ? t`This password is used for the web and shared folders. Write it down and give it to them. It won't be shown again.`
                  : t`This password is used for shared folders. Write it down and give it to them. It won't be shown again.`,
              label: t`New password`,
              value: newPassword(),
              confirmText: t`Reset`,
              validate: (v) => ([...v].length < 8 ? t`Use at least 8 characters` : ''),
            })
            if (password) void change('POST', `users/${u.id}/password`, { name: u.name, password }, t`Password reset`, u.name)
          },
        },
        ...(u.two && u.name !== s.me
          ? [
              {
                label: t`Turn off two-factor authentication`,
                icon: ICON.shield,
                onSelect: async () => {
                  if (
                    await confirm({
                      title: t`Turn off two-factor authentication for ${u.name}?`,
                      desc: t`Use this if they've lost their phone and have no recovery codes. They'll be able to sign in with just a password.`,
                      confirmText: t`Turn off`,
                      danger: true,
                    })
                  )
                    void change('POST', `users/${u.id}/two-off`, { name: u.name }, t`Two-factor authentication turned off`, u.name)
                },
              },
            ]
          : []),
        ...(u.keys && u.name !== s.me
          ? [
              {
                label: t`Remove passkeys`,
                icon: ICON.lock,
                onSelect: async () => {
                  if (
                    await confirm({
                      title: t`Remove ${u.name}'s passkeys?`,
                      desc: t`Use this if they've lost a device. They can still sign in with a password and add new ones.`,
                      confirmText: t`Remove`,
                      danger: true,
                    })
                  )
                    void change('POST', `users/${u.id}/passkeys-off`, { name: u.name }, t`Passkeys removed`, u.name)
                },
              },
            ]
          : []),
        { divider: true },
        {
          label: t`Delete user`,
          icon: ICON.trash,
          danger: true,
          disabled: u.name === s.me,
          hint: u.name === s.me ? t`You` : undefined,
          onSelect: async () => {
            if (await confirm({ title: t`Delete user ${u.name}?`, desc: t`Files in shared folders won't be affected.`, confirmText: t`Delete`, danger: true, requireText: u.name }))
              void change('DELETE', `users/${u.id}`, undefined, t`User deleted`, u.name)
          },
        },
      ]}
    />
  )

  const groupMenu = (g: Group) => (
    <Menu
      label={t`More actions for ${g.name}`}
      items={[
        { label: t`Edit`, icon: ICON.edit, onSelect: () => setEditingGroup(g) },
        { divider: true },
        {
          label: t`Delete group`,
          icon: ICON.trash,
          danger: true,
          disabled: g.builtin,
          hint: g.builtin ? t`Built-in` : undefined,
          onSelect: async () => {
            const used = groupShares(g.id, sh)
            if (
              await confirm({
                title: t`Delete group ${g.name}?`,
                desc: used.length
                  ? t`Members will lose the access this group gives them to ${used.map((x) => t`"${x.name}"`).join(isEn ? ', ' : '')}. The users themselves won't be deleted.`
                  : t`The users themselves won't be deleted.`,
                confirmText: t`Delete`,
                danger: true,
              })
            )
              void change('DELETE', `groups/${g.id}`, undefined, t`Group deleted`, g.name)
          },
        },
      ]}
    />
  )

  const columns: Column<User>[] = [
    {
      key: 'name',
      header: t`Name`,
      width: 'minmax(0,1.2fr)',
      cell: (u) => (
        <div className="flex min-w-0 items-center gap-3">
          <Avatar value={u.avatar} name={u.name} className={cn('size-8 text-xs', !u.on && 'opacity-50')} />
          <div className="min-w-0">
            <div className="flex items-center gap-2">
              <span className={cn('truncate text-sm font-medium', !u.on && 'text-sub')}>{u.name}</span>
              <Badge tone={u.role === 'admin' ? 'info' : 'muted'}>{ROLE_NAME[u.role]}</Badge>
            </div>
            <div className="mt-0.5 truncate text-xs text-sub">{[!u.on && t`Disabled`, lastText(u, webOf(u))].filter(Boolean).join(' · ') || '—'}</div>
          </div>
        </div>
      ),
    },
    {
      key: 'groups',
      header: t`Groups`,
      width: 'minmax(0,1fr)',
      show: 'sm',
      // List only normal groups; "All users" includes everyone, no need to show it again
      cell: (u) => (
        <span className="truncate text-[13px] text-sub">
          {userGroups(u)
            .map((g) => g.name)
            .join(t`, `) || '—'}
        </span>
      ),
    },
    { key: 'perm', header: t`Permissions`, width: 'minmax(0,1.2fr)', show: 'sm', cell: (u) => <span className="truncate text-[13px] text-sub">{permOf(u)}</span> },
    {
      key: 'on',
      header: t`Enabled`,
      width: '48px',
      align: 'right',
      cell: (u) => (
        <span onClick={(e) => e.stopPropagation()}>
          <Toggle on={u.on} label={t`Enable ${u.name}`} onChange={(v) => toggleUser(u, v)} />
        </span>
      ),
    },
    { key: 'act', header: <span className="sr-only">{t`Actions`}</span>, width: '32px', align: 'right', cell: (u) => userMenu(u) },
  ]

  // By group: admins → custom groups → people not in any other group; "All users" goes last, with just one line of description
  const custom = s.groups
  const { admins, everyone } = BUILTIN
  const loose = list.filter((u) => u.role !== 'admin' && !custom.some((g) => g.members.includes(u.id)))
  const open = groupShares('everyone', sh)
  const phone = usePhone()

  return (
    <section className="card">
      <CardTitle title={t`Users and groups`} meta={phone ? null : t`${list.length} users · ${custom.length} custom groups · ${list.filter((u) => u.on).length} enabled`}>
        <Segmented
          size="sm"
          label={t`View@mode`}
          value={view}
          onChange={setView}
          options={[
            { id: 'group', name: t`By group` },
            { id: 'list', name: t`All users` },
          ]}
        />
        {phone ? (
          <Menu
            label={t`Add`}
            width={160}
            trigger={(tp) => (
              <Button size="sm" icon={ICON.plus} {...tp}>
                {t`Add`}
              </Button>
            )}
            items={[
              { label: t`User`, icon: ICON.user, onSelect: () => setEditing('new') },
              { label: t`Group`, icon: ICON.layers, onSelect: () => setEditingGroup('new') },
            ]}
          />
        ) : (
          <>
            <Button size="sm" icon={ICON.plus} onClick={() => setEditingGroup('new')}>
              {t`New group`}
            </Button>
            <Button size="sm" icon={ICON.plus} onClick={() => setEditing('new')}>
              {t`Add user`}
            </Button>
          </>
        )}
      </CardTitle>

      {view === 'list' ? (
        <DataTable columns={columns} rows={list} rowKey={(u) => String(u.id)} onRowClick={(u) => setEditing(u)} />
      ) : (
        <div className="border-t border-edge">
          {[admins, ...custom].map((g) => (
            <GroupBlock key={g.id} group={g} members={groupMembers(g, list)} shareNames={groupShares(g.id, sh).map((x) => x.name)} menu={groupMenu(g)} onEdit={() => setEditingGroup(g)}>
              {groupMembers(g, list).map((u, i, arr) => (
                <MemberRow
                  key={u.id}
                  user={u}
                  perm={permOf(u)}
                  seen={lastText(u, webOf(u))}
                  last={i === arr.length - 1}
                  others={userGroups(u).filter((x) => x.id !== g.id)}
                  menu={userMenu(u)}
                  onOpen={() => setEditing(u)}
                />
              ))}
            </GroupBlock>
          ))}
          {loose.length > 0 && (
            <GroupBlock title={t`Not in other groups`} desc={t`Only in the "All users" group`} members={loose}>
              {loose.map((u, i) => (
                <MemberRow key={u.id} user={u} perm={permOf(u)} seen={lastText(u, webOf(u))} last={i === loose.length - 1} others={[]} menu={userMenu(u)} onOpen={() => setEditing(u)} />
              ))}
            </GroupBlock>
          )}
          <div className="flex items-center gap-3 border-t border-edge px-5 py-3 text-xs text-sub">
            <Icon d={ICON.globe} size={14} stroke={1.7} className="shrink-0 text-mute" />
            <span className="min-w-0 flex-1">
              <span className="text-ink-2">{t`All users`}</span> · {t`Every user is in this group automatically`} ·{' '}
              {open.length ? t`Can access ${open.map((x) => x.name).join(t`, `)}` : t`No shared folder access`}
            </span>
            <Button size="sm" variant="ghost" onClick={() => setEditingGroup(everyone)}>
              {t`Edit`}
            </Button>
          </div>
        </div>
      )}
      <div className="border-t border-edge">
        <PersonalRow />
      </div>
      <UserDialog s={s} user={editing} onClose={() => setEditing(null)} />
      <GroupDialog s={s} group={editingGroup} onClose={() => setEditingGroup(null)} />
    </section>
  )
}

/** Directory tree: groups are collapsible nodes, members are child nodes with connecting lines */
function GroupBlock({
  group: g,
  title,
  desc,
  members,
  shareNames = [],
  menu,
  onEdit,
  children,
}: {
  group?: Group
  title?: string
  desc?: string
  members: User[]
  shareNames?: string[]
  menu?: ReactNode
  onEdit?: () => void
  children: ReactNode
}) {
  const [open, setOpen] = useState(true)
  const summary = g
    ? [g.desc, g.id === 'admins' ? t`Read & write to all shared folders` : shareNames.length ? t`Shared folders: ${shareNames.join(t`, `)}` : t`No shared folder access`].filter(Boolean).join(' · ')
    : desc
  return (
    <div className="border-t border-edge first:border-t-0">
      <div className="flex h-12 items-center gap-2 pr-5 pl-3">
        <button
          type="button"
          aria-expanded={open}
          aria-label={open ? t`Collapse ${g?.name ?? title}` : t`Expand ${g?.name ?? title}`}
          onClick={() => setOpen((v) => !v)}
          className="flex size-6 shrink-0 items-center justify-center rounded text-mute transition-colors hover:bg-tint/[0.06] hover:text-ink"
        >
          <Icon d={ICON.chevronRight} size={13} stroke={2.2} className={cn('transition-transform duration-150', open && 'rotate-90')} />
        </button>
        <span className={cn('flex size-6 shrink-0 items-center justify-center rounded-md', g ? 'bg-accent/12 text-accent' : 'bg-field text-mute')}>
          <Icon d={ICON.user} size={13} stroke={1.9} />
        </span>
        <button type="button" disabled={!onEdit} onClick={onEdit} className="flex min-w-0 flex-1 items-baseline gap-2 text-left disabled:cursor-default">
          <span className="shrink-0 text-sm font-medium hover:underline">{g?.name ?? title}</span>
          <span className="shrink-0 font-mono text-xs text-mute">{members.length}</span>
          {g?.builtin && <span className="shrink-0 text-[11px] text-mute">{t`Built-in`}</span>}
          <span className="min-w-0 truncate pl-2 text-xs text-mute max-md:hidden">{summary}</span>
        </button>
        {menu}
      </div>
      {open &&
        (members.length ? (
          <div className="relative pb-1.5">
            <span aria-hidden="true" className="absolute -top-3 left-[56px] h-3 w-px bg-dash/70" />
            {children}
          </div>
        ) : (
          <p className="pb-3 pl-[66px] text-xs text-mute">{t`No members yet. Click the group name to add some.`}</p>
        ))}
    </div>
  )
}

function MemberRow({ user: u, perm, seen, others, last, menu, onOpen }: { user: User; perm: string; seen: string; others: Group[]; last: boolean; menu: ReactNode; onOpen: () => void }) {
  return (
    <div onClick={onOpen} className="relative flex h-11 cursor-pointer items-center gap-3 pr-5 pl-[68px] transition-colors hover:bg-tint/[0.025]">
      {/* Tree lines: the vertical line connects to the parent node, the horizontal line meets the avatar; for the last child the vertical line is drawn only halfway */}
      <span aria-hidden="true" className={cn('absolute left-[56px] top-0 w-px bg-dash/70', last ? 'h-1/2' : 'h-full')} />
      <span aria-hidden="true" className="absolute top-1/2 left-[56px] h-px w-[8px] bg-dash/70" />
      <Avatar value={u.avatar} name={u.name} className={cn('size-6 text-[10px]', !u.on && 'opacity-50')} />
      <div className="flex min-w-0 flex-1 items-baseline gap-2">
        <span className={cn('shrink-0 text-[13px]', u.on ? 'text-ink' : 'text-sub')}>{u.name}</span>
        {u.role === 'admin' && <span className="shrink-0 text-[11px] text-accent">{t`Admin`}</span>}
        {!u.on && <span className="shrink-0 text-[11px] text-mute">{t`Disabled`}</span>}
        <span className="min-w-0 truncate pl-1 text-xs text-sub max-md:hidden">{perm}</span>
      </div>
      {seen && <span className="hidden shrink-0 text-xs text-mute lg:block">{seen}</span>}
      {others.length > 0 && <span className="hidden max-w-[35%] truncate text-xs text-mute md:block">{t`Also in ${others.map((g) => g.name).join(t`, `)}`}</span>}
      <span onClick={(e) => e.stopPropagation()} className="flex items-center gap-1">
        <Toggle on={u.on} label={t`Enable ${u.name}`} onChange={(v) => toggleUser(u, v)} />
        {menu}
      </span>
    </div>
  )
}
