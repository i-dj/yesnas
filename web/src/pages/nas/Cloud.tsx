import { useState } from 'react'
import { request } from '../../lib/http'
import { containers } from '../../api/live'
import type { NetKind } from '../../api/mounts'
import { Field, Input } from '../../components/form'
import { ICON } from '../../components/icons'
import { Button } from '../../components/ui'
import { cn } from '../../lib/cn'
import { t } from '../../lib/i18n'
import { useStore } from '../../lib/store'

type Cloud = { id: string; name: string; /** How to connect: direct login, built-in WebDAV, or through OpenList */ via: 'login' | 'dav' | 'openlist'; kind: NetKind; host?: string }

export const CLOUDS: Cloud[] = [
  { id: 'drive', name: 'Google Drive', via: 'login', kind: 'drive' },
  { id: 'onedrive', name: 'OneDrive', via: 'login', kind: 'onedrive' },
  { id: 'dropbox', name: 'Dropbox', via: 'login', kind: 'dropbox' },
  { id: 'nutstore', name: t`Nutstore`, via: 'dav', kind: 'webdav', host: 'https://dav.jianguoyun.com/dav' },
  { id: 'aliyun', name: t`Aliyun Drive`, via: 'openlist', kind: 'webdav' },
  { id: 'baidu', name: t`Baidu Netdisk`, via: 'openlist', kind: 'webdav' },
  { id: 'quark', name: t`Quark Drive`, via: 'openlist', kind: 'webdav' },
  { id: '115', name: '115', via: 'openlist', kind: 'webdav' },
]

export function CloudPicker({ value, onChange }: { value: string; onChange: (c: Cloud) => void }) {
  return (
    <div role="radiogroup" aria-label={t`Cloud drive`} className="grid grid-cols-2 gap-1 sm:grid-cols-4">
      {CLOUDS.map((c) => {
        const on = c.id === value
        return (
          <button
            key={c.id}
            type="button"
            role="radio"
            aria-checked={on}
            onClick={() => onChange(c)}
            className={cn('flex h-11 min-w-0 items-center gap-2 rounded-md px-2 text-left text-[13px] transition-colors', on ? 'bg-track text-ink' : 'text-sub hover:bg-tint/[0.04] hover:text-ink')}
          >
            <img src={`/clouds/${c.id}.png`} alt="" draggable={false} className="size-6 shrink-0 rounded-md" />
            <span className="truncate">{c.name.replace(' Drive', '')}</span>
          </button>
        )
      })}
    </div>
  )
}

/** Sign in on the cloud drive's web page, then paste the redirected URL back */
export function CloudLogin({ kind, name, back, error, again, onBack }: { kind: NetKind; name: string; back: string; error: string | false; again: boolean; onBack: (v: string) => void }) {
  const [url, setUrl] = useState('')
  const [busy, setBusy] = useState(false)
  const [problem, setProblem] = useState('')
  const start = async () => {
    setBusy(true)
    setProblem('')
    onBack('')
    // Open the window first and then get the URL, otherwise it is blocked as a popup
    const tab = window.open('', '_blank')
    try {
      const r = await request<{ url: string }>('/api/v1/mounts/login', 'POST', { kind })
      setUrl(r.url)
      if (tab) {
        tab.opener = null
        tab.location.href = r.url
      }
    } catch (e) {
      tab?.close()
      setProblem((e as Error).message)
    }
    setBusy(false)
  }
  return (
    <div className="space-y-5">
      <div className="space-y-2">
        <Button icon={ICON.external} loading={busy} onClick={() => void start()}>
          {again ? t`Sign in to ${name} again` : t`Sign in to ${name}`}
        </Button>
        {problem && (
          <p role="alert" className="text-xs leading-5 break-words text-red-300">
            {problem}
          </p>
        )}
      </div>
      {url && (
        <Field
          label={t`URL after signing in`}
          error={error}
          hint={
            <>
              {t`After you agree, you'll land on a page that doesn't load. That's expected. Copy that page's full URL here. Sign-in page didn't open?`}
              <a href={url} target="_blank" rel="noreferrer" className="text-accent">
                {t`Open it here`}
              </a>
            </>
          }
        >
          {(id) => (
            <Input
              id={id}
              value={back}
              onChange={(e) => onBack(e.target.value.trim())}
              placeholder="http://localhost:53682/?code=…"
              invalid={!!error}
              autoComplete="off"
              spellCheck={false}
              className="font-mono text-[13px]"
            />
          )}
        </Field>
      )}
    </div>
  )
}

/** Port of the running OpenList, 0 if none */
export function useOpenList() {
  const c = useStore(containers)?.find((x) => x.state === 'running' && /openlist|\balist\b/i.test(x.image))
  return c?.ports.find((p) => p.container === 5244 && p.host)?.host ?? 0
}

export function OpenListHint({ name, port }: { name: string; port: number }) {
  return port ? (
    <p className="text-[13px] leading-6 text-sub">
      {t`In`}{' '}
      <a href={`http://${location.hostname}:${port}/@manage/storages`} target="_blank" rel="noreferrer" className="text-accent">
        OpenList
      </a>{' '}
      {t`add ${name}, then enter your OpenList account.`}
    </p>
  ) : (
    <div className="flex flex-wrap items-center justify-between gap-3">
      <p className="text-[13px] text-sub">{t`${name} connects through OpenList, which isn't installed yet.`}</p>
      <a href="#/apps?tab=store&app=openlist" className="text-[13px] text-accent">
        {t`Install`}
      </a>
    </div>
  )
}
