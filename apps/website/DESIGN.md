---
name: stage
description: Marketing and docs site for stage in its Ink Workbench world; ink, hairlines and the app's radii, with color kept for states and marks.
colors:
  accent: "#0b0d14"
  on-accent: "#ffffff"
  fg: "#0b0d14"
  muted: "#5b6170"
  bg: "#ffffff"
  surface: "#ffffff"
  panel: "#f6f7f9"
  line: "rgba(11, 13, 20, 0.11)"
  line-strong: "rgba(11, 13, 20, 0.2)"
  need: "#d9a900"
  need-fg: "#7a5c00"
  run: "#0369a1"
  done: "#0f766e"
  ok: "#15803d"
  bad: "#b3261e"
  idle: "#6b7280"
  accent-dark: "#eef0f5"
  on-accent-dark: "#0b0d14"
  fg-dark: "#e6e8ee"
  muted-dark: "#9aa1b0"
  bg-dark: "#1a1d23"
  surface-dark: "#1f2229"
  panel-dark: "#252830"
  line-dark: "rgba(220, 226, 235, 0.11)"
  line-strong-dark: "rgba(220, 226, 235, 0.22)"
  need-dark: "#e3c341"
  need-fg-dark: "#efd36a"
  run-dark: "#5ec4f0"
  done-dark: "#4fd1c5"
  ok-dark: "#5fd38a"
  bad-dark: "#ec8378"
  idle-dark: "#9aa1b0"
typography:
  display:
    fontFamily: "Geist Variable, Geist, ui-sans-serif, system-ui, sans-serif"
    fontSize: "68px"
    fontWeight: 700
    lineHeight: 1.02
    letterSpacing: "-0.038em"
  headline:
    fontFamily: "Geist Variable, Geist, ui-sans-serif, system-ui, sans-serif"
    fontSize: "25px"
    fontWeight: 650
    lineHeight: 1.15
    letterSpacing: "-0.025em"
  title:
    fontFamily: "Geist Variable, Geist, ui-sans-serif, system-ui, sans-serif"
    fontSize: "19px"
    fontWeight: 650
    lineHeight: 1.4
    letterSpacing: "-0.02em"
  item-title:
    fontFamily: "Geist Variable, Geist, ui-sans-serif, system-ui, sans-serif"
    fontSize: "15.5px"
    fontWeight: 600
  wordmark:
    fontFamily: "Geist Variable, Geist, ui-sans-serif, system-ui, sans-serif"
    fontSize: "18px"
    letterSpacing: "-0.02em"
  lede:
    fontFamily: "Geist Variable, Geist, ui-sans-serif, system-ui, sans-serif"
    fontSize: "18.5px"
    fontWeight: 400
    lineHeight: 1.5
  body:
    fontFamily: "Geist Variable, Geist, ui-sans-serif, system-ui, sans-serif"
    fontSize: "16px"
    fontWeight: 400
    lineHeight: 1.5
  body-sm:
    fontFamily: "Geist Variable, Geist, ui-sans-serif, system-ui, sans-serif"
    fontSize: "15px"
    fontWeight: 400
    lineHeight: 1.5
  node-title:
    fontFamily: "Geist Variable, Geist, ui-sans-serif, system-ui, sans-serif"
    fontSize: "14.5px"
    fontWeight: 500
    letterSpacing: "-0.005em"
  button:
    fontFamily: "Geist Variable, Geist, ui-sans-serif, system-ui, sans-serif"
    fontSize: "14px"
    fontWeight: 500
  command:
    fontFamily: "JetBrains Mono Variable, ui-monospace, monospace"
    fontSize: "13.5px"
    fontWeight: 400
  meta:
    fontFamily: "JetBrains Mono Variable, ui-monospace, monospace"
    fontSize: "12px"
    fontWeight: 400
    lineHeight: 1.5
rounded:
  none: "0px"
  mark: "4px"
  control: "6px"
  panel: "10px"
spacing:
  xs: "4px"
  sm: "8px"
  md: "12px"
  lg: "16px"
  xl: "24px"
  row: "26px"
  column: "32px"
components:
  copy-button:
    backgroundColor: "{colors.accent}"
    textColor: "{colors.on-accent}"
    typography: "{typography.button}"
    rounded: "{rounded.control}"
    height: "38px"
  install-command:
    backgroundColor: "{colors.surface}"
    typography: "{typography.command}"
    rounded: "{rounded.panel}"
    padding: "7px 7px 7px 16px"
  lane-scene:
    backgroundColor: "{colors.surface}"
    textColor: "{colors.fg}"
    rounded: "{rounded.panel}"
  task-node:
    backgroundColor: "{colors.surface}"
    typography: "{typography.node-title}"
    rounded: "{rounded.panel}"
    padding: "10px 12px"
    width: "212px"
    height: "74px"
  handoff-label:
    backgroundColor: "{colors.fg}"
    textColor: "{colors.on-accent}"
    rounded: "{rounded.control}"
    padding: "5px 9px"
  way-card:
    rounded: "{rounded.panel}"
    padding: "18px 20px 20px"
  way-card-selected:
    backgroundColor: "{colors.panel}"
  ruled-row:
    padding: "26px 0"
  diagram:
    backgroundColor: "{colors.surface}"
    rounded: "{rounded.panel}"
    padding: "20px"
  theme-toggle-option:
    textColor: "{colors.muted}"
    width: "32px"
    height: "28px"
  theme-toggle-option-active:
    backgroundColor: "{colors.accent}"
    textColor: "{colors.on-accent}"
---

# Design System: stage

## Overview

**Creative North Star: "The Ink Workbench"**

The site is drawn in the stage app's world: ink on white or deep slate, 1px hairlines, softly rounded panels, and no brand hue. Color belongs to task states, harness marks and machine icons, so it always tells you something.

The landing has one picture, a tree of tasks over machine lanes, and two cards that control it. Ruled rows of plain text follow. The docs keep vocs' reading layout in the same tokens, with diagrams that speak the scene's language.

**Key Characteristics:**
- Ink accent that inverts with the theme.
- Hairlines and flat tints separate things; nothing casts a shadow.
- Three radii: 4px marks, 6px controls, 10px panels.
- Geist for words, JetBrains Mono for commands and metadata.
- One picture and one load move on the landing.

## Colors

Ink and paper neutrals plus six state tones. Tokens are `--st-*` in `src/pages/_root.css`; `-dark` keys are the values under `:root[data-vocs-theme="dark"]`. The same file maps vocs' variables onto them.

### Primary
- **Ink** (`accent`, text on it `on-accent`): the Copy button, selected theme option, brand mark, focus outline, text selection and the filled part of a diagram.

### Neutral
- **Paper** (`bg`, `surface`): page ground and boxes. Both are white in light; in dark, boxes sit one step above the ground.
- **Bench Gray** (`panel`): scene bar, selected card, diagram machine boxes, code blocks.
- **Ink Text** (`fg`) and **Slate** (`muted`): titles and links; supporting copy and metadata.
- **Hairline** (`line`) and **Strong Hairline** (`line-strong`): rules and inner boxes; outer frames, task cards and controls.

### State
- **Run** (`run`), **OK** (`ok`), **Done** (`done`, "to review"), **Bad** (`bad`, failed), **Idle** (`idle`, waits and backlog).
- **Need** (`need`) fills the marker; its text uses `need-fg`.
- A running card has a border of 60% `run` and a fill of 6% `run` over `surface`.

### Marks
- Harness marks keep their brand colors, with one drawing per theme (`public/harnesses/`).
- Machine icons use the app's fill and edge pairs, light and dark: blue for mac, violet for arch, orange for mini (`machine-icon.css`).

### Named Rules
**The Color Means Something Rule.** Hue appears only on a state, a callout, a harness mark or a machine icon. Everything else is ink, slate or a neutral.

## Typography

**Display and Body Font:** Geist Variable. **Label-Mono Font:** JetBrains Mono Variable. Both are self-hosted. Docs use vocs' own scale in these families, with heading tracking of -0.025em.

### Hierarchy
- **Display** (`display`): Landing H1 only; max 19ch, balanced, fluid clamp(42px, 6.6vw, 68px) from 1000px down.
- **Headline** (`headline`): Ruled row titles.
- **Title** (`title`): Titles of the two selectable cards.
- **Item Title** (`item-title`): The four small items under the ruled rows.
- **Wordmark** (`wordmark`): stage in the top nav, after the 16px mark.
- **Lede** (`lede`): The one Slate paragraph under the H1; max 56ch, 17px on a phone.
- **Body** (`body`): Ruled row sentences, Slate, max 60ch.
- **Body Small** (`body-sm`): Selectable card text; the small items use 14.5px.
- **Node Title** (`node-title`): Task titles in the lanes; 13px in the turned lanes on a phone, 14px in docs diagrams.
- **Button** (`button`): Copy button and guide links.
- **Command** (`command`): The install command; 12px on a phone.
- **Meta** (`meta`): Machine roles, harness names, states, counts and step labels.

### Named Rules
**The Mono Is Metadata Rule.** JetBrains Mono carries commands, code, machine roles, harness names inside cards, states and counts. Titles and sentences are Geist.

## Layout

The landing is 1192px wide at most, with 24px gutters (16px on a phone). In order: headline; lede and harness list beside the install command; lane scene; two cards; five ruled rows; four small items; footer.

| Width | Behavior |
| --- | --- |
| 1230px and up | Lanes at full size |
| 1064 to 1229px | Lanes at 0.92 zoom, 0.86 below 1140px |
| 768 to 1063px | The lanes turn: machines across, order down. The two cards become a switch above the scene |
| 1000px and below | Hero stacks, headline turns fluid, small items go to two columns |
| 767px and below | Turned lanes with narrow cards that show the harness mark only; rows and diagrams stack in one column |
| 374px and below | A turned card puts its mark and state on separate lines |
| 480px and below | Small items go to one column |

### Named Rules
**The Turn Not Scroll Rule.** Below 1064px the lanes turn a quarter: machines run across, order runs down, and every task, arrow, state and handoff stays. It never becomes a list, a sideways-scrolling strip or a tiny copy of the lanes.

## Elevation & Depth

No shadows. Depth comes from hairlines, the `panel` tint and, in dark, `surface` over `bg`.

## Shapes

- **4px** (`mark`): inline code and other small vocs parts.
- **6px** (`control`): buttons, chips, theme toggle, handoff label, parts and tasks in docs diagrams.
- **10px** (`panel`): scene, scene task cards, selectable cards, install box, diagram frames and machine boxes.

Vocs' pills and step markers also take 6px.

### Named Rules
**The Square Marker Rule.** State markers are 7px squares and the stepped brand mark has square corners. So is the 9px connection marker in the docs grid on a phone. Nothing else is square.

**The Dashed Means Waiting Rule.** A dashed border or arrow is something that has not happened: a waiting task, an unmet need, an empty connection. Met needs are solid ink.

## Components

### Lane scene (signature)
One example tree, eight tasks across three machines (`src/components/scene/`). Steps run left to right and machines top to bottom. A bar names the tree and its counts. Lanes are 118px high with a 168px machine column; task cards hold a title, harness mark and name, and state. Below 1064px the same tree is drawn on turned lanes (`TurnedLanes.tsx`): a column per machine at any width, a row per step, and arrows in the bands between rows, with the handoff label on the arrow it travels. Met arrows are 1.5px solid ink; waiting arrows are 1.25px dashed Slate. One ink label shows a handoff. It is static HTML and CSS. `mise run website:capture` makes the README covers and `og.png` from it; never edit those images.

### Selectable cards
Two radio cards directly under the scene: "On your computer", then "Across machines" (selected on load). The whole card is the label and its guide link stays clickable. Rest: `line` border. Hover: `line-strong`. Selected: `fg` border on `panel`. Focus: 2px ink outline. Choosing one computer fades the lanes; no task moves.

Below 1064px their titles become a two-part switch above the scene, so the change is in view: `line-strong` frame, selected part filled with ink, only the selected way's text and link under the scene. The markup is the same; CSS places it.

### Install command
A bordered box with the command and an ink Copy button. Hover mixes the ink to 86%; the label reads "Copied" for two seconds and is announced. A long command scrolls inside the box.

### Ruled rows
Title, one or two sentences and a guide link in a 5fr, 7fr and 160px grid, between hairlines. No icon, picture or box.

### Links
Ink with a `line-strong` underline, offset 3px, that turns to full ink on hover. The harness list and footer drop the underline and shift between ink and Slate.

### Docs diagrams
HTML figures with a caption (`src/components/diagrams/`): machine boxes on `panel`, white parts, harness chips, task cards and labeled arrows. The stage server is the one ink-filled part. On a phone they stack and arrows point down.

### Docs prose and code
Code blocks sit on `panel`; long lines scroll under a pinned Copy button that is always visible on touch screens. Agent prompts wrap. Warning callouts are written in ink: the tint, border and icon carry the yellow.

### Navigation and footer
Vocs' top nav with the 16px mark and an 18px wordmark. The footer is one hairline row with the mark, links, license and a three-way theme toggle: Slate icons, `panel` on hover, ink fill when selected.

### Motion
The landing has one authored move: the tree opens on one computer, then the machine lanes draw in between 0.9s and 1.85s. Switching cards fades machines over 300ms and draws the lanes over 600ms (`cubic-bezier(0.16, 1, 0.3, 1)`). Everything else is a 150ms color change. Under reduced motion the lanes are there from the start and switching is instant.

## Do's and Don'ts

### Do:
- **Do** use the `--st-*` tokens, and check light and dark.
- **Do** pair every state color with its word.
- **Do** list harnesses alphabetically and at equal weight.
- **Do** put one computer before several machines.
- **Do** reuse the scene's cards, arrows and markers when a docs page needs a diagram.
- **Do** keep every page readable without script or motion.

### Don't:
- **Don't** add a brand hue, gradient or shadow.
- **Don't** round state markers or the brand mark, or use a radius outside 4, 6 and 10px.
- **Don't** put a label above a heading or number the sections.
- **Don't** add a second picture or a demo per feature to the landing.
- **Don't** add another entrance animation.
- **Don't** set warning text in yellow.
