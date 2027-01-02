# ADR 0050: Commands on other machines, and without a person waiting

Status: stage 1 accepted (2027-01-02), stages 2 and 3 proposed. Extends
[ADR 0048](0048-elevated-commands.md); the capability is `exec`
([ADR 0049](0049-capability-modules.md)). The people stage 1 lets run commands
on a machine also see its packages ([ADR 0051](0051-machine-packages.md)).

## Context

Today an agent asks for one exact command on the machine its task runs on, and
a person approves each one. Stage should also be able to set up worker machines,
for example install a CLI tool on five of them, and later do so at night.
That needs three more things, each riskier than the last: another machine,
several machines under one approval, and no approval at the time.

The rules of ADR 0048 stay in every stage:

- An agent asks. Only a person gives permission.
- The person sees the exact bytes that will run, where, and as whom.
- Root passwords are sealed to one run and never stored.
- A running command is never silently widened, retried or moved elsewhere.

## Stage 1: another machine

`stage exec run --machine ID [--root] -- COMMAND`, `exec_run {machineId}`.

- **Whoever may use the machine may run commands on it**: its owner, and the
  people and teams its owner shared the machine with (a machine grant,
  [ADR 0033](0033-teams-v1.md)). A machine starts private to its owner. A grant
  on one connection is not enough. There is no second permission to manage.
- **The person whose run asked approves**, as today, and needs that access when
  they approve and at every reply. The prompt leads with the machine's name and
  the user the command runs as.
- **The same rule holds everywhere**: on the run's own machine, on another one,
  and for a command typed on a machine's page. ADR 0048 allowed only the owner.
- **What that gives a grantee:** as the user, nothing new, since a task they start
  there can already run anything as that user. As root, they need that user's
  password.
- **The owner keeps control:** they see and can stop every command on their
  machine, and `off` refuses everyone. Others see only their own commands.
- **Losing access ends it.** A waiting request expires and a running command is
  stopped, as when its run is over.
- **The output goes to the asking agent,** so it can leave the machine.
- `dir` is a path on that machine, its user's home by default. Nothing is copied
  between machines.
- The command still ends with the run that asked for it, and a run still has one
  open command.

## Stage 2: one approval, several machines

`stage exec run --machine ID --machine ID --script FILE`.

- **The approval names the exact script and the exact machines.** The server
  keeps the script's text and SHA-256, shows the whole text, and refuses a
  change. A different script or another machine is a new request. No "all
  machines" and no labels: a machine added later was never approved.
- **The script runs as an argument** (`sh -c TEXT`), never from a file. A file
  could be replaced between the approval and `sudo`. It keeps today's 16 KiB
  limit; larger work belongs in a package the script installs.
- **Each machine is its own run** with its own state, output, questions and Stop.
  One failure does not stop the others unless the request says
  `--stop-on-failure`, which then runs them one at a time.
- **Passwords:** one field per machine. "Same password for all" is a choice the
  person makes in the browser. Either way each is sealed to its own machine's
  run.
- **Access:** the person approving needs access to every machine named.
- **Expiry:** an approved machine that is offline runs when it returns, within 24
  hours of the request if the command needs no root. A root run needs the machine
  online at approval: Stage has no password to keep for later.

## Stage 3: no person at the time

`stage exec run --allowed NAME [--machine ID]`.

A person allows a script in advance on a machine's page. An agent can suggest
one with a normal request; it can never add, change or widen one.

- **An allowed script is** a name, its exact text, root or not, a machine and an
  end date (90 days by default). It takes no arguments and no input. A script
  that asks a question fails.
- **As the user,** the server checks the name, hash, machine and date, and sends
  the text it holds.
- **As root,** there is no stored password, so the machine itself must allow it.
  Adding the script asks for the password once. Stage then writes a root-owned
  copy outside the user's reach and one `sudoers` rule for that exact file, no
  arguments, with its SHA-256 and the end date (`NOTAFTER`), so it ends even if
  Stage is gone. Removing the script removes both, which takes the password or
  `sudo` on that machine.
- **What that gives away:** every process of that account can run that script as
  root, at any time, without Stage. ADR 0048 rejected `NOPASSWD` because it gives
  away everything. This gives away one reviewed script. The page says so, and
  root scripts must be safe to run at any moment, as often as anyone likes.
- **Every run is recorded and notified.** A per-machine switch turns all of them
  off at once in Stage; the root rules stay until removed on the machine, and the
  page says which are left.

## Record

Each run keeps who asked (task and session), who allowed it and when, the
machine, user, command or script hash, and the result, for 90 days. Output is
kept as in ADR 0048.

## Order

Stage 1 alone covers setting up a machine by hand with an agent's help. Each
later stage needs the one before it. Stage 3 as root is the only part that
changes a machine's own security settings, and can be left out.

## Rejected

- **Keeping root passwords in the vault.** One server break-in would then be root
  on every machine.
- **A root helper service on workers.** It makes every worker update a root
  update.
- **Approving a pattern** (`apt install *`). Arguments run code: a package name
  can be a file, an option can name a hook.
- **SSH from the server to workers.** It needs keys and open ports, and a second
  path beside the worker channel.
- **Ansible or similar inside Stage.** A script can call one. Stage's part is
  who approved what, and where.
