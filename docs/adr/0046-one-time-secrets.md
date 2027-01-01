# ADR 0046. One-time secret use

Accepted for the isolation proof and the separate opt-in trusted-host path below.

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

## Trusted-host product path

The [one-time request API](../api/secret-requests.md) uses the existing
[installation trust model](../../SECURITY.md). This decision supersedes
the product hold below only for that path. The isolated design, enrollment
requirements and conformance tests still apply to claims of independent
verification or containment. The [shared HTTPS worker path](../runtime.md#enable-a-worker-consumer)
also trusts the registered worker account, credential and consumer. It
requires matching public policies and an encrypted one-time response on
the current attachment. Saved input remains local.
[Optional saved input](../runtime.md#enable-saved-input) trusts the same
host account to protect a separate operator key and current snapshot
pointer. Every saved use requires a fresh direct command approval. The
host cannot independently detect rollback of both locations.

An ordinary authorized agent can propose public metadata for its current
Stage attempt. A session hint is untrusted. Storage resolves the canonical
attempt and its owner, project, connection and registration. A human must
review each use of the pinned target in Stage. A supply-only decision holds
input for the remainder of the original ten minutes. A proposal then needs
a second decision on the exact command. A combined request needs one.
Decisions spend the current immutable revision through the receipt store.
A reference, session ID or retry never grants a use.

[Owner transport](../runtime.md#one-time-input) means the owning browser
session on a shared server, or the local Stage account through the private
desktop socket or direct loopback on an opted-in personal installation.
Stage trusts the host account, browser, server, proxy where present, and
operator-selected consumer. The service handles plaintext in process.
It cannot establish human presence independently or defend against a
malicious same-user process, a compromised UI or a consumer that discloses
its input. Clearing owned buffers is best effort. Only enable this path
where those assumptions hold. No registrar, extra daemon, Docker or new
harness operation is involved. No provider is enabled by default.

## Decision for the isolation proof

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
on a native Linux Docker daemon reached through a trusted local Unix
socket. The test adapter binds the launched agent's
private pipes to its own request capability. The host test acts as owner.
A separate consumer uses the same immutable scratch image and restrictions
as the agent. The image has one test program, no mounts from the host,
no external network, a read-only root and no Docker output log. The
consumer deliberately echoes disposable input. Check the actual agent
exchange and the consumer's containment. Ordinary Go tests exercise
revocation, racing decisions, expiry, replay and isolation across bindings.

The only reviewable target is `/probe` with one argument `consume` in
`/`. Its only input besides stdin is the executable in the pinned image.
Both roles use the same fixed environment and non-root identity in
separate containers. Before review the test checks the agent container
and pins that image and profile. At dispatch it creates a stopped
container, compares the resolved command, environment, mounts and limits
with the pin, then attaches stdin by container ID. The probe checks
descriptors, dump settings and identity before reading. The client
discards both output streams. An interrupted run or uncertain cleanup
returns `unknown` and consumes approval.

Negative tests change the executable, argument boundaries, writable
storage and environment. Separate test modes force an exit or leave a
child in another process group. The checks inspect the agent pipes,
container metadata and Docker logs for a disposable canary and verify
container removal after cancellation and timeout.

The test trusts the host, Docker daemon and test owner. It demonstrates
channel separation, not human presence, real harness isolation or secure
enrollment. Do not send real credentials. Even an approved program can
encode input in side effects, timing or its exit status. Restrict consumers,
egress and attempts. No arbitrary program has a universal non-disclosure
guarantee. The probe has a one-minute watchdog. A host or daemon failure
can still leave test resources behind. The host test controls Docker and
plays the owner. No shipped adapter provides this authority independently
of the session and server, or proves equivalent containment for a real
consumer. [Live delivery stays blocked](../harnesses.md#private-secret-requests).

### Independent owner verification

**Isolation proof activation BLOCKER.** No shipped Stage deployment has a trusted enrollment
path. Only isolated tests provision `server/internal/secretuse/ownerproof`.
There is no registrar, protected trust configuration, production verifier
instance or enrollment route. Keep independently verified entry and use disabled everywhere,
including personal mode, desktop, CLI, MCP and the owner socket.

Enrollment requires a registrar and review device outside the agent's OS
and browser authority, plus a server the agent cannot modify. The registrar
must independently identify the person and their installation, team and
immutable account ID, supervise a verified single-device WebAuthn registration
at the canonical HTTPS origin, and verify possession. Use a fresh opaque
user handle and a credential unique to that owner. Never accept an arbitrary
public key from a logged-in session. The registrar signs the Go
`json.Marshal(Enrollment)` bytes with Ed25519ctx and context
`stage/vault/owner-enrollment/v1`. This covers the pin, handle, credential
ID, COSE public key and initial signature counter.

Provision the registrar public key and expected `Pin` independently in
agent-inaccessible, rollback-resistant deployment state. `New` requires
the signature and matching installation, exact origin, team, account and
generation. Recovery requires the same independent identity check. Revoke
the verifier and pending decisions, advance the protected generation, then
register a new credential. Refuse stale generations after restore. Losing
that authority leaves verification disabled. Account reset, same-user
files, owner control, a session or an agent credential cannot replace it.

Use one verifier per active enrollment. Both calls require trusted server
facts from the claimed shared installation, a current browser credential,
the exact public Origin, live work and destination rights, and the human
initiator from `Attempt.LiveIdentity()`. Keep the shared Host and origin
checks. Resolve the current project, attempt, connection, session, machine
registration and sandbox from the trusted binding. Never take these facts
or a transaction snapshot from the assertion submitter.

- `Begin` stores a private copy of the entire review, including scope,
  request, expiry, key, reason, decision, executable, ordered arguments and
  directory, alongside the decision revision, operation, allow or deny
  choice, saved entry ID and version, machine ID, verified `db.SecretRun`
  and random challenge.
  The review device must display the scope and action faithfully.
  WebAuthn alone cannot attest what was displayed. Reissuing
  supersedes the previous challenge.
- `Verify` consumes the challenge under lock and compares the current
  transaction exactly. It requires a [WebAuthn assertion](https://www.w3.org/TR/webauthn-3/#sctn-verifying-assertion)
  with presence and user verification, the enrolled credential, exact
  origin and full hostname as RP ID. Reject cross-origin ceremonies,
  backup-eligible credentials and counter warnings. Expire at one minute
  or the request deadline, whichever comes first.
- Only `use` permits a command. `supply-only` reserves input. `save`
  creates a new entry. `replace`, `delete` and use of a saved entry pin
  its ID and positive version. Each step needs a separate decision.
  Standalone settings operations without a run remain disabled.
- The verifier holds at most 128 requests per enrollment until their
  original deadlines. Challenges and counters are process-local. A future
  route must recheck current authorization, binding and entry version and
  pass the same reference, revision and decision to the
  [receipt store](../storage.md#one-time-decisions) before release.
  Use the UUID revision verbatim and the canonical UUID strings for
  the review reference and decision. Pass the verified `Transaction.Allow`
  unchanged. Only a new proposal revision and decision can follow an
  allowed supply. Only a committed transition to `running` permits dispatch.
  Reject pending reviews across restart or revocation. Never
  reuse a success, log assertions or return verifier diagnostics.

`mise run check:secret-use` also exercises this boundary with disposable
signing keys and synthetic authenticator responses. It proves neither
independent enrollment in production nor protection of the review device.

### Composed one-time proof

[The conformance test](../../server/internal/secretuse/flow_test.go) joins
the private test dispatcher, a confirmed attempt in a temporary claimed
installation, a disposable authenticator and the isolated stdin consumer.
The dispatcher binds the agent endpoint. The test broker keeps the local
reference and decision private and pairs each immutable snapshot with the
store's canonical reference, decision and revision. The earlier in-memory
deadline applies throughout. A deferred request spends one decision to
hold input and requires a fresh signed decision on the exact proposal.

The verifier sees only metadata and the assertion. The receipt store
rechecks live rights with `auth.Service.StartAccess`. Only committed
`running` followed by `Receive` returning `true, nil` permits dispatch.
The receiver reports a coarse result through `Finish`. After a lost
acknowledgement, discard the binding and recover the receipt as
`unknown` before accepting traffic. Never replay the command.

This tests ordering and failure handling with synthetic browser facts
and cancellation signals. It does not prove live sign-out notification,
independent enrollment, protected custody or any shipped launch channel.
Isolated saved custody remains a separate test. The trusted-host product path does not use this verifier or claim these guarantees.

## Product gates and surfaces

For the isolated design, gate 1 remains **BLOCKED**. The [adapter support matrix and private launch
contract](../harnesses.md#private-secret-requests) describe what is missing
and how to exercise the isolated checks.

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
4. [Isolated vault custody](../storage.md#isolation-proof) is an isolated
   storage proof. `mise run check:secret-use` exercises encrypted reuse in
   the same sandbox with synthetic credentials and a test revision authority.
   Activation still requires independent enrollment, a separated key provider
   and rollback-resistant state. Saving grants no future use. Replacement,
   removal and rotation invalidate approvals. Keep Settings disabled until
   those gates and owner-only management are in place.

Both paths use the [receipt store](../storage.md#one-time-decisions).
The trusted-host API does not turn on isolated launch support.
