/**
 * Languages: code is written in English inside t`...`; Chinese lives in i18n/zh/*.ts, keyed by the English.
 * Values are {0}, {1} in the key; a translation may reorder them. English plurals are functions in i18n/en/*.ts.
 * The language is fixed before the page starts and the page reloads when it changes, so t works at module top level.
 */
export type Lang = 'zh' | 'en'
export type Theme = 'dark' | 'light'
/** The user's choice; system follows the system */
export type Prefs = { theme: 'system' | Theme; lang: 'system' | Lang }

const KEY = 'yesnas.ui'

/** The last choice, kept in the browser first so the page doesn't wait for the server on open */
export function cachedPrefs(): Prefs {
  try {
    const v = JSON.parse(localStorage.getItem(KEY) ?? '{}') as Partial<Prefs>
    // use dark when no theme was chosen
    return { theme: v.theme === 'light' || v.theme === 'system' ? v.theme : 'dark', lang: v.lang === 'zh' || v.lang === 'en' ? v.lang : 'system' }
  } catch {
    return { theme: 'dark', lang: 'system' }
  }
}

export const systemLang = (): Lang => (/^zh\b/i.test(navigator.language) || !navigator.language ? 'zh' : 'en')
const pickLang = (p: Prefs): Lang => (p.lang === 'system' ? systemLang() : p.lang)

/** Current language, fixed for the whole page lifetime */
export const lang: Lang = pickLang(cachedPrefs())
/** Locale used for date and number formats */
export const locale = lang === 'en' ? 'en-US' : 'zh-CN'
export const isEn = lang === 'en'

document.documentElement.lang = locale
// Backend messages reply in this language; also added to addresses the browser opens directly, such as the WebDAV page and downloads
document.cookie = `yesnas-lang=${lang}; path=/; max-age=31536000; samesite=lax`

type Entry = string | ((...v: never[]) => string)
export type Dict = Record<string, Entry>

const dict: Dict = isEn ? (await import('../i18n/en')).EN : (await import('../i18n/zh')).ZH

const keyOf = (parts: readonly string[]) => parts.reduce((k, p, i) => (i ? `${k}{${i - 1}}${p}` : p), '')

function fill(s: string, v: readonly unknown[]) {
  return s.replace(/\{(\d+)\}/g, (m, i: string) => (Number(i) < v.length ? String(v[Number(i)]) : m))
}

/**
 * Translate: t`${n} items` or t('{0} items', n); without a translation the English is shown.
 * When the same English needs different translations, add @context, e.g. t`Stopped@vm`; it is dropped when shown.
 */
export function t(s: TemplateStringsArray | string, ...v: unknown[]): string {
  const key = typeof s === 'string' ? s : keyOf(s)
  const e = dict[key]
  if (typeof e === 'function') return (e as (...a: unknown[]) => string)(...v)
  return fill(e ?? key.replace(/@[^@{}]+$/, ''), v)
}

/** Apply the theme: follows the system when set to system */
const light = matchMedia('(prefers-color-scheme: light)')
let themePref = cachedPrefs().theme
export const theme = (): Theme => (themePref === 'system' ? (light.matches ? 'light' : 'dark') : themePref)
function applyTheme() {
  const v = theme()
  const root = document.documentElement
  root.dataset.theme = v
  root.style.colorScheme = v
  const bg = getComputedStyle(root).getPropertyValue('--color-canvas').trim()
  document.querySelectorAll<HTMLMetaElement>('meta[name=theme-color]').forEach((m) => bg && (m.content = bg))
}
light.addEventListener('change', () => themePref === 'system' && applyTheme())
applyTheme()

/** Switch to a new choice: the theme takes effect at once, a language change reloads the page */
export function applyPrefs(p: Prefs) {
  localStorage.setItem(KEY, JSON.stringify(p))
  themePref = p.theme
  applyTheme()
  if (pickLang(p) !== lang) location.reload()
}
