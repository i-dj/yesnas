import { useEffect, useRef, useState } from 'react'
import { account, post } from '../api/auth'
import { viewUrl } from '../api/files'
import { loadSharing, sharing } from '../api/sharing'
import { Passkeys, PasswordDialog, TwoDialog } from '../components/Account'
import { Avatar } from '../components/Avatar'
import { PRESETS } from '../components/avatarPresets'
import { ICON } from '../components/icons'
import { Menu } from '../components/overlay'
import { PathPicker } from '../components/PathPicker'
import { SettingRow, SettingsPanel } from '../components/Settings'
import { Button, EmptyState } from '../components/ui'
import { cn } from '../lib/cn'
import { t } from '../lib/i18n'
import { mdhm } from '../lib/format'
import { useStore } from '../lib/store'
import { toast } from '../lib/toast'

type Event = { id: number; t: number; level: string; source: string; msg: string }

/** Crop the image to a square, scale to 256 pixels, save as a data URL */
async function shrink(blob: Blob) {
  const img = await createImageBitmap(blob)
  const side = Math.min(img.width, img.height)
  const c = document.createElement('canvas')
  c.width = c.height = 256
  c.getContext('2d')!.drawImage(img, (img.width - side) / 2, (img.height - side) / 2, side, side, 0, 0, 256, 256)
  const webp = c.toDataURL('image/webp', 0.85)
  return webp.startsWith('data:image/webp') ? webp : c.toDataURL('image/jpeg', 0.85)
}

async function saveAvatar(avatar: string, done: string) {
  const out = await post<{ avatar: string }>('avatar', { avatar })
  if (typeof out === 'string') return void toast.error(t`Couldn't save avatar`, { desc: out })
  account.set((a) => (a ? { ...a, avatar: out.avatar } : a))
  toast.ok(done)
}

/** Profile: avatar, password, two-step verification, own activity log */
export function Me() {
  const me = useStore(account)
  const all = useStore(sharing)
  const user = all?.users.find((u) => u.name === all.me)
  const name = me?.name ?? ''
  const [password, setPassword] = useState(false)
  const [two, setTwo] = useState(false)
  const [rebind, setRebind] = useState(false)
  const [picking, setPicking] = useState(false)
  const [log, setLog] = useState<Event[] | null>(null)
  const file = useRef<HTMLInputElement>(null)

  useEffect(() => {
    if (!name) return
    fetch(`/api/v1/events?actor=${encodeURIComponent(name)}&limit=12`)
      .then((r) => r.json())
      .then(
        (j: { list: Event[] }) => setLog(j.list ?? []),
        () => setLog([]),
      )
  }, [name])
  // rebind: close first, and once closed successfully open the setup
  const closeTwo = async () => {
    setTwo(false)
    if (!rebind) return
    setRebind(false)
    await loadSharing()
    const s = sharing.get()
    if (!s?.users.find((u) => u.name === s.me)?.two) setTwo(true)
  }

  const upload = async (blob: Blob) => {
    try {
      await saveAvatar(await shrink(blob), t`Avatar changed`)
    } catch {
      toast.error(t`Can't read this image`, { desc: t`Try a JPG, PNG or WebP image` })
    }
  }
  const fromNas = async (path: string) => {
    setPicking(false)
    const res = await fetch(viewUrl(path)).catch(() => null)
    if (!res?.ok) return void toast.error(t`Can't read this image`)
    await upload(await res.blob())
  }

  return (
    <div className="page pb-16">
      <div className="flex items-center gap-5 pt-1 md:pt-8">
        <Avatar value={me?.avatar} name={name} className="size-16 text-2xl" />
        <div className="min-w-0">
          <h1 className="truncate text-[28px] leading-tight font-semibold tracking-tight">{name}</h1>
          <p className="mt-1 text-[13px] text-sub">{me?.admin ? t`Admin` : t`Member`}</p>
        </div>
      </div>

      <div className="mt-8 grid grid-cols-[minmax(0,1fr)] gap-6 lg:grid-cols-2">
        <SettingsPanel title={t`Avatar`}>
          <div className="flex h-full flex-col">
            <div className="flex flex-1 items-center px-5 py-4">
              <div className="grid w-full grid-cols-10 gap-x-2.5 gap-y-4 max-sm:grid-cols-5">
                {PRESETS.map((p) => {
                  const on = me?.avatar === `preset:${p.id}`
                  return (
                    <button
                      key={p.id}
                      type="button"
                      aria-pressed={on}
                      onClick={() => !on && void saveAvatar(`preset:${p.id}`, t`Avatar changed`)}
                      className="group flex min-w-0 flex-col items-center gap-1.5"
                    >
                      <span className={cn('w-full rounded-full p-0.5 transition-shadow', on ? 'ring-2 ring-accent' : 'group-hover:ring-2 group-hover:ring-tint/20')}>
                        <Avatar value={`preset:${p.id}`} name={name} className="aspect-square w-full" />
                      </span>
                      <span className={cn('text-[11px] whitespace-nowrap transition-colors', on ? 'text-ink' : 'text-sub group-hover:text-ink')}>{p.name}</span>
                    </button>
                  )
                })}
              </div>
            </div>
            <SettingRow title={t`Your own picture`} desc={t`Cropped to a square`}>
              <div className="flex gap-2">
                {me?.avatar && (
                  <Button size="sm" variant="ghost" onClick={() => void saveAvatar('', t`Avatar removed`)}>
                    {t`Remove`}
                  </Button>
                )}
                <Menu
                  label={t`Upload avatar`}
                  trigger={(p) => (
                    <Button {...p} size="sm" icon={ICON.upload}>
                      {t`Upload`}
                    </Button>
                  )}
                  items={[
                    { label: t`From this computer`, icon: ICON.upload, onSelect: () => file.current?.click() },
                    { label: t`From a storage pool`, icon: ICON.folder, onSelect: () => setPicking(true) },
                  ]}
                />
              </div>
            </SettingRow>
          </div>
          <input ref={file} type="file" accept="image/jpeg,image/png,image/webp" hidden onChange={(e) => (e.target.files?.[0] && void upload(e.target.files[0]), (e.target.value = ''))} />
        </SettingsPanel>

        <SettingsPanel title={t`Account security`}>
          <SettingRow title={t`Password`} desc={t`Also used to connect to services such as SMB, WebDAV and SSH`}>
            <Button size="sm" onClick={() => setPassword(true)}>
              {t`Change`}
            </Button>
          </SettingRow>
          <SettingRow title={t`Two-factor authentication`} desc={user?.two ? t`On. Sign-in also needs a phone code` : t`Off`}>
            <div className="flex gap-2">
              {user?.two && (
                <Button size="sm" variant="ghost" onClick={() => (setRebind(true), setTwo(true))}>
                  {t`Re-link`}
                </Button>
              )}
              <Button size="sm" onClick={() => (setRebind(false), setTwo(true))}>
                {user?.two ? t`Turn off` : t`Turn on`}
              </Button>
            </div>
          </SettingRow>
          <Passkeys />
        </SettingsPanel>

        <section className="card lg:col-span-2">
          <div className="flex items-center justify-between px-5 pt-4 pb-2">
            <h2 className="text-[15px] font-medium">{t`Activity@log`}</h2>
            <a href={`#/logs?actor=${encodeURIComponent(name)}`} className="text-[13px] text-sub transition-colors hover:text-ink">
              {t`View all`} ›
            </a>
          </div>
          {log && !log.length ? (
            <EmptyState title={t`No activity yet`} />
          ) : (
            <ul className="pb-2">
              {(log ?? []).map((e) => (
                <li key={e.id} className="flex items-baseline gap-4 border-t border-edge px-5 py-2.5 text-[13px] first:border-t-0">
                  <span className="w-24 shrink-0 font-mono text-xs text-sub tabular-nums">{mdhm(e.t)}</span>
                  <span className={cn('min-w-0 flex-1 truncate', e.level === 'error' && 'text-red-300', e.level === 'warn' && 'text-orange-300')}>{e.msg}</span>
                  <span className="shrink-0 text-xs text-sub max-sm:hidden">{e.source}</span>
                </li>
              ))}
            </ul>
          )}
        </section>
      </div>

      <PasswordDialog open={password} onClose={() => setPassword(false)} />
      <TwoDialog open={two} onClose={() => void closeTwo()} on={!!user?.two} />
      <PathPicker ext="jpg,jpeg,png,webp" vols={all?.volumes ?? []} open={picking} title={t`Choose avatar image`} onClose={() => setPicking(false)} onPick={(p) => void fromNas(p)} />
    </div>
  )
}
