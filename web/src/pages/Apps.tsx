import { useEffect, useState } from 'react'
import { CheckupBack } from '../components/CheckupBack'
import { useEdit } from '../api/access'
import { engine, loadEngine } from '../api/docker'
import { containers } from '../api/live'
import { loadSharing } from '../api/sharing'
import { ICON } from '../components/icons'
import { Button, EmptyState, PageHead, Spinner, Tabs } from '../components/ui'
import { CATALOG } from '../lib/catalog'
import { useMinute } from '../lib/hooks'
import { useHashTab } from '../lib/router'
import { t } from '../lib/i18n'
import { useStore } from '../lib/store'
import { Containers } from './apps/Containers'
import { CreateDialog, type Creating } from './apps/CreateDialog'
import { Images, PullDialog } from './apps/Images'
import { Networks } from './apps/Networks'
import { StackEditor } from './apps/Stacks'
import { Store } from './apps/Store'
import { Volumes } from './apps/Volumes'

const TABS = ['containers', 'images', 'volumes', 'networks', 'store'] as const

export function Apps() {
  const edit = useEdit()
  const [tab, setTab] = useHashTab(TABS, 'containers')
  const cts = useStore(containers)
  const docker = useStore(engine)
  const [creating, setCreating] = useState<Creating | null>(null)
  /** search term prefilled in the pull-image dialog, null closes it */
  const [pulling, setPulling] = useState<string | null>(null)
  /** create a volume or network */
  const [adding, setAdding] = useState(false)
  /** '' creates, a project name edits, null closes */
  const [editing, setEditing] = useState<string | null>(null)
  useMinute()
  // when switching tabs or containers are added/removed, images, volumes and networks may have changed too
  useEffect(() => void loadEngine(), [tab, cts])
  useEffect(() => void loadSharing(), []) // used when choosing a directory

  // each tab has only one main button
  const main = {
    containers: { text: t`Create container`, icon: ICON.plus, run: () => setCreating({ image: '' }) },
    store: { text: t`Create container`, icon: ICON.plus, run: () => setCreating({ image: '' }) },
    images: { text: t`Pull image`, icon: ICON.download, run: () => setPulling('') },
    volumes: { text: t`New volume`, icon: ICON.plus, run: () => setAdding(true) },
    networks: { text: t`New network`, icon: ICON.plus, run: () => setAdding(true) },
  }[tab]

  const body = () => {
    if (!cts) return <Loading />
    if (tab === 'containers') return <Containers cts={cts} onHub={setPulling} onEdit={(c) => setCreating({ image: '', edit: c })} onEditStack={setEditing} />
    if (!docker) return docker === null ? <EmptyState title={t`Docker isn't responding`} /> : <Loading />
    if (tab === 'store') return <Store docker={docker} cts={cts} onCompose={() => setEditing('')} />
    if (tab === 'images') return <Images images={docker.images} cts={cts} onCreate={(image) => setCreating({ image })} onPull={setPulling} />
    if (tab === 'volumes') return <Volumes volumes={docker.volumes} cts={cts} creating={adding} onCreated={() => setAdding(false)} />
    return <Networks docker={docker} cts={cts} creating={adding} onCreated={() => setAdding(false)} />
  }

  return (
    <main className="page pb-16">
      <CheckupBack className="mt-2 md:mt-6" />
      <PageHead title={t`Apps`} meta={docker ? `Docker ${docker.version}${docker.compose && ` · Compose ${docker.compose}`}` : ' '}>
        {edit && (tab === 'containers' || tab === 'store') && (
          <Button icon={ICON.layers} disabled={!docker} onClick={() => setEditing('')}>
            {t`New Compose`}
          </Button>
        )}
        {edit && (
          <Button icon={main.icon} disabled={!docker} onClick={main.run}>
            {main.text}
          </Button>
        )}
      </PageHead>
      <div className="mt-6">
        <Tabs
          label={t`Apps`}
          value={tab}
          onChange={setTab}
          items={[
            { id: 'containers', name: t`Containers`, count: cts?.length },
            { id: 'images', name: t`Images`, count: docker?.images.length },
            { id: 'volumes', name: t`Volumes`, count: docker?.volumes.length },
            { id: 'networks', name: t`Networks`, count: docker?.networks.length },
            { id: 'store', name: t`App Center`, count: CATALOG.length },
          ]}
        />
      </div>
      <div className="mt-6">{body()}</div>
      <CreateDialog at={creating} cts={cts ?? []} onClose={() => setCreating(null)} onEditStack={setEditing} />
      <PullDialog at={pulling} images={docker?.images ?? []} onClose={() => setPulling(null)} />
      <StackEditor name={editing} onClose={() => setEditing(null)} />
    </main>
  )
}

const Loading = () => (
  <div className="flex justify-center py-24 text-sub">
    <Spinner />
  </div>
)
