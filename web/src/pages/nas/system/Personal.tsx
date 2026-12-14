import { useEffect, useState } from 'react'
import { loadHome } from '../../../api/files'
import { Place } from '../../../api/place'
import { loadSharing, sharing } from '../../../api/sharing'
import { PathPicker } from '../../../components/PathPicker'
import { SettingRow } from '../../../components/Settings'
import { Button } from '../../../components/ui'
import { choose } from '../../../lib/confirm'
import { attempt, request } from '../../../lib/http'
import { toast } from '../../../lib/toast'
import { useStore } from '../../../lib/store'
import { t } from '../../../lib/i18n'

type Someone = { name: string; items: number }
type Personal = { dir: string; using: string; default: string; people: Someone[] }

/** Where each person's "My files" lives: the system drive by default, or switch to a folder */
export function PersonalRow() {
  const [p, setP] = useState<Personal | null>(null)
  const [picking, setPicking] = useState(false)
  const [moving, setMoving] = useState<'' | 'move' | 'change'>('') // what the button shows while saving
  const vols = useStore(sharing)?.volumes ?? []
  useEffect(() => {
    void request<Personal>('/api/v1/files/personal').then(setP, () => {})
    void loadSharing()
  }, [])
  if (!p) return null
  const save = async (dir: string) => {
    if ((dir || p.default) === p.using) return
    let move = false
    if (p.people.length) {
      const picked = await choose({
        title: t`Move existing files?`,
        desc: t`These users already have files in their personal folders. If you move them, they stay available in My Files. If you skip, the files stay where they are and My Files will be empty.`,
        items: p.people.map((x) => ({ name: x.name, meta: t`${x.items} items` })),
        confirmText: t`Move@migrate`,
        otherText: t`Skip`,
      })
      if (!picked) return
      move = !picked.includes('other')
    }
    setMoving(move ? 'move' : 'change')
    const r = await attempt(request<{ dir: string; using: string; people: Someone[]; later: boolean }>('/api/v1/files/personal', 'PUT', { dir, move }), '', '', t`Couldn't change`)
    setMoving('')
    if (r) {
      toast.ok(!move ? t`Changed` : r.later ? t`Changed. Moving files in the background` : t`Changed. Files moved`)
      setP({ ...p, ...r })
      void loadHome()
    }
  }
  const at = p.using || p.dir
  return (
    <SettingRow
      title={t`Personal files location`}
      desc={
        <>
          <span className="font-mono" title={at}>
            {at === p.default && !p.dir ? (
              <>
                <Place path={at.slice(0, at.lastIndexOf('/'))} />
                {`/${t`Personal`}`}
              </>
            ) : (
              <Place path={at} />
            )}
          </span>
          {!p.using && <span className="ml-2 text-bad">{t`This folder isn't available. The storage pool may not be mounted.`}</span>}
        </>
      }
    >
      <PathPicker
        vols={vols}
        open={picking}
        value={at}
        check={(path) => (vols.some((v) => v.path === path) ? t`Choose a folder on the drive, not the whole drive` : '')}
        title={t`Personal files location`}
        note={t`Each person gets a folder here named after them.`}
        onClose={() => setPicking(false)}
        onPick={(dir) => void save(dir)}
      />
      {p.dir && p.dir !== p.default && (
        <Button size="sm" variant="ghost" onClick={() => void save('')}>
          {t`Reset to default`}
        </Button>
      )}
      <Button size="sm" loading={!!moving} onClick={() => setPicking(true)}>
        {moving === 'move' ? t`Moving@busy` : moving ? t`Changing` : t`Change`}
      </Button>
    </SettingRow>
  )
}
