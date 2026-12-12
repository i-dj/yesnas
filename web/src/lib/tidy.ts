import { formatCompose } from './compose'
import { t } from './i18n'

const JSON_FILE = /\.(json|webmanifest)$/i
const COMPOSE = /^(docker-)?compose.*\.ya?ml$/i
const CONF = /\.(ini|conf|cfg|cnf|toml|properties|nginx)$|^caddyfile$/i

export const canTidy = (name: string) => JSON_FILE.test(name) || COMPOSE.test(name) || CONF.test(name)

/** Re-lay out indent and blank lines without changing content; throws the reason when it can't parse */
export function tidy(name: string, text: string) {
  if (JSON_FILE.test(name)) return tidyJson(text)
  if (COMPOSE.test(name)) return formatCompose(text)
  return tidyConf(text, /^caddyfile$/i.test(name) ? '\t' : '    ')
}

/** Re-lay out token by token: no number conversion, so very long numbers don't change */
function tidyJson(text: string) {
  try {
    JSON.parse(text)
  } catch (e) {
    throw new Error(t`Invalid JSON: ${(e as Error).message}`, { cause: e })
  }
  let out = ''
  let deep = 0
  const line = () => `\n${'  '.repeat(deep)}`
  const list = text.match(/"(?:\\.|[^"\\])*"|[{}[\],:]|[^\s{}[\],:"]+/g) ?? []
  list.forEach((t, i) => {
    if (t === '{' || t === '[') {
      deep++
      out += t + (list[i + 1] === '}' || list[i + 1] === ']' ? '' : line())
    } else if (t === '}' || t === ']') {
      deep--
      out += (list[i - 1] === '{' || list[i - 1] === '[' ? '' : line()) + t
    } else out += t === ',' ? t + line() : t === ':' ? ': ' : t
  })
  return `${out}\n`
}

function tidyConf(text: string, tab: string) {
  const lines = text.split('\n').map((l) => l.trimEnd())
  const sections = lines.some((l) => /^\s*\[.+\]$/.test(l))
  // for brace-nested formats like nginx and Caddy, indent by level
  const braces = !sections && lines.some((l) => /\{$/.test(l.replace(/\s+#.*$/, '')))
  const out: string[] = []
  let deep = 0
  // content spanning lines inside quotes or """ must not be touched; if present, only strip trailing whitespace
  const multi = /"""|'''|\\$/m.test(text) || (braces && lines.some((l) => (l.replace(/\\.|#.*$/g, '').match(/"/g)?.length ?? 0) % 2 || (l.replace(/\\.|#.*$/g, '').match(/'/g)?.length ?? 0) % 2))
  if (multi) return text.replace(/^\n+/, '').replace(/\n*$/, '\n')
  for (const l of lines) {
    const t = l.trim()
    if (!t) {
      if (out.length && out[out.length - 1]) out.push('')
      continue
    }
    if (braces) {
      const code = t.replace(/(^|\s)#.*$/, '').trim()
      if (code.startsWith('}')) deep = Math.max(0, deep - 1)
      out.push(tab.repeat(deep) + t)
      if (code.endsWith('{')) deep++
      continue
    }
    if (sections && /^\[.+\]$/.test(t)) {
      // one blank line between sections; a comment right before a section goes with it
      let i = out.length
      while (i && /^\s*[#;]/.test(out[i - 1])) i--
      if (i && out[i - 1]) out.splice(i, 0, '')
    }
    // in files with sections, spaces around the equals sign don't matter; in those without, a script may read them, so leave them
    out.push(sections && !/^[#;]/.test(t) ? l.replace(/^(\s*[\w.@-]+(?: [\w.@-]+)*)[ \t]*=[ \t]*(?=\S)/, '$1 = ') : l)
  }
  while (out.length && !out[out.length - 1]) out.pop()
  return `${out.join('\n')}\n`
}
