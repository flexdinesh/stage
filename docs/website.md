# Website deployment

The marketing site and public user guides (`apps/website`, `@stage/website`,
[architecture.md](architecture.md)) are served at `https://stage.hoplabs.dev`
by the Cloudflare Worker `stage-website` (Workers static assets,
`apps/website/wrangler.jsonc`). This repository's `main` branch is the only
source: Cloudflare Workers Builds builds and deploys it on every push to
`main` that touches a watch path. Nothing else deploys the site.

## Source of truth

- Repository `flexdinesh/stage`, branch `main`, directory `apps/website`.
- Deploying is merging to `main`. Never run `wrangler deploy` by hand unless
  the owner asks (for example, a rollback the dashboard cannot do).
- Run `mise run website:check` before shipping docs changes. The static
  checks verify the sidebar order (`scripts/check-build.mjs`) and what the build
  wrote (`scripts/check-output.mjs`): head tags, links and heading targets,
  Markdown twins, redirects and cache rules.
- Page URLs have no trailing slash (`html_handling` in `wrangler.jsonc`), the
  form links, canonicals and the sitemap use. Keep redirects for moved pages in
  `apps/website/public/_redirects` with and without a trailing slash, and point
  both at the final URL without one.
- Vocs links to each page's Markdown at `/docs/x.md` but writes it to
  `/assets/md/docs/x.md`. The two `200` rules at the end of `_redirects` map one
  to the other.
- `apps/website/public/_headers` caches files with a content hash in their name
  for a year and sets the security headers. Never add files whose name stays the
  same when their content changes (`/assets/md/*`, pages).
- `waku` is pinned to 1.0.0-rc.5: Vocs 2.14.1 does not build with rc.6 to rc.8.
- Fonts are preloaded in `src/pages/_slots.tsx` and have a local fallback of the
  same size in `src/pages/_root.css`, so text does not move when they load.
- Local preview, served the way Cloudflare serves it:
  `mise run website:preview` (`wrangler dev`, :8787).
- Branches other than `main` never build or deploy (preview builds are off).

## Cloudflare build settings

Worker `stage-website`, Settings > Build. These values are the contract;
change them here in the same PR as any change in the dashboard.

| Setting | Value |
| --- | --- |
| Git repository | `flexdinesh/stage` (the Cloudflare Workers and Pages GitHub app needs access to it) |
| Production branch | `main` |
| Preview builds (Branch control) | off |
| Root directory | `apps/website` |
| Build command | `pnpm install --frozen-lockfile --filter '@stage/website...' && pnpm build` (the same as `mise run website:build`) |
| Deploy command | `npx wrangler deploy` (the `wrangler` pinned in `apps/website/package.json`) |
| Build variables | `NODE_VERSION=26.13.0`, `SKIP_DEPENDENCY_INSTALL=1` |
| Build watch paths, include | `apps/website/*`, `package.json`, `pnpm-lock.yaml`, `pnpm-workspace.yaml`, `mise.toml` |
| Build watch paths, exclude | none |
| API token | the existing Workers Builds token |
| Custom domain | `stage.hoplabs.dev` (unchanged) |

- **Node**: the build image does not read `mise.toml`. `NODE_VERSION` must
  match `node` in `mise.toml`; bump both together.
- **pnpm**: Corepack takes `packageManager` (`pnpm@12.15.0`) from the root
  `package.json`.
- **Install**: `SKIP_DEPENDENCY_INSTALL=1` turns off Cloudflare's automatic
  install, so the one lockfile at the root is installed frozen and filtered
  to the website, exactly as locally.
- **Watch paths**: the website's own source, plus the shared inputs that can
  change its build: the root manifest (`packageManager`), the workspace
  definition and its install policy, the lockfile, and the tool versions.
  Product-only changes elsewhere never build the site. A lockfile or
  `mise.toml` change made for the product rebuilds the same site; that is
  harmless.

## Independence from product releases

- Product releases (`.github/workflows/release.yml`, `scripts/release.sh`,
  [release.md](release.md)) never install, build or deploy the website.
- A website build never tags, uploads or publishes a release, and there is
  no GitHub Actions workflow for the site.

## Provenance

A deploy is traced to a commit three ways:

1. GitHub shows a check run named `Workers Builds: stage-website` on the
   `main` commit, with the Build ID and the Worker Version ID.
2. Live pages link "Edit this page on GitHub" to
   `github.com/flexdinesh/stage/edit/main/apps/website/src/pages/...`.
3. The hashed `/assets/*` files a live page references match those of
   `mise run website:build` at that commit.

## Rollback

In the dashboard, Worker `stage-website` > Deployments, deploy the previous
version (or `npx wrangler rollback <version-id>` from `apps/website`). The next
build from `main` replaces it, so revert the bad change on `main` as well.

## Ownership

The repository owner holds the Cloudflare account, the Worker, the domain
and the build settings. Changes to those settings, the watch-path inputs or
`apps/website/wrangler.jsonc` update this document in the same PR.
