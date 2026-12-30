# Stats

Part of the [REST API reference](../api.md): read its conventions, enums and shared shapes too. Its section index finds a section named in quotes.

How much work got done in a date range, for the Stats page. Read from the records work already leaves (docs/storage.md "Stats"); nothing is stored for it. On a Teams server it covers the work the caller can see and never says who did it.

- `GET /api/stats?from=&to=&project=ID` → 200 `Stats`. No `from`: from the first work. No `to`, or one in the future: until now. No `project`: every project.
- `GET /api/stats/pull-requests?from=&to=&project=ID&repo=&state=&limit=` → 200 `{ "pullRequests": StatsPullRequest[], "total": number }`: the pull requests the same range counts, newest first. `repo` is one from `Stats`; `state` is `draft`, `open`, `merged`, `closed` or `none` (none recorded); `limit` 1 to 200, default 50. `total` counts every match, past the limit too.

`Stats`:
```json
{
  "since": "2026-11-08T06:37:10Z",
  "pullRequestsSince": "2026-12-03T12:46:05Z",
  "work": [
    { "projectId": 2, "model": "claude-opus-5-6", "machineId": 1, "harness": "claude-code", "tasks": 12, "sessions": 14, "runSeconds": 40210 }
  ],
  "trees": [
    { "runs": [{ "projectId": 2, "model": "claude-opus-5-6", "machineId": 1, "harness": "claude-code" }] }
  ],
  "clockSeconds": 31877,
  "pullRequests": [{ "repo": "acme/app", "state": "merged", "count": 9 }]
}
```

- `since` and `pullRequestsSince`: the first work and the first recorded pull request, whatever the range (`project` and what the caller can see apply); `null` when there is none.
- `work`: one entry per project, model, machine and harness. `tasks` were completed in the range and count under their current session; `sessions` were recorded in it; `runSeconds` is time tasks spent `running` in it, never waiting for input.
- `model` is the harness's own key, unchanged: what the session reported, else what the task asked for, else `""`. On a Teams server only what the task asked for (docs/api/shared-work.md "Live sessions"). Work without a session has `model` `""` and null `machineId` and `harness`.
- `trees`: one entry per finished tree, with each run its members used once. A tree is finished when every member is completed or closed and at least one is completed; it counts on the day of the last one.
- `clockSeconds`: how long at least one task was running. Tasks running at once each add to `runSeconds`, so its sum can be more.
- `pullRequests`: recorded on tasks ([ADR 0039](../adr/0039-work-details.md)), each URL once, by repository and last recorded state (`null`: none). One counts when its task was completed, else closed, else when it was recorded.

`StatsPullRequest`: `{ url, repo, state, at, taskId, taskTitle, branch }`; `at` is the time it counts at, `state` and `branch` can be null.
