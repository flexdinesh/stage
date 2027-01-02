# Notifications and preferences

Part of the [REST API reference](../api.md): read its conventions, enums and shared shapes too. Its section index finds a section named in quotes.

## Notifications inbox

Shared access records each workspace notification event once, including when no device is subscribed. Each account has its own read state. Newly joined accounts see retained history as read, and live work stays visible. Entries older than 30 days are pruned hourly along with their receipts.

`Notification`:
```json
{
  "id": 12,
  "event": "needs_input",
  "taskId": 7,
  "treeId": null,
  "scheduleId": null,
  "externalSessionId": "thread-abc",
  "title": "Say OK",
  "text": null,
  "projectTitle": "stage",
  "projectId": 3,
  "url": "/tasks/7",
  "createdAt": "2026-11-08T10:00:00Z",
  "readAt": null,
  "currentState": "needs_input",
  "agentRun": false,
  "connectionId": 1,
  "links": { "native": "t3code://threads/env-1/thread-abc" }
}
```
`event`: a NotificationEvent. `taskId` is null for external sessions, tree and schedule events, or once the task is deleted. `treeId` is set on `tree_completed`, `scheduleId` on `schedule_started|schedule_skipped`; each is null once its tree or schedule is deleted. `update_blocked` names its machine by `url` (`/machines/<id>/settings`). Tree, schedule and machine rows have no `currentState`. `text` is an `agent_message`'s plain text, null on other events. `title` and `projectTitle` are snapshots at send time; a tree's `projectTitle` is its members' one project, or how many they span (`2 projects`), and null on entries recorded before trees named one. `projectId` is live: the one project the entry is about now, for its icon and link; null for a tree across several projects, a deleted subject or a session whose harness project is not bound to exactly one. The waiting sessions beside the inbox carry it too. `currentState` is live and reflects the task state or the observed state of an external session. It is null when unknown. `agentRun` is live too: the task has an open agent claim now, so its needs-input requests are the agent's questions (see [ask](../reference/ask.md)); false for every other entry.

Task notifications open `/tasks/<id>` or, for `needs_input`, `/tasks/<id>/session`. Both use the same task group key. Tree and schedule notifications open `/trees/<id>` and `/schedules/<id>`, machine ones `/machines/<id>/settings`. External notifications open `/?inbox`, with the harness destination in the inbox when available. Historical stored URLs are preserved. Emitted destinations derive from the subject and event.

A [private review](secret-requests.md) also uses `needs_input`. Only the
attempt owner receives it. Its generic title and push body omit the key,
reason, command and project. The URL `/tasks/<id>/session#review-<uuid>`
carries a public navigation marker. Lists and groups include
`reviewPending: true` while that marker is actionable. The task can still
be running. Normal needs-input preferences and task grouping apply.
Replayed spent alerts are marked read on the stream to suppress native
alerts, without changing inbox receipts. Push checks the marker again
at delivery. History alone never opens a replacement request.

An [elevated command](../reference/exec.md) that waits for its owner follows the same
rules, with the title "Command needs you" and the URL
`/tasks/<id>/session#command-<uuid>`. It notifies for the approval and for each
question, not after a wrong password.

### `GET /api/notifications`
Query: `limit` (default 50, max 200), `before` (id; only older entries), `group` (optional group key from the grouped inbox; restricts history to that task or session). 200 `{ "notifications": Notification[], "unread": number, "nextBefore": number | null }` newest first; `nextBefore` = the `before` for the next (older) page, null when none. `readAt` and `unread` apply to the authenticated recipient; `unread` counts groups with unread events. 400 bad `limit` / `before`.

### `GET /api/notifications/groups`
Query: `limit` (default 50, max 200), `cursor` (opaque `nextCursor` from the previous page), `filter` (optional; `unread` keeps groups with unread events and groups whose current state is `needs_input`). 200 `{ "groups": NotificationGroup[], "unread": number, "latestId": number, "nextCursor": string | null }`; `unread` counts groups with unread events. 400 bad `limit` / `cursor` / `filter`.

`NotificationGroup` extends `Notification` with `key` (stable task or session identity), `eventCount` (retained notifications for this group), and `unreadCount`. Its inherited notification fields describe the latest event; `currentState` stays live. A [private request](#notifications-inbox) that still waits under newer agent messages stays the one described, with the latest event's `id`. Group by task across restarts, or by external session, never by title. Deleted tasks retain their group via their task URL. Identity-less entries remain separate.

Groups whose current state is `needs_input` come first, then other groups; each section is newest-event-ID first. Aggregation precedes pagination, so repeated events cannot consume a page or cause older copies of a group to reappear. `latestId` is the global newest event ID captured before listing, independent of priority order; use it for Mark all read. Events inserted after that boundary remain unread. The bell counts groups with unread events.

Expandable history uses `GET /api/notifications?group=...`; it contains only that group's recorded notifications. Unknown current state displays as unavailable rather than falling back to an old event.

It also returns `waitingSessions: [{connectionId, externalSessionId, title, projectTitle, projectId, directory, links}]`. These are current external needs-input sessions with no recorded notification up to `latestId`. `directory` is the session's working folder when its harness reports one (null for T3); `links` may hold only a `command` (Claude Code) or nothing (a session answered where it runs). A harness whose attention policy is `silent` (Claude Code) never records events for sessions no task owns, so its waiting sessions appear only here and in the needs-input count. They have no notification ID, timestamp or read state. Resolving input or receiving a real event removes the silent row; a waiting row has no Track action. Startup suppression and delivery preferences remain unchanged.

### `POST /api/notifications/read`
Body `{ "upTo": number }` marks the recipient's entries through `id <= upTo` read. Alternatively, `{ "groups": string[] }` marks their entries in 1 to 20 groups, such as `task:12` or `session:<connectionId>:<externalSessionId>`. 204 on success. 400 when neither or both are sent, `upTo` < 1, or `groups` is empty, too long or has an empty key.

### `GET /api/notifications/unread-tags`
200 `{ "tags": string[] }`: push tags of groups with unread entries (`task:<id>` → `task-<id>`, `tree:<id>` → `tree-<id>`, `schedule:<id>` → `schedule-<id>`, `machine:<id>` → `machine-<id>`, `session:<connectionId>:<externalSessionId>` → `session-<connectionId>:<externalSessionId>`; identity-less groups have none). A group with unread agent messages also has `task-<id>-message`. Devices close shown notifications whose tag is missing (see "Clear on view").

### `GET /api/notifications/stream`
Server-sent events return inbox rows after a cursor, then live rows and the recipient's unread snapshots. Headers include `Content-Type: text/event-stream` and `X-Accel-Buffering: no`. Shared streams are private and use `Cache-Control: private, no-store, no-transform`. Personal streams use `no-cache, no-transform`. The first line is `retry: 3000`. 400 when the cursor is not an integer >= 0.

Cursor = a notification id: `Last-Event-ID` (reconnect) wins over `?after`. No cursor → cursor = the newest id (no replay). A cursor above the newest id (e.g. a reset database) → cursor = the newest id and `reset: true`.

Events, in order:
- `hello` (`id: <cursor>`): `{ "latestId": number, "reset": boolean }`. `latestId` = newest id at connect (0 when empty).
- `gap` (no id): `{}`, sent when more than 100 rows follow the cursor; only the newest 100 are replayed.
- `notification` (`id: <id>`), per row id > cursor, ascending: `{ "id": 12, "event": "needs_input", "createdAt": "2026-11-08T10:00:00Z", "read": false, "tag": "task-7", "title": "Say OK", "body": "Needs input · stage", "url": "/tasks/7", "tier": "loud", "projectId": 3 }`. `tag`, `title`, `body`, `url`, `tier` and `projectId` are the Push payload of that row; `tag` is `""` for identity-less rows. Replay includes rows already read (`read: true`).
- `unread` (no id) carries `{ "tags": string[], "badge": number, "unread": number }`. `unread` counts all groups with unread events, including those without tags. Desktop sums this count across servers. For compatibility `badge` remains the personal needs-input count or the shared recipient’s unread group count. Sent once after replay, then on changes.
- `access-ended` (no id) carries `{}` and terminates a shared stream when its session loses access. The host clears that session's badge, alerts, and reconnect cursor. A reconnect without valid credentials returns 401.
- `team-ended` (no id, shared servers only): see [Team delivery](#team-delivery-903).

Each new inbox row, read, prune, or task transition wakes the stream. It sends rows after the most recent row it sent and any changed unread snapshot. A ping every 15 seconds also recomputes the snapshot. Shared streams periodically recheck credentials without extending browser idle expiry. Reconnect after network loss or a server restart with the same session and its `Last-Event-ID`.

### Team delivery (#903)

Shared servers only ([ADR 0033](../adr/0033-teams-v1.md#inbox-push-and-badges-903)); personal mode keeps the contract above unchanged. Every inbox, badge, push and preference route except `POST /api/push/delivery` and `POST /api/presence` is team-scoped ([team selection](access.md#team-selection)); the stream takes `teamId` too.

- **Entries.** Each entry takes its subject's team, visibility and owner when recorded (a task, tree or schedule; a live session's entry is private to the run's initiator, #900). A request lists, counts, marks read and replays only the entries of its team that its account sees now: team entries, and private entries it owns. Receipts are per account and team-independent, so reading in one team never changes another. Filters stay global per account (`PUT /api/preferences/notifications`). A team-visible entry about a live session keeps `externalSessionId`, `connectionId`, `links` and the `/session` page only for viewers who may read that session live; others get the task link without them, in the list, the stream and push payloads. Entries recorded before Teams appear once their subject's team scope is backfilled; a session entry no task owns stays hidden.
- **Stream.** Event IDs (`hello`, `notification`) are opaque cursors (`v1.` prefix) bound to the installation, account, team and membership generation; clients store and send them back unchanged. A cursor from another team, account or membership resets to the visible baseline (`reset: true`), never a replay. A numeric cursor (older clients) is accepted unbound: the replay is filtered to the team anyway. The desktop sends its saved team as `teamId` and its last opaque id back ([desktop.md](../desktop.md#teams-v1)). Before hello, replay, every live row and every snapshot the stream rechecks the credential and the membership it was admitted with:
  - `team-ended` (no id) carries `{}`: the account left the team. The host clears that team's badge, alerts and cursor; a reconnect gets `403 team_forbidden`.
  - `access-ended`: the credential ended, as above; a reconnect gets 401.
  - A removal and re-add (a new generation) closes the stream without an event; the reconnect resets.
- **Push.** A browser's subscription delivers for one team, the one its last explicit `POST /api/push/subscriptions` named. Enabling it in another team moves it there and rotates its binding, so the old team's in-flight references redeem nothing; a refresh in the same team keeps the binding. `POST /api/push/subscriptions/check`, `DELETE` and `POST /api/push/test` act only on the binding of the request's team. Each device keeps its own team: another device of the same account changing teams changes nothing here. Fan-out and redemption push an entry only to devices bound to its team whose account is still an active member that sees it, unread; a push delayed past removal or logout redeems 204 or 401.
- **Payload.** A redeemed payload adds `teamId` and its `url` carries the team (`/t/<teamId>/tasks/7`); `badge` is that team's unread count. The service worker shows, counts, suppresses on focus and opens a payload only in its own team's windows, drops a payload whose `url` leaves its team, and on `{ "type": "notification-scope-changed", "teamId": n }` (sent when push is enabled in team `n`) drops the previous team's alerts, badge and in-flight deliveries.

## Notification rules

- An inbox entry commits with the change it reports, so a server stop between them loses neither. Its Web Push commits with it as a job, so a stop or a failing push service delays the push instead of losing it, within the event's maximum age ([Push delivery](#push-delivery)).
- A shared account's filter determines whether each new event arrives unread and can alert that account's devices. All workspace events remain available in shared history. In personal mode, the owner's filter determines which events are recorded and pushed.

- Tasks: a transition into `needs_input` ("Needs input") or `failed` ("Failed") notifies. Stored `url` = `/tasks/<id>` for stable group identity; push destination = the task URL. Other states (incl. `done` and `interrupted`) do not; older `done` task rows read "Run finished".
- Completed: acceptance by inferred completion, by an agent's complete action or by an agent's `done` report (see ["Agent-run tasks"](agent-run.md#agent-run-tasks)) notifies `completed` ("Task completed", `url` = `/tasks/<id>`, tag `task-<id>`). A person's complete action or report never notifies, in either access mode; a replayed `requestId` and a reopen never notify.
- Agent message: an agent working on a task tells the user something ([notify](../reference/notify.md)) and it notifies `agent_message` ("Agent message", title = the task's title, `text` = the message, `url` = `/tasks/<id>`, tag `task-<id>-message`). The task does not change, so it never counts as needing input. Its own tag keeps it from replacing the task's other alerts, a question above all.
- Tree completed: when an open tree's last member is accepted by a path that notifies `completed`, `tree_completed` ("Tree completed", title = the tree's title, `url` = `/trees/<id>`, tag `tree-<id>`) notifies for the acceptance that finished the tree (of concurrent ones, exactly one). A person's acceptance of the last member never notifies.
- Ready: a member of a tree run by agent with at least one need whose needs all have user acceptance (see ["Tree rules"](../reference/tree.md#tree-rules)) notifies once per readiness episode ("Ready to start", `url` = `/tasks/<id>`, tag `task-<id>`). So does a member of a tree run by Stage with no harness connection (Stage cannot launch it). Roots and other members of trees run by Stage never send it. A task a schedule run by agent spawns (a fire or Run now) sends it once, when spawned ([ADR 0024](../adr/0024-schedule-run-by.md)).
- Schedules: see ["Schedule rules"](../reference/schedule.md#schedule-rules).
- External sessions: adapters expose an attention feed. Stage also rereads stored active/done sessions to observe their outcomes. Changes into `needs_input`, `done` ("Session finished") or `failed` notify; the inbox destination is retained. The first pass after startup is silent. Later newly discovered sessions notify only if created after startup. Missing sessions and failed reads preserve the last observation; closing an unowned session does not affect acceptance or dependencies. A task's own session follows "Inferred completion".
- Machines: a worker on the Auto policy that cannot reach its update target until the user acts notifies `update_blocked` ("Update needs you", title `<machine> can't update: <reason>`, `url` = `/machines/<id>/settings`, tag `machine-<id>`), once per target. It is not sent while Stage retries by itself ([ADR 0045](../adr/0045-worker-update-recovery.md)). On a shared server it is private to the machine's owner.
- Needs-input counts combine tasks with unowned, non-child normalized session observations. Historical notification entries and links remain available.

## Notifications (Web Push)

The server sends Web Push (VAPID, RFC 8291 aes128gcm) to active subscribed browsers eligible for the event. In shared access, each binding belongs to one browser session and its account. Multiple signed-in devices can receive the same account's events. Signing out invalidates that session's bindings. Disabling an account, completing a password reset, or changing its password invalidates all of its bindings. Idle and absolute expiry also end delivery. Opt-in removes the personal endpoints and requires signing in and enabling push again. The VAPID key pair is generated on demand and stored in the database. The VAPID subject is `STAGE_PUBLIC_URL` when it is HTTPS, otherwise `https://github.com/flexdinesh/stage`.

### `GET /api/push/config`
200 `{ "publicKey": string }` (VAPID public key, base64url, uncompressed P-256 point; the browser's `applicationServerKey`).

### `POST /api/push/subscriptions`
Body contains the browser's `PushSubscription.toJSON()` subset `{ "endpoint": string, "keys": { "p256dh": string, "auth": string } }`. Upserts by endpoint for the current browser session. Rebinding across sessions requires matching subscription keys and rotates the delivery binding. 204 on success, 400 for missing fields, an endpoint without HTTPS or one whose host is not public ([Push endpoints](#push-endpoints)), and 404 if the endpoint cannot be rebound.

### `DELETE /api/push/subscriptions`
Body `{ "endpoint": string }`. Removes only the current session's subscription in shared access. 204 when removed or absent. 400 missing endpoint.

### `POST /api/push/subscriptions/check`

Body `{ "endpoint": string }`. Returns 200 `{ "bound": boolean }` for the current browser session (personal subscription in personal mode).

### `POST /api/push/test`
Body `{ "endpoint": string }`. Sends a test notification to the current browser session's subscription synchronously. 204 on success, 404 when the session has no matching endpoint, and 502 when the push service rejects it or cannot be reached; `error` then names at most its status, never its answer. A 404/410 from the push service deletes that binding.

### `POST /api/push/delivery`

Body `{ "binding": string, "eventId": number }`, where zero represents a test. Resolves a shared push reference using the active browser cookie without extending its idle window. It takes no team selector: on a shared server the binding names the team ([Team delivery](#team-delivery-903)). Returns the display payload for an unread event belonging to that account and binding, or 204 when no delivery remains. Signed-out and revoked sessions receive 401. CLI and agent credentials cannot manage or redeem browser push.

### `GET /api/badge`
200 `{ "needsInput": number, "unread"?: number }`. `needsInput` counts shared tasks and external sessions needing input. Shared human sessions also receive their own unread count: notification groups (a task, tree, schedule, machine or session) with unread events, not events. Installed web apps use `unread` in shared access and `needsInput` in personal mode. Desktop uses the notification stream's unread group count in both modes.

### Push payload
The display payload is built from the stored inbox row, using the same fields as `GET /api/notifications/stream`. Personal Web Push carries it directly. Shared Web Push carries only `binding` and `eventId`. The worker redeems the reference before displaying or opening an alert. An offline or stale reference cannot display work details.
```json
{ "title": "Say OK", "body": "Needs input · stage", "url": "/tasks/7", "tag": "task-7", "badge": 2, "timestamp": 1794650400000, "tier": "loud", "projectId": 3 }
```
`title` is the row's subject: the task, tree, schedule or session title, or the machine and what stops its update (a row without one takes the event label). `body` is the event label (Needs input, Failed, Ready to start, Task completed, Tree completed, Schedule started, Schedule skipped, Session finished, Update needs you; an agent message has its text alone as the body; an older task `done` row reads Run finished), then the project, then `on <machine>` while Stage lists more than one machine and the row's session connection runs on a machine other than the main one ("Needs input · stage · on studio"). The main machine (the server's own) is never named, so a named machine always means another one. Tree, schedule and machine rows, and tasks with no session yet, name no machine there. `timestamp` is when the event happened (Unix ms).
`tier` is how loudly devices alert: `loud` for needs input (alerts again, with sound; the service worker sets `requireInteraction`, which keeps it on screen on desktop Chromium), `normal` for failed, schedule skipped, update needs you and agent messages (alerts again, with sound), `quiet` for everything else (task and tree completed, ready, session finished, schedule started: replaces silently, `silent`, no `renotify`). The test notification is `normal`.
`projectId` is the one project the event is about, omitted for several or none. Its icon ([project icons](projects.md#project-icons), `icon.png`) is content art; Stage's icon stays the sender. The desktop app shows it beside the text. The service worker shows it on Android only, where `icon` is separate from the app's own mark; elsewhere `icon` stays the app icon (iOS and Safari ignore it). A device waits at most 3 seconds for it, then alerts without.
Needs-input payloads open their task or the inbox. Open in T3 continues the conversation.
`tag` replaces an older notification for the same task (`task-<id>`, its agent messages `task-<id>-message`), tree (`tree-<id>`), schedule (`schedule-<id>`), machine (`machine-<id>`) or external session (`session-<connectionId>:<externalSessionId>`). The service worker sets `renotify` for `loud` and `normal` tiers to alert again and closes shown notifications with the same tag on iOS. Its `badge` is `/icons/badge-96.png`, a white step mark on transparent that Android masks to a silhouette. TTL is 24 hours; a test notification has 5 minutes. Urgency is `high` for needs input and `normal` otherwise. The push service retains the latest pending message for a topic, derived from the tag and, in shared access, the binding.

Clear on view: opening a task, tree or schedule page closes its `task-<id>` (and `task-<id>-message`), `tree-<id>` or `schedule-<id>` system notification and marks group `task:<id>`, `tree:<id>` or `schedule:<id>` read; opening session detail closes its `session-<connectionId>:<externalSessionId>` notification and the related task notification when present, and marks those groups read (`POST /api/notifications/read` with `groups`). Clicking a notification opens one of these pages. Opening the notifications inbox closes all of them but marks nothing read: the inbox reads a group when its row is opened or acted on (Open in the harness, Start, Answer, an approval) (`groups`), and everything by Mark all read (`upTo` = `latestId`).

Cross-device clear: each device closes shown `task-*` and `session-*` notifications after those groups have been read on the same account. The service worker reconciles after a push, the app reconciles on load and when it becomes visible, and desktop reconciles on each SSE `unread` event. OS dismissal is best effort. WebKit can defer closing recent alerts until a later sync. The account lifecycle also clears device alerts and badges when the host detects logout or session replacement.

When a window is focused and visible on Chromium, the app shows an in-app toast. Safari and Firefox show the system notification for authorized pushes. The service worker updates the app badge and posts `{ "type": "push" }` to open windows so they refetch. Presence (below) keeps pushes away from a device in active use, so a focused Safari or Firefox window shows the toast alone.

### Push endpoints

The server sends Web Push only to public hosts, in personal and shared mode. A public host is a DNS name with a dot (not `.local`, `.localhost`, `.localdomain`, `.internal`, `.lan` or `.home.arpa`) or an IP address outside the private, loopback, link-local, multicast, unspecified and carrier-grade NAT (`100.64.0.0/10`) ranges. Subscribing checks the host. Every send checks it again, and each address the name resolves to before connecting to it. Redirects are not followed.

`HTTPS_PROXY` and `NO_PROXY` in the server's environment apply. The proxy itself may be on a private address. It resolves the endpoint's name, so for proxied pushes Stage checks only the name, and the proxy must refuse names that resolve to private addresses.

### Push delivery

Delivery is at least once and runs on the server's [background jobs](../runtime.md#background-jobs). One job per event, saved with it, applies [Presence](#presence) and queues one job per device, so a retry never reaches a device that already got the push. Jobs store ids only.

- **Maximum age**, from when the event happened: 1 hour for needs input, failed, schedule skipped, update needs you and agent messages; 30 minutes for the rest. After that Stage stops trying, and an event reported later than that is never pushed. A push that a push service accepted in time still reaches a device that was offline, for up to its 24 hour TTL. The inbox keeps the event.
- **Checked again before every send:** the account still has the event unread; no newer unread event has the same `tag` (its alert would replace this one); a needs-input, failed or ready event still describes its task or session; the subscription still exists and its session is signed in; the device is not in active use. On a shared server also the device's team, the account's membership and visibility, and for a session-private event the right to read the session live.
- **Errors.** No answer (including an [endpoint](#push-endpoints) Stage refuses to connect to), 429 and 5xx are retried after 10 seconds, doubling up to 10 minutes, never sooner than `Retry-After`. 404 and 410 delete the subscription. Any other answer, redirects included, is final. Each result is recorded on the subscription, without what the push service said beyond its status.
- **Duplicates.** A device can get the same push twice when the server crashes, stops or cannot save the result between the push service accepting it and Stage recording that. The copy has the same topic and `tag`, so it replaces the first instead of stacking; a `loud` or `normal` one alerts again.

### `POST /api/presence`
Body `{ "clientId": string, "active": boolean, "endpoint"?: string }`. A human client (browser tab, installed app, desktop app window) reports whether it is in active use: visible and focused. `clientId` (at most 64 characters) is random per page load; `endpoint` is the client's push subscription endpoint, when it has one. Clients send `active: true` every 20 seconds while visible and focused, and at once on focus or visibility changes, and `active: false` when they blur, hide or unload. An active report lasts 45 seconds. Passive: it never extends a browser session. 204, or 400 for a missing `clientId` or `active`. Presence lives in server memory only; a restart forgets it until the next heartbeat.

### Presence
Per account (the owner in personal mode), Web Push follows presence right after the server records the event:
- No client of the account active: every eligible subscription at once.
- A client active, `quiet` tier: no push to any of the account's devices. The inbox, stream, toast and the active device's badge still update.
- A client active, `loud` or `normal` tier: the push waits 60 seconds. Then, if the event is still worth pushing to that account ([Push delivery](#push-delivery)), it goes to each subscription whose endpoint is not active at that moment. The wait survives a restart.

A restart forgets presence, so a push left from before it waits until 45 seconds after the start, when clients in active use have reported again. Events recorded after the start do not wait.

Desktop native notifications are not affected: they follow their own window focus rule ([desktop.md](../desktop.md#notifications)). Test notifications always send.

## Preferences

The shared default connection can prefill a visible selection in the new-task form, which submits the selected exact pair. In shared access, the notification filter belongs to the authenticated account. New-task defaults live with each connection: its Stage defaults are `newTaskConfig` on [`GET /api/connections`](connections.md#harness-connections-api-v6) (`PUT /api/connections/:connectionId/new-task-config`). Model and options prefill from the selected connection, else the harness default; the form says when they are the connection's Stage defaults and offers to restore them after an edit. Permission and mode start at the harness default. The same resolution applies server-side on every create (see [new-task-config](connections.md#harness-connections-api-v6)).

### `GET /api/preferences`
200 `{ "defaultConnectionId": number | null, "notifyEvents": NotificationEvent[], "sharedNotifications"?: true }`. `defaultConnectionId` is null when unset or when its connection is no longer active (its machine removed). Pairing another instance of its harness moves it to the replacement. `notifyEvents` lists the person's enabled events in display order (`needs_input`, `failed`, `ready`, `completed`, `agent_message`, `tree_completed`, `schedule_started`, `schedule_skipped`, `done`, `update_blocked`). An account that never saved a filter gets every event except `schedule_started`. Human sessions in shared access receive `sharedNotifications: true`. Shared agent credentials can read the connection default and receive an empty `notifyEvents`.

### `PUT /api/preferences/default-connection`
Body: `{ "connectionId": number | null }` (null clears it).
200 `Preferences`. 400 unknown or replaced connection.

### `PUT /api/preferences/notifications`
Body `{ "events": NotificationEvent[] }` with `needs_input|failed|ready|completed|tree_completed|schedule_started|schedule_skipped|done|update_blocked`. Duplicates are dropped. An empty array mutes every event. Applies to new events on every device for the signed-in account. Shared history keeps muted events as read. In personal mode, muted events are dropped.
200 `Preferences`. 400 unknown event or missing `events`.
