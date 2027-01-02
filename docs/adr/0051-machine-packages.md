# ADR 0051: Packages on a machine

Status: accepted (2027-01-02), Stage task #1412. Builds on
[ADR 0048](0048-elevated-commands.md) and
[ADR 0050](0050-exec-beyond-one-machine.md) (commands on a machine).

## Context

A new worker has Stage and nothing for it to drive. To install a harness, sign
in to it and sign in to GitHub, a person opens SSH to every machine. Stage can
already run a command there, show what it prints and pass on an answer.

## Decision

1. **A package is a declaration.** It has a name, a maker, one line of note, up
   to four steps and a check. Each harness declares its own in its setup module.
   The GitHub CLI is the one package that is no harness. The steps are install,
   update, start and sign in, and all but install are optional.
2. **A step is one shell line, the vendor's own.** The app sends it to the
   command runner as if the person had typed it
   (`POST /api/machines/{id}/elevated`), so it is shown, can be answered and
   stopped, and is recorded like any other. Nothing else runs it.
3. **The check decides, never the exit code.** `curl … | sh` can fail and exit
   0. After a step Stage asks the machine again: is the binary there, which
   version, does its service run, is someone signed in. That gives one state:
   `missing`, `stopped`, `signed_out`, `ready`, or `unknown` with the reason.
4. **The check changes nothing.** It runs only reading commands, each with a
   time limit, side by side. Two obvious ones do not qualify:
   `t3 service status` creates and cleans T3's data folder, so Stage asks T3's
   address instead. `gh auth status` and `gh auth token` renew an expiring
   sign-in and lose it when they are cut off, so Stage passes `--no-refresh`.
   It throws the token away unread.
5. **The machine answers for itself.** A worker returns the whole list with its
   commands (`worker.packages`), and the main server uses the same code for its
   own machine. An older or newer worker then shows what it can really run.
   Lines name the binary found by its full path, because the runner may not have
   it on `PATH`.
6. **People only, whoever may use the machine.** This is the rule of its
   commands (ADR 0050). Agents get no route, MCP tool or CLI verb. They can
   still ask for a command, which a person approves.
7. **Nothing happens by itself.** A new worker gets no package until someone
   presses a button.

## Adding a sign-in later

OpenCode and T3 Code have a start step and no sign-in yet. Adding one means
filling in `SignIn` in their declaration: the command, whether the person enters
a code on a site (`device`) or brings one back (`paste`), the site, what the code
looks like, and how to tell that someone is signed in. The check, the channel and
the route already handle it.

## Limits

- **Signed in means the CLI holds a sign-in.** Stage does not ask the provider
  whether it still accepts it.
- **Stage updates only the copy its install step makes.** Installing again would
  put a second copy beside one from pnpm, Homebrew or another installer, and the
  older one could still come first on `PATH`. So a package says where its
  installer puts the binary, and one found anywhere else has no update. For the
  GitHub CLI that is a copy mise did not install.
- **The check looks in the usual places.** It does not read a custom command
  path from a harness's settings, and looks for T3 at its default address.
- A first run of a CLI can create its empty settings folders.

## Rejected

- **Downloading and pinning versions in Stage.** The vendor's installer already
  picks the platform and the version. A pin would be one more thing to keep
  current, and a stale one installs a CLI its provider may refuse.
- **Root.** Every package installs for one user. System packages need a password
  and differ per system. A person or an agent can still run one as a command.
- **Uninstall.** Each vendor leaves different files behind, and sessions may be
  using them. Not in this version.
- **Storing credentials, or copying them between machines.** Each CLI keeps its
  own sign-in, where it renews it. Renewing one copy can end the others, and
  Stage would become worth breaking into.
- **A state machine for sign-ins.** The runner already shows the link or code and
  passes on an answer, and the check says whether it worked.
