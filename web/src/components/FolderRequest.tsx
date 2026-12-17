import { useEffect, useState } from 'react'
import { home, kindOf, listDir, loadHome, type Home, type Place } from '../api/files'
import { backupOnly, loadMounts, netMounts } from '../api/mounts'
import { useCan } from '../api/access'
import type { Volume } from '../api/sharing'
import { t } from '../lib/i18n'
import { useStore } from '../lib/store'
import { toast } from '../lib/toast'
import { PathPicker } from './PathPicker'

/** A request from an embedded app for a folder; an empty title uses ours */
export type Wanted = { id: string; title: string }

/** Where the user can look: what Files shows them. The narrower places come first, since the first one holding a path is shown as its place */
const volumes = (h: Home, storage: boolean, nets: Place[]) =>
  [
    ...(h.mine ? [{ pool: 'mine', path: h.mine, name: t`My Files`, free: 0, kind: 'folder' }] : []),
    ...h.shared.filter((e) => e.dir).map((e) => ({ pool: e.path, path: e.path, name: e.name, free: 0, kind: 'folder' })),
    ...h.places.filter((p) => p.kind !== 'snap' && !(storage && p.kind === 'home')).map((p) => ({ pool: p.path, path: p.path, name: p.name, free: p.free, kind: p.kind })),
    ...nets.filter((n) => !h.places.some((p) => p.path === n.path)).map((n) => ({ pool: n.path, path: n.path, name: n.name, free: n.free, kind: n.kind })),
  ] as Volume[] // these kinds are wider than a volume's; they only decide how free space is shown

/** Connected network storage. Admins see it in Files; members only find the folders given to them among the places */
const network = (admin: boolean): Place[] =>
  admin
    ? netMounts
        .get()
        .filter((m) => m.status === 'on' && !backupOnly(m))
        .map((m) => ({ name: m.name, path: m.mount, free: m.free, kind: m.kind }))
    : []

/** Folders as Files lists them, so the same permissions apply */
const browse = async (path: string, all: boolean) => {
  const list = (await listDir(path, all)).entries.toSorted((a, b) => a.name.localeCompare(b.name, undefined, { numeric: true }))
  const files = list.filter((e) => !e.dir).map((e) => e.name)
  const dirs = list.filter((e) => e.dir)
  return { dirs: dirs.map((e) => e.name), files: files.slice(0, 300), more: Math.max(0, files.length - 300), hidden: dirs.filter((e) => e.hidden).map((e) => e.name) }
}

/** The pictures in a folder, newest first */
const pictures = async (path: string, all: boolean) => {
  const list = (await listDir(path, all)).entries
  const dirs = list.filter((e) => e.dir).toSorted((a, b) => a.name.localeCompare(b.name, undefined, { numeric: true }))
  const files = list.filter((e) => kindOf(e) === 'image').toSorted((a, b) => b.modified - a.modified)
  return { dirs: dirs.map((e) => e.name), files: files.map((e) => e.name), more: 0, hidden: dirs.filter((e) => e.hidden).map((e) => e.name) }
}

/** Lets the user choose a picture from any storage they can see in Files; answers with null when cancelled */
export function PictureRequest({ open, title, onAnswer }: { open: boolean; title: string; onAnswer: (path: string | null) => void }) {
  const { vols, ready } = usePlaces(open ? 'picture' : '', false, () => onAnswer(null))
  return <PathPicker pictures vols={vols} browse={pictures} open={ready} title={title} onPick={onAnswer} onClose={() => onAnswer(null)} />
}

/** The places to look in, read again for each request; none is called when there are none */
function usePlaces(id: string, storage: boolean, none: () => void) {
  const h = useStore(home)
  const admin = useCan()('admin')
  useStore(netMounts)
  const [read, setRead] = useState('') // the request the places were read for
  useEffect(() => {
    if (!id) return setRead('')
    let live = true
    void Promise.all([loadHome(), admin && loadMounts()]).then(() => {
      if (!live) return
      const now = home.get()
      if (now && volumes(now, storage, network(admin)).length) return setRead(id)
      toast.error(t`There is no folder you can choose`, { desc: t`Ask an admin to give you access to Files` })
      none()
    })
    return () => {
      live = false
    }
  }, [id])
  return { vols: h ? volumes(h, storage, network(admin)) : [], ready: !!id && read === id }
}

/** Lets the user choose a folder for an embedded app; answers with null when cancelled. storage: leaves out the home directory, which apps that read storage themselves can't reach */
export function FolderRequest({ wanted, storage = false, onAnswer }: { wanted: Wanted | null; storage?: boolean; onAnswer: (path: string | null) => void }) {
  const { vols, ready } = usePlaces(wanted?.id ?? '', storage, () => onAnswer(null))
  return <PathPicker vols={vols} browse={browse} open={ready} title={wanted?.title || t`Choose a folder to import`} onPick={onAnswer} onClose={() => onAnswer(null)} />
}
