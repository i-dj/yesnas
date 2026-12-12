import { lazy, Suspense } from 'react'
import type { Container } from '../../api/types'
import { Dialog } from '../../components/overlay'
import { iconOf } from '../../lib/catalog'
import { useLast } from '../../lib/hooks'
import { t } from '../../lib/i18n'
import { AppIcon } from './AppIcon'

/** The terminal code is large, so it is downloaded only when opened */
const Term = lazy(() => import('../../components/Term').then((m) => ({ default: m.Term })))

/** Terminal inside the container, like docker exec -it; closing the window disconnects */
export function ContainerShell({ c, onClose }: { c: Container | null; onClose: () => void }) {
  const shown = useLast(c)
  if (!shown) return null
  return (
    <Dialog
      open={!!c}
      onClose={onClose}
      size="xl"
      title={
        <span className="flex items-center gap-2.5">
          <AppIcon slug={iconOf(shown.image)} name={shown.name} size={26} />
          {shown.name}
          <span className="font-mono text-[13px] font-normal text-sub">· {t`Terminal`}</span>
        </span>
      }
    >
      <div className="-mx-6 -mt-2 -mb-6 overflow-hidden border-t border-edge">
        <Suspense fallback={<div className="h-[min(520px,62vh)]" />}>{c && <Term key={c.id} path={`containers/${c.id}`} className="h-[min(520px,62vh)]" onExit={onClose} />}</Suspense>
      </div>
    </Dialog>
  )
}
