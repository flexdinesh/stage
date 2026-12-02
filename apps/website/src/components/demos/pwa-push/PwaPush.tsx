import { Bar, Button, Collapse, Count, Expand, LockScreen, Notification, Phone, Roll, Stage, type Act, type Point } from '../../../vendor/stageshow'
import { HarnessMark } from '../../site/HarnessMark'
import { StageMark } from '../../site/StageMark'
import { useSiteTheme } from '../shared/useSiteTheme'
import { IconBell, IconPlus, IconSearch, StageLogo } from './icons'
import './pwa-push.css'

// A push answered from the phone. Beats: stage's Needs input push lands on the
// lock screen; a tap opens the installed app on the task's Session tab, where
// Requests holds Codex's command approval; Run command is tapped (busy, then
// "Answered · waiting for Codex"); Codex moves on and the task rolls back to
// running. The reset has a cause: the lock screen is pulled down over the app.
//
// Codex, because its command approvals are what Stage answers for it (Run
// command / Don't run, server/internal/codex/approvals.go), and the hero and
// the planning demo already lead with other harnesses.

type S = {
  notif: boolean
  open: boolean
  busy: boolean
  answered: boolean
  running: boolean
  cover: boolean
}

const START: S = { notif: false, open: false, busy: false, answered: false, running: false, cover: false }
/** The payoff: the approval answered in Stage, the task running again. */
const POSTER: S = { ...START, notif: true, open: true, answered: true, running: true }

const REST = { wide: { x: 590, y: 440 }, compact: { x: 320, y: 430 } }

const TITLE = 'Needs input'
const BODY = 'Migrate auth tokens · api-gateway'
const HARNESS = 'Codex'

const mid = (r: { x: number; y: number; width: number; height: number } | null | undefined, fx: number, fy: number): Point | null =>
  r ? { x: r.x + r.width * fx, y: r.y + r.height * fy } : null

const script = async (a: Act<S>) => {
  await a.wait(700)
  a.mark('arrive')
  a.put({ notif: true })
  await a.wait(1700)
  a.mark('tap')
  await a.click({ at: 'notif', x: 0.72, y: 0.6 })
  await a.wait(90)
  a.put({ open: true })
  // Reading time: the request, its command, the two choices
  await a.wait(2100)
  a.mark('approve')
  await a.click({ at: 'run', x: 0.8, y: 0.6 })
  a.put({ busy: true })
  await a.wait(560)
  a.mark('answered')
  a.put({ answered: true })
  await a.wait(1100)
  a.mark('running')
  a.put({ running: true })
  await a.wait(2600)
  // Reset with a seen cause: a swipe down from the top edge brings the lock
  // screen down over the app
  a.mark('reset')
  const from = mid(a.rect('edge'), 0.5, 0.5)
  if (from) {
    await a.move(from, { duration: 260 })
    let pulled = false
    await a.drag({ x: from.x, y: from.y + 200 }, (_at, _from, t) => {
      if (!pulled && t > 0.08) {
        pulled = true
        a.put({ cover: true })
      }
    }, { duration: 380 })
  } else {
    a.put({ cover: true })
  }
  await a.wait(900)
  // Under the cover: put the app away and clear the push, then lift the
  // cover, unseen, off an identical lock screen
  await a.snap({ open: false, busy: false, answered: false, running: false, notif: false })
  await a.snap({ cover: false })
  void a.move(a.layout === 'compact' ? REST.compact : REST.wide, { duration: 300 })
  await a.wait(300)
}

function Push() {
  return <Notification icon={<StageLogo />} title={TITLE} body={BODY} />
}

/** Task detail on its Session tab (TaskDetailPage, TabNav, RequestsPanel), stage's phone layout. */
function App({ s }: { s: S }) {
  const waiting = !s.running
  return (
    <div className="pp-app">
      <header className="pp-top">
        <span className="pp-mark">
          <StageMark needsInput={waiting} />
          stage
        </span>
        <span className="pp-top__end">
          <Button className="pp-btn pp-btn--icon" aria-label="Notifications">
            <IconBell />
          </Button>
          <Button className="pp-btn pp-btn--icon" aria-label="Search">
            <IconSearch />
          </Button>
          <Button className="pp-btn" variant="primary" icon={<IconPlus size={14} />}>
            Task
          </Button>
        </span>
      </header>

      <div className="pp-page">
        <div className="pp-title">Migrate auth tokens</div>
        <div className="pp-facts">
          <span className="pp-chip pp-chip--dot" data-tone={waiting ? 'need' : 'run'}>
            <Roll>{waiting ? 'needs input' : 'running'}</Roll>
          </span>
          {/* HarnessName and the model, as task rows show them */}
          <span className="pp-harness">
            <span className="pp-harness__name">
              <HarnessMark slug="codex" size={13} />
              {HARNESS}
            </span>
            <span>· gpt-5.6-luna</span>
          </span>
        </div>

        <nav className="pp-tabs" aria-label="Task detail">
          <span className="pp-tab">Task</span>
          <span className="pp-tab" data-active>
            <HarnessMark slug="codex" size={14} />
            <span>{HARNESS} session</span>
            <span className="pp-marker" data-on={waiting || undefined} />
          </span>
        </nav>

        <section className="pp-panel">
          <div className="pp-panel__head">
            <span className="pp-label">Requests</span>
            <span className="pp-panel__meta">
              <Count value={s.answered ? 0 : 1} /> pending
            </span>
          </div>
          <article className="pp-req">
            <div className="pp-req__text">
              <div className="pp-req__title">Run a command</div>
              <div className="pp-req__detail">Working directory ~/code/api-gateway</div>
            </div>
            <pre className="pp-preview">pnpm db:migrate</pre>
            <Collapse open={!s.answered} className="pp-req__fold">
              <div className="pp-choices">
                <Button
                  className="pp-btn pp-btn--block"
                  variant="primary"
                  data-target="run"
                  icon={s.busy ? <span className="pp-spin" /> : undefined}
                >
                  Run command
                </Button>
                <Button className="pp-btn pp-btn--block">{"Don't run"}</Button>
              </div>
            </Collapse>
            <Collapse open={s.answered} className="pp-req__fold">
              <div className="pp-status">Answered · waiting for {HARNESS}</div>
            </Collapse>
          </article>
        </section>

        {/* The session's composer under the requests: filler the card's fold carries up */}
        <section className="pp-panel pp-panel--quiet">
          <div className="pp-composer">
            <Bar w="62%" h={7} tone={2} />
            <Bar w="38%" h={7} tone={2} />
          </div>
          <div className="pp-composer__foot">
            <Bar w={72} h={6} tone={2} />
            <span className="pp-composer__send" />
          </div>
        </section>
      </div>
    </div>
  )
}

export function PwaPush() {
  const theme = useSiteTheme()
  return (
    <Stage<S>
      width={680}
      height={480}
      compact={{ below: 600, width: 358, height: 440 }}
      initial={START}
      poster={POSTER}
      script={script}
      theme={theme}
      cursor={{ at: REST, style: 'touch' }}
      className="pp"
    >
      {(s, rect, layout) => (
        <Phone
          width={layout === 'compact' ? 326 : 352}
          frame="pro"
          dark={!s.open || s.cover || theme === 'dark'}
          wallpaper="var(--pp-wall)"
          className="pp-phone"
        >
          <LockScreen stack="top" controls={false} date="Sunday, November 15">
            <Notification
              icon={<StageLogo />}
              title={TITLE}
              body={BODY}
              className="pp-notif"
              data-target="notif"
              data-on={s.notif || undefined}
              data-gone={s.open || undefined}
            />
          </LockScreen>

          <div className="pp-launch" data-on={s.open || undefined}>
            <Expand open={s.open} from={rect('notif')} radius={23} face={<Push />} className="pp-expand">
              <App s={s} />
            </Expand>
          </div>

          <div className="pp-cover" data-on={s.cover || undefined} data-snap="">
            <LockScreen stack="top" controls={false} date="Sunday, November 15" />
          </div>

          {/* Where the reset swipe starts: the top edge, left of the island */}
          <span className="pp-edge" data-target="edge" />
        </Phone>
      )}
    </Stage>
  )
}
