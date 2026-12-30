import { HarnessMark } from '../site/HarnessMark'
import { MachineIcon } from '../site/MachineIcon'
import { harness } from '../site/harnesses'
import { Status } from './Status'
import { TurnedLanes } from './TurnedLanes'
import { find, machines, needs, tasks, type Need, type SceneTask } from './tree'
import './lane-scene.css'

// Lane geometry in px. lane-scene.css sizes the boxes from the same numbers through custom properties.
const LABEL = 168
const NODE_W = 212
const NODE_H = 74
const PITCH = 256
const LANE = 118
const PAD = 16

const x = (task: SceneTask) => LABEL + PAD + task.step * PITCH
const y = (task: SceneTask) => task.machine * LANE + (LANE - NODE_H) / 2

function arrow(need: Need): { line: string; head: string; met: boolean } {
  const from = find(need.from)
  const to = find(need.to)
  const x1 = x(from) + NODE_W
  const y1 = y(from) + NODE_H / 2
  const x2 = x(to) - 2
  const y2 = y(to) + NODE_H / 2 + (need.y ?? 0)
  const head = `M${x2 - 5} ${y2 - 4}l5 4-5 4`
  const met = from.state === 'completed'
  if (y1 === y2) return { line: `M${x1} ${y1}H${x2}`, head, met }
  const mid = (x1 + x2) / 2 + (need.bend ?? 0)
  const down = y2 > y1 ? 1 : -1
  const r = Math.min(8, Math.abs(y2 - y1) / 2)
  return { line: `M${x1} ${y1}H${mid - r}Q${mid} ${y1} ${mid} ${y1 + down * r}V${y2 - down * r}Q${mid} ${y2} ${mid + r} ${y2}H${x2}`, head, met }
}

const arrows = needs.map((need) => ({ key: `${need.from}-${need.to}`, ...arrow(need) }))
const count = (state: SceneTask['state']) => tasks.filter((t) => t.state === state).length

/** The tree over machine lanes, or over turned lanes where they don't fit; the CSS shows one. */
export function LaneScene() {
  return (
    <div className="ls">
      <div className="ls-bar">
        <b>Ship passkeys</b>
        <span>
          {tasks.length} tasks · {count('completed')} completed · {count('running')} running
        </span>
        <span className="ls-projects">api · web · ios</span>
      </div>

      <div className="ls-lanes" style={{ height: LANE * machines.length }}>
        {machines.map((m, i) => (
          <div key={m.name} className="ls-machine" style={{ top: i * LANE, width: LABEL, height: LANE }}>
            <b>
              <MachineIcon look={m.look} />
              {m.name}
            </b>
            <span>{m.role}</span>
            <span>{m.note}</span>
          </div>
        ))}
        <div className="ls-machine ls-machine--only" style={{ top: 0, width: LABEL, height: LANE * machines.length }} aria-hidden="true">
          <b>
            <MachineIcon look="mac" />
            MacBook
          </b>
          <span>This computer</span>
          <span>runs everything</span>
        </div>
        {machines.slice(1).map((m, i) => (
          <div key={m.name} className="ls-rule" style={{ top: (i + 1) * LANE }} />
        ))}
        <svg className="ls-arrows" aria-hidden="true">
          {arrows.map((a) => (
            <g key={a.key} data-met={a.met || undefined}>
              <path d={a.line} />
              <path className="ls-head" d={a.head} />
            </g>
          ))}
        </svg>
        {tasks.map((t) => (
          <div key={t.id} className="ls-node" data-state={t.state} style={{ left: x(t), top: y(t), width: NODE_W, height: NODE_H }}>
            <b>{t.title}</b>
            <div>
              <HarnessMark slug={t.harness} size={14} />
              {harness(t.harness).name}
              <Status state={t.state} />
            </div>
          </div>
        ))}
        <div className="ls-handoff" style={{ left: x(find(65)) - 12, top: y(find(65)) + NODE_H + 5 }}>
          handoff: PR #218, passkeys-api
        </div>
      </div>

      <TurnedLanes />
    </div>
  )
}
