// Verify the public docs as readers see them, including links from the landing page.
import { readFile } from 'node:fs/promises'

const out = new URL('../dist/public/', import.meta.url)
const routes = [
  '/docs',
  '/docs/quick-start',
  ...['architecture', 'machines', 'projects', 'tasks', 'trees'].map((p) => `/docs/concepts/${p}`),
  ...['harnesses', 'backlog', 'trees', 'agents', 'machines', 'phone', 'schedules', 'self-hosting'].map((p) => `/docs/guides/${p}`),
  ...['cli', 'mcp', 'configuration'].map((p) => `/docs/reference/${p}`),
]

const failures = []
const pages = new Map()
for (const route of ['', ...routes]) {
  const html = await readFile(new URL(`.${route}/index.html`, out), 'utf8')
  pages.set(route, html)
  if (html.includes('data-v-ask-ai-container')) failures.push(`${route}: Ask AI rendered`)
  if (!route) continue
  if ((html.match(/data-collapsable="true"/g) ?? []).length !== 3)
    failures.push(`${route}: expected three collapsible sidebar sections`)
  let position = 0
  for (const link of routes) {
    position = html.indexOf(`href="${link}"`, position)
    if (position === -1) {
      failures.push(`${route}: missing or out-of-order sidebar link ${link}`)
      break
    }
  }
}

function checkLink(source, href) {
  const [path, id] = href.split('#')
  const html = pages.get(path.replace(/\/$/, ''))
  if (!html || (id && !html.includes(`id="${id}"`))) failures.push(`${source}: broken link to ${href}`)
}

for (const [route, html] of pages) {
  for (const [, href] of html.matchAll(/href="(\/docs[^"]*)"/g)) checkLink(route, href)
}

// Old bookmarks should lead straight to the new content, without redirect chains.
const redirects = await readFile(new URL('_redirects', out), 'utf8')
const moved = new Set()
for (const line of redirects.split('\n').filter((line) => line.endsWith(' 301'))) {
  const [source, target, status] = line.split(/\s+/)
  if (status !== '301' || pages.has(source) || moved.has(source)) failures.push(`Invalid redirect: ${line}`)
  moved.add(source)
  checkLink(source, target)
}
for (const path of [
  'install', 'concepts', 'concepts/connections', 'concepts/schedules', 'concepts/journals', 'concepts/sessions',
  'usage/desktop', 'usage/server', 'usage/workers',
  'harnesses', 'harnesses/claude-code', 'harnesses/codex', 'harnesses/opencode', 'harnesses/t3-code',
  'guides/claude-code', 'guides/first-task', 'guides/first-tree', 'guides/first-backlog', 'guides/first-schedule',
  'guides/teams', 'guides/upgrading-to-teams',
  'reference/install', 'reference/connections', 'reference/security', 'reference/app',
]) {
  for (const source of [`/docs/${path}`, `/docs/${path}/`]) {
    if (!moved.has(source)) failures.push(`Missing redirect for ${source}`)
  }
}

if (failures.length > 0) {
  console.error(failures.join('\n'))
  process.exit(1)
}
console.log(`build ok: ${pages.size} static routes, no Ask AI, sidebar, docs links, ${moved.size} redirects`)
