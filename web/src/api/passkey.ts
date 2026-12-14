import { finishSignIn, post, type Account } from './auth'
import { t } from '../lib/i18n'

/** One saved passkey; name is the device it was added on, store where it is kept; times are in milliseconds, used is 0 when never used */
export type Passkey = { id: string; name: string; domain: string; store?: string; created: number; used: number }

type Begin = { key: string; options: { publicKey: Record<string, any> } }
type Desc = { id: string; type: string; transports?: string[] }

const enc = (b: ArrayBuffer) =>
  btoa(String.fromCharCode(...new Uint8Array(b)))
    .replace(/\+/g, '-')
    .replace(/\//g, '_')
    .replace(/=+$/, '')
const dec = (s: string) => Uint8Array.from(atob(s.replace(/-/g, '+').replace(/_/g, '/')), (c) => c.charCodeAt(0))
const descs = (l?: Desc[]) => (l ?? []).map((x) => ({ ...x, id: dec(x.id) })) as PublicKeyCredentialDescriptor[]

/** Passkeys only work on a domain over HTTPS (or localhost), never on an IP address */
export function passkeyHere() {
  const h = location.hostname
  return !!window.PublicKeyCredential && (h === 'localhost' || (location.protocol === 'https:' && h.includes('.') && /[a-z]/i.test(h.split('.').pop() ?? '')))
}

/** A name for the passkey from the device it is made on; it can't be read from the passkey itself */
function device() {
  const u = navigator.userAgent
  for (const [re, name] of [
    [/iPhone/, 'iPhone'],
    [/iPad/, 'iPad'],
    [/Android/, 'Android'],
    [/Mac/, 'Mac'],
    [/Windows/, 'Windows'],
    [/Linux/, 'Linux'],
  ] as const)
    if (re.test(u)) return name
  return ''
}

/** null means the person closed the system prompt, which needs no message */
function failed(e: unknown): string | null {
  const name = (e as Error)?.name
  if (name === 'NotAllowedError' || name === 'AbortError') return null
  if (name === 'InvalidStateError') return t`This device already has a passkey for this account`
  return t`This browser can't use passkeys here`
}

/** Saved passkeys and the domain this page is on (empty when passkeys can't be added here) */
export async function loadPasskeys(): Promise<{ list: Passkey[]; domain: string } | null> {
  const r = await fetch('/api/v1/auth/passkeys').catch(() => null)
  return r?.ok ? r.json() : null
}

/** Add a passkey on this device; returns empty on success, the reason on failure, null when cancelled */
export async function addPasskey(password: string): Promise<string | null> {
  const r = await post<Begin>('passkeys/add', { password })
  if (typeof r === 'string') return r
  const o = r.options.publicKey
  let c: PublicKeyCredential
  try {
    c = (await navigator.credentials.create({
      publicKey: { ...o, challenge: dec(o.challenge), user: { ...o.user, id: dec(o.user.id) }, excludeCredentials: descs(o.excludeCredentials) } as unknown as PublicKeyCredentialCreationOptions,
    })) as PublicKeyCredential
  } catch (e) {
    return failed(e)
  }
  const res = c.response as AuthenticatorAttestationResponse
  const body = {
    id: c.id,
    rawId: enc(c.rawId),
    type: c.type,
    response: { clientDataJSON: enc(res.clientDataJSON), attestationObject: enc(res.attestationObject), transports: res.getTransports?.() ?? [] },
    clientExtensionResults: c.getClientExtensionResults(),
  }
  const done = await post(`passkeys/add/${r.key}?name=${encodeURIComponent(device())}`, body)
  return typeof done === 'string' ? done : ''
}

export async function removePasskey(id: string) {
  const r = await post('passkeys/remove', { id })
  return typeof r === 'string' ? r : ''
}

/** Sign in with a passkey on this device; returns the name on success, or the reason, or null when cancelled */
export async function passkeySignIn(remember: boolean): Promise<{ name?: string; error?: string } | null> {
  const r = await post<Begin>('passkey', {})
  if (typeof r === 'string') return { error: r }
  const o = r.options.publicKey
  let c: PublicKeyCredential
  try {
    c = (await navigator.credentials.get({
      publicKey: { ...o, challenge: dec(o.challenge), allowCredentials: descs(o.allowCredentials) } as unknown as PublicKeyCredentialRequestOptions,
    })) as PublicKeyCredential
  } catch (e) {
    const why = failed(e)
    return why === null ? null : { error: why }
  }
  const res = c.response as AuthenticatorAssertionResponse
  const body = {
    id: c.id,
    rawId: enc(c.rawId),
    type: c.type,
    response: {
      clientDataJSON: enc(res.clientDataJSON),
      authenticatorData: enc(res.authenticatorData),
      signature: enc(res.signature),
      userHandle: res.userHandle ? enc(res.userHandle) : undefined,
    },
    clientExtensionResults: c.getClientExtensionResults(),
  }
  const out = await post<Account>(`passkey/${r.key}${remember ? '?remember=1' : ''}`, body)
  if (typeof out === 'string') return { error: out }
  await finishSignIn(out)
  return { name: out.name }
}
