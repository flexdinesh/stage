# ADR 0041: Events, machine commands and many servers

- **Status:** accepted (2026-12-28), Stage task #1321. This record changes no
  code. Each [step](#order) ships as its own PRs.
- **Refines:** [ADR 0004](0004-queue-port.md) (the Queue gains machine jobs)
  and the design-only Events and Leases of
  [storage.md](../storage.md#design-only-events-leases) (#409).
- **Amends when step 7 ships:** the "one replica" rule of
  [ADR 0002](0002-machines-and-workers.md), on Postgres only.

## Context

Two needs meet here:

- **Many servers.** Run several Stage containers on one Postgres database,
  so a server can die or be replaced without stopping work. Today a second
  server exits 75 ([single owner](../storage.md#single-owner)).
- **Webhooks.** Users build automations on what happens in Stage.

Postgres replicas are a separate matter and already work: Stage talks to the
primary, and after a failover it restarts against the new one.

The one-owner lock is not the real limit. It protects these assumptions
(found by reading the code; none was run with two servers):

| Assumption | What breaks with two servers |
| --- | --- |
| A worker's channel, its pending calls and its presence live in one process (`workerchan.Hub`) | The other server sees the machine as offline. A worker's `POST` that reaches it gets 409 `channel_replaced`, and the worker reconnects |
| Runners exist per connection on every server | A server without the machine puts its schedules on hold and backs off its launches |
| Startup recovers every launching task (`RecoverLaunching`) | A new server recovers launches another server is still running |
| "First answer wins" is checked in memory (`coordinator.answer`) | Two people's answers can both reach the harness |
| The connections cache is dropped only by this process's writes | Stale routing on the other server |
| Harness setup loads credentials once | A token renewed on one server is stale on the other |
| Push presence, the login limiter, desktop sign-in codes, the `claimed` flag and enrollment checks are in memory | Wrong or missing answers, depending on which server gets the request |
| Machine 1 is "this machine" | Every server acts as machine 1 |
| Migrations may drop or rename columns; API and channel versions match exactly | An old server fails while a new one rolls out |

One gap exists with a single server too: a stop requested while its machine
is offline stays pending forever. `coordinator.RetryStop` is reached only
from `observe.PollActive`, which only tests call.

## Decision

1. **Three building blocks, on both engines, in our own tables:**

   | Block | Answers | Example |
   | --- | --- | --- |
   | **Event** | What happened? Many readers, never changed | `task.completed` |
   | **Job** | What must be done? One worker, own retries | deliver a webhook, stop a run |
   | **Owner** | Which server acts for this machine now? | server B holds machine 4 |

2. **No event or workflow SDK at the core.** The candidates add more to
   handle than they remove ([evaluation](#sdks-evaluated)). The existing
   Queue already gives transactional enqueue, retries and fencing.
3. **Machine work becomes durable jobs.** Stop first, then answers and
   launches.
4. **Webhooks read events and are delivered as jobs**, one per endpoint,
   signed with the [Standard Webhooks][sw] format and its Go library.
5. **One server owns each machine at a time.** Any server takes any request
   and routes machine work to the owner through Postgres.
6. **Many servers is opt-in and Postgres only.** Events, webhooks and machine
   commands work the same on SQLite, which stays one server with in-process
   wake-ups. Desktop and local installs therefore get all of them.

## Events

A rule in `internal/db` writes an event in the same `Write` as its change, so
an event exists exactly when the change does.

| Column | Meaning |
| --- | --- |
| `id` | internal order |
| `public_id` | `evt_...`, sent as `webhook-id` so receivers can drop repeats |
| `team_id`, `visibility`, `owner_id` | who may see it, copied from the work |
| `type` | `task.completed` |
| `subject_kind`, `subject_id` | the task, tree or schedule |
| `occurred_at`, `data` | when, and the public payload as sent |

- **Public events are a contract, journal events are not.**
  [Journal rows](../storage.md#journal-events) change freely. An event type is
  documented, only gains fields, and a breaking change gets a new type name.
- **First types:** `task.completed` (accepted), `task.to_review`,
  `task.failed`, `task.needs_input`. Each follows the one
  [task status](0030-one-task-status.md).
- **Small payloads:** ids, title, status, times and a link. Never prompts,
  notes, results, answers or session text.
- **No cursor for work.** On Postgres, ids are taken before commit, so a
  reader that remembers "last id seen" can skip an event that commits late.
  A consumer that must not miss events gets a job in the same `Write`
  instead, as Web Push does with `push.entry`.
- **Kept 30 days**, then pruned.

## Wake-ups

A wake-up says "look again" and carries ids only. Postgres uses
`LISTEN/NOTIFY`, sent in the transaction; SQLite uses an in-process kick
after commit. **Losing one is always safe:** every listener also polls, and
rereads everything when it reconnects. First users: the job runner, the inbox
stream, the connections cache and machine requests.

`LISTEN` needs a session, as the ownership lock already does, so a
transaction-mode pooler (PgBouncer) stays unsupported.

## Machine commands

A machine command is a job with a `machine_id`. A server claims it only while
it owns that machine and the machine is online, so an offline machine spends
no attempts, and the job starts when the machine returns.

Delivery is at least once, so each command checks what already happened
before it acts:

| Command | Runs again safely because | When the outcome is unknown |
| --- | --- | --- |
| **Stop** | It targets one attempt's own session, never its replacement. A run that ended settles it | Send again |
| **Answer** | One row per session and request, unique in the database: the first commit wins, others get 409 | Reread the request. Still pending: show "not confirmed" and let a person resend. Resend automatically only where the harness deduplicates |
| **Launch** | The attempt, its checkpoint and its launch marker already identify it | Find the session by its marker, as recovery does now. Never launch a second one blindly |

**Stop is the pilot.** `RequestStop` enqueues the job in its own `Write`; the
job calls today's `DispatchStop`. Personal mode still stops a reachable run
directly, as a persisted stop would block the messages people send to redirect
a stopped session. It persists the stop when the machine cannot be reached, so
that is accepted as pending instead of failing.

## Webhooks

```
task.completed ─► webhook.event job ─┬─► webhook.send (endpoint 1)
  (one Write)      picks endpoints   └─► webhook.send (endpoint 2)
```

- **Isolation.** One job per endpoint, with a limit per host, so a slow or
  dead endpoint delays only itself.
- **Access.** An endpoint belongs to a team and a person. It gets team-visible
  events, plus that person's own private work only if they ask for it. Access
  is checked again at each delivery. Losing it stops delivery.
- **Private addresses are blocked by default.** The check runs on the
  address actually dialed, after DNS, on every attempt. It covers loopback,
  private, link-local, carrier NAT and cloud metadata ranges. HTTPS only, no
  redirects. An operator can allow named hosts, for example an n8n on the
  same network.
- **Retries.** Any 2xx is success. Otherwise back off with jitter over about
  three days. `410` disables the endpoint at once; so do five days of
  failures. The owner is told either way.
- **Secrets** are shown once and rotate with an overlap in which both sign.
  Signing needs the raw value, so it is stored like harness secrets, and
  [backups are secrets](../storage.md#backups).
- **No order promised.** Receivers use `occurred_at` and `webhook-id`.
- **Visible.** Each endpoint shows recent deliveries with status and timing,
  and has Send test and Redeliver. Response bodies are not stored.

## Machine ownership

```
request ─► any server ─┬─ owns machine 4: calls the worker
                       └─ does not: row in Postgres ─► owner ─► worker
```

- **The worker picks the owner by connecting.** The server that accepts its
  channel takes the `machine_owners` row: server id, version, expiry. The
  version increases with each new owner.
- **Renewed every 5 s, expires after 20 s**, on the database's clock. A
  server that cannot renew closes the channel and stops that machine's loops
  before the expiry.
- **Fenced.** Observations and command outcomes carry the owner version, and
  a write with an old one is refused, so a paused server that wakes up
  changes nothing.
- **Owner-only loops:** observation, schedules, releases, launch recovery and
  discovery for that machine. Recovery runs when a server takes a machine,
  not once at startup for all.
- **Work without a machine** (sweeps, pruning, agent-run schedules) takes a
  named lease of the same kind.
- **Machine 1 is one machine with one owner.** Any server can take it, as it
  only reaches harnesses over the network in the Docker image.
- **Live reads** (transcripts, models, folders) from another server are a
  short-lived request row and a reply row, woken by `NOTIFY`. A caller that
  gets no reply in time sees "machine offline", as today.
- **Worker `POST`s** can reach any server, which passes them to the owner the
  same way.

A local prototype of the request and reply (Postgres 19, unlogged table, one
host, so without real network time):

| Load | p50 | p99 |
| --- | --- | --- |
| 1 KiB, one at a time | 0.5 ms | 0.9 ms |
| 1 KiB, 50 at once | 7.1 ms | 12.8 ms |
| 256 KiB, 10 at once | 6.5 ms | 12.4 ms |
| 4 MiB, 2 at once | 30 ms | 42 ms |

**If a server dies**, its workers reconnect to another server. Saved work
continues there. Open live reads fail and are retried by the caller.

## In-memory facts

| Fact | Moves to |
| --- | --- |
| First answer wins | The unique answer row above |
| Connections cache | Stays, dropped by wake-ups, with a short maximum age |
| Harness credentials | Reread when their row's revision changes. One owner renews |
| Desktop sign-in codes, login limiter | Rows with an expiry. Codes stored hashed |
| Push presence, machine presence and load | Rows with an expiry, written on change and on a slow heartbeat |
| `claimed` flag, enrollment checks | Read from the database |
| Pending private setup output in the data dir | Handled by the machine's owner |

## Rolling deploys

- **Schema:** a release works with the previous release's code. A column is
  dropped one release after the last code that uses it. The gate is a test
  that runs the previous release against the new schema.
- **API and channel:** a server accepts the current and the previous version.
- **Clocks:** job leases use the server's clock, with a 30 s margin. A server
  more than 10 s from the database's clock refuses to join.
- **Shared access** allows only loopback TCP or a socket today, so a load
  balancer needs a proxy beside each server. Step 7 adds an explicit trusted
  proxy setting.

Only then does the one-owner lock become optional. A server without the
opt-in still takes the exclusive lock; servers with it share it. The two kinds
can never run together.

## Order

| Step | Ships | Useful with one server |
| --- | --- | --- |
| 1 | This ADR | |
| 2 | Machine jobs, with stop as the pilot | Yes: fixes the offline stop |
| 3 | Events, wake-ups, webhooks | Yes: automations |
| 4 | Answers and launches as commands | Yes: they survive a restart |
| 5 | In-memory facts moved to the database | Partly: restarts lose less |
| 6 | Machine ownership and routing | No |
| 7 | Rolling deploys, then many servers as an opt-in | Yes: updates without downtime |

Steps 4 to 7 do not depend on webhooks, so webhooks can move last. The proof
for step 7 is a test with two servers and one worker that kills the owner
mid-launch, mid-answer and mid-stop, and finds nothing lost or done twice.

## SDKs evaluated

Watermill was run on Postgres 19 and SQLite (1.5.3, `watermill-sql` 4.1.5,
`wmsqlitemodernc` 0.1.2). The others were read, not run.

| SDK | Finding |
| --- | --- |
| **Watermill** | Publishing inside our transaction works on both engines, for about 0.3 MB. But each topic runs one message at a time, with one subscriber or two (20 messages of 200 ms took 4 to 5 s). A message that keeps failing blocks all after it. On Postgres a 6 s handler delayed an unrelated topic by 6.1 s, as its transaction stays open. One dead webhook would hold up the rest |
| **River** | Rejected in ADR 0004. Its SQLite driver is [still experimental][river-sqlite] |
| **DBOS Transact** | Supports both engines, but its documented [automatic recovery across servers][dbos-recovery] uses Conductor, which needs a [commercial licence in production][dbos-licence] |
| **NATS JetStream** | A second durable system to run, with three nodes for availability, and no transaction shared with our change |
| **Standard Webhooks** | Adopted for signing: small, and receivers get ready-made verifiers |

Revisit if Stage events should go to Kafka or NATS. Watermill can then relay
the events table behind our port, without callers changing.

## Rejected alternatives

| Alternative | Why |
| --- | --- |
| Servers call each other over HTTP | Needs peer addresses, a network path and credentials between servers. Postgres is already shared. Revisit if large reads load it too much |
| Sticky sessions at the load balancer | A browser and a worker would still land on different servers, and a restart breaks it |
| Webhooks straight from journal rows | Makes every internal wording change a breaking change, and journals hold private text |
| One leader does everything, others wait | Simple and gives failover, but not more capacity. It is what step 6 gives if one server owns every machine |
| Exactly-once commands | Not possible across a harness we do not control. We detect and show an unknown outcome instead |

## Consequences

- A server can die without losing saved work, but a machine is briefly
  offline while its worker reconnects.
- We own more code: event types, endpoint rules, leases and routing. The
  `storetest` suite and the two-server test are its proof.
- Postgres carries live traffic between servers. Large transcripts are the
  cost to watch.
- Every migration from step 7 on takes two releases to remove anything.
- Event names and payloads become a promise to users.

## Settled in later steps

- Step 3: tree and schedule events; exact retry times.
- Step 6: keep worker `POST`s and forward them, or move the channel to
  WebSocket so both directions reach one server. ADR 0002 rejected WebSocket
  partly for its dependency, which Stage has since taken on. Decide on
  measured load.

[sw]: https://github.com/standard-webhooks/standard-webhooks/blob/main/spec/standard-webhooks.md
[river-sqlite]: https://riverqueue.com/docs/sqlite
[dbos-recovery]: https://docs.dbos.dev/conductor/distributed-recovery
[dbos-licence]: https://docs.dbos.dev/conductor/self-hosting/hosting-conductor
