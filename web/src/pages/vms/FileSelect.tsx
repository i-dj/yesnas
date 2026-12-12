import { useEffect, useState } from 'react'
import { loadSharing, sharing } from '../../api/sharing'
import type { Iso } from '../../api/vms'
import { Select } from '../../components/form'
import { PathPicker } from '../../components/PathPicker'
import { disk as size } from '../../lib/format'
import { t } from '../../lib/i18n'
import { useStore } from '../../lib/store'

const BROWSE = '?'

/** Files found automatically, or pick one yourself in a folder; ext is the selectable extensions, empty is the text when nothing is chosen, once means it cannot be cleared after choosing */
export function FileSelect({
  ext = '.iso',
  title = t`Choose ISO file`,
  files,
  value,
  onChange,
  empty,
  once,
  ...p
}: {
  ext?: string
  title?: string
  files: Iso[]
  value: string
  onChange: (path: string) => void
  empty: string
  once?: boolean
  id?: string
  label?: string
  size?: 'sm'
  className?: string
  disabled?: boolean
}) {
  const vols = useStore(sharing)?.volumes ?? []
  const [browsing, setBrowsing] = useState(false)
  useEffect(() => void loadSharing(), [])
  const missing = value && !files.some((x) => x.path === value) ? [{ id: value, name: value.split('/').pop() ?? value }] : []
  return (
    <>
      <Select
        {...p}
        value={value}
        onChange={(x) => (x === BROWSE ? setBrowsing(true) : onChange(x))}
        options={[
          ...(once && value ? [] : [{ id: '', name: empty }]),
          ...missing,
          ...files.map((x) => ({ id: x.path, name: x.name, sub: size(x.size) })),
          { id: BROWSE, name: t`Choose from folder…` },
        ]}
      />
      <PathPicker ext={ext} vols={vols} open={browsing} value={value || files[0]?.path} title={title} onClose={() => setBrowsing(false)} onPick={onChange} />
    </>
  )
}
