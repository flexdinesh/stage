'use client'
import { StageMark } from '../../site/StageMark'
import { Bar, Button, Collapse, Roll, Stage, Window, type Act } from '../../../vendor/stageshow'
import { HarnessMark, IconPlus, type Harness } from './icons'
import './readme-cover.css'

// The README cover (README only, not on the landing): one plan fanned out to
// all four harnesses. An agent in a terminal (no harness named) reads its
// plan and runs the stage CLI: one `stage task add` per task, each on its own
// connection, and each task lands in stage's Tasks panel with its harness's
// mark and model (Claude Code, Codex, OpenCode, T3 Code, in that order). Then
// `stage tree new` groups them; the tree's row arrives with all four marks
// and Start ready 4. The cursor presses it: the four chips roll to running in
// turn. The payoff holds; then the batch folds away in stage in one reverse
// stagger while the terminal redraws, and the loop starts over on the same frame.
//
// Gold: overlap (stage's window in front of the terminal's right edge, both
// off the foot) with hero-demo's terminal satellite and ai-chat's
// bottom-anchored feed; the stage window, rows, chips and buttons come from
// the earlier cover and the landing's backlog and plan-session demos.
// Recorded frame by frame by scripts/record-readme-cover.ts.
//
// Real strings: the plan, the five commands and their first output lines,
// the four new rows (id, title, harness, model, chip), the tree row (title,
// count, Start ready) and two older rows. The rest is placeholder.

type Task = {
  id: number
  title: string
  file: string
  connection: number
  harness: Harness
  name: string
  model: string
}

/** One task per harness, in the site's harness order. */
const TASKS: readonly Task[] = [
  { id: 42, title: 'Add rate limit headers', file: 'headers.md', connection: 1, harness: 'claude-code', name: 'Claude Code', model: 'claude-opus-5-5' },
  { id: 43, title: 'Sign webhook payloads', file: 'signing.md', connection: 2, harness: 'codex', name: 'Codex', model: 'gpt-6.1-sol' },
  { id: 44, title: 'Rotate API keys', file: 'keys.md', connection: 3, harness: 'opencode', name: 'OpenCode', model: 'gpt-5.6-luna' },
  { id: 45, title: 'Paginate /v1/events', file: 'paging.md', connection: 4, harness: 't3-code', name: 'T3 Code', model: 'claude-sonnet-5-5' },
]

const TREE = 'API hardening'
/** Commands the agent runs: the four task adds, then the tree. */
const COMMANDS = TASKS.length + 1

type S = {
  /** Commands run (their lines are in the terminal) */
  ran: number
  /** Commands whose output has printed */
  printed: number
  /** New task rows in stage */
  landed: number
  /** The tree's row in stage */
  tree: boolean
  /** The row that just landed, still tinted (-1 none) */
  fresh: number
  /** Start ready was pressed */
  pressed: boolean
  /** Rows rolled to running */
  started: number
  /** The terminal redraws: its lines dip out while the batch is taken off unseen */
  clearing: boolean
}

const initial: S = { ran: 0, printed: 0, landed: 0, tree: false, fresh: -1, pressed: false, started: 0, clearing: false }
const poster: S = { ran: COMMANDS, printed: COMMANDS, landed: TASKS.length, tree: true, fresh: -1, pressed: true, started: TASKS.length, clearing: false }

/** Rest: the empty middle of stage's top bar, above Start ready. */
const REST = { x: 704, y: 80 }

async function script(a: Act<S>) {
  a.mark('start')
  await a.wait(600)
  // The agent turns each line of its plan into a task on its own connection
  for (let i = 0; i < TASKS.length; i++) {
    a.put({ ran: i + 1 })
    await a.wait(360)
    a.put({ printed: i + 1, landed: i + 1, fresh: i })
    await a.wait(i === TASKS.length - 1 ? 900 : 880)
  }
  a.mark('tree')
  a.put({ ran: COMMANDS })
  await a.wait(360)
  a.put({ printed: COMMANDS, tree: true, fresh: -1 })
  await a.wait(1100)
  // You press Start ready: each task launches on its own harness
  a.mark('press')
  await a.move({ at: 'start', x: 0.86, y: 0.72 })
  await a.wait(120)
  await a.click()
  a.put({ pressed: true })
  await a.wait(160)
  for (let i = 1; i <= TASKS.length; i++) {
    a.put({ started: i })
    if (i < TASKS.length) await a.wait(110)
  }
  void a.move(REST)
  await a.wait(700)
  a.mark('poster')
  await a.wait(3000)
  // The batch folds away in stage, last in first out; the terminal redraws on
  // its earlier history (its lines dip out, the batch comes off unseen)
  a.mark('exit')
  a.put({ clearing: true, tree: false })
  for (let i = TASKS.length - 1; i >= 0; i--) {
    await a.wait(70)
    a.put({ landed: i })
  }
  await a.snap({ ran: 0, printed: 0 }, 'feed')
  a.put({ clearing: false })
  await a.wait(1000)
  await a.snap({ ...initial })
  await a.wait(300)
  a.mark('loop')
  await a.wait(20)
}

export function ReadmeCover({ theme }: { theme: 'light' | 'dark' }) {
  return (
    <Stage<S> width={920} height={420} initial={initial} poster={poster} script={script} cursor={{ at: REST }} theme={theme} className="rc">
      {(s) => (
        <>
          <Terminal s={s} />
          <StageApp s={s} theme={theme} />
        </>
      )}
    </Stage>
  )
}

/* ---- the planning agent's terminal: no harness named ---- */

function Terminal({ s }: { s: S }) {
  return (
    <Window chrome="terminal" className="rc-term" title="agent · ~/src/api" body={{ className: 'rc-term__body' }}>
      <div className="rc-feed" data-target="feed" data-clearing={s.clearing || undefined}>
        {/* Earlier history, under the top fade */}
        {[118, 212].map((w, i) => (
          <div className="rc-ln" key={i}>
            <Bar w={w} h={6} tone={2} />
          </div>
        ))}
        <div className="rc-block">
          <Cmd>git status -sb</Cmd>
          <div className="rc-ln rc-out">## main...origin/main</div>
        </div>
        <div className="rc-block">
          <Cmd>git pull</Cmd>
          <div className="rc-ln rc-out">Already up to date.</div>
        </div>
        <div className="rc-block">
          <Cmd>stage context</Cmd>
          <div className="rc-ln rc-out">cwd      ~/src/api</div>
          <div className="rc-ln rc-out">api      http://127.0.0.1:7380</div>
          <div className="rc-ln rc-out">project  3 api (from session)</div>
        </div>
        <div className="rc-block">
          <Cmd>cat plan.md</Cmd>
          <div className="rc-ln rc-out"># {TREE}</div>
          {TASKS.map((t, i) => (
            <div className="rc-ln rc-out" key={t.id}>
              {i + 1}. {t.title}
            </div>
          ))}
        </div>
        {TASKS.map((t, i) => (
          <Collapse open={s.ran > i} key={t.id}>
            <div className="rc-block">
              <div className="rc-ln">
                <span className="rc-sig">$</span> stage task add <span className="rc-flag">--title</span> "{t.title}" <span className="rc-flag">\</span>
              </div>
              <div className="rc-ln">
                {'  '}
                <span className="rc-flag">--prompt-file</span> {t.file} <span className="rc-flag">--connection</span> <b>{t.connection}</b>
              </div>
              <div className="rc-ln rc-out rc-print" data-on={s.printed > i || undefined}>
                task {t.id}  {t.title}  [backlog]  api
              </div>
            </div>
          </Collapse>
        ))}
        <Collapse open={s.ran > TASKS.length}>
          <div className="rc-block">
            <div className="rc-ln">
              <span className="rc-sig">$</span> stage tree new <span className="rc-flag">--title</span> "{TREE}" {TASKS.map((t) => t.id).join(' ')}
            </div>
            <div className="rc-ln rc-out rc-print" data-on={s.printed > TASKS.length || undefined}>
              tree 7  {TREE}  (auto)  {TASKS.length} tasks, 1 levels
            </div>
          </div>
        </Collapse>
        <div className="rc-ln rc-prompt">
          <span className="rc-sig">$</span> <span className="rc-caret" />
        </div>
      </div>
    </Window>
  )
}

function Cmd({ children }: { children: string }) {
  return (
    <div className="rc-ln">
      <span className="rc-sig">$</span> {children}
    </div>
  )
}

/* ---- stage ---- */

function StageApp({ s, theme }: { s: S; theme: 'light' | 'dark' }) {
  return (
    <Window url="127.0.0.1:7380/projects/3" className="rc-stage" body={{ className: 'rc-stage__body', 'data-crop': true }}>
      <div className="rc-top">
        <span className="rc-brand">
          <StageMark />
          <span className="rc-brand__name">stage</span>
          <span className="rc-brand__sep">/</span>
          <span className="rc-brand__project">api</span>
        </span>
        <Button variant="secondary" size="small" className="rc-btn rc-new" icon={<IconPlus size={12} />}>
          New task
        </Button>
      </div>
      <section className="rc-panel">
        <div className="rc-panel__head">
          <span className="rc-panel__title">Tasks</span>
        </div>
        <div className="rc-rows">
          <Collapse open={s.tree}>
            <div className="rc-tree">
              <div className="rc-row__main">
                <span className="rc-row__name">{TREE}</span>
                <span className="rc-row__meta">
                  <span className="rc-marks">
                    {TASKS.map((t) => (
                      <HarnessMark key={t.harness} harness={t.harness} theme={theme} />
                    ))}
                  </span>
                  {TASKS.length} tasks · 1 level
                </span>
              </div>
              <Button variant={s.pressed ? 'secondary' : 'primary'} size="small" className="rc-btn rc-start" data-target="start">
                {s.pressed ? 'Open' : `Start ready ${TASKS.length}`}
              </Button>
            </div>
          </Collapse>
          {TASKS.map((t, i) => (
            <Collapse open={s.landed > i} key={t.id}>
              <div className="rc-row" data-fresh={s.fresh === i || undefined}>
                <Chip tone={s.started > i ? 'run' : 'idle'} />
                <div className="rc-row__main">
                  <div className="rc-row__title">
                    <span className="rc-row__id">#{t.id}</span>
                    <span className="rc-row__name">{t.title}</span>
                  </div>
                  <span className="rc-row__meta">
                    <HarnessMark harness={t.harness} theme={theme} />
                    {t.name} · {t.model}
                  </span>
                </div>
              </div>
            </Collapse>
          ))}
          {/* Each harness keeps its connection's model, as the new rows do */}
          <Done id={41} title="Migrate session store" harness="t3-code" name="T3 Code" model="claude-sonnet-5-5" theme={theme} />
          <Done id={40} title="Retry failed deliveries" harness="codex" name="Codex" model="gpt-6.1-sol" theme={theme} />
          <Done id={39} title="Add request IDs to logs" harness="opencode" name="OpenCode" model="gpt-5.6-luna" theme={theme} />
          <Done id={38} title="Upgrade to Go 1.26" harness="claude-code" name="Claude Code" model="claude-opus-5-5" theme={theme} />
          {[
            [37, 168, 176],
            [36, 132, 150],
            [35, 156, 164],
          ].map(([id, title, meta]) => (
            <div className="rc-row" key={id}>
              <Bar w={64} h={8} tone={1} className="rc-row__bar-chip" />
              <div className="rc-row__main">
                <div className="rc-row__title">
                  <Bar w={title} h={7} tone={2} />
                </div>
                <Bar w={meta} h={6} tone={1} className="rc-row__bar-meta" />
              </div>
            </div>
          ))}
        </div>
      </section>
    </Window>
  )
}

/** An earlier, completed task under the new ones. */
function Done({ id, title, harness, name, model, theme }: { id: number; title: string; harness: Harness; name: string; model: string; theme: 'light' | 'dark' }) {
  return (
    <div className="rc-row">
      <span className="rc-chip" data-tone="ok">
        <span className="rc-chip__label">completed</span>
      </span>
      <div className="rc-row__main">
        <div className="rc-row__title">
          <span className="rc-row__id">#{id}</span>
          <span className="rc-row__name">{title}</span>
        </div>
        <span className="rc-row__meta">
          <HarnessMark harness={harness} theme={theme} />
          {name} · {model}
        </span>
      </div>
    </div>
  )
}

function Chip({ tone }: { tone: 'idle' | 'run' }) {
  return (
    <span className="rc-chip" data-tone={tone}>
      <Roll>{tone === 'run' ? 'running' : 'backlog'}</Roll>
    </span>
  )
}
