import { useEffect, useState } from 'react'
import { useEdit } from '../api/access'
import { loadVms, vmInfo, vms } from '../api/vms'
import { Icon } from '../components/Icon'
import { ICON } from '../components/icons'
import { Button, PageHead } from '../components/ui'
import { dropQuery, navigate, useQueryParam } from '../lib/router'
import { useStore } from '../lib/store'
import { t } from '../lib/i18n'
import { Setup } from './nas/Setup'
import { gb, OS_GLYPH } from './vms/actions'
import { ConsoleDialog } from './vms/Console'
import { VmCard } from './vms/VmCard'
import { CreateVmDialog } from './vms/VmDialogs'
import { VmPage } from './vms/VmPage'

/** #/vm is the list, #/vm?id= is the page of one VM */
export function Vms() {
  const edit = useEdit()
  const all = useStore(vms)
  const list = all ?? []
  const info = useStore(vmInfo)
  useEffect(() => void loadVms(), [])
  const id = useQueryParam('id')
  const sel = list.find((v) => v.id === id)
  const gone = !!id && !!all && !sel
  // Deleted: go back to the list
  useEffect(() => void (gone && dropQuery('id')), [gone])
  const [creating, setCreating] = useState(false)
  const [console_, setConsole] = useState<string | null>(null)

  const running = list.filter((v) => v.state === 'running')
  const vcpu = running.reduce((a, v) => a + v.vcpu, 0)
  const ram = running.reduce((a, v) => a + v.ram, 0)
  const ready = !!info && !info.setup

  const home = (
    <main className="page pb-16">
      <PageHead
        title={t`Virtual machines`}
        meta={
          info &&
          !!list.length && <span className="font-sans text-[13px] tracking-normal max-sm:hidden">{t`${vcpu} / ${info.cores} cores · ${+(ram / 1024).toFixed(1)} / ${gb(info.memory)} allocated`}</span>
        }
      >
        {edit && (
          <Button icon={ICON.plus} disabled={!ready} onClick={() => setCreating(true)}>
            {t`Create VM`}
          </Button>
        )}
      </PageHead>

      {!!info?.setup && (
        <div className="mt-6">
          <Setup command={info.setup} />
        </div>
      )}
      {info && !list.length && (
        <div className="flex flex-col items-center py-32 text-center">
          <Icon d={OS_GLYPH.windows} size={56} stroke={0.8} className="text-mute" />
          <h2 className="mt-8 text-2xl font-semibold tracking-tight">{t`Run another computer on your NAS`}</h2>
          <p className="mt-2 text-sm text-sub">{t`Windows or Linux, right in your browser.`}</p>
        </div>
      )}
      <div className="mt-8 grid gap-4">
        {list.map((v) => (
          <VmCard key={v.id} vm={v} onOpen={() => navigate(`#/vm?id=${v.id}`)} onConsole={() => setConsole(v.id)} />
        ))}
      </div>
    </main>
  )

  if (id && !all) return null
  return (
    <>
      {sel ? <VmPage key={sel.id} vm={sel} onConsole={() => setConsole(sel.id)} /> : home}
      <svg aria-hidden="true" className="absolute size-0">
        <filter id="vm-clear" x="0" y="0" width="1" height="1" colorInterpolationFilters="sRGB">
          <feColorMatrix values="1 0 0 0 0  0 1 0 0 0  0 0 1 0 0  2 2 2 0 -.45" />
        </filter>
      </svg>
      <ConsoleDialog vm={list.find((v) => v.id === console_) ?? null} onClose={() => setConsole(null)} />
      <CreateVmDialog open={creating} onClose={() => setCreating(false)} />
    </>
  )
}
