import { useEffect, useRef, useState, type PointerEvent } from 'react'
import { account, post } from '../api/auth'
import { thumbUrl } from '../api/files'
import { cn } from '../lib/cn'
import { t } from '../lib/i18n'
import { useStore } from '../lib/store'
import { toast } from '../lib/toast'
import { Avatar } from './Avatar'
import { PRESETS } from './avatarPresets'
import { PictureRequest } from './FolderRequest'
import { ICON } from './icons'
import { Dialog, Menu } from './overlay'
import { Button } from './ui'

/** Choose one of the built-in avatars, or crop a picture of one's own; nothing changes until Save */
export function AvatarDialog({ open, onClose }: { open: boolean; onClose: () => void }) {
  const me = useStore(account)
  const name = me?.name ?? ''
  const now = me?.avatar ?? ''
  const [value, setValue] = useState(now)
  const [image, setImage] = useState<ImageBitmap | null>(null) // being cropped
  const [spot, setSpot] = useState<Spot>(START)
  const [picking, setPicking] = useState(false)
  const [busy, setBusy] = useState(false)
  const file = useRef<HTMLInputElement>(null)
  useEffect(() => {
    if (open) (setValue(now), setImage(null))
  }, [open])
  const own = !!value && !value.startsWith('preset:')

  const read = async (blob: Blob) => {
    try {
      setImage(await createImageBitmap(blob))
      setSpot(START)
    } catch {
      toast.error(t`Can't read this image`, { desc: t`Try a JPG, PNG or WebP image` })
    }
  }
  const fromNas = async (path: string | null) => {
    setPicking(false)
    if (!path) return
    const res = await fetch(thumbUrl(path, 'l')).catch(() => null) // the server also draws the formats browsers can't, such as HEIC
    if (!res?.ok) return void toast.error(t`Can't read this image`)
    await read(await res.blob())
  }
  const save = async () => {
    if (value === now) return onClose()
    setBusy(true)
    const out = await post<{ avatar: string }>('avatar', { avatar: value })
    setBusy(false)
    if (typeof out === 'string') return void toast.error(t`Couldn't save avatar`, { desc: out })
    account.set((a) => (a ? { ...a, avatar: out.avatar } : a))
    toast.ok(value ? t`Avatar changed` : t`Avatar removed`)
    onClose()
  }

  return (
    <>
      <Dialog
        open={open}
        onClose={onClose}
        title={image ? t`Crop picture` : t`Change avatar`}
        footer={
          image ? (
            <>
              <Button onClick={() => setImage(null)}>{t`Back`}</Button>
              <Button variant="primary" onClick={() => (setValue(cut(image, spot)), setImage(null))}>
                {t`Done`}
              </Button>
            </>
          ) : (
            <>
              <Button onClick={onClose}>{t`Cancel`}</Button>
              <Button variant="primary" loading={busy} onClick={() => void save()}>
                {t`Save`}
              </Button>
            </>
          )
        }
      >
        {image ? (
          <Crop image={image} spot={spot} onChange={setSpot} />
        ) : (
          <>
            <div className="grid grid-cols-5 justify-items-center gap-y-4">
              {PRESETS.map((p) => {
                const on = value === `preset:${p.id}`
                return (
                  <button
                    key={p.id}
                    type="button"
                    title={p.name}
                    aria-label={p.name}
                    aria-pressed={on}
                    onClick={() => setValue(`preset:${p.id}`)}
                    className={cn('rounded-full p-[3px] transition-shadow', on ? 'ring-[2.5px] ring-accent' : 'hover:ring-2 hover:ring-tint/20')}
                  >
                    <Avatar value={`preset:${p.id}`} name={name} className="size-[54px]" />
                  </button>
                )
              })}
            </div>
            <div className="mt-6 flex flex-wrap items-center justify-end gap-3 border-t border-edge pt-5">
              {own && <Avatar value={value} name={name} className="size-11 ring-[2.5px] ring-accent ring-offset-[3px] ring-offset-transparent" />}
              <div className="min-w-0 flex-1 basis-[60%] sm:basis-0">
                <div className="text-sm font-medium">{t`Your own picture`}</div>
                <div className="mt-0.5 text-xs text-sub">{t`You can crop it to a square`}</div>
              </div>
              {own && (
                <Button variant="ghost" onClick={() => setValue('')}>
                  {t`Remove`}
                </Button>
              )}
              <Menu
                label={t`Upload picture`}
                trigger={(p) => <Button {...p}>{t`Upload picture`}</Button>}
                items={[
                  { label: t`From this device`, icon: ICON.upload, onSelect: () => file.current?.click() },
                  { label: t`From the NAS`, icon: ICON.folder, onSelect: () => setPicking(true) },
                ]}
              />
            </div>
          </>
        )}
        <input ref={file} type="file" accept="image/*" hidden onChange={(e) => (e.target.files?.[0] && void read(e.target.files[0]), (e.target.value = ''))} />
      </Dialog>
      <PictureRequest open={picking} title={t`Choose avatar image`} onAnswer={(p) => void fromNas(p)} />
    </>
  )
}

/** Which square of the picture: its center as a share of the width and height, and how much larger than filling the square */
type Spot = { x: number; y: number; zoom: number }
const START: Spot = { x: 0.5, y: 0.5, zoom: 1 }
const MAX = 4
const VIEW = 260

/** Keeps the square inside the picture */
function hold({ width, height }: ImageBitmap, s: Spot): Spot {
  const zoom = Math.min(MAX, Math.max(1, s.zoom))
  const half = Math.min(width, height) / zoom / 2
  const within = (v: number, size: number) => Math.min(1 - half / size, Math.max(half / size, v))
  return { zoom, x: within(s.x, width), y: within(s.y, height) }
}

/** The chosen square at 256 pixels, as a data URL */
function cut(image: ImageBitmap, { x, y, zoom }: Spot) {
  const side = Math.min(image.width, image.height) / zoom
  const c = document.createElement('canvas')
  c.width = c.height = 256
  const g = c.getContext('2d')!
  g.imageSmoothingQuality = 'high'
  g.drawImage(image, x * image.width - side / 2, y * image.height - side / 2, side, side, 0, 0, 256, 256)
  const webp = c.toDataURL('image/webp', 0.85)
  return webp.startsWith('data:image/webp') ? webp : c.toDataURL('image/jpeg', 0.85)
}

/** Drag to move, scroll or use the slider to zoom; what is inside the circle becomes the avatar */
function Crop({ image, spot, onChange }: { image: ImageBitmap; spot: Spot; onChange: (s: Spot) => void }) {
  const canvas = useRef<HTMLCanvasElement>(null)
  const scale = (VIEW / Math.min(image.width, image.height)) * spot.zoom
  const set = (s: Partial<Spot>) => onChange(hold(image, { ...spot, ...s }))
  useEffect(() => {
    const c = canvas.current
    if (!c) return
    const dense = Math.min(3, window.devicePixelRatio || 1)
    c.width = c.height = VIEW * dense
    const g = c.getContext('2d')!
    g.imageSmoothingQuality = 'high'
    const k = scale * dense
    g.drawImage(image, c.width / 2 - spot.x * image.width * k, c.height / 2 - spot.y * image.height * k, image.width * k, image.height * k)
  }, [image, spot])
  const drag = (e: PointerEvent) => {
    if (e.buttons) set({ x: spot.x - e.movementX / scale / image.width, y: spot.y - e.movementY / scale / image.height })
  }
  return (
    <div className="flex flex-col items-center gap-5">
      <div
        className="relative size-[260px] cursor-grab touch-none overflow-hidden rounded-lg select-none active:cursor-grabbing"
        onPointerDown={(e) => e.currentTarget.setPointerCapture(e.pointerId)}
        onPointerMove={drag}
        onWheel={(e) => set({ zoom: spot.zoom * Math.exp(-e.deltaY / 400) })}
      >
        <canvas ref={canvas} className="size-full" />
        <div className="pointer-events-none absolute inset-0 rounded-full shadow-[0_0_0_200px_rgb(0_0_0/0.55)] ring-1 ring-white/60" />
      </div>
      <input type="range" min={1} max={MAX} step={0.01} value={spot.zoom} onChange={(e) => set({ zoom: +e.target.value })} aria-label={t`Zoom@crop`} className="w-[260px] accent-accent" />
    </div>
  )
}
