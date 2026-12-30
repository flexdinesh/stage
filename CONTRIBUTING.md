# Contributing

- **Pull requests:** not accepted from outside.
- **Bugs and ideas:** welcome as [issues](https://github.com/flexdinesh/stage/issues/new/choose).
- **Security problems:** report them privately, as [SECURITY.md](SECURITY.md) says. Never open a public issue.
- **Forks:** fine under the [MIT license](LICENSE).

## Build from source

For your own use, on macOS or Linux. Install Git and [mise](https://mise.jdx.dev), clone the repository, then run these in it:

```sh
mise trust
mise install
T3_FAKE=1 mise run dev
```

`mise install` gets the pinned Go, Node and pnpm. `mise run dev` starts a server and the web app with a simulated T3 Code. Open the `localhost` address it prints. Its database stays in `.scratch/dev/`, apart from an installed stage.

To run the tests and checks:

```sh
mise run check
```

It needs Docker only when database code changed. On Linux, the desktop app needs GTK 3 and WebKitGTK 4.1; on macOS, the Xcode Command Line Tools. [development.md](docs/development.md) has the rest, including how to install your own build beside a stable one.

## Files at the root

- [AGENTS.md](AGENTS.md): rules for coding agents that work in this repository.
- [PRODUCT.md](PRODUCT.md): who stage is for, what it does and its limits.
- [DESIGN.md](DESIGN.md): the app's design system.
- [.impeccable/](.impeccable/): design data and briefs that the Impeccable design skill reads.
