# Contributing

Thank you for contributing to Lumilio Photos. This guide is for people who
change, test or build the project. For installing and using the product, start
with the [English README](README.en.md) and the
[user manual](site/docs/en/user-manual/introduction/installation.md).

## Before you start

Read [AGENTS.md](AGENTS.md): it maps the repository, names the document that
owns each area, and lists the rules every change follows. Check
`docs/exec-plans/active/` so your work does not collide with an active plan.

The project is local-first: preserve original media, keep media storage and
application state ownership explicit, keep AI optional, and prefer simple
configuration that boots and diagnoses cleanly.

## Prerequisites

- Go 1.25 with cgo, and the development packages of libvips, libraw and
  SQLite; FFmpeg and ExifTool at run time
- [Task](https://taskfile.dev/) v3.52+
- [Vite+](https://viteplus.dev/), which provides Node.js and pnpm for the
  client and the site
- [nsh](https://nsh.dev/) v0.10.1 with its web component
  (`nsh component add web`), and Rust with the `wasm32-unknown-unknown`
  target plus clang and llvm, for the client
- Docker Engine with Compose 2.23.1+ for the image, the E2E stack and
  `task compose:test`

## Setup and development

```bash
git clone https://github.com/EdwinZhanCN/Lumilio-Photos.git
cd Lumilio-Photos
task setup
task dev
```

`task setup` installs the server, client and site dependencies, writes the
development manifest `.local/dev/config/server.toml` and points Git at the
repository hook.

`task dev` starts three processes and one origin to open:

- `http://localhost:6657`: `tools/devproxy`, the address to open. It serves
  the client from nsh's development server and forwards `/api` to the
  server, the way the server serves its embedded client in production.
- `http://127.0.0.1:8790`: nsh's web development server (`task client:dev`),
  with hot updates.
- `http://127.0.0.1:6680`: the server (`task server:dev`), on the `dev`
  profile.

SQLite runs inside the server process. Everything `task dev` owns lives under
`.local/dev/`: application state (the catalog, logs, secrets, cloud state and
backups) under `state/`, development media under `storage/`.

To run the current checkout in the production container shape, build and
start the development Compose file:

```bash
docker compose -f deploy/compose/dev.compose.yml up -d --build
```

It builds the repository `Dockerfile`'s runtime image, with the client
embedded, and runs it on the host network with Docker-managed volumes.

## Common commands

| Command | Purpose |
| --- | --- |
| `task dev` | The server, the client dev server and the proxy that joins them |
| `task dev:server` | Only the server |
| `task test` | Terminology, the tools module, the server, and the client's checks and tests |
| `task server:test` | The server's Go tests |
| `task server:test:contract` | Every contract operation has a handler and the router serves the spec |
| `task client:check` | The client gates, `task client:lint`, the generated-file freshness checks and `nsh check` |
| `task client:lint` | oxlint, oxfmt `--check` and cargo clippy over the client |
| `task client:fmt` | Format the client's TypeScript and JavaScript with oxfmt |
| `task client:test` | The client's headless tests (QuickJS) and the Rust cores' tests |
| `task client:test:web` | The client's tests in headless Chromium |
| `task client:package` | The static web build and its first-screen budget |
| `task tools:test` | Vet and test the tools module |
| `task compose:test` | Validate every Compose file and the deployment's invariants |
| `task image:build` | Build the runtime image from this checkout (`IMAGE=…`) |
| `task generate` / `task verify:generated` | Regenerate the generated files / fail on drift |
| `task ci:repository` | Terminology, tools, Compose and the two pins, as CI runs them |
| `task dev:clean` | Delete rebuildable development files |
| `task dev:reset` | Delete development state, keeping media |
| `task dev:purge` | Delete the whole development instance, media included (asks first) |

Reset and purge refuse to run while the development server is listening, need
the `.local/dev/.lumilio-dev-root` marker and refuse symlinked roots.

## Testing

Run the gates that match your change (the table in [AGENTS.md](AGENTS.md#commands)
maps a change to its narrowest gate). CI runs the same Task targets, so a
failure reproduces with the name the workflow uses.

- **Tier 1, `ci.yml`, blocks a merge** (a few minutes): `task ci:repository`,
  `task verify:generated` when a generator's inputs change,
  golangci-lint and `task server:test:ci` (on Linux, macOS and Windows) when
  the server changes,
  `task client:check` and `task client:test` when the client changes, with
  `task client:test:desktop:ci` on macOS and Windows.
- **Tier 2, `e2e.yml`, runs after a merge** to `main` or `next`, by hand, or
  for a pull request labelled `run-e2e`: `task client:test:web`,
  `task client:package` and every E2E slice on one fresh stack.
  `desktop.yml` is the same for the desktop app, with the label `run-desktop`:
  on macOS `task desktop:sandbox`, then `task desktop:sandbox:check` without
  Homebrew; on Windows `task desktop:package`, whose installer a clean runner
  then installs and uses. Both then install, use and stop the real Lumi
  (`task desktop:lumi:check`).
- **Tier 3, `release.yml`**, on a `v*` tag.

Run `task dependencies:verify` (both cross-repository pins against their
producers) before cutting a release; no workflow runs it. The user manual in
`site/` is frozen: no gate builds or checks it.

The client's test layers, file names and runners are in
[client/ARCHITECTURE.md](client/ARCHITECTURE.md).

Browser E2E runs the Playwright suite in `e2e/` against an isolated Compose
stack: the image built from this checkout, a fake Lumi node
(`tools/fakelumen`) and a fake Ollama endpoint (`tools/fakeollama`), so no
GPU or API key is needed. Install it once with `task e2e:install` and
`task e2e:playwright:install`. `task e2e:test` runs every slice in order on
a fresh stack; `task e2e:down` removes it. To run one slice, start the stack
with `task e2e:up` and run `task e2e:test:<slice>` (`smoke`, `account`,
`settings`, `library`, `agent-runtime`, …; `task --list` has them all).
`test:auth-totp` needs a fresh stack, `test:storage-recovery` and
`test:passkey` change the instance for good, and `task e2e:logs` prints the
services' logs. The seed fetches the pinned media with git-lfs.

Demo and E2E media comes from the
[Lumilio-Assets](https://github.com/EdwinZhanCN/Lumilio-Assets) repository at
the revision pinned in `assets.lock.json`; the E2E seed downloads it,
hash-verified, into the ignored `.cache/lumilio-assets/`. `task assets:check`
validates the lock offline; `task assets:reconcile` moves it to a new release.
See [docs/test-assets.md](docs/test-assets.md).

The Lumi release the Compose files run is pinned in `lumen.lock.json`.
Renovate updates its `release`; `task lumen:sync` then refreshes the revision
and the image digest and rewrites the compose files' Lumi `image:` lines.
`task lumen:check` checks them offline and `task lumen:verify` against GitHub
and GHCR. See [docs/lumen-catalog.md](docs/lumen-catalog.md).

## Releases

Versions are `YY.TRAIN.PATCH[-beta.N|-rc.N]`; Git tags add `v`, for example
`v26.1.0-beta.1`. A release tag points to a commit on `main`; a published tag
is never moved or reused.

The tag starts one workflow that builds the amd64 and arm64 image natively,
publishes its multi-arch manifest, and creates the GitHub Release with
`SHA256SUMS.txt`, `release-manifest.json` and a server bundle whose `.env`
pins the image digest. A manual dispatch builds only the mutable `edge` tag.

## Generated files

Change a generated file through its source and its command, never by hand:

- **API contract.** `server/internal/httpapi/openapi.json` is the contract.
  After changing it with its handlers, run `task client:contract` for
  `client/packages/api/src/schema.d.ts` and `problemRecovery.ts`, and
  `task site:openapi-docs` for the site's API reference.
- **Problem types.** Rows live in `server/internal/kernel/problem/rows.go`;
  `task server:problems` writes the site's `/problems` pages and the client's
  recovery table.
- **SQL.** After changing a store's `schema.sql` or `queries.sql`, run
  `task server:sqlc`.
- **Client artifacts.** Icons, the web host, the map library, the Studio
  shader, the camera logos and feature `doc.md` files each have a
  `task client:*` target; `task client:generate` runs them all.

`task verify:generated` runs every generator and fails if a checked-in file
drifted. A cast around an API response type means the contract or its
generated type is stale: fix the contract instead.

## Code conventions

- Format Go with `gofmt`; the pre-commit hook checks staged Go files.
- The client follows [client/ARCHITECTURE.md](client/ARCHITECTURE.md);
  `node client/scripts/gate.mjs lint` holds its source rules. Format its
  TypeScript and JavaScript with `task client:fmt` (oxfmt). The pre-commit
  hook runs the gate, and oxfmt `--check` and oxlint over the staged client
  files.
- The server takes one complete, schema-versioned TOML manifest. Do not add
  configuration search, environment overrides or fallbacks.
- Do not commit secrets, development databases, test caches or local media.
- Comments and documentation describe the current state; history belongs in
  commit messages.

Use Conventional Commits-style messages:

```text
feat: …
fix: …
refactor: …
chore: …
docs: …
feat(client): …
```

Before committing, run the checks that match your change and confirm that
generated files have no unintended drift.
