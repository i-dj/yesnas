import { useState, type ReactNode } from 'react'
import { saveUI } from '../api/auth'
import { cn } from '../lib/cn'
import { cachedPrefs, t, type Prefs } from '../lib/i18n'
import { toast } from '../lib/toast'
import { Icon } from './Icon'

const SYSTEM = 'M3.5 5h17v11h-17zM8.5 20h7M12 16v4'
const SUN = 'M12 8.5a3.5 3.5 0 1 0 0 7 3.5 3.5 0 0 0 0-7zM12 3v2M12 19v2M3 12h2M19 12h2M5.6 5.6l1.4 1.4M17 17l1.4 1.4M5.6 18.4 7 17M17 7l1.4-1.4'
const MOON = 'M19.5 14.5A7.5 7.5 0 0 1 9.5 4.5a7.5 7.5 0 1 0 10 10z'

/** A group of small buttons; the selected one has a background */
function Pick<T extends string>({ label, value, onChange, options }: { label: string; value: T; onChange: (v: T) => void; options: { id: T; name: string; show: ReactNode }[] }) {
  return (
    <div role="radiogroup" aria-label={label} className="flex rounded-md bg-seg-bg p-0.5">
      {options.map((o) => (
        <button
          key={o.id}
          type="button"
          role="radio"
          aria-checked={o.id === value}
          aria-label={o.name}
          title={o.name}
          onClick={() => o.id !== value && onChange(o.id)}
          className={cn(
            'flex h-6 min-w-7 items-center justify-center rounded-[4px] px-1.5 text-[12px] transition-colors',
            o.id === value ? 'bg-seg font-medium text-ink shadow-sm' : 'text-sub hover:text-ink',
          )}
        >
          {o.show}
        </button>
      ))}
    </div>
  )
}

/** Theme and language: each person picks their own, saved in the account so it follows them to other devices */
export function PrefRows({ className }: { className?: string }) {
  const [p, setP] = useState(cachedPrefs)
  const save = async (next: Prefs) => {
    const before = p
    setP(next)
    const err = await saveUI(next)
    if (err) {
      setP(before)
      toast.error(t`Couldn't save`, { desc: err })
    }
  }
  const row = 'flex h-9 items-center justify-between gap-3 px-2.5 text-[13px]'
  return (
    <div className={className}>
      <div className={row}>
        <span>{t`Theme`}</span>
        <Pick
          label={t`Theme`}
          value={p.theme}
          onChange={(theme) => void save({ ...p, theme })}
          options={[
            { id: 'system', name: t`System@theme`, show: <Icon d={SYSTEM} size={14} stroke={1.6} /> },
            { id: 'light', name: t`Light`, show: <Icon d={SUN} size={14} stroke={1.6} /> },
            { id: 'dark', name: t`Dark`, show: <Icon d={MOON} size={14} stroke={1.6} /> },
          ]}
        />
      </div>
      <div className={row}>
        <span>{t`Language`}</span>
        <Pick
          label={t`Language`}
          value={p.lang}
          onChange={(lang) => void save({ ...p, lang })}
          options={[
            { id: 'system', name: t`System@theme`, show: <Icon d={SYSTEM} size={14} stroke={1.6} /> },
            { id: 'zh', name: '\u4e2d\u6587', show: '\u4e2d' }, // Chinese, written in Chinese on purpose
            { id: 'en', name: 'English', show: 'EN' },
          ]}
        />
      </div>
    </div>
  )
}
