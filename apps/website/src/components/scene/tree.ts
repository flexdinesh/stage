// The one illustrative tree the site draws: landing scene, README cover and og.png. Eight tasks, four harnesses, three
// machines. Auto and handoff behave as the product does; the project, tasks and machine names are examples.
import type { HarnessSlug } from '../site/harnesses'
import type { MachineLook } from '../site/MachineIcon'

export type State = 'completed' | 'running' | 'waits'

export type SceneTask = {
  id: number
  title: string
  harness: HarnessSlug
  /** Column: how many tasks deep it is in the tree. */
  step: number
  /** Row: index into `machines`. */
  machine: number
  state: State
}

export type Machine = { name: string; look: MachineLook; role: string; note: string }

export const machines: readonly Machine[] = [
  { name: 'MacBook', look: 'mac', role: 'This computer', note: 'runs the server' },
  { name: 'studio', look: 'arch', role: 'Worker', note: '1 of 4 runs' },
  { name: 'mac mini', look: 'mini', role: 'Worker', note: '1 of 2 runs' },
]

export const tasks: readonly SceneTask[] = [
  { id: 61, title: 'Plan the passkey flow', harness: 'claude-code', step: 0, machine: 0, state: 'completed' },
  { id: 62, title: 'Add WebAuthn endpoints', harness: 'codex', step: 1, machine: 1, state: 'completed' },
  { id: 63, title: 'Build the sign-in page', harness: 'opencode', step: 1, machine: 0, state: 'running' },
  { id: 64, title: 'Add the iOS flow', harness: 't3-code', step: 1, machine: 2, state: 'running' },
  { id: 65, title: 'Rate limit sign-in', harness: 't3-code', step: 2, machine: 1, state: 'running' },
  { id: 66, title: 'Test every sign-in path', harness: 'codex', step: 2, machine: 2, state: 'waits' },
  { id: 67, title: 'Update the docs', harness: 'opencode', step: 3, machine: 0, state: 'waits' },
  { id: 68, title: 'Write release notes', harness: 'claude-code', step: 3, machine: 1, state: 'waits' },
]

/**
 * `y` and `bend` nudge an arrow's end and its turn, so arrows that share a gap never overlap. `turned` does the same for
 * the turned lanes: where the arrow leaves and lands in px from the card's middle, and how far down the gap it turns.
 */
export type Need = { from: number; to: number; y?: number; bend?: number; turned?: { out?: number; into?: number; turn?: number } }

export const needs: readonly Need[] = [
  { from: 61, to: 62 },
  { from: 61, to: 63 },
  { from: 61, to: 64 },
  { from: 62, to: 65 },
  { from: 63, to: 66, y: -10, bend: -7, turned: { into: -9, turn: 0.68 } },
  { from: 64, to: 66, y: 8, turned: { into: 9 } },
  { from: 66, to: 67, y: -9, bend: 7, turned: { out: -7, turn: 0.36 } },
  { from: 65, to: 68, y: -9, turned: { into: -9 } },
  { from: 66, to: 68, y: 7, bend: -3, turned: { out: 7, into: 9, turn: 0.6 } },
]

export const steps = [0, 1, 2, 3] as const

export function find(id: number): SceneTask {
  const task = tasks.find((t) => t.id === id)
  if (task === undefined) throw new Error(`unknown scene task ${id}`)
  return task
}
