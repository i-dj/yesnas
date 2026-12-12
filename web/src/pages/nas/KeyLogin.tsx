import { useEffect, useRef, useState } from 'react'
import { publicKey, type NetAuth } from '../../api/mounts'
import { Field, Input } from '../../components/form'
import { ICON } from '../../components/icons'
import { Button } from '../../components/ui'
import { copyText } from '../../lib/copy'
import { toast } from '../../lib/toast'
import { t } from '../../lib/i18n'

type Props = { auth: NetAuth; pass: string; saved: boolean; error: string | false; onChange: (p: { auth?: NetAuth; key?: string; pass?: string }) => void }

/** SFTP key login: use YesNAS's key (add the public key to the server), or choose an existing private key file */
export function KeyLogin({ auth, pass, saved, error, onChange }: Props) {
  const [pub, setPub] = useState('')
  const [problem, setProblem] = useState('')
  const [file, setFile] = useState('')
  const picker = useRef<HTMLInputElement>(null)
  useEffect(() => {
    if (auth === 'key') publicKey().then(setPub, (e: Error) => setProblem(e.message))
  }, [auth])
  const read = async (f?: File) => {
    if (!f) return
    if (f.size > 32_000) return void toast.error(t`This isn't a private key file`)
    setFile(f.name)
    onChange({ auth: 'own', key: await f.text(), pass: '' })
  }
  return auth === 'key' ? (
    <Field label={t`YesNAS public key`} error={problem} hint={t`Copy it and add it to this user's ~/.ssh/authorized_keys on the server, one key per line`}>
      {(id) => (
        <div className="flex gap-2">
          <Input id={id} value={pub} readOnly onFocus={(e) => e.target.select()} className="min-w-0 flex-1 font-mono text-[13px]" />
          <Button icon={ICON.copy} disabled={!pub} onClick={() => void copyText(pub, t`Public key copied`, '')} className="shrink-0">
            {t`Copy`}
          </Button>
          <Button onClick={() => onChange({ auth: 'own' })} className="shrink-0">
            {t`Use existing key`}
          </Button>
        </div>
      )}
    </Field>
  ) : (
    <div className="grid gap-4 sm:grid-cols-2">
      <Field label={t`Private key file`} error={error} hint={t`Choose the private key, not the .pub file. Its public key must already be on the server`}>
        {(id) => (
          <div className="flex gap-2">
            <Input
              id={id}
              value={file || (saved ? t`Saved` : '')}
              readOnly
              placeholder={t`e.g. id_ed25519`}
              onClick={() => picker.current?.click()}
              invalid={!!error}
              className="min-w-0 flex-1 cursor-pointer"
            />
            <Button icon={ICON.folder} onClick={() => picker.current?.click()} className="shrink-0">
              {t`Select`}
            </Button>
            <input ref={picker} type="file" hidden onChange={(e) => (void read(e.target.files?.[0]), (e.target.value = ''))} />
          </div>
        )}
      </Field>
      <Field
        label={t`Key passphrase (optional)`}
        hint={
          <button type="button" className="transition-colors hover:text-ink" onClick={() => (setFile(''), onChange({ auth: 'key', key: '', pass: '' }))}>
            {t`Use YesNAS's key instead`}
          </button>
        }
      >
        {(id) => (
          <Input
            id={id}
            type="password"
            value={pass}
            onChange={(e) => onChange({ pass: e.target.value })}
            placeholder={saved && !file ? t`Leave blank to keep the current one` : undefined}
            autoComplete="new-password"
          />
        )}
      </Field>
    </div>
  )
}
