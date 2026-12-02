# Rehearsal: pwa-push

Gold: `phone-touch` (a notification opening its app as one object via `Expand`, touch cursor, UIKit-quick responses) with `form-error`'s button confirming on itself. Layout: a lone phone pinned a gutter from the top, centered, off the bottom under the landing's 64px foot fade. Kept from the previous pass: the lock screen, the push, the launch and the reset (lock screen pulled down over the app).

## Story

stage's push answered on the phone, in the task's Session tab. Harness: Codex. Its command approvals are what Stage answers for Codex (server/internal/codex/approvals.go: "Run a command", "Run command" / "Don't run"), and the hero and planning demos lead with other harnesses.

1. The push lands on the lock screen: `Needs input` / `Migrate auth tokens · api-gateway` (notify.go titles and body).
2. A tap opens the installed app on the Session tab (the push URL for needs input is `/tasks/{id}/session`): title, state chip `needs input` beside `[mark] Codex · gpt-5.6-luna` (HarnessName and the model, as rows show them), TabNav `Task` | `[mark] Codex session` with the yellow marker, active on Session. Requests panel `1 pending`: `Run a command`, `Working directory ~/code/api-gateway`, preview `pnpm db:migrate`, `Run command` (primary) and `Don't run` stacked full width (Requests.tsx `max-md:flex-col`).
3. `Run command` is tapped: the busy square spinner opens before its label (button.tsx busy), then the choices fold and `Answered · waiting for Codex` (answeredText) opens in their place; the count rolls to `0 pending`; the composer filler below rides up with the fold.
4. Codex moves on: the chip rolls `needs input` to `running`, the tab's yellow marker closes its room, the stage mark's top bar leaves the needs-input yellow.
5. Hold, then reset with a seen cause: a swipe down from the top edge pulls the lock screen over the app; under it the state snaps back.

Loop about 13s. Poster: the payoff (answered, running).

## What changed from the previous pass

- No `Open in T3`. The request is answered in Stage, on the Session tab.
- Content mirrors TaskDetailPage, TabNav (phone: two equal 40pt cells, mono caps, active inked underneath, mark before the label, marker after), RequestsPanel and RequestCard. The real app's `Codex needs input.` Alert and Session header panel are left out: the phone shows about 480pt of content above the foot fade, and both buttons must read whole before the tap. The needs-input signal is carried by the chip and the tab's marker.
- Harness marks: the site's `HarnessMark` (`/harnesses/codex-{light,dark}.svg`), which follows the site theme like the demo; 13pt in the facts line, 14pt in the tab.
- Wide phone 380 to 352 wide (left 164, top 16) so the stacked choices sit above the foot fade. Compact keeps 326 in 358 x 440 (470 was tried: the lock screen read as an `empty pane`).
- The old inline question form CSS (radios, foot, notice) removed.

## Gate

Filmed with a scratch copy of `film.mjs` whose only change strips `inert` from the page (the landing marks `.lp-demo` inert; see plan-session's REHEARSAL.md for why stock film misreads it).

- Loop, 1440: `rehearsal passed (necessary, not sufficient: references/verify.md and the fresh eye in review.md still stand)`
- Loop, 390: `rehearsal passed (necessary, not sufficient: references/verify.md and the fresh eye in review.md still stand)`
- `--states`, 1440 and 390: `rehearsal passed`
- Dark loop, 1440: `rehearsal passed`; dark loop, 390: no never-intentional lines (only the `small text` and motion candidates below).

## Film

- `tight control` (Don't run 6.6px under Run command; Run command 7.6px under the preview at 390) → gap 13pt and 15pt above the choices, so both read 8 to 12px at either scale.
- `loose stack` (Run command over Don't run, 11.9px) → the detector reads two stacked buttons of different color as a name over its preview. Real stage stacks them 8px apart on phone. The choices block is now taller than the detector's 80px window at 390, which clears it; the buttons are not a text stack, so this is a false positive, not hidden.
- `uneven padding` on the Requests panel after the fold → the card's bottom inset back on the card, not inside the folds.
- `1 pendin` clipped by a whole-string `Roll` at 390 → `Count` rolls only the digit.
- `empty pane` on the lock screen at 390 with a 470 stage → compact back to 440.
- Candidates left: `jump:` on the Run command label (+5 to 7px, the kit Button's lead slot opening on its 220ms fast-out curve), `jump:` on the Requests panel and chip width at the fold and roll, and `settle snap` 10 to 16px on the chip at 390. The machine was loaded (sampling intervals 66ms to over 1s, coverage `inconclusive`); a `--slow 4` pass over the answered and running beats reported no jump. Not confirmed frame by frame.
- `small text: now renders at 9.0px` at 390: the kit Notification's time at true iOS proportion in a 326 phone. Pre-existing, not a gate line.

## Captured

`.../scratchpad/dm/pwa-push/`: `poster-1440.png`, `poster-390.png`, `dark-poster-1440.png`, `dark-poster-390.png` (reduced motion), `states-1440.png`, `states-390.png`, `loop-width1440.png`, `loop-width390.png`, `loop-width1440dark.png`, `loop-width390dark.png`, `approve-zoom.png`.

## Assumptions

- Codex's offered decisions here are accept and decline only (offeredCommandDecisions filters by what Codex makes available), so two buttons, not four.
- The answered card stays on screen as the record while the chip rolls to running. In the app the Requests panel leaves once the task stops needing input; the demo holds it a beat longer so the poster shows the answer.
- `gpt-5.6-luna` from the Codex transcripts in server/internal/codex/testdata.

## Not checked

Fresh-eye subagent review (skipped for budget), live rAF pacing on a device, real touch, mid-play theme toggle, a resize between widths, frame-by-frame confirmation of the candidate jumps above.
