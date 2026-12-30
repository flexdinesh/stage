# Desktop app and Stage links

Part of the [stage REST API](../api.md): base path, conventions, enums and the section index are there.

## Stage links

Task, `TreeDetail`, `Schedule` and `Note` bodies carry `stageLink` where a record is created, read or changed on its own (`POST`, `GET` and `PATCH` of one record, never a list row): the link that opens it in Stage. MCP returns it too and the CLI prints it, so an agent can put it in its reply.

- With `STAGE_PUBLIC_URL` (a shared server: its canonical URL): the page, `https://stage.example.com/tasks/12`. T3, OpenCode and other harnesses make it clickable.
- Without one: a deep link that names the server, `stage://tasks/12?server=<installationId>`. Harnesses show it as text; pasted in Stage search (`Ctrl K`) or opened from a terminal it opens the task. The scheme is the caller's desktop app's when Stage has seen one, else the server's identity.
- On a Teams server both name the team: `/t/5/tasks/12`.

`installationId` is `GET /api/auth/status` `installationId`: public, durable, not a secret.

## Open in the desktop app

How a browser learns whether the desktop app really opened a link. Browsers can't tell, so the app answers with a one-time code. State is in memory, per account: a restart forgets it and a running app is seen again with its next request. A person's sign-in only: agent and machine credentials get 403.

A desktop app sends `Stage-Desktop: <scheme>` (`stage`, `stage-dev`) on every request it bridges. An invalid value is ignored.

### `GET /api/desktop`

```json
{ "seen": true, "recent": true }
```

`seen`: the caller used a desktop app with this server. `recent`: within 24 hours.

### `POST /api/desktop/opens`

Body `{ "path": "/tasks/12" }`, an app path (400 otherwise). 201:

```json
{ "code": "K3…", "link": "stage://tasks/12?open=K3…&server=<installationId>&url=https%3A%2F%2Fstage.example.com" }
```

The browser opens `link`. `url` is where the caller reaches this server (public URL, else the request's `Origin`), offered when the app has not saved it. The code lasts 2 minutes and works for the same account only.

### `GET /api/desktop/opens/:code`

`{ "opened": boolean }`: the app answered. 404 unknown, expired or another account's code.

### `POST /api/desktop/opens/:code`

The app's answer, sent once it shows the page signed in. 204; 404 as above.
