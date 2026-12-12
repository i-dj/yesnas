import { useEffect, useState } from 'react'
import { snapAction } from '../../../api/snaps'
import type { Pool } from '../../../api/types'
import { Checkbox, Field, Input, Select } from '../../../components/form'
import { Dialog } from '../../../components/overlay'
import { DialogActions } from '../../../components/ui'
import { t } from '../../../lib/i18n'

/** Take a snapshot now */
export function CreateDialog({ open, pools: ps, initial, onClose }: { open: boolean; pools: Pool[]; initial: string; onClose: () => void }) {
  const [pool, setPool] = useState('')
  const [name, setName] = useState('')
  const [locked, setLocked] = useState(false)
  useEffect(() => {
    if (!open) return
    setPool(ps.some((p) => p.id === initial) ? initial : (ps[0]?.id ?? ''))
    setName('')
    setLocked(false)
  }, [open])
  const [saving, setSaving] = useState(false)
  return (
    <Dialog
      open={open}
      onClose={onClose}
      title={t`Take snapshot`}
      size="sm"
      footer={
        <DialogActions onCancel={onClose} form="snap-form" loading={saving}>
          {t`Create`}
        </DialogActions>
      }
    >
      <form
        id="snap-form"
        className="space-y-4"
        onSubmit={(e) => {
          e.preventDefault()
          if (saving) return
          setSaving(true)
          void snapAction('create', { pool, name, locked }, t`Snapshot taken`).then((ok) => (setSaving(false), ok && onClose()))
        }}
      >
        <Field label={t`Pool`}>{(id) => <Select id={id} value={pool} onChange={setPool} options={ps.map((p) => ({ id: p.id, name: p.name }))} />}</Field>
        <Field label={t`Name`}>{(id) => <Input id={id} value={name} onChange={(e) => setName(e.target.value)} placeholder={t`Optional, e.g. Before system update`} autoComplete="off" />}</Field>
        <Checkbox checked={locked} onChange={setLocked}>
          <span className="text-sm">{t`Lock`}</span>
          <span className="block text-xs text-sub">{t`Won't be cleaned up by the schedule`}</span>
        </Checkbox>
      </form>
    </Dialog>
  )
}
