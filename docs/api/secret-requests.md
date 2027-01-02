# Secret requests: reviews and saved input

Part of the [REST API reference](../api.md): read its conventions, enums and shared shapes too.

The owner's side of [one-time secrets](../reference/secret.md): reviewing a request, supplying a value, saving values. That page has the agent's side, who may ask, the states, the limits and the agent's errors. **Off by default.**

All paths below start with `/api/tasks/{id}/attempts/{attempt}/secret-requests`. They are team scoped and take the normal [team selection](access.md#team-selection) header, with no scope fields in JSON. The server checks the live task, attempt, session, connection, initiator and machine registration again for every decision. An adapter reinstall or a changed native execution invalidates the review. A receipt can still be read while Stage authorizes the attempt, even if delivery is down. On a shared server only the account that started the run reviews: the machine's owner or an admin gets no override. Personal mode uses the implicit local owner.

Owner routes require live interaction and the [owner transport](../runtime.md#one-time-input).
Omit caller-session, tool and credential headers. Shared requests use the
canonical browser session cookie. Keep team and origin checks. Never use
agent tools, the worker gateway, ordinary questions, a general mutation
queue or retry middleware for approval. Fetch directly with no caching,
redirects, logging, persistence or automatic replay. Treat all proposal
text as untrusted. Render it literally with argument boundaries and
distinguish supply alone from approving use.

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

Standard access, team, origin and content-type errors apply, and the
[agent's codes](../reference/secret.md#errors). Hidden work can return the
ordinary task 404. A disallowed owner transport gets 403
`secret_owner_required` or the existing principal or gateway denial.
409 `secret_vault_locked` means the owner's catalog read failed and locked
saved input. `secret_unavailable` also covers a vault that is unavailable or
changed, and `secret_conflict` a stale review or vault revision, a duplicate
name, a full catalog or a changed entry. On 503 `secret_uncertain` read
status. Do not resend a decision.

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
