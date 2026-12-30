// The Concepts diagrams: one picture per concept, in the landing scene's language. The names are examples; the parts
// and arrows trace to docs/architecture.md, docs/runtime.md, docs/execution.md and docs/api/completion.md.
import { HarnessMark } from '../site/HarnessMark'
import { MachineIcon, type MachineLook } from '../site/MachineIcon'
import { harness, harnesses, type HarnessSlug } from '../site/harnesses'
import { Arrow, Diagram, HarnessChip, MachineBox, Part, State, TaskCard } from './parts'

export function OneComputer() {
  return (
    <Diagram caption="The desktop app starts the server in the background, and the server starts sessions in your harnesses.">
      <MachineBox look="mac" name="MacBook" role="this computer">
        <div className="dg-flow">
          <Part title="Desktop app">what you see</Part>
          <Arrow direction="both" />
          <Part title="Server" tone="ink">
            projects, tasks, trees, results
          </Part>
          <Arrow label="starts sessions" />
          <div className="dg-stack">
            {harnesses.map((h) => (
              <HarnessChip key={h.slug} slug={h.slug} />
            ))}
          </div>
        </div>
      </MachineBox>
    </Diagram>
  )
}

export function ManyMachines() {
  return (
    <Diagram caption="The same server, plus a worker on each extra machine. Workers connect out to the server's web address.">
      <div className="dg-split">
        <MachineBox look="mac" name="MacBook" role="main machine">
          <Part title="Server" tone="ink">
            projects, tasks, trees, results
          </Part>
          <div className="dg-chips">
            <HarnessChip slug="claude-code" />
            <HarnessChip slug="opencode" />
          </div>
        </MachineBox>
        <Arrow label="connects out" direction="left" />
        <div className="dg-stack">
          <MachineBox look="arch" name="studio" role="worker">
            <div className="dg-chips">
              <HarnessChip slug="codex" />
              <HarnessChip slug="t3-code" />
            </div>
          </MachineBox>
          <MachineBox look="mini" name="mac mini" role="worker">
            <div className="dg-chips">
              <HarnessChip slug="claude-code" />
              <HarnessChip slug="codex" />
            </div>
          </MachineBox>
        </div>
      </div>
    </Diagram>
  )
}

const grid: { look: MachineLook; name: string; has: readonly HarnessSlug[] }[] = [
  { look: 'mac', name: 'MacBook', has: ['claude-code', 'opencode'] },
  { look: 'arch', name: 'studio', has: ['codex', 't3-code'] },
  { look: 'mini', name: 'mac mini', has: ['claude-code', 'codex'] },
]

export function ConnectionGrid() {
  return (
    <Diagram caption="Three machines, four harnesses, six connections. A task runs on one of them.">
      <table className="dg-grid">
        <thead>
          <tr>
            <td />
            {harnesses.map((h) => (
              <th key={h.slug} scope="col">
                <HarnessMark slug={h.slug} size={16} />
                <span>{h.name}</span>
              </th>
            ))}
          </tr>
        </thead>
        <tbody>
          {grid.map((m) => (
            <tr key={m.name}>
              <th scope="row">
                <MachineIcon look={m.look} />
                <span>{m.name}</span>
              </th>
              {harnesses.map((h) => (
                <td key={h.slug} data-on={m.has.includes(h.slug) || undefined} aria-label={`${harness(h.slug).name} on ${m.name}: ${m.has.includes(h.slug) ? 'connected' : 'not connected'}`} />
              ))}
            </tr>
          ))}
        </tbody>
      </table>
    </Diagram>
  )
}

const workspaces: { look: MachineLook; machine: string; slug: HarnessSlug; path: string }[] = [
  { look: 'mac', machine: 'MacBook', slug: 'claude-code', path: '~/code/website' },
  { look: 'arch', machine: 'studio', slug: 'codex', path: '~/src/website' },
]

export function ProjectMap() {
  return (
    <Diagram caption="One project holds the work. Each task picks one of its workspaces, and its session runs there.">
      <div className="dg-project">
        <div className="dg-project__head">
          <b>Website</b>
          <span>project</span>
        </div>
        <div className="dg-flow dg-flow--even">
          <div className="dg-stack">
            <TaskCard title="Fix the broken links" slug="claude-code" state="completed" />
            <TaskCard title="Speed up the build" slug="codex" state="running" />
          </div>
          <Arrow label="runs in" />
          <div className="dg-stack">
            {workspaces.map((w) => (
              <div key={w.path} className="dg-workspace">
                <code>{w.path}</code>
                <div>
                  <MachineIcon look={w.look} size={13} />
                  {w.machine}
                  <HarnessMark slug={w.slug} size={13} />
                  {harness(w.slug).name}
                </div>
              </div>
            ))}
          </div>
        </div>
      </div>
    </Diagram>
  )
}

export function TaskStates() {
  return (
    <Diagram caption="The usual path comes first. Only a completed task hands its result to the tasks that need it.">
      <ol className="dg-path">
        <li>
          <State state="backlog" />
          <span>saved, not started</span>
        </li>
        <li>
          <Arrow />
          <State state="running" />
          <span>a session is working</span>
        </li>
        <li>
          <Arrow />
          <State state="completed" />
          <span>the result is accepted</span>
        </li>
      </ol>
      <ul className="dg-asides">
        <li>
          <State state="to review" />
          <span>the run ended without a report, or you asked to approve it first</span>
        </li>
        <li>
          <State state="needs input" />
          <span>pauses a running task until someone answers</span>
        </li>
        <li>
          <State state="failed" />
          <span>the attempt ended early, so look before you start another</span>
        </li>
        <li>
          <State state="closed" />
          <span>stopped without a result, so dependents stay blocked</span>
        </li>
      </ul>
    </Diagram>
  )
}

export function TreeHandoff() {
  return (
    <Diagram caption="The first task is completed, so both tasks that need it start. The last one needs both, so it waits.">
      <div className="dg-tree">
        <TaskCard title="Pick the API shape" slug="claude-code" state="completed" />
        <Arrow label="handoff" />
        <div className="dg-stack">
          <TaskCard title="Build the endpoint" slug="codex" state="running" />
          <TaskCard title="Build the page" slug="opencode" state="running" />
        </div>
        <Arrow waits />
        <TaskCard title="Test them together" slug="t3-code" state="waits" />
      </div>
    </Diagram>
  )
}
