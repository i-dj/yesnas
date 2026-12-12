import { Tidy } from '../../api/place'
import { tasks } from '../../api/live'
import { uploading } from '../../api/upload'
import { appOf, isRunning, leftText, took } from '../../api/tasks'
import type { Task } from '../../api/types'
import { Icon } from '../../components/Icon'
import { pctText, TaskBar } from '../../components/TaskBar'
import { pausedText } from '../../components/TaskControls'
import { Dot } from '../../components/ui'
import { ago } from '../../lib/format'
import { useStore } from '../../lib/store'
import { t } from '../../lib/i18n'

const LIMIT = 5
// t in Row is the task; the text is prepared here first
const FAILED = t`Failed`
const DONE = t`Completed`
const tookText = (s: string) => t`Took ${s}`
const leftShort = (s: string) => t`${s} left`

/** Recent tasks: running ones first, the rest by end time */
export function TaskList() {
  const list = useStore(tasks)
  const rows = [...(list ?? [])].sort((a, b) => +isRunning(b) - +isRunning(a) || b.end - a.end || b.start - a.start).slice(0, LIMIT)
  return (
    <>
      <div className="mt-8 mb-3 flex items-center justify-between gap-3">
        <h2 className="text-[15px] font-medium">{t`Recent tasks`}</h2>
        <a href="#/tasks" className="text-[13px] text-sub hover:text-ink">
          {t`View all`} ›
        </a>
      </div>
      <section aria-label={t`Recent tasks`} className="card overflow-hidden">
        {rows.length ? (
          <ul className="divide-y divide-edge">
            {rows.map((t) => (
              <Row key={t.id} task={t} />
            ))}
          </ul>
        ) : (
          <p className="px-5 py-6 text-[13px] text-sub">{list && t`No tasks yet`}&nbsp;</p>
        )}
      </section>
    </>
  )
}

const Row = ({ task: t }: { task: Task }) => (
  <li className="grid min-h-11 grid-cols-[16px_minmax(0,1fr)_84px] items-center gap-x-3.5 px-5 py-1 sm:grid-cols-[16px_minmax(0,1fr)_minmax(140px,220px)_92px]">
    <Icon d={appOf(t).icon} size={16} stroke={1.6} className="text-sub" />
    <div className="flex min-w-0 items-baseline gap-3">
      <span className="truncate text-[13px]">{t.name}</span>
      <span className="hidden min-w-0 shrink-[3] truncate text-xs text-mute md:inline">
        {t.error ? (
          <span className="text-red-300">
            <Tidy text={t.error} />
          </span>
        ) : (
          <Tidy text={t.detail} />
        )}
      </span>
    </div>
    {isRunning(t) ? (
      <span className="flex items-center gap-3 text-xs text-sub tabular-nums">
        <TaskBar task={t} className="flex-1" />
        <span className="w-8 text-right">{pctText(t)}</span>
      </span>
    ) : (
      <span className="flex items-center gap-2 text-xs whitespace-nowrap text-sub tabular-nums">
        <Dot tone={t.state === 'fail' ? 'bad' : 'ok'} />
        {t.state === 'fail' ? FAILED : DONE}
        {t.state === 'done' && <span className="ml-auto hidden text-mute sm:inline">{tookText(took(t))}</span>}
      </span>
    )}
    <span className="hidden text-right text-xs whitespace-nowrap text-sub tabular-nums sm:block">
      {pausedText(t, useStore(uploading)) || (isRunning(t) ? leftText(t) && (t.left < 60 ? leftText(t) : leftShort(leftText(t))) : ago(t.end))}
    </span>
  </li>
)
