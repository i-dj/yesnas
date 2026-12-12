import { t } from './i18n'

/** Lay out in an invisible page and then print, with only the file content, no YesNAS interface */
async function sheet(fill: (d: Document) => void, src?: string) {
  document.getElementById('print-frame')?.remove()
  const f = document.createElement('iframe')
  f.id = 'print-frame'
  f.style.cssText = 'position:fixed;right:0;bottom:0;width:1px;height:1px;border:0;opacity:0;pointer-events:none'
  const ready = src ? new Promise((ok) => f.addEventListener('load', ok, { once: true })) : null
  if (src) f.src = src
  document.body.append(f)
  await ready
  const w = f.contentWindow!
  if (!src) {
    fill(w.document)
    const wait = [...w.document.querySelectorAll<HTMLImageElement | HTMLLinkElement>('img, link')]
    await Promise.all(wait.map((x) => ('complete' in x && x.complete) || new Promise((ok) => (x.addEventListener('load', ok), x.addEventListener('error', ok), setTimeout(ok, 8000)))))
  }
  w.focus()
  w.print()
}

const css = (d: Document, text: string) => {
  const s = d.createElement('style')
  s.textContent = text
  d.head.append(s)
}

export const printText = (title: string, text: string) =>
  sheet((d) => {
    d.title = title
    css(d, 'body{margin:0;background:#fff;color:#000}pre{margin:0;font:10pt/1.5 ui-monospace,Menlo,Consolas,monospace;white-space:pre-wrap;overflow-wrap:anywhere}')
    const pre = d.createElement('pre')
    pre.textContent = text
    d.body.append(pre)
  })

export const printImage = (title: string, src: string) =>
  sheet((d) => {
    d.title = title
    css(d, '@page{margin:10mm}html,body{margin:0;height:100%;background:#fff}img{display:block;margin:auto;max-width:100%;max-height:99vh;object-fit:contain}')
    const img = d.createElement('img')
    img.src = src
    d.body.append(img)
  })

/** Print as it looks on screen */
export const printNode = (title: string, node: Element) =>
  sheet((d) => {
    d.title = title
    for (const s of document.querySelectorAll('style, link[rel=stylesheet]')) d.head.append(d.importNode(s, true))
    css(
      d,
      'html,body{height:auto!important;overflow:visible!important;background:#fff!important}.paper{height:auto!important;overflow:visible!important;padding:0!important;background:#fff!important}',
    )
    d.body.append(d.importNode(node, true))
  })

export async function printPdf(src: string) {
  const r = await fetch(src)
  if (!r.ok) throw new Error(t`Couldn't open the file`)
  const url = URL.createObjectURL(new Blob([await r.blob()], { type: 'application/pdf' }))
  await sheet(() => {}, url)
  setTimeout(() => URL.revokeObjectURL(url), 600_000)
}
