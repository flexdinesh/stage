# One-time secret requests

The [trusted-host path](../adr/0046-one-time-secrets.md#trusted-host-product-path)
uses the current task and Stage's account and machine permissions. **Off by
default.** An operator can [enable a local consumer](../runtime.md#enable-a-local-consumer)
or [pin a shared HTTPS worker](../runtime.md#enable-a-worker-consumer).
A disabled server returns unavailable and never opens an input form. The isolated
launch capability in the harness manifest describes a different guarantee.

## Scope and eligibility

All paths below start with
`/api/tasks/{id}/attempts/{attempt}/secret-requests`. Use the current
task ID and positive `launchAttempt` from the task. All routes are team
scoped. Use the normal [team selection](access.md#team-selection) header.
No scope fields in JSON. The server checks the live task, project, attempt
and revision, session, connection, installation, team, initiator and machine
registration again in receipt transactions.

- A current confirmed Stage launch on the main machine or pinned worker, running or
  needs_input, active connection, no stop, pause, archive, close,
  completion or schedule. No external session, agent claim or personal worker run.
  The [adapter](../harnesses.md#trusted-host-proposals) must confirm an
  active top-level session on that machine. An adapter reinstall or a
  changed native execution invalidates the review. A receipt can still
  be read while Stage authorizes the attempt, even if delivery is down.
- Shared mode requires the attempt's verified account, current membership,
  work visibility, live access and retained destination rights. An account
  agent can propose for that account with live read access. A machine
  credential alone has no delegation. The registration owner or an admin
  gets no override. Personal mode uses the implicit local owner.
- Agent routes require one `Stage-Caller-Session: connectionId:externalSessionId`
  matching the current task session, including for support and status.
  Use the existing caller-session transport in CLI and MCP. The hint never
  authenticates a person. Never include a secret anywhere on these routes.
- Owner routes require live interaction and the [owner transport](../runtime.md#one-time-input).
  Omit caller-session, tool and credential headers. Shared requests use the
  canonical browser session cookie. Keep team and origin checks. Never use
  agent tools, the worker gateway, ordinary questions, a general mutation
  queue or retry middleware for approval. Fetch directly with no caching,
  redirects, logging, persistence or automatic replay. Treat all proposal
  text as untrusted. Render it literally with argument boundaries and
  distinguish supply alone from approving use.

## Agent routes

| Method and suffix | Request | 200 response |
| --- | --- | --- |
| GET `/support` | No body | `{"available":true,"code":""}` or `{"available":false,"code":"secret_unavailable"}` or `{"available":false,"code":"secret_session_unavailable"}` |
| POST (base path) | `{requestId,key,purpose,command?}` | Status |
| POST `/{ref}/propose` | `{command}` for a ready reference | Status |
| GET `/{ref}` | Optional `?waitSeconds=0` through `25` | Status |

Support is for this run. `secret_unavailable` means no trusted target.
`secret_session_unavailable` means the harness or active session could
not confirm support. Neither code discloses adapter diagnostics. The
request or proposal checks exact command
equality. A status wait returns immediately for ready or terminal states.
Otherwise it returns on the first observed state change or timeout. A
timeout leaves the state unchanged. Bound the client wait independently.
A reference is a lookup ID only. No agent inventory, private read, value,
output, execution ID, child error or approval handle.

Use JSON with exact field names, no extra or duplicate fields, nulls,
trailing values or content encoding, at most 64 KiB. All UUIDs are
canonical lowercase nonzero strings. Generate a fresh random UUID for
`requestId` per new request and reuse it only for identical retries on
that attempt. No generic replay key. An identical request or identical
proposal on the same reference returns current status while the snapshot
exists. The reference itself identifies the single proposal slot. A
changed retry conflicts. After restart or snapshot expiry use status by
reference. Reusing a spent request ID cannot open another review.

```json
{
  "requestId": "64b5877f-ee17-41e6-bb34-5d94b7d27778",
  "key": "example",
  "purpose": "Check the configured account",
  "command": {"executable": "/opt/consume", "args": ["check"], "dir": "/"}
}
```

`key` matches `^[A-Za-z0-9][A-Za-z0-9._-]{0,63}$`. Purpose is nonblank
printable UTF-8 up to 512 bytes. Command requires absolute executable and
working directory and an explicit ordered string array (empty allowed).
At most 64 arguments and 8192 printable UTF-8 bytes total. No shell
parsing, expansion or path normalization. All these fields are public.

Status has exactly `{ref,state,expires}`. Expiry is an RFC 3339 timestamp,
ten minutes from creation. One open request, 32 total per attempt.
Combined requests go from `pending_input` to `running` on approval.
Omit command to request supply only. Approval becomes `ready` with input
in memory until the same deadline. Proposing the exact command changes
it to `pending_approval` with a fresh revision and decision. Approval then
enters `running`. Terminal states are `denied`, `expired`, `succeeded`,
`failed` and `unknown`. Never redispatch after uncertainty. Cancellation
can leave effects. A lost acknowledgement can leave `running` until
recovery. Startup expires open reviews and marks interrupted runs unknown.

## CLI and MCP

Use `stage context --json` or `get_context` first. Use the returned
`callerTaskId` and `launchAttempt` only when `secretRequestsAvailable` is
true. A missing caller, unsupported run, older server or failed support
check leaves the feature off. For a disabled attempt, `secretRequestsReason`
offers fixed guidance about configuration or checking caller access.
The check grants no access and reveals no program inventory. Each call uses
the usual [caller and team selection](agent-interface.md#agent-interface).
Supply no private values, even as labels, reasons or arguments.

Both MCP profiles (stdio and HTTP) take `taskId`, `attempt` and the optional
`callerSession` argument on all three tools. The caller must resolve.
The remaining fields match the agent routes above.

| Tool | Additional fields | CLI |
| --- | --- | --- |
| `request_secret` | `requestId`, `key`, `purpose`, optional `command` | `stage task request-secret ID --attempt N --request-id UUID --key LABEL --purpose TEXT [--dir DIR -- EXE ARG...]` |
| `run_with_secret` | `ref`, `command` | `stage task run-with-secret ID --attempt N --ref REF --dir DIR -- EXE ARG...` |
| `get_secret_request` | `ref`, optional `waitSeconds` | `stage task secret-status ID --attempt N --ref REF [--wait-seconds 0..25]` |

Generate the request UUID before submitting and retain it for identical
retries. The CLI passes every argument after the executable literally,
including empty strings and flags. Quote them for your own shell. Supply
the operator's exact absolute working directory before `--`. For example,
given an enabled consumer and a fresh request ID in `$id`, the request looks like this.

```sh
stage task request-secret 7 --attempt 1 --request-id "$id" --key sample \
  --purpose "Check the configured account" --json --dir / -- /opt/consume check
```

For deferred use omit the entire command including `--dir`. Wait for
`ready`, then propose the command once using the returned reference.
The owner makes a second decision in Stage. No tool can approve, supply
input, list keys or retrieve output.

CLI exit 0 means a receipt was read, including denial, expiry or failure.
Inspect `state` before continuing. `--json` returns the same three fields
as MCP. A wait defaults to zero and allows five extra seconds for transport.
A failed request gives a tool error or nonzero exit. Access failures and
missing work give `session_unavailable`. Unexpected responses or transport
errors give `secret_uncertain`. Read status by reference when available.
Never start a replacement use to recover an uncertain result.

## Owner routes

| Method and suffix | Request | 200 response |
| --- | --- | --- |
| GET `/reviews` | No body | `{reviews: HostReview[], available: boolean}` with zero or one actionable item |
| POST `/{ref}/decision` | `{revision,decision,allow,value?,save?,saved?}` | Status |
| GET `/vault` | No body | VaultList |
| POST `/vault` | VaultChange | Updated VaultList |

`available` reports whether the session and target support this run. Never prompt
on false, an empty list, mismatched scope or an expired review.
HostReview contains Status fields plus public navigation UUID `reviewId`, numeric `taskId`, `attempt`,
`projectId`, `teamId`, `accountId`, `machineId`, the session
`{connectionId,externalSessionId}`, target ID `target`, `key`, `purpose`,
`command` (null for supply alone), UUIDs `revision` and `decision`, and
owner-only booleans `worker` and `vaultEnabled`. A worker receives one-time
input only. Fetch the catalog for a review only on explicit `worker:false`
and `vaultEnabled:true` with a direct command in `pending_input`. Older
servers can omit the flags. Neither flag authorizes use or guarantees an
unlocked catalog. Require a fresh matching VaultList before offering save
or reuse.
Display the exact scope, purpose, expiry and command before accepting a
human choice. Refresh after every action. A decision applies to this
snapshot once. Fire a generic review notification only for actionable
reviews. Never copy the input into notifications or the session.

`allow` is a required boolean. Include `value` only when allowing `pending_input`.
It is required unless using an exact saved entry. One UTF-8 string of 1 to 4096 bytes, no NUL,
CR or LF. The service adds LF. Denial and the second approval omit the
field entirely. Sign-out invalidates held input. A new use requires a
new decision even after failure. Responses are private and no-store.

## Saved input

Local only. Worker runs reject vault management and both `save` and `saved`.

Requires [separate operator opt-in](../runtime.md#enable-saved-input).
Use the current task attempt and the same private owner transport for
every operation. Management needs an eligible live run, even with no
pending review. Fetch directly. Never persist metadata or inputs in
application caches. The [TypeScript client](../../packages/app/src/api/client.ts)
provides `secretVault`, `changeSecretVault` and `approveVaultUse` alongside
`decideSecret`. [Types](../../packages/app/src/api/types.ts) mirror these bodies.

- **VaultList** is `{taskId,attempt,projectId,teamId,accountId,machineId,revision,target,entries: SavedEntry[],lastUsedAt}`.
  Compare the scope and target with the current run and review. `lastUsedAt`
  maps entry IDs with recorded use to UTC timestamps. Keep it out of the
  pin. The opaque vault revision changes on mutation, saved use,
  restart or change of run. It is distinct from the review revision.
  **SavedEntry** is `{id,name,version}` with canonical UUID, public key
  syntax and positive integer version. No value read or export.
- **VaultChange** requires the latest vault `revision` and exactly one
  shape below. Present the operation, target, name and current version
  where applicable for explicit confirmation. Up to 128 unique names.
  Creation assigns a new ID and version 1. Replacement keeps the ID and
  increments the version. Removal retires that ID. Refresh after conflicts.

| Action | Body |
| --- | --- |
| Create | `{revision,action:"create",name,value}` |
| Replace | `{revision,action:"replace",entry: SavedEntry,value}` |
| Delete | `{revision,action:"delete",entry: SavedEntry}` |

For an allowed **direct** `pending_input` decision, send the review's
`revision`, `decision`, `allow:true` and exactly one of the following.

| Owner choice | Extra fields |
| --- | --- |
| Supply once, including an override | `value` only. Leaves any saved entry untouched. |
| Save and use once | `value` and `save` equal to the current **vault revision string**. Creates under the reviewed key. Never overwrites. |
| Use saved once | `saved` equal to the exact SavedEntry with the reviewed name. No value. |

Never auto-select by name. A save failure prevents dispatch. The save may
persist even if execution fails or the response is lost. Refresh metadata
and check status before taking further action. A stale selection cannot
authorize a different version. The receiver permit orders delivery against
revocation. It cannot recall input already released. Supply without a
command still takes only one-time input. Denial and second approval
take none of these fields. Agent support, receipts, CLI and MCP never
report whether storage or an entry exists.

## Manage saved values

Open **Settings > Vault** and choose a live task you started on the main
machine. Confirm the project, machine, account and target. A pending request
is optional. **Add value** takes a public name and a masked value. Use the
name as the request key. Only the name, version and last use appear in the
list. Last use records a spent delivery permit, even if the command failed.
An older entry may have no recorded time. There is no reveal or copy action.

**Replace** retires the displayed version. **Delete** asks for confirmation
and retires the entire entry. Neither recalls input already sent. Revoke
the credential at its provider as well. If the list changed, **Refresh**
and check the version again. For a locked vault, follow the
[operator recovery procedure](../runtime.md#rotate-or-recover-saved-input).

On a direct request, leave the checkbox clear to supply a one-time value.
This leaves a matching saved value untouched. **Save … in Vault** followed
by **Save and allow once** creates a new entry. For an existing name, check
**Use saved … once**, compare the version and choose **Allow saved once**.
Every command needs a fresh decision. **Deny** sends neither input nor a
selection. An unavailable vault never triggers an automatic fallback.

## Review in Stage

The task row and Session tab mark a pending private request. **Review**
opens the current Session above the normal questions. Compare the task,
run, machine and target. Treat the key and reason as agent claims. Check
each quoted argument, including empty strings, and the working directory.
Only use the masked field. **Allow once** approves this exact command.
**Provide once** supplies a value without running anything. A later command
has its own notification and needs a fresh **Allow once**. **Deny** sends
no value. Each decision clears the field. Leaving the view also clears it.
Receipts show status only. If delivery is uncertain, do not repeat it.

The public marker is independent of the reference and decision fields.
It rotates on proposal and cannot authorize a read or a decision. A
[review link](notifications.md) for another marker never selects the
current request. Task polling and notification delivery update the hint.
Private reads bypass query caches and decisions bypass mutation queues.
The host, account and chosen consumer must be trusted. Browser extensions,
password managers and other same-user processes are outside this guarantee.

## Errors and integration

Standard access, team, origin and content-type errors apply. Hidden,
unsupported or stale runs, missing or mismatched callers and absent
receipts get 404 `session_unavailable` (hidden work can return the
ordinary task 404). A disallowed owner transport gets 403
`secret_owner_required` or the existing principal or gateway denial.
400 `secret_invalid` covers body, IDs and wait bounds. 409 codes are
`secret_unavailable` (session, target or requested vault unavailable or changed),
`secret_vault_locked` (owner catalog read failed and locked saved input),
`secret_command_unavailable` (not the pinned command), `secret_busy`
(open request or cap) and `secret_conflict` (changed retry, stale review
or wrong state, stale vault revision, duplicate name, full catalog or changed entry). On 503 `secret_uncertain` read status. Do not resend a
decision.

Go clients can mirror [Request, Command, Status and HostReview](../../server/internal/secretuse/host.go)
and [the handler bodies](../../server/internal/api/handlers_secrets.go).
Only the UI implements decision input. The built-in
[local provider](../../server/internal/machine/consumer/consumer.go) reads
`STAGE_SECRET_CONSUMER` at startup. Embedders can override it with
`serve.Options.SecretTarget` on explicit operator opt-in. It receives `context.Context` and [db.HostRun](../../server/internal/db/host_secrets.go)
and returns `(secretuse.HostTarget, bool)`. Resolve one trusted local
machine consumer. Return false on any unsupported placement or doubt.
Supply a stable public ID (same syntax as key), exact Command and
`Run(context.Context, io.Reader) secretuse.State`. Change the ID on any
policy or consumer change. Resolution must be cheap, concurrent and
side-effect free. Run must revalidate the pin before reading, connect
only private stdin, honor cancellation, discard both outputs and keep no
input. Return succeeded, failed or unknown. The server caps execution at
one minute. No arbitrary runner, remote fallback or privilege elevation.
