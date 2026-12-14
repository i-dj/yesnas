import { toast } from './toast'
import { t } from './i18n'

/** When opened via http://LAN-IP the browser doesn't provide navigator.clipboard, so fall back to the old way of copying */
function legacyCopy(text: string) {
  const el = document.createElement('textarea')
  el.value = text
  el.style.cssText = 'position:fixed;opacity:0'
  const focused = document.activeElement as HTMLElement | null
  document.body.append(el)
  el.select()
  const ok = document.execCommand('copy')
  el.remove()
  focused?.focus()
  return ok
}

/** Copy to the clipboard and show the result; desc defaults to the copied content; action adds a button to the result, shown longer */
export async function copyText(text: string, msg = t`Copied`, desc: string | undefined = text, action?: { label: string; onClick: () => void }) {
  let ok = true
  try {
    if (navigator.clipboard) await navigator.clipboard.writeText(text)
    else ok = legacyCopy(text)
  } catch {
    ok = legacyCopy(text)
  }
  if (ok) toast.ok(msg, action ? { desc, action, duration: 10_000 } : { desc })
  else toast.error(t`Couldn't copy`, { desc: t`The browser didn't allow clipboard access` })
}
