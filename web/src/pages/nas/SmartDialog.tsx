import type { Disk } from '../../api/types'
import { Dialog } from '../../components/overlay'
import { Button, Callout } from '../../components/ui'
import { cn } from '../../lib/cn'
import { t } from '../../lib/i18n'

const ROW = 'grid grid-cols-[40px_minmax(0,1fr)_56px_56px_88px] gap-x-4 px-3.5 py-2.5 text-xs'
const num = (n: number) => (n < 0 ? '—' : n)

export function SmartDialog({ disk: d, open, onClose }: { disk: Disk; open: boolean; onClose: () => void }) {
  const s = d.smart
  if (!s) return null
  const weak = s.attrs.filter((a) => a.warn).length
  return (
    <Dialog
      open={open}
      onClose={onClose}
      size="lg"
      title={`S.M.A.R.T. · ${d.bay}`}
      desc={t`${d.model} · Serial number ${d.serial}`}
      footer={
        <Button variant="primary" onClick={onClose}>
          {t`Done`}
        </Button>
      }
    >
      <Callout tone={s.failed ? 'bad' : s.warn ? 'warn' : 'ok'} title={weak ? t`${weak} attributes need attention` : s.warn ? t`This drive needs attention` : t`All attributes normal`}>
        {s.warn || t`This drive is in good shape.`}
      </Callout>
      <div className="mt-5 overflow-hidden rounded-lg border border-edge">
        <div className={cn(ROW, 'border-b border-edge text-sub')}>
          <span>ID</span>
          <span>{t`Attribute`}</span>
          <span className="text-right">{t`Current`}</span>
          <span className="text-right">{t`Threshold`}</span>
          <span className="text-right">{t`Raw value`}</span>
        </div>
        {s.attrs.map((a) => (
          <div key={`${a.id}-${a.name}`} className={cn(ROW, 'items-center border-t border-edge font-mono first:border-t-0')}>
            <span className="text-mute">{a.id || '—'}</span>
            <span className="truncate font-sans text-[13px]">{a.name}</span>
            <span className={cn('text-right', a.warn && 'text-orange-300')}>{num(a.cur)}</span>
            <span className="text-right text-sub">{num(a.min)}</span>
            <span className={cn('truncate text-right', a.warn ? 'text-orange-300' : 'text-sub')} title={a.raw}>
              {a.raw}
            </span>
          </div>
        ))}
      </div>
    </Dialog>
  )
}
