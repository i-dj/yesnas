import { useCallback, useEffect, useRef, useState, type RefObject } from 'react'
import { Icon } from '../components/Icon'
import { Term, type TermApi } from '../components/Term'
import { download, home, listDir, loadHome, type Listing } from '../api/files'
import { chosen, dropped, upload as send, type Picked } from '../api/upload'
import { host as machine } from '../api/live'
import { usePoll } from '../lib/hooks'
import { request } from '../lib/http'
import { ICON } from '../components/icons'
import { Menu } from '../components/overlay'
import { PageHead } from '../components/ui'
import { cn } from '../lib/cn'
import { bytes } from '../lib/format'
import { navigate } from '../lib/router'
import { useStore } from '../lib/store'
import { t } from '../lib/i18n'
import { toast } from '../lib/toast'
import { FilePanel } from './terminal/FilePanel'
import { HistoryButton } from './terminal/HistoryPanel'

/** Sidebar: files in the current directory */
function SidePanel(props: Parameters<typeof FilePanel>[0]) {
  return (
    <aside aria-label={t`Files`} className="hidden w-[272px] shrink-0 flex-col border-r border-edge bg-term-side md:flex">
      <FilePanel {...props} />
    </aside>
  )
}

const MAX_TABS = 8
/** sidebar: a window with a panel on its left */
const SIDE = 'M4 5h16v14H4zM9 5v14'
const FULL = 'M4 9V4h5M15 4h5v5M20 15v5h-5M9 20H4v-5'
const UNFULL = 'M9 4v5H4M20 9h-5V4M15 20v-5h5M4 15h5v5'

let seq = 1

/** Multi-tab terminal: each tab is an independent session (own history and directory), content kept when switching */
export function Terminal() {
  const [tabs, setTabs] = useState([{ id: seq, n: 1 }])
  const [active, setActive] = useState(seq)
  const [drag, setDrag] = useState(0)
  const picker = useRef<HTMLInputElement>(null)
  const apis = useRef<Record<number, RefObject<TermApi | null>>>({})
  const api = (id: number) => (apis.current[id] ??= { current: null })
  const h = useStore(home)
  const ip = useStore(machine)?.ip ?? location.hostname
  const [me, setMe] = useState<{ user: string; host: string; home: string } | null>(null)
  const [cwds, setCwds] = useState<Record<number, string>>({})
  const [dir, setDir] = useState<Listing | null>(null)
  const [gone, setGone] = useState(false)
  const [hist, setHist] = useState<string[]>([])
  const [histOpen, setHistOpen] = useState(false)
  const path = cwds[active] ?? me?.home ?? ''
  const short = (p: string) => (me && (p === me.home || p.startsWith(`${me.home}/`)) ? `~${p.slice(me.home.length)}` : p)
  const cwd = short(path)
  const who = me ? `${me.user}@${me.host}` : '…'
  const [panel, setPanel] = useState(() => localStorage.getItem('term.files') !== '0')
  const togglePanel = () => setPanel((v) => (localStorage.setItem('term.files', v ? '0' : '1'), !v))
  // Fill the browser window rather than system full screen: there Esc would be taken by the browser and not reach programs like vim
  const [full, setFull] = useState(false)
  useEffect(() => {
    if (!full) return
    const root = document.documentElement
    const was = root.style.scrollbarGutter
    root.style.scrollbarGutter = 'auto'
    return () => void (root.style.scrollbarGutter = was)
  }, [full])
  const toggleFull = () => (setFull((v) => !v), requestAnimationFrame(() => api(active).current?.focus()))

  useEffect(() => {
    request<{ user: string; host: string; home: string }>('/api/v1/terminal').then(setMe, () => {})
    void loadHome()
  }, [])
  const want = useRef(path)
  want.current = path
  const reload = useCallback(() => {
    const p = want.current
    if (p)
      listDir(p).then(
        (d) => p === want.current && (setDir(d), setGone(false)),
        () => p === want.current && (setDir(null), setGone(true)),
      )
  }, [])
  // commands can also change files, so re-read every few seconds
  usePoll(reload, 3000, path)
  const loadHist = () => request<string[]>('/api/v1/terminal/history').then(setHist, () => {})
  useEffect(() => void loadHist(), [])
  const here = (dir?.entries ?? []).filter((e) => !e.dir)

  /** Put a command on the command line; can't type while a program like vim is running, or it would go into the program */
  const type = (text: string, clear = true) => {
    const term = api(active).current
    if (!term) return
    if (term.busy()) return void toast.info(t`A program is running in the terminal`, { desc: t`Wait for it to finish, or open a new tab` })
    // first clear what is already on the command line
    term.send((clear ? '\x05\x15' : '') + text)
    term.focus()
  }
  const run = (cmd: string) => type(`${cmd}\r`)
  const upload = (list: Picked | Promise<Picked>) => path && void send(path, list).then(reload)

  const add = () => {
    if (tabs.length >= MAX_TABS) return toast.info(t`Up to ${MAX_TABS} tabs at a time`)
    const id = ++seq
    // number is the smallest currently unused one, so closing 2 and creating a new one gives 2 again
    const n = Array.from({ length: MAX_TABS }, (_, i) => i + 1).find((k) => !tabs.some((t) => t.n === k))!
    setTabs((l) => [...l, { id, n }])
    setActive(id)
  }
  const close = (id: number) => {
    if (tabs.length === 1) return navigate('#/')
    const i = tabs.findIndex((t) => t.id === id)
    const rest = tabs.filter((t) => t.id !== id)
    setTabs(rest)
    if (active === id) setActive(rest[Math.min(i, rest.length - 1)].id)
  }

  return (
    <main className="page flex h-[calc(100dvh-57px)] flex-col pb-6 max-md:pb-3">
      <PageHead title={t`Terminal`} meta={me ? `${me.user}@${ip}` : undefined} />
      <section
        className={cn('flex min-h-0 flex-col overflow-hidden bg-term', full ? 'fixed inset-0 z-50' : 'card relative mt-6 flex-1')}
        onDragEnter={(e) => e.dataTransfer.types.includes('Files') && setDrag((n) => n + 1)}
        onDragLeave={() => setDrag((n) => Math.max(0, n - 1))}
        onDragOver={(e) => e.dataTransfer.types.includes('Files') && e.preventDefault()}
        onDrop={(e) => {
          e.preventDefault()
          setDrag(0)
          upload(dropped(e.dataTransfer))
        }}
      >
        <input
          ref={picker}
          type="file"
          multiple
          hidden
          onChange={(e) => {
            upload(chosen(e.target.files))
            e.target.value = ''
          }}
        />
        {drag > 0 && (
          <div className="pointer-events-none absolute inset-3 top-[52px] z-10 flex animate-fade-in flex-col items-center justify-center gap-3 rounded-lg border-2 border-dashed border-accent/60 bg-term/85 backdrop-blur-sm">
            <span className="flex size-12 items-center justify-center rounded-full bg-accent/15 text-accent">
              <Icon d={ICON.upload} size={22} stroke={1.8} />
            </span>
            <div className="text-sm font-medium">{t`Drop to upload`}</div>
            <div className="font-mono text-xs text-sub">{t`To ${who}:${cwd}/ · Tab ${tabs.find((x) => x.id === active)?.n}`}</div>
          </div>
        )}
        <div className="flex h-10 shrink-0 items-end gap-2 border-b border-edge pl-4 pr-3">
          <span className="hidden h-full shrink-0 items-center gap-2 pr-2 sm:flex">
            <span className="size-2.5 rounded-full bg-[#ff5f57]" />
            <span className="size-2.5 rounded-full bg-[#febc2e]" />
            <span className="size-2.5 rounded-full bg-[#28c840]" />
          </span>
          <button
            type="button"
            title={panel ? t`Hide sidebar` : t`Show sidebar (Files · History)`}
            aria-label={t`Sidebar`}
            aria-pressed={panel}
            onClick={togglePanel}
            className={cn(
              'mb-1 hidden size-7 shrink-0 items-center justify-center rounded-md transition-colors md:flex',
              panel ? 'bg-tint/[0.07] text-ink' : 'text-sub hover:bg-tint/[0.06] hover:text-ink',
            )}
          >
            <Icon d={SIDE} size={15} stroke={1.8} />
          </button>
          <div role="tablist" aria-label={t`Terminal sessions`} className="flex min-w-0 flex-1 items-end gap-0.5 overflow-hidden">
            {tabs.map((tab) => {
              const on = tab.id === active
              return (
                <div
                  key={tab.id}
                  role="tab"
                  aria-selected={on}
                  tabIndex={on ? 0 : -1}
                  onClick={() => setActive(tab.id)}
                  onAuxClick={(e) => e.button === 1 && close(tab.id)}
                  className={cn(
                    'group flex h-8 w-[180px] min-w-[88px] shrink cursor-pointer items-center gap-2 rounded-t-md border border-b-0 pr-1.5 pl-3 font-mono text-xs transition-colors',
                    on ? 'border-edge bg-term-tab text-ink' : 'border-transparent text-sub hover:bg-tint/[0.03] hover:text-ink',
                  )}
                >
                  <Icon d={ICON.terminal} size={12} stroke={1.8} className={on ? 'text-ok' : 'text-mute'} />
                  <span className="min-w-0 flex-1 truncate">
                    <span className="text-mute">{tab.n}</span> {who}
                  </span>
                  <button
                    type="button"
                    aria-label={t`Close tab ${tab.n}`}
                    onClick={(e) => (e.stopPropagation(), close(tab.id))}
                    className={cn(
                      'flex size-5 items-center justify-center rounded text-mute hover:bg-tint/[0.08] hover:text-ink',
                      !on && 'opacity-0 group-hover:opacity-100 pointer-coarse:opacity-100',
                    )}
                  >
                    <Icon d={ICON.close} size={11} stroke={2.2} />
                  </button>
                </div>
              )
            })}
          </div>
          <button
            type="button"
            aria-label={t`New tab`}
            title={t`New tab`}
            onClick={add}
            className="mb-1 flex size-7 shrink-0 items-center justify-center rounded-md text-sub transition-colors hover:bg-tint/[0.06] hover:text-ink"
          >
            <Icon d={ICON.plus} size={14} stroke={2} />
          </button>
          <span className="mb-1.5 h-5 w-px shrink-0 bg-edge" />
          <HistoryButton hist={hist} open={histOpen} setOpen={(v) => (v && void loadHist(), setHistOpen(v))} onFill={(cmd) => type(cmd)} onRun={run} />
          <button
            type="button"
            title={t`Upload files to the current folder`}
            onClick={() => picker.current?.click()}
            className="mb-1 flex h-7 shrink-0 items-center gap-1.5 rounded-md px-2 text-xs text-sub transition-colors hover:bg-tint/[0.06] hover:text-ink"
          >
            <Icon d={ICON.upload} size={14} stroke={1.9} />
            <span className="hidden md:inline">{t`Upload`}</span>
          </button>
          <span className="mb-1">
            <Menu
              label={t`Download file`}
              width={280}
              items={
                here.length
                  ? here.slice(0, 50).map((f) => ({ label: f.name, icon: ICON.file, hint: bytes(f.size), onSelect: () => download([f]) }))
                  : [{ label: t`No files in ${cwd}`, disabled: true, onSelect: () => {} }]
              }
              trigger={(p) => (
                <button
                  type="button"
                  {...p}
                  title={t`Download a file to this computer`}
                  className={cn(
                    'flex h-7 items-center gap-1.5 rounded-md px-2 text-xs text-sub transition-colors hover:bg-tint/[0.06] hover:text-ink',
                    p['aria-expanded'] && 'bg-tint/[0.06] text-ink',
                  )}
                >
                  <Icon d={ICON.download} size={14} stroke={1.9} />
                  <span className="hidden md:inline">{t`Download`}</span>
                </button>
              )}
            />
          </span>
          <span className="mb-2.5 hidden shrink-0 items-center gap-1.5 text-[11px] text-sub sm:flex">
            <span className="size-1.5 rounded-full bg-ok" />
            {tabs.length > 1 ? t`${tabs.length} sessions` : t`Connected`}
          </span>
          <button
            type="button"
            title={full ? t`Exit full screen` : t`Full screen`}
            aria-label={full ? t`Exit full screen` : t`Full screen`}
            onClick={toggleFull}
            className="mb-1 flex size-7 shrink-0 items-center justify-center rounded-md text-sub transition-colors hover:bg-tint/[0.06] hover:text-ink"
          >
            <Icon d={full ? UNFULL : FULL} size={15} stroke={1.9} />
          </button>
        </div>
        <div className="flex min-h-0 flex-1">
          {panel && (
            <SidePanel
              cwd={cwd}
              dir={dir?.path === path ? dir : null}
              gone={gone}
              places={h ? [...h.places.slice(-1), ...h.places.slice(0, -1).slice(0, 3)] : []}
              reload={reload}
              onRun={run}
              onInsert={(text) => type(text, false)}
              onDownload={(f) => download([f])}
              onUpload={() => picker.current?.click()}
            />
          )}
          {/* each tab has one session; non-current ones are hidden, not disconnected */}
          {tabs.map((t) => (
            <Term
              key={t.id}
              path="shell"
              active={t.id === active}
              api={api(t.id)}
              onExit={() => close(t.id)}
              onCwd={(c) => setCwds((m) => (m[t.id] === c ? m : { ...m, [t.id]: c }))}
              className="min-w-0 flex-1"
            />
          ))}
        </div>
      </section>
    </main>
  )
}
