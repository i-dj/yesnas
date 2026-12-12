// Check translations: node scripts/i18n-check.mjs [files or folders...] [--unused]
// Lists (a) Chinese characters outside src/i18n/zh/ (comments included) and (b) t`` keys with no Chinese in src/i18n/zh/*.ts;
// with --unused also (c) Chinese entries no code uses.
// Lines containing i18n-ignore are skipped for (a). English plural functions in src/i18n/en/*.ts count as handled for (b).
import { readdirSync, readFileSync, statSync } from 'node:fs'
import { join, relative, resolve } from 'node:path'

const HAN = /[　-鿿＀-￯]/
const root = new URL('../src/', import.meta.url).pathname
const zhDir = join(root, 'i18n/zh/')
const args = process.argv.slice(2).filter((a) => !a.startsWith('--'))
const showUnused = process.argv.includes('--unused')

const walk = (p) => (statSync(p).isDirectory() ? readdirSync(p).flatMap((x) => walk(join(p, x))) : /\.(tsx?|mjs)$/.test(p) ? [p] : [])
const all = walk(root)
const code = all.filter((f) => !f.includes('/i18n/'))
const targets = new Set(args.length ? args.flatMap((a) => walk(resolve(a))) : all)

/** Keys of a dictionary file's default export: `export default { ... }` or `export default NAME` with `const NAME = { ... }` */
const unq = (k) => (/^['"]/.test(k) ? k.slice(1, -1).replace(/\\(.)/g, '$1') : k)
function dictKeys(file) {
  const toks = readFileSync(file, 'utf8')
    .match(/'(?:[^'\\]|\\.)*'|"(?:[^"\\]|\\.)*"|`(?:[^`\\]|\\.)*`|\/\*[\s\S]*?\*\/|\/\/.*|=>|[{}[\](),:?=]|[^\s'"`{}[\](),:?=/]+|\//g)
    .filter((tk) => !tk.startsWith('//') && !tk.startsWith('/*'))
  let at = toks.findIndex((tk, i) => tk === 'default' && toks[i - 1] === 'export')
  if (at < 0) return []
  at++
  if (toks[at] !== '{') {
    const name = toks[at]
    at = toks.findIndex((tk, i) => tk === '{' && toks[i - 1] === '=' && toks[i - 2] === name && /^(const|let|var)$/.test(toks[i - 3]))
    if (at < 0) return []
  }
  const keys = []
  let depth = 0
  for (let i = at; i < toks.length; i++) {
    const tk = toks[i]
    if ('{[('.includes(tk)) depth++
    else if ('}])'.includes(tk)) {
      if (--depth === 0) break
    } else if (depth === 1 && toks[i + 1] === ':' && (toks[i - 1] === '{' || toks[i - 1] === ',')) keys.push(unq(tk))
  }
  return keys
}

const zh = new Map() // key -> file
for (const f of walk(zhDir)) for (const k of dictKeys(f)) zh.set(k, relative(process.cwd(), f))
const plurals = new Set(walk(join(root, 'i18n/en')).flatMap(dictKeys))

/** Scan one file: t keys (static parts joined with {0}, {1}...) and every string literal, with their positions */
function scan(src) {
  const keys = []
  const strings = []
  let i = 0
  const n = src.length
  let prev = '' // last meaningful character, to tell division from a regex
  const lineOf = (p) => src.slice(0, p).split('\n').length

  function str(q) {
    const start = i++
    let s = ''
    while (i < n && src[i] !== q) {
      if (src[i] === '\\') s += src[i++]
      s += src[i++]
    }
    i++
    return [start, s]
  }
  // template string: returns its static parts; ${} inside is scanned recursively
  function tpl() {
    i++
    const parts = ['']
    while (i < n && src[i] !== '`') {
      if (src[i] === '\\') parts[parts.length - 1] += src[i++] + src[i++]
      else if (src[i] === '$' && src[i + 1] === '{') {
        i += 2
        code('}')
        i++
        parts.push('')
      } else parts[parts.length - 1] += src[i++]
    }
    i++
    return parts
  }
  function code(end) {
    let depth = 0
    while (i < n) {
      const c = src[i]
      if (end && depth === 0 && c === end) return
      if (c === '/' && src[i + 1] === '/') {
        while (i < n && src[i] !== '\n') i++
        continue
      }
      if (c === '/' && src[i + 1] === '*') {
        const e = src.indexOf('*/', i + 2)
        i = e < 0 ? n : e + 2
        continue
      }
      if (c === '{') depth++
      if (c === '}') depth--
      const tagged = /\bt\s*$/.test(src.slice(Math.max(0, i - 3), i)) && !/[\w$.]t\s*$/.test(src.slice(Math.max(0, i - 4), i))
      if (c === '`') {
        const at = i
        const parts = tpl()
        const key = parts.reduce((k, p, j) => (j ? `${k}{${j - 1}}${p}` : p), '')
        if (tagged) keys.push([at, key])
        else strings.push(...parts)
        prev = '`'
        continue
      }
      if (c === '"' || c === "'") {
        const call = /\bt\(\s*$/.test(src.slice(Math.max(0, i - 4), i)) && !/[\w$.]t\(\s*$/.test(src.slice(Math.max(0, i - 5), i))
        const [at, s] = str(c)
        if (call) keys.push([at, s])
        else strings.push(s)
        prev = c
        continue
      }
      if (c === '/' && (prev === '' || '(,=:[!&|?{;+-*%>~^'.includes(prev) || /\b(return|typeof|case)$/.test(src.slice(Math.max(0, i - 7), i).trimEnd()))) {
        // regex literal
        i++
        let cls = false
        while (i < n && (src[i] !== '/' || cls)) {
          if (src[i] === '\\') i++
          else if (src[i] === '[') cls = true
          else if (src[i] === ']') cls = false
          i++
        }
        i++
        while (i < n && /[a-z]/.test(src[i])) i++
        prev = '/'
        continue
      }
      if (!/\s/.test(c)) prev = c
      i++
    }
  }
  code('')
  return { keys: keys.map(([p, k]) => [lineOf(p), k]), strings }
}

let chinese = 0
let missing = 0
for (const f of all) {
  if (!targets.has(f) || f.startsWith(zhDir)) continue
  const rel = relative(process.cwd(), f)
  readFileSync(f, 'utf8')
    .split('\n')
    .forEach((l, i) => {
      if (!HAN.test(l) || l.includes('i18n-ignore')) return
      console.log(`${rel}:${i + 1}: Chinese outside i18n/zh: ${l.trim()}`)
      chinese++
    })
}

// t(variable) can't be followed, so a zh key that appears as a plain string in code also counts as used
const used = new Set()
for (const f of code) {
  const r = scan(readFileSync(f, 'utf8'))
  r.strings.forEach((s) => used.add(s))
  r.keys.forEach(([, k]) => used.add(k))
  if (!targets.has(f)) continue
  const rel = relative(process.cwd(), f)
  for (const [l, k] of r.keys) {
    if (zh.has(k) || plurals.has(k) || !/[A-Za-z]/.test(k)) continue
    console.log(`${rel}:${l}: no Chinese: ${k}`)
    missing++
  }
}
let unused = 0
if (showUnused)
  for (const [k, f] of zh)
    if (!used.has(k)) {
      console.log(`${f}: unused: ${k}`)
      unused++
    }
console.log(`${chinese} lines with Chinese outside i18n/zh, ${missing} t keys with no Chinese${showUnused ? `, ${unused} unused zh keys` : ''}`)
process.exit(chinese + missing ? 1 : 0)
