# hero-dashboard demo: rehearsal

## Story
stage's Dashboard, tasks on all four harnesses (row meta mirrors TaskList's HarnessName: mark, name, `· model · effort`, then time). Running fillers carry Codex and OpenCode marks, done fillers T3 Code, Codex and Claude Code. Top bar status is neutral: `Status: All connected` (StatusButton aria-label).
1. `Add retry backoff to webhook sender` (Claude Code · claude-opus-5-5 · high) flies from Running into Needs input: yellow edge, counts roll, row actions reveal `Answer` (primary) and `Copy resume command` (secondary), as RowRequestControls and the Claude Code session action do.
2. Cursor presses `Answer`: the page swaps to the task's Session tab (`/tasks/:id/session#requests`): alert `Claude Code needs input.`, tabs `Task` | `[mark] Claude Code session` with the yellow waiting marker, Requests `1 pending`.
3. Request card `Claude Code asks`, legend `Backoff`, question `Which backoff should the webhook sender use?`, choices `Exponential with jitter`, `Fixed interval`, `Other`. Cursor picks the first, presses `Send`.
4. Answered: other choices collapse, status `Answered · waiting for Claude Code`, count rolls to 0, alert and tab marker close, chip goes `running`.
5. Reset with a cause: cursor returns to the Dashboard (nav tab wide, brand compact); the row is back in Running.

Why Claude Code is the focal harness: Stage answers both its questions and its approvals (with Stage hooks, sessions.mdx), and its AskUserQuestion is the richest request card, so it shows the most of "answer in Stage". Each landing demo gives one harness its turn (hero Claude Code, push Codex, plan OpenCode, backlog T3 Code).

Poster (reduced motion): the Session tab after answering, chip `running`, answered card and marks; same story at 1440 and 390.

## Gold copied
`hero-demo` (wide product window filling the hero visual, compact 358 phone layout), `linear` (row flight between groups, counts), page swap recipe (outgoing view fades fast, incoming fades and rises 8px on transform, delayed 100ms). Session tab pieces rebuilt from packages/app TaskDetailPage, TabNav, RequestsPanel, RequestCard, ChoiceRow and the session panels (`Last word`, `Recent activity`, `Usage` so far, composer `Message Claude Code`).

## Deviations
- Answered card keeps the picked option and stays visible while running; the real app replaces the form with the status line and hides Requests once nothing is pending.
- Wide: session header (`[mark] Claude Code session`, attempt, chip, id, `Copy resume command`, `Stop`) sits in the right column, not full width.
- No busy spinner on Send (it widened the button by 11px mid-press).
- Dashboard nav is a top bar; the real app uses a sidebar on wide screens.
- Compact row meta drops `· high` to keep one line.
- Demo data (task, question, choices, id, models) is illustrative.

## Checked (harness-neutral pass, 2026-12-02)
- Patched film (strips the landing's `inert`), `--select ".lp-hero__visual"`, shots in the session scratchpad `dm/hero/`.
- `--gate` loop: 1440 light, 1440 dark, 390 light, 390 dark: `rehearsal passed`. One 1440 dark run failed with 1 line, not captured; two reruns passed (flaky).
- `--states --gate` 1440 and 390, light and dark: `rehearsal passed`.
- Fixed on the way: uneven padding on filler rows and panel heads (`text-box` trim), uneven inset on the session panel head, empty Requests bottom and side column (composer, activity, Last word, Usage added), Send width jump (spinner removed), h1 size shift across the swap, compact meta overflow, tight compact composer button, bar touching a mark, task page landing on a transform (`will-change`), too many layers.
- Remaining candidates, not gate lines: pre-existing near-tangent between rows, `near aligned` Task tab vs Requests label (compact tabs centered as on the real phone), Collapse `jump` lines in sampling gaps, near-empty frames on the task view, compact filler layout -4.81px.
- Landing viewed at 1280 and 390 (agent-browser), and with reduced motion.

## Not checked
- No fresh-eye review subagent.
- Live pacing inconclusive: median frame 16.7ms with some 33ms frames during cursor moves, on a loaded machine; the backlog baseline dropped the same frames.
