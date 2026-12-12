import { createStore } from '../lib/store'
import { toast } from '../lib/toast'
import { request } from '../lib/http'
import { t } from '../lib/i18n'

export type Ddns = { enabled: boolean; provider: string; domain: string; key: string }
export type Remote = {
  /** ready means it is usable */
  my: { on: boolean; ready: boolean; error: string }
  /** auth is the web page for signing in or approving the device, user is the signed-in account */
  tunnel: { on: boolean; state: 'off' | 'starting' | 'login' | 'approve' | 'on' | 'error'; url: string; auth: string; user: string; error: string }
  /** The key is not returned, saved means one exists; at is the time of the last check */
  ddns: Ddns & { saved: boolean; ip: string; at: number; error: string }
  upnp: { on: boolean; port: number; error: string; extra?: number[]; failed?: string }
  /** The router's internet address, empty if unknown */
  wan: { ip: string; public: boolean }
  cert: { ends: number; busy: boolean; error: string }
}

export const DDNS_PROVIDERS = [
  { id: 'cloudflare', name: 'Cloudflare', field: t`API token`, hint: t`Create it in Cloudflare with only the Zone · DNS · Edit permission` },
  { id: 'aliyun', name: t`Alibaba Cloud DNS`, field: 'AccessKey', hint: t`AccessKey ID and secret, separated by a comma` },
  { id: 'dnspod', name: t`Tencent Cloud DNSPod`, field: 'DNSPod Token', hint: t`ID and token, separated by a comma` },
  { id: 'duckdns', name: 'DuckDNS', field: 'Token', hint: t`Shown at the top of the page after you sign in to duckdns.org` },
]

export const remote = createStore<Remote | null>(null)
export const loadRemote = () => request<Remote>('/api/v1/remote').then(remote.set, () => {})

/** Returns empty on success, otherwise the reason */
export async function saveRemote(action: 'my' | 'tunnel' | 'logout' | 'ddns' | 'upnp' | 'cert', body: object, done = '') {
  try {
    remote.set(await request<Remote>(`/api/v1/remote/${action}`, 'POST', body))
    if (done) toast.ok(done)
    return ''
  } catch (e) {
    return (e as Error).message
  }
}
