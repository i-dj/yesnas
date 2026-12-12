import { useState } from 'react'
import { listModels, saveAdvisor, useAdvisor, type AdvisorConfig } from '../../../api/advisor'
import { Field, Input, Select } from '../../../components/form'
import { Dialog } from '../../../components/overlay'
import { SettingRow } from '../../../components/Settings'
import { Button, Toggle } from '../../../components/ui'
import { confirm } from '../../../lib/confirm'
import { t } from '../../../lib/i18n'

/** model is the default model, selectable even if not in the list; like finds a suitable one in the list; get is where to get a key */
type Service = { id: string; name: string; hint?: string; url: string; get?: string; note?: string; model?: string; like?: RegExp }
const PAID = t`Usage is billed to your account.`
const SERVICES: Service[] = [
  { id: 'claude', name: 'Claude', url: '', get: 'platform.claude.com', note: PAID },
  { id: 'zhipu', name: t`Zhipu`, hint: t`Free`, url: 'https://open.bigmodel.cn/api/paas/v4', get: 'open.bigmodel.cn', note: t`The default model is free.`, model: 'glm-4.7-flash' },
  {
    id: 'gemini',
    name: 'Gemini',
    hint: t`Free tier`,
    url: 'https://generativelanguage.googleapis.com/v1beta/openai',
    get: 'aistudio.google.com',
    note: t`On the free tier, Google uses this content to improve its products.`,
    like: /gemini-[\d.]+-flash$/,
  },
  { id: 'deepseek', name: 'DeepSeek', url: 'https://api.deepseek.com/v1', get: 'platform.deepseek.com', note: PAID },
  { id: 'qwen', name: t`Qwen`, url: 'https://dashscope.aliyuncs.com/compatible-mode/v1', get: 'bailian.console.aliyun.com', note: PAID },
  { id: 'openai', name: 'OpenAI', url: 'https://api.openai.com/v1', get: 'platform.openai.com', note: PAID },
  { id: 'own', name: t`Your own server (Ollama, etc.)`, url: '' },
]
const OWN = SERVICES.at(-1)!
const serviceOf = (c: AdvisorConfig) => (c.kind === 'openai' ? (SERVICES.find((s) => s.url && s.url === c.url) ?? OWN) : SERVICES[0])
/** The newest version within the same family */
const newest = (list: string[], like?: RegExp) => like && list.filter((m) => like.test(m)).sort((a, b) => b.localeCompare(a, 'en', { numeric: true }))[0]

/** The part of the name before the parenthesis */
const short = (name: string) => name.split(/\uff08| \(/)[0] // full-width or ASCII opening parenthesis

/** Connect a large language model to analyze space and write status reports */
export function AdvisorRows() {
  const a = useAdvisor()
  const [open, setOpen] = useState(false)
  if (!a) return null
  const c = a.config
  const stop = async () => {
    if (await confirm({ title: t`Disconnect AI?`, desc: t`The key is deleted. Past reports are kept.`, confirmText: t`Disconnect` })) void saveAdvisor(null, t`Disconnected`)
  }
  return (
    <>
      <SettingRow title={t`AI analysis`} desc={c.kind ? `${short(serviceOf(c).name)} · ${c.model}` : t`Finds things to clean up and writes system reports`}>
        {c.kind && (
          <Button size="sm" variant="ghost" onClick={() => void stop()}>
            {t`Disconnect`}
          </Button>
        )}
        <Button size="sm" onClick={() => setOpen(true)}>
          {c.kind ? t`Change` : t`Connect`}
        </Button>
      </SettingRow>
      <SettingRow title={t`Weekly report`} desc={c.kind ? t`Created Monday mornings and sent to your notification channels` : t`Created Monday mornings from fixed rules. Better with AI connected`}>
        <Toggle on={c.weekly} label={t`Weekly report`} onChange={(weekly) => void saveAdvisor({ ...c, weekly }, weekly ? t`Weekly report turned on` : t`Weekly report turned off`)} />
      </SettingRow>
      <AdvisorDialog now={c} open={open} onClose={() => setOpen(false)} />
    </>
  )
}

export function AdvisorDialog({ now, open, onClose }: { now: AdvisorConfig; open: boolean; onClose: () => void }) {
  const [service, setService] = useState('claude')
  const [url, setUrl] = useState('')
  const [key, setKey] = useState('')
  const [models, setModels] = useState<string[] | null>(null)
  const [model, setModel] = useState('')
  const [busy, setBusy] = useState(false)
  const [last, setLast] = useState(false)
  if (open !== last) {
    setLast(open)
    if (open) (setService(serviceOf(now).id), setUrl(now.url), setKey(''), setModels(null), setModel(now.model))
  }
  const own = service === 'own'
  const sv = SERVICES.find((s) => s.id === service)!
  const kind = service === 'claude' ? ('claude' as const) : ('openai' as const)
  const next = { ...now, kind, url: own ? url.trim() : sv.url, key: key.trim(), saved: false, model, weekly: now.kind ? now.weekly : true }
  // Changing the service requires entering the key again
  const keep = now.saved && kind === now.kind && next.url === now.url
  const ready = own ? !!url.trim() : !!key.trim() || keep
  const reset = () => setModels(null)
  const go = async () => {
    setBusy(true)
    if (!models) {
      const got = await listModels({ ...next, model: sv.model ?? '' })
      if (got) {
        const list = sv.model && !got.includes(sv.model) ? [sv.model, ...got] : got
        setModels(list)
        setModel(list.includes(model) ? model : (sv.model ?? newest(list, sv.like) ?? list[0]))
      }
    } else if (await saveAdvisor(next, t`AI connected`, now.kind ? undefined : t`Creating your first report`)) onClose()
    setBusy(false)
  }
  return (
    <Dialog
      open={open}
      onClose={onClose}
      size="sm"
      title={t`Connect AI`}
      desc={`${t`Names, sizes and locations of files and apps, plus system logs, are sent to the AI. File contents aren't. `}${sv.note ?? ''}`}
      footer={
        <>
          <Button onClick={onClose}>{t`Cancel`}</Button>
          <Button variant="primary" disabled={!ready} loading={busy} onClick={() => void go()}>
            {models ? t`Done` : t`Next`}
          </Button>
        </>
      }
    >
      <div className="space-y-5">
        <Field label={t`Service`}>
          {(id) => <Select id={id} value={service} onChange={(v) => (setService(v), setKey(''), reset())} options={SERVICES.map(({ id, name, hint }) => ({ id, name, hint }))} />}
        </Field>
        {own && (
          <Field label={t`Address`}>
            {(id) => (
              <Input
                id={id}
                type="url"
                value={url}
                onChange={(e) => (setUrl(e.target.value), reset())}
                placeholder="http://192.168.1.10:11434/v1"
                className="font-mono"
                autoComplete="off"
                spellCheck={false}
              />
            )}
          </Field>
        )}
        <Field
          label={own ? t`Key (leave blank if none)` : t`API key`}
          hint={
            keep
              ? t`Leave blank to keep the current key`
              : sv.get && (
                  <>
                    {t('Create one at {0}').split('{0}')[0]}
                    <a href={`https://${sv.get}`} target="_blank" rel="noreferrer" className="text-accent hover:underline">
                      {sv.get}
                    </a>
                    {t('Create one at {0}').split('{0}')[1]}
                  </>
                )
          }
        >
          {(id) => (
            <Input
              id={id}
              type="password"
              value={key}
              onChange={(e) => (setKey(e.target.value), reset())}
              placeholder={keep ? '••••••••' : ''}
              className="font-mono"
              autoComplete="new-password"
              spellCheck={false}
            />
          )}
        </Field>
        {models && <Field label={t`Model@ai`}>{(id) => <Select id={id} value={model} onChange={setModel} options={models.map((m) => ({ id: m, name: m }))} />}</Field>}
      </div>
    </Dialog>
  )
}
