import { toast } from './toast'
import { t } from './i18n'
import { report } from './report'

/** Call the API; on failure throw with the server's reason */
export async function request<T>(path: string, method = 'GET', body?: unknown): Promise<T> {
  const res = await fetch(path, { method, body: body === undefined ? undefined : JSON.stringify(body) }).catch(() => null)
  const out = await res?.json().catch(() => null)
  if (res && res.status >= 500) report({ kind: 'error', message: `${method} ${path.split('?')[0]}: ${out?.error || `HTTP ${res.status}`}`, detail: `${method} ${path}`, status: res.status })
  if (!res?.ok || !out) throw new Error(out?.error || t`Can't connect to the server`)
  return out
}

export const failed = (e: unknown, title = t`Something went wrong`) => void toast.error(title, { desc: (e as Error).message, duration: 8000 })

/** Title for the failure toast, derived from the success message where possible; otherwise "Something went wrong" */
const failTitle = (done: string) => {
  // only Chinese success messages of the form "<done><verb>" turn into "<verb><failed>"; written as escapes to keep Chinese out of the code
  const m = /^\u5df2(?!\u7ecf)([^\uff0c\u3002,]+)/.exec(done)
  return m ? `${m[1].trim()}\u5931\u8d25` : t`Something went wrong`
}

/** Wait for a change to finish: on success show done (nothing if empty) and return the result; on failure show the reason and return null */
export async function attempt<T>(work: Promise<T>, done = '', desc?: string, fail = failTitle(done)): Promise<T | null> {
  try {
    const out = await work
    if (done) toast.ok(done, desc ? { desc } : undefined)
    return out
  } catch (e) {
    failed(e, fail)
    return null
  }
}
