import { Fragment, type CSSProperties } from 'react'
import { HarnessMark } from '../site/HarnessMark'
import { MachineIcon } from '../site/MachineIcon'
import { harness } from '../site/harnesses'
import { Status } from './Status'
import { find, machines, needs, steps, tasks, type Need } from './tree'
import './turned-lanes.css'

// The lanes turned a quarter: machines across, order down. Lanes are thirds of any width, so an arrow's x is a
// percentage plus a nudge in px. Every need goes to the next step, so each arrow lives in the band between two rows.
const RADIUS = 8
const HEAD = 2

const center = (machine: number) => ((machine + 0.5) * 100) / machines.length

const bands: readonly number[] = [44, 62, 50]

function Arrow({ need, height }: { need: Need; height: number }) {
  const from = find(need.from)
  const to = find(need.to)
  const { out = 0, into = 0, turn = 0.5 } = need.turned ?? {}
  const x1 = center(from.machine)
  const x2 = center(to.machine)
  const mid = Math.round(height * turn)
  const met = from.state === 'completed' || undefined
  const head = (
    <svg className="tl-head" width="10" height="7" style={{ left: `calc(${x2}% + ${into - 5}px)` }}>
      <path d="M1 1l4 5 4-5" />
    </svg>
  )
  if (x1 === x2) {
    return (
      <div className="tl-arrow" data-met={met}>
        <i data-part="down" style={{ left: `calc(${x2}% + ${into}px)`, top: 0, bottom: HEAD }} />
        {head}
      </div>
    )
  }
  const right = x2 > x1
  // Two boxes that meet beside the target: the first draws down and across, the second turns down into the card.
  const across: CSSProperties = {
    left: right ? `calc(${x1}% + ${out}px)` : `calc(${x2}% + ${into + RADIUS}px)`,
    width: `calc(${Math.abs(x2 - x1)}% + ${(right ? into - out : out - into) - RADIUS}px)`,
    top: 0,
    height: mid,
  }
  const turnDown: CSSProperties = {
    left: `calc(${x2}% + ${right ? into - RADIUS : into}px)`,
    top: mid,
    bottom: HEAD,
  }
  return (
    <div className="tl-arrow" data-met={met} data-toward={right ? 'right' : 'left'}>
      <i data-part="across" style={across} />
      <i data-part="turn" style={turnDown} />
      {head}
    </div>
  )
}

/** A title that wraps between words only, so "sign-in" stays whole in a narrow card. */
function Title({ text }: { text: string }) {
  return text.split(' ').map((word, i) => (
    <Fragment key={i}>
      {i > 0 ? ' ' : null}
      <span>{word}</span>
    </Fragment>
  ))
}

/** The tree on a phone or tablet: a column per machine, a row per step. */
export function TurnedLanes() {
  return (
    <div className="tl">
      <div className="tl-machines">
        {machines.map((m, i) => (
          <div key={m.name} className="tl-machine" style={{ gridColumn: i + 1 }}>
            <b>
              <MachineIcon look={m.look} />
              {m.name}
            </b>
            <span>{m.role}</span>
            <span className="tl-note">{m.note}</span>
          </div>
        ))}
        <div className="tl-machine tl-machine--only" aria-hidden="true">
          <b>
            <MachineIcon look="mac" />
            MacBook
          </b>
          <span>This computer</span>
          <span className="tl-note">runs everything</span>
        </div>
      </div>
      <div className="tl-lanes">
        {machines.slice(1).map((m, i) => (
          <div key={m.name} className="tl-rule" style={{ left: `${((i + 1) * 100) / machines.length}%` }} />
        ))}
        <ol className="tl-steps">
          {steps.map((step) => {
            const height = bands[step]
            return (
              <li key={step}>
                <div className="tl-row">
                  {tasks
                    .filter((t) => t.step === step)
                    .map((t) => (
                      <div key={t.id} className="ls-node" data-state={t.state} style={{ gridColumn: t.machine + 1 }}>
                        <b>
                          <Title text={t.title} />
                        </b>
                        <div>
                          <HarnessMark slug={t.harness} size={14} />
                          <span className="tl-harness">{harness(t.harness).name}</span>
                          <span className="tl-on"> on {machines[t.machine]?.name}</span>
                          <Status state={t.state} />
                        </div>
                      </div>
                    ))}
                </div>
                {height === undefined ? null : (
                  <div className="tl-band" style={{ height }}>
                    <div aria-hidden="true">
                      {needs
                        .filter((need) => find(need.from).step === step)
                        .map((need) => (
                          <Arrow key={`${need.from}-${need.to}`} need={need} height={height} />
                        ))}
                    </div>
                    {step === find(62).step ? (
                      <div className="ls-handoff" style={{ left: `${center(find(62).machine)}%` }}>
                        handoff: PR #218<span className="tl-branch">, passkeys-api</span>
                      </div>
                    ) : null}
                  </div>
                )}
              </li>
            )
          })}
        </ol>
      </div>
    </div>
  )
}
