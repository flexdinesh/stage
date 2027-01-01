<p align="center">
  <img src="apps/website/public/logo.svg" width="64" height="64" alt="">
</p>

<h1 align="center">stage</h1>

<p align="center">
  <b>One task manager for all your agents and machines.</b><br>
  Plan work for your coding agents, link the tasks that depend on each other, and let stage run them in order.
</p>

<p align="center">
  <a href="https://stage.hoplabs.dev/docs/guides/harnesses#claude-code"><picture><source media="(prefers-color-scheme: dark)" srcset="apps/website/public/harnesses/claude-code-dark.svg"><img src="apps/website/public/harnesses/claude-code-light.svg" width="20" height="20" alt="" valign="middle"></picture>&nbsp;Claude&nbsp;Code</a>
  &nbsp;&nbsp;&nbsp;
  <a href="https://stage.hoplabs.dev/docs/guides/harnesses#codex"><picture><source media="(prefers-color-scheme: dark)" srcset="apps/website/public/harnesses/codex-dark.svg"><img src="apps/website/public/harnesses/codex-light.svg" width="20" height="20" alt="" valign="middle"></picture>&nbsp;Codex</a>
  &nbsp;&nbsp;&nbsp;
  <a href="https://stage.hoplabs.dev/docs/guides/harnesses#opencode"><picture><source media="(prefers-color-scheme: dark)" srcset="apps/website/public/harnesses/opencode-dark.svg"><img src="apps/website/public/harnesses/opencode-light.svg" width="20" height="20" alt="" valign="middle"></picture>&nbsp;OpenCode</a>
  &nbsp;&nbsp;&nbsp;
  <a href="https://stage.hoplabs.dev/docs/guides/harnesses#t3-code"><picture><source media="(prefers-color-scheme: dark)" srcset="apps/website/public/harnesses/t3-code-dark.svg"><img src="apps/website/public/harnesses/t3-code-light.svg" width="20" height="20" alt="" valign="middle"></picture>&nbsp;T3&nbsp;Code</a>
</p>

<p align="center">
  <a href="https://stage.hoplabs.dev">Website</a> ·
  <a href="https://stage.hoplabs.dev/docs">Docs</a> ·
  <a href="#quick-start">Quick start</a>
</p>

<p align="center">
  <picture>
    <source media="(prefers-color-scheme: dark)" srcset="docs/assets/readme-cover-dark.png">
    <img src="docs/assets/readme-cover-light.png" width="880" alt="An example tree of eight tasks spread over a MacBook, a worker called studio and a Mac mini. Claude Code, Codex, OpenCode and T3 Code each run some. Two tasks are completed, three are running, and the rest wait for the tasks they need.">
  </picture>
</p>

## Quick start

The desktop app runs everything on your computer, with the harnesses you already have. macOS and Linux.

```sh
curl -fsSL https://raw.githubusercontent.com/flexdinesh/stage/main/scripts/install.sh | sh
```

1. Open **Stage** and choose **Connect a harness**.
2. Choose **New task**, write a prompt and start it.

No desktop, or more than one computer? See [self-hosting](https://stage.hoplabs.dev/docs/guides/self-hosting) and [multiple machines](https://stage.hoplabs.dev/docs/guides/machines).

## Status and security

stage is pre-1.0 and maintained by one person. Expect breaking changes between [releases](https://github.com/flexdinesh/stage/releases). Builds are not signed yet.

It needs macOS 12 or later, or Linux, and at least one harness: Claude Code, Codex, OpenCode or T3 Code. The Linux desktop app also needs GTK 3 and WebKitGTK 4.1.

stage starts coding agents as your OS user, with the permissions you choose for each task or the harness's defaults.

**A personal server has no sign-in. Anyone who can reach its address can read your work and run agents on your machines.** By default it listens only on your computer. Before you expose it, read [how to secure it](https://stage.hoplabs.dev/docs/guides/machines#2-secure-it).

To report a vulnerability, see [SECURITY.md](SECURITY.md).

## Usage

- **[Harnesses](https://stage.hoplabs.dev/docs/guides/harnesses)**: pick the harness and model for each task.
- **[Backlog](https://stage.hoplabs.dev/docs/guides/backlog)**: save an idea now, start it when the prompt is right.
- **[Task trees](https://stage.hoplabs.dev/docs/guides/trees)**: link tasks so they run in order and pass their results on.
- **[Multiple machines](https://stage.hoplabs.dev/docs/guides/machines)**: optional. Add a worker on another machine and send it tasks.
- **[Your agent](https://stage.hoplabs.dev/docs/guides/agents)**: let it plan, run and report tasks over the CLI or MCP.
- **[Private requests and Vault](docs/vault.md)**: approve one use by a trusted program and optionally save a value on the main machine.
- <a id="https-and-push-notifications"></a>**[Notifications](https://stage.hoplabs.dev/docs/guides/phone)**: get a push when a task needs you. Other devices need an HTTPS address.
- **[Schedules](https://stage.hoplabs.dev/docs/guides/schedules)**: create a fresh task every day, or on any cron.

Found a bug, have an idea or want to build stage from source? See [CONTRIBUTING.md](CONTRIBUTING.md).

## License

[MIT](LICENSE)

Claude Code, Codex, OpenCode and T3 Code names and logos belong to their owners and are shown only to indicate compatibility.
