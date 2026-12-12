import type { Task } from '../api/types'
import { Bar } from './ui'

/** Task progress bar; operations without a percentage show a short segment sliding back and forth to indicate it is still running */
export const TaskBar = ({ task, className = '', thin = true }: { task: Task; className?: string; thin?: boolean }) =>
  task.pct < 0 ? (
    <div className={`${thin ? 'h-[3px]' : 'h-1'} overflow-hidden rounded-sm bg-track ${className}`}>
      <div className="h-full w-1/3 animate-[slide_1.6s_ease-in-out_infinite] rounded-sm bg-accent" />
    </div>
  ) : (
    <Bar pct={task.pct} tone={task.paused ? 'bg-mute' : 'bg-accent'} className={className} thin={thin} />
  )

export const pctText = (t: Task) => (t.pct < 0 ? '' : `${Math.floor(t.pct)}%`)
