# ADR 0046. One-time secret use

Accepted for the isolation proof. Product integration is gated below.

## Context

An agent can identify a missing credential before it knows which program
will use it. The owner wants to supply it from the task and keep it out of
chat, shell history, tool responses and journals. A normal question stores
its answer or forwards it to the harness. Redacting output after delivery
cannot undo that disclosure.

The [current agent sockets](../runtime.md#agent-credentials-on-private-sockets)
do not delegate a private identity to a run. A session header, caller
environment variable or project membership cannot serve as one. Personal
mode also grants implicit access. A process running as the Stage user can
reach the same private files and sockets. See [SECURITY.md](../../SECURITY.md).

## Decision

Keep the approval in Stage, execution with the adapter, and plaintext out
of the agent protocol. Follow [ADR 0007](0007-harness-boundary.md). A
trusted broker outside the shell owns two distinct capabilities per run.

- The adapter binds an authenticated launch channel to the agent side.
  The channel determines the run. No caller field selects it. The agent
  can request a name with a reason, propose an exact executable, argv and
  directory, and poll a receipt. Names, reasons and arguments are public.
- Only the owner side can review, deny, supply or allow. The review includes
  the bound scope, immutable command and a fresh decision ID. A new command
  requires a new decision. The public reference authorizes nothing.
- The target is fixed for the binding's lifetime. It must pin the execution
  environment including executable and inputs, check containment before
  accepting a command and enforce it again at dispatch. No host fallback.
  Pass one bounded UTF-8 line with LF over private stdin. No shell, tty,
  value in argv or environment, shared file, child output or raw errors.
  Return a coarse outcome. A failed or uncertain launch consumes approval.

### Lifecycle

The proof accepts a pinned human-initiated team attempt. Personal,
automated and agent-initiated runs lack an independent owner proof here.
These limits apply to the experiment. Product support depends on verified
identity, not on the label of a run.

| Capability | Input | Output |
| --- | --- | --- |
| Agent.Request | Request ID, key, public reason, optional command | Receipt |
| Agent.Propose | Reference, exact command | Receipt |
| Agent.Status | Reference | Receipt |
| Owner.Review | Bound run | Scope, receipt, key, reason, command if known, fresh decision ID per review step |
| Owner.Decide | Decision ID, allow or deny, input only at first grant | Receipt |

A receipt contains only reference, state and request deadline. A reference
has no meaning on another channel, even for the same session metadata.
The decision ID selects a review within the owner capability. It is never
a credential. Invalid input leaves review open. Unsupported operations,
stale decisions and exhausted capacity fail without echoing request data.

One open request per binding. Identical agent retries return current status.
A changed request with the same ID conflicts. Keep up to 32 receipts for
the life of the binding. Never evict to accept a replay. The in-memory
proof deliberately loses the binding and all references at restart.

| Review | Owner action | Result |
| --- | --- | --- |
| Key and command | Supply and allow once | Running, then succeeded, failed or unknown |
| Key alone | Supply once | Ready in memory, no execution |
| Ready, then agent proposes command | Allow once without new input | Running, then terminal |
| Any pending review | Deny | Discard input and close |

Input is 1 to 4096 bytes without CR, LF or NUL. The broker adds one LF.
The ten-minute deadline starts with the request and never slides. Stop
pending work and clear held bytes on expiry or revocation. Cancel the
binding on run end, authorization loss, reconnect or target change. Bound
execution independently at one minute. Once dispatch starts, cancellation can leave
effects. Never automatically retry an unknown outcome. Clearing owned
buffers is best effort and gives no guarantee about OS or runtime copies.

### Evidence and limits

The internal Go contract has no product callers. Run `mise run check:secret-use`
on a native Docker daemon. The test adapter binds the launched agent's
private pipes to its own request capability. The host test acts as owner.
A separate consumer uses the same immutable scratch image and restrictions
as the agent. The image has one test program, no mounts from the host,
no external network, a read-only root and no Docker output log. The
consumer deliberately echoes disposable input. Check the actual agent
exchange and the consumer's containment. Ordinary Go tests exercise
revocation, racing decisions, expiry, replay and isolation across bindings.

The test trusts the host, Docker daemon and test owner. It demonstrates
channel separation, not human presence, real harness isolation or secure
enrollment. Do not send real credentials. Even an approved program can
encode input in side effects, timing or its exit status. Restrict consumers,
egress and attempts. No arbitrary program has a universal non-disclosure
guarantee.

## Product gates and surfaces

1. Prove one adapter can keep a launch channel outside shell authority and
   bind the installation, team, owner, project, task attempt, session,
   connection, machine registration and immutable sandbox. Declare support
   through execution capabilities and preflight. Reject unsupported or
   stale runs. Never upgrade ordinary agent credentials.
2. Require independent enrollment and fresh user verification tied to the
   reviewed transaction. Route private submissions directly to the trusted
   custodian. Exclude bodies from traces, retries, caches and event streams.
   Require protected transport, including end-to-end protection for a
   remote target. Disable remote delivery until verified.
3. Add one server policy for request, use and status across REST, CLI and
   MCP. Expose no read or inventory tool. The owner-only review belongs in
   the Session Requests panel with a generic Review notification. Preserve
   unrelated harness questions. Store only minimal decision metadata and
   durable consumption IDs. Reconcile interrupted dispatch by receipt.
4. Add optional encrypted reuse separately. Scope entries to the owner,
   project and machine. Keep wrapping keys outside storage. Rotation or
   removal invalidates outstanding approvals. Saving grants no future use.
   Manage metadata, replacement and deletion in Settings.

The [receipt store](../storage.md#one-time-decisions) adds an unused
metadata table for gate 3. Until the gates are met there is no new route,
tool, UI, worker message or production command runner. This avoids presenting a
nonfunctional or unsafe fallback to a person entering a secret.
