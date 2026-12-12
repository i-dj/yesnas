import { useEffect, useState } from 'react'
import type { LogLine } from '../components/LogView'
import type { Container } from './types'

const MAX = 1000

/** Follow a container's logs; reconnects automatically after the container restarts */
export function useLogs({ id, startedAt }: Container) {
  const [lines, setLines] = useState<LogLine[]>([])
  useEffect(() => {
    const source = new EventSource(`/api/v1/containers/${id}/logs`)
    const add = (e: MessageEvent) => {
      const next: LogLine[] | null = JSON.parse(e.data)
      if (next?.length) setLines((l) => [...l, ...next].slice(-MAX))
    }
    // Recent logs are resent on every connection
    source.onopen = () => setLines([])
    source.addEventListener('lines', add)
    source.addEventListener('end', (e) => {
      source.close()
      add(e)
    })
    return () => source.close()
  }, [id, startedAt])
  return { lines, clear: () => setLines([]) }
}
