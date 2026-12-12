/** Parse a docker run command pasted by the user into a create-container form */
import { t } from './i18n'

export type RunPort = { host: string; ct: string; proto: string; ip: string }
export type RunMount = { source: string; target: string; ro: boolean }
export type Run = {
  image: string
  name: string
  ports: RunPort[]
  mounts: RunMount[]
  env: { k: string; v: string }[]
  restart: string
  network: string
  memory: string // MB
  /** parts that weren't used, to tell the user */
  skipped: string[]
  /** things the user should notice */
  warn: string[]
}

/** Split by shell rules: quotes, backslashes, line continuations */
export function words(cmd: string): string[] {
  const out: string[] = []
  let cur = ''
  let has = false
  let q: '' | '"' | "'" = ''
  for (let i = 0; i < cmd.length; i++) {
    const c = cmd[i]
    if (q === "'") {
      if (c === "'") q = ''
      else cur += c
      continue
    }
    if (c === '\\') {
      const n = cmd[i + 1]
      if (n === '\n') {
        i++
        continue
      }
      if (n === '\r' && cmd[i + 2] === '\n') {
        i += 2
        continue
      }
      if (n !== undefined && (!q || '"\\$`'.includes(n))) {
        cur += n
        has = true
        i++
        continue
      }
      cur += c
      continue
    }
    if (q === '"') {
      if (c === '"') q = ''
      else cur += c
      continue
    }
    if (c === '"' || c === "'") {
      q = c
      has = true
      continue
    }
    if (/\s/.test(c)) {
      if (cur || has) out.push(cur)
      cur = ''
      has = false
      continue
    }
    cur += c
  }
  if (cur || has) out.push(cur)
  return out
}

// options without a value
const FLAGS = new Set([
  '-d',
  '--detach',
  '-i',
  '--interactive',
  '-t',
  '--tty',
  '--rm',
  '--privileged',
  '--init',
  '-P',
  '--publish-all',
  '--read-only',
  '--no-healthcheck',
  '--oom-kill-disable',
  '-q',
  '--quiet',
])
// not needed and harmless to running, so no warning
const QUIET = new Set(['-d', '--detach', '-i', '--interactive', '-t', '--tty', '--rm', '--pull'])

const toMB = (v: string) => {
  const m = /^(\d+(?:\.\d+)?)\s*([bkmg]?)b?$/i.exec(v.trim())
  if (!m) return ''
  const n = +m[1]
  const mb = { b: n / 1024 ** 2, k: n / 1024, m: n, g: n * 1024, '': n / 1024 ** 2 }[m[2].toLowerCase() as 'b' | 'k' | 'm' | 'g' | '']
  return String(Math.max(1, Math.round(mb)))
}

function port(v: string): RunPort | null {
  const [main, proto = 'tcp'] = v.split('/')
  const p = main.split(':')
  if (p.length === 1) return { host: p[0], ct: p[0], proto, ip: '' }
  if (p.length === 2) return { host: p[0], ct: p[1], proto, ip: '' }
  if (p.length === 3) return { host: p[1], ct: p[2], proto, ip: p[0] }
  return null
}

export function parseRun(cmd: string): Run | string {
  const w = words(cmd.trim())
  // docker run / docker container run / podman run; pasting only the arguments also works
  let i = 0
  if (/^(sudo)$/.test(w[i] ?? '')) i++
  if (/^(docker|podman)$/.test(w[i] ?? '')) i++
  if (w[i] === 'container') i++
  if (w[i] === 'run') i++
  else if (i > 0 || !(w[0] ?? '').startsWith('-')) return t`Only docker run commands are supported`
  const r: Run = { image: '', name: '', ports: [], mounts: [], env: [], restart: '', network: '', memory: '', skipped: [], warn: [] }
  const skip = (s: string) => !r.skipped.includes(s) && r.skipped.push(s)
  for (; i < w.length; i++) {
    let a = w[i]
    if (!a.startsWith('-') || a === '-') break
    // combined ones such as -dit
    if (/^-[a-zA-Z]{2,}$/.test(a) && [...a.slice(1)].every((c) => FLAGS.has('-' + c))) {
      for (const c of a.slice(1)) if (!QUIET.has('-' + c)) skip('-' + c)
      continue
    }
    let v: string | undefined
    const eq = a.indexOf('=')
    if (a.startsWith('--') && eq > 0) {
      v = a.slice(eq + 1)
      a = a.slice(0, eq)
    } else if (/^-[pevm]./.test(a)) {
      v = a.slice(2)
      a = a.slice(0, 2)
    }
    if (FLAGS.has(a)) {
      if (!QUIET.has(a)) skip(a)
      continue
    }
    if (v === undefined) v = w[++i] ?? ''
    switch (a) {
      case '-p':
      case '--publish': {
        const p = port(v)
        if (p) r.ports.push(p)
        else skip(`-p ${v}`)
        break
      }
      case '-e':
      case '--env': {
        const k = v.split('=')[0]
        r.env.push({ k, v: v.includes('=') ? v.slice(k.length + 1) : '' })
        break
      }
      case '-v':
      case '--volume': {
        const p = v.split(':')
        if (p.length < 2) skip(`-v ${v}`)
        else r.mounts.push({ source: p[0], target: p[1], ro: (p[2] ?? '').split(',').includes('ro') })
        break
      }
      case '--mount': {
        const o = Object.fromEntries(v.split(',').map((x) => [x.split('=')[0], x.includes('=') ? x.slice(x.indexOf('=') + 1) : 'true']))
        const source = o.source ?? o.src ?? ''
        const target = o.target ?? o.dst ?? o.destination ?? ''
        if (source && target && (o.type ?? 'volume') !== 'tmpfs') r.mounts.push({ source, target, ro: o.readonly === 'true' || o.ro === 'true' || 'readonly' in o })
        else skip(`--mount ${v}`)
        break
      }
      case '--name':
        r.name = v
        break
      case '--restart':
        r.restart = v.split(':')[0]
        break
      case '--network':
      case '--net':
        r.network = v
        break
      case '-m':
      case '--memory':
        r.memory = toMB(v)
        if (!r.memory) skip(`--memory ${v}`)
        break
      default:
        if (!QUIET.has(a)) skip(v ? `${a} ${v}` : a)
    }
  }
  r.image = w[i] ?? ''
  if (!r.image) return t`No image name found`
  // when the version is a variable (such as :${VERSION}) or missing, use latest
  const tag = /^(.+?)(?::([^:/@]+))?(@.+)?$/.exec(r.image)!
  if (!tag[3] && (!tag[2] || tag[2].includes('$'))) r.image = `${tag[1]}:latest`
  if (w.length > i + 1) skip(t`Command ${w.slice(i + 1).join(' ')}`)
  const vars = [...new Set([...w.slice(0, i), ...w.slice(i + 1)].join(' ').match(/\$\{?\w+\}?/g) ?? [])]
  if (vars.length) r.warn.push(t`Unreplaced variables ${vars.join(t`, `)}. Change them to actual values`)
  return r
}
