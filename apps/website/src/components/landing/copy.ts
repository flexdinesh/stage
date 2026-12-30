// All landing copy lives here. Every claim traces to a contract in docs/*.md (docs/architecture.md "Documentation
// ownership"). The scene's example tree is src/components/scene/tree.ts.

type Link = { text: string; href: string }

export const hero = {
  title: 'One task manager for all your agents and machines.',
  body: 'Plan work for your coding agents, link the tasks that depend on each other, and let stage run them in order, on this computer or spread across several.',
  install: 'curl -fsSL https://raw.githubusercontent.com/flexdinesh/stage/main/scripts/install.sh | sh',
  installNote: 'Desktop app for macOS and Linux.',
  otherInstalls: { text: 'Other ways to install', href: '/docs/guides/self-hosting' },
}

export type Way = { id: 'run-one' | 'run-many'; title: string; note: string; body: string; link: Link }

export const ways: readonly Way[] = [
  {
    id: 'run-one',
    title: 'On your computer',
    note: 'start here',
    body: 'Install the desktop app. It runs its own server and uses the harnesses you already have. No workers, web address or stage account.',
    link: { text: 'Quick start', href: '/docs/quick-start' },
  },
  {
    id: 'run-many',
    title: 'Across machines',
    note: 'optional',
    body: 'The same tree, on more machines. Give your server a web address, then install a worker on each extra machine.',
    link: { text: 'Multiple machines', href: '/docs/guides/machines' },
  },
]

export type Point = { title: string; body: string; link: Link }

export const points: readonly Point[] = [
  {
    title: 'Your harnesses, one task list',
    body: 'Pick the harness, model and machine for each task. Your harness keeps the session, and stage keeps the task and its result.',
    link: { text: 'Connect a harness', href: '/docs/guides/harnesses' },
  },
  {
    title: 'Save it now, start it later',
    body: "An idea becomes a task in the backlog. Rework the prompt until it's right, then start it.",
    link: { text: 'Backlog', href: '/docs/guides/backlog' },
  },
  {
    title: 'Tasks that run in the right order',
    body: 'Link tasks into a tree. Independent ones run side by side, and each result goes to the tasks that need it.',
    link: { text: 'Task trees', href: '/docs/guides/trees' },
  },
  {
    title: 'More machines when you want them',
    body: 'Install a worker on another machine. It connects out to your server, so it needs no open port. See how loaded each one is, or set a task to Auto and stage picks a free one.',
    link: { text: 'Multiple machines', href: '/docs/guides/machines' },
  },
  {
    title: 'Your agent can run it',
    body: 'Agents plan, create and coordinate work over the CLI or MCP. stage launches it, or your agent claims it and reports back.',
    link: { text: 'Work with your agent', href: '/docs/guides/agents' },
  },
]

export type Extra = { title: string; body: string; href: string }

export const extras: readonly Extra[] = [
  { title: 'Know when work needs you', body: 'A push on your phone, and an answer from there where the harness allows it.', href: '/docs/guides/phone' },
  { title: 'Results that stay', body: 'The accepted result, pull requests, branch and journal, even with the harness offline.', href: '/docs/concepts/tasks' },
  { title: 'Schedules', body: 'A fresh task every weekday, or on any cron.', href: '/docs/guides/schedules' },
  { title: 'Self-hosted', body: 'Your data on your machine. Share a server with a team if you like.', href: '/docs/guides/self-hosting' },
]
