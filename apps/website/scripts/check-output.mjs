// Checks what `vocs build` wrote to dist/public the way browsers, crawlers and
// Cloudflare use it: head tags, links and anchors, Markdown twins, redirects,
// cache rules. Site-specific checks live elsewhere.
import { existsSync } from 'node:fs'
import { readdir, readFile } from 'node:fs/promises'

const out = new URL('../dist/public/', import.meta.url)
const read = (path) => readFile(new URL(`.${path}`, out), 'utf8')
const isFile = (path) => /\.[a-z0-9]+$/i.test(path) && existsSync(new URL(`.${path}`, out))
const failures = []
const fail = (where, message) => failures.push(`${where}: ${message}`)

const files = (await readdir(out, { recursive: true, withFileTypes: true }))
  .filter((entry) => entry.isFile())
  .map((entry) => `/${`${entry.parentPath}/${entry.name}`.slice(out.pathname.length).replace(/^\/+/, '')}`)

// Pages by URL. Waku also writes /_root.d/ and /404.d/, which nothing links to.
const pages = new Map()
for (const file of files) {
  if (!file.endsWith('/index.html') || /^\/[^/]+\.d\//.test(file)) continue
  pages.set(file.slice(0, -'/index.html'.length) || '/', await read(file))
}

const redirects = []
for (const line of (await read('/_redirects')).split('\n')) {
  if (!line.trim() || line.startsWith('#')) continue
  const [from, to, status] = line.trim().split(/\s+/)
  redirects.push({ from, to, status: Number(status), match: pattern(from) })
}

/** A `_redirects` or `_headers` path pattern as a RegExp; `*` is the splat. */
function pattern(path) {
  return new RegExp(`^${path.split('*').map((part) => part.replace(/[.+?^${}()|[\]\\]/g, '\\$&')).join('(.*)')}$`)
}

/** The path Cloudflare serves for `path`: a 200 rule is a rewrite, not a redirect. */
function served(path) {
  const rule = redirects.find((redirect) => redirect.match.test(path))
  if (rule?.status !== 200) return path
  return rule.to.replace(':splat', rule.match.exec(path)?.[1] ?? '')
}

const origin = /<loc>(https:\/\/[^/<]+)/.exec(await read('/sitemap.xml'))?.[1]
if (!origin) fail('/sitemap.xml', 'no absolute URLs (is baseUrl set?)')

function checkLink(where, href) {
  const url = new URL(href, `${origin}${where}`)
  if (url.origin !== origin) return
  const path = decodeURI(url.pathname)
  const page = pages.get(path)
  if (!page) {
    if (path !== '/' && path.endsWith('/')) fail(where, `link redirects, drop the trailing slash: ${href}`)
    else if (!isFile(served(path)) && !redirects.some((rule) => rule.match.test(path))) fail(where, `broken link to ${href}`)
  } else if (url.hash && !page.includes(`id="${decodeURIComponent(url.hash.slice(1))}"`)) {
    fail(where, `no such heading: ${href}`)
  }
}

for (const [path, html] of pages) {
  const head = html.slice(0, html.indexOf('</head>'))
  const attribute = (tag, name) => new RegExp(`<${tag}[^>]* ${name}="([^"]*)"`).exec(head)?.[1]
  // <base> would load a preview's or localhost's assets from production.
  if (head.includes('<base ')) fail(path, '<base> tag; keep head.base off')
  const canonical = attribute('link rel="canonical"', 'href')
  if (canonical !== `${origin}${path}`) fail(path, `canonical is ${canonical}`)
  if (!attribute('meta name="description"', 'content')) fail(path, 'no description')
  const image = attribute('meta property="og:image"', 'content')
  if (!image?.startsWith(`${origin}/`) || !isFile(new URL(image).pathname)) fail(path, `og:image is ${image}`)
  if (!/<link rel="preload"[^>]*as="font"/.test(head)) fail(path, 'no font preload')
  for (const [, href] of html.matchAll(/<(?:a|link)\b[^>]*? href="([^"]*)"/g)) checkLink(path, href.replaceAll('&amp;', '&'))
  for (const [, src] of html.matchAll(/<(?:img|script|source|video)\b[^>]*? src="([^"]*)"/g)) checkLink(path, src)
}

const descriptions = Map.groupBy(pages, ([, html]) => /<meta name="description" content="([^"]*)"/.exec(html)?.[1])
for (const [text, same] of descriptions) {
  if (text && same.length > 1) fail(same.map(([path]) => path).join(', '), 'same description')
}

for (const [, href] of (await read('/llms.txt')).matchAll(/\]\(([^)]+)\)/g)) checkLink('/llms.txt', href)
for (const [, loc] of (await read('/sitemap.xml')).matchAll(/<loc>([^<]+)<\/loc>/g)) {
  if (!pages.has(new URL(loc).pathname)) fail('/sitemap.xml', `not a page: ${loc}`)
}

for (const { from, to, status } of redirects) {
  if (status === 200 || !to.startsWith('/')) continue
  if (pages.has(from)) fail('/_redirects', `${from} hides a page`)
  if (!pages.has(new URL(to, origin).pathname)) fail('/_redirects', `${from} does not lead straight to a page: ${to}`)
  else checkLink('/_redirects', to)
}

// Vite's hashed files may be cached for good. Files that keep their name may not.
const immutable = []
let path = ''
for (const line of (await read('/_headers')).split('\n')) {
  if (line.startsWith('/')) path = line.trim()
  else if (/cache-control:.*immutable/i.test(line)) immutable.push(pattern(path))
}
for (const file of files) {
  const hashed = /^\/assets\/[^/]+-[\w-]{8,}\.[a-z0-9]+$/i.test(file)
  const cached = immutable.some((rule) => rule.test(file))
  if (hashed !== cached) fail('/_headers', `${file} is ${hashed ? 'hashed but not' : 'not hashed but'} immutable`)
}

if (failures.length > 0) {
  console.error(failures.join('\n'))
  process.exit(1)
}
console.log(`output ok: ${pages.size} pages, ${redirects.length} redirects, ${files.length} files`)
