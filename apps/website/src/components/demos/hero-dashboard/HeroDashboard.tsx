import { Bar, Button, Collapse, Count, Fly, Kbd, Phone, Roll, Stage, Window, type Act, type Layout, type Rect } from '../../../vendor/stageshow'
import { HarnessMark } from '../../site/HarnessMark'
import type { HarnessSlug } from '../../site/harnesses'
import { StageMark } from '../../site/StageMark'
import { useSiteTheme } from '../shared/useSiteTheme'
import { IconCheck, IconChevronDown, IconPlus, IconSearch, IconThemeSystem } from './icons'
import './hero-dashboard.css'

// The hero: one dashboard over every harness. Rows run on Claude Code, Codex,
// OpenCode and T3 Code. Beats: the Claude Code task asks a question and lifts
// out of Running into Needs input; its row's Answer opens the task's Session
// tab, where Requests holds the question; an option is picked and sent
// ("Answered · waiting for Claude Code"); Claude Code moves on and the task
// reads running again. Dashboard returns to the board, the row back in Running.
//
// Claude Code is the focal harness because Stage answers both its questions and
// its approvals (with Stage's hooks), and its AskUserQuestion is the richest
// request a dashboard can show answered in place. The other harnesses get
// their moment in the feature demos (push: Codex, planning: OpenCode,
// backlog: T3 Code).

type Where = 'run' | 'need'
type View = 'dash' | 'task'

type S = {
  /** The panel holding the focal row. */
  where: Where
  /** The row is in the air between panels; both real copies hide. */
  flying: boolean
  /** The flyer's look; it changes during the last part of the flight. */
  look: Where
  from: Rect
  to: Rect
  /** Counts and the tab chip follow the row once it has landed. */
  counted: boolean
  /** The page in the window: the Dashboard, or the task's Session tab. */
  view: View
  /** An option is picked in the question. */
  picked: boolean
  /** Answered in Stage, waiting for the harness. */
  sent: boolean
  /** Claude Code moved on: the task runs again. */
  running: boolean
}

const ZERO: Rect = { x: 0, y: 0, width: 0, height: 0 }

const initial: S = {
  where: 'run', flying: false, look: 'run', from: ZERO, to: ZERO, counted: false,
  view: 'dash', picked: false, sent: false, running: false,
}

/** The payoff: the question answered in Stage, the task running again. */
const POSTER: S = { ...initial, view: 'task', picked: true, sent: true, running: true }

const HARNESS = 'Claude Code'
const FOCAL: HarnessSlug = 'claude-code'

/** The Needs input header in panel mode: 32px bar plus its rule. */
const HEAD = 33
const FLIGHT = 700

/** The full hero column (1240 at 1440 and up), so the frame's edges are the column's. */
const WIDE = { width: 1240, height: 682 }
const COMPACT_H = 660

const REST = { wide: { x: 700, y: 158 }, compact: { x: 250, y: 200 } }

/** The compact scene is laid out in the phone's 402pt screen, scaled into the stage. */
const SCREEN_PT = 402

/** A stage rect in the scene's own (unscaled) coordinates, where the flyer is drawn. */
function local(a: Act<S>, r: Rect): Rect {
  const sc = a.rect('screen')
  const k = a.layout === 'compact' ? sc.width / SCREEN_PT : 1
  return { x: (r.x - sc.x) / k, y: (r.y - sc.y) / k, width: r.width / k, height: r.height / k }
}

async function script(a: Act<S>) {
  const compact = a.layout === 'compact'
  // Where the row sits at rest: the flight back lands it here
  const home = local(a, a.rect('row-run'))
  await a.wait(1200)

  // 1. The task asks: it lifts out of Running into Needs input
  a.mark('flip')
  // The landing slot, measured as it will be once the empty line is a 33px header
  const slot = local(a, a.rect('row-need'))
  const head = local(a, a.rect('needs-head'))
  const to: Rect = { x: home.x, y: slot.y - (head.height - HEAD), width: home.width, height: home.height }
  await a.set({ from: home, to, flying: true, look: 'run' })
  a.put({ where: 'need' })
  await a.wait(FLIGHT * 0.2)
  a.put({ look: 'need' })
  // Held a beat past landing, so the chip has finished rolling at the handoff
  await a.wait(FLIGHT * 0.8 + 320)
  await a.set({ flying: false, counted: true })
  await a.wait(1000)

  // 2. Answer opens the task's Session tab
  a.mark('answer')
  await a.move({ at: 'answer', x: 0.82, y: 0.66 })
  await a.click()
  a.put({ view: 'task' })
  await a.wait(1400)

  // 3. Pick an option, then Send
  a.mark('pick')
  await a.move({ at: 'opt-0', x: compact ? 0.86 : 0.7, y: 0.5 })
  await a.click()
  a.put({ picked: true })
  await a.wait(520)
  a.mark('send')
  await a.move({ at: 'send', x: 0.78, y: 0.66 })
  await a.click()
  await a.wait(480)
  a.mark('answered')
  a.put({ sent: true })
  // The card folds under the hand: it eases off the words onto empty ground
  await a.wait(380)
  void a.move(compact ? { x: 300, y: 330 } : { x: 520, y: 300 }, { duration: 700 })
  await a.wait(920)

  // 4. Claude Code moves on: the task runs again
  a.mark('running')
  a.put({ running: true, counted: false })
  await a.wait(2200)

  // 5. Back to the board, where the row is in Running again (moved there
  // while the page was hidden), then the Session tab resets behind it
  await a.snap({ where: 'run' }, 'dash-page')
  a.mark('home')
  await a.move({ at: compact ? 'home' : 'nav-dash', x: compact ? 0.7 : 0.5, y: compact ? 0.6 : 0.62 })
  await a.click()
  a.put({ view: 'dash' })
  await a.wait(420)
  await a.snap({ picked: false, sent: false, running: false }, 'task-page')
  void a.move(compact ? REST.compact : REST.wide, { duration: 900 })
  await a.wait(1100)
  a.put({ from: ZERO, to: ZERO })
}

export function HeroDashboard() {
  const theme = useSiteTheme()
  return (
    <Stage<S>
      width={WIDE.width}
      height={WIDE.height}
      compact={{ below: 640, width: 358, height: COMPACT_H }}
      theme={theme}
      initial={initial}
      poster={POSTER}
      script={script}
      cursor={{ at: REST }}
      className="hdb"
    >
      {(s, _rect, layout) => <Scene key={layout} s={s} layout={layout} dark={theme === 'dark'} />}
    </Stage>
  )
}

function Scene({ s, layout, dark }: { s: S; layout: Layout; dark: boolean }) {
  const compact = layout === 'compact'
  const need = s.counted ? 1 : 0
  const run = s.counted ? 2 : 3
  const screen = (
    <div className="hdb-screen" data-target="screen">
      {compact ? <PhoneBar need={need} /> : <TopBar need={need} view={s.view} />}
      <div className="hdb-views" data-view={s.view}>
        <div className="hdb-page hdb-dash" data-target="dash-page" aria-hidden={s.view !== 'dash' || undefined}>
          <div className="hdb-head">
            <div>
              <div className="hdb-h1">Dashboard</div>
              <div className="hdb-meta">
                <b>{'//'}</b> 4 projects · 5 active
              </div>
            </div>
            <span className="hdb-select">
              All projects
              <IconChevronDown size={12} />
            </span>
          </div>
          <Stats need={need} run={run} compact={compact} />
          <div className="hdb-panels">
            <NeedsBlock s={s} need={need} compact={compact} />
            <section className="hdb-panel">
              <PanelHead tone="run" title="Running" count={run} />
              <ul className="hdb-rows">
                <Collapse open={s.where === 'run'}>
                  <li className="hdb-li">
                    <Row look="run" compact={compact} target="row-run" hidden={s.flying} />
                  </li>
                </Collapse>
                <Filler tone="run" label="running" harness="codex" w={[96, 228, 112]} compact={compact} />
                <Filler tone="run" label="running" harness="opencode" w={[72, 176, 132]} compact={compact} />
              </ul>
            </section>
            <section className="hdb-panel">
              <PanelHead tone="done" title="Finished · awaiting completion" count={3} />
              <ul className="hdb-rows">
                <Filler tone="done" label="done" harness="t3-code" w={[84, 204, 120]} compact={compact} />
                <Filler tone="done" label="done" harness="codex" w={[104, 150, 96]} compact={compact} />
                <Filler tone="done" label="done" harness="claude-code" w={[92, 196, 88]} compact={compact} />
              </ul>
            </section>
          </div>
        </div>
        <TaskPage s={s} compact={compact} />
      </div>
      <Fly from={s.from} to={s.to} go={s.flying} duration={FLIGHT} className="hdb-fly">
        <Row look={s.look} compact={compact} />
      </Fly>
    </div>
  )
  return compact ? (
    <Phone width={326} className="hdb-phone" wallpaper="var(--st-bg)" dark={dark}>
      {screen}
    </Phone>
  ) : (
    <Window url="stage.local" className="hdb-win" body={{ className: 'hdb-body', 'data-crop': true }}>
      {screen}
    </Window>
  )
}

function TopBar({ need, view }: { need: number; view: View }) {
  return (
    <header className="hdb-top">
      <span className="hdb-mark">
        <StageMark needsInput={need > 0} />
        stage
      </span>
      <nav className="hdb-nav">
        {['Dashboard', 'Projects', 'Sessions', 'Schedules', 'History', 'Snippets', 'Settings'].map((t, i) => (
          <span
            key={t}
            className="hdb-tab"
            data-active={(i === 0 && view === 'dash') || undefined}
            data-need={(i === 0 && need > 0) || undefined}
            data-target={i === 0 ? 'nav-dash' : undefined}
          >
            {t}
            {i === 0 ? (
              <span className="hdb-tabchip" data-on={need > 0 || undefined}>
                <span className="hdb-tabchip__in">
                  <span className="hdb-chip hdb-chip--count" data-tone="need">
                    1
                  </span>
                </span>
              </span>
            ) : null}
          </span>
        ))}
      </nav>
      <span className="hdb-tools">
        <span className="hdb-search">
          <IconSearch size={14} />
          <span>Search tasks, sessions</span>
          <Kbd keys={['Ctrl K']} className="hdb-kbd" />
        </span>
        <Button className="hdb-sq hdb-ok" icon={<IconCheck />} aria-label="Status: All connected" />
        <Button className="hdb-sq" icon={<IconThemeSystem />} aria-label="Theme" />
        <Button variant="primary" className="hdb-btn" icon={<IconPlus size={14} />}>
          New task
        </Button>
      </span>
    </header>
  )
}

function PhoneBar({ need }: { need: number }) {
  return (
    <header className="hdb-top hdb-top--phone">
      <span className="hdb-mark" data-target="home">
        <StageMark needsInput={need > 0} />
        stage
      </span>
      <span className="hdb-tools">
        <Button className="hdb-sq hdb-ok" icon={<IconCheck />} aria-label="Status: All connected" />
        <Button className="hdb-sq" icon={<IconSearch />} aria-label="Search" />
        <Button variant="primary" className="hdb-btn" icon={<IconPlus size={14} />}>
          Task
        </Button>
      </span>
    </header>
  )
}

type Tone = 'need' | 'run' | 'done' | 'bad' | 'idle' | 'ok'

const STATS: { tone: Tone; label: string; n?: number }[] = [
  { tone: 'need', label: 'Needs input' },
  { tone: 'run', label: 'Running' },
  { tone: 'done', label: 'Awaiting completion', n: 3 },
  { tone: 'bad', label: 'Failed', n: 0 },
  { tone: 'idle', label: 'Backlog', n: 4 },
  { tone: 'ok', label: 'Completed', n: 12 },
]

function Stats({ need, run, compact }: { need: number; run: number; compact: boolean }) {
  return (
    <div className="hdb-stats">
      {STATS.map((c) => {
        const n = c.tone === 'need' ? need : c.tone === 'run' ? run : (c.n ?? 0)
        return (
          <span key={c.tone} className="hdb-stat" data-tone={c.tone}>
            <span className="hdb-stat__n" data-zero={n === 0 || undefined}>
              <span className="hdb-mk" data-on={n > 0 || undefined} />
              <Count value={n} duration={520} />
            </span>
            {compact ? null : <span className="hdb-caps">{c.label}</span>}
          </span>
        )
      })}
      {compact ? null : <span className="hdb-hint">click a count to filter</span>}
    </div>
  )
}

function PanelHead({ tone, title, count }: { tone: Tone; title: string; count: number }) {
  return (
    <div className="hdb-ph">
      <span className="hdb-label" data-tone={tone}>
        <i className="hdb-sqmk" />
        {title}
      </span>
      <span className="hdb-pmeta">
        <Count value={count} duration={520} />
      </span>
    </div>
  )
}

/** Needs input: the empty ruled line while nothing waits, its panel once a row lands. */
function NeedsBlock({ s, need, compact }: { s: S; need: number; compact: boolean }) {
  const panel = s.where === 'need'
  const empty = 'Nothing waiting on you. Tasks waiting on you land here.'
  return (
    <section className="hdb-panel hdb-nb" data-target="needs-block" data-panel={panel || undefined}>
      <div className="hdb-nh" data-target="needs-head">
        <span className="hdb-nh__line">
          <span className="hdb-label" data-tone="need">
            <i className="hdb-sqmk" />
            Needs input
          </span>
          <span className="hdb-pmeta">
            <Count value={need} duration={520} />
          </span>
          {compact ? (
            <Collapse open={!panel} className="hdb-empty-wrap">
              <span className="hdb-empty">{empty}</span>
            </Collapse>
          ) : (
            <span className="hdb-empty">{empty}</span>
          )}
        </span>
      </div>
      <ul className="hdb-rows">
        <Collapse open={panel}>
          <li className="hdb-li">
            <Row look="need" compact={compact} target="row-need" hidden={s.flying} />
          </li>
        </Collapse>
      </ul>
    </section>
  )
}

function Chip({ tone, children }: { tone: Tone; children: string }) {
  return (
    <span className="hdb-chip hdb-chip--dot" data-tone={tone}>
      <Roll>{children}</Roll>
    </span>
  )
}

/** The task's harness and model, as TaskRow's meta line draws them (HarnessName · model). */
function HarnessMeta({ compact }: { compact: boolean }) {
  return (
    <span className="hdb-hm">
      <span className="hdb-hm__name">
        <HarnessMark slug={FOCAL} size={12} />
        {HARNESS}
      </span>
      {/* The phone keeps the meta on one line: the effort stays on the Task tab */}
      <span>{compact ? '· claude-opus-5-5' : '· claude-opus-5-5 · high'}</span>
    </span>
  )
}

/** The focal task row, as TaskRow draws it with the Dashboard's project column. */
function Row({ look, compact, target, hidden = false }: { look: Where; compact: boolean; target?: string; hidden?: boolean }) {
  const need = look === 'need'
  return (
    <div className="hdb-row" data-look={look} data-target={target} style={hidden ? { visibility: 'hidden' } : undefined}>
      <span className="hdb-row__state">
        <Chip tone={need ? 'need' : 'run'}>{need ? 'needs input' : 'running'}</Chip>
      </span>
      {compact ? null : <span className="hdb-row__project">billing-api</span>}
      <span className="hdb-row__title">
        {compact ? <span className="hdb-row__project">billing-api</span> : null}
        <span className="hdb-row__line">
          <span className="hdb-num">#51</span>
          <span className="hdb-title">Add retry backoff to webhook sender</span>
        </span>
        <span className="hdb-row__meta">
          <HarnessMeta compact={compact} />
          <span>14m ago</span>
        </span>
      </span>
      <span className="hdb-row__actions">
        {/* A question Stage can answer leads the row (RowRequestControls); the
            harness's own resume command steps back to secondary */}
        <span className="hdb-reveal" data-on={need || undefined}>
          <span className="hdb-reveal__in">
            <Button variant="primary" size="small" className="hdb-btn hdb-btn--sm" data-target={target === 'row-need' ? 'answer' : undefined}>
              Answer
            </Button>
          </span>
        </span>
        <Button size="small" className="hdb-btn hdb-btn--sm">
          Copy resume command
        </Button>
      </span>
    </div>
  )
}

function Filler({ tone, label, harness, w, compact }: { tone: Tone; label: string; harness: HarnessSlug; w: [number, number, number]; compact: boolean }) {
  const [project, title, meta] = w
  return (
    <li className="hdb-li">
      <div className="hdb-row hdb-row--filler">
        <span className="hdb-row__state">
          <Chip tone={tone}>{label}</Chip>
        </span>
        {compact ? null : (
          <span className="hdb-row__project">
            <Bar w={project} h={6} tone={3} />
          </span>
        )}
        <span className="hdb-row__title">
          {compact ? (
            <span className="hdb-row__project">
              <Bar w={project} h={6} tone={3} />
            </span>
          ) : null}
          <span className="hdb-row__line">
            <Bar w={compact ? Math.min(title, 180) : title} h={7} tone={3} />
          </span>
          <span className="hdb-row__meta">
            <HarnessMark slug={harness} size={12} />
            <Bar w={compact ? Math.min(meta, 120) : meta} h={5} tone={2} />
          </span>
        </span>
      </div>
    </li>
  )
}

// ---- The task's Session tab (TaskDetailPage, SessionView, RequestsPanel) ----

const OPTIONS: { label: string; note?: string }[] = [
  { label: 'Exponential with jitter', note: '1s, 2s, 4s… capped at 5 minutes' },
  { label: 'Fixed interval', note: 'Every 30 seconds, 8 tries' },
  { label: 'Other' },
]

function TaskPage({ s, compact }: { s: S; compact: boolean }) {
  const waiting = !s.running
  return (
    <div className="hdb-page hdb-task" data-target="task-page" aria-hidden={s.view !== 'task' || undefined}>
      <div className="hdb-thead">
        <div className="hdb-h1 hdb-h1--task">Add retry backoff to webhook sender</div>
        <div className="hdb-meta">
          <b>{'//'}</b> billing-api / task 51
        </div>
        {compact ? (
          <div className="hdb-facts">
            <Chip tone={waiting ? 'need' : 'run'}>{waiting ? 'needs input' : 'running'}</Chip>
            <HarnessMeta compact={compact} />
          </div>
        ) : null}
      </div>
      <Collapse open={waiting}>
        <div className="hdb-alert-pad">
          <div className="hdb-alert" data-tone="need">
            {HARNESS} needs input.
          </div>
        </div>
      </Collapse>
      <nav className="hdb-tabs" aria-label="Task detail">
        <span className="hdb-tabn">Task</span>
        <span className="hdb-tabn" data-active>
          <HarnessMark slug={FOCAL} size={14} />
          <span>{HARNESS} session</span>
          <span className="hdb-tabmk" data-on={waiting || undefined} />
        </span>
      </nav>
      <div className="hdb-sgrid">
        <div className="hdb-main">
        <section className="hdb-panel hdb-reqs">
          <div className="hdb-ph">
            <span className="hdb-label">Requests</span>
            <span className="hdb-pmeta">
              <Count value={s.sent ? 0 : 1} duration={520} /> pending
            </span>
          </div>
          <article className="hdb-req">
            <div className="hdb-req__title">{HARNESS} asks</div>
            <div className="hdb-legend">
              <span className="hdb-legend__head">Backoff</span>
              Which backoff should the webhook sender use?
            </div>
            <div className="hdb-choices">
              {OPTIONS.map((o, i) => {
                const on = s.picked && i === 0
                return (
                  <Collapse key={o.label} open={!s.sent || on}>
                    <div className="hdb-choice" data-on={on || undefined} data-target={`opt-${i}`}>
                      <span className="hdb-radio" />
                      <span className="hdb-choice__text">
                        <span className="hdb-choice__label">{o.label}</span>
                        {o.note === undefined ? null : <span className="hdb-choice__note">{o.note}</span>}
                      </span>
                    </div>
                  </Collapse>
                )
              })}
            </div>
            <Collapse open={!s.sent}>
              <div className="hdb-req__foot">
                <Button
                  variant="primary"
                  className="hdb-btn hdb-send"
                  data-target="send"
                  data-disabled={!s.picked || undefined}
                >
                  Send
                </Button>
              </div>
            </Collapse>
            <Collapse open={s.sent}>
              <div className="hdb-answered">Answered · waiting for {HARNESS}</div>
            </Collapse>
          </article>
        </section>
        <Composer />
        {compact ? null : <Activity />}
        </div>
        {compact ? (
          <LastWord lines={['92%', '84%', '88%', '56%', '90%', '78%']} />
        ) : (
          <div className="hdb-side">
            <section className="hdb-panel">
              <div className="hdb-ph">
                <span className="hdb-label hdb-label--mark">
                  <HarnessMark slug={FOCAL} size={14} />
                  {HARNESS} session
                </span>
                <span className="hdb-pmeta hdb-pmeta--end">attempt 1</span>
              </div>
              <div className="hdb-sh">
                <div className="hdb-sh__line">
                  <Chip tone={waiting ? 'need' : 'run'}>{waiting ? 'needs input' : 'running'}</Chip>
                  <span className="hdb-sh__id">8f3c21d0</span>
                </div>
                <div className="hdb-sh__actions">
                  <Button size="small" className="hdb-btn hdb-btn--sm">
                    Copy resume command
                  </Button>
                  <Button size="small" className="hdb-btn hdb-btn--sm">
                    Stop
                  </Button>
                </div>
              </div>
            </section>
            <LastWord lines={['92%', '84%', '88%', '56%', '90%', '78%', '86%', '64%']} />
            <Usage />
          </div>
        )}
      </div>
    </div>
  )
}

/** The session's composer under its requests: filler the answered card carries up. */
function Composer() {
  return (
    <section className="hdb-panel">
      <div className="hdb-ph">
        <span className="hdb-label">Message</span>
      </div>
      <div className="hdb-comp">
        <div className="hdb-comp__box">Message {HARNESS}</div>
        <div className="hdb-comp__foot">
          <Bar w={180} h={6} tone={2} />
          <span className="hdb-comp__btn">
            <Bar w={34} h={6} tone={3} />
          </span>
        </div>
      </div>
    </section>
  )
}

/** Recent activity: plan steps and files, as filler down the side column. */
function Activity() {
  return (
    <section className="hdb-panel">
      <div className="hdb-ph">
        <span className="hdb-label">Recent activity</span>
      </div>
      <ul className="hdb-act">
        {[220, 310, 180, 260, 240].map((w, i) => (
          <li key={i} className="hdb-act__row">
            <span className="hdb-act__mk" />
            <Bar w={w} h={6} tone={2} />
          </li>
        ))}
      </ul>
    </section>
  )
}

/** Usage so far: label and value both filler. */
function Usage() {
  return (
    <section className="hdb-panel">
      <div className="hdb-ph">
        <span className="hdb-label">Usage</span>
        <span className="hdb-pmeta">so far</span>
      </div>
      <ul className="hdb-act">
        {[
          [96, 44],
          [120, 36],
          [84, 52],
        ].map(([l, v], i) => (
          <li key={i} className="hdb-act__row hdb-act__row--kv">
            <Bar w={l} h={6} tone={2} />
            <Bar w={v} h={6} tone={3} />
          </li>
        ))}
      </ul>
    </section>
  )
}

/** Last word: the session's latest reply, as filler under the story. */
function LastWord({ lines = ['92%', '84%', '88%', '56%'] }: { lines?: string[] }) {
  return (
    <section className="hdb-panel">
      <div className="hdb-ph">
        <span className="hdb-label">Last word</span>
      </div>
      <div className="hdb-lw">
        {lines.map((w, i) => (
          <Bar key={i} w={w} h={7} tone={2} />
        ))}
      </div>
    </section>
  )
}
