import { ROLE_NAME, type Group, type User } from '../../api/sharing'
import { Avatar } from '../../components/Avatar'
import { Icon } from '../../components/Icon'
import { ICON } from '../../components/icons'
import { cn } from '../../lib/cn'
import { t } from '../../lib/i18n'

/** Pick people: avatar and name; when selected the avatar gets a blue ring and a check mark; note goes under the name, e.g. "Admin" */
export function PersonPick({ user: u, on, disabled, note, onChange }: { user: User; on: boolean; disabled?: boolean; note?: string; onChange: (v: boolean) => void }) {
  return (
    <button
      type="button"
      role="checkbox"
      aria-checked={on}
      disabled={disabled}
      title={`${u.name} · ${ROLE_NAME[u.role]}${u.on ? '' : ` · ${t`Disabled`}`}`}
      onClick={() => onChange(!on)}
      className={cn('group flex w-16 flex-col items-center gap-1.5 rounded-lg py-1.5 disabled:cursor-default', !u.on && 'opacity-50')}
    >
      <span className="relative">
        <Avatar
          value={u.avatar}
          name={u.name}
          className={cn('size-10 text-sm transition', on ? 'ring-2 ring-accent ring-offset-2 ring-offset-overlay' : 'opacity-60 group-enabled:group-hover:opacity-100')}
        />
        {on && (
          <span className={cn('absolute -right-1 -bottom-1 flex size-4 items-center justify-center rounded-full text-white ring-2 ring-overlay', disabled ? 'bg-accent/60' : 'bg-accent')}>
            <Icon d={ICON.check} size={9} stroke={3} />
          </span>
        )}
      </span>
      <span className={cn('w-full truncate text-xs leading-tight', on ? 'text-ink' : 'text-sub')}>
        {u.name}
        {note && <span className="block truncate text-[10px] text-mute">{note}</span>}
      </span>
    </button>
  )
}

/** Pick a user group: a small pill with a member count */
export function GroupChip({ group: g, count, on, onChange }: { group: Group; count: number; on: boolean; onChange: (v: boolean) => void }) {
  return (
    <button
      type="button"
      role="checkbox"
      aria-checked={on}
      onClick={() => onChange(!on)}
      className={cn('flex h-8 items-center gap-1.5 rounded-full border px-3 text-[13px] transition-colors', on ? 'border-accent bg-accent/15 text-ink' : 'border-edge text-sub hover:text-ink')}
    >
      <Icon d={on ? ICON.check : ICON.layers} size={13} stroke={on ? 2.6 : 1.7} />
      {g.name}
      <span className="text-xs text-mute">{count}</span>
    </button>
  )
}
