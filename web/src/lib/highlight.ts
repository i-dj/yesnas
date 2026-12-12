/** Lightweight code highlighting, no third-party library: recognizes comments, strings, numbers, keywords and config keys by language family */

export type Tone = 'com' | 'str' | 'num' | 'kw' | 'key' | 'tag'
export type Piece = { text: string; tone?: Tone }

const words = (s: string) => `\\b(?:${s.trim().split(/\s+/).join('|')})\\b`
const DQ = '"(?:\\\\.|[^"\\\\\\n])*"'
const SQ = "'(?:\\\\.|[^'\\\\\\n])*'"
const STR = `${DQ}|${SQ}`
const NUM = '\\b(?:0x[\\da-fA-F]+|\\d[\\d_]*(?:\\.\\d+)?(?:e[+-]?\\d+)?)\\b'

type Rules = Partial<Record<Tone, string>>
const make = (r: Rules, flags = '') => new RegExp((['com', 'key', 'tag', 'str', 'kw', 'num'] as Tone[]).flatMap((t) => (r[t] ? [`(?<${t}>${r[t]})`] : [])).join('|'), `gm${flags}`)

const CODE = words(`abstract as async await bool boolean break case catch chan char class const constructor continue debugger default defer delete do double elif else enum export extends extern
  fallthrough false final finally float fn for from func fun function get go goto guard if impl implements import in init instanceof int interface internal is let long loop map match mod mut namespace new nil null
  of override package private protected protocol pub public range readonly return select self set short signed sizeof static string struct super switch template this throw throws trait true try type typedef typeof
  undefined union unsafe unsigned use using val var virtual void volatile when where while with yield`)
const SCRIPT = words(`and as assert async await begin break case class continue def del do done elif else end ensure esac except exec exit export false False fi finally for from function global if import in is
  lambda local module next nil None nonlocal not null or pass raise require rescue return self set source then true True try unless until when while with yield`)
const SQL = words(`add all alter and as asc begin between by case commit constraint create cross database default delete desc distinct drop else end exists false foreign from full group having if in index inner insert into is
  join key left like limit not null offset on or order outer primary references returning right rollback select set table then transaction true union unique update using values view when where with`)
const FLAG = words('true false yes no on off null none')

const C_LIKE = make({ com: '//.*|/\\*[\\s\\S]*?(?:\\*/|$(?![\\s\\S]))', str: `${STR}|\`(?:\\\\.|[^\`\\\\])*\``, kw: CODE, num: NUM })
const HASH = make({ com: '(?<=^|\\s)#.*', str: `"""[\\s\\S]*?"""|'''[\\s\\S]*?'''|${STR}`, tag: '\\$\\{[^}\\n]*\\}|\\$\\w+', kw: SCRIPT, num: NUM })
const CONF = make({ com: '(?<=^|\\s)[#;].*', key: '^[ \\t]*(?:- +)?(?:export +)?[\\w.@/$-]+(?=[ \\t]*(?::(?=\\s|$)|=))', tag: '^[ \\t]*\\[.*\\][ \\t]*$|\\$\\{[^}\\n]*\\}', str: STR, kw: FLAG, num: NUM }, 'i')
const NGINX = make({ com: '#.*', key: '^[ \\t]*[a-z_]\\w*(?=[ \\t{])', tag: '\\$\\w+', str: STR, kw: FLAG, num: NUM })
const JSON_ = make({ com: '//.*', key: `${DQ}(?=\\s*:)`, str: DQ, kw: 'true|false|null', num: `-?${NUM}` })
const XML = make({ com: '<!--[\\s\\S]*?(?:-->|$(?![\\s\\S]))', tag: '</?[\\w:.-]+|/?>|<[?!][^>]*>', key: '\\b[\\w:.-]+(?==["\'])', str: '(?<==)(?:"[^"]*"|\'[^\']*\')' })
const CSS = make({ com: '/\\*[\\s\\S]*?(?:\\*/|$(?![\\s\\S]))|^\\s*//.*', key: '[\\w-]+(?=\\s*:\\s[^{}]*(?:;|$))', tag: '[.#][a-zA-Z][\\w-]*|@[\\w-]+', str: STR, num: '-?\\b\\d+(?:\\.\\d+)?(?:px|r?em|%|vh|vw|m?s|deg|fr)?' })
const QUERY = make({ com: '--.*|/\\*[\\s\\S]*?(?:\\*/|$(?![\\s\\S]))', str: SQ, kw: SQL, num: NUM }, 'i')
const MD = make({ str: '```[\\s\\S]*?(?:```|$(?![\\s\\S]))|`[^`\\n]+`', key: '^#{1,6} .*', tag: '\\*\\*[^*\\n]+\\*\\*|\\[[^\\]\\n]*\\]\\([^)\\n]*\\)', com: '^> .*', kw: '^[ \\t]*(?:[-*+]|\\d+\\.) ' })
const LOG = make({ tag: words('warn warning WARN WARNING'), kw: words('error fail failed fatal panic ERROR FAIL FATAL PANIC'), com: '^\\[?\\d{4}[-/]\\d\\d[-/]\\d\\d[T ][\\d:.,Z+-]+\\]?', str: STR })

const BY_EXT: [RegExp, RegExp][] = [
  [/\.(m?[jt]sx?|cjs|go|c|h|cc|cpp|hpp|cs|java|kts?|swift|rs|php|dart|scala|groovy|gradle|proto|vue|svelte|ino)$/i, C_LIKE],
  [/\.(json[c5]?|webmanifest|map)$/i, JSON_],
  [/\.(html?|xml|svg|plist|xaml|rss|nfo|csproj)$/i, XML],
  [/\.(css|scss|less)$/i, CSS],
  [/\.sql$/i, QUERY],
  [/\.(md|markdown)$/i, MD],
  [/\.log(\.\d+)?$/i, LOG],
  [/nginx.*\.conf$|\.nginx$|^caddyfile$/i, NGINX],
  [/\.(ya?ml|toml|ini|conf|cfg|cnf|config|env|properties|service|timer|socket|mount|network|editorconfig|rules|list|inf|reg|desktop)$|^(\.env.*|\.?gitconfig|hosts|fstab)$/i, CONF],
  [/\.(py|sh|bash|zsh|fish|rb|pl|r|ps1|mk|cmake|tf|nix|awk)$|^(dockerfile|makefile|gnumakefile|vagrantfile|gemfile)/i, HASH],
]

/** Don't color anything longer than this, so typing doesn't lag */
const MAX = 400_000

/** Each colored line */
export function highlight(text: string, name: string): Piece[][] {
  const re = text.length < MAX && BY_EXT.find(([x]) => x.test(name))?.[1]
  if (!re) return text.split('\n').map((l) => [{ text: l }])
  const out: Piece[][] = [[]]
  const put = (s: string, tone?: Tone) =>
    s.split('\n').forEach((part, i) => {
      if (i) out.push([])
      if (part) out[out.length - 1].push({ text: part, tone })
    })
  let at = 0
  for (const m of text.matchAll(re)) {
    if (!m[0]) continue
    put(text.slice(at, m.index))
    put(m[0], Object.keys(m.groups!).find((k) => m.groups![k] !== undefined) as Tone)
    at = m.index + m[0].length
  }
  put(text.slice(at))
  return out
}
