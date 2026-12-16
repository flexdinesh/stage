import { defineConfig } from 'vocs/config'

const baseUrl = 'https://stage.hoplabs.dev'

export default defineConfig({
  title: 'stage',
  titleTemplate: '%s | stage',
  description:
    'Self-hosted task manager for coding agents. Queue tasks for Claude Code, Codex, OpenCode or T3 Code, run them as trees, schedule them, and answer sessions that need input from your phone.',
  baseUrl,
  renderStrategy: 'full-static',
  colorScheme: 'light dark',
  accentColor: 'light-dark(#0b0d14, #eef0f5)',
  iconUrl: '/favicon.svg',
  ogImageUrl: `${baseUrl}/og.png`,
  checkDeadlinks: true,
  // No <base href={baseUrl}>: assets must load from the serving origin
  // (Cloudflare preview URLs, local `wrangler dev`).
  head: { base: false },
  mcp: { enabled: false },
  codeHighlight: {
    themes: { light: 'github-light', dark: 'github-dark-dimmed' },
  },
  socials: [{ icon: 'github', link: 'https://github.com/flexdinesh/stage' }],
  editLink: {
    link: 'https://github.com/flexdinesh/stage/edit/main/apps/website/src/pages/:path',
    text: 'Edit this page on GitHub',
  },
  topNav: [
    { text: 'Docs', link: '/docs', match: '/docs' },
    { text: 'GitHub', link: 'https://github.com/flexdinesh/stage' },
  ],
  sidebar: {
    '/docs': [
      { text: 'Overview', link: '/docs' },
      { text: 'Install', link: '/docs/install' },
      {
        text: 'Concepts',
        collapsed: false,
        items: [
          { text: 'Machines and connections', link: '/docs/concepts/connections' },
          { text: 'Projects', link: '/docs/concepts/projects' },
          { text: 'Tasks', link: '/docs/concepts/tasks' },
          { text: 'Trees', link: '/docs/concepts/trees' },
          { text: 'Schedules', link: '/docs/concepts/schedules' },
        ],
      },
      {
        text: 'Guides',
        collapsed: false,
        items: [
          { text: 'Your first task', link: '/docs/guides/first-task' },
          { text: 'Your first tree', link: '/docs/guides/first-tree' },
          { text: 'Your first backlog', link: '/docs/guides/first-backlog' },
          { text: 'Your first schedule', link: '/docs/guides/first-schedule' },
          { text: 'Self-hosting', link: '/docs/guides/self-hosting' },
        ],
      },
      {
        text: 'Reference',
        collapsed: false,
        items: [
          { text: 'Configuration', link: '/docs/reference/configuration' },
          { text: 'CLI', link: '/docs/reference/cli' },
          { text: 'MCP', link: '/docs/reference/mcp' },
        ],
      },
    ],
  },
})
