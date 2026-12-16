// All landing copy lives here (facts from stage's docs/*.md contracts, README and PRODUCT.md).
// Demos own their in-UI strings; this file owns the page's words.

export type FeatureId = 'backlog' | 'run-order' | 'schedules' | 'plan-session' | 'pwa-push'

export type Feature = {
  id: FeatureId
  title: string
  body: string
  facts: string[]
  link: { text: string; href: string }
  /** Accessible description of the animated demo (the demo itself is inert). */
  demoLabel: string
}

export const hero = {
  title: 'One backlog for every coding agent.',
  body: 'Queue work for any connected harness, link tasks that depend on each other, review final replies, and choose when the next one starts. Projects, journals and schedules stay on your own server.',
  /** Introduces the harness row under the hero copy. */
  harnessLabel: 'Runs tasks on',
  meta: 'desktop or headless · self-hosted',
  primary: { text: 'Get started', href: '/docs' },
  secondary: { text: 'GitHub', href: 'https://github.com/flexdinesh/stage' },
  demoLabel:
    "Animated demo: stage's dashboard lists tasks on Claude Code, Codex, OpenCode and T3 Code. A Claude Code task flips to needs input with a yellow edge; Answer opens its Session tab, the question is answered in Stage, and the task goes back to running.",
}

export const features: Feature[] = [
  {
    id: 'backlog',
    title: 'Write the prompt now. Start it later.',
    body: 'Save a task with its prompt, harness, model, effort and workspace. It waits in the backlog until you start it, or until something you queued starts it for you.',
    facts: ['harness, model, effort, worktree', 'prompt images on Claude Code, Codex and T3 Code', 'save to backlog or start right away'],
    link: { text: 'How tasks work', href: '/docs/concepts/tasks' },
    demoLabel: "Animated demo: in stage's New task drawer, T3 Code is picked from a Connection list of Claude Code, Codex, OpenCode and T3 Code, its model and effort fill in, a title and prompt are typed, and Save to backlog adds the task to the top of the project's backlog.",
  },
  {
    id: 'run-order',
    title: 'Tasks wait for what they need.',
    body: "Put tasks in a tree, across projects if you need to. A task starts when the tasks it needs are completed in Stage, with each one's accepted result and available references appended to its prompt.",
    facts: ['ready after completion in Stage', 'handoff includes reply, branch and session link'],
    link: { text: 'Trees and handoff', href: '/docs/concepts/trees' },
    demoLabel: "Animated demo: #12 is added as a need of task #13 in its Tree panel; the user completes #12, then task #13 starts automatically with #12's final reply, branch and session link.",
  },
  {
    id: 'schedules',
    title: 'Run it once at nine, or every weekday.',
    body: 'Start a backlog task at a set time, or make a schedule that spawns a fresh task on every fire: hourly, daily, weekdays, weekly or a raw cron, each in its own time zone.',
    facts: ['recurring task templates', '5-field cron, IANA time zone', 'skips a fire while the last run is busy'],
    link: { text: 'Scheduled tasks', href: '/docs/concepts/schedules' },
    demoLabel: 'Animated demo: a task is set to repeat on weekdays at 09:00 in its own time zone; when the time comes, the schedule fires and a new task starts running.',
  },
  {
    id: 'plan-session',
    title: 'Plan in one session. Fan out across harnesses.',
    body: 'Let a session plan a complex job and split it into independent pieces. Through stage’s MCP it creates the tasks, puts the ones that depend on each other in a tree, and gives each the harness and model that suit it.',
    facts: ['create_task and create_tree over MCP or CLI', 'run after me waits for completion in Stage', 'task detail shows the batch it created'],
    link: { text: 'Create a task from your agent', href: '/docs/guides/first-task' },
    demoLabel: "Animated demo: an OpenCode session plans a migration and calls stage's MCP to create four tasks, each on its own harness and model (Claude Code, Codex, OpenCode, T3 Code), groups three into a tree, and starts it.",
  },
  {
    id: 'pwa-push',
    title: 'Know when work needs you.',
    body: 'Install stage as an app and get a push when a session needs input, fails or finishes. Tap it to open the task’s Session tab and answer the question or approval right there.',
    facts: ['installable PWA with Web Push', 'needs input, failed, ready, done', 'the app badge counts what is waiting'],
    link: { text: 'Web notifications', href: '/docs/guides/self-hosting#notifications' },
    demoLabel: "Animated demo: a stage push asks for input on a phone's lock screen; tapping it opens the task's Codex session in the installed app, where Run command answers the approval and the task goes back to running.",
  },
]

export const closing = {
  title: 'Connect your harness.',
  body: 'Install the desktop app, or the headless server on a remote machine, then connect the harnesses you use and bind a project workspace.',
  primary: { text: 'Install stage', href: '/docs/install' },
  secondary: { text: 'Read the docs', href: '/docs' },
  // Condensed from /docs/install (desktop, then headless).
  // Entries starting with '# ' render as comments.
  quickstart: [
    '# desktop',
    'curl -fsSL https://raw.githubusercontent.com/flexdinesh/stage/main/scripts/install.sh | sh',
    '# CLI/server only',
    'curl -fsSL https://raw.githubusercontent.com/flexdinesh/stage/main/scripts/install.sh | sh -s -- --headless',
  ],
  quickstartNote: 'then connect your harness in Settings',
}
