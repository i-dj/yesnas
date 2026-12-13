import { useEffect, useState } from 'react'
import { confirmState, promptState } from '../lib/confirm'
import { useStore } from '../lib/store'
import { Checkbox, Field, Input } from './form'
import { Dialog } from './overlay'
import { Button } from './ui'
import { useLast } from '../lib/hooks'
import { cn } from '../lib/cn'
import { t } from '../lib/i18n'

/** Host for the global confirm / prompt dialogs: driven by confirm() and prompt() */
export function ConfirmHost() {
  return (
    <>
      <ConfirmDialog />
      <PromptDialog />
    </>
  )
}

function ConfirmDialog() {
  const req = useStore(confirmState)
  const shown = useLast(req)
  const [typed, setTyped] = useState('')
  const [picked, setPicked] = useState<string[]>([])
  useEffect(() => {
    if (!req) return
    setTyped('')
    setPicked([])
  }, [req])

  const close = (ok: boolean, ids = picked) => {
    req?.resolve(ok, ids)
    confirmState.set(null)
  }
  const blocked = !!shown?.requireText && typed !== shown.requireText

  return (
    <Dialog
      open={!!req}
      onClose={() => close(false)}
      size="sm"
      title={shown?.title}
      desc={shown?.desc}
      footer={
        <>
          <Button onClick={() => close(false)}>{shown?.cancelText ?? t`Cancel`}</Button>
          {shown?.otherText && <Button onClick={() => close(true, ['other'])}>{shown.otherText}</Button>}
          <Button variant={shown?.danger ? 'danger' : 'primary'} disabled={blocked} onClick={() => close(true)} data-autofocus>
            {shown?.confirmText ?? t`OK`}
          </Button>
        </>
      }
    >
      {shown?.items && (
        <ul className="mb-5 divide-y divide-tint/[0.06] border-y border-tint/[0.06]">
          {shown.items.map((it, i) => (
            <li key={i} className="flex items-center gap-3 py-2.5 text-[13px]">
              {it.sub && <span className="w-16 shrink-0 text-sub">{it.sub}</span>}
              <span className="min-w-0 flex-1">
                <span className="block truncate">{it.name}</span>
                {it.note && <span className="mt-0.5 block truncate text-xs text-sub">{it.note}</span>}
              </span>
              {it.meta && <span className="shrink-0 tabular-nums text-sub">{it.meta}</span>}
            </li>
          ))}
          {shown.more && <li className="py-2.5 text-xs text-sub">{shown.more}</li>}
        </ul>
      )}
      {shown?.code && (
        <pre className="mb-5 max-h-60 overflow-auto rounded-lg border border-edge bg-canvas/60 p-3 font-mono text-xs leading-5 text-sub">
          {shown.code.split('\n').map((l, i) => (
            <span key={i} className={cn('block min-h-5', l.startsWith('+') ? 'text-ok' : l.startsWith('-') && 'text-red-300')}>
              {l}
            </span>
          ))}
        </pre>
      )}
      {shown?.options && (
        <div className="mb-5 space-y-3">
          {shown.options.map((o) => (
            <Checkbox key={o.id} disabled={o.disabled} checked={picked.includes(o.id)} onChange={(on) => setPicked((l) => (on ? [...l, o.id] : l.filter((x) => x !== o.id)))}>
              <span className={o.disabled ? 'text-sub' : undefined}>{o.label}</span>
              {o.hint && <span className="mt-0.5 block text-xs leading-5 break-all whitespace-pre-line text-sub">{o.hint}</span>}
            </Checkbox>
          ))}
        </div>
      )}
      {shown?.requireText && (
        <form
          onSubmit={(e) => {
            e.preventDefault()
            if (!blocked) close(true)
          }}
        >
          <p className="mb-2 text-[13px] text-sub">
            {t`Type@verb`} <span className="font-medium text-ink">{shown.requireText}</span> {t`to confirm`}
          </p>
          <Input value={typed} onChange={(e) => setTyped(e.target.value)} placeholder={shown.requireText} autoComplete="off" spellCheck={false} />
        </form>
      )}
    </Dialog>
  )
}

function PromptDialog() {
  const req = useStore(promptState)
  const shown = useLast(req)
  const [value, setValue] = useState('')
  const [tried, setTried] = useState(false)
  useEffect(() => {
    if (!req) return
    setValue(req.value ?? '')
    setTried(false)
  }, [req])

  const close = (v: string | null) => {
    req?.resolve(v)
    promptState.set(null)
  }
  const error = shown?.validate?.(value) ?? (!value.trim() ? t`Can't be empty` : '')
  const submit = () => {
    setTried(true)
    if (!error) close(value.trim())
  }

  return (
    <Dialog
      open={!!req}
      onClose={() => close(null)}
      size="sm"
      title={shown?.title}
      desc={shown?.desc}
      footer={
        <>
          <Button onClick={() => close(null)}>{t`Cancel`}</Button>
          <Button variant="primary" type="submit" form="prompt-form">
            {shown?.confirmText ?? t`OK`}
          </Button>
        </>
      }
    >
      <form
        id="prompt-form"
        onSubmit={(e) => {
          e.preventDefault()
          submit()
        }}
      >
        <Field label={shown?.label} error={tried && error}>
          {(id) => (
            <Input id={id} value={value} onChange={(e) => setValue(e.target.value)} placeholder={shown?.placeholder} invalid={tried && !!error} autoComplete="off" onFocus={(e) => e.target.select()} />
          )}
        </Field>
      </form>
    </Dialog>
  )
}
