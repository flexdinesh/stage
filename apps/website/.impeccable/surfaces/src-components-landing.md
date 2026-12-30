---
version: 1
slug: "src-components-landing"
primary_target: "src/components/landing"
related_targets: ["src/pages/index.mdx","src/components/scene"]
---

## Scope
Marketing landing page at `/` (src/pages/index.mdx, src/components/landing, src/components/scene). Mode: Persuade.

## Audience and task
A developer who runs one or more coding agents (no harness privileged) deciding whether to install stage. They must see that one task list runs linked tasks across harnesses and machines, that it starts as a desktop app on their own computer, and that more machines are optional. They act by copying the install command or opening Quick start. No metrics or testimonials.

## Direction contract
THESIS: One tree of tasks drawn over machine lanes says the whole product: order runs left to right, machines run top to bottom, and each card carries its harness. The two ways to run it are the controls of that picture. Refuses the feature grid with a demo per feature.
OWN-WORLD: The stage app's world: white / #1a1d23 ground, 1px hairlines, app radii (4, 6, 10), Geist display tracked -0.038em, JetBrains Mono metadata, ink arrows for met needs and dashed ones for waiting; color only on states, harness marks and machine icons.
STORY: The visitor reads the headline, sees eight tasks on one computer spread over three machines without a task moving, picks a way to run it, then reads five short rows and copies the command.
FIRST VIEWPORT: Desktop: top nav; H1 on two lines; a row with the lede and harness list left and the install command right; the lane scene full width; the two ways right under it. Below 1064px the two ways become a switch above the scene and the lanes turn: machines across, order down, arrows kept.
FORM: Hero, scene with its two selectable cards, five ruled rows (title, sentence, link), four small items, footer. seed:6f7a4b044a0f04e3 (its roll record is no longer kept). The approved comp was the "Lanes" sketch, ported into src/components/scene and src/components/landing.
FINISH: unreviewed and undocumented is unfinished; this build ends with the finish review, the verdict, DESIGN.md, and every shipping raster carrying its provenance

## Signature interaction
Choosing "On your computer" fades the lanes and leaves the tree exactly where it was. Choosing "Across machines" draws them back.

## Motion grammar
One authored move on load: the tree opens on one computer, then the lanes draw in. Under reduced motion the lanes are simply there. Elsewhere only 150ms color transitions.

## Constraints
No eyebrow above headings; no section numbers; no invented claims; the scene is static HTML and needs no script to read.

## Raster provenance
`public/og.png` and `docs/assets/readme-cover-{light,dark}.png` are captures of this page made by `scripts/capture-scene.ts` (`mise run website:capture`).
