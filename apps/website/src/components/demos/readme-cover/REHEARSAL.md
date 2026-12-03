# Rehearsal: readme-cover

Gold: `overlap` (a second surface in front of the first window's right edge, both off the foot) with `hero-demo`'s terminal satellite and `ai-chat`'s bottom-anchored feed rising under a top fade; stage's window, rows, chips and buttons come from the earlier cover and the landing's `backlog` and `plan-session` demos. Changed: the planning side is a harness-neutral terminal (the kit's terminal chrome inked in stage's tokens: Bench Gray in light, a step below stage's ground in dark, titled `agent · ~/src/api`), behind stage's window, which overlaps its right edge by 52px and is the one surface casting a shadow (it floats over the terminal; its ring is opaque, so where it crosses the terminal's top edge the hairline never doubles); the terminal's words stop at least 17px short of it. No connectors: each output line prints on the frame its row lands in stage, so cause and effect share a beat.

Story (harness-neutral fan-out): the terminal opens on real history (`git status -sb`, `git pull`, `stage context` resolving project `3 api (from session)`, `cat plan.md` with the four tasks); the agent runs the real CLI, one `stage task add --title ... --prompt-file ... --connection N` per task, connection 1 to 4 (the project comes from the caller's session, as `stage context` shows); each prints the first line of `task add`'s output (`task 42  Add rate limit headers  [backlog]  api`) as its row lands in stage's Tasks panel with its harness mark and model (Claude Code `claude-opus-5-5`, Codex `gpt-6.1-sol`, OpenCode `gpt-5.6-luna`, T3 Code `claude-sonnet-5-5`, two per provider; each harness keeps its connection's model in the older rows too; models come from each connection's pinned new-task config, labels from the app's fixtures). `stage tree new --title "API hardening" 42 43 44 45` prints `tree 7  API hardening  (auto)  4 tasks, 1 levels`, and the tree's row (TreeRow: title, the four marks, `4 tasks · 1 level`, Start ready 4) opens above the four. The cursor presses Start ready 4: the button becomes Open on itself (its fill swaps at once, only the label crossfades) and the four chips roll backlog to running, 110ms apart, top to bottom in the site's harness order.

Beats (13.52s loop, 811 frames): calm opening (0 to 0.6s) … four task adds, one every 1.24s, each output and row 360ms after its command (to 5.6s) … tree new and the tree row (to 7.0s) … cursor travels from the top bar to Start ready and presses it, chips roll (to about 8.5s) … payoff holds 3.0s (`poster`) … exit: stage's tree row and new rows fold in a reverse stagger 70ms apart (tree first, #42 last) and the older rows rise back; meanwhile the terminal redraws: its whole feed dips out (0.2s), the batch comes off unseen (a snap scoped to the feed), and the earlier history fades back (0.3s); the rest of the state resets unseen, 0.3s calm, loop.

Design: 920 x 420, shown at 880 (no compact; GitHub scales the image). Transparent ground (alpha checked by the recorder) so GitHub's own light or dark page is the ground. stage's window 484 wide at the 20px gutter top and right, 20px past the foot; terminal 448 wide at the 20px gutter top and left, 60px past the foot, its feed ending 16px above the foot under a top fade that is clear for its first 10px. Rows 50px; at the payoff the first older row (`#41 Migrate session store`) shows only its title line and chip, whole, on the foot. Chips sit on the title's line (not centered) so that row is never sliced through its words. Older rows: four real (completed, one per harness, each on its harness's model) and three filler rows (chip, title and meta all bars, no real id), so the list runs off the foot in every frame. New task is secondary, so Start ready is the one primary action. Harness marks are inline SVG in `icons.tsx` (the app's paths and brand colors, light or dark variant by the cover's theme), 12px as in the app's meta line.

Captured: wide (960 viewport) light and dark `--states` sheets with the gate, poster stills light and dark, a 40-frame loop sheet, and the recorded frames of both themes (`mise run readme:cover -- --keep`) at the opening, first landing, tree, press (frame by frame through the button swap), payoff, exit (every second frame) and seam.

Recording: 811 frames at 60 fps per theme on the virtual clock (13.52s), 2x (1840 x 840) with alpha, lossless animated WebP (445 distinct frames in light, 442 in dark; runs of identical frames merge into longer durations). Light 5.59 MB, dark 5.66 MB (under the recorder's 8 MB cap, so no lossy fallback; a trial at `-compression_level 6` saved only 4% for a 9 minute encode, so the recorder is unchanged). Larger than the earlier cover (2.6 MB) because the terminal's text scrolls through most of the loop. The last recorded frame equals the first byte for byte in both themes, so the seam is continuous. Poster PNGs from the `poster` mark. Dark frames checked composited on GitHub's #0d1117, light on #ffffff.

Gate (light and dark, `--states --states-for 16000 --gate --width 960`): `rehearsal passed (necessary, not sufficient: references/verify.md and the fresh eye in review.md still stand)`

Film:
- `touching` on every terminal token → the lines were flex boxes, which drop whitespace runs; lines are blocks now (a character grid keeps its spaces).
- `dark slab` on the tree row → a `color-mix` fill the detector misread; the tree row has no fill (its title weight sets it apart).
- `tight control` (New task 7.5px under the window bar) → top bar 41px.
- `uneven inset` on the terminal's bar (the native chrome's optically offset title) → the kit's `terminal` chrome, whose title is centered absolutely.
- `cut by the crop` risk at the foot (the first older row's chip and title sliced) → rows 50px, top bar 41px, chips on the title line; at the payoff that row's chip and title end exactly on the foot, its meta line below it.
- Empty band under the list after the exit (five older rows ended above the foot) → seven older rows.
- Cursor over Start ready's label at the press → aims at 0.86 x 0.72 of the button.
- `clipped` on the line under the terminal's top fade and `settle snap` (0.8px) on Collapse tracks → stand: the first is the fade itself (filler or a line leaving), the second is sub-pixel and not visible at 2x.
- `handoff shift` on the chip's `Roll` (0.4px) → stands (kit part).

Review 1 (fresh-eye subagent, on the recorded frames of the first take):
1. Windows only touch, empty band top-left (terminal 32px lower) → terminal raised to the 20px gutter; stage's window casts the satellite shadow over the terminal, so it is clearly in front (the 28px overlap was there but read flat).
2. A line sliced under the terminal's bar for 5s → the top fade is fully clear for its first 10px.
3. Bars outnumber real rows; real `#39` beside bar titles; terminal opens on four bars → four real older rows, filler rows all bars, `git pull` added to the terminal's history (two bar lines left under the fade).
4. `+ New task` is the heaviest mark → secondary.
5. Neutrality leans to Claude (3 of 6 named rows on `claude-*`) → models balanced two and two per provider in both new and older rows. Claude Code stays first: the site's order is alphabetical by rule.
6. Terminal a wall of bold mono → `--project` dropped (the session's project applies), commands at regular weight, only the connection number bold.
7. Terminal lines overlapping during the exit fold → the batch fades out (0.22s) faster than it folds.
8. The status roll spills outside its chip → the chip clips its roll.
9. New rows open an empty slot before content → stands: the kit's `Collapse` clip reveal for rows (content faint while the edge passes, about 200ms); `drop` is for cards and messages.
10. `4 tasks, 1 levels` in the terminal vs `1 level` in stage → stands: verbatim `printTree` output (`%d levels`).
Button morph (Start ready 4 to Open, about 230ms, a blank gray box for 3 or 4 frames as ink crosses to paper) → stands: the kit Button's own crossfade; the color change passes through mud however done.

Review 2 (fresh-eye subagent, on the frames of the third take):
1. CLI output abridged (first lines only; `stage context`'s session line left out) → stands: an abridgement, said under Assumptions; every line shown is verbatim.
2. Windows tiled 50/50 with a 28px overlap → stage's window 484 wide at left 416 (52px over the terminal); the terminal's feed at 11px, so its longest lines (51 characters, measured to x 398.5 in the poster) stop 17.5px short.
3. The terminal opens on bars → `git status -sb` added to the history; two bar lines left under the fade.
4. A void in the terminal during the reset (the batch folding left about 140px empty) → the terminal redraws instead: the feed dips out, the batch comes off unseen, the history fades back.
5. Too few models, one harness on two → one model per harness in every row.
6. The reset has no visible cause → stands: the loop's exit is the accepted reset; the terminal now redraws as a whole, so nothing lingers half-folded.
7. The terminal's rewind fades unevenly → fixed by 4 (one opacity on the whole feed).
8. Button morph through a blank gray block → the button's fill and text color swap at once; only its label crossfades (kit `Roll` fade, about 200ms, the outlined button empty for 2 frames between the words), checked frame by frame in the recording.
9. Doubled hairline stub where stage's ring crosses the terminal's top edge → stage's ring is an opaque color, so it covers the terminal's line rather than adding to it.

Assumptions: the terminal is an abstraction of an agent running commands in any harness (title `agent`, plain `$` prompt), so no harness leads. Command output is the first line of the real CLI output (`printTask`, `printTree`); the rest of each output is left out. `stage task add` with no `--project` takes the calling session's project (as `stage context` shows), and with no `--workspace-id` it is the documented form for an untimed backlog task. A tree's roots are backlog in a tree run by Stage, so Start ready offers all four; after the start the tree row's action is Open, as TreeRow does when nothing is left to start. The tree row sits in the project's Tasks panel above its members as an illustration; the app lists trees on their own page.

Unresolved: none.

Not checked: GitHub's own rendering of `<picture>` in its mobile app, a 390 width (no compact by design), reduced motion (the README image has none), Safari decoding of a 60 fps lossless WebP.
