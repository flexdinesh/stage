# Private requests and Vault

An agent can ask Stage to run one preconfigured program with private
input. You approve the exact command in the task. The program reads one
line on standard input. Stage discards stdout and stderr. The agent gets
a reference, status and expiry. **Never put a value in chat, an ordinary
question, a command, a tool call, a file or a journal.** Names, purposes
and command arguments are public.

Enable this only if you trust the program and host accounts. The program
can store or forward the value. A process with your OS permissions can
impersonate you. See [security limits](../SECURITY.md#private-requests-and-vault).
The separate [isolation proof](adr/0046-one-time-secrets.md) is experimental.
Using private requests requires no Docker or additional service.

## Support

All options start off. Stage must have launched the current task. T3 Code,
OpenCode, Claude Code and Codex must confirm an active top-level session
through their [adapter](harnesses.md#trusted-host-proposals). Use a native
Linux or macOS consumer running without privileges.

| Destination and owner | One-time input | Save or reuse |
| --- | --- | --- |
| Main machine, personal desktop or direct same-origin loopback browser, private listeners only | Direct or deferred | Optional, direct only |
| Main machine, shared access, initiating account's authenticated browser session on the canonical origin | Direct or deferred | Optional, direct only |
| Pinned worker, shared HTTPS, initiating account's browser, matching server and worker policies | Direct or deferred | Unavailable |
| Personal LAN, personal worker, insecure worker link, root or container consumer, scheduled or agent-claimed run, external session | Unavailable | Unavailable |

## Try a local command

Use a disposable personal server and synthetic input. This example counts
bytes with a native, regular file at `/usr/bin/wc`. Stage discards the count.
If that path is a symlink or you cannot verify the program, stop. Follow
the [local setup](runtime.md#enable-a-local-consumer) for another consumer.

1. Pick a project on the main machine. In the example it is project 7.
   Check the executable against a trusted copy. Get its lowercase SHA-256
   with `sha256sum /usr/bin/wc` on Linux or `shasum -a 256 /usr/bin/wc` on
   macOS. Substitute the project ID and digest in this public line.

   ```text
   STAGE_SECRET_CONSUMER={"projectId":7,"command":{"executable":"/usr/bin/wc","args":["-c"],"dir":"/"},"sha256":"PROGRAM_DIGEST"}
   ```

2. For a foreground trial, set the line in the server environment and
   restart your disposable server with the same `STAGE_DATA_DIR`, an
   explicit loopback listener and `--local-harnesses`. For a desktop
   service, use its private [service.env](service.md#serviceenv) and restart.
   Keep personal listeners off proxies and the LAN. The target ID is the
   SHA-256 of just the JSON bytes, including spaces, without a trailing newline.
3. Start a new task in that project. Have its session check
   `stage context --json`. Proceed only with `secretRequestsAvailable: true`.
   Give the agent the public command. Here the returned `callerTaskId` is
   12 and `launchAttempt` is 1. Substitute yours. Use a fresh lowercase UUID.

   ```sh
   stage task request-secret 12 --attempt 1 --request-id "$(uuidgen | tr A-F a-f)" \
     --key sample --purpose "Count disposable input bytes" --json --dir / -- /usr/bin/wc -c
   ```

4. Open **Review** in the task's **Session** tab. Check task, attempt,
   project, team, account, machine and target. Treat the reason as a claim.
   Verify the executable, single argument `-c` and directory `/`. Type a
   made-up value only in the masked field. Choose **Allow once** or **Deny**.
5. The agent checks `stage task secret-status 12 --attempt 1 --ref REF`
   with the returned reference. Expect `succeeded` for exit zero or
   `denied` for refusal. Remove the setting and restart to disable.

For **deferred use**, omit `--dir` and the command. **Provide once** holds
input in memory until the original ten-minute deadline. Only once status
is `ready` can the agent [propose the command](api/secret-requests.md#cli-and-mcp).
Review it separately before allowing use.

## Save or override on the main machine

The operator must [provision the key and head](runtime.md#enable-saved-input)
separately. In **Settings > Vault**, select a live run you started. Check
the scope, then add, replace or delete a value. The list shows names,
versions and last use. A spent delivery permit counts even if the program
fails. Deletion cannot recall a delivered value. Revoke it at its issuer too.

Direct requests default to one-time input, leaving any saved value unchanged.
Explicitly select **Save** for a new key or **Use saved** for the displayed
version. Each use needs fresh approval. A save may persist even if delivery
fails. Check the list before trying to change it again.

## Worker setup and troubleshooting

- For a worker, [pin the same policy on both hosts](runtime.md#enable-a-worker-consumer).
  Verify the HTTPS origin, machine registration, account, team, project,
  program digest and exact command. Trust both accounts, the worker
  credential and proxy. Disable request capture, buffering to disk and
  retries. Use the shared account's team-bound agent credential to propose.
  Approve only in the owning browser. There is no fallback to the main machine.
- **Unavailable**. Check the server and worker startup warnings, listener
  restrictions, active session and exact policy. A replaced executable or
  re-enrolled worker needs fresh verification. Never use a chat prompt instead.
- **Changed or locked**. Refresh and compare versions. For key or snapshot
  problems, follow [recovery](runtime.md#rotate-or-recover-saved-input).
  Never reset an existing catalog.
- **Failed, disconnected or unknown**. Read status by reference and check
  external effects independently. A lost acknowledgement can follow a
  successful action. Never replay a decision or automatically request another use.
