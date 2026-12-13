import { createStore } from '../lib/store'
import { toast } from '../lib/toast'
import { request } from '../lib/http'
import { t } from '../lib/i18n'

export type PushKind = 'bark' | 'wecom' | 'telegram' | 'serverchan'
/** icon and QR code are in public/push; the QR content is the url, so regenerate it when the url changes */
export const PUSH_KINDS: { id: PushKind; name: string; field: string; placeholder: string; icon: string; app: string; note: string; url: string; scan: string; steps: string[] }[] = [
  {
    id: 'bark',
    name: t`Bark (iPhone)`,
    field: t`Device key`,
    placeholder: t`Copy it from the Bark app`,
    icon: 'bark.jpg',
    app: 'Bark',
    note: t`Free`,
    url: 'https://apps.apple.com/app/id1403753865',
    scan: t`Scan to download`,
    steps: [t`Scan with your iPhone to install`, t`Open the app, allow notifications and register the device`, t`Copy the sample URL from the home screen and paste it below`],
  },
  {
    id: 'serverchan',
    name: t`ServerChan (WeChat)`,
    field: 'SendKey',
    placeholder: 'SCT…',
    icon: 'serverchan.png',
    app: t`ServerChan`,
    note: t`5 free messages a day, no app needed`,
    url: 'https://sct.ftqq.com/sendkey',
    scan: t`Open website`,
    steps: [t`Open the website on your computer`, t`Scan with WeChat to sign in`, t`Copy the SendKey and paste it below`],
  },
  {
    id: 'wecom',
    name: t`WeCom bot`,
    field: t`Webhook URL`,
    placeholder: 'https://qyapi.weixin.qq.com/cgi-bin/webhook/send?key=…',
    icon: 'wecom.jpg',
    app: t`WeCom`,
    note: t`Free`,
    url: 'https://work.weixin.qq.com/',
    scan: t`Scan to download`,
    steps: [t`Install, sign in and create an internal group`, t`In the group settings, add a group bot (message push)`, t`Copy the webhook URL and paste it below`],
  },
  {
    id: 'telegram',
    name: t`Telegram bot`,
    field: t`Bot token and chat ID`,
    placeholder: '123456:ABC…/987654321',
    icon: 'telegram.jpg',
    app: 'Telegram',
    note: t`Free, requires access to Telegram`,
    url: 'https://t.me/BotFather',
    scan: t`Open BotFather`,
    steps: [t`Scan to open BotFather and send /newbot to get a token`, t`Open your new bot and tap Start`, t`Get your ID from @userinfobot and enter it as token/ID`],
  },
]

/** What Bark's home page copies is a whole example URL; extract the Key from it; a self-hosted server's address stays unchanged */
export const pushKey = (kind: PushKind, v: string) => (kind === 'bark' && v.trim().match(/^https:\/\/api\.day\.app\/([\w-]+)/)?.[1]) || v.trim()

/** saved means the server already has the key; the key itself is never returned */
export type MailSettings = { enabled: boolean; host: string; port: number; security: 'ssl' | 'starttls' | 'none'; user: string; pass: string; saved: boolean; from: string; to: string }
export type Notify = {
  push: { enabled: boolean; kind: PushKind; key: string; saved: boolean }
  mail: MailSettings
  webhook: { enabled: boolean; url: string }
  quiet: boolean
  events: { disk: boolean; backup: boolean; login: boolean; update: boolean; security: boolean; apps: boolean; remote: boolean }
  /** Kind of event → channels it isn't sent to; urgent alerts go to every channel */
  off?: Partial<Record<keyof Notify['events'], Channel[]>>
  /** Channel name → reason for the most recent send failure */
  errors: Record<string, string>
}

const PATH = '/api/v1/notify'

export type Channel = 'push' | 'mail' | 'webhook'
export const CHANNELS: Channel[] = ['push', 'mail', 'webhook']

export const notify = createStore<Notify | null>(null)
export const loadNotify = () => request<Notify>(PATH).then(notify.set, () => {})
export const channelCount = (n: Notify) => [n.push, n.mail, n.webhook].filter((c) => c.enabled).length

export async function saveNotify(patch: Partial<Notify>, done: string, desc?: string) {
  try {
    notify.set(await request<Notify>(PATH, 'PUT', { ...notify.get(), ...patch }))
    toast.ok(done, desc ? { desc } : undefined)
    return true
  } catch (e) {
    toast.error(t`Couldn't save`, { desc: (e as Error).message })
    return false
  }
}

/** Send a test notification with unsaved settings; tests only the channels in patch */
export async function testNotify(patch?: Partial<Notify>) {
  const n = notify.get()
  if (!n) return
  const only = patch && { push: { ...n.push, enabled: false }, mail: { ...n.mail, enabled: false }, webhook: { ...n.webhook, enabled: false }, ...patch }
  try {
    const { sent } = await request<{ sent: number }>(`${PATH}/test`, 'POST', { ...n, ...only })
    toast.ok(t`Test notification sent`, { desc: patch ? t`Check that it arrived` : t`Sent to ${sent} channels` })
  } catch (e) {
    toast.error(t`Couldn't send test notification`, { desc: (e as Error).message, duration: 10_000 })
  }
}
