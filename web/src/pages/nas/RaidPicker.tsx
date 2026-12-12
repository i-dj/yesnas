import { cn } from '../../lib/cn'
import { disk as size } from '../../lib/format'
import { t } from '../../lib/i18n'
import { levelDesc, LEVELS, poolCap, suit } from './poolUtils'

/** Pick the RAID type: sizes are the capacities of the chosen drives; roomy is a looser layout, used on a full page */
export function RaidPicker({ sizes, level, onChange, roomy }: { sizes: number[]; level: string; onChange: (level: string) => void; roomy?: boolean }) {
  const n = sizes.length
  const fits = LEVELS.filter((l) => n >= l.min && n <= l.max)
  return (
    <>
      {/* A row of small cells: those that can be formed show usable capacity, those that cannot are greyed with how many more drives are needed; the description of the selected one is written below */}
      <div role="radiogroup" aria-label={t`RAID level`} className={cn('grid grid-cols-5', roomy ? 'gap-3' : 'gap-2')}>
        {LEVELS.map((l) => {
          const ok = fits.includes(l)
          const on = ok && l.id === level
          return (
            <button
              key={l.id}
              type="button"
              role="radio"
              aria-checked={on}
              disabled={!ok}
              onClick={() => onChange(l.id)}
              className={cn(
                'relative border px-2 text-center transition-colors',
                roomy ? 'rounded-xl py-4' : 'rounded-md py-2',
                on ? 'border-accent/60 bg-accent/[0.08]' : ok ? 'border-edge hover:bg-tint/[0.03]' : 'cursor-not-allowed border-dashed border-edge text-sub',
              )}
            >
              <span className={cn('block whitespace-nowrap', roomy ? 'text-[15px]' : 'text-[13px]')}>{t(l.id)}</span>
              <span className={cn('block whitespace-nowrap tabular-nums', roomy ? 'mt-1 text-xs' : 'mt-0.5 text-[11px]', ok ? 'text-sub' : 'text-orange-300/80')}>
                {ok ? size(poolCap(l.id, sizes)) : n < l.min ? t`Needs ${l.min}` : t`Max ${l.max}`}
              </span>
              {ok && l.id === suit(n) && fits.length > 1 && <span className="absolute -top-1.5 right-1.5 rounded bg-accent px-1 text-[10px] leading-[14px] text-white">{t`Recommended`}</span>}
            </button>
          )
        })}
      </div>
      <p className={cn('text-sub', roomy ? 'mt-5 text-[13px]' : 'mt-2 text-xs')}>{n ? levelDesc(level, n) : t`Select drives first`}</p>
    </>
  )
}
