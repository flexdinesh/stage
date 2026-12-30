// Captures the landing's example tree from the built site: docs/assets/readme-cover-{light,dark}.png and
// public/og.png. Run it with `mise run website:capture` after changing the scene; never edit the images.
import { createServer } from 'node:http'
import { readFile } from 'node:fs/promises'
import path from 'node:path'
import { fileURLToPath } from 'node:url'
import { chromium } from '@playwright/test'

const site = fileURLToPath(new URL('../', import.meta.url))
const dist = path.join(site, 'dist/public')
const cover = (theme: string) => path.join(site, `../../docs/assets/readme-cover-${theme}.png`)
const types: Record<string, string> = {
  '.html': 'text/html', '.css': 'text/css', '.js': 'text/javascript', '.svg': 'image/svg+xml', '.woff2': 'font/woff2', '.png': 'image/png',
}

const server = createServer(async (req, res) => {
  const { pathname } = new URL(req.url ?? '/', 'http://localhost')
  const file = path.join(dist, pathname.endsWith('/') ? `${pathname}index.html` : pathname)
  try {
    if (!file.startsWith(dist)) throw new Error('outside the site')
    const body = await readFile(file)
    res.writeHead(200, { 'content-type': types[path.extname(file)] ?? 'application/octet-stream' }).end(body)
  } catch {
    res.writeHead(404).end()
  }
})
await new Promise<void>((resolve) => server.listen(0, '127.0.0.1', resolve))
const address = server.address()
if (address === null || typeof address === 'string') throw new Error('no port')

const browser = await chromium.launch()
try {
  for (const theme of ['light', 'dark'] as const) {
    const context = await browser.newContext({ viewport: { width: 1240, height: 900 }, deviceScaleFactor: 2, colorScheme: theme, reducedMotion: 'reduce' })
    const page = await context.newPage()
    await page.goto(`http://127.0.0.1:${address.port}/`)
    await page.evaluate(() => document.fonts.ready)
    await page.locator('.ls').screenshot({ path: cover(theme), omitBackground: true })
    await context.close()
  }

  // The card: the headline over the scene, both cloned from the page so the words live in one place.
  const page = await browser.newPage({ viewport: { width: 1240, height: 651 }, deviceScaleFactor: 1200 / 1240, colorScheme: 'light', reducedMotion: 'reduce' })
  // Settle first: hydration would put the page back.
  await page.goto(`http://127.0.0.1:${address.port}/`, { waitUntil: 'networkidle' })
  await page.evaluate(async () => {
    await document.fonts.ready
    const parts = ['[data-v-logo-text]', '#hero-title', '.ls'].map((s) => document.querySelector(s)?.cloneNode(true))
    const card = document.createElement('div')
    card.className = 'lp'
    card.style.cssText = 'position:fixed;inset:0;margin:0;padding:26px 30px;display:grid;align-content:start;gap:22px;background:var(--st-bg)'
    for (const part of parts) {
      if (part === undefined) throw new Error('landing content missing')
      card.append(part)
    }
    document.body.replaceChildren(card)
  })
  await page.locator('#hero-title').evaluate((h) => h.setAttribute('style', 'font-size:58px'))
  await page.screenshot({ path: path.join(site, 'public/og.png') })
} finally {
  await browser.close()
  server.close()
}
