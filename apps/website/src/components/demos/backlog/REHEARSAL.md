# backlog demo: rehearsal

## Story
stage's New task drawer over a project page (`api-gateway`, Tasks panel filtered to backlog).
1. The Connection combobox (default Claude Code) opens on every connected harness, each with its brand mark, in the site's order (Claude Code, Codex, OpenCode, T3 Code), the default chip on Claude Code and the machine tag (`laptop`) on each row, a check on the current one (TaskDestination + ui/combobox.tsx).
2. T3 Code is picked: the trigger crossfades to its mark and name (`States`), Model rolls `claude-opus-5-5` to `gpt-6.1-sol` and Effort `medium` to `high` (the connection's defaults). T3 Code is the picked harness on purpose: each landing demo gives one harness its turn (hero Claude Code, push Codex, plan OpenCode, backlog T3 Code).
3. Title typed, then the prompt (top-down, the real form's focus order after Connection).
4. Start `Now` to `Backlog`: the one primary footer button rolls `Save & start` to `Save to backlog` (real TaskForm behavior). Pressed; drawer slides out, scrim fades.
5. Payoff: `#58 Add rate limit headers` opens at the top of the list (Collapse carries rows down), idle `backlog` chip, meta `[T3 mark] T3 Code · gpt-6.1-sol · high  just now`, count rolls 5 to 6, soft landing tint. The rows below run on other harnesses: `#57` Claude Code · claude-sonnet-5-5 (effort left at the harness default, so none shown, as configModelText does), `#55` Codex · gpt-5.6-luna · high (the model in server/internal/codex testdata transcripts).
6. Reset with a cause: the new row's Start rolls its chip to `launching` (run tone) and the row leaves the backlog list; New task opens a fresh drawer (fields and connection snapped back while hidden).

Poster: drawer closed, new row landed on top and still tinted; its meta carries the harness, model and effort the drawer chose. Rows' meta mirrors TaskList's HarnessName (12px mark, name) then `· model · effort`, then the time.

## Gold copied
`form-error` (typed field, button label changing on itself), `subscriptions` (a row arriving at the top, carrying rows below, count rolling), `panel-annotation` (tool surface over product). Layout: whole window filling the stage (16px gutter, 640+ wide, passes the "fills" rule) because a right drawer must stay whole: any right or bottom bleed would cut the drawer or its Save button.

## What changed from the golds
- Look: stage Ink Workbench tokens only (`--st-*`), 0 radius, mono metadata, ink primary buttons with `--st-on-accent` text (kit default `#fff` is invisible in dark).
- Product parts rebuilt from stage source (TaskList.tsx, TaskForm.tsx, ModelFields.tsx, ui.tsx): state chip, task row grid (118px state column), panel header bar, selects with stage's chevron, segmented control (content-width cells, ink fill, 150ms crossfade as in the product; the kit Segmented forces equal widths).
- Kit parts used: Stage, Window, Field (title), Button (New task, Start, Save, close), Kbd, Popover (connection list), States (connection trigger), Roll, Count, Collapse, Text. Harness marks: the site's `HarnessMark` (public/harnesses/*.svg, light/dark by the site theme, which the stage follows).
- Deviation from brief: brief said "Save to backlog (secondary to Start)". Real stage has one primary button whose label follows the Start segmented control, so the demo picks Backlog there and the button rolls to "Save to backlog".
- Wide drawer is 464px in a 648px window (real: 680px on a wide screen). Deviation: Connection, Model and Effort share the top row (1fr / 1fr / 88px). The real form puts Connection beside Workspace on top and Model and Effort in a `Harness · <connection>` group under the prompt; that order needs about 64px more than the drawer has, so Workspace and the group header are left out and the harness fields ride up next to Connection. The trigger drops the machine tag in wide (no room in 1fr); the list keeps it. The list is 280px (combobox MIN_WIDTH), left on the control, over the Model column.
- Compact (358x600): chromeless stage phone layout at 1:1 in a hairline viewport; drawer is the full-screen sheet; phone sizes (40px controls, 32px small buttons, 44px list rows, +1px type); Connection takes its own row, Model | Effort under it, Start fills the width. Row meta runs under the state chip too (grid area under title and chip, 12px mono) so harness, model and time keep one line; the real phone row keeps meta in the title column and would wrap. A 334px browser window failed the window-proportion rule, and a scaled `Phone` put labels under 10px and cropped the sheet footer.

## Checked (harness-neutral pass, 2026-12-02)
- Patched film (strips the landing's `inert`, as plan-session documents), `--select "#backlog .lp-demo"`, shots in the session scratchpad `dm/backlog/`.
- `--gate` loop: 1440 light, 1440 dark, 390 light, 390 dark: each `rehearsal passed (necessary, not sufficient: references/verify.md and the fresh eye in review.md still stand)`. `--states --gate` 1440 and 390: `rehearsal passed`.
- Fixed on the way: `uneven inset` on the list rows (the empty check slot): the check is now drawn in every row and shown on the current one by svg opacity, so it also crossfades to T3 Code on pick; compact meta wrapping to three lines (`spills its slot`); cursor aimed off the T3 Code label.
- Remaining candidates, not gate lines: kit `jump:` on Field chars while typing and on Roll items (2 to 2.6px at roll start), `settle snap` on the kit Field value while typing, `appears with no entrance` on the panel `Count`, `near-tangent` of the compact hairline viewport, loop-seam kit warning `(from, to)` (keys not in this demo's state; another stage on the page).
- Reduced-motion posters at 1440 and 390, light and dark; zoom on the open list in dark (marks keep brand colors, OpenCode/T3 dark variants).
- `pnpm --filter @stage/website typecheck` and `lint`: clean.

## Checked (earlier pass)
- `film.mjs --gate` wide (680) and `--width 390`: the only remaining lines are 6 `kit override: .ss-phone…` (see below). All of the demo's own lines are cleared (framing, tight control, loose list, uneven gutters, loose stack, popover gutter, covers).
- Reduced-motion poster (`--reduced --still`), dark mode (vocs `data-vocs-theme="dark"`): scrim switches to a dark mix, ink buttons invert.
- Seam: last beat (New task opens the drawer) returns to the opening frame; cursor returns to its rest point.
- `oxlint --deny-warnings` and `tsc --noEmit`: clean.

## Not cleared / not checked
- This pass: no fresh-eye review subagent; live rAF pacing on a real device, touch and a mid-play theme toggle not checked by hand. Film ran slower than real time on a shared machine (coverage `inconclusive`, loop stretched to ~30s; the real loop is about 17s).
- Machine tag `laptop` is illustrative (the local machine's label is user-set).
- Gate fails only on `kit override: .ss-phone…` x6: film exempts kit sheets by a `/kit/` path, but the kit is vendored at `src/vendor/stageshow/`, so the kit's own `phone.css` is flagged on every stage on this page. Needs a fix outside this folder.
- vocs's `@layer vocs_base` reset (`* { padding: 0; margin: 0 }`) outranks `@layer stageshow` on this page, zeroing kit spacing site-wide. This demo restores the window bar, url field and button padding locally (same values as the kit); a global layer-order fix makes those rules redundant.
- Non-gating candidates left: `jump:` on kit Field chars while typing and on kit Roll items (y 2-3px at roll start, likely the same reset hitting Roll's padding/margin trick), `near-tangent` of the compact viewport hairline to the stage edge, `near aligned` brand vs drawer title.
- Film ran slow (sampling gaps, loop stretched to ~28s); real-time loop is about 16s. Live frame rate, touch, and an offscreen/resume cycle were not checked by hand.

## Logo update, 2026-11-15

Header now uses the shared canonical 16px monochrome StageMark. This scene has no pending input. Existing framing and choreography are unchanged. Reduced-motion stills checked at 390/light and 1440/dark (`.scratch/logo-backlog-390.png`, `.scratch/logo-backlog-1440.png`); no logo clipping or overflow. The loop was not re-filmed for this static glyph substitution.
