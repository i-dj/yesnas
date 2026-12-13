import { useMinute } from '../lib/hooks'
import { Activity } from './home/Activity'
import { Alerts } from './home/Alerts'
import { AppTiles } from './home/AppTiles'
import { Overview } from './home/Overview'
import { ResourceMonitor } from './home/ResourceMonitor'
import { TaskList } from './home/TaskList'

/** Home: each section subscribes to its own data, so a change in one place doesn't re-render the whole page */
export function Home() {
  useMinute()
  return (
    <main className="page pb-14 md:pb-16 lg:pb-20">
      <Alerts />
      <Overview />
      <ResourceMonitor />
      <AppTiles />
      <TaskList />
      <Activity />
    </main>
  )
}
