# Security

## Supported versions

Only the [latest release](https://github.com/flexdinesh/stage/releases/latest) gets security fixes. Run `stage update` before you report a problem.

## Report a vulnerability

Report it privately through [GitHub private vulnerability reporting](https://github.com/flexdinesh/stage/security/advisories/new). Never open a public issue for it.

Include the version (`stage version`), your OS, the steps to reproduce it and what an attacker gains. Remove tokens and other secrets.

One person maintains stage. Replies are best effort, with no promised times.

## In scope

- Getting past sign-in, or reaching another team's or person's private data, on a server with [shared access](docs/runtime.md#one-process-many-listeners).
- A website you visit reading from or acting on your server, past the [request origin policy](docs/runtime.md#request-origin-policy).
- Exposed worker or machine credentials: machine tokens, pairing links and enrollment keys.
- The installer or updater accepting a corrupt or substituted download, or writing outside its own files.

Releases are not signed. The installer checks hashes from the same GitHub release, so trust rests on GitHub and HTTPS ([details](docs/install.md#install)). That limit is known; a way around the checks is in scope.

## Out of scope

These follow from the design:

- Access by someone who can already reach a personal server. It has no sign-in, and reaching it gives full control. [Secure it](https://stage.hoplabs.dev/docs/guides/machines#2-secure-it) before you expose it.
- Access by a process that runs as the same OS user as stage. That account protects stage's data and secrets, and agents run as it. For stronger isolation, use separate OS accounts or machines.
