// The harnesses Stage runs tasks on, in the order the site always lists them (alphabetical, so no harness leads).
// Marks are the files in public/harnesses/, copied from packages/app/src/harnesses/*/Mark.tsx (the site cannot import
// @stage/*); keep them in step when an app mark changes.

export type HarnessSlug = 'claude-code' | 'codex' | 'opencode' | 't3-code'

export type Harness = {
  slug: HarnessSlug
  name: string
  /** The harness's setup section on this site. */
  href: string
}

export const harnesses: readonly Harness[] = [
  { slug: 'claude-code', name: 'Claude Code', href: '/docs/concepts/connections#claude-code' },
  { slug: 'codex', name: 'Codex', href: '/docs/concepts/connections#codex' },
  { slug: 'opencode', name: 'OpenCode', href: '/docs/concepts/connections#opencode' },
  { slug: 't3-code', name: 'T3 Code', href: '/docs/concepts/connections#t3-code' },
]

export function harness(slug: HarnessSlug): Harness {
  const found = harnesses.find((h) => h.slug === slug)
  if (found === undefined) throw new Error(`unknown harness ${slug}`)
  return found
}
