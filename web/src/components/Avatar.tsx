import { cn } from '../lib/cn'
import { presetOf } from './avatarPresets'

/** Avatar: an uploaded image, a cartoon avatar, or the first character of the name */
export function Avatar({ value, name, className }: { value?: string; name: string; className?: string }) {
  const p = presetOf(value)
  if (p)
    return (
      <svg viewBox="0 0 64 64" className={cn('shrink-0 rounded-full', className)} aria-hidden>
        <rect width="64" height="64" fill={p.bg} />
        {p.art}
      </svg>
    )
  if (value?.startsWith('data:image/') || value?.startsWith('/api/')) return <img src={value} alt="" loading="lazy" decoding="async" className={cn('shrink-0 rounded-full object-cover', className)} />
  return <span className={cn('flex shrink-0 items-center justify-center rounded-full bg-nav-chip font-semibold', className)}>{[...name][0]?.toUpperCase()}</span>
}
