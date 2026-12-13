import { useState } from 'react'
import { account, loadAccount } from '../api/auth'
import { disks } from '../api/live'
import { manage } from '../api/pools'
import { power } from '../api/system'
import type { Pool } from '../api/types'
import { cn } from '../lib/cn'
import { disk as size } from '../lib/format'
import { t } from '../lib/i18n'
import { useStore } from '../lib/store'
import { Dialog } from './overlay'
import { DialogActions } from './ui'

/** Why a storage pool can't hold the USB stick system; empty when it can. Only Btrfs pools are searched at startup, and an encrypted one isn't unlocked yet */
const unfit = (p: Pool) => (p.doing ? t`Busy` : p.fs !== 'btrfs' ? t`Not Btrfs` : p.enc ? t`Encrypted` : !p.mount ? t`Not mounted` : '')

/** Show a notice at the top of the page when the USB stick system's changes aren't saved on a storage pool */
export function LiveStorage() {
  const state = useStore(account)?.storage
  const pools = (useStore(disks)?.pools ?? []).filter((p) => !p.system)
  const [open, setOpen] = useState(false)
  if (!state) return null
  if (state === 'pending')
    return (
      <p className="page flex flex-wrap items-center gap-x-3 pt-3 text-[13px] text-orange-300">
        {t`System settings are saved to the pool. Restart to apply.`}
        <button type="button" className="font-medium underline-offset-4 hover:underline" onClick={() => void power('reboot')}>
          {t`Restart`}
        </button>
      </p>
    )
  return (
    <p role="alert" className={`page flex flex-wrap items-center gap-x-3 pt-3 text-[13px] ${state === 'unavailable' ? 'text-red-300' : 'text-orange-300'}`}>
      {state === 'unavailable'
        ? t`The pool that keeps the system wasn't found. Changes made now are lost on restart.`
        : t`Choose where to keep the system. Until you do, settings are lost on restart.`}
      <a href="#/nas?tab=disks" className="font-medium underline-offset-4 hover:underline">
        {t`Create storage pool`}
      </a>
      {pools.length > 0 && (
        <button type="button" className="font-medium underline-offset-4 hover:underline" onClick={() => setOpen(true)}>
          {t`Choose storage pool`}
        </button>
      )}
      <KeepDialog open={open} pools={pools} onClose={() => setOpen(false)} />
    </p>
  )
}

/** Pick the storage pool that keeps the system; pools that can't are listed with the reason */
function KeepDialog({ open, pools, onClose }: { open: boolean; pools: Pool[]; onClose: () => void }) {
  const fit = pools.filter((p) => !unfit(p))
  const [picked, setPicked] = useState('')
  const at = fit.some((p) => p.id === picked) ? picked : (fit[0]?.id ?? '')
  const save = async () => {
    if (await manage('system', '', { pool: at })) {
      onClose()
      void loadAccount()
    }
  }
  return (
    <Dialog
      open={open}
      onClose={onClose}
      title={t`Where should the system be kept?`}
      desc={t`Accounts, settings and the database are copied to this pool, and the database pauses for a few seconds. From then on the system starts from here and nothing is lost on restart.`}
      footer={fit.length ? <DialogActions onCancel={onClose} onClick={save}>{t`Save`}</DialogActions> : undefined}
    >
      <div role="radiogroup" aria-label={t`Storage pools`} className="space-y-2">
        {pools.map((p) => {
          const why = unfit(p)
          const on = !why && p.id === at
          return (
            <button
              key={p.id}
              type="button"
              role="radio"
              aria-checked={on}
              disabled={!!why}
              onClick={() => setPicked(p.id)}
              className={cn(
                'flex w-full items-center gap-3 rounded-lg border px-4 py-3 text-left transition-colors',
                on ? 'border-accent/55 bg-accent/[0.05]' : why ? 'cursor-not-allowed border-edge' : 'border-edge hover:border-dash',
              )}
            >
              <span className={cn('flex size-4 shrink-0 items-center justify-center rounded-full border', on ? 'border-accent' : 'border-dash', why && 'opacity-40')}>
                {on && <span className="size-2 rounded-full bg-accent" />}
              </span>
              <span className={cn('min-w-0 flex-1 truncate text-sm', why && 'text-sub')}>{p.name}</span>
              <span className={cn('shrink-0 text-xs', why ? 'text-orange-300' : 'text-sub tabular-nums')}>{why || t`${size(p.free)} free`}</span>
            </button>
          )
        })}
      </div>
      {!fit.length && <p className="mt-4 text-[13px] leading-5 text-sub">{t`The system can only be kept on a Btrfs pool that isn't encrypted. Create one on the Drives page.`}</p>}
    </Dialog>
  )
}
