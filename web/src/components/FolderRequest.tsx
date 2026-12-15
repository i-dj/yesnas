import { useEffect, useState } from 'react'
import { home, listDir, loadHome, type Home } from '../api/files'
import type { Volume } from '../api/sharing'
import { t } from '../lib/i18n'
import { useStore } from '../lib/store'
import { toast } from '../lib/toast'
import { PathPicker } from './PathPicker'

/** A request from an embedded app for a folder; an empty title uses ours */
export type Wanted = { id: string; title: string }

/** Where the user can look: what Files shows them. The narrower places come first, since the first one holding a path is shown as its place */
const volumes = (h: Home) =>
  [
    ...(h.mine ? [{ pool: 'mine', path: h.mine, name: t`My Files`, free: 0, kind: 'folder' }] : []),
    ...h.shared.filter((e) => e.dir).map((e) => ({ pool: e.path, path: e.path, name: e.name, free: 0, kind: 'folder' })),
    ...h.places.filter((p) => p.kind !== 'snap').map((p) => ({ pool: p.path, path: p.path, name: p.name, free: p.free, kind: p.kind })),
  ] as Volume[] // these kinds are wider than a volume's; they only decide how free space is shown

/** Folders as Files lists them, so the same permissions apply */
const browse = async (path: string, all: boolean) => {
  const list = (await listDir(path, all)).entries.toSorted((a, b) => a.name.localeCompare(b.name, undefined, { numeric: true }))
  const files = list.filter((e) => !e.dir).map((e) => e.name)
  const dirs = list.filter((e) => e.dir)
  return { dirs: dirs.map((e) => e.name), files: files.slice(0, 300), more: Math.max(0, files.length - 300), hidden: dirs.filter((e) => e.hidden).map((e) => e.name) }
}

/** Lets the user choose a folder for an embedded app; answers with null when cancelled */
export function FolderRequest({ wanted, onAnswer }: { wanted: Wanted | null; onAnswer: (path: string | null) => void }) {
  const h = useStore(home)
  const [ready, setReady] = useState('') // the request the places were read for
  const vols = h ? volumes(h) : []
  useEffect(() => {
    if (!wanted) return
    let live = true
    void loadHome().then(() => {
      if (!live) return
      const now = home.get()
      if (now && volumes(now).length) return setReady(wanted.id)
      toast.error(t`There is no folder you can choose`, { desc: t`Ask an admin to give you access to Files` })
      onAnswer(null)
    })
    return () => {
      live = false
    }
  }, [wanted])
  return <PathPicker vols={vols} browse={browse} open={!!wanted && ready === wanted.id} title={wanted?.title || t`Choose a folder to import`} onPick={onAnswer} onClose={() => onAnswer(null)} />
}
