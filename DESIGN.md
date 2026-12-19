---
name: stage
description: Ink workbench for queueing and watching harness sessions; ruled lists where state, harness marks and machine icons carry color.
colors:
  accent: "#0b0d14"
  on-accent: "#ffffff"
  fg: "#0b0d14"
  muted: "#5b6170"
  bg: "#ffffff"
  surface: "#ffffff"
  panel: "#f6f7f9"
  ground: "#e9ebf0"
  row-hover: "#f3f4f7"
  line: "rgba(11, 13, 20, 0.11)"
  line-strong: "rgba(11, 13, 20, 0.2)"
  scrim: "rgba(11, 13, 20, 0.28)"
  need: "#d9a900"
  need-fg: "#7a5c00"
  run: "#0369a1"
  review: "#8626b7"
  done: "#0f766e"
  ok: "#15803d"
  bad: "#b3261e"
  idle: "#6b7280"
  on-need: "#0b0d14"
  on-bad: "#ffffff"
  machine-berry: "#ea568e"
  machine-coral: "#ef5a4d"
  machine-copper: "#c66915"
  machine-amber: "#8d6905"
  machine-lime: "#5c6400"
  machine-fern: "#4f9c54"
  machine-mint: "#00876c"
  machine-lagoon: "#0a9aa0"
  machine-sky: "#067cac"
  machine-denim: "#5186fe"
  machine-violet: "#9c7ade"
  machine-orchid: "#ba4ab9"
  accent-dark: "#eef0f5"
  on-accent-dark: "#0b0d14"
  fg-dark: "#e6e8ee"
  muted-dark: "#9aa1b0"
  bg-dark: "#1a1d23"
  surface-dark: "#1f2229"
  panel-dark: "#252830"
  ground-dark: "#0f1115"
  row-hover-dark: "#282b34"
  line-dark: "rgba(220, 226, 235, 0.11)"
  line-strong-dark: "rgba(220, 226, 235, 0.22)"
  scrim-dark: "rgba(0, 0, 0, 0.55)"
  need-dark: "#e3c341"
  need-fg-dark: "#efd36a"
  run-dark: "#5ec4f0"
  review-dark: "#e3a4ff"
  done-dark: "#4fd1c5"
  ok-dark: "#5fd38a"
  bad-dark: "#ec8378"
  idle-dark: "#9aa1b0"
  on-need-dark: "#0b0d14"
  on-bad-dark: "#0b0d14"
  machine-berry-dark: "#d9678f"
  machine-coral-dark: "#ff8476"
  machine-copper-dark: "#bd8157"
  machine-amber-dark: "#fbc127"
  machine-lime-dark: "#aab806"
  machine-fern-dark: "#7fe985"
  machine-mint-dark: "#86dabf"
  machine-lagoon-dark: "#04bdc4"
  machine-sky-dark: "#4596c1"
  machine-denim-dark: "#5a8af5"
  machine-violet-dark: "#af93e9"
  machine-orchid-dark: "#efa1ed"
typography:
  headline:
    fontFamily: "Geist Variable, ui-sans-serif, system-ui, sans-serif"
    fontSize: "24px"
    fontWeight: 700
    lineHeight: 1.25
    letterSpacing: "-0.025em"
  headline-wide:
    fontFamily: "Geist Variable, ui-sans-serif, system-ui, sans-serif"
    fontSize: "26px"
    fontWeight: 700
    lineHeight: 1.25
    letterSpacing: "-0.025em"
  title:
    fontFamily: "Geist Variable, ui-sans-serif, system-ui, sans-serif"
    fontSize: "16px"
    fontWeight: 600
    lineHeight: 1.45
  row-title:
    fontFamily: "Geist Variable, ui-sans-serif, system-ui, sans-serif"
    fontSize: "14.5px"
    fontWeight: 500
    lineHeight: 1.45
  body:
    fontFamily: "Geist Variable, ui-sans-serif, system-ui, sans-serif"
    fontSize: "14.5px"
    fontWeight: 400
    lineHeight: 1.45
    letterSpacing: "-0.005em"
  body-sm:
    fontFamily: "Geist Variable, ui-sans-serif, system-ui, sans-serif"
    fontSize: "13px"
    fontWeight: 400
    lineHeight: 1.45
  button:
    fontFamily: "Geist Variable, ui-sans-serif, system-ui, sans-serif"
    fontSize: "13px"
    fontWeight: 500
  button-sm:
    fontFamily: "Geist Variable, ui-sans-serif, system-ui, sans-serif"
    fontSize: "12px"
    fontWeight: 500
  stat:
    fontFamily: "Geist Variable, ui-sans-serif, system-ui, sans-serif"
    fontSize: "16px"
    fontWeight: 700
    fontFeature: "tnum"
  label:
    fontFamily: "JetBrains Mono Variable, ui-monospace, monospace"
    fontSize: "11px"
    fontWeight: 400
    letterSpacing: "0.12em"
  meta:
    fontFamily: "JetBrains Mono Variable, ui-monospace, monospace"
    fontSize: "12px"
    fontWeight: 400
    lineHeight: 1.5
  meta-line:
    fontFamily: "JetBrains Mono Variable, ui-monospace, monospace"
    fontSize: "12.5px"
    fontWeight: 400
  badge:
    fontFamily: "JetBrains Mono Variable, ui-monospace, monospace"
    fontSize: "10px"
    fontWeight: 700
    lineHeight: "16px"
rounded:
  mark: "4px"
  control: "6px"
  panel: "10px"
  sheet: "16px"
spacing:
  xs: "4px"
  sm: "8px"
  row: "10px"
  control: "32px"
  control-sm: "24px"
  md: "12px"
  stack: "14px"
  lg: "16px"
  xl: "24px"
components:
  button-primary:
    backgroundColor: "{colors.accent}"
    textColor: "{colors.on-accent}"
    typography: "{typography.button}"
    rounded: "{rounded.control}"
    padding: "0 12px"
    height: "32px"
  button-secondary:
    backgroundColor: "{colors.surface}"
    textColor: "{colors.fg}"
    typography: "{typography.button}"
    rounded: "{rounded.control}"
    padding: "0 12px"
    height: "32px"
  button-secondary-hover:
    backgroundColor: "{colors.panel}"
  button-ghost:
    textColor: "{colors.muted}"
    typography: "{typography.button}"
    rounded: "{rounded.control}"
    padding: "0 12px"
    height: "32px"
  button-ghost-hover:
    backgroundColor: "{colors.panel}"
    textColor: "{colors.fg}"
  button-danger:
    backgroundColor: "{colors.surface}"
    textColor: "{colors.bad}"
    typography: "{typography.button}"
    rounded: "{rounded.control}"
    padding: "0 12px"
    height: "32px"
  button-small:
    typography: "{typography.button-sm}"
    padding: "0 8px"
    height: "24px"
  input:
    backgroundColor: "{colors.surface}"
    textColor: "{colors.fg}"
    rounded: "{rounded.control}"
    padding: "0 10px"
    height: "32px"
  chip:
    typography: "{typography.meta}"
    rounded: "{rounded.mark}"
    padding: "1px 7px"
  chip-need:
    textColor: "{colors.need-fg}"
  chip-run:
    textColor: "{colors.run}"
  chip-review:
    textColor: "{colors.review}"
  chip-done:
    textColor: "{colors.done}"
  chip-ok:
    textColor: "{colors.ok}"
  chip-bad:
    textColor: "{colors.bad}"
  chip-idle:
    textColor: "{colors.idle}"
  corner-badge:
    typography: "{typography.badge}"
    backgroundColor: "{colors.accent}"
    textColor: "{colors.on-accent}"
    rounded: "{rounded.mark}"
    padding: "0 3px"
    height: "16px"
  corner-badge-need:
    backgroundColor: "{colors.need}"
    textColor: "{colors.on-need}"
  corner-badge-bad:
    backgroundColor: "{colors.bad}"
    textColor: "{colors.on-bad}"
  panel:
    backgroundColor: "{colors.surface}"
    rounded: "{rounded.panel}"
  panel-header:
    backgroundColor: "{colors.panel}"
    textColor: "{colors.fg}"
    typography: "{typography.label}"
    padding: "4px 12px"
    height: "32px"
  kbd:
    backgroundColor: "{colors.panel}"
    textColor: "{colors.muted}"
    rounded: "{rounded.mark}"
    padding: "0 4px"
  phone-strip:
    backgroundColor: "{colors.ground}"
    padding: "0 12px 0 16px"
    height: "calc(52px + var(--inset-top))"
  page-sheet:
    backgroundColor: "{colors.bg}"
    rounded: "{rounded.sheet}"
  bottom-sheet:
    backgroundColor: "{colors.bg}"
    rounded: "{rounded.sheet}"
    width: "640px"
  bottom-tabs:
    backgroundColor: "{colors.ground}"
    height: "calc(64px + env(safe-area-inset-bottom))"
  task-row:
    padding: "8px 12px"
  drawer:
    backgroundColor: "{colors.bg}"
    width: "580px"
  drawer-wide:
    width: "680px"
---

# Design System: stage

## Overview

**Creative North Star: "The Ink Workbench"**

stage is a workbench, not a dashboard of cards. Every view is a stack of ruled, softly cornered panels on a white (light) or deep slate (dark) ground, each headed by a tinted bar with an uppercase mono label, each holding hairline-separated rows. The chrome is ink and hairline only: black-on-white primary actions in light mode, near-white-on-near-black in dark. Color is withheld until a task's state earns it, so the one yellow on screen is always the thing waiting on the user.

Density is high and deliberate: 14.5px body (16px on phone), 32px controls (40px on phone, 44px hit area), 8-10px row padding, 14px between panels. Geist carries titles, actions and prose; JetBrains Mono carries everything that is metadata (project names, models, times, counts in rows, labels, chips, keycaps). The direction refuses the floating-card SaaS dashboard and the neon-terminal costume: it reads like an instrument panel drawn with a ruler, lit only where attention is owed.

Motion is quiet: 150ms color, opacity and border transitions on state change, a pulsing skeleton while loading (static with reduced motion), a square spinner on busy buttons, the breathing square on work running now (see Chips), and no entrance choreography.

**Key Characteristics:**
- One radius scale by role: 4px marks, 6px controls, 10px panels, 16px phone sheets. State markers, spinners and the brand mark stay square.
- 1px hairlines (11% ink) separate rows and regions; 20% ink outlines controls.
- Ink accent that inverts per theme; no Stage brand hue in chrome (the mark's yellow top step is a needs-input marker, not brand color). Harness marks keep their own brand colors.
- Six state tones (need, run, done, ok, bad, idle) drawn as tinted fills, square markers and colored text.
- Uppercase JetBrains Mono panel headers on a light-gray bar.
- Right drawers on laptop and bottom sheets on phone instead of modals.

## Colors

An ink-and-paper neutral system with a semantic state palette. Harness marks and machine icons carry identity colors.

### Primary
- **Ink** (`accent` / `accent-dark`): the primary action color. Black (#0b0d14) on white in light mode, near-white (#eef0f5) on deep slate in dark. Fills primary buttons (New task, Start, Open in {harness} on a needs-input row), the active nav underline, the selected segmented option, the brand glyph, text selection, focus outlines and the history bar chart. Paired with `on-accent` for text on it.

### Neutral
- **Paper** (`bg`, `surface`): the ground and panel bodies. Both pure white in light; in dark the ground is #1a1d23 and panel bodies lift one step to #1f2229.
- **Bench Gray** (`panel` / `panel-dark`): panel header bars, drawer footers, keycaps, hover fills on secondary and ghost buttons, the palette footer.
- **Ground** (`ground` / `ground-dark`): below 1024px only, what the page sheet lies on: the top strip, the bottom tabs and the 4px beside the sheet (#e9ebf0; #0f1115 in dark). Never a fill inside a page.
- **Row Wash** (`row-hover` / `row-hover-dark`): the hover and press fill of a list row that is one target (see Row hover). A step past Bench Gray (#f3f4f7; #282b34 in dark), never framed, so a hovered row never reads as the selected one in a picker (Bench Gray boxed by a Strong Hairline).
- **Ink Text** (`fg` / `fg-dark`): all primary text and row titles.
- **Slate** (`muted` / `muted-dark`): metadata, labels, placeholders, empty-state copy, inactive tabs.
- **Hairline** (`line` / `line-dark`): row separators, panel borders, bar borders.
- **Strong Hairline** (`line-strong` / `line-strong-dark`): control outlines (inputs, secondary buttons, segmented groups, search trigger), drawer edge, the rule between tree levels, dashed not-started tree chips and cells.
- **Scrim** (`scrim` / `scrim-dark`): behind drawers, sheets and the palette.

### State
- **Waiting Yellow** (`need`, text `need-fg`): needs input, waiting sessions, T3 pairing that waits on the user (unpaired, expired). The marker and border are the bright yellow; text uses the darker `need-fg` because the bright yellow fails as text on white.
- **Running Sky** (`run`): launching, running, queued and starting sessions.
- **Review Purple** (`review`) marks tasks awaiting review, their group markers, tree segments and nonzero `n to review` counts. The review policy alone never earns this color.
- **Settle Teal** (`done`) marks a finished run when only execution state is known, including “run finished” in history and notifications and “done” on completed T3 threads.
- **Settled Green** (`ok`): completed tasks and trees, T3 connected. A completed task shows one "completed" chip; its execution chip joins only while execution is active again (launching, running, needs input); a run that ended (failed, interrupted, cancelled) shows in the State summary instead.
- **Fault Red** (`bad`): failed, interrupted, T3 unreachable or rejected, errors, danger buttons.
- **Idle Gray** (`idle`): backlog, cancelled, idle, rolled back.
- **On-state text** (`on-need`, `on-bad`): text on a solid need or bad fill (the corner badge). Ink on yellow in both themes; white on red in light, ink in dark.

### Named Rules
**The State Earns Color Rule.** Hue appears on a state (a chip, a square marker, a stat count, an alert, the needs-input row edge, a run target box that needs input, or the mark's top step while anything needs input) and on harness marks and machine icons. Chrome, navigation, links and primary buttons stay ink.

**Machine icons.** A machine is told apart by its icon: the shape says what it is, the color says which one. The color is in the icon and nothing else; the name, counts, hints, status markers and row backgrounds keep the surrounding ink, so a row holds one small spot of identity color next to its state. Missing machines, ambiguous prose and mixed targets draw the icon in the surrounding ink too.

- **Shape** (`IconMachine`): the operating system's logo when it has one here (macOS, Arch, Debian, Ubuntu, Windows), else the hardware: a laptop, a mini PC for any desktop, a stacked server for servers, virtual machines and containers, and a plain monitor until the machine reports either. Only the named distribution gets its logo; a derivative (Mint, Manjaro) shows its hardware. Two machines on one OS share a shape, so color and name tell them apart. Duotone and square-cornered on a 13 by 12 unit grid at 12px: a 1px edge in the machine's color around a pale inside of the same hue (the surrounding ink at 18% without a color). The edge carries the contrast, so the inside can stay light. The logos take the same edge and inside, never their brand colors; Arch and Debian are redrawn heavier than the official marks, whose thin parts vanish at 12px. One style for every machine; no tile or background behind it.
- **Alignment** (`.machine-icon` in `index.css`): the icon centers on the letters of the name beside it, a third of the way from x-height to cap height, in whole pixels. Centered on the line it sits too high for lowercase names. Show it through `MachineIcon`, next to text of the same size, with no nudge of its own.
- **Color:** each machine has one of twelve persistent presets whose light and dark values follow the active theme (`.machine-*` in `index.css`), the edge at least 3:1 on every ground. The presets vary in lightness as well as hue to help color-blind vision. Some pairs stay close (amber and lime in light), so color is never the only cue: the name always sits beside the icon.
- **State hues:** coral, amber, fern, mint, violet and sky come near Fault Red, Waiting Yellow, Settled Green, Settle Teal, Review Purple and Running Sky. User-approved, for the wider choice: a state is always a square marker, chip or edge with its word, never a machine shape.
- Stage picks both. The machine's owner can change either (see Settings, Connections).

| Preset | Light edge | Light inside | Dark edge | Dark inside |
| --- | --- | --- | --- | --- |
| Berry | `#ea568e` | `#ffd4e0` | `#d9678f` | `#713d4e` |
| Coral | `#ef5a4d` | `#ffd6d0` | `#ff8476` | `#733f38` |
| Copper | `#c66915` | `#ffd9c0` | `#bd8157` | `#6f4425` |
| Amber | `#8d6905` | `#f4dfb4` | `#fbc127` | `#634c17` |
| Lime | `#5c6400` | `#dfe7b9` | `#aab806` | `#4f5420` |
| Fern | `#4f9c54` | `#c9edc9` | `#7fe985` | `#345b35` |
| Mint | `#00876c` | `#b9efdd` | `#86dabf` | `#165d4a` |
| Lagoon | `#0a9aa0` | `#b3eef1` | `#04bdc4` | `#005c60` |
| Sky | `#067cac` | `#c2e7fe` | `#4596c1` | `#1e5673` |
| Denim | `#5186fe` | `#d3e2fe` | `#5a8af5` | `#3b4f79` |
| Violet | `#9c7ade` | `#e5dbff` | `#af93e9` | `#554674` |
| Orchid | `#ba4ab9` | `#f8d4f6` | `#efa1ed` | `#664065` |

**The Two-Token Tone Rule.** Every tone sets a marker/border color and a text color. Borders mix the tone at 45-55% into transparent, fills at 8-13%; chips are the 13% fill alone. Never invent a tone outside the six.

**The One Yellow Edge Rule.** User-approved: a task row in needs input carries a 2px Waiting Yellow left edge and makes its primary action "Open in {harness}". It is the only colored row edge in the system; every other row keeps a transparent 2px edge so titles align. The same edge marks a needs-input toast, an inbox row whose task or session is still waiting, and the Needs input panel while something still waits on the user.

## Typography

**Display Font:** Geist Variable (with ui-sans-serif, system-ui)
**Body Font:** Geist Variable
**Label/Mono Font:** JetBrains Mono Variable (with ui-monospace)

**Character:** A tight, slightly negative-tracked grotesk for anything a person reads as a sentence or presses, set against a mono that marks everything machine-shaped. The split is functional, not decorative: if it came from T3 or a clock, it is mono.

### Hierarchy
Sizes are role tokens (`--fs-*` on `:root`, exposed as `text-label`, `text-meta-sm`, `text-meta`, `text-detail`, `text-small`, `text-ui`, `text-body`, `text-title`, `text-headline`, `text-tab`, `text-input*` utilities). Values below are laptop; below 768px the roles sit one notch under the iOS text styles (body 16px, ui 15px, small 14.5px, detail 13.5px, meta 13px, meta-sm 12px, label 11.5px, label-head 12px, title 18px, headline 26px). The tab label follows the bottom tab bar instead: 12px wherever the bar shows (below 1024px). Never write a raw `text-[Npx]`.

- **Headline** (700, 26px on laptop and phone, 1.25, -0.025em): the page H1 only. Balanced wrapping, breaks long task titles.
- **Title** (600, 16px): drawer and sheet titles.
- **Row Title** (500, 14.5px): task and session titles in rows; no underline on hover, the row washes instead (see Row hover).
- **Body** (400, 14.5px, 1.45, -0.005em): base text. Inputs, selects and textareas use `text-input*` (14px, mono 13px on laptop) and are 16px on phone, never under 16px, so iOS Safari never zooms on focus.
- **Body Small** (400, 13px): alerts, details, empty states, button labels (500).
- **Stat** (700, 16px, tabular): stat strip counts.
- **Label** (JetBrains Mono 400, 11px, 0.12em, uppercase): panel headers (in Ink Text), field labels and section labels (in Slate). Panel header titles (`PanelHeader`, the group fold toggle) and stat strip labels take `text-label-head`: the same 11px on laptop, 12px on phone, louder than field labels (11.5px).
- **Meta** (JetBrains Mono 400, 12px, 1.5 line): row metadata, chips, hints, timestamps. Small counts and panel meta sit at 11.5px (`text-meta-sm`), detail values at 12.5px mono (`text-detail`), read-only prompts at 13px mono with relaxed leading. **Badge** (JetBrains Mono 700, 10px, 16px line, tabular; 11px in a 17px box on phone) is only the corner badge's count.

### Named Rules
**The Mono Is Metadata Rule.** JetBrains Mono for project names, models, times, ids, counts, chips, labels, keycaps; Geist for titles, actions and prose. Counts, times and step numbers use tabular numerals.

**The Meta Below Rule.** A page's context line sits directly below the H1 in 12px mono Slate, led by a bold Ink Text `//`. Nothing sits above a heading: no eyebrow, no kicker.

## Layout

From 1024px a 248px sticky full-height sidebar (Hairline right rule) leads a fluid content column (centered, max 1240px, 24px gutters and top padding). Sidebar, top to bottom: a 48px header row with the mark and wordmark, then the Back and Forward arrows where the host has none (see Back and history list); the Ctrl K search trigger beside a primary New task icon button; the views (Dashboard, Tasks, Trees, Schedules: 16px icon (inbox, the task glyph, network, calendar-clock) and Geist label, 32px rows); the project scope list (see Project scope); then a 48px bottom row (plus the bottom safe-area inset) under a hairline: the settings menu's cog (see Settings menu) and, at the right end, the notifications bell. The content column has no bar of its own: the page starts at the top with its title, and its location rides in the meta line (see Page location). The current view and the unfiltered All projects row take a Bench Gray fill at the control radius, with no outline and no side bar. Dashboard carries the count of the scope's Dashboard rows (a tree counts once, no backlog), in the same neutral style as the project counts, on the same right edge so it shares the project counts' column. Below 1024px the page is a sheet on Ground (`components/PhoneShell.tsx`): a fixed 52px top strip on Ground, the page sheet (4px from each side, 16px corners, a Strong Hairline edge), and a 64px five-cell bottom tab bar on Ground. The strip names the tab page (16px icon, Geist 600), or holds Back with the name of the page behind away from the tabs (the page's tab when nothing is behind), then the unboxed search and bell and an Ink create button (40px controls on phone, 44px hit area, 18px icons): New task, or New schedule on Schedules. The document itself scrolls, so pull to reload, the status bar tap and sticky rows work; the sheet's edge is a fixed frame drawn over it (`PhoneSheetFrame`), never a nested scroller. The tabs are Dashboard, Tasks, Trees, Schedules and More, each a 24px icon over a 12px Geist 500 label; the current one fills Paper ringed by a Hairline, a square yellow marker sits on Dashboard when anything needs input and a square in the status tone on More while a connection needs attention (see Navigation). Page content takes 16px side padding on phone (24px from 768px). On phone a page's own panels run to the sheet's sides with no side border or corners, their rows on the page's text line, and stacked ones (`panel-stack`) share one hairline instead of a 14px gap; panels inside panels and sheets stay boxed.

The sidebar defaults to 248px. Drag its right rule between 208px and 440px, with a lower maximum on smaller windows to preserve room for the page. The rule highlights in Ink on hover, keyboard focus and drag. Arrow keys move it in 16px steps, Home and End go to the bounds, and double-click restores the default. The settings popover offers Narrower, Wider and Reset under Sidebar width. Stage saves the chosen width on the device and restores it after a narrow window temporarily limits it.

### Project scope
One per-device scope (preference storage) filters Dashboard, Tasks, Trees and Schedules; picking a project anywhere else opens the Dashboard. Old `?project=` links set it once. A scope whose project is gone reads as All projects. The list: All projects (Geist), Pinned (when any), Projects (an arrow link to the Projects page) by most recent activity, then the projects with no open work folded under a mono "n quiet projects" disclosure (the selected scope stays listed). Project rows are two lines (48px; 56px on the phone Projects sheet), like a harness's own session list: the mono 12.5px title with its count at the right edge, then the meta line in muted 11.5px mono with the harness marks at the right edge. The meta line names where the project lives: `IconMachine` then the machines of its live workspaces (of its replaced ones when none is live), this machine first then by label, as `studio` or `studio +1` (the full list is its tooltip, and the screen reader hears "on studio, controlbox"); a project with no workspace reads `no workspace` with no glyph. It shows with one machine too, so rows never change shape. Until the groups, connections and machines load, the line holds a skeleton bar. Rename keeps the row's height. The selected project uses solid Ink with inverse text and marks, with a funnel beside its name. All projects becomes Show all projects with a return arrow in the same one-line slot. It clears the filter in place on any of the four list pages. The count is open work as one right-aligned neutral count: a 2ch right-aligned mono Slate number of every open task (needs input, review, ready, failed, running and backlog), so counts line up down the list; above 99 it reads `99+` with the `+` hanging past the slot. Sidebar counts carry no state color or square: needs input surfaces through the brand mark, the bell, the phone Dashboard tab and the Dashboard itself. Rows with no open work (the quiet projects) draw no count. The breakdown (need input, to review, start or retry, running, in backlog) is the count's tooltip and screen-reader text. Same-named projects (ignoring case) get one duplicate hint, only when titles clash: the first factor that is known and different for every copy wins. In order: the machines (no extra text: the meta line already names them), the connection's label (e.g. `worker`; a copy no live connection holds uses its replaced connection's), the harness (no text: the marks already differ), the shortest folder tail that differs (`src/`, then `work/src/`), `no workspace` on the copies no live connection holds (the live copy stays clean), else `#id`. A hint with words joins the meta line after its machines (`studio · work/`), never the title line. The hint joins the row's `…` menu name ("Actions for stage, worker"); on the Projects page its placement line already carries machines, harness labels and the path, so only an `#id` hint adds words there. A project's harnesses (its bindings on live connections, in the server's harness order) sit as an overlapped stack of 12px harness marks at the meta line's right edge, under the count. The marks' tooltip and screen-reader text read "Runs on T3 Code, Codex". Every project row has a `…` icon button (Slate, ink on hover) that opens Open project, Rename and Pin to top (Unpin when pinned). On laptop it lays over the row's marks and count at the right edge, fading in (and them out) on hover, keyboard focus and while its menu is open, so nothing reflows; on touch it follows the row, always shown, after the marks and count. Rename turns the row into a small mono input with Save and Cancel icon buttons; Enter saves, Esc cancels, and the phone sheet stays open. The H1 stays fixed. On filtered pages a funnel and `zero only` replace `//` before the usual summary. The project name and summary truncate independently on one line, with full text on hover. Dashboard, Tasks and Trees keep Project settings in the header. On phone the top-bar picker opens the Projects sheet. On filtered tabs it uses solid Ink and a separate Show all projects close button.

Pages stack: PageHeader (H1, `//` meta line (a static page description, such as Tasks' "Tasks across projects", hides on phone; a scoped project's summary stays), title actions beside the H1, after its last word when it wraps (a ghost rename pencil, a ghost Copy link icon that copies the bare URL, shown in its tooltip, then flag chips), small tools pinned top right of the title block (a More icon; they never wrap under it), actions right-aligned and wrapping under the meta line on phones, 16px below), then panels separated by 14px. The bottom tab pages (Dashboard, Tasks, Trees, Schedules; `PageHeader` `tabRoot`) drop the header below 1024px: the top strip names the page, so the H1 and meta stay only for screen readers (`sr-only`) and actions hide. The first row of the sheet is the project row (48px: folder, "All projects", the open work count, a chevron), which opens the Projects sheet; filtered, it turns solid Ink with a funnel, the project's name, "only" and a clear button. Project settings moves into the Projects sheet (see Navigation), and the strip's create button makes a schedule on Schedules. Detail pages, Projects, Settings and Snippets keep their header. The Dashboard lists, in fixed order: Needs input, Stale claims, Awaiting review, Failed / interrupted, Running, Ready to start, Ready for pickup (empty groups hidden; with none but Running and Ready for pickup, one bordered line above: an ok check, "Nothing needs you." with the sentence "Questions, stale claims, finished runs to review, failures and ready starts land here." and a secondary Browse tasks). Needs input holds an agent's question as it holds a session's. Stale claims (need tone) lists open agent claims quiet past their stale time, read live, each with Release; it is the one group where a tree member gets its own row (it names its tree), and those rows leave Running. Ready to start holds ready work Stage would start (tree roots, members it cannot launch); Ready for pickup (idle tone) holds ready work run by agent, which an agent takes, and a ready tree run by agent; it and Running do not count toward "N need you". A group lists its trees first (the Trees view row: state bar, next step, one action, task count expanding the members), then its tasks outside trees; outside Stale claims a tree member never has its own row, and a tree lists once, under its most pressing step. The group header count is its rows, with "N trees · M tasks" when it has trees. Below them an "In flight" title (Geist 16px semibold, mono Slate "no action needed") heads a two-cell ruled strip (Scheduled · 24h, Backlog, counting tasks outside trees: tone square, bold count, caps label) whose cells open Tasks filtered to that group and to tasks not in a tree. Tasks (Open view) puts a one-row stat strip above its groups in fixed order: Needs input, Awaiting review, Ready to start, Ready for pickup, Failed / interrupted, Running, Backlog, Scheduled, Completed (Scheduled has no stat cell; a stale claim stays under Running with its marker); empty groups are hidden. Every group that lists rows folds from its header: the whole Bench Gray bar toggles (a 12px Slate chevron before the tone marker, Ink on hover, rotated -90° when collapsed, `aria-expanded`); collapsed, the header keeps its title and count and drops its actions. Choices persist per device (preference storage); only Completed starts collapsed. Filtering to a group (`?state=`) always shows its rows. A collapsed Needs input reopens on its own when a task starts needing input (a new task, or a task asking again). Detail pages split at 1024px into a fluid main column and a 340px side column (300px on History).

Rows are grids. Task and tree rows share one set of laptop columns (`ROW_STATE_COLUMNS`, `components/rowGrid.ts`): a fluid title block from the row edge led by the row's kind mark (see The Kind Mark Rule), a state column (200px at md, 240px from lg) holding a task's state chip or a tree's bar and counts, and a right-aligned action column (152px, 176px from lg), so a mixed list keeps one title axis and one state axis. Schedule rows keep their 118px state column. Task and tree rows are three-tier title blocks (what, how it runs or where it sits, then context; see Task row and Tree row), an unfinished task run by agent adds a mono `run by agent` token to its context line (run by Stage, the default, adds none); on phone the title block sits beside one action and the whole row opens its task or tree. Spacing steps are 4, 8, 10, 12, 14, 16, 24px.

### Named Rules
**The Ruled List Rule.** One bordered panel per state or concern, rows separated by hairlines that stop 12px short of the panel's edges (`rowRuleClass`). Never a grid of cards.

**The Drawer Not Modal Rule.** Secondary flows (new task, edit, filters) open in a right drawer, 580px or 680px wide, with Esc, a focus trap and focus restore. Below 1024px the same `Drawer` is a bottom sheet: full width less 4px a side, at most 640px and centered, 16px top corners, a Strong Hairline edge and a 36px grip, as tall as its content up to the top inset (`wide` forms always that tall). `aboveTabs` stands it on the bottom tabs, which stay usable (More and Projects only). A drag down closes it, from its header or from content scrolled to its top; a sheet with text fields drags by its header only, so typing never closes it. The sheet follows the finger and slides out in 180ms (no motion with reduced motion); it never animates in. Closing keeps a New task or New schedule draft however it closes.

**The Go Or Change Rule.** Navigation, a manual state change and an action never look alike. Going somewhere is a link with a trailing arrow (a panel header's mono `Open →`), never a button. A manual state change goes through the State picker: a select-only Combobox showing the current status (tone square, mono label) whose other option is the one allowed move with its consequence right-aligned on the same line ("accept without a run", "clears acceptance"; disabled with "stop execution first" while it runs), confirmed in a drawer. Buttons act: Start, Retry, Open in T3, Edit.

**The One Door Rule.** Show one Open in {harness} or Copy resume command per task and tab. On task detail the Session header owns the destination, in the phone action bar below 768px; there a disabled session action's reason prints as a Slate line under the whole row, so the buttons keep one baseline and equal widths. A list row's secondary Open (task and tree rows) is a small secondary `AppIconButton` with `IconOpen` (arrow out, one glyph for every harness; the run line already names the harness), named and titled "Open in {harness}"; the primary Open on a needs-input row keeps its words. The resume command is a terminal handoff, not a destination: task detail always offers it; task rows, inbox rows and toasts show it only while the session waits on the user there (needs input, and Stage can't answer it on the row), as the resume line: the command in mono Ink (truncated, whole in its tooltip), `on [glyph] <machine>` in the machine color for a remote one, and a ghost copy icon that turns to a check. Never a filled button, and never the command printed beside a button that copies it. Transcript and reply links reuse that destination. Task’s Answer link goes to Session.

**The Safe Area Rule.** The page sets `viewport-fit=cover`, so anything pinned to a screen edge on phone pads itself with `env(safe-area-inset-*)`: the phone top strip (top), bottom tabs, task detail action bar and toasts (bottom), and every drawer sheet and the command palette (header top, footer or body bottom, sides in landscape). From 768px, where a tablet still has a home indicator, the bottom insets stay: the sidebar's bottom row and every drawer's footer or body. Primary actions never sit on the home indicator.

**The Visible Height Rule.** Size the shell in `dvh`, never `vh` or `h-screen`: iPad and Android tablet browsers measure `vh` with their toolbars hidden, which pushes the sidebar's bottom row off screen.

## Elevation & Depth

Flat. Depth comes from tone and line, not shadow: a Bench Gray header bar over a Paper body, hairline borders, a one-step-lighter surface in dark mode, and a scrim behind overlays. The single cast shadow belongs to the command palette, the one centered floating overlay on laptop. Selection and focus use inset bars and rings, never lift.

### Shadow Vocabulary
- **Palette overlay** (`box-shadow: 0 16px 48px rgba(0,0,0,0.28)`): command palette on laptop only.
- **Selected stat bar** (`box-shadow: inset 0 -2px var(--c)`): the active stat strip cell, in its tone.
- **Active row box** (`box-shadow: inset 0 0 0 1px var(--line-strong)`): over a Bench Gray fill, the selected row of a picker list and the highlighted palette, combobox and snippet picker result. Inset, so rows never shift. Sidebar rows take the fill alone; the selected sidebar project uses solid Ink except while renaming, when it takes the fill.
- **Input focus ring** (`box-shadow: 0 0 0 1px var(--accent)`): with an ink border on focused inputs and selects.

### Named Rules
**The Flat Bench Rule.** Surfaces never cast shadows. Only the floating palette may; everything else separates by hairline and bar tint.

## Shapes

Corners follow one scale by role, set by four tokens (`--r-mark`, `--r-control`, `--r-panel`, `--r-sheet`; utilities `rounded-mark`, `rounded-control`, `rounded-panel`, `rounded-sheet`): 4px for marks (chips, corner badges, keycaps, kind marks, checkboxes, inline code, thumbnails, skeleton bars), 6px for controls (buttons, inputs, segmented controls, sub-tabs, sidebar rows, phone tabs, alerts, graph boxes, boxes set inside a panel) 10px for panels (and ruled lists, menus, popovers, toasts, the laptop palette) and 16px for phone sheets (the page sheet and everything that opens from the bottom edge). A panel clips its header bar and rows to its corners; a joined control rounds only its end cells. Surfaces that meet a screen edge (the sidebar, laptop drawers, a bottom sheet's lower edge) stay square there. The busy spinner, state markers and the brand mark are square. Borders are always 1px; the only 2px strokes are the active-tab underline, the stat selection bar, the focus outline and the needs-input row edge. State markers are 6px squares (7px in alerts, 8px on the phone tab); the brand mark is a 16px stepped-bars glyph (see Brand mark). Tree panel cells are bordered boxes; not-started (backlog) members use a dashed border (cells and tree view state chips), the viewed member adds a 1px Ink Text outline offset 1px, the selected tree view row a 1px Ink Text outline inset 2px.

Icons are Lucide (`lucide-react`), sharpened: square caps, miter joins, a constant 1.33px stroke at every size (`absoluteStrokeWidth`), currentColor, 16px by default (12px in chips), so they share one crisp line. All of them come through `packages/app/src/components/icons.tsx`; never import `lucide-react` elsewhere. `IconMachine` (a duotone, square-cornered laptop, mini PC, server or monitor, 12px, drawn there; see Machine icons) marks every machine name the UI prints, prose included (**The Machine Glyph Rule**): `MachineName` (`components/MachineLabel.tsx`) is the icon (`MachineIcon`) in the machine color, centered on the letters, and the name in the surrounding color and font, kept on one line, taking its baseline from the name (an inline flex box otherwise takes it from the glyph's bottom edge, so the name rides high), never a `vertical-align` nudge, used in run lines, headers, pickers (the combobox's `tagIcon` / `detailIcon`), hints, alerts and setup copy ("[glyph] controlbox is offline"); a sentence built as text in `lib/` renders through `MachineText`, which draws each whole-word mention of the machines it is given. Machine lists use `MachinesLabel` (the same text baseline; sidebar project rows, the Projects page placement line, and tree rows, where the machines of the tree's tasks' connections follow the project label and a Slate `·`, ahead of the harness marks: `[glyph] controlbox +1` in mono, full list in its title; with several, the one with the latest task activity is named, then this machine, then label order). `IconProject` (a square-cornered folder, 12px, drawn in `icons.tsx` because Lucide's folder rounds its corners) leads every project name the UI prints (**The Project Glyph Rule**): `ProjectLabel` (`components/ProjectLabel.tsx`) is the glyph and the name in Ink Text, kept on one line, its baseline from the name like `MachineName`, several projects joined by a Slate `, ` (`compact` counts them as `2 projects` with the names in its title), screen readers hearing "Project:". It is the same on task rows, tree rows, tree members and graph boxes, schedule rows, schedule detail's Config, tree detail's Projects, the tree side panel, the Add existing task drawer, notification rows and toasts, and trails (as the trail step's `icon`). It links to the project page wherever a nested link fits (rows, Config, trails), underlined on hover only (see Row hover), and stays plain where the surrounding control is the target (graph boxes, picker rows, the side panel) or no project id is known (notifications). It joins the rest of a meta line with a Slate `·`, never a `/` and never a `Project:` prefix. Sidebar and Projects page project rows are the projects themselves and carry no glyph. Notification rows, toasts and waiting rows put the session's machine and harness mark after the project (see Notifications drawer). Text that cannot hold an icon (tooltips, accessible names, native option and button labels) names the machine in words. Task run lines lead with the machine, where before how: `[glyph] controlbox · [mark] Opus 5.5 · High`. Dashboard is the inbox, Schedules the calendar-clock; the timed-task chip keeps the plain clock. Tasks are `IconTaskKind` and trees `IconTree` everywhere they are named (see The Kind Mark Rule); list-checks (`IconPlan`) is only a harness's plan item in session activity, never a Stage task.

### Named Rules
**The Four Radii Rule.** Only the four radius tokens round a corner (`tests/boundaries.test.mjs` checks it): mark, control, panel or sheet, by what the element is, never by taste. Never a pill or a circle; a state marker is a square.

**The Kind Mark Rule.** Every task and tree row leads line one with its kind mark (`KindMark`, `components/KindMark.tsx`), on laptop and phone: a 16px square holding an 11px glyph. It sits in a leading slot one title line tall (`KindTitleLine`, 6px gap), centered on the title's first line; a wrapped title hangs past the mark, while lines two and three still start at the row edge. Never align it inline with a `vertical-align` nudge: an inline grid takes its baseline from the glyph, not the box. A tree fills the slot in ink (`accent`, glyph in `on-accent`) around `IconTree` (the network, as in the Trees nav); a task outlines it in Strong Hairline around `IconTaskKind` (a square outline with a solid core, drawn in `icons.tsx`), Ink Text glyph. The slot is `role="img"`, named "Tree" or "Task". The same glyphs name the kinds outside rows, bare (no slot), as the network already did: the Tasks and Trees nav and phone tabs (16px, 24px) and the detail trails (12px, leading `task 920`, `tree 12` and the tree step of a task's trail). `IconTaskKind` is drawn per size on a pixel grid (`TASK_GLYPH`: 11, 12, 16, 24px only, so the core lands on whole pixels); add a size there before drawing it anywhere new. The mark also leads the command palette's task and tree results (before the badge, centered on the one-line result) and the title line of every tree graph node and tree list member (`KindTitleLine`, spans throughout so it sits inside a node's button). Kind never takes a hue; the fill weight and the glyph carry it, and the state form (chip vs segmented bar) repeats it in the state column.

## Components

### Primitives
Feature code composes the primitives in `packages/app/src/components/ui/` (re-exported from `packages/app/src/components/ui.tsx`); it never hand-rolls a raw control or a visual recipe: no raw `<button>`, native input, checkbox or radio, popover attribute, `confirm()`, portal, hand-rolled panel header, row, needs-input edge, disclosure chevron, inline error, muted paragraph, elevation shadow or off-scale radius outside `packages/app/src/components/ui/`. Every primitive renders on `/dev/ui` (a hidden, lazy route; not linked).

**Size tokens.** Control and row sizes are CSS variables in `index.css`, swapped at the 768px phone breakpoint, so no feature writes a `h-10 md:h-8` pair:
- `--control-h` 32px (phone 40px; default controls grow an invisible 44px hit area, `hit-y`/`hit-xy`), Tailwind `h-control`/`size-control`: buttons, inputs, pickers, segmented, icon buttons.
- `--control-h-sm` 24px (phone 34px), `h-control-sm`: small buttons and selects.
- `--row-py` 8px (phone 10px), `py-row`: ruled row padding.

**By area** (one file each under `packages/app/src/components/ui/`):
- **button:** `Button` (primary, secondary, ghost, danger; `small`, `busy`), `IconButton` (square, `label` is its accessible name; ghost, secondary, primary), `AppIconButton` (the same square as a native app link), `TextButton` (a title that acts), `PickerButton` (secondary control with a trailing chevron: server and scope pickers, More menus).
- **form:** `Input`, `Textarea`, `Checkbox`, `Radio`, `Field` (label above a control), `FieldGroup` (a fieldset with a Label legend, optional mono meta and hint), `ChoiceRow` (checkbox or radio row with a detail line), `ChoiceList` (ways to do one thing: square radio rows in one ruled box, each a Geist 500 name, a Slate description and mono Slate meta on the right for where it applies; the picked row opens its body under a hairline, 12px inset; a fieldset with a screen-reader legend), `Segmented`, `SwatchPicker` (square color swatches, one pick; the app icon color).
- **combobox:** `Combobox` (see Combobox).
- **layout:** `Panel` and `PanelHeader` (the Bench Gray bar), `PageHeader`, `SectionHeading` (an H2 outside panels with mono meta), `SubHeading` (a Label group heading inside panels and drawers).
- **list:** `RowList` + `Row` (ruled `px-3 py-row` rows; `need` draws the yellow edge, `bare` for rows with their own grid), `rowClass` where the element can't be an `li`, `RowButton`/`rowButtonClass` (whole-row selectable buttons; selected takes the active row box), `rowHoverClass` + `rowTargetClass` + `rowLiftClass` + `rowTipClass` (a list row that is one target, see Row hover), `needEdgeClass`.
- **text:** `Marker` (6px square, 7px `md`), `Meta`, `MetaLine` (present items joined with ` · `), `IdTag` (`#51`), `Hint` (Geist help text; prose is never mono), `RelTime` (relative, exact on hover), `TextLink` (hover, rest, muted, row), `ExternalLink`.
- **feedback:** `Alert`, `ErrorText`, `InlineError` (one red mono line), `Muted`, `EmptyState` (muted line with an optional next-step action; `inset` inside flush panels), `ConfirmInline`.
- **overlay:** `Drawer` and `ModalLayer` (focus trap, scroll lock, Esc, focus returns), `useMenu` + `Menu` + `MenuItem` (native top-layer popover anchored to its trigger: light dismiss, Esc, wrapping arrows, Home and End, first item focused on open, focus back to the trigger; items carry an optional mono `reason` under a disabled label and a red `danger`; `MenuSeparator`; `MenuGroup` heads a setting's choices with its Label, each a `MenuItem checked` (`menuitemradio`, a leading 14px Ink check on the current one, the others keep its space); flips inline near the viewport edge), `usePopover` + `PopoverPanel` (a non-menu panel: status details, server picker), `FloatingPortal`, `KeyHints` (keycap footer), `Highlight` (bold matched text), `rovingIndex`.
- **disclosure:** `DisclosureChevron`, `DisclosureButton`.
- **copy:** `CopyButton` (label reads "Copied" for 1.5s; polite announcement), `CommandBox`, `CommandTabs` (a command that differs by tool, one tab per distinct command or target file, like npm | pnpm | bun in package docs: the CommandBox well under a Paper header of boxed mono Slate tabs, the shown one in Ink Text with a 2px Ink underline, and a small Copy at the right for the shown command; arrows, Home and End move between tabs; tabs scroll sideways on phone; tabs that would show the same command for the same target merge into one tab named for both, tab sets fit each block and do not sync), `useCopy`.
- **loading:** `Skeleton`, `SkeletonBar`, `SkeletonLine`, `SkeletonReveal`, `SkeletonRows`, `QueryState`.
- **tone:** `Chip`, `Kbd`, `toneClass`.

**Confirms.** An irreversible or wide action (delete, disconnect, forget, remove, unbind, dissolve, leave, connect as a new service) confirms in place with `ConfirmInline`: a Waiting Yellow Alert that names what happens, then the confirm button (danger for destructive, primary otherwise) and a ghost Cancel that takes focus so a stray Enter never confirms; its error prints below. Never `window.confirm`, never a modal. The Awaiting review "Complete all" header confirm and a review row's "Starts #12" confirm stay compact in-row variants: confirm, then ghost Cancel.

### Buttons
Compact, flat, and ink-led.
- **Shape:** control radius (6px), 1px border, 32px tall with 12px side padding; small is 24px with 8px padding and 12px labels. On phone (below 768px) default is 40px with 14px padding and small is 32px; default buttons keep a 44px hit area (an invisible `::after`, Apple's 44pt minimum).
- **Primary:** Ink fill and border, `on-accent` text, 500 weight. One per region: New task, Start/Restart, Complete on a review row, Open in {harness} when the task needs input, drawer submit.
- **Hover / Focus:** primary drops to 85% opacity; secondary and ghost fill Bench Gray; 150ms transition; 2px ink focus outline offset 2px. Disabled at 45% opacity. Busy shows a square spinning border.
- **Secondary:** Paper fill, Strong Hairline border, Ink Text. The default.
- **Ghost:** transparent border, Slate text; for close buttons and panel-header actions.
- **Danger:** Paper fill, Fault Red text and 45% red border, 8% red hover fill; only on the button that opens a destructive confirm (Delete, Remove, Disconnect). Delete sits at the far right (an Archive or Unarchive secondary sits just before it).

### Row hover
A list row that opens or selects one thing is one target: task rows, tree rows, schedule rows, project rows, tree members in the tree view's list and boxes in its graph. Its title carries the target (`TextLink variant="row"`, or `rowTargetClass` with `data-row-target` on a member's select button), whose hit area covers the row on every breakpoint, so a click anywhere on the row opens it and Cmd-click, middle-click and the link's context menu work across it.
- **Hover and press:** the row fills with the Row Wash over 150ms (`rowHoverClass`; hover on pointer devices only, the same wash while pressed on touch). The title never underlines. The needs-input edge and the selected outline stay on top of the wash.
- **Focus:** keyboard focus on the target rings the whole row with the 2px Ink focus outline inset 2px, not the title text.
- **Inside the row:** every other link and control (project, tree and chip links, actions, Copy link, the member disclosure, the rename pencil, a resume command's Copy) sits above the target (`rowLiftClass`) and keeps its own hover: links keep their underline, so they read as separate targets. The exception is a project name (`ProjectLabel`): its glyph already marks it as its own target, so it underlines on hover only. Meta with a tooltip (exact times, harness marks, machine lists, cut text, the state bar) sits above it on pointer devices only (`rowTipClass`): its tooltip shows, and a click there does nothing. On touch the whole row stays the tap target.
- **Not here:** text in such a row can't be drag-selected (Copy link copies it). A graph box's control already fills the box, so it takes the wash and ring without the covering hit area, keeping its chip, time and run line tooltips. Whole-row pickers and menus keep `RowButton` (Bench Gray hover, active row box when selected).

### Chips
- **Style:** inline mono label (`text-meta`, 1.5 line, 1px 7px padding) at the mark radius (4px) with no outline: a 13% tone fill and tone text pulled 15% toward Ink, so every tone clears 4.5:1 on its tint. Not-started tree chips add a dashed Strong Hairline border. The `dot` variant prefixes a 6px square marker.
- **Live (running)**. The square fades from 100% opacity to 25% and back over 1.6s with ease-in-out timing. `isLive` follows the Running status, including launches and agent claims. `Chip` and `Marker` use `live-breathe`, and `syncLive` aligns each animation with the document timeline when supported. Reduced motion keeps the square solid. Labels, borders and rows stay still. This applies to task and tree chips, phone state leads, tree panel cells and nonempty Running groups and stats. Other uses of the run tone stay still, including connecting hosts, updating machines, session headers and activity steps.
- **State:** task and session states map onto the six tones; plain chips (Slate tint, Ink Text) carry `manual`, needs and the tree link. Detail page headers never repeat a panel: task detail's header chips are flags only (`archived`, `replaced`), drawn only when one applies; its state lives in the State panel and its model, permission, mode and workspace in Config. Schedule detail's header keeps only its active/paused chip; its config lives in its Config panel. Both Config panels' Harness row names the connection as `ConnectionLabel` (`[mark] T3 · [glyph] controlbox`, the machine shown with one machine too, the connection's label muted after it only when it names neither the harness nor the machine), then its connection's live state chip, in the Settings Connections row's tones and read on its machine (`connected`, `expired`, `unreachable`, `checking`; an offline or outdated worker an idle `offline` / `needs update`; an unset connection an idle `disconnected`), its title the Settings detail line and error; a replaced connection keeps its muted "(replaced)" and no chip. A yellow or red state, or `disconnected`, adds a Geist "Fix in Settings" link under it to Settings Connections.
- **Corner badge** (`CornerBadge`, `.corner-badge`): a count on a square icon button's top-right corner, so the button never widens. 16px tall (min 16px wide, 0 3px padding), straddling the corner by 4px, mono 10px bold tabular, capped at `99+`, a solid fill knocked out from the ground by a 2px ring in the ground's color (`bg`, Ground on the phone strip; a separation, not a cast shadow). Plain fills Ink (`accent` / `on-accent`); need fills Waiting Yellow with `on-need` text; bad fills Fault Red with `on-bad` text. Decorative: the button's accessible name carries the count. Used by the notifications bell and the settings menu's cog.
- **Not a chip:** a role or identity tag beside a row title (`main` or `worker` on Settings Connections machines) is Slate mono `Meta` with no box; boxed beside row buttons it reads as a control.

### Cards / Containers (Panel)
- **Corner Style:** panel radius (10px), clipping the header bar and rows.
- **Background:** Paper body, Bench Gray header bar (min 32px, 4px 12px padding) with an uppercase mono label in Ink Text, mono meta count beside it, actions right.
- **Shadow Strategy:** none (Flat Bench Rule).
- **Border:** 1px Hairline outside, Hairline under the header.
- **Internal Padding:** 12px; flush for row lists.

### Loading (skeleton)
A loading view mirrors the layout it stands in for, so nothing shifts when data lands: rows reuse their real grid (task, schedule, project and tree rows; the task detail header, action row and two columns, State first on phone), and text known before the data (panel titles such as Prompt, State, Tree, Tasks; stat strip and In flight labels; section headings) renders as itself. Only data becomes bars: square Bench Gray blocks (Hairline-dark on a Bench Gray header bar) sized to the text, chip, button or count they replace. Bars pulse; with reduced motion they hold still. The placeholder keeps its space but stays hidden for the first 200ms of a wait, an instant step and not a fade, so a fast load shows only the finished view. One wait is hidden once: a skeleton that takes over from another (startup, then a page's code, then its data) is visible at once and its bars pulse in step (`lib/skeletonClock.ts`). Screen readers hear one "Loading …" status. Stat strip and In flight cells keep their labels and swap the count for a bar (stat cells disabled until counts land); the Dashboard `//` meta line holds its height with a bar. Waiting is never written out ("Loading…", "Checking…") unless the person asked for the check: a line becomes a `SkeletonLine`, a Combobox takes `loading`, a connection state not read yet is a bar where its chip lands, and a Start that only waits for a check is disabled without a printed reason (`launchProblem`). Shared pieces: `SkeletonBar`, `SkeletonLine`, `SkeletonReveal`, `Skeleton`, `SkeletonRows` (the ruled-rows default for `QueryState`) in `packages/app/src/components/ui/loading.tsx`; no raw pulse elsewhere (a test enforces it). Switching a list's filter or project scope keeps the previous rows on screen at 60% opacity (150ms) and busy until the new rows land; only a list's first load shows a skeleton.

### Startup
Opening Stage is one wait on one screen, `BootScreen`: the app's own layout and page as a skeleton (inert, over a platform that never answers), until the first view is decided. The account check, opening a team, the desktop app's connection and a router swap all show it; none has a screen of its own. `index.html` carries the same frames prerendered (`packages/app/boot`), so they paint before the app's code loads, in the device's theme and sidebar width.
- **Which frame:** the device remembers how the last start settled (`stage-boot`): the app frame, with a place for the team switcher and the active project filter when there were any, or the sign-in form with bars for its fields. A first visit and a single-use link show the brand alone. It holds layout facts only, never an account. A session that ended moves once, from the app frame to sign-in.
- **Slow start:** after 2s the page's `//` meta line says what it waits for ("waiting for the server", "starting Stage server"); on phones and on pages outside the tabs the line sits at the bottom of the screen. Nothing moves. Only a failure replaces the skeleton.
- **Lazily loaded pages** (Settings, a tree, a schedule, Snippets, administration) show their own skeleton, with the title and tabs in place (`components/PageSkeletons.tsx`).
- **Settling:** parts that depend on each other land together: sidebar projects with their open work, the Dashboard with its harness notice.

### Inputs / Fields
- **Style:** 32px (40px on phone; small selects 24px, 32px on phone), Paper fill, Strong Hairline border, control radius, 10px padding, 14px text (16px on phone); textareas switch to 13px mono (16px on phone). Selects and comboboxes carry an authored Slate chevron (`.select-chevron`, per-theme `--chevron`). Enabled buttons, selects and labels show a pointer cursor; disabled ones `not-allowed`.
- **Focus:** border and a 1px ring both go Ink.
- **Error / Disabled:** errors render as a red Alert below; disabled at 55% opacity. Labels sit above in the Label style.

### Combobox
Every dropdown is the one `Combobox`; there is no native select (a boundaries test bans `<select>`). At rest it looks like an input: same height (small: 24px, 32px on phone), border, chevron and focus ring. Two variants share the list, rows and keys:
- **Searchable** (lists over 8 options, and every project picker): an input. Focus or click opens the list with the current label selected, so typing replaces it and filters. Matches are case-insensitive substrings, ranked label prefix, label substring, tag, detail; ties keep the list's order. Projects rank title prefix, title substring, path only, with ties and the empty query by recent activity. A pinned first option ("All projects", "Global", "Create new project") leads while the query is empty.
- **Select-only** (8 or fewer, so a phone keyboard never opens for a short list): a button. Click, Enter, Space or ↓ opens; typing jumps to the first label starting with the typed prefix (repeating a letter cycles); Enter or Space selects.
- **Inline** (`inline`, select-only): a box inside a mono meta line, 20px tall, the line's own type. `hover` reads as plain text until its row is hovered or the box has focus, then shows a Hairline box and a chevron (Strong Hairline under the pointer, Ink while open); `boxed` always shows them. `need` marks a box that needs the user's input: a dashed Waiting Yellow border, `need-fg` label and a leading square marker. See Run target boxes.

The list drops under the control (left-aligned, at least 280px, right-aligned when it would overflow), at most 344px tall, and flips above near the bottom of the visible area, including over a phone keyboard. Flat (Strong Hairline, Paper, no shadow); rows show a leading Ink check on the current value, the label at 13px, an optional 1-line mono Slate detail (a project's path), an optional plain chip (archived), an optional mono Slate tag at the end (a model's provider) and an optional decorative icon before the label (a connection's 14px harness mark, also shown in the closed trigger); matched text bold; 44px+ rows on phone. A saved value the harness no longer offers lists as a muted row that arrows skip and clicks ignore. The active row gets the active row box; the laptop footer shows keycaps (↑↓ move, ↵ select, Esc close). An optional footer action sits at that footer's end and alone in a 44px footer on phones: the Connection combobox's "Manage connections", or, when some connections need repair, an idle square marker, mono "2 unavailable" and a Geist "Fix in Settings" link to the first one's row. Enter selects and never submits the form; Esc closes the list (not the drawer) and restores the label, as do Tab and blur. No match shows a muted line ("No matches", "No matching projects").

### Segmented control
Joined mono buttons inside one Strong Hairline border, hairline dividers between options; the pressed option fills Ink. Default is 32px tall overall (40px on phone, options keep a 44px hit area), matching buttons and inputs it sits beside; small (compact controls) is 26px (34px on phone). Used for runtime mode, time window, theme, project sort/archive filter.

### Brand mark
Three stepped square bars, widest at the bottom, on the 16-unit grid; no rounded corners, no circle.
- **Header glyph** (the sidebar, and the account-only page): 16px, bars 3 units tall with 1-unit gaps (x 1/3/5, widths 14/10/6) in `currentColor`: bottom solid, middle at 72%, top step at 44%. While anything needs input the top step fills Waiting Yellow (`need`), 150ms fill transition, none with reduced motion. Followed by the bold `stage` wordmark, 8px gap. Decorative (`aria-hidden`): the sidebar Dashboard count and the phone Dashboard tab marker announce the state. The phone shell shows no mark.
- **Tab favicon:** the server draws `favicon.svg` (idle: full-bleed tile, bars in the tile's foreground, top step at 44%) and `favicon-need.svg` (top step #e3c341) from its app icon; the tab swaps to the need variant while anything needs input. Bars are 2 units tall with 2-unit gaps so they hold at 16px. A badge shows as a 7px square in the bottom-right corner, knocked out of the bars by a 1px tile-colored ring, without letters. On a light tile (Lemon, Paper) the need variant gives way to the ink tile so the yellow reads. The favicon URL carries the icon version (`?v=`), so a change shows at once. Fixed in both themes.
- **App icons:** the server draws every app icon (`server/internal/appicon`, public `/icons/*.png` and `/manifest.webmanifest`) from one choice stored per server (Settings > General > App identity; admins only on a shared server). `logo.svg` stays the geometry source: square tile, bottom bar, middle at 72%, top step (#e3c341 on Ink, where the yellow is brand, not state; the tile's foreground at 44% on dark colors; ink on Lemon and Paper). Styles: **Default** (the Ink tile; on a development server, `stage-dev` or `STAGE_ENV=dev`, Lemon with a DEV badge), **Tile** (a palette color fills the tile), **Badge** (Ink tile plus a 170-unit square badge in the bottom-right, knocked out by a 14-unit tile-colored ring, in the chosen color with its foreground initials; Ink is not offered, an Ink badge would draw on Paper), **Tile + badge** (colored tile, badge inverted: the tile's foreground with tile-colored initials). Initials are 1 to 3 of A-Z and 0-9 in Geist Black (subset, embedded), fitted to 74% of the badge, at most 92 units; blank derives them from the local machine's label (the first letters of two words, a word of up to three characters whole, else its first two). Palette, fixed: Ink #0b0d14, Paper #f1f2f5, Lemon #f8e05e, Cobalt #1d4ed8, Teal #0f766e, Moss #3f6212, Ember #c2410c, Rose #be123c, Violet #6d28d9, Slate #475569. These are identity colors outside app chrome, like harness marks: the app's own UI stays ink. The maskable icon draws the same art at 80% inside the safe zone on a full-bleed tile. The macOS Dock shows the tile in the platform's own shape: inset to Apple's icon grid with rounded corners, flat, no added edge or shadow ([desktop](docs/desktop.md#app-icon)). Everywhere Stage draws the tile itself it stays square. The icon never changes the name.
- **Installed web apps:** The manifest URL and app ID stay fixed. The manifest icons and the page’s Apple touch icon carry the server’s icon version. On a version change the browser host updates the Home Screen name and icon metadata and replaces the manifest link to request a fresh check. The browser controls when the installed icon changes and may require approval.
- **App name:** `Stage` in OS-facing names (the manifest, the Home Screen, tab titles, the desktop window); the in-app wordmark stays the lowercase `stage`. A server may add an optional suffix (Settings > General > App identity; trimmed, at most 32 characters): the manifest `name` and `short_name`, the page's `<title>` and `apple-mobile-web-app-title` (the server writes both into `index.html`, since iOS reads the meta ahead of the manifest) and the desktop window read `Stage · work`, and tabs end with it (`Tasks · Stage · work`), so the page name leads. Blank reads `Stage` everywhere; the desktop window then keeps the app's own name (`Stage`, `Stage Dev`).
- **App identity panel:** Settings > General, after Theme, titled App identity with the meta `this server · every device`. First the App name field: a Bench Gray mono `Stage ·` box joined to a mono input (at most 320px wide, no placeholder, 32 characters at most); while blank a small secondary `Use <machine label>` button follows it (only when the label fits), and the hint reads `Blank reads Stage. …`; with a suffix the hint names the result (`The installed app, desktop window and tabs read Stage · work.`). It saves 450ms after typing stops, on blur or Enter; a failed save keeps the typed text beside its error. Then the icon: left, a Bench Gray preview box: the icon at 96px (app) and 48px (dock), the 16px tab icon idle and with needs input, each over a mono Slate caption. Right: Style (Segmented: Default, Tile, Badge, Tile + badge; `Both` on phone) with a one-line Geist hint, then the color (`SwatchPicker`: 32px square swatches with a 3px inset fill, a check in the swatch's foreground on the picked one, Ink border picked, 35% opacity disabled; labelled Tile color, or Badge color under Badge) and Initials (a 96px mono input, the derived initials as placeholder, hint `Blank uses CO from controlbox.`) for badge styles. Every pick applies at once (no Save): the preview draws the pick before the server answers, initials apply 450ms after typing stops or on blur, and a later pick wins over one in flight. Leaving Default (or badging an Ink tile) moves the color to Cobalt so the change shows. A Slate hint warns that installed web apps may keep their old name and icon. On shared servers it also says the app name, icon and machine name are public. In the web app, **Still seeing the old app icon?** offers the saved 512px PNG for the Mac Dock and explains how to update Safari web apps on Mac, iPhone and iPad and review changes in Chrome. Members of a shared server see it read-only with `Only admins can change the app name and icon.`
- **Raster provenance:** the web app's PNGs and favicons are drawn by the server at request time (no files in `apps/web/public` but `logo.svg`). The desktop icons are generated: Stage from `logo.svg` with `rsvg-convert`, Stage Dev from the server renderer (`server/internal/appicon/cmd/appicon-png -dev`: Lemon with a DEV badge). See [desktop icon generation](docs/desktop.md#app-icon).

### Harness marks
Each harness draws its own mark (`Mark` in its `src/harnesses/<kind>/` registry entry), twice: once as its brand gives it for light backgrounds and once for dark; the theme shows one (`theme-light-only` / `theme-dark-only` in `index.css`). Marks and machine icons identify where work runs.
- **T3 Code:** the "T3" tile, squared: black tile with white letters on light, white tile with black letters on dark.
- **Claude Code:** the Claude spark in #D97757 on both.
- **Codex:** the OpenAI blossom, black on light, white on dark.
- **OpenCode:** its frame mark, #1F1F1F frame over a #D2D2D2 block on light, #EEEEEE over #4B4B4B on dark.
- **Any other harness:** a square terminal prompt in ink (1.33px stroke, square caps) on the 16-unit grid.

Sizes: 12px in mono meta lines and mark rows (sidebar, Projects page, tree rows, palette), 14px on the Session tab, Settings Connections rows and the Connection combobox, 16px leading the Session header. A mark beside its harness's name is decorative; a mark alone carries the name as its title and accessible name. A row of marks (`HarnessMarks`) is an overlapped stack in the server's harness order: each mark after the first tucks 2px under the one before, its covered 3px masked off (`.mark-tucked`) for a 1px gap that reads on any ground, the first in front; deeper overlaps cut the OpenCode frame and the T3 tile's letters past recognition. Past 3 the rest fold into a mono `+n`, and the stack carries one label ("Runs on T3 Code, Codex"). Where marks appear: sidebar project rows, the run line on task rows and tree view rows (before the harness name), the tree view's selected-task panel, Session tab and header, tree rows, Projects page rows, Settings Connections rows (and previous connections, the connection drawer heading), the status list, the New task Connection combobox and Add workspace connection picker, both Config panels, the project Workspaces Harness column, and the command palette's task and project results.

**The Harness Mark Rule.** Every harness name the UI prints leads with its mark, prose included, as the machine glyph leads every machine name: `HarnessLabel` (`components/HarnessMark.tsx`) is the 12px mark (decorative) and the name kept on one line with a 4px gap, in the surrounding color and font, its baseline from the name like `MachineName`, so `T3 · controlbox` shares one baseline with the text around it. A mark stack (`HarnessMarks`) has no text, so a zero-width strut in the surrounding font lends it one and the marks center on the line in prose and baseline rows. A connection is `ConnectionLabel`: `HarnessLabel · MachineName`, then the connection's label in Slate only when it names neither (`distinctLabel` in `lib/projectGroups.ts`; the default label is the machine's name, so it never repeats it). Dense rows (task run lines, tree rows, sidebar, palette, mark stacks) keep the mark alone with the name in its tooltip and accessible name. Text that cannot hold an icon (tooltips, accessible names, button labels such as Open in T3, and `lib/` sentences) names the harness in words.

### OS names
A machine's OS is words in Slate mono `Meta` (Settings Connections machine rows: `worker · Arch Linux`), without a mark: its logo is already the machine's icon (see Machine icons). A Linux distribution without an icon reads `Linux`; another or unknown OS reads `Other OS`, `OS unknown`.

### Navigation

- Laptop (from 1024px): the sidebar's views, Dashboard, Tasks, Trees, Schedules, then the project scope list, with Snippets and Settings in its footer (see Layout).
- Team (Teams v1, only with two or more memberships; personal and single-team accounts see no team UI): a 32px ruled row under the sidebar's mark header (team name in Geist 500, role in mono Slate, an up-down chevron) and, on phone, the same row at the top of the Projects sheet. Both open the Switch team drawer: one ruled list of name and role, the current team in the active row box with a mono `current`. A switch changes only that tab, announces "Switched to {team}" and focuses the new Dashboard heading. Roles read Team Admin and Member everywhere. Before a team mounts, access screens use the same list: Choose a team, Link unavailable, Access ended, No team yet (Account, Instance Admin for instance admins, Sign out), and a held "Switch to {team}?" confirmation for a link from another of the account's teams.
- Administration (Teams v1): Manage team (`/team`, the active team's Team Admins only) and Instance Admin (`/admin`, instance admins, reachable with no team in the account-only shell) are separate destinations with separate links; account-wide controls (reset link, disable) live only under Instance Admin, and profile and password stay in Settings › Account. Each is a `TabNav` page (People | Invitations; Teams | People | Invitations) of flush panels with ruled rows: name or address in Geist 500 wrapping anywhere, role as mono `Meta`, status as a chip, row actions as small secondary buttons that wrap under the row on phone. Role changes, removal, replace and revoke open a `ConfirmInline` under the row (Cancel focused, actions stacked on phone, danger for removal, revoke and self-demotion); removal copy says the account and other memberships are kept. An invite form is the email field, a Role segmented control (Member default; the first Team Admin invitation shows the role as fixed text) and one primary Create invitation; the issued link shows once in the one-time secret box. A direct route the account may not open shows "Access unavailable", a bad Alert and a secondary Go to Dashboard (Back to Stage without a team), and fetches nothing.
- Invitation and setup screens (`/auth/invite`, `/auth/setup`) keep the access frame: a Teams invitation leads with a bordered definition list (Team, Role, For, Expires), then one form for the stage: Create account and join (with a ghost Sign in to accept), Sign in, Accept invitation (with a ghost Not now), or, signed in as another address, a yellow Alert with Sign out and continue. Accepted, it reads "You joined {team}" with a primary Open {team}. A link that no longer works reads "Link unavailable" with who can issue a new one and, for setup and admin recovery, the owner command in a command box.
- Phone and tablet (below 1024px): five equal tabs, Dashboard, Tasks, Trees, Schedules and More, and no side menu. More opens a bottom sheet over the tabs with the settings menu's content at touch sizes (44px rows ending in a chevron, status lines that wrap, a full-width Theme control); its tab is the current one while it is open and closes it again. The project row opens the Projects sheet, also over the tabs: the Team row, then, while a project is scoped, a bordered Project settings row (16px cog, label, chevron) that opens the project page, then the scope list (56px project rows; the Projects arrow opens the Projects page). Any navigation, a pick, a drag down, the scrim and Esc close either. `/more` redirects to Settings.

### Pull to reload
On phones and tablets, in browser and installed PWA, a single-finger downward pull from the document top reloads the current URL when released at 80 CSS pixels. Below that distance it cancels. Controls, focused editors, nested scrollers, drawers and the palette keep their gestures; horizontal intent, multitouch and navigation cancel the pull.

A downward pull moves page content with increasing resistance, bounded below 112px; the 80px trigger reveals 56px of space beneath the header. Header, bottom tabs and fixed task actions stay anchored. A single pointer-transparent Paper/Strong Hairline indicator sits below the active header. Geist copy changes from “Pull to reload” to “Release to reload”, then “Reloading…” with the square busy spinner. On release or cancellation, content settles back over 180ms; the reloading indicator remains visible until navigation completes. State changes announce politely; reduced motion skips the settling animation and keeps the spinner still. Full reload clears unsaved drafts and requires connectivity.

### Stat strip (signature)
One bordered row of state counts that doubles as the Tasks and Trees filter (`?state=`). Each cell shows a square tone marker (only when the count is non-zero; Running's breathes, see Chips), a bold tabular count and a mono label; zero counts go Slate. The selected cell fills its tone at 10% with a 2px inset bottom bar and colors the count. Cells: Needs input, Review, Ready (idle tone: ready work waiting for Start), Pickup (idle tone: ready work run by agent, waiting for an agent), Failed, Running, Backlog (untimed backlog not ready), Completed. Counts follow the Tasks tree filter. Laptop cells sit left with a "click a count to filter" hint right once the strip itself is 1152px wide, and Clear filter in its place while one is on (`clear` from 960px), so neither spills past the strip when the sidebar is wide; phone keeps one row (about 58px): cells sized to their content (count over a 12px short label at full tracking, 14px sides) scroll sideways with no scrollbar, a 28px fade to Paper at the right edge while more cells lie past it, and a selected cell scrolled into view; the phone strip omits Completed (the collapsible group remains available). The last group, Completed (last 7 days), starts collapsed (see Layout for group folding). It lists tasks, newest completion first. The Trees view strip uses the same cells by each tree's next step: Needs input, Review, Ready, Failed, Running, Waiting, Completed (phone omits Completed).

### Tasks view
The place to browse work. Header: New task (laptop; phone uses the top-bar button). Controls row: `Open | Closed | All` segmented left (Closed: archived tasks and members of done or archived trees), `All tasks | Not in a tree` right (`?tree=none`; phone `All | No tree`). Open view: the stat strip, then the state groups listing every task, tree members included (their meta line links the tree). Closed and All views: one Tasks panel. Trees have their own view (`/trees`).

The Awaiting review header carries a ghost "Complete all `n`" from two listed review rows (the listed rows only; the project scope applies). It previews every row, then confirms inline in the header: mono "Complete 6 tasks?", "Starts #12, #13" when auto dependents start, primary Complete, ghost Cancel (wraps on phone). Rows complete in turn, each lingering like a single Complete; blocked or failed ones list above the rows as red mono `#12: reason` lines with a ghost Dismiss.

### Task row (signature)
The whole row opens the task and washes on hover (see Row hover). Laptop, on the shared row columns: a three-line title block from the row edge, each mono line cut at its end, then the state column, then right-aligned small actions. The state column holds the state chip (backlog tree members read `ready` or `blocked`, idle tone) with its status tag under it; while an inline Complete confirm is open it gives way and the confirm spans the state and action columns. Line one: the task kind mark (see The Kind Mark Rule), `#id` and the title. Line two: the project (`ProjectLabel`: glyph and Ink Text name, linked), a Slate `·`, then the run line. Line three, in Slate: the relative time (or the completed meta), the row chip, the flags (provenance, session activity, `review required`, `run by agent`), then the tree, which takes the rest of the width. The run line (`TaskRunLine`) says where and how the task runs. It leads with its connection's machine as `MachineName` (the machine icon in its color and `controlbox` in Ink Text; screen readers hear "on controlbox"), on every task with a known connection, one machine or many, then a Slate `·` and the harness's 12px mark (its name for screen readers and in the tooltip, not printed), the connection's label in Slate only when the machine is unknown and another live connection runs the same harness (a machine runs at most one active connection per harness), then the model and every non-default choice (option values, a boolean as `Worktree on`, permission, mode) in the harness's own labels in Ink Text, separated by a Slate `·`; no chosen model says nothing. Raw ids stand in until the connection's capabilities answer. Its tooltip spells the whole config out with labels ("Claude Code · Model: Opus 5.5 · Reasoning effort: High"). The `replaced` chip follows it on a replaced connection's task. The row chip is inline Ink Text, its icon before it, Strong Hairline underline at rest, linked, in order: `archived`, `tree done` or `tree archived` (the tree icon for the tree ones, linking the tree) on a closed row (Project detail Closed and All views); the start time while timed; "needs #3 #5" while blocked; the schedule; "by agent". On the Dashboard and in Tasks, a tree member's line three ends with its tree: tree icon and title in Ink Text, Strong Hairline underline at rest (Ink on hover), cut by the line, opening the tree with the task selected (`/trees/:id?task=:taskId`); a closed tree's row chip links it instead. Blocked rows get no Start (Start early lives on task detail and the tree view). The task number leads the title as an unlinked mono 12px Slate tabular `#51` (6px gap, never wrapped apart), so needs chips ("needs #55") read against the rows they name; it sits outside the title link so the hover underline stays on the title. A completed row's meta line shows the acceptance time and elapsed run time, for example `completed 3h ago · ran 35m` (exact times on hover; `ran` is omitted until the run span is known). Needs-input rows take the One Yellow Edge; Open in {harness} is the primary action, unless Stage can answer the session's request on the row (see Requests). When the host has nowhere to open the session but it has a resume command (Codex), the row offers a small Copy resume command (`CopyButton`) in that slot, primary while it needs input, secondary otherwise, hidden while confirming or just completed. Last errors print as a truncated red mono line under the title.

Review rows (finished run, not completed) act Complete (primary, one click, empty note), Review (secondary, opens the completion drawer), then the Open icon (secondary). A blocked completion prints its reason as a red Alert under the title. When unclaimed auto dependents would start (tree open), the actions turn into an inline confirm: mono Slate "Starts #12, #13", primary Complete, ghost Cancel. On the Dashboard a completed row lingers in Awaiting review for 6s with an ok `completed` chip and a ghost Undo (reopens) in place of its actions, then moves to Completed; the state change in place is the feedback, no toast; "Completed #12" / "#12 back in review" go to a polite live region. The State panel shows the acceptance timestamp as “Completed”. Evidence shows `Session: <id>` or “No execution reference.” After Branch and Pull request, a report's evidence adds mono lines `Commit: <sha>`, `Reported by: <label> (<harness>)` (linked to the reporter's session URL when it is http(s)) and `Links:` with one `<label>: <url>` line each; only http(s) URLs become links (`ExternalLink`), anything else stays text. An agent-run row's claim line (`AgentRunLine`) reads `agent · <harness> · <name> · +N sessions · reported 12m ago`: the reporter's harness in Ink Text, the name (the reporter's label, else the session title) linked to its session when the reporter's URL is http(s) (a URL with no name links `session`), `+N sessions` only while other sessions are listed, and `no session` only when the claim names no session and no reporter; rows truncate it with the whole line in the tooltip. "Finished elsewhere" takes an optional Commit (mono) beside Pull request. Accepted results use fixed copy for user completion and historical migration. Inferred completion uses the task harness’s descriptor copy, with “Completed automatically when its harness closed the session. This result stays unchanged when execution continues.” as the fallback. Inferred completion metadata uses the descriptor’s `via` label or “via harness”.

Every list (Dashboard, Tasks, Project detail, Completed) uses the same task row; the project always leads line two, scoped or not, so task titles start on the same axis as tree titles beside them.

**Phone task row (below 768px).** Three lines beside one action, 8px top and bottom; a pointer, not a record. Line one: the task kind mark, `#id` and the title on one line, cut with an ellipsis; the title link's hit area covers the row (links and buttons sit above it). Line two, one mono line cut at its end: the state lead (a 7px square marker in the state's tone, hollow with a Strong Hairline outline while not started (backlog, blocked), breathing while running (see Chips), then the state word and its age in the tone's text color, `needs input 7h`, `ready 1h`, `completed 3h ago`; a task blocked on its needs reads `blocked on #3 +1` instead), a state tag when it applies, `private` for private work (ahead of the project, so the cut never hides it), the project (Ink Text), then the tree icon alone for a tree member (linked, the tree's title its tooltip and accessible name). Line three: the run line, as on laptop. The row chip, provenance, session activity, `review required` and `run by agent` wait on task detail. No state chip column, no project line above the title. The one action is the row's primary: Answer (or Allow and Deny, else Open in {harness}) while it needs input, Complete while it waits for review (its confirm takes the full row), Start or Restart, Release on an agent run (not while it needs input), Undo while a completion lingers. A secondary Open in {harness}, Review, the resume line and the claim line wait on task detail. A needs-input row adds a third line, the approval summary or the reply preview, with the action beside it; an agent run's latest note takes that line too. A disabled Start's reason prints as a Slate line under the row, never beside the button.

Closing work: the Dashboard and the Tasks Open view never list closed work (archived tasks, done or archived trees and their members); Tasks Closed and All do. Project detail's Tasks panel header carries a small `Open | Closed | All` segmented control (Closed: done or archived) beside the state select. Task detail's action row ends with Archive (secondary; standalone tasks only, disabled with "Stop the task first" while active) or Unarchive when archived, then Delete (danger, far right) only while the task has never started; an archived task adds a plain `archived` header chip. The palette lists closed tasks and trees too, each with a plain chip (`archived`, `tree done`, `done`).

### Task detail

The shared title, flag chips and needs-input alert sit above **Task** and **{Harness} session**. Task opens at `/tasks/:id` and the current Session at `/tasks/:id/session`. Task holds Stage’s actions, prompt, images and handoffs, accepted results, State, Tree, journal, timeline and Config. The Session tab leads its label with the task's 14px harness mark. Session starts with a ruled header (its title led by the shown attempt's 16px harness mark) containing the harness, attempt, state, reason, session title and ID, session actions and the session details. Requests lead the session content when input is pending, followed by Message, Last word, Recent activity and optional harness sections. Usage sits to the side on laptop; without it the main column takes the full width. Before a session is recorded, show the empty state and launch details. Launch recovery lives on Session.

Phone and tablet use one column, with State ahead of the Task prompt. At 1024px both tabs use a fluid main column and a 340px side column. Below 768px the fixed bar above bottom navigation carries Start/Restart on Task, and Open/Copy resume, Stop and declared actions on Session, as available. Both views keep Answer reachable while the current session needs input.

### Last word
A read-only view of the selected session’s latest assistant reply.
- **Row preview:** needs-input and done rows only (task rows and external session rows). An agent-run row (its claim open or reported, not completed) previews its latest note since the claim instead (`agentRun.lastNote`), in any state, running included: its progress. One line of Geist 13px Slate prose with an ellipsis, full preview in `title`, no marker or label. Laptop: under the meta line in the title column. Phone: needs-input rows and agent runs only, a third line beside the row's action (done rows drop it on phone).
- **Panel:** "Last word" in the Session tab’s main column, with the reply’s relative time (mono, exact time on hover) and Copy in the header. The body renders sanitized markdown (`.prose-reply`): Geist 14.5px at 1.55 leading, 75ch measure, headings at body or title size (never competing with the page H1), square Slate list markers, inline code and code blocks in mono on the Bench Gray panel with hairline borders (code blocks scroll sideways, prose wraps anywhere), hairline tables and rules, and a 1px Strong Hairline quote rule. Raw HTML shows as literal text. A truncated excerpt ends with a hairline-ruled mono footer, "Excerpt. Full reply in {harness}", linking to the session. Hidden until a reply has been read.

### Prompt

First panel in the Task tab’s main column. Preserve mono text, Copy, six-line clamp and Show all / Show less. Launch notes, images and handoff sit below the text. A blank prompt reads "No prompt. Stage sends the title when it starts." and offers no Copy.

### Transcript

Full conversations stay in the harness. Where the harness declares `activity`, Session shows a bounded Recent activity panel. It has a plan checklist, changed files with addition and deletion counts where reported, and ruled feed rows with kind icons, mono previews, status and relative time. Truncation adds “Older activity in {harness}”. “Full transcript in {harness}” reuses the header destination. The current session polls every five seconds while visible and running or waiting for input, and also refreshes when the harness pushes a queue or usage change. A past attempt reads activity once per visit. [Session surface](docs/adr/0014-session-surface.md)

### Alert
Tinted callout: tone border at 50%, tone fill at 9% over surface, a 7px square marker, 13px text, actions right. `need` for waiting-on-you, `bad` for errors.

### Start control and schedules
The task drawer's Start segmented control (Now / Backlog / Repeat for a new task; Backlog only for a new task joining a tree with needs, Now / Backlog for a new tree root (schedules take no tree); hidden when editing; there is no At time (no one-shot starts) and no After task: order lives in trees) decides what the single primary footer button does, and its label follows: "Save & start", "Save to backlog", "Save schedule". Repeat shows a preset segmented control (Hourly, Daily, Weekdays (Mon-Fri on phone), Weekly, Cron) with its minute, time, weekday or raw cron field, a zone select and a Bench Gray mono box with the summary and the next three fires from the server. On phone the segmented controls fill the width in equal cells with short labels.

The drawer's Connection and Workspace fields (`TaskDestination.tsx`) open a new task or schedule on this device's last created destination (preference storage), else the default connection; the `default` chip stays on the default only. A form with a project that connection lacks opens on one that has it and explains in the Connection hint, plain Slate: "No stage workspace on T3 · airbox. Using T3 · controlbox.", gone once a connection is picked. Changing connection reselects the same workspace when the new one lists it; a miss takes the Workspace line: "No matching workspace on controlbox. Choose one." A carried or remembered choice that lands says nothing: the values and the path line are the feedback. While it settles, the Workspace control and its line are bars; "Discovering workspaces…" shows only after Refresh workspaces. No new color or component.

A backlog tree member (or a new task joining a tree from the tree view's Add task, whose drawer opens with a plain Alert "Joins tree X, needing #3. It waits in backlog until its needs are completed.") shows a `TREE START` select: "Inherit (tree: auto)" (names the tree's mode when known), "Auto: starts when its needs are completed", "Manual: reads ready, you start it". Inherit saves as no override.

Schedule rows share the task row grid and open the schedule from anywhere on the row (see Row hover): a plain "repeat" chip (idle "paused" when paused) with the repeat icon, the project (`ProjectLabel`, linked: its own column across projects, above the title on phone, leading the meta line when scoped), title, mono summary, zone and "next in", then Run now and Pause/Resume. The last run is plain meta ("last #131 finished") unless it failed, was interrupted or blocks the next fire: then a "last #208" state chip fills the column before the actions (phone: the state word, tinted, in the meta line), and a blocking run adds a tinted "skips while #208 runs" or "skips until #214 is answered" after "next in" (not while paused). A healthy schedule row carries no state color. A spawned task shows a plain repeat chip linking its schedule. Stage adds a "Scheduled · next 24h" group between Backlog and Completed listing the schedules due in that window, soonest first; it has no stat strip cell. Schedule detail: Run now (primary), Pause, Edit, Delete (danger, inline confirm); Runs in the main column, When / Config / Prompt panels in the side column.

**Review required marker.** A done task not completed whose effective review is required ([ADR 0026](docs/adr/0026-review-policy.md)) adds plain mono Ink Text "review required" (no box, no tone; a tooltip explains) on the line under the title in task rows (Dashboard included) and under the time in state in tree list rows; the "to review" chip keeps the color. A tree that requires review ends its meta line with `· review required`. The setting itself: a "Review" select in the task form and the tree side panel (Inherit naming the tree's value, Agent may complete, Review required; editable in any state), a two-way segmented control "Agent may complete | Review required" ("Agent completes | Review" on phone) beside Auto | Manual in the tree header, and a Review row in task detail's Config panel (` · from tree` when inherited).

### Tree view
`/trees/:id` shows the tree title with its outcome and archive flags, then the project context and tree ID. A ruled strip shows Total tasks, Completed, Running and Pending, including zeroes, above the segmented state bar. Pending includes ready and blocked backlog members. Nonzero Needs input, To review, Failed and Closed counts follow the bar. A compact copy of the four counts, plus a purple `n to review` when nonzero, stays at the top while scrolling in every view, below the phone header. Last activity stays visible. Tree details expands to show projects, levels and creation time, plus the runner and review policy for a finished tree. Copy link sits beside the title, before the outcome and archive flags; a More icon sits at the top right (popover: Rename (inline form above the H1), Add existing task, a Strong Hairline divider, Mark done, Archive tree, Dissolve tree in red, Delete tree in red only when the server permits deletion; Dissolve and Delete open a `ConfirmInline` above the tabs, "Delete this tree and its 4 tasks? None has started. This can't be undone."; Mark done and Archive apply at once and, while a member is launching, running or needs input, sit disabled with a mono Slate reason under the label, "#4 is running"). An open tree has no other header actions. Under the header, the who-runs-it strip holds the run settings: a settings row (label-caps `Who runs it` with Stage | My agent, then `Review` with Agent may complete | Review required, `Optional | Required` on phones, its meaning on hover; phones stack the two as label/control rows), How they differ and Start ready `n` (primary, disabled at 0; "Start ready myself" secondary beside Full brief and Copy for agent when an agent runs it) right of the settings from md and under the path on phones, then a Hairline and the chosen path's steps. Add task (secondary, small; "New task after #4" while a node is selected, opening the New task drawer prefilled with the tree and that need) sits in the `TREE` panel header before List | Graph. A done or archived tree drops the strip, Add task and the structural menu items (and the status it already has); a secondary Reopen (or Unarchive) is its one header action, a mono Slate line under the header reads "Marked done Nov 16. Remaining tasks won't start." (or "Archived Nov 16. ..."), graph rows lose Start and Retry (Open in T3 stays), and the side panel's node controls read only ("Reopen the tree to change needs.", no Remove from tree). The state change in place is the feedback: no toast.

- **Graph list:** the `TREE` panel is one ruled row per member in level order (roots first; a level orders by the mean position of its needs, then id), a Strong Hairline rule between levels. Laptop columns share one subgrid: level (Slate mono `L2`, first row of a level only), state chip (`NodeChip`; ready / blocked idle, dashed while backlog), mono `#id` and the title (Geist 500 14px, truncated; the project (`ProjectLabel`, linked) on its own line beneath the title for every task, including single-project trees and phones, then a Slate `·` and the run line (see Task row)), needs (mono `#3 #5`, a failed need in red with "blocked by failed #5" on hover; `root` for a root), time in state right-aligned (Ink Text mono; Waiting Yellow text while it needs input), then one action: Open in T3 (needs input) > Start (ready; a blocked node's Start arms "Start before #3, #5 complete", which keeps its needs) > Retry (failed) > Open in app. A Paper column header row (Slate Label) tops the list. Rows are at least 52px and grow for wrapped project names. A narrow list (the list's own width, phone or a narrowed list) prints two lines with the action right, centred on both and no level label: `#id` title (truncated, its hit area covering the row), then one mono line cut at its end: the state lead (as on phone task rows: tone marker, hollow while not started, and the time in state, `ready 3h`, `waiting 6m`; `blocked`, `to review` and `completed` say the status instead), `needs #3` while blocked, `review required`, the project only when the tree spans several, then the run line. The claim line waits on the side panel and task detail. A disabled Start's reason prints as a Slate line under the row.
- **Time in state:** "running 18m", "waiting 6m" (needs input), "done 22h ago", "failed 3h ago", "ready 3h", "queued 2d" (blocked or plain backlog). Counted from the task's `stateSince` (latest event into its state); exact time on hover, plus `ran 35m` for done.
- **Row states:** needs input takes the One Yellow Edge (inset, so columns stay aligned); the selected row a 1px Ink Text outline inset 2px. Rows and graph boxes wash on hover (see Row hover).
- **Layout:** a small List | Graph segmented control sits in the `TREE` panel header (List by default; Graph at `?layout=graph`, kept next to `?view=`). Rows and boxes take the Row Wash on hover and press; the title never underlines. The panel meta reads "click a task to edit" (list, laptop), "steps run top to bottom · click a task to edit" (graph, laptop) or "tap a task to open it" (phone, closed trees only: open trees give that room to Add task). On lg+ the title selects the row or box; below lg it opens the task.
- **Graph:** a top-down layered graph in the same level order as the list. Each level is a band with an 88px step gutter: Ink Label `STEP 2`, then a mono line `now` (Sky; any member launching, running, needing input or ready, and the band takes a 5% Sky tint), `done` (every member is completed) or `waits` (Slate), plus `3 parallel` when the level has several members; Hairline between bands. Boxes are 248x80, flat Surface with a Strong Hairline (Sky while running or launching, dashed while backlog, One Yellow Edge while it needs input, the selected box the inset Ink outline). The top row has one specific state chip (`ready` or `queued` for backlog) and a bare elapsed time (mono, Waiting Yellow while it needs input, exact time on hover). The second row has mono `#id` and the title (Geist 500, truncated, full title on hover). The last mono row has the project (`ProjectLabel`, unlinked: the box is the target), a Slate `·`, the harness mark, and the saved model and effort or variant. `Defaults` covers both inherited settings, `Default` covers one, and a known inherited value appears in the tooltip. Unassigned tasks say `No harness yet`. Long project and model names truncate, with full metadata on hover and in the accessible task label. Arrows run from each need's bottom centre to its dependent's top centre: solid Ink 1.5px once the need is completed, dashed Slate while it has not, dashed Red when it failed. Rows centre on the widest level; wider graphs scroll horizontally (phone included). Boxes sit in the DOM in level order, so Tab follows the execution order.
- **Side panel:** lg+ only, 340px, shown only while a node is selected; with nothing selected the `TREE` panel spans the content width. It sticks below the compact counts while the page scrolls, so selecting a row far down the list shows it without moving the page; capped at the window height, its header stays and its body scrolls. A row's title or its Review (which opens the Complete drawer) selects the node. The selected node lives in `?task=` (written with history replace, cleared on close), so task detail's Back to tree returns to it; below lg the row keeps its selected outline. The selected node (`TASK #4` header with a mono `Open →` link to task detail and a ghost close that hides the panel): its title and project, a `STATE` section (the State picker, a Slate line saying what the state means, then the node's one action: Start (primary), Retry or Open in T3), then the Tree node controls (see Tree panel) and Remove from tree.
- **Activity:** the Activity view's `ACTIVITY` panel reads the durable event journal at full content width, newest first, twenty per page with Load older entries. Ruled rows use mono timestamps, immutable entry links, event labels and task/source-session links; moving events link both trees. Task links open task detail even after a member leaves. Truncated entries fetch the full record. A muted history-start notice explains that tree events begin at journal rollout and earlier task history remains on each task.
- **Views:** Tasks | Notes | Activity below the header, Tasks by default, Notes at `?view=notes`, Activity at `?view=activity`. Tasks retains the graph and side panel. Notes and Activity fill the content width. The note draft survives switching tabs.
- **States:** five pulsing skeleton rows while loading; only a deleted or unknown tree is a 404 page ("Tree not found", Back to trees). Empty and dissolved trees retain their archived identity, notes and history. Dissolve detaches tasks, archives the tree, and stays on its page. A completed tree shows the completed chip; a done or archived tree its plain chip. Delete is shown only when server eligibility permits it, including protection for recorded work by departed members.

### Journals
Tree Notes and the task detail main column share one ruled `NOTES` panel. The composer leads with a snippet-aware textarea, an optional category select (Uncategorized, Finding, Decision, Blocker, Outcome) and one primary Append note button. Tree composition defaults to This tree, with current tasks available in a Save note to select; task detail saves to that task. A short hint explains ownership: task notes move with the task, tree notes stay. Closed work accepts notes without reopening or scheduling. Notes are append-only, with a 16 KiB UTF-8 byte limit and an inline byte count. Submission failures preserve the draft and retry key; only success clears it. A task that leaves during composition requires choosing the destination again.

Below the composer, Notes | Events | All defaults to authored notes. A category select (All categories, Finding, Decision, Blocker, Outcome), literal text search and (tree only) task-ID filters apply with Filter; Clear resets them. Entries are newest first, twenty per page, with Load older entries. Each row shows its permanent entry link, timestamp (exact on hover), category or event label, owner, attempt when present, and available source task/session and moved-tree links. Markdown uses the existing sanitized renderer. Previews are bounded to 600 runes; Read full entry fetches the immutable record and Show preview collapses it. Deep links use `?entry=<id>#journal-<id>` (plus `view=notes` on trees) and load that entry even outside the current page or filters.

Loading uses pulsing bars; errors keep the composer mounted and offer Retry. A stale tree cursor explains the membership change and offers Reload entries from the first page. An empty filtered list invites a note or a filter change. The event view identifies the start of tree history. The New task drawer offers Initial note; task editing has no mutable notes field. Schedules keep Notes template, copied into each spawned task as its initial journal note. Duplicates do not copy journal entries.


`/trees` (sidebar Trees under Tasks; a phone tab between Tasks and Schedules; follows the project scope): header with an `Open | Closed | All` segmented control (Closed: done, completed or archived trees). Open view: the Trees stat strip, an Active panel (open trees with work left, Needs input, Review, Ready, Failed, Running, Waiting order, then most recent activity), and a Completed (last 7 days) group, collapsed by default. A stat cell lists only its group. Closed and All: one Trees panel, most recent activity first. Each Tree row's task count (`16 tasks`, first in its compact counts) is its fold toggle: a 12px Slate chevron before it, text and chevron Ink on hover, no fill, the hit area padded past the text so the row keeps its height, `aria-expanded`. It expands the members in place as the tree view's graph list (level order; a member title opens the task). The title aligns with the panel header label. An empty line per view.

### Tree row
A tree in a ruled list (the Trees view, Dashboard groups, Completed). The whole row opens the tree and washes on hover (see Row hover). Laptop, on the shared row columns with the transparent 2px row edge so its title shares the task rows' axis: the tree kind mark (see The Kind Mark Rule) and title (Geist 500 body, linked) with a mono line under it that reads like a task row's line two: its member projects (`ProjectLabel`, each linked: `[glyph] alpha, beta` for several, sorted distinct current-member names by title then id from the summary's `projectRefs`, wrapping anywhere; `No member projects` when empty), a Slate `·`, its members' connections' machines (`IconMachine` then `controlbox` or `controlbox +1` in 12px mono, the machine with the latest task activity named, the full list its title; nothing until connections and machines load), a Slate `·` and their harness marks (12px row, server order), then line three in Slate mono, opening with the times as a task row's line three opens with its time: `active 6m ago` in Ink Text (the list's sort key), `created Nov 14` (the tree's age), exact times on hover, then the tree meta parts less the project count, which line two already names (`run by Stage`; `treeRowMetaParts`), then `private` for private work (its tooltip as on task rows). A `completed 3h ago` chip with `Completed <date time>` on hover follows the title; a plain `done · ...` or `archived` chip, closed time on hover, once closed, whose only action is a secondary Open. Then the state column and the action column. The state column shows the segmented bar above four wrapping counts: total tasks (the member disclosure), completed, running and pending. A purple `n to review` follows those counts whenever any member awaits review, even when another step takes priority. A separate line shows remaining next steps and any closed count. Action: View tasks (primary, opens the tree) when a member needs input, "Start ready n" (primary small, starts every ready member) when any is ready, else a secondary Open. Phone (below 768px): the tree kind mark and title on one line (cut with an ellipsis, its hit area covering the row), then `private` in Slate for private work (ahead of the project, with its tooltip, as on a phone task row), the project (`ProjectLabel` `compact`: the one project linked, else `[glyph] 2 projects`), a Slate `·`, machines and harness marks, and next step or tree outcome. View tasks and Start ready sit beside the title block. The full-width 4px state bar and compact counts sit below it. Counts wrap with their labels. A disabled Start ready's reason prints under the bar.

Segmented state bar: an 8px tall row of square cells with 1px gaps, one cell per member (one stretch per state above 30 members), finished work first: completed (ok), to review (review), running, needs input, failed, ready (idle fill), not-started backlog (hollow, Strong Hairline outline), cancelled (idle at 45%). One `role="img"` label carries the counts ("7 tasks: 1 completed, 1 running, ...").

### Tree panel
A tree member's task detail says where it sits and how to get back, before any action. The meta line reads `// xpop / Ship auth / task 12`, the tree title linked and underlined at rest (Strong Hairline underline, Ink on hover). Between the header (and its flag chips, when any) and the action row sits the tree bar (`nav`, label "Tree"): a 1px Strong Hairline box, no fill, holding the Slate tree icon, the Label `TREE` (laptop only), the tree title (Geist 500, linked), the plain closed chip when done or archived, a mono Slate `task 3 of 5` (`3 of 5` on phone; level order), the mini level view, and a secondary "Back to tree" button (back chevron) far right. The mini level view is one inline run in execution order: each level's cells, a 12px Slate step chevron between levels, wrapping as needed; each cell a 24px (32px on phone) Strong Hairline box with a 6px tone square and mono `#id`, dashed while backlog, linking the task; the viewed task gets the Ink outline. On phone the title takes the first row, cells and the button share the second. The tree title and Back to tree open the tree view with this task selected (`/trees/:id?task=:taskId`).

The side column opens with a `STATE` panel (the State picker and its Slate meaning line; below lg it sits right under the action row instead), then the `TREE` panel, which holds only the shared Tree node controls, each a hairline section with a Label header:
- `NEEDS · n`: one line per need (`#id` title, its chip, a ghost remove while backlog) and a cycle-safe "Add a need…" select; a root says "None. It is a root: it starts when you start it." Outside backlog: "Needs change only while it is in backlog."
- `DEPENDENTS · n`: one line per dependent with its chip ("Nothing runs after it yet." when none), then, while the tree is open, two stacked full-width small secondary buttons, each with a mono Slate caption under it: "New task" (plus icon; "Create a new task that waits for #12.", opens the New task drawer with that need) and "Existing task" (link icon; "Pick one from any project. It moves into this tree and waits for #12.", opens the "Existing task after #12" drawer). Same layout whether or not dependents exist.
- Backlog only: `START MODE` (Inherit / Auto / Manual segmented, mono line naming the tree's mode and what it means).
- Footer: Remove from tree (danger small, inline confirm naming what happens to its dependents).
Lines open the task here (they select the node in the tree view). A task outside any tree gets a `TREE` panel reading "Not in a tree. Add it to one so it can need other tasks, or be needed." with a small "Add to tree" in the header (an archived task reads "Not in a tree. Unarchive it to add it to one." without the button): a drawer with a radio list (New tree first, then active trees with their meta); New tree adds a title (the task's title) and a Stage | Agent run by; the task joins as a root.

### Handoff
A task's handoff lives in its Prompt panel, because it is part of the message sent; one section per need. Backlog with needs (handoff is always on): one mono Slate line under the prompt, "+ on launch: handoff from #4, #5 (final reply, branch, session link)". Launched: one hairline-ruled section per need under the prompt (and images), each with a Label `HANDOFF FROM #4`, mono Slate `sent HH:MM` (exact time on hover), a small "Copy handoff" button right, a mono char-count line, and a collapsed native `<details>` ("Handoff text") opening the block in the same mono pre as the prompt (max 384px, scrolls). A skipped need prints one mono Slate line, "Handoff skipped: <reason>". No color: it is context, not state. The panel's Copy still copies the prompt only. There is no handoff toggle: every task with needs hands off.

### Launch options
Where a session starts is the harness's own launch options (a new worktree, its base ref, its branch), rendered in the task and schedule drawers' Harness group with the rest of the connection's options, by kind and never by name: `choice` a picker, `boolean` a Harness default / On / Off segmented control, `text` an input with the placeholder "Harness default". Each takes the harness's `label`. Choice values use declared labels when available. Harness default clears the override. Off saves an explicit false. An option with `dependsOn` shows only while its dependency holds (T3's Base ref and Branch only with New worktree on), and a hidden one is not saved. Task detail prints the chosen options once in the session panel. Schedule detail prints them in its Config panel. There is no worktree base picker: a dependent never starts from its predecessor's branch; the handoff names that branch. No color: it is config, not state.

### Run target boxes
A backlog task's run line is four independent inline Combobox boxes (`packages/app/src/components/RunTarget.tsx`, logic in `lib/runTarget.ts`), in the line's order: machine, harness (its mark), model, effort. On a row the line's Slate `·` follows the machine. Effort is the model's first declared choice option, under the harness's own label (Effort, Reasoning effort, Variant); a model with none has no effort box. A default model reads a Slate `default model`, a default effort the option's lowercase label. Permission, mode and the launch options stay in the task drawer. Every unstarted task row carries them (task rows, tree members); launched work keeps the plain run line.

Changing a box keeps every other box the new target accepts and clears the rest: a machine without the harness clears the harness, a harness the machine lacks clears the machine, a model the connection lacks clears the model, an effort the model does not take clears the effort. A new connection keeps the same workspace when it lists it (as the task form does), else picks the project's one eligible workspace there (a tree change takes only the latter); with none a workspace box joins the line. Lists say what a pick does (`no Codex`, `not on laptop`, a machine's offline chip). A complete change saves at once and the line offers `undo` for a moment. A cleared box makes the row a draft: the box takes the `need` look (dashed yellow with a need square, named by the box: `model`), nothing saves, Start is disabled with the missing box as its reason (`Choose a model to start`) and `revert` drops the draft. Drafts live for the session, on every row that shows the task. "Harness default" is an ordinary option, so a default is always a choice. Phone: the run line opens a drawer with one field per box.

A tree with unstarted members shows the same boxes, `boxed`, as **Runs on** in the tree's who-runs-it strip (between Who runs it and Review), and as its Trees list row's harness and machine line (`hover`). Each box reads the members' shared value, Slate `mixed` when they differ; model and effort apply only while the members share a harness. A pick sets that one box on every unstarted member through `POST /api/trees/{id}/target`; members it cannot complete become drafts on their rows, and a `need-fg` square and count (`1 needs input · #957`) selects the first (links into the tree from the list).

### Harness group
The task and schedule drawers (`packages/app/src/components/HarnessFields.tsx`, from `TaskForm`) hold one ruled group under the prompt: a Hairline top rule with 12px under it, then a `FieldGroup` legend "Harness · {connection}" (`label-caps`; the connection name carries its machine from two machines up). Its fields come only from the connection's capabilities, in the harness's order: Model, each launch option by kind (see Launch options; a `dependsOn` option only while its dependency holds), Permission, then the mode under the harness's `modeLabel` ("Interaction mode" when absent), each labelled by the harness, two columns from 768px and one on phone. Every picker starts at "Harness default"; a saved choice the harness no longer offers reads "id (unavailable)", disabled, with the harness's reason as the hint. Loading uses the field skeleton. Retry keeps the draft when the read fails. Reset to harness defaults clears overrides without changing other fields. Settings › Connections › Manage › New tasks reuses the same fields, model and its options only, under its own Model sub-section; when the models come from a workspace, a Hint under the fields names it. No new color.

When the harness reports an empty model catalog, keep Model first. Show “Harness default” as a read-only value or keep the saved model in its picker. Place Retry beside the value and the harness’s explanation below it in muted text. Retry checks the current workspace in place, preserving the draft. A default launch remains available. When the models arrive, the usual picker replaces this state.

### Capability list
Settings › Connections › Manage (`packages/app/src/components/ConnectionCapabilities.tsx`), once the connection is set up and after the harness's setup panels: a flush "Capabilities" Panel (meta `declared by {harness}`) listing what the connection declares in its capabilities' `operations`, one ruled line per declared operation in Stage's fixed order: Start tasks, Stop from Stage, Track existing sessions, Prompt images, Answer approvals and questions in Stage, Send follow-ups (one generic map, `OPERATION_LABELS` in `packages/app/src/lib/capabilities.ts`; never per harness). Each line: the label (Geist, Ink when available, Slate when not) and a right mono Slate `available` / `unavailable`; an unavailable one with a reason adds the harness's reason as a small mono Slate line under it. The panel only shows declared operations that gate user controls. It takes no space when none are declared. No chips, markers or new colors: it is a declaration, not a state.

The same drawer's "Workspace inventory" Panel (`ConnectionRows.tsx`, line from `lib/workspaceInventory.ts`) reads the inventory state ("26 workspaces reported.", then mono "Refreshed {time}") with a collapsed "Browse workspaces" list. Its header action is the task form's square secondary Refresh workspaces icon button, small: the busy spinner while it runs and the status line reading "Refreshing workspaces…", disabled only for a retired connection or before the inventory loads; a failure shows as `ErrorText` under the status. No new components or colors.

### Sharing (Teams v1)
Teams servers only (`machine.access` present; personal and legacy rows are unchanged). Settings › Connections reads access in one terse mono Slate meta line under each machine header and each connection name (`lib/sharing.ts`): `owner you · private`, `owner you · shared with team, 2 members`, `owner Dana · shared with you`, `owner Dana · 1 connection shared with you`; a connection reads `via machine`, `this connection only` or both, and the owner's `shared via machine` / `shared with …`. Project workspace rows take the same connection line. Owner-only actions (Share, Rename, Remove, Disconnect, updates, offline guide) hide for grantees; a connection-only recipient sees a read-only machine panel with just its granted connections. Share (ghost button, header and rows; 44px on phone) opens the Share drawer (`components/Sharing.tsx`): a `In {team}.` line, a Segmented Entire team / A member with the member Combobox, a plain explanation of what the grant permits (a machine: every current and future connection and adding connections; a connection: that destination only), then Has access: the owner, direct grants (team first, members by name) and inherited machine grants, each with a mono `via` line and any overlap note (`also covered by Entire team`). Remove access confirms inline with who keeps access; the result is announced. Remove access first reads what revoking would do (#908): while it loads the button shows busy; a failed read keeps the confirm closed and shows a red Alert with Retry ("Nothing changed."). With no affected runs the confirm is as before. With active runs losing access, the confirm adds the line "2 active runs on Codex would lose access." and two square radio rows, **Let runs finish** and **Stop runs**, each with a Slate hint; neither is preselected and Remove access stays disabled until one is chosen. The choice is sent with the impact it saw; when the runs changed meanwhile, the confirm stays open with the current impact, "The active runs changed since you opened this. Choose again." and no choice. Escape cancels and focus returns to the row's Remove access. The announcement covers the revocation, then one line on the runs ("Stop requested for 2 runs; follow them under Active runs."); stop progress lives in Active runs. No new colors: access is metadata, not state.

### Active runs (Teams v1)
The machine owner's runs on their machine (`components/MachineRuns.tsx`, `lib/runs.ts`): under the connection rows of the owner's machine panel in Settings › Connections, after a hairline, a `SubHeading` ACTIVE RUNS with its count, then one ruled row per run. Nothing shows while there are none. A row: the task title as a link when the owner sees the work, else "Private run" in plain Geist 500 (no task, initiator or handle is ever shown for it); a mono Slate meta line `Codex · running · started 12m ago by Bob` (`by …` only for visible work); and, once a stop exists, its mono word at the end (`stop not confirmed`, `stopping`, `stopped`, and `stop failed` / `can't stop` in red). Right: a ghost Stop (44px on phone), "Retry stop" after a refusal, absent while a stop is pending or acknowledged. Stop confirms inline (danger, actions stacked on phone, Cancel focused, Escape cancels, focus back to Stop): "Stop “title”? It ends on your machine; you won't see its session." A pending stop adds a Slate status line saying the machine hasn't confirmed it and may be offline, and that Stage retries; a failed one a red line. The rows refresh every 15s, every 3s while a stop settles. Stop never reads the session or the task.

### Visibility and automation (Teams v1)
Visibility shows only inside an active team (`useActiveTeam()`). Personal mode runs on an implicit team and its records carry `visibility`, but it shows no picker, scope line, `private` mark, join reason or team name (the `lib/visibility.ts` helpers take the team predicate and read nothing without it). Automation pauses show wherever the server reports one. Visibility is metadata, not state: no color, no icon.
- **Choosing it.** New standalone work and New schedule show a `VISIBILITY` Segmented (Team | Private, Team first and default) beside Start (stacked under it on phone, both filling the width), with one plain Slate line under it: "Everyone in {team} can see and edit it." or "Only you and your agents." (`lib/visibility.ts`). Forms that can't choose show the scope as plain text under the same label: an edit (`Private · only you and your agents`, set at creation only), a duplicate (`· copies #12`) and a new tree member (`· from tree X`). Add to tree's New tree shows the Segmented on the root's visibility with the other option disabled and why in the hint; a tree or task of the other visibility stays listed in Add to tree and Add existing task, its radio disabled at 55%, with a wrapped mono reason under its meta (drawer metas wrap rather than truncate, so `private` stays visible) ("Team tree: #14 is private and stays private.").
- **Marking it.** Private work ends its mono meta with the plain word `private` (title "Private: only you and your agents see it"): task and tree rows (laptop and phone), tree meta, schedule rows, palette hints and the detail page's `//` meta line. Team work says nothing.
- **Start access.** A Start, Restart, Start ready or Run now the caller can't use at its destination is disabled with a reason that never names it: "You don't have access to this destination. Ask its owner to share it, or choose another in Edit." (`ACCESS_BLOCK`), "Checking access to this destination…" while unknown. A schedule row's Run now shows it under the button on phone (`BlockedReason showOnPhone`); a task row keeps its existing phone hint line. Task detail keeps the plain `LaunchBlockAlert`; schedule detail shows the same reason as a plain Alert above its actions. A ready task stays ready (an agent can claim it). A refused Start or Run now reads "Start was refused: you no longer have access to this destination. Nothing started." and refreshes access; nothing retries on its own. An edit form whose saved connection the editor can't use shows it disabled with a `no access` chip and the Workspace line "You don't have access to this destination. Saving keeps it; choose one of yours to start it yourself."
- **Automation pause.** `AutomationPauseAlert` (`components/AutomationPause.tsx`) appears only when the server reports a pause, under the manual pause Alert on schedule detail, under the launch Alert on task detail and in the tree side panel's State section: the server's reason in words, then what to do. With Start it is a Waiting Yellow Alert with a small secondary "Review and resume" that opens a `ConfirmInline` ("Resume as you? Future runs start on your access, with the instructions on this page.", primary Resume, ghost Cancel focused; Cancel returns focus to the trigger). Without Start it is plain: "Someone who can use this destination can review and resume it." A refused resume closes the confirm and shows a red Alert ending "Still paused"; the page refreshes. Schedule rows take the idle "paused" chip and a mono `runs paused: access lost` (or `needs confirmation`, `needs authorization`) in the meta line in place of the next run; schedule detail's When panel reads paused.

### Session details
The last block of the Session header (`components/session/SessionDetails.tsx`), under a hairline: a definition grid of every fact the harness reports about the attempt, in its own labels. Slate 12px label over a mono value, no boxes, icons or copy buttons. Two columns on phone; as many 10rem columns as fit on laptop. A value over 22 characters (paths, session IDs) spans two. How the session runs comes first, then launch choices the harness does not report back (a Slate "chosen at launch" under the value), branch, directory and the rest. Unknown values are left out. The title and the full session ID sit above the actions as plain text; one click selects the whole ID.

The Usage side panel (`components/Usage.tsx`) keeps the counts: compact values, the exact number on hover, and one Slate line below for parts of a value (cache read and write under Input, reasoning under Output, the share of the model's window under Context). Context is what the session holds now, not a total. Rows with nothing reported are left out.

### Launch meta line
Before a session is recorded, the Launch details side panel shows the chosen launch model and non-default options in the harness’s labels, or "Harness defaults". The current Session’s header can link to browser address settings where declared.

### Result (Teams v1)
A task's published result (#901, `components/Result.tsx`, `lib/result.ts`), the same in personal mode and inside a team (results are not team UX). On the Task tab a ruled Panel RESULT sits after Prompt and before accepted results, its mono meta `published 25m ago · reported` (`from the harness`, `from its acceptance`). The body is only what was returned: the summary as Markdown (the reply renderer), then under a hairline a Details list of Pull request (`owner/repo#9`, external link), Commit (7-char mono hash with a ghost Copy; the phone's 44px Copy keeps the row's line) and Link/Links (labels as external links). Each field is left out when absent; nothing is filled from a reply. Before the run finishes there is no panel; once it is to review or completed without one, "No result published."; a failed read of the task shows its error and a small Retry instead. The tree side panel adds a RESULT section after State: the same meta, the summary as one plain paragraph clamped to four lines, and the same details. Review, acceptance and State stay separate: published is not accepted. Task rows preview the published summary when there is no reply to show: on Teams, in place of a reply for anyone but the run's initiator.

### Private session (Teams v1)
A run attempt's live session is its initiator's (#900, `lib/liveAccess.ts`). Anyone else opening the Session tab (or a past attempt) gets the Session header with harness, attempt switcher and state only (no session ID, no actions), then one plain Panel: "This live session is private to whoever started the run. Its progress and any published result are on the Task tab." with a Task link. Nothing that reads the session mounts. A needs-input task reads "{Harness} needs input. Waiting on whoever started the run." without Answer, rows and tree nodes offer no Open in {harness} or resume command, the palette's Ctrl+Enter opens nothing, and a session link or chip opens the task (titled `Task #12`). A session link that resolves to nothing reads "This session isn't available to you here." and never echoes the identifier.

### Runs panel

Task run span remains in metadata. Detailed harness runs are opened in the harness.

### Sessions

The Session header’s attempt switcher lists recorded attempts newest first and marks the current one. Past attempts have their own route at `/tasks/:id/session/:attempt` and show a read-only banner, their last observed state, reply, usage, facts, links and activity where available. A pending launch can leave every recorded attempt read-only. Past session references open the recorded attempt. Every harness shows its settings in the same Session details grid (see Session details).

The Recent activity file list shows paths alone when the harness has no change counts.

### Image dropzone

Task and schedule prompts accept pasted screenshots, image drops and Add image. Show the destination's reason when unavailable. Preserve text paste, thumbnails, upload/error states, the 8-image limit and read-only image links on launched tasks.

### Notifications bell
A secondary 32px button (40px on phone, 44px hit area) at the right end of the sidebar bottom row on laptop, and in the phone top strip (after search) with the bell icon. Always square: the unread count rides a corner badge (see Chips), plain, or need-toned when an unread needs-input item is still waiting. Zero unread shows the bell alone.

### Needs input panel

Keep the compact needs-input alert above both tabs, and mark the Session tab with a need-colored square. Task and past attempts offer an **Answer** arrow link to `/tasks/:id/session#requests`. Requests lead the current Session content. Needs-input rows and notifications open `/tasks/:id/session`.

### Requests (answer in Stage)

`packages/app/src/components/Requests.tsx`. The current Session shows requests where its connection offers `respond`. The harness can also answer them.
- **Session tab:** the “Requests” panel (`#requests`, flush, mono `N pending`) leads. Each request is a ruled block: title (body, medium), detail (13px Slate), the preview (command, path, input) in a Bench Gray mono box that wraps, long ones folded to 8 lines with a mono "Show all N lines" disclosure. Approvals: one button per option in the harness's order, the first primary (Allow), the rest secondary (each Always allow names the rule and where it is written; long labels wrap and the button grows); the text option (Deny) opens an inline "Reason for <harness> (optional)" field with Deny (primary) and Cancel. Phone stacks the buttons full width. Questions: one fieldset per question, the header as an inline mono Slate label before the prompt (never above it), square radios or checkboxes (`ChoiceRow`, description under the label, "pick any" meta on multi-select), Other with its input indented to the labels, one primary Send disabled until every question is answered. Once answered the block keeps its preview and shows a mono Slate status line, "Answered · waiting for <harness>" or, when the harness was answered first (404), "Already answered in <harness> or expired"; errors use the bad Alert. Answers are guarded by the task's state revision (first answer wins): one that lost (409 `already_answered`) keeps its controls and draft and prints the same mono Slate status line under them, "Already answered, in Stage or in the harness.", while the task refetches.
- **Rows:** a needs-input task row or inbox row with exactly one pending approval prints a one-line mono Ink summary under its title ("Run a command · touch a && echo b", truncated, full text in `title`) and takes small Allow (primary) and Deny (ghost, no reason) in its actions; a question or several requests show a small primary "Answer" ("Answer 2") link to `/tasks/:id/session#requests`. The session action drops to secondary. Toasts and silent waiting sessions are unchanged.

Approval detail preserves separate lines for the working directory and reason. The mono preview carries the command, changed paths with counts when available, or the requested permission profile. Permission actions state whether they apply to the turn or session.

### Agent view

`packages/app/src/components/session/AgentView.tsx`. An agent-run task's Session tab, its claim open or ended by a report, is labelled **Agent** (the needs-input alert reads "Agent needs input.") and shows the record under its claim, since Stage follows no session for it. A flush **Agent** panel carries the claim line (wrapping), a Slate line saying why there is no session ("Stage launches and watches no session for this task: the agent works wherever it runs and reports here.", or once reported "Reported done by agent 3h ago. Stage followed no session for this run.") and the attempt switcher; while another session is listed on the claim, a ruled **Sessions** list (h3 panel header, mono count) follows: the claimant first, then the attached sessions oldest first, each one mono meta line (harness in Ink Text · name, linked to its session when http(s), else the session id · `claimed|attached <time>` · `agent|you`). No actions. The 340px side column holds **Evidence**: once completed, Details rows Result (`completed · summary by agent`), Branch, Worktree, Pull request (an external link), Commit, Links (`label: url`, linked when http(s)) and Reported by (the reporter, linked when http(s)) and a link to the accepted result on the Task tab; before that "Nothing reported yet…", "Reported done for review…" or "Reported failed." with the reason; a hint closes it, "Stage records what the agent reports and verifies none of it." While the agent's question pends, the Requests panel leads (`#requests`) with the same question block, its options as radios plus Other, and agent copy in the status lines ("Answered · waiting for the agent", "Already answered or withdrawn by the agent"). **Message** is a three-row field ("Message the agent"; hint "Saved to the task's notes for the agent.", Ctrl / ⌘ Enter · Send) with a primary "Send to agent"; while a question pends it is off and reads "Answer the question above."; a sent message prints `Sent · <time>` in the panel meta; Message shows only while the claim is open. **Timeline** (flush, mono count) lists the agent's notes, its questions and people's messages oldest first as ruled rows: a mono meta line (`agent · finding`, `agent asked`, `you answered`, `you` with relative time) over body text; options as a mono meta line; a pending question reads "Waiting for your answer", a withdrawn one "Withdrawn · the agent reported" or "Withdrawn · the claim was released". Empty: "No notes yet. The agent's progress notes, its questions and your messages land here." Rows and notifications for an agent's question take the Answer link like a session question.

### Hand to agent

`packages/app/src/components/AgentRun.tsx`. A secondary **Hand to agent** sits beside Start on task detail, the tree side panel (small) and the open tree header, on open work an agent could take (backlog, failed, interrupted, cancelled; not agent-run, completed, archived or in a closed tree). It opens a right drawer, "Hand to agent", led by the task (`#12 title`) or tree title. A standalone backlog task run by Stage switches to run by agent as the drawer opens (a Slate hint: "Now run by agent: it waits in Ready for pickup, and Start still works."; a failure shows the error and Try again). A member of a tree run by Stage, or a tree, first shows a plain Alert naming the tree and what switching does ("Stage stops launching its members on its own…") with a primary "Switch tree to agent"; the copies wait until it is switched. A blocked member adds "Waits on #3: an agent can claim it once they are completed in Stage." Two sections follow, each a caps label with its copy button right and a Slate hint: **Pickup text** (the link and the claim, work, report loop in a Bench Gray mono box; "Copy pickup text") and **Full brief** (the server's brief, `GET /api/tasks/:id?brief=1` or the tree brief, in a Bench Gray mono box that scrolls past 18rem, skeleton bars while it loads; "Copy full brief" waits for it). The footer has a ghost Done.

### Session composer

The current Session has a single multiline Message field. A running turn offers **Steer** and **Queue** when declared. An ended turn offers **Send**, including a needs-input turn once Stage knows there are no pending requests it needs to handle. When delivery is unavailable, show the reason and link to the session actions for Open or Copy resume when available.

Ctrl/Cmd+Enter uses the first available delivery in Steer, Queue, Send order. The 32 KiB UTF-8 limit and blank validation disable delivery without clearing text. Drafts survive tab, attempt and state changes. Successful delivery shows “Steered · time”, “Queued · time” or “Sent · time”. A `session_busy` reply displays its reason inline and keeps the draft. A needs-input Send is guarded by the task’s revision, like a request answer.

When the current session declares `queueManage`, a non-empty **Queued messages** list sits directly under the composer. Hairline rules divide text previews in native queue order. Each row shows time and source when reported, with **Steer now** and **Cancel** actions that wrap on phones. Cancel asks for inline confirmation. A promoted message that is still pending shows **Steering** and can be cancelled. Refresh on successful Queue sends and actions and on each change the harness pushes. Poll every five seconds during visible running or needs-input sessions, or every 30 seconds while the harness pushes queue changes over a live stream. When `queueEdit` is declared, **Edit** swaps the row's preview for a textarea with **Discard** and **Save** (Escape discards; Save needs changed, nonblank text within 32 KiB). Edit is disabled with a reason for a shortened preview. When `queueReorder` is declared, ghost chevron icon buttons move a row up or down, disabled at the ends. A move whose neighbor already left shows the conflict reason on the row and refreshes the list; an edit whose message left shows it above the list.

### Checkbox
16px square native checkbox: Strong Hairline border on Paper; checked fills Ink with the authored check in On-Accent; focus-visible adds a 1px Paper gap and 1px Ink ring; disabled at 55%. Used in a ruled list (Settings Notifications events) and as standalone rows ("Complete tasks when settled in T3" / "Complete tasks when archived in OpenCode" under a hairline in the T3 and OpenCode connection cards, mono hint below "Only successful runs. Change the task's state to undo it.", saved at once, optimistic): whole row is the label, 44px tall on phone (32px laptop), Bench Gray hover, checkbox, 6px square state marker, Geist label, mono Slate hint right.

### Settings
Three tabs, each its own route: General (`/settings`, the default), Connections (`/settings/connections`) and Notifications (`/settings/notifications`); old `/settings/machines/:id` links land on Connections. Every tab leads with the same H1 "Settings" and no meta line or header actions, then the tab bar, so the bar holds its place when tabs switch; a tab's own details and actions go below the bar. The tab bar (`TabNav`): boxed mono uppercase cells on a Strong Hairline, the current one in Ink Text with a 2px Ink underline (the active-tab stroke), the rest Slate with a Bench Gray hover. Phone: three equal cells across the width, 44px. Connections carries a 6px square in the status tone while a connection needs attention. The phone menu's cog keeps one Settings link.
- **General** (one column, max 720px): User, Theme, Info. **Info** describes the running Stage from `/api/health` in every host: Details rows Version (`v0.9.4 · 65bac1c · api 7`), Running as (`main`, plus `· per-user service` or `· started from a terminal` in the desktop app), Started, Identity; the desktop app adds Socket (a remote's URL), Desktop app (`Stage 0.9.4`), a small "Copy diagnostics" in the header, and under a hairline the "Run Stage in the background at login" Checkbox row (mono hint "this machine's server", hidden for remote servers and in development) and the "Open the app at login" Checkbox row (mono hint "opens hidden").
- **Agents** (General, panel "Connect your agents to Stage"): a hint ("Agents reach Stage through the CLI and skill, or over MCP. Pick how."), then a `ChoiceList`, CLI + skill picked on every load (not remembered). **CLI + skill** (meta `server · workers`, or `this machine` in the desktop app on its local server): where to run it (`MachineText`), then numbered steps (20px Strong Hairline square, mono number): 1 Install the Stage skill (`CommandBox` and the `-g` / update hint), 2 Add to your agent's global instructions (`CommandTabs`, one tab per instructions file, the same snippet), then the worker hint. **MCP** (meta `any machine`, or the CLI's meta without an HTTP address): `SubHeading` From any machine `HTTP` with `CommandTabs` Claude Code | Codex | URL and the `?profile=runner` hint (shared mode or a desktop deep link: the worker or agent-credential hint instead), then under a hairline On a machine with Stage `stdio` with Claude Code + Codex | OpenCode. The panel ends on the Agents that queue work link.
- **Connections**: leads with a toolbar row under the tabs: a mono Slate summary (`2 machines · 3 connections · synced every 5 min`) left, Sync now (secondary; its result is a plain Alert under the row) and Add machine (primary, the pairing drawer) right, wrapping under the summary on phone. One panel per machine, the main machine first, 14px apart, so a machine and its connections read as header and rows like every other panel. The header bar (Bench Gray) is the machine: name as the panel heading in Geist 600, its presence as a dot state chip (`online` green; offline says for how long, `offline · 12m` grey while under 3 days, `offline · 4d` yellow from 3 days, `not connected yet` yellow for a worker that joined but never connected; `Negotiating` grey; `needs update` red; tooltip: the exact last-seen time), `main` or `worker` as Slate mono `Meta`, the OS, the mono version; right: the mono count of its connected rows (`1 connection`), Rename (ghost) and Remove (danger, workers only). On phone the actions wrap to a line under the name with the count at its end. A worker on another API version adds a mono hint under its header. Its connections are the panel's rows, at the panel's 12px inset, one line each and never expanding, columns aligned across rows (name up to 12rem, an 8rem state column, the where-line, actions): harness name in Geist 500, a plain `default` chip on the default connection, a truncated mono Slate where-line (T3: `controlbox · v0.1.9 · token expires in 17d`; OpenCode: `127.0.0.1:4096 · local service`; Codex: `codex-cli 0.171.0 · dee@example.com`), the state chip, small Manage and a danger Disconnect (never disabled). Disconnect opens the harness's `ConfirmInline` under the row; once confirmed the row leaves. Manage opens a right drawer, "{harness} on controlbox", holding the harness's setup panels (its entry in the `packages/app/src/harnesses/` slot registry, else the generic schema form); once the connection is set up, a `NEW TASKS` Panel follows its status panel, and the Capabilities panel (see Capability list) closes the drawer: Set as default (secondary; when default, the `default` chip, a hint and a small Clear default), then a ruled Model sub-section (meta `pinned` or `harness default`) with the harness's model and option comboboxes and Pin, or Save pinned and Unpin. Harness-specific new-task settings join this panel. The panel's last row is Add connection (small ghost, plus icon), a `Menu` of the machine's connectable harnesses, connected ones disabled with "already connected"; picking one opens the same drawer. Add connection is disabled while the machine is offline or needs an update, or when every harness is connected, its reason as a Slate hint beside it. No connection reads as a mono hint "No connections. Connect a harness to run tasks here." followed by a small secondary button per connectable harness (Connect T3, Connect OpenCode) that opens its drawer, above the Add connection row. A machine that is off is normal, so its header chip owns the offline state and nothing under it repeats it: its connections on record show no chip, only a mono "waiting for [glyph] studio" where-line; Add connection is disabled with its reason as the button's tooltip only; the update footer reads "Checks when studio is back." Under the header, how to bring it back follows its presence: while away (under 3 days) a muted "New work for studio waits in the backlog and starts when it is back." with the start command and checks folded under "Not coming back?"; from 3 days, "studio hasn't connected in 4 days. If it should be on, start its worker there:", the start command, checks under "Still offline?" and "No longer used? Remove it" (opens the header's remove confirmation); never connected, the start command with "Still offline?" open. A worker's panel closes with its update footer on Bench Gray: a `label-caps` `updates` label, the status marker and line, the Off / Notify / Auto segmented control, Update now and Other version; on phone the line takes its own row. Phone: the whole connection row is a button that opens Manage (Disconnect lives in the drawer). Under the panels, a hint: "Workers run `stage worker` and connect out to the main machine. Harness credentials stay on each machine."
- **Notifications**: the Notifications panel (see Settings notifications), max 720px.

### Settings notifications
One panel, two sections split by a hairline. `EVENTS · all devices`: the global event filter (Needs input, Failed, Ready, Done; Ready in the idle tone, hint "needs are completed, start it"), each toggle saving at once (optimistic; a failed save reverts and shows a red Alert); a muted line explains that unchecked events are dropped, or reads "All events off. Nothing is recorded or pushed." `THIS DEVICE`: per-device enable, test and disable; the header chip shows this device's state. In the browser it is Web Push ("Web Push to this browser for the checked events.", success "Test notification sent."). On desktop the same section, chip and buttons drive native notifications: intro "System notifications from the Stage app for the checked events, when Stage is not in front."; unsupported reads "This system has no notification service Stage can use."; blocked is a plain Alert, "Notifications from Stage are turned off in system settings. Allow them there, then try again.", with small Open System Settings (when the host can open them) and Try again; on adds a ghost "System settings" after Send test and Disable; when the host cannot open its settings, a muted "Allow notifications for Stage in your desktop's settings." follows; success reads "Test notification shown." No new components, tokens or colors.

### Settings menu
The first button of the sidebar bottom row: a secondary 32px square with a 16px cog (on phone the More tab opens the same content, see Navigation). Click toggles a panel (Bench Gray fill on the cog while open; no hover preview); Esc, an outside click, tabbing away or picking a link closes it. The panel opens 4px above the bottom row, its left edge level with the cog, 300px, flat Paper, Strong Hairline, no shadow, in three parts: the links (Settings, Snippets, then Manage team and Instance Admin, or Admin before Teams, for those who administer; 16px icon and Geist label, the current page in Bench Gray), the Status section, and a Bench Gray `label-caps` "Theme" header over a small Theme segmented control (system, light, dark). Further sections (usage stats) join below Status. The cog stays neutral; while a connection has a problem it carries a corner badge with the problem count in the worst tone (red over yellow), from one problem up, and its accessible name and title add the status sentence ("Settings: T3 pairing expired"); otherwise its name is "Settings".

The Status section covers everything Stage depends on: every set-up harness connection on every machine (the main machine and each worker), each read on its own machine. Its sentence: "All connected", the one problem ("OpenCode rejected", "T3 pairing expired"), "n need attention", "Checking", "Connect a harness". A connection counts when set up (its Settings row: T3 with a token, a set URL or a live connection; OpenCode connected to a service); tones follow the Settings chips (yellow: T3 unpaired or expired, OpenCode refused the sign-in or its pairing expired; red: unreachable, rejected the pairing, unavailable, or its status call fails). A worker offline under 3 days is expected: its connections read grey `offline · 12m`, are neither problems nor checking, and with nothing else wrong the sentence reads "controlbox offline" (or "2 machines offline") with no badge. Offline from 3 days makes each of its connections a yellow problem ("controlbox offline for 4d", state `offline · 4d`), as does a worker that never connected ("controlbox's worker never connected"); one that needs an update is a red problem ("controlbox needs an update"; detail: the build it runs). With two or more machines the sentence names the machine ("T3 pairing expired on controlbox"). The section opens with a Bench Gray `label-caps` "Status" header, its item count, and a muted "Connections" link (chevron) to Settings › Connections; then, problems first, one ruled line per item linking to Settings: 6px square, Geist name (in its tone when a problem), mono state right, then mono Slate detail lines (T3: `controlbox · v0.1.9 · URL`, `synced 2m ago · token expires in 17d`; OpenCode: `host:port · sign-in`, `checked 5m ago`) and a red error, 2 lines max. From two machines up each machine gets its own header (its label and count) over its lines. With nothing configured it reads "No harness connected yet". On phone the cog sits in the phone menu's bottom row with the same panel at touch sizes, and the burger carries a square in the status tone only while a problem stands.

### Page location
No content bar: the page title is the first thing in the content column on every breakpoint, except the bottom tab pages below 1024px, where the active tab names the page and the first control leads. A page's trail (`PageHeader` `trail`: project / tree / task n; project / schedule n; project label / tree n; Projects / project n) starts its `//` meta line, earlier steps ink links (underline on hover), joined to the rest of the meta by ` · `. A tree or task step leads with its 12px kind glyph and a project step with the project glyph (`TrailSegment` `icon`, 4px before the label, centered on the line, kept on one line with its first word). A tree's project step links its one project, else reads `2 projects` unlinked.

### Back and history list
Back and forward go through this tab's in-app history only (never to a page before Stage). A browser tab (and a `minimal-ui` window) keeps its own arrows, so the sidebar drops them and the mark stands alone in the header; the desktop app and the installed standalone web app show them. On laptop two ghost 32px arrow buttons (chevron left and right, 16px icons, ink when available, 45% when there is nothing that way) end the sidebar header; right-click or a 500ms press on an arrow opens the history list. On phone a ghost 40px Back with the name of the page behind leads the top strip on every page off the tabs; with nothing behind, a link up to the page's tab stands there. Phones get no forward. The history list is a 256px `Menu` under the arrow: flat Paper, Strong Hairline, no shadow, up to 10 pages nearest first, each a 32px row (44px on phone) with the page kind in mono Slate (`task`, `tree`, `project`, `schedule`) then its name (the page title once visited, else `task 12`), truncated. The same name is the document title, `<name> · Stage` (`Tasks · stage-app · Stage` under a project scope, `Connections · Settings · Stage`; a server's app name suffix ends it, `Tasks · Stage · work`), so the browser's own history list reads the same. Arrow keys move, Enter goes, Esc or an outside click closes and focus returns to the arrow. After a reload the pages before it are unknown: Back still works, forward and the list wait until pages are visited again. The desktop app adds Go > Back and Forward (Cmd+[ and Cmd+] on macOS, Alt+Left and Alt+Right elsewhere) and the mouse side buttons.

### Dashboard connection alerts
Connection recovery appears under the Dashboard's page title without replacing planning, for every harness alike: with no harness set up anywhere, one yellow Alert "Connect a harness to start tasks." (the first words link Settings › Connections); otherwise one compact Alert per status problem (see Settings menu), in its tone (yellow `need`, red `bad`), reading the problem's sentence and "Fix in Settings" (a rest `TextLink`). It reads the settings menu's status data, so it never polls a harness of its own. Pairing and retry live in Settings, the connection destination.

### Connections
The machine owner can expand Appearance beside Rename. It holds two rows of small preset buttons, each with its caps label (beside the row on laptop, above it on phone): **Icon** (Auto, Laptop, Desktop, Server) and **Color** (Auto and the named presets). Every preset shows this machine's icon as it would look, and the picked one has an Ink outline. A muted line under each row says what Auto means: the type it detected, that it has not detected one yet, or the assigned color, plus the other visible machines using the same color. Changes apply on every device and for everyone who sees the machine.

Group connections by machine, one panel each: the header bar is the machine, the rows its connections, the last row Add connection. Each laptop row aligns the state, reason and Manage controls. Below 768px the reason wraps beneath the state. The named setup panels share a state chip, a ruled definition list for facts, a fix with a copyable command, Check again and inline Disconnect confirmation. A machine that is offline shows its last saved facts with an offline label. Declared actions keep their labels, fields and unavailable reasons in the drawer and the row overflow. Previous connections starts collapsed (open when a link targets one of its rows). Each row identifies the connection and machine. A row whose state chip is yellow or red (`expired`, `signed out`, `unreachable`) leads with a primary "Fix" instead of Manage; it opens the same drawer. The toolbar summary adds "· N need attention" in `need-fg`, linked to the first such row (disconnected, failing its live check, or its machine needing an update; an offline machine is not one). A link to a row (`?connection=id`, from the picker footer, this count and launch alerts' Fix in Settings) scrolls it to the middle and outlines it with a 2px inset Ink line until the page is next pressed. Remove connection opens a full-width inline confirmation below the row details, with the actions below the prompt on phones.

### OpenCode setup
The Settings OpenCode connection card; chip `not connected` (idle), `connected` (ok), `unavailable` (bad), `rejected` or `expired` (need, sign-in lost). Not connected with a service on this machine: "OpenCode is running on this machine", mono service and version rows, primary Connect with mono meta "signs in with the service's own password", then an "or another machine" rule. Without one: muted "No OpenCode service on this machine.", "On the machine running OpenCode, run this and paste one link. Links work once and expire in 5 minutes." and an `opencode pair` command box. The one field, "Pairing link or address" (mono), reads back under itself as you type: `pairing link · service host:port · single use, 5 min` with Pair, `address · host:port` with Connect, anything else disables it. An address that needs a password raises a need Alert ("This OpenCode needs a password. Paste a pairing link from `opencode pair`, or enter the service password.") and a Password field with Connect. Connected: ruled mono rows Service (`url · v2.3.0` when the local version is known), Sign-in (`local service`, `paired · renews automatically, expires Nov 26`, `password`, `none`), Checked; muted small notes, one per operation the connection offers (respond: "Permissions and questions of OpenCode sessions can be answered on the task, or in OpenCode. Forms with conditional or external fields are answered in OpenCode."; send: "A follow-up sent while OpenCode works waits for its run to end."), as on the Claude Code card; small Check again and Advanced, Disconnect (danger, right) behind an inline confirm "Disconnect OpenCode? Tasks and history stay. You can connect again any time." Sign-in lost puts a need Alert first: paired "OpenCode at host:port no longer accepts Stage's session. Run `opencode pair` there and paste the new link. Tasks and history are kept." with the link field and Pair again; local "OpenCode changed its password." with Connect local service; password points to Advanced. Advanced is the "OpenCode advanced" drawer (Service URL, Address for other devices, Web client URL, Basic credentials; Cancel / Test and save) and saves only the fields that changed. Connect, Reconnect, a pairing link, an address or the Advanced save that reaches a different (or earlier) service shows the same `ConfirmInline` as the Advanced drawer ("Connect as new service" / "Connect again", Cancel); a pairing link keeps its redeemed token for that confirm.

### Codex setup
The Settings Codex connection card ("Codex connection", the `codex` entry of the `packages/app/src/harnesses/` slot registry, the same Manage drawer); chip `connected` (ok), `not connected` (idle), `signed out` (need), `unreachable` or `not installed` (bad). Ruled facts: the Codex CLI and app server versions, the account (`dee@example.com · plus` for ChatGPT, else the provider: API key, Amazon Bedrock, Google Cloud; "Not signed in" when signed out), `CODEX_HOME /home/u/.codex`, `daemon running · checked 2m ago`. Not connected: the reason as an inline error, then the fix and its command (`codex login`, `codex app-server daemon start`) in a `CommandBox`, then primary Connect (disabled with a muted "Unavailable: reason" where the machine cannot run Codex). Connected: small Check again; Disconnect (danger, right) behind an inline confirm "Disconnect Codex? Tasks and history stay. You can connect again any time. It stays listed as disconnected until you remove it." Under a hairline the "Codex CLI" field (mono, placeholder `codex`, hint "Path to the codex binary. Empty uses codex on PATH.") with Save, sent only on a change, then the "Complete tasks when archived in Codex" toggle. No new components, tokens or colors.

### Project workspaces
Project list rows and picker results share a compact placement line with
the primary workspace, machine, harness, state and extra workspace count. The
project page header's meta line follows its trail with the sidebar's place
instead: every machine its live workspaces are on, each with its icon (`controlbox,
airbox`), its harness marks, and its state chip when it has no live workspace;
the Workspaces panel header carries the count. A connection's label follows its
harness name only when it is neither the harness's nor the machine's name (the
default label is the machine's). Workspaces panel rows: the workspace title only
when the harness names it differently from the project, then `IconMachine` and
the machine, the harness mark and connection name (`#id` when another connection
on that machine shares it) and the text state chip, then the muted mono path with
Copy; Harness actions (ghost, with a disclosure chevron), Move to project and
Separate sit right, and the actions list opens full width under the row. The
placement line leads with the machine glyph (`IconMachine`). Same-named projects tell
themselves apart on that line: its machines, harness labels and the path it adds
for them; only an `#id` hint adds words, at its end (see Project scope). The fields
stack and paths wrap below 768px. Offline locations stay visible. Pickers,
workspace lists and counts omit bindings on retired connections.

Bind workspace opens a Drawer, full screen on phone, with suggestions first,
a repository filter, and links to Stage owners and candidate projects.
Discovery review pairs its attention count with reason-labelled inventory.
Resolve and merge open with a preview step. Focus moves to the plan after
it loads, and a changed confirmation returns to an updated plan. A merge
names the project to keep and the records moving to it. Split identifies
what stays. The project page H1 carries a small ghost pencil that swaps the heading for the title field (Save, Cancel; Enter saves, Esc cancels), and the header's More menu holds Archive or Restore, confirmed inline under the header. Projects list rows open the project from anywhere on the row and wash on hover (see Row hover; not while renaming), and end in the same pencil, revealed on hover or focus and always shown on touch, renaming in place.

Task and schedule forms identify the workspace on the chosen connection.
Primary follows the connection's default. A different selection pins the
workspace and keeps its full path in the field's details. A missing pin shows
its repair in the field. Task detail identifies the assignment recorded at launch.
Picking a connection or workspace never moves the form: square secondary
icon buttons sit right of the Workspace combobox (Refresh workspaces, always
shown, disabled without an active connection, the busy spinner while it
runs; Clear workspace in backlog only, disabled with none picked), and one
line under it is always kept, reading the status, else a bar while the
workspaces or the chosen one's launch support are read, else the path
(mono), else "Choose a workspace before starting this backlog task." in
backlog, else "No connection selected" / "No workspace selected" (Geist, so it
never reads as a path). A final launch refusal still takes its own hint row.
Only a long status may wrap. "Connect a harness in Settings." sits under
Connection when there is none.

### Replaced connections
A connection is one harness instance. When another T3 or OpenCode replaces it,
its tasks keep their last state and read as history:
- **`replaced` chip:** a plain idle-tone chip after the harness name (task rows,
  task detail, tree nodes beside the project), `title` "Ran on T3 'box a', which
  was replaced. Read-only."
- **Task detail:** a plain Alert, "Ran on T3 'box a', which was replaced. Its
  history and result stay here; Stage no longer follows it." Start, Retry and Stop
  stay visible but disabled, with "Its T3 connection was replaced. Duplicate it to
  run again." on hover; Complete, Cancel, Archive and Duplicate still work. No
  Open in T3 / OpenCode link anywhere for such a task.
- **Task form:** pickers list active connections only; a task on a replaced one
  shows a disabled "T3 (replaced)" option so its value still reads.
- **T3 pairing without the t3 CLI** (Settings Pair panel and Dashboard T3
  setup, reason `cli_not_found`): under the muted reason naming the machine,
  a collapsed `DisclosureButton` "Install the t3 CLI". Open, indented to its
  label: "Install it on airbox, then check again.", a `CommandBox` with
  `curl -fsSL https://t3.codes/install.sh | sh`, a Hint "Using the T3 desktop
  app? Settings › About › t3 command › Add to PATH." and a small Check again;
  a hairline closes it above the pairing code field. Once the CLI is found,
  Pair automatically replaces it.
- **Pairing another T3** (Settings or Dashboard pairing controls): a plain Alert
  where the user paired, "Paired. T3 'box a' was replaced; its 4 tasks stay
  read-only. Bind projects to continue."
- **OpenCode address to another service:** Test and save answers with a `ConfirmInline`
  under the form, "http://new:4096 is a different OpenCode service.
  Connect it as a new service? http://oc:4096 becomes read-only: its 3 tasks keep
  their last state and its project bindings need rebinding.", with primary
  "Connect as new service" and ghost Cancel (focused). A replaced service coming
  back reads "… is the OpenCode service Stage used before. Connect it again? Its
  tasks and project bindings come back, and … becomes read-only." with "Connect
  again". Editing an address drops the confirm.
No new components, tokens or colors.

### Notifications drawer
Right drawer (bottom sheet on phone), one row per task or external session across the last 30 days. Current needs-input groups lead in their own ruled panel; other groups sit under Recent · Today / Recent · Yesterday / Earlier (Label on Bench Gray), newest notification first. Compact for scanning: panel headers are 28px and panels sit 8px apart. Each row is two lines (8px vertical padding): a task's number (unlinked mono 12px Slate tabular `#850`, 6px gap, as on task rows) then the title clamped to one line (full title on hover), with the current-state chip right; below, a mono meta line (project as `ProjectLabel`, unlinked; an external session's "external session" in plain words · where · relative time, exact on hover; then `· was <event>` in the event's tone when the state changed or is unavailable; then `· n new` in Ink Text on an unread group of more than one event (a single event's unread square already says it); then an `n updates` disclosure only when the group has more than one event) with the small actions right. Each separator stays on the line of the value it introduces. Where is the session's connection: its machine's icon and label in mono, a Slate `·`, then its harness's 12px mark, on every row whose connection is known (one machine or many; nothing for tree and schedule rows, a task with no session yet, or until connections and machines load); a replaced connection adds an idle `replaced` chip. Its tooltip names harness and machine (`T3 Code on controlbox`); hovering a task's where reads the task, so the tooltip gains its run config in the harness's labels (`T3 Code · Model: Opus 5.5 on controlbox`); phones have no hover and no model. On phone `was <event>` starts its own meta line. Current needs input alone earns the yellow edge and primary Open in T3 action. Chips reuse the shared task-state colours: yellow needs input, sky running/launching, teal done, red failed/interrupted, gray inactive. Unknown current state reads as an `unavailable` chip. A `ready` notification (a task in a tree run by agent whose needs are completed; idle tone) whose task is still in backlog reads as a `ready` chip (not "backlog", and no `was` label) and gets a primary small Start (starts the task; errors show as a red mono line).

Expanding updates reveals a newest-first vertical notification history: hairline connector, square semantic markers, coloured mono event labels, and relative times with exact timestamps on hover. Older updates page within the row; loading uses skeletons and errors offer Retry history. History includes the recorded events (needs input, ready, done, failed). An external session with no project title reads “external session”. The empty inbox reads “No notifications in the last 30 days. Needs input, failed, ready and done events land here.” Expansion survives live state changes. Unread rows show a 6px Ink square before a 600-weight title. Opening the drawer reads nothing: a group is read when its row is opened or acted on (its title, Open in the harness, Start, Answer or an approval), by its Mark read button, or by Mark all read. Rows read this visit stay in the Unread tab, read, until it closes. Load more pages task and session groups after server aggregation. The footer notes when push is off on this device (desktop: "Notifications are off on this device").

### Toast
In-app notification while the app is visible: bottom-right stack, 360px wide on laptop; full width above the bottom tabs on phone. Flat (Strong Hairline border, Paper surface, no shadow), fades in over 150ms (no movement; none with reduced motion). Two lines: the task's number and title (one line, full on hover) with a ghost close, then the event chip, the project (`ProjectLabel`, unlinked), where (as in the drawer) and time, and View and Open in app right (wrapping below on phone) (a ready toast whose task is still in backlog leads with Start). Needs-input toasts take the yellow edge and stay until acted on; the rest (ready, done, failed) dismiss after 8s, paused on hover or focus. At most three; older ones collapse into a mono "+n more · open notifications" strip that opens the drawer. Events that arrived while the app was hidden never toast; the bell count covers them. While the drawer is open, toasts are off.

### Notification ask
`packages/app/src/components/NotifyAsk.tsx`. One card at the bottom of the toast stack (nearest the corner), shown once per device after its first task launch (Start, Start ready, or a new task created to start now) while this device's notifications are off, or on iOS before the Home Screen install. Same shell as a toast (Strong Hairline, Paper, no shadow, 150ms fade, no yellow edge), and it stays until answered: a 14.5px medium line, "Get notified when a task needs input", over mono Slate "This device only. Change it any time in Settings.", then small ghost **Not now** and small primary **Turn on** right. Turn on runs the same enable as Settings (the browser's prompt, or the desktop's first notification); a failure prints a red mono line and the card stays. iOS outside the Home Screen app reads "Add Stage to your Home Screen to get notified" over "iOS shows notifications only from the Home Screen app: Share, then Add to Home Screen." with Not now alone. Either answer, or a successful Turn on, ends it for good on that device; blocked, insecure and unsupported devices never see it.

### Tab title
`(n) ` leads the document title when the current server has n unread notification groups (`(2) Tasks · Stage`), matching the bell.

### Snippet row
On the Snippets page, one panel per scope (Global first, then each project with snippets), with an "Expand all / Collapse all" ghost action in the header. Each row: a 20px `DisclosureChevron` button (`aria-expanded`, rotated -90° when collapsed), the name as Row Title, and a 2-line mono Slate preview. Expanded, the full body prints at 13px mono with whitespace kept, followed by a small Copy button. Edit and Delete sit right on laptop and wrap below on phone.

### Snippet picker
Typing `/` at a word start (or `template:`) in the task prompt, notes opens a list of matching snippets. Matches are global plus the task's project. On laptop it sits under the caret, 360px wide, and flips above near the viewport bottom. On phone it drops 4px under the line holding the `/`, as wide as the field, and never flips: its top stays fixed while the query is typed and moves only with the `/` when the form scrolls, so it reads as attached to the trigger. It aims for 296px (header plus about 4.5 rows, the cut row hinting the list scrolls), capped by the room above the keyboard (tracking `visualViewport`); fewer matches shrink it from the bottom. When the `/` sits too close to the keyboard, the form scrolls once on open, only by the missing room and never past the top of the scroll container; it never re-scrolls while filtering. Rows are 44px+ and the 40px header carries a ghost Close button (no Esc on a phone). Flat (Strong Hairline border, Paper, no shadow), a 28px Bench Gray header ("SNIPPETS" Label plus count), rows with the name at 13px, a plain scope chip right and a 1-line mono preview. The active row gets the active row box, and the footer shows keycaps (↑↓ move, ↵ insert, Esc close) on laptop. Enter or Tab inserts the snippet in place of the token and keeps native undo; Esc closes it until the token ends.

### Command palette

Ctrl K lists Stage pages, tasks and projects. Task and tree results lead with their kind mark. Enter opens a task in Stage, Ctrl Enter opens its session in the harness, Alt C copies the task reference. Retain dense keyboard-first rows and existing focus treatment.

### Copy link

Task, tree, schedule and project headers carry Copy link (a ghost link icon, self-describing markdown; a check once copied) joined to URL, as a PageHeader title action beside the H1, after the rename pencil where there is one. Laptop task rows expose Copy link on hover/focus; the palette uses Alt C. Preserve copy feedback and the polite live region. Generated references point to tasks.

### Ref chip

Task references render as compact state/title chips. Historical session references are resolved explicitly: open the owning task when available, otherwise native T3 (remote desktop uses its web URL). Unknown references preserve their original text. Prompts, final replies, journals and handoffs keep this behavior.

### Desktop host
The desktop app renders the same UI; its differences are restrained and live in `packages/app/src/components/Host.tsx` (only when the platform has `host`).
- **Connection screen** (when a start fails before the server first answers, or when it speaks another API): Paper ground, a single 560px column from about 14% of the window height. The static brand glyph and wordmark (top step at 44%, no needs-input state yet), then the PageHeader (H1 names the state, `//` meta line the detail), a flush `STAGE SERVER` Panel (identity as meta; a remote's name with its URL as meta) with three ruled mono step rows (`packages/app/src/components/Steps.tsx`, shared with T3 setup), `service`, `server`, `api`: a 6px square marker in its tone (idle gray waiting, ok green, bad red) or the 8px square run-tone spinner on the active step, the step name in Ink Text and a mono note right (`waiting`, `starting`, `checking`, a version, `not running` in red). Below: the fix as a bad Alert, problems as a ruled list (Geist message over a mono Slate fix), a remedy command in a Bench Gray mono box with a small Copy, one primary action (Start Stage server, Restart Stage server or Retry), and a ghost "Show details" that reveals the `SERVER LOG` Panel (mono pre, scrolls at 288px) and a small "Copy diagnostics". A start shows the startup skeleton (see Startup), never this screen; once a start failed, its retry keeps the screen and its steps. No entrance motion; the spinner stops with reduced motion.
- **Host banner** (after the app first ran on the active server): Alerts stacked at the top of the page column above the PageHeader, 14px above it. Reconnecting is a plain Alert with "Retry now"; stopped, failed or (remote) unreachable is a bad Alert with its primary action and the remedy command as a mono line; a terminal-started server and a server version that differs from the app are plain notes with a ghost Dismiss (skew adds "Restart Stage server"). The app stays mounted underneath so drafts survive.
- **Settings Info lines**: the desktop app's rows and controls in General > Info (see Settings). The Notifications panel's `THIS DEVICE` controls native notifications (see Settings notifications).
- **Settings T3 connection Disconnect**: while T3 is paired (a stored token or a saved admin token), a hairline footer under the Details rows holds a small Disconnect (danger, right). Disconnect confirms with `ConfirmInline`: "Disconnect from tmmacbox? Stage forgets its token, URL, browser URL and admin token and stops syncing. Tasks and bindings stay; pair the same T3 again to resume. The token stays valid in T3 until Dec 17." with Disconnect (danger) and Cancel (ghost, focused) under the copy so it wraps on a phone. Disconnect is never locked. The state change in place is the feedback: the chip turns `unpaired`, the footer leaves, Pair offers pairing, and the Dashboard and top bar treat T3 as not configured.
- **OS notifications and badge**: the resident app shows the checked events as system notifications while Stage is not in front (toasts when it is) and shows the unread notification group count on the Dock or launcher icon; the page draws neither. With more than one server saved, a notification's body starts with the server's name (`Studio: Needs input · stage`) and a click switches to that server first; the badge sums every server.
- **Servers** (`packages/app/src/components/Servers.tsx`, logic in `packages/app/src/lib/host.ts`): server switching is kept in code but not offered in the UI. The app assumes one server, this machine's: no Settings Servers panel, no top-bar server menu, no "Switch server".
- **Remote server**: the connection screen shows steps `server` and `api`, primary Retry (also for `incompatible`: the app cannot restart a remote); `unreachable` reads `unreachable` in red on the server step, and a refused hostname adds the `STAGE_ALLOWED_ORIGINS=<url>` remedy box. Local server controls stay hidden for remote servers. Open in T3 uses remote T3 web URLs; this machine and browsers prefer native T3 links.
- Native menus, window chrome, Cmd or Ctrl accelerators and window persistence belong to the OS; the page draws none of them.

## Do's and Don'ts

### Do:
- **Do** round by role with the three radius tokens: 4px marks, 6px controls, 10px panels.
- **Do** separate rows and regions with 1px Hairline and outline controls with Strong Hairline.
- **Do** reserve hue for states, harness marks and machine icons.
- **Do** draw tones with the two-token pattern: border at 45-55% tone where there is one, fill at 8-13%, text in the tone's text color.
- **Do** place the `//` meta line directly below the H1 in 12px mono Slate with a bold Ink Text `//`.
- **Do** head every panel with the 32px Bench Gray bar and an uppercase 11px mono label at 0.12em.
- **Do** set titles, actions and prose in Geist; set metadata, labels, chips, counts and keycaps in JetBrains Mono with tabular numerals.
- **Do** take icons from Lucide through `icons.tsx`: square caps, miter joins, constant 1.33px stroke, currentColor.
- **Do** open secondary flows in a 580px (or 680px) right drawer that becomes a bottom sheet below 1024px.
- **Do** keep motion to 150ms color, opacity and border transitions on state change (plus the skeleton pulse and the running square's breathe, both still with reduced motion).
- **Do** give needs-input rows (and still-waiting needs-input toasts, inbox rows and the Needs input panel) the 2px Waiting Yellow left edge and a primary Open in {harness}; it is the only colored row edge.
- **Do** build every harness-dependent control, panel and line from what the harness declares (descriptor, operations, launch options, the links and data it reports), in its own words and order; a harness that declares nothing shows nothing ([ADR 0007](docs/adr/0007-harness-boundary.md)).

### Don't:
- **Don't** use a radius outside the three tokens, or round a surface where it meets a screen edge.
- **Don't** give chrome, navigation, links or primary buttons a hue; the accent is ink and inverts per theme.
- **Don't** set text in the bright need yellow; use `need-fg`.
- **Don't** put an eyebrow or kicker above a heading.
- **Don't** use a text glyph as an icon; draw an SVG. Keycap legends inside a Kbd are key names, not icons.
- **Don't** lay lists out as card grids or shadowed tiles; one ruled panel per state.
- **Don't** cast shadows from surfaces; only the floating command palette has one. Toasts stay flat.
- **Don't** use circles or dots as state markers; markers are squares.
- **Don't** add colored left edges to any row other than needs input.
- **Don't** add entrance animations or choreography.
- **Don't** dress it as a neon terminal (glow, green-on-black, scanlines) or as a floating-card SaaS dashboard.
- **Don't** branch a view on a harness name, or offer a session control (worktree, branch, base) Stage would have to compute; those belong to the harness.

Only the All tab ends with a Waiting in {harness} group ("Waiting outside Stage" across several harnesses) for current external sessions with no recorded events, after the notification groups and Load more. It starts folded to its header and session count (such as 14 sessions) each time the inbox opens; the header toggles it. Rows: title and needs-input badge (a session with no title of its own, or only its short id, takes its project or folder), the project or folder beneath only when it differs from the title, followed by where (harness mark and machine, as in the drawer), then the resume line, or a small primary Open in {harness}, or "Answer in {harness}". No unread markers, event times or history controls. They disappear when resolved or replaced by a recorded notification group.
