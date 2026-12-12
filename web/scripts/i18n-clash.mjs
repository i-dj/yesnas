// Find English keys that get different Chinese in different zh files (and different plural forms in en files): node scripts/i18n-clash.mjs
import { createServer } from 'vite'
import { readdirSync } from 'node:fs'
const s = await createServer({ server: { middlewareMode: true }, appType: 'custom', logLevel: 'silent' })
const show = (v) =>
  typeof v === 'function'
    ? 'fn:' +
      [0, 1, 2, 5]
        .map((n) => {
          try {
            return v(n, n, n)
          } catch {
            return '?'
          }
        })
        .join('|')
    : v
for (const dir of ['src/i18n/zh/', 'src/i18n/en/']) {
  const seen = {}
  for (const f of readdirSync(dir).filter((x) => x.endsWith('.ts'))) {
    const m = (await s.ssrLoadModule('/' + dir + f)).default
    for (const [k, v] of Object.entries(m)) (seen[k] ??= []).push([f, show(v)])
  }
  const clashes = Object.entries(seen).filter(([, list]) => new Set(list.map((x) => x[1])).size > 1)
  for (const [k, list] of clashes) console.log(JSON.stringify(k), list.map(([f, v]) => `${f}=${JSON.stringify(v)}`).join('  '))
  const repeated = Object.values(seen).filter((list) => list.length > 1).length
  console.log(`${dir}: ${Object.keys(seen).length} keys, ${clashes.length} with different values, ${repeated} defined in more than one file`)
}
await s.close()
