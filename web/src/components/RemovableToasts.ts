import { useEffect } from 'react'
import { navigate } from '../lib/router'
import { disks, events } from '../api/live'
import { loadHome } from '../api/files'
import { useCan } from '../api/access'
import { t } from '../lib/i18n'
import { toast } from '../lib/toast'

/** Toasts with a button stay a bit longer so there's time to click */
const STAY = 10_000

/** "Open" goes straight to this drive: finds the mounted external drive by the name in the toast */
function openLink(msg: string) {
  const pool = disks
    .get()
    ?.pools.filter((p) => p.mount && msg.includes(p.name))
    .sort((a, b) => b.name.length - a.name.length)[0]
  return pool && `#/files?path=${encodeURIComponent(pool.mount).replaceAll('%2F', '/')}`
}

/** "Set up" only while an empty external drive is plugged in; a drive that was pulled out has nothing to set up */
const blankIn = () => !!disks.get()?.disks.some((d) => d.kind === 'USB' && d.empty && !d.system)

/** Show a toast when an external drive is plugged in, pulled out, or fails to mount; only for people who manage storage, none for events from before the page opened */
export function useRemovableToasts() {
  // The events' source is already translated on the server to the page's language, same as t`External storage`
  const allowed = useCan()('storage')
  useEffect(() => {
    if (!allowed) return
    let last = -1 // The first events received are all old
    const newest = (list: { id: number }[]) => list.reduce((n, e) => Math.max(n, e.id), 0)
    const check = () => {
      const list = events.get()
      if (!list) return
      if (last < 0) {
        last = newest(list)
        return
      }
      // The page first shows events saved last time; those added afterwards may have happened while the page was closed, so only notify about recent ones
      const fresh = list.filter((e) => e.id > last && e.source === t`External storage` && Date.now() - e.t < 60_000).reverse()
      last = Math.max(last, newest(list))
      // "Files" lists the storages, which change along with plugging and unplugging
      if (fresh.length) void loadHome()
      for (const e of fresh) {
        // a plugged-in drive's notice is a heading, then its name and capacity on the next line
        const [title, desc] = e.msg.split('\n', 2)
        const link = e.level === 'ok' ? openLink(e.msg) : undefined
        if (link) toast.ok(title, { desc, duration: STAY, action: { label: t`Open`, onClick: () => navigate(link) } })
        else if (e.level === 'ok') toast.ok(title, { desc })
        else if (e.level === 'info' && desc && blankIn()) toast.info(title, { desc, duration: STAY, action: { label: t`Set up`, onClick: () => navigate('#/nas') } })
        else if (e.level === 'info') toast.info(title, { desc })
        else toast.warn(title, { desc, duration: STAY })
      }
    }
    check()
    return events.subscribe(check)
  }, [allowed])
}
