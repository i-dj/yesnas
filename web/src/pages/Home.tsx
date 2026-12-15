import { useMinute } from '../lib/hooks'
import { Activity } from './home/Activity'
import { Alerts } from './home/Alerts'
import { AppTiles } from './home/AppTiles'
import { Overview } from './home/Overview'
import { Pending } from './home/Pending'
import { ResourceMonitor } from './home/ResourceMonitor'
import { TaskList } from './home/TaskList'

/** Home: each section subscribes to its own data, so a change in one place doesn't re-render the whole page */
export function Home() {
  useMinute()
  return (
    <main className="page pb-14 md:pb-16 lg:pb-20">
      <Alerts />
      <Overview />
      <AppTiles />
      <ResourceMonitor />
      <Pending />
      <section className="@container mt-8">
        <div className="grid grid-cols-1 gap-x-2 gap-y-8 @min-[560px]:gap-x-3 @min-[1100px]:gap-x-4 @min-[820px]:grid-cols-5">
          <TaskList />
          <Activity />
        </div>
      </section>
    </main>
  )
}
