import { clock, dayOf, local, real } from '../../lib/clock'
import type { Task } from '../../api/types'
import { cn } from '../../lib/cn'
import { ago, hm, HOUR, md, mdhm } from '../../lib/format'
import { isEn, t } from '../../lib/i18n'

/** Centered on now, 16 hours either side */
const SPAN = 16 * HOUR
// compared with the task source from the server, translated when shown
const LANES = ['Backup', 'Storage', 'Containers', 'Downloads', 'Other']
const laneOf = (task: Task) => (LANES.includes(task.source) ? task.source : 'Other')

/** Merge items that are too close into one, colored by the one needing most attention */
type Mark = { from: number; to: number; tasks: Task[] }
const RANK: Task['state'][] = ['fail', 'run', 'done']
const TONE: Record<Task['state'], string> = { fail: 'bg-bad', run: 'bg-accent', done: 'bg-sub' }
const WORD: Record<Task['state'], string> = { fail: t`Failed`, run: t`In progress`, done: t`Done` }
const worst = (m: Mark) => RANK.find((s) => m.tasks.some((t) => t.state === s))!

function marks(tasks: Task[], now: number): Mark[] {
  const pos = (t: number) => ((t - now + SPAN) / (2 * SPAN)) * 100
  const out: Mark[] = []
  tasks
    .map((t) => ({ t, from: pos(t.start), to: pos(t.end || now) }))
    .filter((x) => x.to >= 0)
    .sort((a, b) => a.from - b.from)
    .forEach(({ t, from, to }) => {
      const last = out[out.length - 1]
      if (last && from <= last.to + 1.5) {
        last.to = Math.max(last.to, to)
        last.tasks.push(t)
      } else out.push({ from: Math.max(0, from), to, tasks: [t] })
    })
  return out
}

/** Timeline: what ran during the day; click for details */
export function Timeline({ tasks, onPick }: { tasks: Task[]; onPick: (id: number) => void }) {
  const now = Date.now()
  const from = clock(now - SPAN)
  const first = real(dayOf(from) + Math.ceil((local(now - SPAN).getUTCHours() + 1) / 4) * 4 * HOUR)
  const ticks = Array.from({ length: 8 }, (_, i) => first + i * 4 * HOUR).filter((t) => t < now + SPAN - HOUR)
  const left = (t: number) => `${((t - now + SPAN) / (2 * SPAN)) * 100}%`

  return (
    <div className={cn('grid gap-x-4 text-xs', isEn ? 'grid-cols-[72px_minmax(0,1fr)]' : 'grid-cols-[32px_minmax(0,1fr)]')}>
      <div>
        {LANES.map((l) => (
          <div key={l} className="flex h-6 items-center text-sub">
            {t(l)}
          </div>
        ))}
      </div>
      <div className="relative">
        {ticks.map((t) => (
          <span key={t} aria-hidden="true" className="absolute top-0 bottom-6 w-px bg-edge" style={{ left: left(t) }} />
        ))}
        <span aria-hidden="true" className="absolute top-0 bottom-6 left-1/2 w-px bg-ink/50" />
        {LANES.map((l) => (
          <div key={l} className="relative h-6">
            {marks(
              tasks.filter((t) => laneOf(t) === l),
              now,
            ).map((m) => {
              const s = worst(m)
              const mid = (m.from + m.to) / 2
              return (
                <button
                  key={m.tasks[0].id}
                  type="button"
                  aria-label={m.tasks.map((t) => `${t.name} ${WORD[t.state]}`).join(t`, `)}
                  onClick={() => onPick((m.tasks.find((t) => t.state === s) ?? m.tasks[0]).id)}
                  className="group absolute inset-y-0 flex min-w-2 items-center outline-none hover:z-20 focus-visible:z-20"
                  style={{ right: `${100 - m.to}%`, width: `${m.to - m.from}%` }}
                >
                  {/* The click area is a bit larger than what is visible */}
                  <span aria-hidden="true" className="absolute inset-y-0 -inset-x-1" />
                  <span className={cn('h-2 w-full rounded-full ring-2 ring-card transition-[filter] group-hover:brightness-125 group-focus-visible:ring-accent', TONE[s])} />
                  <span
                    className={cn(
                      'pointer-events-none invisible absolute bottom-full z-20 mb-0.5 space-y-1 rounded-md border border-edge bg-overlay/85 px-3 py-2 text-left whitespace-nowrap shadow-xl shadow-black/50 backdrop-blur-xl backdrop-saturate-150 group-hover:visible group-focus-visible:visible',
                      mid < 30 ? 'left-0' : 'left-1/2 -translate-x-1/2',
                    )}
                  >
                    {/* When there are too many, list only the latest few */}
                    {m.tasks.slice(-6).map((t) => (
                      <span key={t.id} className="flex justify-between gap-5">
                        <span className="max-w-52 truncate text-ink">{t.name}</span>
                        <span className={cn('tabular-nums', t.state === 'fail' ? 'text-red-300' : 'text-sub')}>{t.end ? `${ago(t.end)} ${WORD[t.state]}` : WORD[t.state]}</span>
                      </span>
                    ))}
                  </span>
                </button>
              )
            })}
          </div>
        ))}
        <div className="relative h-6 text-[11px] text-mute tabular-nums">
          {ticks.map((t, i) => (
            // No label for ticks too close to "Now"; on phones label every other tick
            <span key={t} className={cn('absolute bottom-0 -translate-x-1/2', Math.abs(t - now) < 2 * HOUR && 'invisible', i % 2 === 1 && 'max-sm:hidden')} style={{ left: left(t) }}>
              {hm(t) === '00:00' ? (isEn ? md(t) : mdhm(t).slice(0, 5)) : hm(t)}
            </span>
          ))}
          <span className="absolute bottom-0 left-1/2 -translate-x-1/2 text-ink">{t`Now`}</span>
        </div>
      </div>
    </div>
  )
}
