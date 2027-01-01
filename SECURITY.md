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
- [Private requests](docs/vault.md) leaking input through Stage to an agent, another account, a log or notification, or releasing it without approval for the exact run and target.
- [Elevated commands](docs/adr/0048-elevated-commands.md) running without the approval of the person who may give it, running something else than what was shown, or leaking a password or hidden reply to an agent, a log or the database.
- The installer or updater accepting a corrupt or substituted download, or writing outside its own files.

Releases are not signed. The installer checks hashes from the same GitHub release, so trust rests on GitHub and HTTPS ([details](docs/install.md#install)). That limit is known; a way around the checks is in scope.

## Private requests and Vault

Off by default. Enable only on a trusted host. The owner reviews an
agent's public proposal in Stage. The selected program receives plaintext
on stdin and can keep or forward it even though Stage discards its output.
Trust the program, its dependencies, the browser, any HTTPS proxy and the
OS accounts running Stage and the consumer. A process with the worker
credential can impersonate the worker. Worker delivery is one-time only.

The main machine's optional Vault encrypts saved values. The same OS
account protects the key and current catalog pointer. A malicious process
under that account can impersonate the owner, read files or roll back both
locations. Use separate accounts or machines for untrusted work. The
[ADR 0046 isolation proof](docs/adr/0046-one-time-secrets.md) is experimental
and provides no additional protection for these deployments.

## Elevated commands

An agent can ask to run a command as root. Nothing runs until you approve that
exact command and type your password, which Stage uses once and never stores.
Anything the command runs can use root until it ends, so read it first. A
command that runs as you can show a question that looks like `sudo`'s. Turn the
feature off per machine under Settings. [Limits](docs/adr/0048-elevated-commands.md#limits)

## Out of scope

These follow from the design:

- Access by someone who can already reach a personal server. It has no sign-in, and reaching it gives full control. [Secure it](https://stage.hoplabs.dev/docs/guides/machines#2-secure-it) before you expose it.
- Access by a process that runs as the same OS user as stage. That account protects stage's data and secrets, and agents run as it. For stronger isolation, use separate OS accounts or machines.
