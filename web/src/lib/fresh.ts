import { toast } from './toast'
import { t } from './i18n'

/** The entry script's file name has a hash, so the name changes when the content changes */
const ENTRY = /\/assets\/index-[\w-]+\.js/
let told = ''

/** On each connect to the server: if the open page is older than the server's, prompt to refresh; prompt only once per version */
export async function checkFresh() {
  const mine = document.querySelector<HTMLScriptElement>('script[type=module][src]')?.src.match(ENTRY)?.[0]
  if (!mine) return // no hash in development
  const page = await fetch('/', { cache: 'no-cache' }).then(
    (r) => (r.ok ? r.text() : ''),
    () => '',
  )
  const now = page.match(ENTRY)?.[0]
  if (!now || now === mine || now === told) return
  told = now
  toast.info(t`New version available`, { desc: t`Refresh the page to use it`, duration: 0, action: { label: t`Refresh`, onClick: () => location.reload() } })
}
