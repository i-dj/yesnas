import { useState } from 'react'
import { loadPerf, type Perf, usePhotos } from '../../../api/photos'
import { ai, changeModel, installDriver, loadAi, saveAi, type Ai } from '../../../api/search'
import { power } from '../../../api/system'
import { WHEN, whenAt, whenText } from '../../../components/TaskControls'
import { SettingRow, SettingsPanel } from '../../../components/Settings'
import { Select } from '../../../components/form'
import { Dialog } from '../../../components/overlay'
import { ICON } from '../../../components/icons'
import { Button, IconButton, Toggle } from '../../../components/ui'
import { cn } from '../../../lib/cn'
import { confirm } from '../../../lib/confirm'
import { useMinute, usePoll } from '../../../lib/hooks'
import { useStore } from '../../../lib/store'
import { locale, t } from '../../../lib/i18n'
import { aboutText } from '../../../api/tasks'

// need is the memory seen (MB): a machine with 8 GB has about 7 GB after subtracting the GPU's share
const MODELS = [
  { id: 'chinese-clip-vit-b-16', name: t`Light@scan`, full: 'Chinese-CLIP ViT-B/16', need: 0, mem: t`Under 8 GB memory` },
  { id: 'chinese-clip-vit-l-14', name: t`Balanced`, full: 'Chinese-CLIP ViT-L/14', need: 6_000, mem: t`8 GB+ memory` },
  { id: 'chinese-clip-vit-h-14', name: t`High accuracy`, full: 'Chinese-CLIP ViT-H/14', need: 14_000, mem: t`16 GB+ memory` },
]
const NAMES: Record<string, string> = {
  ...Object.fromEntries(MODELS.map((m) => [m.id, t`Photo search` + ' · ' + m.name])),
  antelopev2: t`Faces` + ' · ' + t`High accuracy`,
  buffalo_l: t`Faces` + ' · ' + t`Light@scan`,
}
const FULL: Record<string, string> = { ...Object.fromEntries(MODELS.map((m) => [m.id, m.full])), antelopev2: 'InsightFace AntelopeV2', buffalo_l: 'InsightFace Buffalo_L' }
const gb = (mb: number) => (mb < 1000 ? `${mb} MB` : `${+(mb / 1000).toFixed(1)} GB`)
/** What a model does, then its own name */
const named = (id: string, text: string) => [text, FULL[id]].filter(Boolean).join(' · ')
const best = (a: Ai) => MODELS.findLast((m) => a.memory >= m.need)!.id

/** Recognize text and content in images for search; the Photos app uses it too, see internal/webapps/engine.go */
export function SmartLook() {
  useMinute()
  const a = useStore(ai)
  const photos = usePhotos()?.name // uses the same model
  const busy = !!a?.setup.busy
  const [picking, setPicking] = useState(false)
  const [pick, setPick] = useState('')
  const [saving, setSaving] = useState(false)
  const [starting, setStarting] = useState(false)
  const d = a?.driver
  const [asked, setAsked] = useState('') // the model a click is working on
  const face = a?.models.find((m) => m.id === a.face)
  const [faces, setFaces] = useState<Perf['faces']>()
  const asks = !!photos && !!face?.downloaded
  usePoll(() => void (asks && loadPerf().then((p) => setFaces(p.faces), () => {})), 5000, asks)
  const finds = asks && !!faces // the Photos app looks for faces, and can stop
  const fetching = face?.progress?.state === 'downloading' ? face.progress : null
  const spare = a?.models.filter((m) => m.downloaded && m.id !== a.model && m.id !== a.face) ?? []
  const quick = busy || !!d?.busy || !!fetching
  usePoll(loadAi, quick ? 2000 : 5000, quick)
  const size = (id: string) => gb(a?.models.find((m) => m.id === id)?.size_mb ?? 0)
  const now = a?.models.find((m) => m.id === a.model)
  const p = now?.downloaded ? null : now?.progress
  const n = (x: number) => x.toLocaleString(locale)

  const start = async () => {
    setStarting(true)
    await saveAi({ start: true }, t`Started`)
    setStarting(false)
  }
  const install = async () => {
    setSaving(true)
    if (await saveAi({ model: pick })) setPicking(false)
    setSaving(false)
  }
  const change = async (model: string) => {
    if (
      model !== a?.model &&
      (await confirm({
        title: t`Change model?`,
        desc: photos
          ? t`This downloads ${size(model)}. Afterward, all images are recognized again, those in ${photos} too.`
          : t`This downloads ${size(model)}. Afterward, all images are recognized again.`,
        confirmText: t`Change@replace`,
      }))
    )
      void saveAi({ model }, t`Model changed`)
  }
  const models = async (id: string, method: 'POST' | 'DELETE') => {
    setAsked(id)
    await changeModel(id, method)
    setAsked('')
  }
  const remove = async (id: string) => {
    const desc =
      photos && id === a?.face
        ? t`Frees ${size(id)}. People already found are kept, but ${photos} stops looking for faces in new photos until you download it again.`
        : t`Frees ${size(id)}. It can be downloaded again.`
    if (await confirm({ title: t`Delete ${id === a?.face ? t`Face model` : NAMES[id]}?`, desc, confirmText: t`Delete`, danger: true })) void models(id, 'DELETE')
  }
  const faceState = () => {
    if (fetching) return t`Downloading model ${fetching.total ? Math.floor((fetching.done / fetching.total) * 100) : 0}%`
    if (!face?.downloaded && face?.progress?.error) return t`Model download failed`
    return photos ? t`Recognizes people in ${photos}` : t`For apps that recognize people`
  }
  const toGo = (left: number, pace = 0) => [t`${n(left)} items left`, pace >= 1 && aboutText({ left: (left / pace) * 60 })].filter(Boolean).join(' · ')
  const state = () => {
    if (!a) return ' '
    if (busy) return `${a.setup.step} ${a.setup.pct}%`
    if (a.state === 'none') return a.setup.error ? t`Installation failed: ${a.setup.error}` : t`Once installed, you can search for text and content in images`
    if (a.state === 'stopped') return t`The recognition service isn't running`
    if (a.state === 'starting') return t`Starting`
    if (!now?.downloaded)
      return p?.state === 'downloading' && p.total
        ? t`Downloading model ${Math.floor((p.done / p.total) * 100)}%`
        : p?.error
          ? t`Model download failed. Retrying automatically`
          : t`Preparing to download model`
    if (a.off) return t`Paused`
    if (a.left && a.hold) return `${a.hold} · ${t`${n(a.left)} items left`}`
    if (!a.left) return t`${n(a.done)} photos and videos recognized`
    return toGo(a.left, a.pace)
  }
  const faceWork = () => {
    if (!a?.faces) return t`Paused`
    return faces?.left ? toGo(faces.left, faces.pace) : t`${n(faces?.done ?? 0)} photos and videos recognized`
  }
  const idle = !!a?.off && !(finds && a.faces)
  const card = d?.card === 'nvidia' ? 'NVIDIA' : 'Intel'
  const getDriver = async () => {
    if (d && (await confirm({ title: t`Download the ${card} graphics driver?`, desc: t`About ${gb(d.size)}. Once installed, recognition switches to the graphics card.`, confirmText: t`Download` })))
      void installDriver()
  }
  const accel = () => {
    if (d?.busy) return `${d.step} ${d.pct}%`
    if (d?.restart) return <span className="text-orange-300">{t`Driver installed. Restart to use the graphics card`}</span>
    if (d?.error) return <span className="text-red-300">{t`Driver installation failed: ${d.error}`}</span>
    if (d && !d.kept) return <span className="text-orange-300">{t`Save the system to a storage pool to download the graphics driver`}</span>
    if (a?.hint) return <span className="text-orange-300">{a.hint}</span>
    // the model of what is chosen and its time per image
    if (!a?.gpu) return a?.cpu || a?.device || 'CPU'
    const cpu = a.use === 'cpu'
    const name = cpu ? a.cpu || 'CPU' : [a.card || 'GPU', a.link].filter(Boolean).join(' · ')
    const ms = cpu ? a.speed?.cpu : a.speed?.gpu
    return `${name} · ${ms ? t`${(ms / 1000).toFixed(ms < 1000 ? 2 : 1)} s/image` : t`Timing…`}`
  }

  return (
    <SettingsPanel id="sys-ai" title={t`Smart recognition`}>
      <SettingRow title={t`Recognize images`} desc={state()}>
        {/* buttons stay while they work, with a spinner and what they are doing */}
        {a?.state === 'none' && (
          <Button size="sm" loading={busy} onClick={() => (setPick(a.model || best(a)), setPicking(true))}>
            {busy ? t`Installing` : t`Install`}
          </Button>
        )}
        {(a?.state === 'stopped' || starting) && (
          <Button size="sm" loading={starting} onClick={() => void start()}>
            {starting ? t`Starting` : t`Start`}
          </Button>
        )}
        {a?.state === 'on' && <Toggle on={!a.off} label={t`Recognize images`} onChange={(on) => void saveAi({ off: !on })} />}
      </SettingRow>
      {a?.state === 'on' && (
        <>
          {finds && (
            <SettingRow title={t`Recognize faces`} desc={faceWork()}>
              <Toggle on={a.faces} label={t`Recognize faces`} onChange={(on) => void saveAi({ faces: on })} />
            </SettingRow>
          )}
          <SettingRow title={t`Schedule`} desc={idle ? t`Paused. Won't start automatically` : whenText(a.when)}>
            <Select
              size="sm"
              label={t`Schedule`}
              value={a.when}
              onChange={(when) => void saveAi(idle ? { when, off: false } : { when })}
              options={[...WHEN.map(({ id, name }) => ({ id, name })), ...(whenAt(a.when) ? [{ id: a.when, name: t`Custom` }] : [])]}
              className="w-32"
            />
          </SettingRow>
          <SettingRow title={t`Acceleration`} desc={accel()}>
            {a.gpu && (
              <Select
                size="sm"
                label={t`Acceleration`}
                value={a.use === 'cpu' ? 'cpu' : 'gpu'}
                onChange={(use) => void saveAi({ use }, use === 'cpu' ? t`Recognizing with the CPU` : t`Recognizing with the graphics card`)}
                options={[
                  { id: 'gpu', name: 'GPU' },
                  { id: 'cpu', name: 'CPU' },
                ]}
                className="w-24"
              />
            )}
            {d && d.kept && !d.restart && (
              <Button size="sm" loading={d.busy} onClick={() => void getDriver()}>
                {d.busy ? t`Installing` : t`Download driver`}
              </Button>
            )}
            {d?.restart && (
              <Button size="sm" onClick={() => void power('reboot')}>
                {t`Restart`}
              </Button>
            )}
          </SettingRow>
          <SettingRow title={t`Model@ai`} desc={`${named(a.model, t`Finds photos from a description`)} · ${t`Larger models are more accurate but use more memory`}`}>
            <Select
              size="sm"
              label={t`Model@ai`}
              value={a.model}
              onChange={(m) => void change(m)}
              options={MODELS.map((m) => ({ id: m.id, name: m.name, sub: `${m.full.replace('Chinese-CLIP ', '')} · ${m.mem}`, hint: size(m.id) }))}
              className="w-52"
            />
          </SettingRow>
          {face && (
            <SettingRow title={t`Face model`} desc={named(face.id, faceState())}>
              {face.downloaded ? (
                <span className="-mr-2 flex items-center gap-1 text-xs text-sub">
                  {photos && a.faces ? t`In use` : t`Downloaded@ai`}
                  <IconButton size="sm" label={t`Delete ${t`Face model`}`} d={ICON.trash} danger disabled={asked === face.id} onClick={() => void remove(face.id)} />
                </span>
              ) : (
                <Button size="sm" loading={!!fetching || asked === face.id} onClick={() => void models(face.id, 'POST')}>
                  {t`Download ${size(face.id)}`}
                </Button>
              )}
            </SettingRow>
          )}
          {spare.map((m) => (
            <SettingRow key={m.id} title={NAMES[m.id] ?? m.id} desc={named(m.id, t`Model not in use, ${size(m.id)}`)}>
              <Button size="sm" loading={asked === m.id} onClick={() => void remove(m.id)}>
                {t`Delete`}
              </Button>
            </SettingRow>
          ))}
        </>
      )}
      <Dialog
        open={picking}
        onClose={() => setPicking(false)}
        size="sm"
        title={t`Choose model`}
        desc={t`Larger models are more accurate but use more memory. You can change this later.`}
        footer={
          <>
            <Button onClick={() => setPicking(false)}>{t`Cancel`}</Button>
            <Button variant="primary" loading={saving} onClick={() => void install()}>
              {t`Download and install`}
            </Button>
          </>
        }
      >
        <div role="radiogroup" aria-label={t`Model@ai`} className="space-y-1">
          {a &&
            MODELS.map((m) => (
              <button
                key={m.id}
                type="button"
                role="radio"
                aria-checked={m.id === pick}
                onClick={() => setPick(m.id)}
                className={cn(
                  'flex h-11 w-full items-center gap-2 rounded-md px-3 text-left text-sm transition-colors',
                  m.id === pick ? 'bg-track text-ink' : 'text-sub hover:bg-tint/[0.04] hover:text-ink',
                )}
              >
                {m.name}
                <span className="text-xs text-mute">
                  {m.full.replace('Chinese-CLIP ', '')} · {m.mem}
                </span>
                {m.id === best(a) && <span className="text-xs text-accent">{t`Recommended`}</span>}
                <span className="ml-auto text-xs text-sub tabular-nums">{size(m.id)}</span>
              </button>
            ))}
        </div>
      </Dialog>
    </SettingsPanel>
  )
}
