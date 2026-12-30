import { defineConfig } from 'vocs/config'

const baseUrl = 'https://stage.hoplabs.dev'

export default defineConfig({
  title: 'stage',
  titleTemplate: '%s | stage',
  description:
    'Self-hosted task manager for coding agents. Plan tasks for Claude Code, Codex, OpenCode and T3 Code, link the ones that depend on each other, and run them on one computer or several.',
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
      { text: 'Introduction', link: '/docs' },
      { text: 'Quick start', link: '/docs/quick-start' },
      {
        text: 'Concepts',
        collapsed: false,
        items: [
          { text: 'How Stage fits together', link: '/docs/concepts/architecture' },
          { text: 'Machines and connections', link: '/docs/concepts/machines' },
          { text: 'Projects and workspaces', link: '/docs/concepts/projects' },
          { text: 'Tasks', link: '/docs/concepts/tasks' },
          { text: 'Trees', link: '/docs/concepts/trees' },
        ],
      },
      {
        text: 'Guides',
        collapsed: false,
        items: [
          { text: 'Connect harnesses', link: '/docs/guides/harnesses' },
          { text: 'Backlog', link: '/docs/guides/backlog' },
          { text: 'Task trees', link: '/docs/guides/trees' },
          { text: 'Work with your agent', link: '/docs/guides/agents' },
          { text: 'Multiple machines', link: '/docs/guides/machines' },
          { text: 'Notifications and phone', link: '/docs/guides/phone' },
          { text: 'Schedules', link: '/docs/guides/schedules' },
          { text: 'Self-hosting', link: '/docs/guides/self-hosting' },
        ],
      },
      {
        text: 'Reference',
        collapsed: false,
        items: [
          { text: 'CLI', link: '/docs/reference/cli' },
          { text: 'MCP', link: '/docs/reference/mcp' },
          { text: 'Configuration', link: '/docs/reference/configuration' },
        ],
      },
    ],
  },
})
