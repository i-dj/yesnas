import { useEffect, useState, type ReactNode } from 'react'
import { isCloud, mountAction, NET_KINDS, netMounts, remoteInside, uploads, type NetAuth, type NetKind, type NetMount } from '../../api/mounts'
import { request } from '../../lib/http'
import { Checkbox, Field, Input, More, Segmented } from '../../components/form'
import { ICON } from '../../components/icons'
import { Dialog } from '../../components/overlay'
import { Button, Callout } from '../../components/ui'
import { cn } from '../../lib/cn'
import { t } from '../../lib/i18n'
import { useStore } from '../../lib/store'
import { readAddress } from './address'
import { KeyLogin } from './KeyLogin'
import { CloudLogin, CloudPicker, CLOUDS, OpenListHint, useOpenList } from './Cloud'
import type { Inside } from '../../api/sharing'
import { RemotePicker } from './RemotePicker'

const PH: Record<NetKind, { host: string; path: string; label: string }> = {
  smb: { host: t`192.168.1.20 or office-nas.local`, path: t`share`, label: t`Shared folder` },
  nfs: { host: '192.168.1.30', path: '/volume1/data', label: t`Export path` },
  webdav: { host: 'https://dav.jianguoyun.com/dav', path: '/', label: t`Remote folder (optional)` },
  ftp: { host: 'ftp.example.com', path: '/', label: t`Remote folder (optional)` },
  sftp: { host: 'server.example.com', path: '/home/jay', label: t`Remote folder (optional)` },
  s3: { host: 'https://s3.amazonaws.com', path: 'my-bucket', label: t`Bucket` },
  drive: { host: '', path: '/', label: t`Folder (optional)` },
  onedrive: { host: '', path: '/', label: t`Folder (optional)` },
  dropbox: { host: '', path: '/', label: t`Folder (optional)` },
}
const SERVERS: NetKind[] = ['smb', 'nfs', 'webdav', 'ftp', 'sftp', 's3']
/** cloud is the chosen cloud drive, empty for a server; back is the URL pasted after signing in, ticket is the credential exchanged for it */
const EMPTY = { cloud: '', back: '', ticket: '', kind: 'smb' as NetKind, name: '', host: '', path: '', port: '', user: '', auth: '' as NetAuth, pass: '', key: '', readonly: false, auto: true }
const LINK = 'transition-colors hover:text-ink'
/** Match the server error by its text, in English or translated */
const WRONG = ['Incorrect account or password', 'Wrong account or password', t`Incorrect account or password`]

/** The bucket must be part of the connection; everything else starts from the top so changing folders is not restricted */
function split(kind: NetKind, path: string) {
  const all = path.split('/').filter(Boolean)
  const root = kind === 's3' ? (all.shift() ?? '') : kind === 'sftp' ? '/' : ''
  return { root, dir: all.join('/') }
}

/** Mount network storage: enter address and account, then choose a folder; everything else has defaults. With backup it adds a backup location, and storage that supports direct upload is not mounted */
/** When placed directly in a page there is no dialog, and the buttons go below the form */
function Bare({ children, footer }: { children: ReactNode; footer: ReactNode }) {
  return (
    <>
      {children}
      <div className="mt-6 flex items-center justify-end gap-3">{footer}</div>
    </>
  )
}

/** inline: edit directly in the network storage page */
export function AddMountDialog({
  open,
  edit,
  backup,
  inline,
  onSaved,
  onClose,
}: {
  open: boolean
  edit: NetMount | null
  backup?: boolean
  inline?: boolean
  onSaved?: (mount: string, dir?: string) => void
  onClose: () => void
}) {
  const list = useStore(netMounts)
  const [raw, setF] = useState(EMPTY)
  const [init, setInit] = useState(EMPTY)
  const port = useOpenList()
  const cloud = CLOUDS.find((c) => c.id === raw.cloud)
  const viaOpenList = cloud?.via === 'openlist'
  const oauth = isCloud(raw.kind)
  const f = oauth ? raw : readAddress(viaOpenList ? { ...raw, host: port ? `http://127.0.0.1:${port}/dav` : '' } : raw)
  const [problem, setProblem] = useState('')
  const [more, setMore] = useState(false)
  const [first, setFirst] = useState<Inside>({ dirs: [], files: [], more: 0 })
  const [tried, setTried] = useState(false)
  const [saving, setSaving] = useState(false)
  const [picking, setPicking] = useState(false)
  const { kind } = f
  const auth = kind === 'sftp' ? f.auth : ''
  const keySaved = edit?.kind === 'sftp' && edit.auth === 'own'
  const set = (p: Partial<typeof EMPTY>) => {
    setF((x) => ({ ...x, ...p }))
    setProblem('')
  }

  // New uses an empty form; edit fills in the current details (the password is not shown, leaving it empty keeps it)
  useEffect(() => {
    if (!open) return
    const start: typeof EMPTY = edit
      ? { ...EMPTY, ...edit, cloud: isCloud(edit.kind) ? edit.kind : '', port: edit.port ? String(edit.port) : '', pass: '', key: '', auth: edit.auth ?? '' }
      : backup
        ? { ...EMPTY, cloud: 'drive', kind: 'drive' }
        : EMPTY
    setF(start)
    setInit(start)
    setProblem('')
    setMore(!!edit)
    setTried(false)
    setSaving(false)
    setPicking(false)
  }, [open])

  const others = list.filter((m) => m.id !== edit?.id)
  const free = (base: string, used: string[], sep: string) => {
    let name = base
    for (let i = 2; used.includes(name); i++) name = `${base}${sep}${i}`
    return name
  }
  const host = cloud
    ? cloud.name
    : f.host
        .trim()
        .replace(/^https?:\/\//, '')
        .split('/')[0]
  const titled = (path: string) =>
    f.name ||
    (host
      ? free(
          [host, path.replace(/^\/+/, '')].filter(Boolean).join(' · '),
          others.map((m) => m.name),
          ' ',
        )
      : '')
  const direct = backup && uploads(kind) // Upload directly, do not mount
  const name = titled(direct ? split(kind, f.path.trim()).root : f.path.trim())

  const errors = {
    name: !name.trim() ? t`Enter a name` : !saving && others.some((m) => m.name === name.trim()) ? t`Network storage with this name already exists` : '',
    host: oauth
      ? edit || f.back || f.ticket
        ? ''
        : t`Sign in first, then paste the URL`
      : !f.host.trim()
        ? t`Enter an address`
        : (kind === 'webdav' || kind === 's3') && !/^https?:\/\//.test(f.host)
          ? t`Invalid address. Example: https://dav.example.com`
          : '',
    path: (kind === 'nfs' || kind === 'smb' || kind === 's3') && !(kind === 'nfs' ? f.path.trim() : f.path.replace(/[\\/\s]/g, '')) ? t`Enter ${PH[kind].label}` : '',
    key: auth === 'own' && !f.key && !keySaved ? t`Choose a private key file` : '',
  }
  const input = (path = f.path.trim()) => ({
    id: edit?.id,
    kind,
    name: titled(path).trim(),
    host: f.host.trim(),
    path,
    port: +f.port || 0,
    user: kind === 'nfs' ? '' : f.user.trim(),
    auth,
    pass: kind === 'nfs' || auth === 'key' ? '' : f.pass,
    key: auth === 'own' ? f.key : oauth ? f.ticket : '',
    mount: edit?.mount ?? '',
    readonly: f.readonly,
    auto: f.auto,
  })

  // The sign-in URL works only once, so keep the credential it was exchanged for
  const signIn = async () => {
    if (!oauth || !f.back) return f.ticket
    const r = await request<{ ticket: string }>('/api/v1/mounts/code', 'POST', { url: f.back })
    setF((x) => ({ ...x, back: '', ticket: r.ticket }))
    return r.ticket
  }
  // made is the part created while choosing a folder; it is only created at backup time, so it must not go into the mount path
  const save = async (path?: string, made = '') => {
    setSaving(true)
    let ticket: string
    try {
      ticket = await signIn()
    } catch (e) {
      setSaving(false)
      return setProblem((e as Error).message)
    }
    const { root, dir } = split(kind, path ?? f.path.trim())
    const share = made ? path!.slice(0, -made.length - 1) : path
    const x = { ...input(direct ? root : share), ...(oauth && { key: ticket }), ...(direct && { auto: false }) }
    // The server assigns mount points in order (/mnt/cloud1, /mnt/net1, ...); the name is just a label
    const now = await mountAction(direct ? 'save?mount=0' : 'save', x, edit ? t`Saved ${x.name}` : backup ? t`Added ${x.name}` : t`Mounted ${x.name}`)
    setSaving(false)
    const at = edit?.mount ?? now?.find((m) => m.name === x.name)?.mount
    if (now && at) (onSaved?.(at, direct ? dir || undefined : made || (backup && kind === 'smb' && x.path.includes('/') ? '' : undefined)), onClose())
    else setMore(true)
  }
  // Listing the folders on the server also tests the address and account
  const choose = async () => {
    setTried(true)
    if (errors.host || errors.key || saving) return
    setSaving(true)
    setProblem('')
    try {
      const ticket = await signIn()
      setFirst(await remoteInside({ ...input(kind === 'nfs' || kind === 'sftp' ? '/' : ''), ...(oauth && { key: ticket }) }))
      setPicking(true)
    } catch (e) {
      setProblem((e as Error).message)
    }
    setSaving(false)
  }
  // If no folder is set yet, choose one first, then mount right away
  const next = !edit && !f.path.trim()
  const submit = () => {
    setTried(true)
    if ((errors.name && (f.host || cloud)) || (!next && errors.path)) setMore(true)
    if (errors.name || errors.host || errors.key || saving) return
    if (next) return void choose()
    if (!errors.path) void save()
  }
  const ported = kind === 'ftp' || kind === 'sftp'
  const dirty = JSON.stringify(raw) !== JSON.stringify(init)
  const Shell = inline ? Bare : Dialog

  return (
    <>
      <Shell
        open={open}
        onClose={onClose}
        title={edit ? t`Edit ${edit.name}` : backup ? t`Add backup destination` : t`Mount network storage`}
        desc={
          edit
            ? t`Reconnects automatically after saving.`
            : !backup
              ? t`Use another computer, NAS or cloud drive like a local folder.`
              : direct
                ? t`Backups are sent directly; nothing is mounted on the NAS.`
                : t`To back up to a shared folder, it needs to be mounted on the NAS.`
        }
        footer={
          <>
            {inline && <span className="mr-auto text-xs text-mute">{dirty ? t`Reconnects automatically after saving` : ''}</span>}
            <Button onClick={onClose} disabled={inline && !dirty}>
              {inline ? t`Revert` : t`Cancel`}
            </Button>
            <Button variant="primary" type="submit" form={inline ? 'edit-mount' : 'add-mount'} loading={saving} disabled={(viaOpenList && !port) || (inline && !dirty)}>
              {edit ? t`Save` : next ? t`Next` : backup ? t`Add` : t`Mount`}
            </Button>
          </>
        }
      >
        <form
          id={inline ? 'edit-mount' : 'add-mount'}
          className="space-y-5"
          onSubmit={(e) => {
            e.preventDefault()
            submit()
          }}
        >
          {problem && (
            <Callout tone="bad" title={oauth ? t`Couldn't sign in` : t`Couldn't connect`}>
              {WRONG.some((w) => problem.includes(w)) ? t`Check the account, password and access permissions` : problem}
              {(kind === 'nfs' || kind === 's3' || kind === 'smb') &&
                (kind === 'nfs'
                  ? t`. If the address and account are correct, enter the ${PH[kind].label} under "More options".`
                  : t`. If the address and account are correct, enter the ${PH[kind].label} name under "More options".`)}
            </Callout>
          )}
          {!edit && (
            <div className="space-y-2.5">
              <Segmented
                full
                label={t`Source`}
                value={cloud ? 'cloud' : 'server'}
                onChange={(v) => setF(v === 'cloud' ? { ...EMPTY, cloud: 'drive', kind: 'drive' } : EMPTY)}
                options={[
                  { id: 'server', name: t`Computer or server` },
                  { id: 'cloud', name: t`Cloud drive` },
                ]}
              />
              {cloud ? (
                <CloudPicker
                  value={cloud.id}
                  onChange={(c) => (setProblem(''), setTried(false), setF({ ...EMPTY, cloud: c.id, kind: c.kind, host: c.host ?? '', user: c.via === 'openlist' ? 'admin' : '' }))}
                />
              ) : (
                <div role="radiogroup" aria-label={t`Protocols`} className="flex justify-between">
                  {SERVERS.map((k) => (
                    <button
                      key={k}
                      type="button"
                      role="radio"
                      aria-checked={kind === k}
                      title={NET_KINDS[k].desc}
                      onClick={() => k !== kind && set({ kind: k, host: /^https?:/.test(f.host) && k !== 'webdav' && k !== 's3' ? host.split(':')[0] : f.host, port: '', path: '', pass: '' })}
                      className={cn('h-8 rounded-md px-2 text-[13px] transition-colors sm:px-4', kind === k ? 'bg-track text-ink' : 'text-sub hover:text-ink')}
                    >
                      {NET_KINDS[k].name}
                    </button>
                  ))}
                </div>
              )}
            </div>
          )}

          {viaOpenList && <OpenListHint name={cloud!.name} port={port} />}
          {oauth && <CloudLogin key={kind} kind={kind} name={NET_KINDS[kind].name} back={f.back} again={!!edit || !!f.ticket} error={tried && errors.host} onBack={(back) => set({ back })} />}
          {!oauth && !cloud && (
            <Field label={kind === 's3' ? t`Endpoint` : t`Address`} error={tried && errors.host}>
              {(id) => (
                <Input
                  id={id}
                  value={raw.host}
                  onChange={(e) => set({ host: e.target.value })}
                  onBlur={() => setF(f)}
                  placeholder={PH[kind].host}
                  invalid={tried && !!errors.host}
                  autoComplete="off"
                  spellCheck={false}
                  data-autofocus
                />
              )}
            </Field>
          )}
          {kind !== 'nfs' && !oauth && !(viaOpenList && !port) && (
            <div className={cn('grid gap-4', !auth && 'sm:grid-cols-2')}>
              <Field label={kind === 's3' ? 'Access Key' : t`Username`}>
                {(id) => (
                  <Input
                    id={id}
                    value={f.user}
                    onChange={(e) => set({ user: e.target.value })}
                    placeholder={kind === 'smb' ? t`Leave blank if none` : undefined}
                    autoComplete="off"
                    spellCheck={false}
                  />
                )}
              </Field>
              {!auth && (
                <Field
                  label={kind === 's3' ? 'Secret Key' : raw.cloud === 'nutstore' ? t`App password` : t`Password`}
                  hint={raw.cloud === 'nutstore' && t`Generate one under "Security options" on the Nutstore website`}
                >
                  {(id) => (
                    <Input
                      id={id}
                      type="password"
                      value={f.pass}
                      onChange={(e) => set({ pass: e.target.value })}
                      placeholder={edit ? t`Leave blank to keep the current one` : undefined}
                      autoComplete="new-password"
                    />
                  )}
                </Field>
              )}
            </div>
          )}
          {kind === 'sftp' && (
            <button type="button" className={cn('-mt-2 block text-xs text-sub', LINK)} onClick={() => set({ auth: auth ? '' : keySaved ? 'own' : 'key', pass: '', key: '' })}>
              {auth ? t`Use a password instead` : t`Use a key instead`}
            </button>
          )}
          {auth && <KeyLogin auth={auth} pass={f.pass} saved={keySaved} error={tried && errors.key} onChange={set} />}

          {!(viaOpenList && !port) && (
            <More open={inline || more} onChange={setMore} bare={inline}>
              <div className={cn('grid grid-cols-1 gap-4', ported && 'sm:grid-cols-[minmax(0,1fr)_96px]')}>
                <Field label={PH[kind].label} error={tried && !next && errors.path}>
                  {(id) => (
                    <div className="flex gap-2">
                      <Input
                        id={id}
                        value={f.path}
                        onChange={(e) => set({ path: e.target.value })}
                        placeholder={edit ? PH[kind].path : t`Choose in the next step`}
                        invalid={tried && !next && !!errors.path}
                        className="min-w-0 flex-1"
                        autoComplete="off"
                        spellCheck={false}
                      />
                      {edit && (
                        <Button icon={ICON.folder} onClick={() => void choose()} disabled={saving} className="shrink-0">
                          {t`Select`}
                        </Button>
                      )}
                    </div>
                  )}
                </Field>
                {ported && (
                  <Field label={t`Port`}>
                    {(id) => <Input id={id} value={f.port} onChange={(e) => set({ port: e.target.value.replace(/\D/g, '') })} placeholder={String(NET_KINDS[kind].port)} inputMode="numeric" />}
                  </Field>
                )}
              </div>
              <Field label={t`Name`} error={tried && !!(f.host || cloud) && errors.name}>
                {(id) => <Input id={id} value={f.name} onChange={(e) => set({ name: e.target.value })} placeholder={name || t`Automatic`} autoComplete="off" />}
              </Field>
              {!backup && (
                <div className="flex flex-wrap gap-x-8 gap-y-3">
                  <Checkbox checked={f.auto} onChange={(auto) => set({ auto })}>
                    {t`Mount at startup`}
                  </Checkbox>
                  <Checkbox checked={f.readonly} onChange={(readonly) => set({ readonly })}>
                    {t`Read-only (protects remote files from accidental deletion)`}
                  </Checkbox>
                </div>
              )}
            </More>
          )}
        </form>
      </Shell>
      <RemotePicker
        open={open && picking}
        server={host}
        input={input}
        first={first}
        create={backup}
        action={edit ? t`Select` : backup ? t`Add` : t`Mount`}
        onClose={() => setPicking(false)}
        onPick={(path, _, made) => (!made && set({ path }), !edit && void save(path, made))}
      />
    </>
  )
}
