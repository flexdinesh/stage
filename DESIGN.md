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
  load-low: "#15803d"
  load-medium: "#dcae00"
  load-high: "#d95f0e"
  load-full: "#a51d1d"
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
  load-low-dark: "#3aa665"
  load-medium-dark: "#e3c341"
  load-high-dark: "#e8832f"
  load-full-dark: "#c9353b"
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
    fontSize: "22px"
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

Motion is quiet: 150ms color, opacity and border transitions on state change, a pulsing skeleton while loading (static with reduced motion), a square spinner on busy buttons, the Quarters mark on work running now (see Chips), and no entrance choreography.

**Key Characteristics:**
- One radius scale by role: 4px marks, 6px controls, 10px panels, 16px phone sheets. State markers, spinners and the brand mark stay square.
- 1px hairlines (11% ink) separate rows and regions; 20% ink outlines controls.
- Ink accent that inverts per theme; no Stage brand hue in chrome (the mark's yellow top step is a needs-input marker, not brand color). Harness marks keep their own brand colors.
- Six state tones (need, run, done, ok, bad, idle) drawn as tinted fills, square markers and colored text.
- Uppercase JetBrains Mono panel headers on a light-gray bar.
- Right drawers on laptop and bottom sheets on phone instead of modals; only a destructive confirm, or a Start on a busy machine, is a dialog.

## Colors

An ink-and-paper neutral system with a semantic state palette. Harness marks and machine icons carry identity colors.

### Primary
- **Ink** (`accent` / `accent-dark`): the primary action color. Black (#0b0d14) on white in light mode, near-white (#eef0f5) on deep slate in dark. Fills primary buttons (New task, Start, Open in {harness} on a needs-input row), the selected segmented option, the brand glyph, text selection, focus outlines and the history bar chart. Paired with `on-accent` for text on it.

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
**The State Earns Color Rule.** Hue appears on a state (a chip, a square marker, a stat count, an alert, a needs-input kind mark, the Needs input panel frame and a sticky toast's band, a graph box or run target box that needs input, or the mark's top step while anything needs input), on how much of a machine is used (see Machine load), and on harness marks and machine icons. Chrome, navigation, links and primary buttons stay ink.

**Machine icons.** A machine is told apart by its icon: the shape says what it is, the color says which one. The color is in the icon and nothing else; the name, counts, hints, status markers and row backgrounds keep the surrounding ink, so a row holds one small spot of identity color next to its state. Missing machines, ambiguous prose and mixed targets draw the icon in the surrounding ink too. **Auto** (Stage picks the machine) has its own icon, a computer screen with a smiling face on the same grid, always light grey (`machine-auto`): no machine preset is grey, so it never reads as one of them.

- **Shape** (`IconMachine`): the operating system's logo when it has one here (macOS, Arch, Debian, Ubuntu, Windows), else the hardware: a laptop, a mini PC for any desktop, a stacked server for servers, virtual machines and containers, and a plain monitor until the machine reports either. Only the named distribution gets its logo; a derivative (Mint, Manjaro) shows its hardware. Two machines on one OS share a shape, so color and name tell them apart. Duotone and square-cornered on a 13 by 12 unit grid at 12px: a 1px edge in the machine's color around a pale inside of the same hue (the surrounding ink at 18% without a color). The edge carries the contrast, so the inside can stay light. The logos take the same edge and inside, never their brand colors; Arch and Debian are redrawn heavier than the official marks, whose thin parts vanish at 12px. One style for every machine; no tile or background behind it.
- **Alignment** (`.machine-icon` in `index.css`): the icon centers on the letters of the name beside it, a third of the way from x-height to cap height, in whole pixels. Centered on the line it sits too high for lowercase names. Show it through `MachineIcon`, next to text of the same size, with no nudge of its own.
- **Color:** each machine has one of twelve persistent presets whose light and dark values follow the active theme (`.machine-*` in `index.css`), the edge at least 3:1 on every ground. The presets vary in lightness as well as hue to help color-blind vision. Some pairs stay close (amber and lime in light), so color is never the only cue: the name always sits beside the icon.
- **State hues:** coral, amber, fern, mint, violet and sky come near Fault Red, Waiting Yellow, Settled Green, Settle Teal, Review Purple and Running Sky. User-approved, for the wider choice: a state is always a square marker, chip or edge with its word, never a machine shape.
- Stage picks both. The machine's owner can change either (see Machines).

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

**The Needs Input Mark Rule.** User-approved (replaces the former yellow left edge): no row, toast or panel carries a colored edge or side bar. A task in needs input marks its kind mark Waiting Yellow (`KindMark` `need`: a `need` outline and a 15% need fill around a `need-fg` glyph; see The Kind Mark Rule; on a work row its kind glyph and word turn `need-fg`), keeps its state word or chip, and makes its primary action "Open in {harness}" where the harness runs (The Same Machine Rule). The panel that holds waiting work takes the need frame while it lists any (`Panel` / `PanelHeader` `tone="need"`, `panelFrameClass`): a 70% need hairline, the header on a 14% need tint over a 45% need rule, its title and meta in `need-fg`. That covers the Dashboard, Tasks and Trees Needs input groups (`GroupMeta.waits`), the inbox's Needs input group and its waiting-outside section; rows inside stay plain. A tree graph box that needs input takes a solid need border (as running takes Sky). A needs-input toast leads with a band (see Toast).

**The Folder Tab Rule.** User-approved (replaces the 2px Ink underline): a current tab is never marked by an underline stroke. Tabs sit on a full-width rule; the current one is boxed on its top and sides, takes the ground of what it opens onto (the page for `TabNav`, the command well for `CommandTabs`) and has no rule under it, so it reads as joined to its content. The rest are Slate on the rule.

## Typography

**Display Font:** Geist Variable (with ui-sans-serif, system-ui)
**Body Font:** Geist Variable
**Label/Mono Font:** JetBrains Mono Variable (with ui-monospace)

**Character:** A tight, slightly negative-tracked grotesk for anything a person reads as a sentence or presses, set against a mono that marks everything machine-shaped. The split is functional, not decorative: if it came from T3 or a clock, it is mono.

### Hierarchy
Sizes are role tokens (`--fs-*` on `:root`, exposed as `text-label`, `text-meta-sm`, `text-meta`, `text-detail`, `text-small`, `text-ui`, `text-body`, `text-title`, `text-headline`, `text-tab`, `text-input*` utilities). Values below are laptop; below 768px the roles sit one notch under the iOS text styles (body 16px, ui 15px, small 14.5px, detail 13.5px, meta 13px, meta-sm 12px, label 11.5px, label-head 12px, title 18px, headline 26px). The tab label follows the bottom tab bar instead: 12px wherever the bar shows (below 1024px). Never write a raw `text-[Npx]`.

- **Headline** (700, 26px, 22px on phone, 1.25, -0.025em): the page H1 only. Balanced wrapping, breaks long task titles.
- **Title** (600, 16px): drawer and sheet titles.
- **Row Title** (500, 14.5px): task and session titles in rows; no underline on hover, the row washes instead (see Row hover).
- **Body** (400, 14.5px, 1.45, -0.005em): base text. Inputs, selects and textareas use `text-input*` (14px, mono 13px on laptop) and are 16px on phone, never under 16px, so iOS Safari never zooms on focus.
- **Body Small** (400, 13px): alerts, details, empty states, button labels (500).
- **Stat** (700, 16px, tabular): stat strip counts.
- **Label** (JetBrains Mono 400, 11px, 0.12em, uppercase): panel headers (in Ink Text), field labels and section labels (in Slate). Panel header titles (`PanelHeader`, the group fold toggle) and stat strip labels take `text-label-head`: the same 11px on laptop, 12px on phone, louder than field labels (11.5px).
- **Meta** (JetBrains Mono 400, 12px, 1.5 line): row metadata, chips, hints, timestamps. Small counts and panel meta sit at 11.5px (`text-meta-sm`), detail values at 12.5px mono (`text-detail`), read-only prompts at 13px mono with relaxed leading. **Badge** (JetBrains Mono 700, 10px, 16px line, tabular; 11px in a 17px box on phone) is only the corner badge's count.

### Named Rules
**The Mono Is Metadata Rule.** JetBrains Mono for project names, models, times, ids, counts, chips, labels, keycaps; Geist for titles, actions and prose. Counts, times and step numbers use tabular numerals.

**The Meta Below Rule.** A page's context line sits directly below the H1 in 12px mono Slate, led by a bold Ink Text `//`. Nothing sits above a heading: no eyebrow, no kicker. A list row is not a heading: its place line (kind, project, tree) leads its title (see Work row).

## Layout

From 1024px a 248px sticky full-height sidebar (Hairline right rule) leads a fluid content column (centered, max 1240px, 24px gutters and top padding). Sidebar, top to bottom: a 48px header row with the mark and wordmark, then the Back and Forward arrows where the host has none (see Back and history list); the Ctrl K search trigger beside a primary New task icon button; the views (Dashboard, Tasks, Trees, Schedules, then More over Machines, Snippets, Notes and Stats, see Navigation: 16px icon (inbox, the task glyph, network, calendar-clock, ellipsis, two stacked servers, file with code, file with lines, bar chart) and Geist label, 32px rows); the project scope list (see Project scope); then a 48px bottom row (plus the bottom safe-area inset) under a hairline: the settings menu's cog (see Settings menu) and, at the right end, the notifications bell. The content column has no bar of its own: the page starts at the top with its title, and its location rides in the meta line (see Page location). The current view and the unfiltered All projects row take a Bench Gray fill at the control radius, with no outline and no side bar. Dashboard carries the count of the scope's Dashboard rows (a tree counts once, no backlog), in the same neutral style as the project counts, on the same right edge so it shares the project counts' column. Below 1024px the page is a sheet on Ground (`components/PhoneShell.tsx`): 4px from each side, 16px corners, a Strong Hairline edge. A tab page lies between a fixed 52px top strip and a 64px five-cell bottom tab bar, both on Ground; any other page is a stacked page (see The Stacked Page Rule). The strip names the tab page (16px icon, Geist 600), then holds the unboxed search and bell and an Ink create button (40px controls on phone, 44px hit area, 20px icons): New task, or New schedule on Schedules. The document itself scrolls, so pull to reload, the status bar tap and sticky rows work; the sheet's edge is a fixed frame drawn over it (`PhoneSheetFrame`), never a nested scroller. The tabs are Dashboard, Tasks, Trees, Schedules and More, each a 24px icon over a 12px Geist 500 label; the current one fills Paper ringed by a Hairline, a square yellow marker sits on Dashboard when anything needs input and a square in the status tone on More while a machine needs attention (see Navigation). The sheet is the page's only box: at every width it shows (phone and tablet), page content takes 16px side padding (24px from 1024px), and a page's own panels run to the sheet's sides with no side border or corners, their rows on the page's text line, and stacked ones (`panel-stack`) share one hairline instead of a 14px gap; panels inside panels and sheets stay boxed.

The sidebar defaults to 248px. Drag its right rule between 208px and 440px, with a lower maximum on smaller windows to preserve room for the page. The rule highlights in Ink on hover, keyboard focus and drag. Arrow keys move it in 16px steps, Home and End go to the bounds, and double-click restores the default. The settings popover offers Narrower, Wider and Reset under Sidebar width. Stage saves the chosen width on the device and restores it after a narrow window temporarily limits it.

### Project scope
One per-device scope (preference storage) filters Dashboard, Notes, Tasks, Trees, Schedules and Stats; picking a project anywhere else opens the Dashboard (on a note, the Notes list). Old `?project=` links set it once. A scope whose project is gone reads as All projects. The list: All projects (Geist), Pinned (when any), Projects (an arrow link to the Projects page) by most recent activity, then the projects with no open work folded under a mono "n quiet projects" disclosure (the selected scope stays listed). A 24px project icon leads each two-line row (48px; 56px on the phone Projects sheet): the mono 12.5px title with its count at the right edge, then the meta line in muted 11.5px mono with the harness marks at the right edge. The meta line names where the project lives: `IconMachine` then the machines of its live workspaces (of its replaced ones when none is live), this machine first then by label, as `studio` or `studio +1` (the full list is its tooltip, and the screen reader hears "on studio, devbox"); a project with no workspace reads `no workspace` with no machine glyph. It shows with one machine too, so rows never change shape. Until the groups, connections and machines load, the line holds a skeleton bar. Rename keeps the row's height. The selected project uses solid Ink with inverse text and marks, with a funnel beside its name. All projects becomes Show all projects with a return arrow in the same one-line slot. It clears the filter in place on any of the four list pages. The count is open work as one right-aligned neutral count: a 2ch right-aligned mono Slate number of every open task (needs input, review, ready, failed, running and backlog), so counts line up down the list; above 99 it reads `99+` with the `+` hanging past the slot. Sidebar counts carry no state color or square: needs input surfaces through the brand mark, the bell, the phone Dashboard tab and the Dashboard itself. Rows with no open work (the quiet projects) draw no count. The breakdown (need input, to review, start or retry, running, in backlog) is the count's tooltip and screen-reader text. Same-named projects (ignoring case) get one duplicate hint, only when titles clash: the first factor that is known and different for every copy wins. In order: the machines (no extra text: the meta line already names them), the connection's label (e.g. `worker`; a copy no live connection holds uses its replaced connection's), the harness (no text: the marks already differ), the shortest folder tail that differs (`src/`, then `work/src/`), `no workspace` on the copies no live connection holds (the live copy stays clean), else `#id`. A hint with words joins the meta line after its machines (`studio · work/`), never the title line. The hint joins the row's `…` menu name ("Actions for stage, worker"); on the Projects page its placement line already carries machines, harness labels and the path, so only an `#id` hint adds words there. A project's harnesses (its bindings on live connections, in the server's harness order) sit as an overlapped stack of 12px harness marks at the meta line's right edge, under the count. The marks' tooltip and screen-reader text read "Runs on T3 Code, Codex". Every project row has a `…` icon button (Slate, ink on hover) that opens Open project, Rename, Change icon and Pin to top (Unpin when pinned). On laptop it lays over the row's marks and count at the right edge, fading in (and them out) on hover, keyboard focus and while its menu is open, so nothing reflows; on touch it follows the row, always shown, after the marks and count. Rename turns the row into a small mono input with Save and Cancel icon buttons; Enter saves, Esc cancels, and the phone sheet stays open. The H1 stays fixed. On filtered pages the project icon and `zero only` replace `//` before the usual summary. The project name and summary truncate independently on one line, with full text on hover. Dashboard, Tasks and Trees keep Project settings in the header. On phone the top-bar picker opens the Projects sheet. On filtered tabs it uses solid Ink and a separate Show all projects close button.

Pages stack: PageHeader (H1, `//` meta line (a static page description, such as Tasks' "Tasks across projects", hides on phone; a scoped project's summary stays), title actions beside the H1, after its last word when it wraps (a ghost rename pencil, a ghost Copy link icon that copies the bare URL, shown in its tooltip, then flag chips), small tools pinned top right of the title block (a More icon; they never wrap under it), actions right-aligned and wrapping under the meta line on phones, 16px below), then panels separated by 14px. The bottom tab pages (Dashboard, Tasks, Trees, Schedules, and Machines, Notes and Stats, opened from More; `PageHeader` `tabRoot`) drop the header below 1024px: the top strip names the page, so the H1 and meta stay only for screen readers (`sr-only`) and actions hide. The first row of the sheet is the project row (none on Machines, which no project filters; 48px: folder, "All projects", the switcher's up-down chevron right after it; no count), which opens the Projects sheet; filtered, it turns solid Ink with a funnel, the project's name, "only", the same chevron and a clear button. A down chevron stays for folds and dropdowns. Project settings moves into the Projects sheet (see Navigation), and the strip's create button makes a schedule on Schedules and a note on Notes. On every other page the title leads the stacked sheet and the actions are its bottom bar. The Dashboard lists, in fixed order: Needs input, Stale claims, Awaiting review, Failed / interrupted, Running, Ready to start, Ready for pickup (empty groups hidden; with none but Running and Ready for pickup, one bordered line above: an ok check, "Nothing needs you." with the sentence "Questions, stale claims, finished runs to review, failures and ready starts land here." and a secondary Browse tasks). Needs input holds an agent's question as it holds a session's. **Steps for you** (neutral, no tone) follows it, or leads when nothing needs input: the open checklist items of notes linked to tasks, each note a row with its project and task, its title and `3 left`, then its open boxes, tickable there. An item ticked there stays, muted, until the page is left. Its count is steps; the meta line adds "3 steps for you", they do not count toward "N need you", and the "Nothing needs you" line hides while there are any. Stale claims (need tone) lists open agent claims quiet past their stale time, read live, each with Release; it is the one group where a tree member gets its own row (it names its tree), and those rows leave Running. Ready to start holds ready work Stage would start (tree roots, members it cannot launch); Ready for pickup (idle tone) holds ready work run by agent, which an agent takes, and a ready tree run by agent; it and Running do not count toward "N need you". A group lists its trees first (the Trees view row: state bar, next step, one action, task count expanding the members), then its tasks outside trees; outside Stale claims a tree member never has its own row, and a tree lists once, under its most pressing step. The group header count is its rows, with "N trees · M tasks" when it has trees. Below them an "In flight" title (Geist 16px semibold, mono Slate "no action needed") heads a two-cell ruled strip (Scheduled · 24h, Backlog, counting tasks outside trees: tone square, bold count, caps label) whose cells open Tasks filtered to that group and to tasks not in a tree. Tasks (Open view) puts a one-row stat strip above its groups in fixed order: Needs input, Awaiting review, Ready to start, Ready for pickup, Failed / interrupted, Running, Backlog, Scheduled (Scheduled has no stat cell; a stale claim stays under Running with its marker); empty groups are hidden. Every group that lists rows folds from its header: the whole Bench Gray bar toggles (a 12px Slate chevron before the tone marker, Ink on hover, rotated -90° when collapsed, `aria-expanded`); collapsed, the header keeps its title and count and drops its actions. Choices persist per device (preference storage); every group starts open. Filtering to a group (`?state=`) always shows its rows. A collapsed Needs input reopens on its own when a task starts needing input (a new task, or a task asking again). Detail pages split at 1024px into a fluid main column and a 340px side column (300px on History).

Rows are grids. Task, tree and schedule rows are one component with one action slot (`WorkRow`, see Work row), so a mixed list keeps every element in one place. Spacing steps are 4, 8, 10, 12, 14, 16, 24px.

### Named Rules
**The Ruled List Rule.** One bordered panel per state or concern, rows separated by hairlines that stop 12px short of the panel's edges (`rowRuleClass`). Never a grid of cards.

**The Drawer Not Modal Rule.** Secondary flows (new task, edit, filters) open in a right drawer, 580px or 680px wide, with Esc, a focus trap and focus restore. Below 1024px the same `Drawer` is a bottom sheet: full width less 4px a side, at most 640px and centered, 16px top corners, a Strong Hairline edge and a 36px grip, as tall as its content up to the top inset (`wide` forms always that tall). `aboveTabs` stands it on the bottom tabs, which stay usable (More and Projects only). A drag down closes it, from its header or from content scrolled to its top; a sheet with text fields drags by its header only, so typing never closes it. An on-screen keyboard shortens the sheet to what stays visible (`useKeyboardFit`; not `aboveTabs`), so its header and footer stay in view while typing. The sheet follows the finger and slides out in 180ms (no motion with reduced motion); it never animates in. Closing keeps a New task or New schedule draft however it closes. The one dialog is the destructive confirm (see Confirms).

**The Go Or Change Rule.** Navigation, a manual state change and an action never look alike. Going somewhere is a link with a trailing arrow (a panel header's mono `Open →`), never a button. A manual state change goes through the State picker: a select-only Combobox showing the current status (tone square, mono label) whose other option is the one allowed move with its consequence right-aligned on the same line ("accept without a run", "clears acceptance"; disabled with "stop execution first" while it runs), confirmed in a drawer. Buttons act: Start, Retry, Open in T3, Edit.

**The Stacked Page Rule.** Below 1024px every page off the tabs lies over the page it came from, with no tabs. Its strip is the tab pages' 52px one on Ground, so the sheet never shifts between them: a 20px back chevron with the name of the page behind (Geist 500, 15px, truncated; the tab it belongs to when nothing is behind) at the left, the page menu at the right. The sheet starts with the title (Geist 700, 22px, 26px from 768px, never cut; the H1) and the meta line without its `//`; a task's starts `#12` and leaves the trail's own step out. Tabs run edge to edge under them, and the page follows. At most one bar of main actions (`PhoneActionBar`) sits under the sheet on Ground, where the tabs would be, its buttons sharing the width; with none, the sheet runs to the bottom edge. Everything else (Edit, Rename, Duplicate, Copy link, Archive, Delete) is in the page menu (`PhonePageMenu`): a bottom sheet of 44px rows, 16px icon and label, destructive ones last in red, a blocked one disabled with its reason in mono Slate. Back returns to the page behind (see Back and history list). Laptop keeps the same actions in the page.

**The One Door Rule.** Show one Open in {harness} or Copy resume command per task and tab. On task detail the Session header owns the destination, in the phone action bar below 1024px; there a disabled session action's reason prints as a Slate line under the whole row, so the buttons keep one baseline and equal widths. A list row's secondary Open (task and tree rows) is a small secondary `AppIconButton` with `IconOpen` (arrow out, one glyph for every harness; the run line already names the harness), named and titled "Open in {harness}"; the primary Open on a needs-input row keeps its words. The resume command is a terminal handoff, not a destination: task detail always offers it; task rows, inbox rows and toasts show it only while the session waits on the user there (needs input, and Stage can't answer it on the row), as the resume line: the command in mono Ink (truncated, whole in its tooltip), `on [glyph] <machine>` in the machine color for a remote one, and a ghost copy icon that turns to a check. Never a filled button, and never the command printed beside a button that copies it. Transcript and reply links reuse that destination. Task’s Answer link goes to Session.

**The Same Machine Rule.** Open in {harness} exists only on the harness's own machine (the desktop app on This machine, or a page at localhost, with the harness on that machine too); everywhere else it is gone, never disabled (`lib/hostState.ts` `useSessionDestination`). A session waiting on the user then says where to answer, only once Stage knows it can't: `AnswerElsewhere`, small Slate words, not a control, "Answer in [mark] T3 on [glyph] devbox" with both names in Ink Text, the machine named when there are several (a narrow tree row leaves it to the run line). It sits where the resume line would on a task row, in the action slot on a tree node or inbox row, and in a need Alert where Requests would be on the Session tab. A toast leaves it to View. An action that works from anywhere names what it does to the session, never "Open in": "Move session to Claude Desktop".

**The Safe Area Rule.** The page sets `viewport-fit=cover`, so anything pinned to a screen edge on phone pads itself with `env(safe-area-inset-*)`: the phone top strip (top), bottom tabs, a stacked page's action bar and toasts (bottom), and every drawer sheet and the command palette (header top, footer or body bottom, sides in landscape). From 768px, where a tablet still has a home indicator, the bottom insets stay: the sidebar's bottom row and every drawer's footer or body. Primary actions never sit on the home indicator.

**The Visible Height Rule.** Size the shell in `dvh`, never `vh` or `h-screen`: iPad and Android tablet browsers measure `vh` with their toolbars hidden, which pushes the sidebar's bottom row off screen.

## Elevation & Depth

Flat. Depth comes from tone and line, not shadow: a Bench Gray header bar over a Paper body, hairline borders, a one-step-lighter surface in dark mode, and a scrim behind overlays. The single cast shadow belongs to the command palette, a floating overlay; the confirm dialog sits flat on the scrim. Selection and focus use inset bars and rings, never lift.

### Shadow Vocabulary
- **Palette overlay** (`box-shadow: 0 16px 48px rgba(0,0,0,0.28)`): command palette on laptop only.
- **Selected stat bar** (`box-shadow: inset 0 -2px var(--c)`): the active stat strip cell, in its tone.
- **Active row box** (`box-shadow: inset 0 0 0 1px var(--line-strong)`): over a Bench Gray fill, the selected row of a picker list and the highlighted palette, combobox and snippet picker result. Inset, so rows never shift. Sidebar rows take the fill alone; the selected sidebar project uses solid Ink except while renaming, when it takes the fill.
- **Input focus ring** (`box-shadow: 0 0 0 1px var(--accent)`): with an ink border on focused inputs and selects.

### Named Rules
**The Flat Bench Rule.** Surfaces never cast shadows. Only the floating palette may; everything else separates by hairline and bar tint.

## Shapes

Corners follow one scale by role, set by four tokens (`--r-mark`, `--r-control`, `--r-panel`, `--r-sheet`; utilities `rounded-mark`, `rounded-control`, `rounded-panel`, `rounded-sheet`): 4px for marks (chips, corner badges, keycaps, kind marks, checkboxes, inline code, thumbnails, skeleton bars), 6px for controls (buttons, inputs, segmented controls, sub-tabs, sidebar rows, phone tabs, alerts, graph boxes, boxes set inside a panel) 10px for panels (and ruled lists, menus, popovers, toasts, the laptop palette) and 16px for phone sheets (the page sheet and everything that opens from the bottom edge). A panel clips its header bar and rows to its corners; a joined control rounds only its end cells. Surfaces that meet a screen edge (the sidebar, laptop drawers, a bottom sheet's lower edge) stay square there. The busy spinner, state markers and the brand mark are square. Borders are always 1px; the only 2px strokes are the active-tab underline, the stat selection bar, the focus outline and the needs-input row edge. State markers are 6px squares (7px in alerts and while running, 8px on the phone tab); the brand mark is a 16px stepped-bars glyph (see Brand mark). Tree panel cells are bordered boxes; not-started (backlog) members use a dashed border (cells and tree view state chips), the viewed member adds a 1px Ink Text outline offset 1px, the selected tree view row a 1px Ink Text outline inset 2px.

Icons are Lucide (`lucide-react`), sharpened: square caps, miter joins, a constant 1.33px stroke at every size (`absoluteStrokeWidth`), currentColor, 16px by default (12px in chips), so they share one crisp line. All of them come through `packages/app/src/components/icons.tsx`; never import `lucide-react` elsewhere. `IconMachine` (a duotone, square-cornered laptop, mini PC, server or monitor, 12px, drawn there; see Machine icons) marks every machine name the UI prints, prose included (**The Machine Glyph Rule**): `MachineName` (`components/MachineLabel.tsx`) is the icon (`MachineIcon`) in the machine color, centered on the letters, and the name in the surrounding color and font, kept on one line, taking its baseline from the name (an inline flex box otherwise takes it from the glyph's bottom edge, so the name rides high), never a `vertical-align` nudge, used in run lines, headers, pickers (the combobox's `tagIcon` / `detailIcon`), hints, alerts and setup copy ("[glyph] devbox is offline"); a sentence built as text in `lib/` renders through `MachineText`, which draws each whole-word mention of the machines it is given. Machine lists use `MachinesLabel` (the same text baseline; sidebar project rows, the Projects page placement line, and tree rows, where the machines of the tree's tasks' connections follow the project label and a Slate `·`, ahead of the harness marks: `[glyph] devbox +1` in mono, full list in its title; with several, the one with the latest task activity is named, then this machine, then label order).

**The Project Glyph Rule.** `ProjectIcon` leads the project name at 24px in the sidebar, phone Projects sheet, Projects list and project heading, and at 16px in pickers, trails, metadata, inbox rows, toasts, palette hints, snippet scopes and a machine's Projects here. The visible name remains the accessible label. `ProjectLabel` keeps the name in Ink Text, linked to the project wherever a nested link fits, underlined on hover only. Several labels join with a Slate comma. Compact counts (`2 projects`, names in the title) and title-only references use the neutral `IconProject` folder. In a system notification the project icon is content art only, beside the text; Stage's icon is always the sender, so where the system has one place for an icon it stays Stage's. Keep task and tree marks in their own slots.

Change icon opens a drawer or phone sheet from the row menu or project actions. Automatic names the connected app supplying the artwork or monogram; otherwise use the project's first letter on a stable color. Image accepts a file, drop or paste. Initials pairs one or two characters with a swatch. Show both display sizes before saving. The shared choice survives refresh until someone restores Automatic.

Toasts put the session's machine and harness mark after the project (see Toast); inbox rows name them only where the user must answer there (see Notifications drawer). Text that cannot hold an icon (tooltips, accessible names, native option and button labels) names the machine in words. Task run lines lead with the machine, where before how: `[glyph] devbox · [mark] Opus 5.5 · High`. Dashboard is the inbox, Schedules the calendar-clock; the timed-task chip keeps the plain clock. Tasks are `IconTaskKind` and trees `IconTree` everywhere they are named (see The Kind Mark Rule); list-checks (`IconPlan`) is only a harness's plan item in session activity, never a Stage task.

### Named Rules
**The Four Radii Rule.** Only the four radius tokens round a corner (`tests/boundaries.test.mjs` checks it): mark, control, panel or sheet, by what the element is, never by taste. Never a pill or a circle; a state marker is a square.

**The Kind Mark Rule.** A work row names its kind in words: a bare 12px glyph and `Task #51`, `Tree` or `Schedule` lead its place line (see Work row). Where a title leads the line instead (tree members, graph nodes, palette results) the kind mark leads it (`KindMark`, `components/KindMark.tsx`), on laptop and phone: a 16px square holding an 11px glyph. It sits in a leading slot one title line tall (`KindTitleLine`, 6px gap), centered on the title's first line; a wrapped title hangs past the mark, and every line under the title starts there too, on laptop and phone: a 22px indent (`underKindClass`), so no list shifts its lines when its layout changes with width. Never align it inline with a `vertical-align` nudge: an inline grid takes its baseline from the glyph, not the box. A tree fills the slot in ink (`accent`, glyph in `on-accent`) around `IconTree` (the network, as in the Trees nav); a task outlines it in Strong Hairline around `IconTaskKind` (a square outline with a solid core, drawn in `icons.tsx`), Ink Text glyph. The slot is `role="img"`, named "Tree" or "Task". The same glyphs name the kinds outside rows, bare (no slot), as the network already did: the Tasks and Trees nav and phone tabs (16px, 24px) and the detail trails (12px, leading `task 920`, `tree 12` and the tree step of a task's trail). `IconTaskKind` is drawn per size on a pixel grid (`TASK_GLYPH`: 11, 12, 16, 24px only, so the core lands on whole pixels); add a size there before drawing it anywhere new. The mark also leads the command palette's task and tree results (before the badge, centered on the one-line result) and the title line of every tree graph node and tree list member (`KindTitleLine`, spans throughout so it sits inside a node's button). Kind never takes a hue of its own; the fill weight and the glyph carry it, and the one hue the mark takes is a state's: Waiting Yellow while the task needs input (The Needs Input Mark Rule; a tree mark would fill solid `need` with an `on-need` glyph).

## Components

### Primitives
Feature code composes the primitives in `packages/app/src/components/ui/` (re-exported from `packages/app/src/components/ui.tsx`); it never hand-rolls a raw control or a visual recipe: no raw `<button>`, native input, checkbox or radio, popover attribute, `confirm()`, portal, hand-rolled panel header, row, needs-input edge, disclosure chevron, inline error, muted paragraph, elevation shadow or off-scale radius outside `packages/app/src/components/ui/`. Every primitive renders on `/dev/ui` (a hidden, lazy route; not linked).

**Size tokens.** Control and row sizes are CSS variables in `index.css`, swapped at the 768px phone breakpoint, so no feature writes a `h-10 md:h-8` pair:
- `--control-h` 32px (phone 40px; default controls grow an invisible 44px hit area, `hit-y`/`hit-xy`), Tailwind `h-control`/`size-control`: buttons, inputs, pickers, segmented, icon buttons.
- `--control-h-sm` 24px (phone 34px), `h-control-sm`: small buttons and selects.
- `--row-py` 8px (phone 10px), `py-row`: ruled row padding.

**By area** (one file each under `packages/app/src/components/ui/`):
- **button:** `Button` (primary, secondary, ghost, danger, destructive; `small`, `busy`), `IconButton` (square, `label` is its accessible name; ghost, secondary, primary), `AppIconButton` (the same square as a native app link), `TextButton` (a title that acts), `PickerButton` (secondary control with a trailing chevron: server and scope pickers, More menus).
- **form:** `Input`, `Textarea`, `Checkbox`, `Radio`, `Field` (label above a control), `FieldGroup` (a fieldset with a Label legend, optional mono meta and hint), `ChoiceRow` (checkbox or radio row with a detail line), `ChoiceList` (ways to do one thing: square radio rows in one ruled box, each a Geist 500 name, a Slate description and mono Slate meta on the right for where it applies; the picked row opens its body under a hairline, 12px inset; a fieldset with a screen-reader legend), `Segmented`, `SwatchPicker` (square color swatches, one pick; the app icon color).
- **combobox:** `Combobox` (see Combobox).
- **layout:** `Panel` and `PanelHeader` (the Bench Gray bar), `PageHeader`, `SectionHeading` (an H2 outside panels with mono meta), `SubHeading` (a Label group heading inside panels and drawers).
- **list:** `RowList` + `Row` (ruled `px-3 py-row` rows; `bare` for rows with their own grid), `rowClass` where the element can't be an `li`, `RowButton`/`rowButtonClass` (whole-row selectable buttons; selected takes the active row box), `rowHoverClass` + `rowTargetClass` + `rowLiftClass` + `rowTipClass` (a list row that is one target, see Row hover).
- **text:** `Marker` (6px square, 7px `md`), `Meta`, `MetaLine` (present items joined with ` · `), `IdTag` (`#51`), `Hint` (Geist help text; prose is never mono), `RelTime` (relative, exact on hover), `TextLink` (hover, rest, muted, row), `ExternalLink`.
- **feedback:** `Alert`, `ErrorText`, `InlineError` (one red mono line), `Muted`, `EmptyState` (muted line with an optional next-step action; `inset` inside flush panels), `ConfirmInline`.
- **confirm:** `ConfirmDialog` (see Confirms).
- **overlay:** `Drawer` and `ModalLayer` (focus trap, scroll lock, Esc, focus returns), `useMenu` + `Menu` + `MenuItem` (native top-layer popover anchored to its trigger: light dismiss, Esc, wrapping arrows, Home and End, first item focused on open, focus back to the trigger; items carry an optional mono `reason` under a disabled label and a red `danger`; `MenuSeparator`; `MenuGroup` heads a setting's choices with its Label, each a `MenuItem checked` (`menuitemradio`, a leading 14px Ink check on the current one, the others keep its space); flips inline near the viewport edge), `usePopover` + `PopoverPanel` (a non-menu panel: status details, server picker), `FloatingPortal`, `KeyHints` (keycap footer), `Highlight` (bold matched text), `rovingIndex`.
- **disclosure:** `DisclosureChevron`, `DisclosureButton`.
- **copy:** `CopyButton` (label reads "Copied" for 1.5s; polite announcement), `CommandBox`, `CommandTabs` (a command that differs by tool, one tab per distinct command or target file, like npm | pnpm | bun in package docs: the CommandBox well under a Paper header of boxed mono Slate tabs on a Hairline, the shown one a folder tab in Ink Text on the well's Bench Gray with no rule under it, so it opens into the well (The Folder Tab Rule), and a small Copy at the right for the shown command; arrows, Home and End move between tabs; tabs scroll sideways on phone; tabs that would show the same command for the same target merge into one tab named for both, tab sets fit each block and do not sync), `useCopy`.
- **loading:** `Skeleton`, `SkeletonBar`, `SkeletonLine`, `SkeletonReveal`, `SkeletonRows`, `QueryState`.
- **tone:** `Chip`, `Kbd`, `toneClass`.

**Confirms.** A destructive action (delete, dissolve, archive a project, disconnect, remove, revoke, disable, leave, stop a run, cancel a queued message) confirms with `ConfirmDialog`: on laptop a 420px dialog centered on the scrim, Paper, Strong Hairline, 10px corners, no shadow; below 1024px a bottom sheet with the drawers' grip, edge and drag. It reads in order: the question as its title ("Delete this task?"), the thing it applies to in a Bench Gray box (name, and id when it has one) unless the question names it, what is lost and what is kept in Slate, any choice the action needs, then Cancel (secondary) and a solid Fault Red button that repeats the verb and object ("Delete task"). Laptop sets them right in a Bench Gray footer; the sheet stacks them full width at 44px, Cancel lowest. Cancel takes focus, so a stray Enter never confirms; Esc, the scrim and a drag down cancel, and focus returns to the button that opened it, which stays in place. While the action runs nothing closes the dialog, and a failure prints inside it. Harness-written confirms take their leading question as the title (`lib/confirm.ts`). One confirm destroys nothing and still uses the dialog, with a primary button in place of the red one (`danger={false}`): Start on a busy machine (see Run target boxes). A wide action that destroys nothing (resume, restore, connect as a new service, switch who runs it, replace a link) confirms in place with `ConfirmInline`: a Waiting Yellow Alert that names what happens, then the primary confirm and a ghost Cancel that takes focus; its error prints below. Never `window.confirm`. The Awaiting review "Complete all" header confirm and a review row's "Starts #12" confirm stay compact in-row variants: confirm, then ghost Cancel.

### Buttons
Compact, flat, and ink-led.
- **Shape:** control radius (6px), 1px border, 32px tall with 12px side padding; small is 24px with 8px padding and 12px labels. On phone (below 768px) default is 40px with 14px padding and small is 32px; default buttons keep a 44px hit area (an invisible `::after`, Apple's 44pt minimum).
- **Primary:** Ink fill and border, `on-accent` text, 500 weight. One per region: New task, Start/Restart, Complete on a review row, Open in {harness} when the task needs input, drawer submit.
- **Hover / Focus:** primary drops to 85% opacity; secondary and ghost fill Bench Gray; 150ms transition; 2px ink focus outline offset 2px. Disabled at 45% opacity. Busy shows a square spinning border.
- **Secondary:** Paper fill, Strong Hairline border, Ink Text. The default.
- **Ghost:** transparent border, Slate text; for close buttons and panel-header actions.
- **Danger:** Paper fill, Fault Red text and 45% red border, 8% red hover fill; only on the button that opens a destructive confirm (Delete, Remove, Disconnect). **Destructive:** solid Fault Red with its on-color; only the button that commits inside a `ConfirmDialog`. Delete sits at the far right (an Archive or Unarchive secondary sits just before it).

### Row hover
A list row that opens or selects one thing is one target: task rows, tree rows, schedule rows, project rows, tree members in the tree view's list and boxes in its graph. Its title carries the target (`TextLink variant="row"`, or `rowTargetClass` with `data-row-target` on a member's select button), whose hit area covers the row on every breakpoint, so a click anywhere on the row opens it and Cmd-click, middle-click and the link's context menu work across it.
- **Hover and press:** the row fills with the Row Wash over 150ms (`rowHoverClass`; hover on pointer devices only, the same wash while pressed on touch). The title never underlines. The selected outline stays on top of the wash.
- **Focus:** keyboard focus on the target rings the whole row with the 2px Ink focus outline inset 2px, not the title text.
- **Inside the row:** every other link and control (project, tree and chip links, actions, Copy link, the member disclosure, the rename pencil, a resume command's Copy) sits above the target (`rowLiftClass`) and keeps its own hover: links keep their underline, so they read as separate targets. The exception is a project name (`ProjectLabel`): its glyph already marks it as its own target, so it underlines on hover only. Meta with a tooltip (exact times, harness marks, machine lists, cut text, the state bar) sits above it on pointer devices only (`rowTipClass`): its tooltip shows, and a click there does nothing. On touch the whole row stays the tap target.
- **Not here:** text in such a row can't be drag-selected (Copy link copies it). A graph box's control already fills the box, so it takes the wash and ring without the covering hit area, keeping its chip, time and run line tooltips. Whole-row pickers and menus keep `RowButton` (Bench Gray hover, active row box when selected).

### Chips
- **Style:** inline mono label (`text-meta`, 1.5 line, 1px 7px padding) at the mark radius (4px) with no outline: a 13% tone fill and tone text pulled 15% toward Ink, so every tone clears 4.5:1 on its tint. Not-started tree chips add a dashed Strong Hairline border. The `dot` variant prefixes a 6px square marker.
- **Live (running)**. The Quarters mark: a 7px square cut into four 3px cells, 1px apart. One cell drops out at a time, clockwise, once around in 1.2s; it ticks (no easing), through 15% and 55% back to solid, so most of the color is always on. `isLive` follows the Running status, including launches and agent claims. `Marker` draws it (`live`), in `Chip` too, with `live-quarters`, and `syncLive` aligns every marker with the document timeline when supported. Reduced motion keeps all four cells solid, still distinct from a settled square. Labels, borders and rows stay still. This applies to task and tree chips, phone state leads, tree panel cells, nonempty Running groups and stats, a nonzero running count on tree rows and the tree view, the State picker, task and session link chips, current-state chips in notifications and schedule rows, the session header while its current session runs and Stage can read it (`sessionLive`), the active setup step (`Steps`) and a session plan's step in progress while its session runs (`planStepLive`). Other uses of the run tone stay still, including connecting hosts, updating machines, tree state bars, timelines, state-change confirmations and past activity. The square busy spinner means the app is busy, never that work is running.
- **State:** task and session states map onto the six tones; plain chips (Slate tint, Ink Text) carry `manual`, needs and the tree link. Detail page headers never repeat a panel: task detail's header chips are flags only (`archived`, `replaced`), drawn only when one applies; its state lives in the State panel and its model, permission, mode and workspace in Config. Schedule detail's header keeps only its active/paused chip; its config lives in its Config panel. Both Config panels' Harness row names the connection as `ConnectionLabel` (`[mark] T3 · [glyph] devbox`, the machine shown with one machine too, the connection's label muted after it only when it names neither the harness nor the machine), then its connection's live state chip, in its machine page's tones and read on its machine (`connected`, `expired`, `unreachable`, `checking`; an offline or outdated worker an idle `offline` / `needs update`; an unset connection an idle `disconnected`), its title the Settings detail line and error; a replaced connection keeps its muted "(replaced)" and no chip. A yellow or red state, or `disconnected`, adds a Geist "Fix in Machines" link under it to its row on the machine's page.
- **Corner badge** (`CornerBadge`, `.corner-badge`): a count on a square icon button's top-right corner, so the button never widens. 16px tall (min 16px wide, 0 3px padding), straddling the corner by 4px, mono 10px bold tabular, capped at `99+`, a solid fill knocked out from the ground by a 2px ring in the ground's color (`bg`, Ground on the phone strip; a separation, not a cast shadow). Plain fills Ink (`accent` / `on-accent`); need fills Waiting Yellow with `on-need` text; bad fills Fault Red with `on-bad` text. Decorative: the button's accessible name carries the count. On an unboxed (ghost) button it anchors to the icon instead (`anchor="icon"`): over the glyph's top right, its right edge inside the button, the ring following the hover fill. Used by the notifications bell.
- **State text** (`StateText`): a connection's own state where its machine's chip heads the list (a machine's Harnesses), and the machines' summary on the phone's Machines row (see Navigation): a 6px square marker and the mono word, no fill, so the chip stays the machine's. The word is Slate, `need-fg` or red on a problem; the square always carries the tone.
- **Paused** (`isHalted`, `Marker` `halted`): the marker is two upright bars instead of the square, in the idle tone, still. A paused task's chip, group, count and State picker carry it, and so does the `paused` chip beside a paused tree's title. A pause that has not taken effect keeps the running chip with a mono tag under it (`pauses after this turn`, `interrupting`); in a paused tree the tags read `continues on resume`, `starts on resume` or `ready on resume`.
- **Pause** (`components/Pause.tsx`): a secondary button with the pause glyph and a chevron. It opens a two-choice menu, each choice a label and a mono line naming its effect: a menu under the button from 1024px, a bottom sheet below. The gentler choice is first. No confirm: Resume undoes it. Resume is primary on a paused task or tree. A plain Alert under the actions says what is held and what Resume does; a paused tree's Alert holds its buttons (the action bar on phone). The Session tab has neither.
- **Not a chip:** a role or identity tag beside a row title (`main` or `worker` on Machines) is Slate mono `Meta` with no box; boxed in a row it reads as a control.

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
- **Style:** 32px (40px on phone; small selects 24px, 32px on phone), Paper fill, Strong Hairline border, control radius, 10px padding, 14px text (16px on phone); textareas switch to 13px mono (16px on phone). A textarea grows with its text from its `rows` and never scrolls inside itself; only the page or drawer around it scrolls (iOS clips selection handles to a nested scroller). Selects and comboboxes carry an authored Slate chevron (`.select-chevron`, per-theme `--chevron`). Enabled buttons, selects and labels show a pointer cursor; disabled ones `not-allowed`.
- **Focus:** border and a 1px ring both go Ink.
- **Error / Disabled:** errors render as a red Alert below; disabled at 55% opacity. Labels sit above in the Label style.

### Combobox
Every dropdown is the one `Combobox`; there is no native select (a boundaries test bans `<select>`). At rest it looks like an input: same height (small: 24px, 32px on phone), border, chevron and focus ring. Its variants share the list, rows and keys:
- **Searchable** (lists over 8 options, and every project picker). With a mouse: an input. Focus or click opens the list with the current label selected, so typing replaces it and filters. By touch (`pointer: coarse`, so tablets of any width) and in inline boxes: a button whose list has a search field on top (a search icon, "Search", 44px by touch). By touch the keyboard comes up only for a tap on that field; keys typed on a hardware keyboard go there too. With a mouse the field takes focus as the list opens. Matches are case-insensitive substrings, ranked label prefix, label substring, tag, detail; ties keep the list's order. Projects rank title prefix, title substring, path only, with ties and the empty query by recent activity. A pinned first option ("All projects", "Global", "Create new project") leads while the query is empty.
- **Select-only** (8 or fewer): a button. Click, Enter, Space or ↓ opens; typing jumps to the first label starting with the typed prefix (repeating a letter cycles); Enter or Space selects.
- **Inline** (`inline`): a box inside a mono meta line, 20px tall, the line's own type. `hover` reads as plain text until its row is hovered or the box has focus, then shows a Hairline box and a chevron (Strong Hairline under the pointer, Ink while open); `boxed` always shows them. `need` marks a box that needs the user's input: a dashed Waiting Yellow border, `need-fg` label and a leading square marker. See Run target boxes.

The list drops under the control (left-aligned, at least 280px, right-aligned when it would overflow), at most 344px and never under three rows tall. When 260px (or the whole list) does not fit there, a touch form first scrolls up by the missing room; only when that is not enough, or with a mouse, does the list open above, if there is more room. It picks its side once and keeps it until it closes. The visual viewport's height counts only while a text field has focus or the page is zoomed, because iPadOS can keep reporting a closed keyboard (`packages/app/src/lib/list-placement.ts`). It opens with the current row in view, centered in a long list, and closes when its control scrolls out of sight. Flat (Strong Hairline, Paper, no shadow); rows show a leading Ink check on the current value, the label at 13px, an optional 1-line mono Slate detail (a project's path), an optional plain chip (archived), an optional mono Slate tag at the end (a model's provider) and an optional decorative icon before the label (a connection's 14px harness mark, also shown in the closed trigger); matched text bold; 44px+ rows on phone and by touch. A saved value the harness no longer offers lists as a muted row that arrows skip and clicks ignore. The active row gets the active row box; the footer shows keycaps with a mouse (↑↓ move, ↵ select, Esc close). Page Up and Page Down move by a page, Alt ↑ closes, and screen readers hear the number of matches. An optional footer action sits at that footer's end and alone in a 44px footer on phones and by touch: the Connection combobox's "Manage connections", or, when some connections need repair, an idle square marker, mono "2 unavailable" and a Geist "Fix in Machines" link to the first one's row. Enter selects and never submits the form; Esc closes the list (not the drawer) and restores the label, as do Tab and blur. No match shows a muted line ("No matches", "No matching projects").

### Segmented control
Joined mono buttons inside one Strong Hairline border, hairline dividers between options; the pressed option fills Ink. Default is 32px tall overall (40px on phone, options keep a 44px hit area), matching buttons and inputs it sits beside; small (compact controls) is 26px (34px on phone). Used for runtime mode, time window, theme, project sort/archive filter.

### Brand mark
Three stepped square bars, widest at the bottom, on the 16-unit grid; no rounded corners, no circle.
- **Header glyph** (the sidebar, and the account-only page): 16px, bars 3 units tall with 1-unit gaps (x 1/3/5, widths 14/10/6) in `currentColor`: bottom solid, middle at 72%, top step at 44%. While anything needs input the top step fills Waiting Yellow (`need`), 150ms fill transition, none with reduced motion. Followed by the bold `stage` wordmark, 8px gap. Decorative (`aria-hidden`): the sidebar Dashboard count and the phone Dashboard tab marker announce the state. The phone shell shows no mark.
- **Tab favicon:** the server draws `favicon.svg` (idle: full-bleed tile, bars in the tile's foreground, top step at 44%) and `favicon-need.svg` (top step #e3c341) from its app icon; the tab swaps to the need variant while anything needs input. Bars are 2 units tall with 2-unit gaps so they hold at 16px. A badge shows as an 8 by 2 plate row under the bars (bars lifted 2 units), without letters. On a light tile (Lemon, Paper) the need variant gives way to the ink tile so the yellow reads. The favicon URL carries the icon version (`?v=`), so a change shows at once. Fixed in both themes.
- **App icons:** the server draws every app icon (`server/internal/appicon`, public `/icons/*.png` and `/manifest.webmanifest`) from one choice stored per server (Settings > General > App identity; admins only on a shared server). `logo.svg` stays the geometry source: square tile, bottom bar, middle at 72%, top step (#e3c341 on Ink, where the yellow is brand, not state; the tile's foreground at 44% on dark colors; ink on Lemon and Paper). Styles: **Default** (the Ink tile; on a development server, `stage-dev` or `STAGE_ENV=dev`, Lemon with a DEV plate), **Tile** (a palette color fills the tile), **Badge** (Ink tile plus a 240 by 88 plate under the bars, which lift 56 units to keep the glyph centered, in the chosen color with its foreground initials; Ink is not offered, an Ink badge would draw on Paper), **Tile + badge** (colored tile, plate inverted: the tile's foreground with tile-colored initials). Initials are 1 to 3 of A-Z and 0-9 in Geist Black (subset, embedded), fitted to 74% of the plate, at most 78 units; blank derives them from the local machine's label (the first letters of two words, a word of up to three characters whole, else its first two). Palette, fixed: Ink #0b0d14, Paper #f1f2f5, Lemon #f8e05e, Cobalt #1d4ed8, Teal #0f766e, Moss #3f6212, Ember #c2410c, Rose #be123c, Violet #6d28d9, Slate #475569. These are identity colors outside app chrome, like harness marks: the app's own UI stays ink. Every style keeps its art inside the maskable safe zone (a circle of radius 40%), so the maskable icon is the same drawing and an installed web app's glyph matches the desktop app's (Chrome on macOS builds the Dock icon from the maskable one). The macOS Dock shows the tile in the platform's own shape: inset to Apple's icon grid with rounded corners, flat, no added edge or shadow ([desktop](docs/desktop.md#app-icon)). Everywhere Stage draws the tile itself it stays square. The icon never changes the name.
- **Installed web apps:** The manifest URL and app ID stay fixed. The manifest icons and the page’s Apple touch icon carry the server’s icon version. On a version change the browser host updates the Home Screen name and icon metadata and replaces the manifest link to request a fresh check. The browser controls when the installed icon changes and may require approval.
- **App name:** `Stage` in OS-facing names (the manifest, the Home Screen, tab titles, the desktop window); the in-app wordmark stays the lowercase `stage`. A server may add an optional suffix (Settings > General > App identity; trimmed, at most 32 characters): the manifest `name` and `short_name`, the page's `<title>` and `apple-mobile-web-app-title` (the server writes both into `index.html`, since iOS reads the meta ahead of the manifest) and the desktop window read `Stage · work`, and tabs end with it (`Tasks · Stage · work`), so the page name leads. Blank reads `Stage` everywhere; the desktop window then keeps the app's own name (`Stage`, `Stage Dev`).
- **App identity panel:** Settings > General, after Theme, titled App identity with the meta `this server · every device`. First the App name field: a Bench Gray mono `Stage ·` box joined to a mono input (at most 320px wide, no placeholder, 32 characters at most); while blank a small secondary `Use <machine label>` button follows it (only when the label fits), and the hint reads `Blank reads Stage. …`; with a suffix the hint names the result (`The installed app, desktop window and tabs read Stage · work.`). It saves 450ms after typing stops, on blur or Enter; a failed save keeps the typed text beside its error. Then the icon: left, a Bench Gray preview box: the icon at 96px (app) and 48px (dock), the 16px tab icon idle and with needs input, each over a mono Slate caption. Right: Style (Segmented: Default, Tile, Badge, Tile + badge; `Both` on phone) with a one-line Geist hint, then the color (`SwatchPicker`: 32px square swatches with a 3px inset fill, a check in the swatch's foreground on the picked one, Ink border picked, 35% opacity disabled; labelled Tile color, or Badge color under Badge) and Initials (a 96px mono input, the derived initials as placeholder, hint `Blank uses DE from devbox.`) for badge styles. Every pick applies at once (no Save): the preview draws the pick before the server answers, initials apply 450ms after typing stops or on blur, and a later pick wins over one in flight. Leaving Default (or badging an Ink tile) moves the color to Cobalt so the change shows. A Slate hint warns that installed web apps may keep their old name and icon. On shared servers it also says the app name, icon and machine name are public. In the web app, **Still seeing the old app icon?** offers the saved 512px PNG for the Mac Dock and explains how to update Safari web apps on Mac, iPhone and iPad and review changes in Chrome. Members of a shared server see it read-only with `Only admins can change the app name and icon.`
- **Raster provenance:** the web app's PNGs and favicons are drawn by the server at request time (no files in `apps/web/public` but `logo.svg`). The desktop icons are generated: Stage from `logo.svg` with `rsvg-convert`, Stage Dev from the server renderer (`server/internal/appicon/cmd/appicon-png -dev`: Lemon with a DEV plate). See [desktop icon generation](docs/desktop.md#app-icon).

### Harness marks
Each harness draws its own mark (`Mark` in its `src/harnesses/<kind>/` registry entry), twice: once as its brand gives it for light backgrounds and once for dark; the theme shows one (`theme-light-only` / `theme-dark-only` in `index.css`). Marks and machine icons identify where work runs.
- **T3 Code:** the "T3" tile, squared: black tile with white letters on light, white tile with black letters on dark.
- **Claude Code:** the Claude spark in #D97757 on both.
- **Codex:** the OpenAI blossom, black on light, white on dark.
- **OpenCode:** its frame mark, #1F1F1F frame over a #D2D2D2 block on light, #EEEEEE over #4B4B4B on dark.
- **Any other harness:** a square terminal prompt in ink (1.33px stroke, square caps) on the 16-unit grid.

Sizes: 12px in mono meta lines and mark rows (sidebar, Projects page, tree rows, palette), 14px on the Session tab, a machine's harness rows and the Connection combobox, 16px leading the Session header (`PanelHeader` `icon`: only the title's text is trimmed to its caps, so the mark and title share one center). A mark beside its harness's name is decorative; a mark alone carries the name as its title and accessible name. A row of marks (`HarnessMarks`) is an overlapped stack in the server's harness order: each mark after the first tucks 2px under the one before, its covered 3px masked off (`.mark-tucked`) for a 1px gap that reads on any ground, the first in front; deeper overlaps cut the OpenCode frame and the T3 tile's letters past recognition. Past 3 the rest fold into a mono `+n`, and the stack carries one label ("Runs on T3 Code, Codex"). Where marks appear: sidebar project rows, the run line on task rows and tree view rows (before the harness name), the tree view's selected-task panel, Session tab and header, tree rows, Projects page rows, a machine's harness rows (and previous connections, the connection drawer heading), the status list, the New task Connection combobox and Add workspace connection picker, both Config panels, the project Workspaces Harness column, and the command palette's task and project results.

**The Harness Mark Rule.** Every harness name the UI prints leads with its mark, prose included, as the machine glyph leads every machine name: `HarnessLabel` (`components/HarnessMark.tsx`) is the 12px mark (decorative) and the name kept on one line with a 4px gap, in the surrounding color and font, its baseline from the name like `MachineName`, so `T3 · devbox` shares one baseline with the text around it. A mark stack (`HarnessMarks`) has no text, so a zero-width strut in the surrounding font lends it one and the marks center on the line in prose and baseline rows. A connection is `ConnectionLabel`: `HarnessLabel · MachineName`, then the connection's label in Slate only when it names neither (`distinctLabel` in `lib/projectGroups.ts`; the default label is the machine's name, so it never repeats it). Dense rows (task run lines, tree rows, sidebar, palette, mark stacks) keep the mark alone with the name in its tooltip and accessible name. Text that cannot hold an icon (tooltips, accessible names, button labels such as Open in T3, and `lib/` sentences) names the harness in words.

### OS names
A machine's OS is words in Slate mono `Meta` (Machines rows: `worker · Arch Linux`), without a mark: its logo is already the machine's icon (see Machine icons). A Linux distribution without an icon reads `Linux`; another or unknown OS reads `Other OS`, `OS unknown`.

### Navigation

- Order: the work first (Dashboard, Tasks, Trees, Schedules), always in view; the rest behind **More**, in this order: Machines, Snippets, Notes, Stats (`components/destinations.ts`, one list for every surface).
- Laptop (from 1024px): the sidebar's views, then the project scope list, with Settings in its footer (see Layout). More is a row like the others with a chevron at its end; it opens in place, starts folded and is remembered per device. Folded, the current page keeps its own row under it, so the sidebar always shows where you are. While a machine needs attention a 6px square in the status tone sits at the end of Machines, or of More while Machines is folded away; the row's tooltip and screen-reader text say which machine and why, in the phone row's words.
- Team (Teams v1, only with two or more memberships; personal and single-team accounts see no team UI): a 32px ruled row under the sidebar's mark header (team name in Geist 500, role in mono Slate, an up-down chevron) and, on phone, the same row at the top of the Projects sheet. Both open the Switch team drawer: one ruled list of name and role, the current team in the active row box with a mono `current`. A switch changes only that tab, announces "Switched to {team}" and focuses the new Dashboard heading. Roles read Team Admin and Member everywhere. Before a team mounts, access screens use the same list: Choose a team, Link unavailable, Access ended, No team yet (Account, Instance Admin for instance admins, Sign out), and a held "Switch to {team}?" confirmation for a link from another of the account's teams.
- Administration (Teams v1): Manage team (`/team`, the active team's Team Admins only) and Instance Admin (`/admin`, instance admins, reachable with no team in the account-only shell) are separate destinations with separate links; account-wide controls (reset link, disable) live only under Instance Admin, and profile and password stay in Settings › Account. Each is a `TabNav` page (People | Invitations; Teams | People | Invitations) of flush panels with ruled rows: name or address in Geist 500 wrapping anywhere, role as mono `Meta`, status as a chip, row actions as small secondary buttons that wrap under the row on phone. Role changes, removal, replace and revoke open a `ConfirmInline` under the row (Cancel focused, actions stacked on phone, danger for removal, revoke and self-demotion); removal copy says the account and other memberships are kept. An invite form is the email field, a Role segmented control (Member default; the first Team Admin invitation shows the role as fixed text) and one primary Create invitation; the issued link shows once in the one-time secret box. A direct route the account may not open shows "Access unavailable", a bad Alert and a secondary Go to Dashboard (Back to Stage without a team), and fetches nothing.
- Invitation and setup screens (`/auth/invite`, `/auth/setup`) keep the access frame: a Teams invitation leads with a bordered definition list (Team, Role, For, Expires), then one form for the stage: Create account and join (with a ghost Sign in to accept), Sign in, Accept invitation (with a ghost Not now), or, signed in as another address, a yellow Alert with Sign out and continue. Accepted, it reads "You joined {team}" with a primary Open {team}. A link that no longer works reads "Link unavailable" with who can issue a new one and, for setup and admin recovery, the owner command in a command box.
- Phone and tablet (below 1024px): five equal tabs, Dashboard, Tasks, Trees, Schedules and More, and no side menu. More opens a bottom sheet over the tabs with the settings menu's content at touch sizes (44px rows ending in a chevron, a full-width Theme control); Machines, Snippets, Notes and Stats lead its links, then Settings and administration. Machines ends in how the machines stand, as `StateText`: `3 online`, or in grey `2 online · 1 offline` while one is away. One machine that needs attention goes on a line under the label: its name (cut first when long) and why (`studio · T3 expired`, `studio · overloaded`); several are a count in the worst tone (`2 need attention`). The row always opens Machines. Its tab is the current one while it is open and on the pages opened from it, and closes it again. The project row opens the Projects sheet, also over the tabs: the Team row, then, while a project is scoped, a bordered Project settings row (16px cog, label, chevron) that opens the project page, then the scope list (56px project rows; the Projects arrow opens the Projects page). Any navigation, a pick, a drag down, the scrim and Esc close either. `/more` redirects to Settings.

### Pull to reload
On phones and tablets, in browser and installed PWA, a single-finger downward pull from the document top reloads the current URL when released at 80 CSS pixels. Below that distance it cancels. Controls, focused editors, nested scrollers, drawers and the palette keep their gestures; horizontal intent, multitouch and navigation cancel the pull.

A downward pull moves page content with increasing resistance, bounded below 112px; the 80px trigger reveals 56px of space beneath the header. Header, bottom tabs and the action bar stay anchored. A single pointer-transparent Paper/Strong Hairline indicator sits below the active header. Geist copy changes from “Pull to reload” to “Release to reload”, then “Reloading…” with the square busy spinner. On release or cancellation, content settles back over 180ms; the reloading indicator remains visible until navigation completes. State changes announce politely; reduced motion skips the settling animation and keeps the spinner still. Full reload clears unsaved drafts and requires connectivity.

### Stat strip (signature)
One bordered row of state counts that doubles as the Tasks and Trees filter (`?state=`). Each cell shows a square tone marker (only when the count is non-zero; Running's is live, see Chips), a bold tabular count and a mono label; zero counts go Slate. The selected cell fills its tone at 10% with a 2px inset bottom bar and colors the count. Cells: Needs input, Review, Ready (idle tone: ready work waiting for Start), Pickup (idle tone: ready work run by agent, waiting for an agent), Failed, Running, Backlog (untimed backlog not ready). Counts follow the Tasks tree filter. Laptop cells sit left with a "click a count to filter" hint right once the strip itself is 1152px wide, and Clear filter in its place while one is on (`clear` from 960px), so neither spills past the strip when the sidebar is wide; phone keeps one row (about 58px): cells sized to their content (count over a 12px short label at full tracking, 14px sides) scroll sideways with no scrollbar, a 28px fade to Paper at the right edge while more cells lie past it, and a selected cell scrolled into view. Completed work has no cell: it is its own view. The Trees view strip uses the same cells by each tree's next step: Needs input, Review, Ready, Failed, Running, Waiting.

### Stats
`/stats` (under More): how much work got done, for any dates. Ink on Paper, with no panel around the breakdown: the only color is the marks that name a project, machine or harness. All of it is in the address (`lib/period.ts`, `lib/stats.ts`).
- **Header:** the actual days as the `//` line (`1 to 29 Dec`) and the Period picker as the action; below 1024px the picker is the page's first row.
- **Totals:** one framed strip (Strong Hairline, panel radius) of five cells (Tasks completed, Trees finished, Sessions, Agent hours, Pull requests) with hairlines between them, its sides level with the title, tabs and rows; each is a Headline figure over a small Slate label, and the picked one takes an 8% Ink tint and an Ink label. They follow the dates and the project scope only. Phone: two cells, then three. A figure that was never recorded is an en dash, not 0.
- **Groups:** folder tabs for the groups that apply to the picked total: Project, Model, Machine, Harness, or Repo, Status, List for pull requests (no Project under a project scope). A filtered group's tab becomes a solid Ink chip with its value and a cross that clears it, and `262 of 593` ends the row (phone: under it).
- **Ranked list:** 36px rows, no rules: the value named as anywhere else (mono), an 8px Ink bar against the largest, the figure, a Slate share of the total; phone puts a 6px bar under the name. Seven rows, then `7 more`. A row is a button that filters to it and opens the next group; the last open group's rows do nothing. Work without a value reads `Not recorded` in Slate.
- **List:** each pull request by its task (linked), then its state's icon, `app#406` (linked), state and day in mono Slate; Load more by 50, up to the newest 200.
- One plain Slate line above the rows only when a number needs it: agents that ran in parallel, a tree counted under several values, the day pull request recording began.

### Period picker
`Day | Week | Month | Year | All` (Segmented), then a joined stepper: a chevron each way around the period's name (`Today`, `Last week`, `December`, `14 to 20 Dec`; the year only when it is not this one). An arrow is disabled where nothing was recorded or past today. Changing size keeps the last day shown. The name opens a one-month calendar (weeks start on Monday): two days, in either order, make a range that arrows step by its own length, with no segment pressed. Picked ends are Ink, the days between Bench Gray. One tab stop: arrows, Home, End, Page Up and Page Down move the day. Phone: two full-width rows, the calendar as wide as them.

### Tasks view
The place to browse work. Header: New task (laptop; phone uses the top-bar button). Controls row: `Open | Completed | All` segmented left (`?view=`), `All tasks | Not in a tree` right (`?tree=none`; phone `Any | No tree`, so two All options never sit side by side). Open view: the stat strip, then the state groups listing every task, tree members included (their meta line links the tree). Completed view: one `COMPLETED` panel of every completed or closed task, newest first, under a day band (`DayGroups`: a Bench Gray `ListDivider` reading "Today · Tue Dec 29", "Mon Dec 28"; no count, since a day may go on in the next page; the first band shares the panel header's rule). All view: one Tasks panel, newest created first. Trees have their own view (`/trees`).

The Awaiting review header carries a ghost "Complete all `n`" from two listed review rows (the listed rows only; the project scope applies). It previews every row, then confirms inline in the header: mono "Complete 6 tasks?", "Starts #12, #13" when auto dependents start, primary Complete, ghost Cancel (wraps on phone). Rows complete in turn, each lingering like a single Complete; blocked or failed ones list above the rows as red mono `#12: reason` lines with a ghost Dismiss.

### Work row (signature)
Every task, tree and schedule in a list is the same row (`WorkRow`, `components/WorkRow.tsx`), so each kind of detail has one place in every list. The whole row opens its item and washes on hover (see Row hover). Four parts, top to bottom:

1. **Place** (`text-meta-sm` mono, 18px line): the kind as a 12px glyph and its word, `Task #51`, `Tree`, `Schedule`, in Slate (`need-fg` while it needs input), then `private`, the project (Ink Text, linked), the tree and the origin. Cut at its end, so what matters most comes first.
2. **Title** (Row Title), from the row's left edge.
3. **Status** (`text-meta` mono): the state lead (`StateLead`: a 7px square marker and the state's word in its tone; `ready` and `active` in Ink Text), then its details, each behind a Slate `·`.
4. **Run**: machine, harness mark, model, effort (see Task row).

Phone (below 768px): four lines, the age at the right end of the place line. From 768px: three lines, status, age, details and run on one line; no columns, at any width. The glyphs that lead the place, status and run lines share one 13px slot with a 4px gap, so their words start on one edge. Mono lines tighten their word spaces (3px on phone, 2px wider up), so the dots read as separators.

**The Action Slot Rule.** A row's main action always has one size (`slotClass`: at least 84px wide on phone, 76px wider up) and one place, the row's right edge: beside status and run on phone, centered on the three lines from 768px. Lesser actions (Deny, Review, the Open icon, pause) sit left of it and never take its place; without a main action the slot stays empty on laptop. Phone shows only actions that can't wait for the detail page; a row with none gives its lines the full width. Everything else a row says (a request, a reply, an error, why Start is off) prints on full-width lines under the row, so it never moves the slot.

`WorkRowsSkeleton` loads on the same grid. The inbox uses a smaller cut of this row, `CompactWorkRow` (see Notifications drawer).

### Task row (signature)
A work row (see Work row). **Place:** `Task #51`, `private`, the project (`ProjectLabel`), then on the Dashboard and in Tasks a member's tree (tree icon and title in Slate, opening the tree with the task selected, `/trees/:id?task=:taskId`), then from 768px where it came from (`from schedule`, linked, or `by agent`). **Status:** the state's word (unstarted work reads `ready` or `blocked`, never "backlog"), its age, its status tag, what it is blocked on (`on #3 +1`, linked) or its closed needs, `ran 35m` once it ended, `archived`, then from 768px its finished tree (`tree completed`, `tree closed`, linking it), provenance, session activity, `review required` and `run by agent`. The run line (`TaskRunLine`) says where and how the task runs. It leads with its connection's machine as `MachineName` (the machine icon in its color and `devbox` in Ink Text; screen readers hear "on devbox"), on every task with a known connection, one machine or many, then a Slate `·` and the harness's 12px mark (its name for screen readers and in the tooltip, printed only when no model or label follows), the connection's label in Slate only when the machine is unknown and another live connection runs the same harness (a machine runs at most one active connection per harness), then the model and every non-default choice (option values, a boolean as `Worktree on`, permission, mode) in the harness's own labels in Ink Text, separated by a Slate `·`; no chosen model says nothing. Raw ids stand in until the connection's capabilities answer. Its tooltip spells the whole config out with labels ("Claude Code · Model: Opus 5.5 · Reasoning effort: High"). The `replaced` chip follows it on a replaced connection's task. Blocked rows get no Start (Start early lives on task detail and the tree view). A completed row shows the acceptance time and elapsed run time, for example `completed · 3h · ran 35m` (exact times on hover; `ran` is omitted until the run span is known). Needs-input rows turn their kind yellow (The Needs Input Mark Rule); Open (short for Open in {harness}, its accessible name) is the primary action, unless Stage can answer the session's request on the row (see Requests). When the host has nowhere to open the session but it has a resume command (Codex), the row prints the command with its copy button on a line under it, hidden while confirming or just completed. Last errors print as a truncated red mono line under the row.

Review rows (finished run, not completed) act Complete in the slot (primary, one click, empty note), Review (secondary, opens the completion drawer) and the Open icon left of it. A blocked completion prints its reason as a red Alert under the title. When unclaimed auto dependents would start (tree open), the actions turn into an inline confirm: mono Slate "Starts #12, #13", primary Complete, then ghost Cancel in the slot, so a second press where Complete was starts nothing. On the Dashboard a completed row lingers in Awaiting review for 6s with an ok `completed` chip and a ghost Undo (reopens) in place of its actions, then moves to Completed; the state change in place is the feedback, no toast; "Completed #12" / "#12 back in review" go to a polite live region. The State panel shows the acceptance timestamp as “Completed”. Evidence shows `Session: <id>` or “No execution reference.” After Branch and Pull request, a report's evidence adds mono lines `Commit: <sha>`, `Reported by: <label> (<harness>)` (linked to the reporter's session URL when it is http(s)) and `Links:` with one `<label>: <url>` line each; only http(s) URLs become links (`ExternalLink`), anything else stays text. An agent-run row's claim line (`AgentRunLine`) reads `agent · <harness> · <name> · +N sessions · reported 12m ago`: the reporter's harness in Ink Text, the name (the reporter's label, else the session title) linked to its session when the reporter's URL is http(s) (a URL with no name links `session`), `+N sessions` only while other sessions are listed, and `no session` only when the claim names no session and no reporter; rows truncate it with the whole line in the tooltip. "Finished elsewhere" takes an optional Commit (mono) beside Pull request. Accepted results use fixed copy for user completion and historical migration. Inferred completion uses the task harness’s descriptor copy, with “Completed automatically when its harness closed the session. This result stays unchanged when execution continues.” as the fallback. Inferred completion metadata uses the descriptor’s `via` label or “via harness”.

Every list (Dashboard, Tasks, Project detail, Completed) uses the same task row, scoped or not.

**Phone task row (below 768px).** A pointer, not a record. The title is one line, cut with an ellipsis; its hit area covers the row (links and buttons sit above it). `private` comes ahead of the project, so the cut never hides it. The origin, finished label, provenance, session activity, `review required` and `run by agent` wait on task detail. The one action is the row's primary: Answer (or Allow and Deny, else Open) while it needs input, Complete while it waits for review, Start or Restart, Release on an agent run (not while it needs input), Undo while a completion lingers. A secondary Open, Review, the resume line and the claim line wait on task detail. Under a needs-input row sits the approval summary or the reply preview; an agent run's latest note takes that line too. A disabled Start's reason prints there as a Slate line, never beside the button.

Finished work: the Dashboard and the Open views never list completed, closed or archived work. Completed lists what was completed or closed, archived or not; archive only hides, so archived work with no outcome is only in All. Project detail's Tasks panel header carries a small `Open | Completed | All` segmented control beside the state select. Task detail's action row ends with Archive (secondary; standalone tasks only, disabled with "Pause the task first" while active) or Unarchive when archived, then Delete (danger, far right) only while the task has never started; an archived task adds a plain `archived` header chip. The palette lists closed tasks and trees too, each with a plain chip (`archived`, `tree done`, `done`).

### Task detail

The shared title, flag chips and needs-input alert sit above **Task** and **{Harness} session**. Task opens at `/tasks/:id` and the current Session at `/tasks/:id/session`. Task holds Stage’s actions, prompt, images and handoffs, accepted results, State, Tree, journal, timeline and Config. The Session tab leads its label with the task's 14px harness mark. Session starts with a ruled header (its title led by the shown attempt's 16px harness mark) containing the harness, attempt, state, reason, session title and ID, session actions and the session details. Requests lead the session content when input is pending, followed by Message, Last word, Recent activity and optional harness sections. Usage sits to the side on laptop; without it the main column takes the full width. Before a session is recorded, show the empty state and launch details. Launch recovery lives on Session.

Phone and tablet use one column, with State ahead of the Task prompt. At 1024px both tabs use a fluid main column and a 340px side column. Below 1024px the action bar carries Start/Restart, Pause, Resume, Release or Answer on Task, and Answer, Open/Copy resume and declared actions on Session, as available; the Task tab's page menu holds Edit, Duplicate, Copy link, Archive and Delete, the Session tab's Copy link. Both views keep Answer reachable while the current session needs input.

### Last word
A read-only view of the selected session’s latest assistant reply.
- **Row preview:** needs-input and done rows only (task rows and external session rows). An agent-run row (its claim open or reported, not completed) previews its latest note since the claim instead (`agentRun.lastNote`), in any state, running included: its progress. One line of Geist 13px Slate prose with an ellipsis, full preview in `title`, no marker or label. It takes a full-width line under the row; phone shows it on needs-input rows and agent runs only.
- **Panel:** "Last word" in the Session tab’s main column, with the reply’s relative time (mono, exact time on hover) and Copy in the header. The body renders sanitized markdown (`.prose-reply`): Geist 14.5px at 1.55 leading, 75ch measure, headings at body or title size (never competing with the page H1), square Slate list markers, inline code and code blocks in mono on the Bench Gray panel with hairline borders (code blocks scroll sideways, prose wraps anywhere), hairline tables and rules, and a 1px Strong Hairline quote rule. Raw HTML shows as literal text. A truncated excerpt ends with a hairline-ruled mono footer, "Excerpt. Full reply in {harness}", linking to the session. Hidden until a reply has been read.

### Prompt

First panel in the Task tab’s main column. Preserve mono text, Copy, six-line clamp and Show all / Show less. Launch notes, images and handoff sit below the text. A blank prompt reads "No prompt. Stage sends the title when it starts." and offers no Copy.

### Transcript

Full conversations stay in the harness. Where the harness declares `activity`, Session shows a bounded Recent activity panel. It has a plan checklist, changed files with addition and deletion counts where reported, and ruled feed rows with kind icons, mono previews, status and relative time. Truncation adds “Older activity in {harness}”. “Full transcript in {harness}” reuses the header destination. The current session polls every five seconds while visible and running or waiting for input, and also refreshes when the harness pushes a queue or usage change. A past attempt reads activity once per visit. [Session surface](docs/adr/0014-session-surface.md)

### Alert
Tinted callout: tone border at 50%, tone fill at 9% over surface, a 7px square marker, 13px text, actions right. `need` for waiting-on-you, `bad` for errors.

### Start control and schedules
The task drawer's Start segmented control (Now / Backlog / Repeat for a new task; Backlog only for a new task joining a tree with needs, Now / Backlog for a new tree root (schedules take no tree); hidden when editing; there is no At time (no one-shot starts) and no After task: order lives in trees) decides what the single primary footer button does, and its label follows: "Save & start", "Save to backlog", "Save schedule". Repeat shows a preset segmented control (Hourly, Daily, Weekdays (Mon-Fri on phone), Weekly, Cron) with its minute, time, weekday or raw cron field, a zone select and a Bench Gray mono box with the summary and the next three fires from the server. On phone the segmented controls fill the width in equal cells with short labels.

The drawer's Connection and Workspace fields (`TaskDestination.tsx`) open a new task or schedule on this device's last created destination (preference storage), else the default connection; the `default` chip stays on the default only. A form with a project that connection lacks opens on one that has it and explains in the Connection hint, plain Slate: "No stage workspace on T3 · travelbook. Using T3 · devbox.", gone once a connection is picked. Changing connection reselects the same workspace when the new one lists it; a miss takes the Workspace line: "No matching workspace on devbox. Choose one." A carried or remembered choice that lands says nothing: the values and the path line are the feedback. While it settles, the Workspace control and its line are bars; "Discovering workspaces…" shows only after Refresh workspaces. No new color or component.

A backlog tree member (or a new task joining a tree from the tree view's Add task, whose drawer opens with a plain Alert "Joins tree X, needing #3. It waits in backlog until its needs are completed.") shows a `TREE START` select: "Inherit (tree: auto)" (names the tree's mode when known), "Auto: starts when its needs are completed", "Manual: reads ready, you start it". Inherit saves as no override.

A schedule is a work row (see Work row). **Place:** `Schedule`, `private`, the project. **Status:** `active` or `paused` (hollow), the next run (`in 3d`, exact time and zone on hover; the age's place), the summary (its zone on hover), then from 768px `run by agent` and the last run as plain meta (`last #131 finished`, linked). **Run:** where its runs go, as a task's run line. A last run that failed, was interrupted or blocks the next fire shows on phone too, its state word tinted; a blocking run adds a tinted "skips while #208 runs" or "skips until #214 is answered" line under the row (not while paused). Run now takes the action slot, Pause or Resume is an icon button left of it. A healthy schedule row carries no state color. A spawned task's place line links its schedule (`from schedule`). Stage adds a "Scheduled · next 24h" group between Backlog and Completed listing the schedules due in that window, soonest first; it has no stat strip cell. Schedule detail: Run now (primary), Pause, Edit, Delete (danger, confirm dialog); Runs in the main column, When / Config / Prompt panels in the side column.

**Review required marker.** A done task not completed whose effective review is required ([ADR 0026](docs/adr/0026-review-policy.md)) adds plain mono Ink Text "review required" (no box, no tone; a tooltip explains) on the status line in task rows (Dashboard included) and under the time in state in tree list rows; the "to review" chip keeps the color. A tree that requires review ends its status line with it. The setting itself: a "Review" select in the task form and the tree side panel (Inherit naming the tree's value, Agent may complete, Review required; editable in any state), a two-way segmented control "Agent may complete | Review required" ("Agent completes | Review" on phone) beside Auto | Manual in the tree header, and a Review row in task detail's Config panel (` · from tree` when inherited).

### Tree view
`/trees/:id` shows the tree title with its outcome and archive flags, then the project context and tree ID. A ruled strip shows Total tasks, Completed, Running and Pending, including zeroes, above the segmented state bar. Pending includes ready and blocked backlog members. Nonzero Needs input, To review, Failed and Closed counts follow the bar. A compact copy of the four counts, plus a purple `n to review` when nonzero, stays at the top while scrolling in every view, below the phone header. On phone the page menu holds the More menu's actions and Copy link, the flags sit under the meta line, and Reopen tree is the action bar. Last activity stays visible. Tree details expands to show projects, levels and creation time, plus the runner and review policy for a finished tree. Copy link sits beside the title, before the outcome and archive flags; a More icon sits at the top right (popover: Rename (inline form above the H1), Add existing task, a Strong Hairline divider, Mark done, Archive tree, Dissolve tree in red, Delete tree in red only when the server permits deletion; Dissolve and Delete open a `ConfirmDialog` ("Delete this tree and its 4 tasks?" "None has started. This can't be undone."); Mark done and Archive apply at once and, while a member is launching, running or needs input, sit disabled with a mono Slate reason under the label, "#4 is running"). An open tree has no other header actions. Under the header, the `WHO RUNS IT` panel (How they differ, ghost, in its header) holds two choices, Stage and My agent: each a square radio with a Geist 500 name and a Slate line saying what it does, side by side from md and stacked on phones, the chosen one on Bench Gray. Under a Hairline come the run settings, Runs on and Review (Agent may complete | Review required, `Optional | Required` on phones, its meaning on hover), as label/control rows below 1024px. The main action follows the choice: Start ready `n` for Stage (hidden when nothing is ready), Copy for agent for My agent (with a secondary "Start ready myself" while something is ready), right of the settings on laptop and in the action bar below 1024px. When an agent runs it, a last row shows the prompt on one line (it expands) with Full brief. A standalone backlog task has the same panel without the settings; its main action (Start, or Copy for agent with Start secondary) sits in the page's action row. Add task (secondary, small; "New task after #4" while a node is selected, opening the New task drawer prefilled with the tree and that need) sits in the `TREE` panel header before List | Graph. A done or archived tree drops the panel, Add task and the structural menu items (and the status it already has); a secondary Reopen (or Unarchive) is its one header action, a mono Slate line under the header reads "Marked done Nov 16. Remaining tasks won't start." (or "Archived Nov 16. ..."), graph rows lose Start and Retry (Open in T3 stays), and the side panel's node controls read only ("Reopen the tree to change needs.", no Remove from tree). The state change in place is the feedback: no toast.

- **Graph list:** the `TREE` panel is one ruled row per member in level order (roots first; a level orders by the mean position of its needs, then id), a Strong Hairline rule between levels. Laptop columns share one subgrid: level (Slate mono `L2`, first row of a level only), state chip (`NodeChip`; ready / blocked idle, dashed while backlog), mono `#id` and the title (Geist 500 14px, truncated; the project (`ProjectLabel`, linked) on its own line beneath the title for every task, including single-project trees and phones, then a Slate `·` and the run line (see Task row)), needs (mono `#3 #5`, a failed need in red with "blocked by failed #5" on hover; `root` for a root), time in state right-aligned (Ink Text mono; Waiting Yellow text while it needs input), then one action: Open in T3 (needs input) > Start (ready; a blocked node's Start arms "Start before #3, #5 complete", which keeps its needs) > Retry (failed) > Open in app. A Paper column header row (Slate Label) tops the list. Lines under the title indent past the kind mark. Rows are at least 52px and grow for wrapped project names. A narrow list (the list's own width, phone or a narrowed list) prints two lines with the action right, centred on both and no level label: `#id` title (truncated, its hit area covering the row), then one mono line cut at its end, indented 22px under `#id`: the state lead (as on phone task rows: tone marker, hollow while not started, and the time in state, `ready 3h`, `waiting 6m`; `blocked`, `to review` and `completed` say the status instead), `needs #3` while blocked, `review required`, the project only when the tree spans several, then the run line. The claim line waits on the side panel and task detail. A disabled Start's reason prints as a Slate line under the row.
- **Time in state:** "running 18m", "waiting 6m" (needs input), "done 22h ago", "failed 3h ago", "ready 3h", "queued 2d" (blocked or plain backlog). Counted from the task's `stateSince` (latest event into its state); exact time on hover, plus `ran 35m` for done.
- **Row states:** needs input turns the kind mark yellow (The Needs Input Mark Rule); the selected row a 1px Ink Text outline inset 2px. Rows and graph boxes wash on hover (see Row hover).
- **Layout:** a small List | Graph segmented control sits in the `TREE` panel header (List by default; Graph at `?layout=graph`, kept next to `?view=`). Rows and boxes take the Row Wash on hover and press; the title never underlines. The panel meta reads "click a task to edit" (list, laptop), "steps run top to bottom · click a task to edit" (graph, laptop) or "tap a task to open it" (phone, closed trees only: open trees give that room to Add task). On lg+ the title selects the row or box; below lg it opens the task.
- **Graph:** a top-down layered graph in the same level order as the list. Each level is a band with an 88px step gutter: Ink Label `STEP 2`, then a mono line `now` (Sky; any member launching, running, needing input or ready, and the band takes a 5% Sky tint), `done` (every member is completed) or `waits` (Slate), plus `3 parallel` when the level has several members; Hairline between bands. Boxes are 248x80, flat Surface with a Strong Hairline (Sky while running or launching, dashed while backlog, a solid Waiting Yellow border and yellow kind mark while it needs input, the selected box the inset Ink outline). The top row has one specific state chip (`ready` or `queued` for backlog) and a bare elapsed time (mono, Waiting Yellow while it needs input, exact time on hover). The second row has mono `#id` and the title (Geist 500, truncated, full title on hover). The last mono row has the project (`ProjectLabel`, unlinked: the box is the target), a Slate `·`, the harness mark, and the saved model and effort or variant. `Defaults` covers both inherited settings, `Default` covers one, and a known inherited value appears in the tooltip. Unassigned tasks say `No harness yet`. Long project and model names truncate, with full metadata on hover and in the accessible task label. Arrows run from each need's bottom centre to its dependent's top centre: solid Ink 1.5px once the need is completed, dashed Slate while it has not, dashed Red when it failed. Rows centre on the widest level; wider graphs scroll horizontally (phone included). Boxes sit in the DOM in level order, so Tab follows the execution order.
- **Side panel:** lg+ only, 340px, shown only while a node is selected; with nothing selected the `TREE` panel spans the content width. It sticks below the compact counts while the page scrolls, so selecting a row far down the list shows it without moving the page; capped at the window height, its header stays and its body scrolls. A row's title or its Review (which opens the Complete drawer) selects the node. The selected node lives in `?task=` (written with history replace, cleared on close), so task detail's Open tree returns to it; below lg the row keeps its selected outline. The selected node (`TASK #4` header with a mono `Open →` link to task detail and a ghost close that hides the panel): its title and project, a `STATE` section (the State picker, a Slate line saying what the state means, then the node's one action: Start (primary), Retry or Open in T3), then the Tree node controls (see Tree panel) and Remove from tree.
- **Activity:** the Activity view's `ACTIVITY` panel reads the durable event journal at full content width, newest first, twenty per page with Load older entries. Ruled rows use mono timestamps, immutable entry links, event labels and task/source-session links; moving events link both trees. Task links open task detail even after a member leaves. Truncated entries fetch the full record. A muted history-start notice explains that tree events begin at journal rollout and earlier task history remains on each task.
- **Views:** Tasks | Journal | Activity below the header, Tasks by default, Journal at `?view=notes`, Activity at `?view=activity`. Tasks retains the graph and side panel. Journal and Activity fill the content width. The entry draft survives switching tabs.
- **States:** five pulsing skeleton rows while loading; only a deleted or unknown tree is a 404 page ("Tree not found", Back to trees). Empty and dissolved trees retain their archived identity, journal and history. Dissolve detaches tasks, archives the tree, and stays on its page. A completed tree shows the completed chip; a done or archived tree its plain chip. Delete is shown only when server eligibility permits it, including protection for recorded work by departed members.

### Journals
A tree's Journal tab and the task detail main column share one ruled `JOURNAL` panel. The composer leads with a snippet-aware textarea, an optional category select (Uncategorized, Finding, Decision, Blocker, Outcome) and one primary Add entry button. Tree composition defaults to This tree, with current tasks available in a Save to select; task detail saves to that task. A short hint explains ownership: task entries move with the task, tree entries stay. Closed work accepts entries without reopening or scheduling. Entries are append-only, with a 16 KiB UTF-8 byte limit and an inline byte count. Submission failures preserve the draft and retry key; only success clears it. A task that leaves during composition requires choosing the destination again.

Below the composer, Entries | Events | All defaults to authored entries. A category select (All categories, Finding, Decision, Blocker, Outcome), literal text search and (tree only) task-ID filters apply with Filter; Clear resets them. Entries are newest first, twenty per page, with Load older entries. Each row shows its permanent entry link, timestamp (exact on hover), category or event label, owner, attempt when present, and available source task/session and moved-tree links. Markdown uses the existing sanitized renderer. Previews are bounded to 600 runes; Read full entry fetches the immutable record and Show preview collapses it. Deep links use `?entry=<id>#journal-<id>` (plus `view=notes` on trees) and load that entry even outside the current page or filters.

Loading uses pulsing bars; errors keep the composer mounted and offer Retry. A stale tree cursor explains the membership change and offers Reload entries from the first page. An empty filtered list invites an entry or a filter change. The event view identifies the start of tree history. The New task drawer offers First journal entry; task editing has none. Schedules keep a Journal entry template, copied into each spawned task as its first entry. Duplicates do not copy journal entries.


`/trees` (sidebar Trees under Tasks; a phone tab between Tasks and Schedules; follows the project scope): header with an `Open | Completed | All` segmented control, as on Tasks. Open view: the Trees stat strip and an Active panel (open trees with work left, Needs input, Review, Ready, Failed, Running, Waiting order, then oldest created first). A stat cell lists only its group. Completed: one panel by day, as on Tasks, each tree under the day its last member ended. All: one Trees panel, newest created first. Each Tree row's task count (`16 tasks`, first in its compact counts) is its fold toggle: a 12px Slate chevron before it, text and chevron Ink on hover, no fill, the hit area padded past the text so the row keeps its height, `aria-expanded`. It expands the members in place as the tree view's graph list (level order; a member title opens the task). While that list is narrow, its rows nest: they step in 22px so their kind marks sit under the tree's title, with rules and the needs-input edge still at the row edge. The wide list keeps its columns, which already set members apart. The title aligns with the panel header label. An empty line per view.

### Notes
`/notes` is a list beside the open note from 1024px (17rem, 22rem from 1280px; the list panel is sticky and its rows scroll), and two pages below it: the list is a tab page, a note a stacked page. `components/Notes.tsx`.

- **List panel.** Open | Archived in the header, a search field, then on Open a quick add row ("Add a note, press Enter": a plus and a bare field across the row; Enter makes the note and, on laptop, opens it). A note row is one link: the title (Geist 500 body, a pin at its end when pinned), then a mono Slate line with the project (only without a project scope), `3 left` or `all done`, `private` and its age at the right edge. The open note takes the active row style. A project page's Notes panel uses the same rows.
- **Note.** Title (20px, the page headline on phone), then a mono line: project, the linked task as a bordered `#12 Title` tag, `3 left`, `edited by agent 12m ago`, an `archived` chip. Edit and a More menu (Pin, Create task…, Copy link, Copy markdown, Archive, Delete…) sit right; on phone they are the bottom bar (Create task, Edit) and the page menu. With every box ticked, a ruled line reads "Everything is ticked." with a small Archive note button.
- **Text.** The reply markdown styles plus `prose-note`: a checklist item's 16px box takes the marker's place and its details align under its text. Boxes tick in place, with a 44px target on phone. A ticked item is Slate with no strikethrough, since its details stay useful.
- **Editor.** Takes the note's place: Title, Project, Linked task, then the markdown in a mono field with a Checklist item button; Enter continues a list. Nothing saves until Save (Ctrl Enter); leaving with changes asks first. If the note changed meanwhile, a need Alert offers Discard mine and Save mine.
- **On a task.** A Notes panel above the Journal shows each open linked note in full, boxes tickable, with Add note in its header (in the action row while there is none). The State panel adds "3 left for you in Notes. You can still complete the task."

### Tree row
A tree in a ruled list (the Trees view, Dashboard groups, Completed) is a work row (see Work row). **Place:** `Tree`, `private` (its tooltip as on task rows), its member projects (`ProjectLabel` `compact`: the one project linked, else `[glyph] 2 projects`; `No member projects` when empty). **Status:** its next step in that step's tone (`2 ready`, `1 running`, `n to review`), or its outcome (`completed`, `closed`) once finished; its age (last activity, or when it finished; the exact time and its creation on hover); then how far it is, `3/7` completed and the compact state bar, one fold toggle for its members where the list holds them; then `archived`, and from 768px `run by agent` and `review required`. **Run:** its members' machines (`devbox`, or `devbox +1` with the machine of the latest task activity named and the full list on hover) and their harness marks (one harness prints its name); with unstarted members, laptop shows their run target boxes instead (see Run target boxes). Action slot: View (primary, opens the tree) when a member needs input, Start and the ready count (primary, starts every ready member) when any is ready, else none: the row opens the tree. A disabled Start's reason prints under the row.

Segmented state bar: an 8px tall row of square cells with 1px gaps, one cell per member (one stretch per state above 30 members), finished work first: completed (ok), to review (review), running, needs input, failed, ready (idle fill), not-started backlog (hollow, Strong Hairline outline), cancelled (idle at 45%). One `role="img"` label carries the counts ("7 tasks: 1 completed, 1 running, ..."). `compact` (tree rows): a 6px bar of fixed width (56px on phone, 72px wider up), one stretch per state above 12 members.

### Tree panel
A tree member's task detail says where it sits and how to get back, before any action. The meta line reads `// api-kit / Ship auth / task 12`, the tree title linked and underlined at rest (Strong Hairline underline, Ink on hover). Between the header (and its flag chips, when any) and the action row sits the stepper (`nav`, label "Tree"): one 1px Strong Hairline box on Paper, 38px tall (44px on phone), in three cells split by Hairlines. The outer cells link the previous and next task in level order: a chevron, with `#id` and the title from md; dim at either end. The middle cell (240px from md, the rest of the width on phone) shows the tree's state bar with this task's cell taller, a mono `4 of 11` and the switch glyph, and opens the whole list: a popover under it from 1024px, a bottom sheet below. Above 30 members the bar draws one stretch per state, without this task's place. The list groups members under Label step headings (`STEP 2 · 2 IN PARALLEL`), Strong Hairlines between; each row is the state marker, `#id`, the title and the mono time in state, and the current task sits on Bench Gray in an Ink outline, focused and scrolled into view (arrow keys move). Open tree (the popover's header, the sheet's footer, beside the closed chip when done or archived) opens the tree view with this task selected (`/trees/:id?task=:taskId`).

The side column opens with a `STATE` panel (the State picker and its Slate meaning line; below lg it sits right under the action row instead), then the `TREE` panel, which holds only the shared Tree node controls, each a hairline section with a Label header:
- `NEEDS · n`: one line per need (`#id` title, its chip, a ghost remove while backlog) and a cycle-safe "Add a need…" select; a root says "None. It is a root: it starts when you start it." Outside backlog: "Needs change only while it is in backlog."
- `DEPENDENTS · n`: one line per dependent with its chip ("Nothing runs after it yet." when none), then, while the tree is open, two stacked full-width small secondary buttons, each with a mono Slate caption under it: "New task" (plus icon; "Create a new task that waits for #12.", opens the New task drawer with that need) and "Existing task" (link icon; "Pick one from any project. It moves into this tree and waits for #12.", opens the "Existing task after #12" drawer). Same layout whether or not dependents exist.
- Backlog only: `START MODE` (Inherit / Auto / Manual segmented, mono line naming the tree's mode and what it means).
- Footer: Remove from tree (danger small, confirm dialog naming what happens to its dependents).
Lines open the task here (they select the node in the tree view). A task outside any tree gets a `TREE` panel reading "Not in a tree. Add it to one so it can need other tasks, or be needed." with a small "Add to tree" in the header (an archived task reads "Not in a tree. Unarchive it to add it to one." without the button): a drawer with a radio list (New tree first, then active trees with their meta); New tree adds a title (the task's title) and a Stage | Agent run by; the task joins as a root.

### Handoff
A task's handoff lives in its Prompt panel, because it is part of the message sent; one section per need. Backlog with needs (handoff is always on): one mono Slate line under the prompt, "+ on launch: handoff from #4, #5 (final reply, branch, session link)". Launched: one hairline-ruled section per need under the prompt (and images), each with a Label `HANDOFF FROM #4`, mono Slate `sent HH:MM` (exact time on hover), a small "Copy handoff" button right, a mono char-count line, and a collapsed native `<details>` ("Handoff text") opening the block in the same mono pre as the prompt (max 384px, scrolls). A skipped need prints one mono Slate line, "Handoff skipped: <reason>". No color: it is context, not state. The panel's Copy still copies the prompt only. There is no handoff toggle: every task with needs hands off.

### Launch options
Where a session starts is the harness's own launch options (a new worktree, its base ref, its branch), rendered in the task and schedule drawers' Harness group with the rest of the connection's options, by kind and never by name: `choice` a picker, `boolean` a Harness default / On / Off segmented control, `text` an input with the placeholder "Harness default". Each takes the harness's `label`. Choice values use declared labels when available. Harness default clears the override. Off saves an explicit false. An option with `dependsOn` shows only while its dependency holds (T3's Base ref and Branch only with New worktree on), and a hidden one is not saved. Task detail prints the chosen options once in the session panel. Schedule detail prints them in its Config panel. Run lines and panels list them in the Harness group's order, launch placement last. There is no worktree base picker: a dependent never starts from its predecessor's branch; the handoff names that branch. No color: it is config, not state.

### Run target boxes
A backlog task's run line is four independent inline Combobox boxes (`packages/app/src/components/RunTarget.tsx`, logic in `lib/runTarget.ts`), in the line's order: machine, harness (its mark), model, effort. On a row the line's Slate `·` stands between the boxes, but not after the harness mark, which leads its model. Effort is the model's first declared choice option, under the harness's own label (Effort, Reasoning effort, Variant); a model with none has no effort box. A default model reads a Slate `default model`, a default effort the option's lowercase label. Permission, mode and the launch options stay in the task drawer. Every unstarted task row carries them (task rows, tree members); launched work keeps the plain run line.

Changing a box keeps every other box the new target accepts and clears the rest: a machine without the harness clears the harness, a harness the machine lacks clears the machine, a model the connection lacks clears the model, an effort the model does not take clears the effort. A new connection keeps the same workspace when it lists it (as the task form does), else picks the project's one eligible workspace there (a tree change takes only the latter); with none a workspace box joins the line. Lists say what a pick does (`no Codex`, `not on laptop`, a machine's offline chip). A complete change saves at once and the line offers `undo` for a moment. A cleared box makes the row a draft: the box takes the `need` look (dashed yellow with a need square, named by the box: `model`), nothing saves, Start is disabled with the missing box as its reason (`Choose a model to start`) and `revert` drops the draft. Drafts live for the session, on every row that shows the task. "Harness default" is an ordinary option, so a default is always a choice. Phone: the run line opens a drawer with one field per box.

A tree with unstarted members shows the same boxes, `boxed`, as **Runs on** in the tree's Who runs it panel (under the two choices, before Review), and as its Trees list row's harness and machine line (`hover`). Each box reads the members' shared value, Slate `mixed` when they differ; model and effort apply only while the members share a harness. A pick sets that one box on every unstarted member through `POST /api/trees/{id}/target`; members it cannot complete become drafts on their rows, and a `need-fg` square and count (`1 needs input · #957`) selects the first (links into the tree from the list).

**Auto** is the machine list's first row ("Auto", detail "Stage picks one that isn't busy") when two or more machines run the harness; the box then reads the grey Auto icon and `Auto`, and keeps harness, model and effort. The task form offers it as one Connection row per such harness, tagged Auto, never for a schedule; its Workspace is where the harness and models are read. A started task shows its machine. While every machine is busy the row says so in one Slate line, not red: nothing is wrong. "Busy" is the only word for a machine without room.

**Start on a busy machine** (`StartWhileBusy`, `lib/busyStart.ts`) asks before every Start that would land on one: "studio is busy. Start anyway?", "All machines are busy. Start anyway?" for Auto, or "2 of 5 tasks would start on a busy machine. Start all anyway?" for Start ready. A ruled list gives each machine and why ("5 of 5 runs"); Auto's button names where it goes ("Start on travelbook"), and Cancel reads "Keep waiting" when Stage already waits to start it.

**Machines** is a row at the foot of a tree's Who runs it panel while it has Auto tasks (`TreeSpread`): each machine with its count of this tree's running Auto tasks and, with a limit, its runs ("busy, 5 of 5 runs"), then `1 waiting · 4 not placed yet` at the right.

### Harness group
The task and schedule drawers (`packages/app/src/components/HarnessFields.tsx`, from `TaskForm`) hold one ruled group under the prompt: a Hairline top rule with 12px under it, then a `FieldGroup` legend "Harness · {connection}" (`label-caps`; the connection name carries its machine from two machines up). Its fields come only from the connection's capabilities, in this order: Model, the session's options by kind (effort, variant; see Launch options; a `dependsOn` option only while its dependency holds), Permission, the mode under the harness's `modeLabel` ("Interaction mode" when absent), then launch placement last, on its own row: each `fixed` option (a worktree, Continue in) followed by the options that depend on it (Base ref, Branch). Options keep the harness's order within each group, each labelled by the harness, two columns from 768px and one on phone. Every picker starts at "Harness default"; a saved choice the harness no longer offers reads "id (unavailable)", disabled, with the harness's reason as the hint. Picking a model keeps only the options and permission it offers (options can be per model, as on T3), so nothing from the previous model blocks Save. Saved options the model does not declare (its harness changed its catalog) read as one `need` Alert spanning the grid, "Not offered by {model}: Effort High, Fast mode Off.", named by any declaration of them, with one small Remove; Save stays blocked until then. Loading uses the field skeleton. Retry keeps the draft when the read fails. Reset to harness defaults clears overrides without changing other fields. Manage › New tasks on a machine's Harnesses tab reuses the same fields, model and its options only, under its own Model sub-section; when the models come from a workspace, a Hint under the fields names it. No new color.

When the harness reports an empty model catalog, keep Model first. Show “Harness default” as a read-only value or keep the saved model in its picker. Place Retry beside the value and the harness’s explanation below it in muted text. Retry checks the current workspace in place, preserving the draft. A default launch remains available. When the models arrive, the usual picker replaces this state.

### Capability list
A harness's Manage drawer (`packages/app/src/components/ConnectionCapabilities.tsx`), once the connection is set up and after the harness's setup panels: a flush "Capabilities" Panel (meta `declared by {harness}`) listing what the connection declares in its capabilities' `operations`, one ruled line per declared operation in Stage's fixed order: Start tasks, Stop from Stage, Track existing sessions, Prompt images, Answer approvals and questions in Stage, Send follow-ups (one generic map, `OPERATION_LABELS` in `packages/app/src/lib/capabilities.ts`; never per harness). Each line: the label (Geist, Ink when available, Slate when not) and a right mono Slate `available` / `unavailable`; an unavailable one with a reason adds the harness's reason as a small mono Slate line under it. The panel only shows declared operations that gate user controls. It takes no space when none are declared. No chips, markers or new colors: it is a declaration, not a state.

The same drawer's "Workspace inventory" Panel (`ConnectionRows.tsx`, line from `lib/workspaceInventory.ts`) reads the inventory state ("26 workspaces reported.", then mono "Refreshed {time}") with a collapsed "Browse workspaces" list. Its header action is the task form's square secondary Refresh workspaces icon button, small: the busy spinner while it runs and the status line reading "Refreshing workspaces…", disabled only for a retired connection or before the inventory loads; a failure shows as `ErrorText` under the status. No new components or colors.

### Sharing (Teams v1)
Teams servers only (`machine.access` present; personal and legacy rows are unchanged). Machines reads access in one terse mono Slate meta line in each machine's row, on its page and under each connection name (`lib/sharing.ts`): `owner you · private`, `owner you · shared with team, 2 members`, `owner Dana · shared with you`, `owner Dana · 1 connection shared with you`; a connection reads `via machine`, `this connection only` or both, and the owner's `shared via machine` / `shared with …`. Project workspace rows take the same connection line. Owner-only actions (Share, Rename, Remove, Disconnect, updates, offline guide) hide for grantees, in the drawers too; a connection-only recipient sees a machine page without tabs, with just its granted connections and what they can see running. Share (ghost on connection rows, secondary on the machine's Settings tab; 44px on phone) opens the Share drawer (`components/Sharing.tsx`): a `In {team}.` line, a Segmented Entire team / A member with the member Combobox, a plain explanation of what the grant permits (a machine: every current and future connection and adding connections; a connection: that destination only), then Has access: the owner, direct grants (team first, members by name) and inherited machine grants, each with a mono `via` line and any overlap note (`also covered by Entire team`). Remove access confirms in a dialog with who keeps access; the result is announced. Remove access first reads what revoking would do (#908): while it loads the button shows busy; a failed read keeps the confirm closed and shows a red Alert with Retry ("Nothing changed."). With no affected runs the confirm is as before. With active runs losing access, the confirm adds the line "2 active runs on Codex would lose access." and two square radio rows, **Let runs finish** and **Stop runs**, each with a Slate hint; neither is preselected and Remove access stays disabled until one is chosen. The choice is sent with the impact it saw; when the runs changed meanwhile, the confirm stays open with the current impact, "The active runs changed since you opened this. Choose again." and no choice. Escape cancels and focus returns to the row's Remove access. The announcement covers the revocation, then one line on the runs ("Stop requested for 2 runs; follow them under Active runs."); stop progress lives in Active runs. No new colors: access is metadata, not state.

### Active runs (Teams v1)
The machine owner's runs on their machine (`components/MachineRuns.tsx`, `lib/runs.ts`): in Active now on the machine's page (see Machines), in place of the task rows, one ruled row per run. A row: the task title as a link when the owner sees the work, else "Private run" in plain Geist 500 (no task, initiator or handle is ever shown for it); a mono Slate meta line `Codex · running · started 12m ago by Bob` (`by …` only for visible work); and, once a stop exists, its mono word at the end (`stop not confirmed`, `stopping`, `stopped`, and `stop failed` / `can't stop` in red). Right: a ghost Stop (44px on phone), "Retry stop" after a refusal, absent while a stop is pending or acknowledged. Stop confirms in a `ConfirmDialog`: "Stop “title”? It ends on your machine; you won't see its session." A pending stop adds a Slate status line saying the machine hasn't confirmed it and may be offline, and that Stage retries; a failed one a red line. The rows refresh every 15s, every 3s while a stop settles. Stop never reads the session or the task.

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
A task's published result (#901, `components/Result.tsx`, `lib/result.ts`), the same in personal mode and inside a team (results are not team UX). On the Task tab a ruled Panel RESULT sits after Prompt and before accepted results, its mono meta `published 25m ago · reported` (`from the harness`, `from its acceptance`). The body is only what was returned: the summary as Markdown (the reply renderer), or "Published with no summary."; nothing is filled from a reply. Before the run finishes there is no panel; once it is to review or completed without one, "No result published."; a failed read of the task shows its error and a small Retry instead. The tree side panel adds a RESULT section after State: the same meta, the summary as one plain paragraph clamped to four lines. Its pull request, commit and links show in [Work](#work). Review, acceptance and State stay separate: published is not accepted. Task rows preview the published summary when there is no reply to show: on Teams, in place of a reply for anyone but the run's initiator.

### Work
Where a task's work went (`components/WorkDetails.tsx`, `lib/workDetails.ts`, [ADR 0039](docs/adr/0039-work-details.md)). A ruled Panel WORK directly under State in the side column (after Result on phones), its mono meta `2h ago · agent` (`you`; `edited` inside a team), with a small ghost Edit, or Add when empty. Pull requests come first, one line each: the state's icon, `owner/repo#9` as an external link, the state word in Slate at the right edge. The state is an icon and a word, never a colour. Under a hairline a Details list: Branch, Commit (7 characters) and Worktree, each truncated to one line with its full value in the tooltip and a copy icon, and Link/Links by label. Absent fields are left out. The panel is hidden until the task has run or something was recorded; then, with nothing recorded, "No pull request, branch or links reported." It never shows the checkout a harness observed. The tree side panel carries the same as a WORK section after Result. Edit opens a drawer: pull request rows (URL, state, remove), Branch and Commit side by side, link rows (label, URL, remove), Cancel and Save; on phones a row's first field takes its own line. Task lists never show work details.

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
A secondary 32px button (40px on phone, 44px hit area) at the right end of the sidebar bottom row on laptop, and, unboxed, in the phone top strip (after search) with the bell icon. Always square: the unread count rides a corner badge (see Chips; anchored to the icon on the phone strip), plain, or need-toned when an unread needs-input item is still waiting. Zero unread shows the bell alone.

### Needs input panel

Keep the compact needs-input alert above both tabs, and mark the Session tab with a need-colored square. Task and past attempts offer an **Answer** arrow link to `/tasks/:id/session#requests`. Requests lead the current Session content. Needs-input rows and notifications open `/tasks/:id/session`.

### Requests (answer in Stage)

`packages/app/src/components/Requests.tsx`. The current Session shows requests where its connection offers `respond`. The harness can also answer them.
- **Session tab:** the “Requests” panel (`#requests`, flush, mono `N pending`) leads. Each request is a ruled block: title (body, medium), detail (13px Slate), the preview (command, path, input) in a Bench Gray mono box that wraps, long ones folded to 8 lines with a mono "Show all N lines" disclosure. Approvals: one button per option in the harness's order, the first primary (Allow), the rest secondary (each Always allow names the rule and where it is written; long labels wrap and the button grows); the text option (Deny) opens an inline "Reason for <harness> (optional)" field with Deny (primary) and Cancel. Phone stacks the buttons full width. Questions: one fieldset per question, the header as an inline mono Slate label before the prompt (never above it), square radios or checkboxes (`ChoiceRow`, description under the label, "pick any" meta on multi-select), Other with its input indented to the labels, one primary Send disabled until every question is answered. Once answered the block keeps its preview and shows a mono Slate status line, "Answered · waiting for <harness>" or, when the harness was answered first (404), "Already answered in <harness> or expired"; errors use the bad Alert. Answers are guarded by the task's state revision (first answer wins): one that lost (409 `already_answered`) keeps its controls and draft and prints the same mono Slate status line under them, "Already answered, in Stage or in the harness.", while the task refetches.
- **Rows:** a needs-input task row or inbox row with exactly one pending approval prints a one-line mono Ink summary under its title ("Run a command · touch a && echo b", truncated, full text in `title`) and takes small Allow (primary, in the action slot) and Deny (ghost, no reason, left of it); a question or several requests show a small primary "Answer" ("Answer 2") link to `/tasks/:id/session#requests`. The session action drops to secondary. Toasts and silent waiting sessions are unchanged.

Approval detail preserves separate lines for the working directory and reason. The mono preview carries the command, changed paths with counts when available, or the requested permission profile. Permission actions state whether they apply to the turn or session.

### Agent view

`packages/app/src/components/session/AgentView.tsx`. An agent-run task's Session tab, its claim open or ended by a report, is labelled **Agent** (the needs-input alert reads "Agent needs input.") and shows the record under its claim, since Stage follows no session for it. A flush **Agent** panel carries the claim line (wrapping), a Slate line saying why there is no session ("Stage launches and watches no session for this task: the agent works wherever it runs and reports here.", or once reported "Reported done by agent 3h ago. Stage followed no session for this run.") and the attempt switcher; while another session is listed on the claim, a ruled **Sessions** list (h3 panel header, mono count) follows: the claimant first, then the attached sessions oldest first, each one mono meta line (harness in Ink Text · name, linked to its session when http(s), else the session id · `claimed|attached <time>` · `agent|you`). No actions. The 340px side column holds **Evidence**: once completed, Details rows Result (`completed · summary by agent`), Branch, Worktree, Pull request (an external link), Commit, Links (`label: url`, linked when http(s)) and Reported by (the reporter, linked when http(s)) and a link to the accepted result on the Task tab; before that "Nothing reported yet…", "Reported done for review…" or "Reported failed." with the reason; a hint closes it, "Stage records what the agent reports and verifies none of it." While the agent's question pends, the Requests panel leads (`#requests`) with the same question block, its options as radios plus Other, and agent copy in the status lines ("Answered · waiting for the agent", "Already answered or withdrawn by the agent"). **Message** is a three-row field ("Message the agent"; hint "Saved to the task's journal for the agent.", Ctrl / ⌘ Enter · Send) with a primary "Send to agent"; while a question pends it is off and reads "Answer the question above."; a sent message prints `Sent · <time>` in the panel meta; Message shows only while the claim is open. **Timeline** (flush, mono count) lists the agent's journal entries, its questions and people's messages oldest first as ruled rows: a mono meta line (`agent · finding`, `agent asked`, `you answered`, `you` with relative time) over body text; options as a mono meta line; a pending question reads "Waiting for your answer", a withdrawn one "Withdrawn · the agent reported" or "Withdrawn · the claim was released". Empty: "Nothing yet. The agent's progress, its questions and your messages land here." Rows and notifications for an agent's question take the Answer link like a session question.

### Hand to agent

`packages/app/src/components/AgentRun.tsx`. A secondary **Hand to agent** sits beside Start on task detail, the tree side panel (small) and the open tree header, on open work an agent could take (backlog, failed, interrupted, cancelled; not agent-run, completed, archived or in a closed tree). It opens a right drawer, "Hand to agent", led by the task (`#12 title`) or tree title. A standalone backlog task run by Stage switches to run by agent as the drawer opens (a Slate hint: "Now run by agent: it waits in Ready for pickup, and Start still works."; a failure shows the error and Try again). A member of a tree run by Stage, or a tree, first shows a plain Alert naming the tree and what switching does ("Stage stops launching its members on its own…") with a primary "Switch tree to agent"; the copies wait until it is switched. A blocked member adds "Waits on #3: an agent can claim it once they are completed in Stage." Two sections follow, each a caps label with its copy button right and a Slate hint: **Pickup text** (the link and the claim, work, report loop in a Bench Gray mono box; "Copy pickup text") and **Full brief** (the server's brief, `GET /api/tasks/:id?brief=1` or the tree brief, in a Bench Gray mono box that scrolls past 18rem, skeleton bars while it loads; "Copy full brief" waits for it). The footer has a ghost Done.

### Session composer

The current Session has a single multiline Message field. A running turn offers **Steer** and **Queue** when declared. An ended turn offers **Send**, including a needs-input turn once Stage knows there are no pending requests it needs to handle. When delivery is unavailable, show the reason and link to the session actions for Open or Copy resume when available.

Ctrl/Cmd+Enter uses the first available delivery in Steer, Queue, Send order. The 32 KiB UTF-8 limit and blank validation disable delivery without clearing text. Drafts survive tab, attempt and state changes. Successful delivery shows “Steered · time”, “Queued · time” or “Sent · time”. A `session_busy` reply displays its reason inline and keeps the draft. A needs-input Send is guarded by the task’s revision, like a request answer.

When the current session declares `queueManage`, a non-empty **Queued messages** list sits directly under the composer. Hairline rules divide text previews in native queue order. Each row shows time and source when reported, with **Steer now** and **Cancel** actions that wrap on phones. Cancel asks in a `ConfirmDialog` ("Cancel message" / "Keep message"). A promoted message that is still pending shows **Steering** and can be cancelled. Refresh on successful Queue sends and actions and on each change the harness pushes. Poll every five seconds during visible running or needs-input sessions, or every 30 seconds while the harness pushes queue changes over a live stream. When `queueEdit` is declared, **Edit** swaps the row's preview for a textarea with **Discard** and **Save** (Escape discards; Save needs changed, nonblank text within 32 KiB). Edit is disabled with a reason for a shortened preview. When `queueReorder` is declared, ghost chevron icon buttons move a row up or down, disabled at the ends. A move whose neighbor already left shows the conflict reason on the row and refreshes the list; an edit whose message left shows it above the list.

### Checkbox
16px square native checkbox: Strong Hairline border on Paper; checked fills Ink with the authored check in On-Accent; focus-visible adds a 1px Paper gap and 1px Ink ring; disabled at 55%. Used in a ruled list (Settings Notifications events) and as standalone rows ("Complete tasks when settled in T3" / "Complete tasks when archived in OpenCode" under a hairline in the T3 and OpenCode connection cards, mono hint below "Only successful runs. Change the task's state to undo it.", saved at once, optimistic): whole row is the label, 44px tall on phone (32px laptop), Bench Gray hover, checkbox, 6px square state marker, Geist label, mono Slate hint right.

### Settings
Its tabs, each its own route: General (`/settings`, the default) and Notifications (`/settings/notifications`), with Account on shared servers. Machines and their harnesses have their own page (see Machines); old `/settings/connections` and `/settings/machines/:id` links land there, on the machine or row they name. Every tab leads with the same H1 "Settings" and no meta line or header actions, then the tab bar, so the bar holds its place when tabs switch; a tab's own details and actions go below the bar. The first thing under any page's tab bar, a panel included, stands 16px below its rule at every width, so a panel's header bar never touches the tabs. The tab bar (`TabNav`) follows The Folder Tab Rule: mono uppercase labels on a full-width Strong Hairline rule, the current one a tab boxed on its top and sides (Strong Hairline, 6px top corners) on the page ground with no rule under it, so it opens into the page; the rest Slate, Ink on hover, no fill. Phone: equal 44px cells under the sheet's header, inset 12px from the sheet's sides on a rule that runs edge to edge (`PageHeader` `tabs`), as on task detail, Team and Admin.
- **General** (one column, max 720px): User, Theme, Info. **Info** describes the running Stage from `/api/health` in every host: Details rows Version (`v0.9.4 · 65bac1c · api 7`), Running as (`main`, plus `· per-user service` or `· started from a terminal` in the desktop app), Started, Identity; the desktop app adds Socket (a remote's URL), Desktop app (`Stage 0.9.4`), a small "Copy diagnostics" in the header, and under a hairline the "Run Stage in the background at login" Checkbox row (mono hint "this machine's server", hidden for remote servers and in development) and the "Open the app at login" Checkbox row (mono hint "opens hidden").
- **Agents** (General, panel "Connect your agents to Stage"): a hint ("Agents reach Stage through the CLI and skill, or over MCP. Pick how."), then a `ChoiceList`, CLI + skill picked on every load (not remembered). **CLI + skill** (meta `server · workers`, or `this machine` in the desktop app on its local server): where to run it (`MachineText`), then numbered steps (20px Strong Hairline square, mono number): 1 Install the Stage skill (`CommandBox` and the `-g` / update hint), 2 Add to your agent's global instructions (`CommandTabs`, one tab per instructions file, the same snippet), then the worker hint. **MCP** (meta `any machine`, or the CLI's meta without an HTTP address): `SubHeading` From any machine `HTTP` with `CommandTabs` Claude Code | Codex | URL and the `?profile=runner` hint (shared mode or a desktop deep link: the worker or agent-credential hint instead), then under a hairline On a machine with Stage `stdio` with Claude Code + Codex | OpenCode. The panel ends on the Agents that queue work link.
- **Notifications**: the Notifications panel (see Settings notifications), max 720px.

### Settings notifications
One panel, two sections split by a hairline. `EVENTS · all devices`: the global event filter by subject (tasks, trees, schedules, untracked sessions, machines; Ready in the idle tone, hint "needs are completed, start it"), each toggle saving at once (optimistic; a failed save reverts and shows a red Alert); a muted line explains that unchecked events are dropped, or reads "All events off. Nothing is recorded or pushed." `THIS DEVICE`: per-device enable, test and disable; the header chip shows this device's state. In the browser it is Web Push ("Web Push to this browser for the checked events.", success "Test notification sent."). On desktop the same section, chip and buttons drive native notifications: intro "System notifications from the Stage app for the checked events, when Stage is not in front."; unsupported reads "This system has no notification service Stage can use."; blocked is a plain Alert, "Notifications from Stage are turned off in system settings. Allow them there, then try again.", with small Open System Settings (when the host can open them) and Try again; on adds a ghost "System settings" after Send test and Disable; when the host cannot open its settings, a muted "Allow notifications for Stage in your desktop's settings." follows; success reads "Test notification shown." No new components, tokens or colors.

### Settings menu
The first button of the sidebar bottom row: a secondary 32px square with a 16px cog (on phone the More tab opens the same content, see Navigation). Click toggles a panel (Bench Gray fill on the cog while open; no hover preview); Esc, an outside click, tabbing away or picking a link closes it. The panel opens 4px above the bottom row, its left edge level with the cog, 300px, flat Paper, Strong Hairline, no shadow, in two parts: the links (Settings, then Manage team and Instance Admin, or Admin before Teams, for those who administer; 16px icon and Geist label, the current page in Bench Gray) and a Bench Gray `label-caps` "Theme" header over a small Theme segmented control (system, light, dark). The cog stays neutral and carries no badge: how machines and their connections stand is on Machines and its row (see Navigation).

### Page location
No content bar: the page title is the first thing in the content column on every breakpoint, except on a tab page below 1024px, where the strip names it. A page's trail (`PageHeader` `trail`: project / tree / task n; project / schedule n; project label / tree n; Projects / project n) starts its `//` meta line, earlier steps ink links (underline on hover), joined to the rest of the meta by ` · `. A tree or task step leads with its 12px kind glyph and a project step with the project glyph (`TrailSegment` `icon`, 4px before the label, centered on the line, kept on one line with its first word). A tree's project step links its one project, else reads `2 projects` unlinked.

### Back and history list
Back and forward go through this tab's in-app history only (never to a page before Stage). A browser tab (and a `minimal-ui` window) keeps its own arrows, so the sidebar drops them and the mark stands alone in the header; the desktop app and the installed standalone web app show them. On laptop two ghost 32px arrow buttons (chevron left and right, 16px icons, ink when available, 45% when there is nothing that way) end the sidebar header; right-click or a 500ms press on an arrow opens the history list. On phone there are no arrows and no list: a stacked page's strip names the page behind it and goes back there, skipping the same page's other tabs and filters; with nothing known behind (a link opened it, a reload) it goes to the list the page belongs to (`pageBehind`). The history list is a 256px `Menu` under the arrow: flat Paper, Strong Hairline, no shadow, up to 10 pages nearest first, each a 32px row with the page kind in mono Slate (`task`, `tree`, `project`, `schedule`) then its name (the page title once visited, else `task 12`), truncated. The same name is the document title, `<name> · Stage` (`Tasks · stage-app · Stage` under a project scope, `Notifications · Settings · Stage`, `devbox · Stage`; a server's app name suffix ends it, `Tasks · Stage · work`), so the browser's own history list reads the same. Arrow keys move, Enter goes, Esc or an outside click closes and focus returns to the arrow. After a reload the pages before it are unknown: Back still works, forward and the list wait until pages are visited again. The desktop app adds Go > Back and Forward (Cmd+[ and Cmd+] on macOS, Alt+Left and Alt+Right elsewhere) and the mouse side buttons.

### Dashboard connection alerts
Connection recovery appears under the Dashboard's page title without replacing planning, for every harness alike: with no harness set up anywhere, one yellow Alert "Connect a harness to start tasks." (the first words link Machines); otherwise one compact Alert per connection problem, worst first, in its tone (yellow `need`, red `bad`), reading the problem's sentence ("T3 pairing expired"; from two machines up it names the machine, "T3 pairing expired on devbox") and "Fix in Machines" (a rest `TextLink` to its row). Every set-up connection on every machine counts, read on its own machine; tones follow the rows on Machines (yellow: T3 unpaired or expired, OpenCode refused the sign-in or its pairing expired; red: unreachable, rejected the pairing, unavailable, or its status call fails). A worker offline under 3 days is expected and raises none; from 3 days ("devbox offline for 4d") or never connected each of its connections is yellow, and one that needs an update is red. It reads what the launch gate polls, so it never polls a harness of its own. Pairing and retry live on the machine's Harnesses tab.

### Machines
A machine is what the user has; harness connections are one thing it offers. `/machines` lists them, `/machines/:id` is one, with a tab each for how it is doing (Overview), what it runs (Harnesses, `/harnesses`) and what it is (Settings, `/settings`). A link that knows only the connection is `/machines?connection=id`: it lands on the row on its machine's Harnesses tab, scrolled to the middle and outlined with a 2px inset Ink line until the page is next pressed. Alerts and Status lines use it.

**The list** (`pages/MachinesPage.tsx`, `components/MachineList.tsx`). The meta line is the summary: `4 machines, 3 online · 6 active · 1 needs attention`, the last in the worst tone and a link to the first such machine. Actions: Sync now (secondary; its result is a plain Alert), Add machine (primary, the pairing drawer), and "Update 2 workers" first with two or more to update (failed ones are left to their own Retry). One panel, one ruled row per machine, the main machine first; nothing folds, the whole row opens the page.
- Laptop: a mono Bench Gray column header, then icon and name in Geist 600 with its presence chip over `worker · Arch Linux · behind` in mono `Meta`; cpu, memory and disk, each a mono figure over a 4px bar; the last 24 hours of cpu as a strip (`LoadStrip`); active runs (Ink 700, Slate at 0); harness marks; a chevron. The row's own width decides the layout (container query), not the window's. Phone: the same parts stacked, three small meters on one line, the strip under them.
- The second line gives way to what needs a look, a square marker and mono text: `T3 expired`, `last update failed` (`need-fg`), a running update (`run`, `updating to e09a340e9023 · 3m`). What the chip already tells (overloaded, offline, needs update) is not repeated.
- A machine that is away has no figures: "New work for it waits in the backlog until it is back." takes their columns.
- Chip: `online` green, `busy` yellow, `overloaded` red; offline says for how long, `offline · 12m` grey under 3 days, `offline · 4d` yellow from 3 days; `not connected yet` yellow for a worker that never connected; `Negotiating` grey; `needs update` red. Tooltip: the exact last-seen time (`lib/machineState.ts`).
- Needs attention: a connection to repair (disconnected, failing its live check), an update needed or failed, overloaded, or away from 3 days. Merely busy, behind or off is not (`machineAttention`).
- Under the panel, folded with their counts: Previous connections (open when a link targets one of its rows) and Enrollment keys.

**One machine** (`pages/MachinePage.tsx`). The machine icon leads the H1 at one and a half times its drawing. Meta: `Machines · worker · Arch Linux · 14 cores · Stage 1.6.1`. Right: the chip and the one action, its worker's update (the owner's; none under the Off policy or while Stage retries by itself): Update while behind, "Fix updates" (to its Settings tab) when the update needs the user, "Retry update" after a failure an older server does not explain. No confirm: running sessions keep going, and the tooltip says so with the target. On phone they are a row under the meta line. Harnesses carries a 6px yellow square while a connection there needs repair.
- **Overview** (`components/MachineOverview.tsx`): a ruled strip of totals (cpu, memory, disk with a bar and a detail in mono, active runs), then Active now and Load, with a 300px side column of Harnesses (state per connection, Manage) and Projects here (title and folder, six then "Show all 9"). Without a reading the strip gives why in one Slate line.
- Away, Overview leads with **Bring {machine} back** and has no strip: under 3 days, a muted "New work for studio waits in the backlog and starts when it is back." with the start command and checks folded under "Not coming back?"; from 3 days, "studio hasn't connected in 4 days. If it should be on, start its worker there:", the start command, checks under "Still offline?" and "No longer used? Remove it"; never connected, the start command with "Still offline?" open. Load opens on 7d, with its last readings.
- **Active now** (`components/MachineSessions.tsx`): Stage's runs there as the usual task rows. The header's small `Stage | All` control adds, under a hairline, STARTED OUTSIDE STAGE: the sessions its harnesses report that Stage did not start, as session rows (folder, title, `working` or `needs input`, age, harness, Open in {harness} or its resume command). Stage by default, remembered per device, so it is always clear which one shows; every other count of runs is Stage's. A harness that cannot list its sessions, or did not answer, says so in one Slate line under them. Stage only shows and links these: no stop, no reply. The owner's only, and absent while the machine is away.
- **Harnesses** (`ConnectionRows.tsx`): one row per connection, never expanding, columns aligned: mark and name in Geist 500, a plain `default` chip on the default connection, its state as `StateText`, a mono Slate where-line (T3: `devbox · v0.1.9 · token expires in 17d`; OpenCode: `127.0.0.1:4096 · local service`), a small Manage and an overflow menu. A yellow or red state leads with a primary Fix instead; it opens the same drawer. Below 768px the reason wraps beneath the state and the row opens Manage. They end in **Add harness** (small ghost, plus icon), a `Menu` of what can connect there, connected ones disabled with "already connected"; while the machine is away or needs an update it is disabled, its reason in the tooltip. No connection reads "No connections. Connect a harness to run tasks here." over a small button per harness. While the machine cannot answer, connections show no state, only "waiting for [glyph] studio".
- **Manage** opens a right drawer, "{harness} on devbox", with the harness's setup panels (its entry in the `packages/app/src/harnesses/` slot registry, else the generic schema form). They share a state chip, a ruled definition list for facts, a fix with a copyable command, Check again and Disconnect behind a confirm dialog. Once set up, a `NEW TASKS` panel follows the status panel: Set as default (when default, the `default` chip, a hint and a small Clear default), then a ruled Model sub-section (meta `pinned` or `harness default`) with Pin, or Save pinned and Unpin; harness-specific new-task settings join it. The Capabilities panel closes the drawer (see Capability list). Disconnect and Remove connection live here, never on the row.
- **Settings** (`components/MachineSettings.tsx`, one column, max 720px), everything that is the machine's: Updates (a worker, its owner; see Worker updates), Auto tasks (see Auto machine), Name and icon (Rename in place, then the pickers), About (role, system, Stage build), then Share machine and a danger Remove machine.

**Worker updates** (`MachineUpdates`): one state on top, its actions, then the policy under a hairline.
- Nothing wrong: the status marker and line, with Update now while behind, and Other version.
- Stage retries: the reason and when ("Couldn't download from GitHub. Trying again in 4 minutes."), under it "Try 2 of 6. devbox keeps running its version until then.", and a secondary Try now.
- It needs the user: an Alert instead of the line, with the reason as its title, what happened, the fix, and a `CommandBox` when the fix is a command. Need-toned under Auto or after a failed try, plain otherwise. Then Retry update. The log is folded, and open only when nothing else explains the failure.
- The policy: Off / Notify / Auto with one muted line on what the picked one does.
- On Machines the row reads `update needs you: not enough disk space` in the need tone, or a quiet `retrying update in 4m`, which asks for nothing.

Name and icon has two rows of small preset buttons, each with its caps label (beside the row on laptop, above it on phone): **Icon** (Auto, the systems, Laptop, Desktop, Server) and **Color** (Auto and the named presets). Every preset shows this machine's icon as it would look, and the picked one has an Ink outline. A muted line under each row says what Auto means: the type it detected, that it has not detected one yet, or the assigned color, plus the other visible machines using the same color. Changes apply on every device and for everyone who sees the machine.

### Machine load
The Load panel of a machine's Overview (`MachineLoadPanel`, `LoadCharts`, `lib/loadHistory.ts`), by the small `1h | 24h | 7d` control in its header, 24h first (7d while the machine is away): a line in words ("Busiest 14:00 to 17:00, quietest 02:00 to 05:00"; away, "Last readings Thu, 12:00"), the cpu average and peak, then cpu (72px), memory (44px) and Stage runs (24px, Slate) as bars stacked on one time axis: a bar per minute, half hour or two hours, empty where nothing was read. A cpu or memory bar is the average, colored by use in four steps (`load-low`, `load-medium`, `load-high`, `load-full`: from 50, 80 and 90% for cpu, 70, 85 and 95% for memory), under a hairline-grey cap to the peak. Pointing at, tapping or arrowing to a bar dims the rest in all three charts and puts its time and figures in place of the line in words. A legend names the steps. The same steps color the meters (`LoadMeter`, 4px) on Machines and Overview and the list's 24h strip (`LoadStrip`, 24 hourly cells, 8px high, colored by cpu; none before its first reading); disk is Slate, since how full it is says nothing about load. These colors are for how much is used and only here; the verdict keeps the state colors: the machine's chip, and under the figure behind it on Overview how long it has been short (`busy for 6m`). A machine whose worker is too old to report reads "Update this worker to see its stats", with no charts.

Elsewhere load speaks only when there is no room: the connection picker's chip reads `busy` (yellow) or `overloaded` (red), the level alone so names fit beside it; a picked overloaded machine adds one hint line with why under Connection (starting stays allowed), and the Dashboard shows one red Alert per overloaded machine with "See stats", to its page.

### OpenCode setup
The Settings OpenCode connection card; chip `not connected` (idle), `connected` (ok), `unavailable` (bad), `rejected` or `expired` (need, sign-in lost). Not connected with a service on this machine: "OpenCode is running on this machine", mono service and version rows, primary Connect with mono meta "signs in with the service's own password", then an "or another machine" rule. Without one: muted "No OpenCode service on this machine.", "On the machine running OpenCode, run this and paste one link. Links work once and expire in 5 minutes." and an `opencode pair` command box. The one field, "Pairing link or address" (mono), reads back under itself as you type: `pairing link · service host:port · single use, 5 min` with Pair, `address · host:port` with Connect, anything else disables it. An address that needs a password raises a need Alert ("This OpenCode needs a password. Paste a pairing link from `opencode pair`, or enter the service password.") and a Password field with Connect. Connected: ruled mono rows Service (`url · v2.3.0` when the local version is known), Sign-in (`local service`, `paired · renews automatically, expires Nov 26`, `password`, `none`), Checked; muted small notes, one per operation the connection offers (respond: "Permissions and questions of OpenCode sessions can be answered on the task, or in OpenCode. Forms with conditional or external fields are answered in OpenCode."; send: "A follow-up sent while OpenCode works waits for its run to end."), as on the Claude Code card; small Check again and Advanced, Disconnect (danger, right) behind a confirm dialog "Disconnect OpenCode? Tasks and history stay. You can connect again any time." Sign-in lost puts a need Alert first: paired "OpenCode at host:port no longer accepts Stage's session. Run `opencode pair` there and paste the new link. Tasks and history are kept." with the link field and Pair again; local "OpenCode changed its password." with Connect local service; password points to Advanced. Advanced is the "OpenCode advanced" drawer (Service URL, Address for other devices, Web client URL, Basic credentials; Cancel / Test and save) and saves only the fields that changed. Connect, Reconnect, a pairing link, an address or the Advanced save that reaches a different (or earlier) service shows the same `ConfirmInline` as the Advanced drawer ("Connect as new service" / "Connect again", Cancel); a pairing link keeps its redeemed token for that confirm.

### Codex setup
The Settings Codex connection card ("Codex connection", the `codex` entry of the `packages/app/src/harnesses/` slot registry, the same Manage drawer); chip `connected` (ok), `not connected` (idle), `signed out` (need), `unreachable` or `not installed` (bad). Ruled facts: the Codex CLI and app server versions, the account (`sam@example.com · plus` for ChatGPT, else the provider: API key, Amazon Bedrock, Google Cloud; "Not signed in" when signed out), `CODEX_HOME /home/u/.codex`, `daemon running · checked 2m ago`. Not connected: the reason as an inline error, then the fix and its command (`codex login`, `codex app-server daemon start`) in a `CommandBox`, then primary Connect (disabled with a muted "Unavailable: reason" where the machine cannot run Codex). Connected: small Check again; Disconnect (danger, right) behind a confirm dialog "Disconnect Codex? Tasks and history stay. You can connect again any time. It stays listed as disconnected until you remove it." Under a hairline the "Codex CLI" field (mono, placeholder `codex`, hint "Path to the codex binary. Empty uses codex on PATH.") with Save, sent only on a change, then the "Complete tasks when archived in Codex" toggle. No new components, tokens or colors.

### Project workspaces
Project list rows and picker results share a compact placement line with
the primary workspace, machine, harness, state and extra workspace count. The
project page header's meta line follows its trail with the sidebar's place
instead: every machine its live workspaces are on, each with its icon (`devbox,
travelbook`), its harness marks, and its state chip when it has no live workspace;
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
what stays. The project page H1 carries a small ghost pencil that swaps the heading for the title field (Save, Cancel; Enter saves, Esc cancels), and the header's More menu holds Archive (confirm dialog) or Restore (confirmed inline under the header). Projects list rows open the project from anywhere on the row and wash on hover (see Row hover; not while renaming), and end in the same pencil, revealed on hover or focus and always shown on touch, renaming in place.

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
Only a long status may wrap. "Connect a harness in Machines." sits under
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
  label: "Install it on travelbook, then check again.", a `CommandBox` with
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
Right drawer (bottom sheet on phone), one row per task, tree, schedule, machine or external session across the last 30 days. Current needs-input groups lead in their own ruled panel, with the need frame (The Needs Input Mark Rule); other groups sit under Today / Yesterday / Earlier (Label on Bench Gray), newest notification first, panels 8px apart. Each row is a compact work row (`CompactWorkRow`, `components/WorkRow.tsx`): the work row's order, one type step down (title `text-small`, mono lines `text-meta-sm`), tighter, and the same at every width. The whole row opens its item and washes on hover. Three lines:

1. **Place:** the kind (`Task #850`, `Tree`, `Schedule`, `Machine`, or `Session` with the terminal glyph for one no task owns; `need-fg` while it needs input), then the project (`ProjectLabel`, linked, with its icon; a tree across several reads `2 projects`, with the folder), and the age at the right end (`15m`, exact on hover).
2. **Title**, one line, full on hover. An approval Stage can answer adds its summary as a mono line under it.
3. **State** (`StateLead`): the current state, or the event for a tree, schedule, machine, `ready` and `completed`; `unavailable` when unknown. Then an `n updates` disclosure when the group has more than one event. The action slot sits at its right end.

The machine and harness show only where the user must go there to answer: the state of a waiting row that neither Stage nor this device can answer reads `answer in T3 on travelbook`. A row has at most one main action (`slotClass`): Start (a `ready` task still in backlog), Answer or the approval's Deny and Allow, else Open (primary) while it needs input; a session no task owns keeps a secondary Open, its only way there. A resume command, why Start is off and errors print on lines under the row.

Expanding updates reveals a newest-first vertical notification history: hairline connector, square semantic markers, coloured mono event labels, and relative times with exact timestamps on hover. Older updates page within the row; loading uses skeletons and errors offer Retry history. History includes the recorded events (needs input, ready, done, failed). The empty inbox reads “No notifications in the last 30 days. Needs input, failed, ready and done events land here.” Expansion survives live state changes.

Unread is the title alone, with no marker and no gutter: 600-weight Ink Text, against regular Slate once read (screen readers hear "Unread"). Opening the drawer reads nothing: a group is read when its row is opened or acted on (Open in the harness, Start, Answer or an approval), or by Mark all read; rows carry no read control of their own. A row with no page (an external session) is read in place when pressed. Rows read this visit stay in the Unread tab, read, until it closes. The Unread / All tabs carry no count, so they keep their width when items are read; the bell badge and the document title carry it. Load more pages task and session groups after server aggregation. The footer notes when push is off on this device (desktop: "Notifications are off on this device").

### Toast
In-app notification while the app is visible: bottom-right stack, 360px wide on laptop; full width above the bottom tabs on phone. Flat (Strong Hairline border, Paper surface, no shadow), fades in over 150ms (no movement; none with reduced motion). Two lines: the task's number and title (one line, full on hover) with a ghost close, then the event chip (not on a needs-input toast), the project (`ProjectLabel`, linked), where (as in the drawer) and time, and View and Open in app right (wrapping below on phone) (a ready toast whose task is still in backlog leads with Start). A needs-input toast leads with a band instead of the chip (The Needs Input Mark Rule): mono caps `need-fg` on a 14% need tint over a 45% need rule, a need square and the event label ("session needs input") left, the relative time right (so its meta line drops the time); it stays until acted on; the rest (ready, done, failed) dismiss after 8s, paused on hover or focus. At most three; older ones collapse into a mono "+n more · open notifications" strip that opens the drawer. Events that arrived while the app was hidden never toast; the bell count covers them. While the drawer is open, toasts are off.

### Notification ask
`packages/app/src/components/NotifyAsk.tsx`. One card at the bottom of the toast stack (nearest the corner), shown once per device after its first task launch (Start, Start ready, or a new task created to start now) while this device's notifications are off, or on iOS before the Home Screen install. Same shell as a toast (Strong Hairline, Paper, no shadow, 150ms fade, no band), and it stays until answered: a 14.5px medium line, "Get notified when a task needs input", over mono Slate "This device only. Change it any time in Settings.", then small ghost **Not now** and small primary **Turn on** right. Turn on runs the same enable as Settings (the browser's prompt, or the desktop's first notification); a failure prints a red mono line and the card stays. iOS outside the Home Screen app reads "Add Stage to your Home Screen to get notified" over "iOS shows notifications only from the Home Screen app: Share, then Add to Home Screen." with Not now alone. Either answer, or a successful Turn on, ends it for good on that device; blocked, insecure and unsupported devices never see it.

### Update ready
`packages/app/src/components/UpdateReady.tsx`. In the browser and the installed web app, one card at the very bottom of the toast stack while the server has a newer build of the app than the page runs. Same shell as a toast (Strong Hairline, Paper, no shadow, 150ms fade, no band): a 14.5px medium line, "A new version of Stage is ready", then small ghost **Later** and small primary **Reload** right, on the same line where they fit, wrapping below. It never reloads on its own, takes no focus and stays until answered. Reload reloads the page at once (unsaved drafts go with it); Later hides it until a still newer build. The desktop app never shows it.

### Tab title
`(n) ` leads the document title when the current server has n unread notification groups (`(2) Tasks · Stage`), matching the bell.

### Snippet row
On the Snippets page, one panel per scope (Global first, then each project with snippets), with an "Expand all / Collapse all" ghost action in the header. Each row: a 20px `DisclosureChevron` button (`aria-expanded`, rotated -90° when collapsed), the name as Row Title, and a 2-line mono Slate preview. Expanded, the full body prints at 13px mono with whitespace kept, followed by a small Copy button. Edit and Delete sit right on laptop and wrap below on phone.

### Snippet picker
Typing `/` at a word start (or `template:`) in the task prompt, notes opens a list of matching snippets. Matches are global plus the task's project. On laptop it sits under the caret, 360px wide, and flips above near the viewport bottom. On phone it drops 4px under the line holding the `/`, as wide as the field, and never flips: its top stays fixed while the query is typed and moves only with the `/` when the form scrolls, so it reads as attached to the trigger. It aims for 296px (header plus about 4.5 rows, the cut row hinting the list scrolls), capped by the room above the keyboard (tracking `visualViewport`); fewer matches shrink it from the bottom. When the `/` sits too close to the keyboard, the form scrolls once on open, only by the missing room and never past the top of the scroll container; it never re-scrolls while filtering. Rows are 44px+ and the 40px header carries a ghost Close button (no Esc on a phone). Flat (Strong Hairline border, Paper, no shadow), a 28px Bench Gray header ("SNIPPETS" Label plus count), rows with the name at 13px, a plain scope chip right and a 1-line mono preview. The active row gets the active row box, and the footer shows keycaps (↑↓ move, ↵ insert, Esc close) on laptop. Enter or Tab inserts the snippet in place of the token and keeps native undo; Esc closes it until the token ends.

### Command palette

Ctrl K lists Stage pages, tasks and projects. Task and tree results lead with their kind mark. Enter opens a task in Stage, Ctrl Enter opens its session in the harness, Alt C copies the task reference. Retain dense keyboard-first rows and existing focus treatment.

### Copy link

Task, tree, schedule and project headers carry Copy link (a ghost link icon, self-describing markdown; a check once copied) joined to URL, as a PageHeader title action beside the H1, after the rename pencil where there is one, and on phone as a page menu row that stays open to say Copied. Laptop task rows expose Copy link on hover/focus; the palette uses Alt C. Preserve copy feedback and the polite live region. Generated references point to tasks.

### Open in desktop app

`packages/app/src/components/DesktopOpen.tsx`, logic in `lib/desktopOpen.ts`. In a browser, a ghost app-window icon right of Copy link opens the page in the desktop app. It shows only once this account used a desktop app with this server, or this browser opened one; never on phones or in the desktop app. There is no setting: once the app confirms it opened, record links opened in this browser from outside Stage go to it by themselves, and a miss stops that until the next click works. The page always stays in the browser too.

One toast answers (same shell as Update ready, 14.5px medium line, mono Slate note, one small secondary button): "Opened in the Stage app" (the first time with "Links you open in this browser will go there too.") with **Keep in browser**; "The app didn't open" over "You can keep working here." with **Try again**, only after a click; "Links will stay in this browser" over "Click the app button any time to switch." after Keep in browser. An automatic open that misses says nothing. It leaves when the page changes.

### Links to other servers

`packages/app/src/components/LinkNotice.tsx`, desktop only. A link to a saved server switches to it and a toast says "Switched to Studio" with ghost **Dismiss** and small **Switch back**. A link to a server that is not saved opens a drawer, "Add this server?": what the link opens, Name and URL prefilled from the link, **Add and open** and Cancel; a wrong address prints its error in place. The palette opens a pasted Stage link as its first row ("Open task #12", with "on Studio" when it is another server's). A ref chip for another server's record stays the plain link.

### Ref chip

Task references render as compact state/title chips. Historical session references are resolved explicitly: open the owning task when available, otherwise native T3 (remote desktop uses its web URL). Unknown references preserve their original text. Prompts, final replies, journals and handoffs keep this behavior.

### Desktop host
The desktop app renders the same UI; its differences are restrained and live in `packages/app/src/components/Host.tsx` (only when the platform has `host`).
- **Connection screen** (when a start fails before the server first answers, or when it speaks another API): Paper ground, a single 560px column from about 14% of the window height. The static brand glyph and wordmark (top step at 44%, no needs-input state yet), then the PageHeader (H1 names the state, `//` meta line the detail), a flush `STAGE SERVER` Panel (identity as meta; a remote's name with its URL as meta) with three ruled mono step rows (`packages/app/src/components/Steps.tsx`, shared with T3 setup), `service`, `server`, `api`: a 6px square marker in its tone (idle gray waiting, ok green, bad red) or the live run-tone marker (see Chips) on the active step, the step name in Ink Text and a mono note right (`waiting`, `starting`, `checking`, a version, `not running` in red). Below: the fix as a bad Alert, problems as a ruled list (Geist message over a mono Slate fix), a remedy command in a Bench Gray mono box with a small Copy, one primary action (Start Stage server, Restart Stage server or Retry), and a ghost "Show details" that reveals the `SERVER LOG` Panel (mono pre, scrolls at 288px) and a small "Copy diagnostics". A start shows the startup skeleton (see Startup), never this screen; once a start failed, its retry keeps the screen and its steps. No entrance motion; the live marker holds still with reduced motion.
- **Host banner** (after the app first ran on the active server): Alerts stacked at the top of the page column above the PageHeader, 14px above it. Reconnecting is a plain Alert with "Retry now"; stopped, failed or (remote) unreachable is a bad Alert with its primary action and the remedy command as a mono line; a terminal-started server and a server version that differs from the app are plain notes with a ghost Dismiss (skew adds "Restart Stage server"). The app stays mounted underneath so drafts survive.
- **Settings Info lines**: the desktop app's rows and controls in General > Info (see Settings). The Notifications panel's `THIS DEVICE` controls native notifications (see Settings notifications).
- **Settings T3 connection Disconnect**: while T3 is paired (a stored token or a saved admin token), a hairline footer under the Details rows holds a small Disconnect (danger, right). Disconnect confirms with `ConfirmDialog`: "Disconnect from tmmacbox? Stage forgets its token, URL, browser URL and admin token and stops syncing. Tasks and bindings stay; pair the same T3 again to resume. The token stays valid in T3 until Dec 17." Disconnect is never locked. The state change in place is the feedback: the chip turns `unpaired`, the footer leaves, Pair offers pairing, and the Dashboard and top bar treat T3 as not configured.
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
- **Do** keep motion to 150ms color, opacity and border transitions on state change (plus the skeleton pulse and the Quarters mark on running work, both still with reduced motion).
- **Do** mark needs input with the yellow kind mark, the need-framed Needs input panel and the toast band, and, on the harness's machine, a primary Open in {harness}.
- **Do** build every harness-dependent control, panel and line from what the harness declares (descriptor, operations, launch options, the links and data it reports), in its own words and order; a harness that declares nothing shows nothing ([ADR 0007](docs/adr/0007-harness-boundary.md)).

### Don't:
- **Don't** use a radius outside the three tokens, or round a surface where it meets a screen edge.
- **Don't** give chrome, navigation, links or primary buttons a hue; the accent is ink and inverts per theme.
- **Don't** set text in the bright need yellow; use `need-fg`.
- **Don't** put an eyebrow or kicker above a heading (a work row's place line is not one).
- **Don't** use a text glyph as an icon; draw an SVG. Keycap legends inside a Kbd are key names, not icons.
- **Don't** lay lists out as card grids or shadowed tiles; one ruled panel per state.
- **Don't** cast shadows from surfaces; only the floating command palette has one. Toasts stay flat.
- **Don't** use circles or dots as state markers; markers are squares.
- **Don't** draw a colored bar down one side of a row, toast, panel or card (border, inset shadow or pseudo-element), for any state; use a full frame, a tint, a band or the kind mark.
- **Don't** mark a current tab with an underline stroke; use the folder tab.
- **Don't** add entrance animations or choreography.
- **Don't** dress it as a neon terminal (glow, green-on-black, scanlines) or as a floating-card SaaS dashboard.
- **Don't** branch a view on a harness name, or offer a session control (worktree, branch, base) Stage would have to compute; those belong to the harness.

Only the All tab ends with a Waiting in {harness} group ("Waiting outside Stage" across several harnesses) for current external sessions with no recorded events, after the notification groups and Load more. It starts folded to its header and session count (such as 14 sessions) each time the inbox opens; the header toggles it. Each is a compact work row (see Notifications drawer) of kind `Session`: the project or folder after the kind only when it differs from the title (a session with no title of its own, or only its short id, takes its project or folder), no age, `needs input` or `answer in T3 on travelbook` as its state, and a primary Open in the slot, or the resume line under the row. The title is no target. No unread weight, event times or history controls. They disappear when resolved or replaced by a recorded notification group.
