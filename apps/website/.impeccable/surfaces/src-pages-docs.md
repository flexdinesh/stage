---
version: 1
slug: "src-pages-docs"
primary_target: "src/pages/docs"
related_targets: ["src/pages/_root.css","src/components/diagrams"]
---

## Scope
Docs at `/docs/*` (src/pages/docs, vocs layout themed by src/pages/_root.css). Mode: Read.

## Audience and task
Someone installing stage or using one part of it. Introduction and Quick start cover one computer. Concepts say what each part is, each page led by one diagram. Guides are short procedures. Reference is lookup (CLI, MCP, Configuration). Each fact has one page; others link to it. No REST API reference (repo-only). Ask AI is off on every page.

## Direction contract
THESIS: Vocs' reading layout kept intact, re-inked in stage's world so the docs feel like the app's manual.
OWN-WORLD: Stage tokens mapped onto vocs variables: white / #1a1d23 ground, ink links, hairline borders, app radii, Geist body, JetBrains Mono code, state tones only on states and callouts.
STORY: The reader finds the page, sees what the thing is, follows a few steps, and leaves.
FIRST VIEWPORT: Vocs top nav, sidebar, content at a readable measure, outline right. On a concept page the diagram is in it.
FORM: Vocs default layout plus HTML diagrams in the landing scene's language (machine boxes, task cards, ink arrows) that stack on a phone. seed: none (pinned) "use vocs to bootstrap the website ... adopt the theme to use the same/similar theme as stage."
FINISH: unreviewed and undocumented is unfinished; this build ends with the finish review, the verdict, DESIGN.md, and every shipping raster carrying its provenance

## Constraints
Ask AI never shown; no invented claims; content sourced from the engineering contracts (docs/*.md) and code per docs/architecture.md "Documentation ownership".
