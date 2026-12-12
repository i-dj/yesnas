import { account, loadAccount } from '../api/auth'
import { disks } from '../api/live'
import { manage } from '../api/pools'
import { power } from '../api/system'
import type { Pool } from '../api/types'
import { confirm } from '../lib/confirm'
import { t } from '../lib/i18n'
import { useStore } from '../lib/store'

/** Storage pools that can hold the USB stick system: Btrfs, mounted, not encrypted */
const keepsSystem = (p: Pool) => p.fs === 'btrfs' && !!p.mount && !p.enc && !p.system && !p.doing

/** Show a notice at the top of the page when the USB stick system's changes aren't saved on a storage pool */
export function LiveStorage() {
  const state = useStore(account)?.storage
  const pools = (useStore(disks)?.pools ?? []).filter(keepsSystem)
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
  const save = async (p: Pool) => {
    const ok = await confirm({
      title: t`Keep the system on ${p.name}?`,
      desc: t`Accounts, settings and the database are copied to this pool, and the database pauses for a few seconds. From then on the system starts from here and nothing is lost on restart.`,
      confirmText: t`Save`,
    })
    if (ok && (await manage('system', '', { pool: p.id }))) void loadAccount()
  }
  return (
    <p role="alert" className={`page flex flex-wrap items-center gap-x-3 pt-3 text-[13px] ${state === 'unavailable' ? 'text-red-300' : 'text-orange-300'}`}>
      {state === 'unavailable'
        ? t`The pool that keeps the system wasn't found. Changes made now are lost on restart.`
        : t`Temporary mode: accounts, settings and the database are only in memory and are lost on restart.`}
      {pools.length ? (
        pools.slice(0, 3).map((p) => (
          <button key={p.id} type="button" className="font-medium underline-offset-4 hover:underline" onClick={() => void save(p)}>
            {t`Keep on ${p.name}`}
          </button>
        ))
      ) : (
        <a href="#/nas?tab=disks" className="font-medium underline-offset-4 hover:underline">
          {t`Keep it when you create a pool`}
        </a>
      )}
    </p>
  )
}
