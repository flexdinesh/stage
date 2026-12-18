<p align="center">
  <img src="apps/website/public/logo.svg" width="64" height="64" alt="">
</p>

<h1 align="center">stage</h1>

<p align="center">
  <b>One backlog for every coding agent.</b><br>
  Queue work for any connected harness, link tasks that depend on each other, review final replies, and choose when the next one starts.
</p>

<p align="center">
  <a href="https://stage.hoplabs.dev/docs/concepts/connections#claude-code"><picture><source media="(prefers-color-scheme: dark)" srcset="apps/website/public/harnesses/claude-code-dark.svg"><img src="apps/website/public/harnesses/claude-code-light.svg" width="20" height="20" alt="" valign="middle"></picture>&nbsp;Claude&nbsp;Code</a>
  &nbsp;&nbsp;&nbsp;
  <a href="https://stage.hoplabs.dev/docs/concepts/connections#codex"><picture><source media="(prefers-color-scheme: dark)" srcset="apps/website/public/harnesses/codex-dark.svg"><img src="apps/website/public/harnesses/codex-light.svg" width="20" height="20" alt="" valign="middle"></picture>&nbsp;Codex</a>
  &nbsp;&nbsp;&nbsp;
  <a href="https://stage.hoplabs.dev/docs/concepts/connections#opencode"><picture><source media="(prefers-color-scheme: dark)" srcset="apps/website/public/harnesses/opencode-dark.svg"><img src="apps/website/public/harnesses/opencode-light.svg" width="20" height="20" alt="" valign="middle"></picture>&nbsp;OpenCode</a>
  &nbsp;&nbsp;&nbsp;
  <a href="https://stage.hoplabs.dev/docs/concepts/connections#t3-code"><picture><source media="(prefers-color-scheme: dark)" srcset="apps/website/public/harnesses/t3-code-dark.svg"><img src="apps/website/public/harnesses/t3-code-light.svg" width="20" height="20" alt="" valign="middle"></picture>&nbsp;T3&nbsp;Code</a>
</p>

<p align="center">
  <a href="https://stage.hoplabs.dev">Website</a> ·
  <a href="https://stage.hoplabs.dev/docs">Docs</a> ·
  <a href="#install">Install</a>
</p>

<p align="center">
  <picture>
    <source media="(prefers-color-scheme: dark)" srcset="docs/assets/readme-cover-dark.webp">
    <img src="docs/assets/readme-cover-light.webp" width="880" alt="Animated: an agent in a terminal runs the stage CLI to add four tasks, one per connection, and group them into a tree. Each task lands in stage's task list with its harness (Claude Code, Codex, OpenCode, T3 Code), then Start ready is pressed and all four go running.">
  </picture>
</p>

Coding agents are fast. Keeping track of what they should do next is the slow part. stage is a self-hosted task manager for [Claude Code](https://code.claude.com), [Codex](https://github.com/openai/codex), [OpenCode](https://opencode.ai) and [T3 Code](https://github.com/pingdotgg/t3code): write prompts ahead of time, pick the harness and model per task, link tasks that depend on each other, and let agents plan work into it themselves. You review each final reply in stage and decide when the next task starts.

It runs on your own machine as a desktop app or a headless server. Connect as many harnesses as you use; projects, journals and accepted results stay on your server, even when a harness is offline.

## Features

- **Write the prompt now. Start it later.** Save a task with its prompt, harness, model, effort and workspace (root or worktree). It waits in the backlog until you start it, or until something you queued starts it.
- **Tasks wait for what they need.** Put tasks in a tree, across projects if needed. A task becomes ready when you complete its needs in stage, and each one's final reply, links and branch are handed off into its prompt. Stacked work can start from a need's branch.
- **Plan in one session. Fan out across harnesses.** Agents use stage's MCP server or CLI to create tasks, build trees and pick the harness and model each piece needs. `task add --claim` tracks the current session's work, and `--needs` queues work to follow it.
- **Run it once at nine, or every weekday.** Start a backlog task at a set time, or make a schedule (presets or 5-field cron, per-schedule time zone) that spawns a fresh task on every fire.
- **Know when work needs you.** Install stage as a PWA and get a push when a task needs input, fails, is ready or is done. Answer questions and approvals in the task's Session tab. The app badge counts what is waiting.
- **One place for the whole picture.** The Dashboard puts needs input first, then trees, running, finished, ready and backlog work across projects. Append-only journals keep each task's and tree's findings and decisions.
- **Small things that add up.** Ctrl K palette, `/` snippets, pinned model defaults, prompt screenshots, and copyable task references that agents resolve with `read_ref`.

Full behavior: [docs/features.md](docs/features.md).

## Install

On Linux or macOS, choose one install per user. **Stage** hosts your projects and tasks, with an optional desktop app. **Stage Worker** runs harnesses for an existing Stage server. Both include the `stage` CLI and MCP.

```sh
curl -fsSL https://raw.githubusercontent.com/flexdinesh/stage/main/scripts/install.sh | sh                  # desktop
curl -fsSL https://raw.githubusercontent.com/flexdinesh/stage/main/scripts/install.sh | sh -s -- --headless  # CLI/server only
curl -fsSL https://raw.githubusercontent.com/flexdinesh/stage/main/scripts/install-worker.sh | sh           # worker only
```

Open **Settings > Connections** on the server to [connect your harnesses](https://stage.hoplabs.dev/docs/concepts/connections). To [add a worker](https://stage.hoplabs.dev/docs/install#worker), choose **Add machine** and follow the install, join and start steps on the other computer. A fresh headless server starts its service unless you pass `--no-service`. [Install and update](https://stage.hoplabs.dev/docs/install)

## Share a Stage server

Stage starts in personal mode. Anyone who can reach a personal listener on your trusted network can operate it. To share one server with named accounts in isolated teams, set `STAGE_MULTI_USER=1` and put Stage behind HTTPS with a private upstream. The first admin claims the installation, becoming instance admin and admin of the default team, then invites people. Work is Team or Private, each machine belongs to the person who paired it and is shared deliberately, and a run's live session stays with whoever started it. [Set up shared access](https://stage.hoplabs.dev/docs/guides/self-hosting#enable-shared-access)

## For agents

Set up your agents once on each machine with Stage (the server's or a worker's). `stage install` prints the same steps; Stage installs neither the skill nor the snippet itself:

```sh
npx skills add flexdinesh/stage -g   # the Stage skill (Claude Code, Codex, OpenCode, ...)
stage setup                          # prints the snippet for ~/.claude/CLAUDE.md or ~/.codex/AGENTS.md, then a check
stage setup --mcp                    # optional: also register stdio MCP (Claude Code, Codex)
```

Then a session can queue and link work itself through the CLI (`stage call TOOL JSON` runs any MCP tool by name) or over MCP (`create_task`, `create_tree`, `start_tree`, ...):

```sh
stage task add --title "Add sessions table" --prompt "..." --effort high   # backlog
stage tree new --title "Auth" 41 43:41 42:43                               # 43 needs 41, 42 needs 43
stage task add --title "Plan auth" --claim                                  # this session's work, claimed (say #44)
stage task add --title "Deploy" --prompt-file deploy.md --needs 44         # runs after you report #44 done
```

Per-harness setup and the full tool list: [Agent setup](https://stage.hoplabs.dev/docs/install#set-up-your-agent), [MCP tools](https://stage.hoplabs.dev/docs/reference/mcp).

## HTTPS and push notifications

Push notifications and installing the PWA need a secure context. `http://localhost` is one, so both work in a browser on the stage machine with no setup. Other devices (phone, laptop) need HTTPS with a certificate they trust, for example:

```sh
tailscale serve --bg http://127.0.0.1:7380    # https://<machine>.<tailnet>.ts.net, tailnet only
```

or Caddy (`reverse_proxy 127.0.0.1:7380`) with a real or mkcert certificate. Add that HTTPS origin to `STAGE_PUBLIC_URL` or `STAGE_ALLOWED_ORIGINS`, or stage answers `403 host … not allowed`. Then open the URL, add it to the Home Screen (iOS 16.4+) or Dock (macOS Safari), and enable Settings, Notifications. Full setup, proxy streaming settings and the security model: [Self-hosted server](https://stage.hoplabs.dev/docs/guides/self-hosting#notifications).

## Docs

User guides: [stage.hoplabs.dev/docs](https://stage.hoplabs.dev/docs) (overview, concepts, usage: desktop app, self-hosted server, multiple machines; guides; reference).

Engineering contracts:

- [architecture.md](docs/architecture.md): ownership, UI hosts, platform contract, documentation ownership
- [api.md](docs/api.md): REST API, MCP and CLI contract
- [features.md](docs/features.md): detailed feature behavior
- [install.md](docs/install.md), [release.md](docs/release.md): installer, updates, release assets
- [runtime.md](docs/runtime.md), [service.md](docs/service.md): server runtime, listeners, origin policy, per-user service
- [desktop.md](docs/desktop.md): desktop app
- [development.md](docs/development.md): development tasks and Stage Dev installs

## License

[MIT](LICENSE)

Claude Code, Codex, OpenCode and T3 Code names and logos belong to their owners and are shown only to indicate compatibility.
