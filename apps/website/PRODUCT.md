# Product

<!-- impeccable:product-schema 1 -->

## Platform

web

## Users
Developers who already run coding agents (Claude Code, Codex, OpenCode, T3 Code, often more than one). They arrive deciding whether stage is worth installing, then come back to the docs to connect harnesses, link tasks, set up their agent or add a machine. They read on a laptop most of the time and skim on a phone.

## Product Purpose
The marketing and documentation site for stage, a self-hosted task manager for coding agents. Success: a visitor understands in one viewport that stage runs linked tasks across harnesses and machines, sees that it starts as one desktop app, and copies the install command.

## Positioning
One task manager for all your agents and machines. The harness runs the session; stage owns the tasks, their order and their results, across every harness and machine. Every harness is equal: Claude Code, Codex, OpenCode and T3 Code, always listed alphabetically.

Two ways to run it, always in this order:
1. **On your computer (start here).** The desktop app runs its own server and uses the harnesses on that computer. No workers, containers, web address or account.
2. **Across machines (optional).** The same server plus a worker on each extra machine. The server can be the desktop app's, a headless install or a container, and needs a web address the workers can reach.

The points, in order: every harness in one task list; a backlog; trees that run in order and hand results on; more machines and Auto; agents that plan and run the work. Then notifications, results that stay, schedules and self-hosting.

## Operating Context
- Static site (vocs, full-static) on Cloudflare Workers static assets, deployed by Workers Builds from `main` (docs/website.md).
- Facts come from the engineering contracts (docs/*.md) and the code; docs/architecture.md maps each contract to its page. No REST API reference on the site (repo-only, docs/api.md).
- Personal stage has no sign-in: whoever reaches its address controls it. Shared access (`STAGE_MULTI_USER=1`) adds accounts and teams. Any page that gives the server a web address says how to secure it first.

## Brand Commitments
- Name: stage (lowercase) in the README and on the landing; Stage in docs prose.
- Same visual world as the stage app: ink on white or near-black, hairline borders, the app's radii (4px marks, 6px controls, 10px panels), color only on states, harness marks and machine icons; Geist with JetBrains Mono for metadata.
- One visual on the landing: an example tree over machine lanes. The README cover and og.png are captures of it.

## Evidence on Hand
No testimonials, customers, user counts or metrics exist and none may be invented. The example tree's projects, tasks and machine names are illustrative.

## Product Principles
1. Lead with one computer; show more machines as the way to grow.
2. One strong picture, then short text that links to a guide.
3. Each fact lives on one page.
4. Say exactly what the product does: Auto picks the machine only; code moves between machines as pushed branches.
