import { useEffect, useState } from 'react'
import { setScanPaths, type Virus } from '../../../api/security'
import { loadSharing, sharing, type Volume } from '../../../api/sharing'
import { Segmented } from '../../../components/form'
import { Dialog } from '../../../components/overlay'
import { PathPicker } from '../../../components/PathPicker'
import { SettingRow } from '../../../components/Settings'
import { Button, DialogActions } from '../../../components/ui'
import { useStore } from '../../../lib/store'
import { t } from '../../../lib/i18n'

/** Show a path as "Storage pool 1/Photos" */
const label = (p: string, vols: Volume[]) => {
  const v = vols.filter((x) => p === x.path || p.startsWith(`${x.path}/`)).sort((a, b) => b.path.length - a.path.length)[0]
  return v ? v.name + p.slice(v.path.length) : p
}

/** Virus scan scope: all storage, or specified storage pools and folders */
export function ScanScope({ v }: { v: Virus }) {
  const vols = useStore(sharing)?.volumes ?? []
  const [open, setOpen] = useState(false)
  useEffect(() => void loadSharing(), [])
  const paths = v.paths ?? []
  return (
    <>
      <SettingRow title={t`Scan scope`} desc={paths.length ? paths.map((p) => label(p, vols)).join(t`, `) : t`All storage pools`}>
        <Button size="sm" onClick={() => setOpen(true)}>
          {t`Change`}
        </Button>
      </SettingRow>
      <ScopeDialog open={open} now={paths} vols={vols} onClose={() => setOpen(false)} />
    </>
  )
}

function ScopeDialog({ open, now, vols, onClose }: { open: boolean; now: string[]; vols: Volume[]; onClose: () => void }) {
  const [all, setAll] = useState(true)
  const [list, setList] = useState<string[]>([])
  const [picking, setPicking] = useState(false)
  const [was, setWas] = useState(false)
  if (open !== was) {
    setWas(open)
    if (open) {
      setAll(!now.length)
      setList(now)
    }
  }
  const add = (p: string) => !list.includes(p) && setList([...list, p])
  const left = vols.filter((x) => !list.includes(x.path) && !x.kind)
  const save = async () => {
    if (await setScanPaths(all ? [] : list)) onClose()
  }
  return (
    <Dialog
      open={open}
      onClose={onClose}
      title={t`Scan scope`}
      footer={
        <DialogActions onCancel={onClose} onClick={() => void save()} disabled={!all && !list.length}>
          {t`Save`}
        </DialogActions>
      }
    >
      <Segmented
        label={t`Scan scope`}
        value={all ? 'all' : 'some'}
        onChange={(x) => setAll(x === 'all')}
        options={[
          { id: 'all', name: t`All storage pools` },
          { id: 'some', name: t`Selected locations` },
        ]}
      />
      {all ? (
        <p className="mt-4 text-[13px] leading-5 text-sub">{t`Scans all storage pools and the system drive's data folder. New storage pools are added automatically.`}</p>
      ) : (
        <>
          <div className="mt-4 divide-y divide-edge rounded-lg border border-edge">
            {list.map((p) => (
              <div key={p} className="flex h-11 items-center gap-3 pr-2 pl-4 text-sm">
                <span className="min-w-0 flex-1 truncate">{label(p, vols)}</span>
                <Button size="sm" variant="ghost" onClick={() => setList(list.filter((x) => x !== p))}>
                  {t`Remove`}
                </Button>
              </div>
            ))}
            {!list.length && <div className="px-4 py-3 text-sm text-sub">{t`Nothing added yet`}</div>}
          </div>
          <div className="mt-4 flex flex-wrap gap-2">
            {left.map((x) => (
              <button
                key={x.path}
                type="button"
                onClick={() => add(x.path)}
                className="inline-flex h-8 items-center rounded-md border border-edge bg-field px-3 text-sm transition-colors hover:border-ink/30"
              >
                + {x.name}
              </button>
            ))}
            <button type="button" onClick={() => setPicking(true)} className="inline-flex h-8 items-center rounded-md border border-edge bg-field px-3 text-sm transition-colors hover:border-ink/30">
              + {t`Choose folder`}
            </button>
          </div>
        </>
      )}
      <PathPicker vols={vols.filter((x) => !x.kind)} open={picking} title={t`Choose a folder to scan`} onClose={() => setPicking(false)} onPick={(p) => (add(p), setPicking(false))} />
    </Dialog>
  )
}
