# Agent Guide

The entry point for coding agents working in Lumilio Photos. Human setup,
commands and commit conventions are in [CONTRIBUTING.md](CONTRIBUTING.md).

## Principles

Lumilio Photos is local-first: originals stay where the user put them and are
never rewritten, the catalog and its Repositories have explicit owners,
ML/AI is optional, and configuration is boring: one strict manifest that boots
and diagnoses cleanly. [Core beliefs](docs/core-beliefs.md) has the rest.

## Branches

`next` holds the current product (the server in `server/` and the nsh client
in `client/`) and is the repository's default branch. Branch work from the
latest `next` and open pull requests against `next`. `dev` and `main` hold the
previous server and web client; nothing new lands there.

Name a branch for its change, with the Conventional Commits type of its main
commit as the prefix (see [CONTRIBUTING.md](CONTRIBUTING.md)): `feat/vec1`,
`fix/search-place-channel`, `docs/branch-names`. A branch name never names the
tool or agent that made it (no `claude/`, `codex/` or similar).

## Repository map

- `server/`: the Go server (`lumilio.dev/server`), a single process with a
  SQLite catalog, in-process background work and the web client embedded
  (`internal/webui`). `cmd/lumilio-server` is the entry point;
  `internal/app` wires everything; each domain is `internal/<unit>` with its
  `store` (SQLite), `ops` (effects) and `http` (routes) packages.
  [server/README.md](server/README.md) is the module guide.
- `client/`: the nsh app (TSX plus Rust `ext/` crates) that is built for the
  web and served by the server. [client/ARCHITECTURE.md](client/ARCHITECTURE.md)
  is the client's contract: layout, state ownership, platform ports, tests.
- `tools/`: the repository tools module (`lumilio.dev/tools`): pins,
  terminology, development state, the dev proxy and the E2E fake services.
  Tools that read server internals live in `server/tools/`.
- `e2e/`: the Playwright suite against the Compose stack (`e2e/compose.yml`);
  [e2e/README.md](e2e/README.md) has its slices and locator rules.
- `deploy/`: the Linux Compose deployment and the image's entrypoint;
  `Dockerfile` at the root builds the image.
- `site/`: the VitePress user manual (`site/docs/en`, `site/docs/zh-cn`), its
  theme (`site/docs/.vitepress/theme`) and the Chinese landing page
  (`site/docs/.vitepress/components`). The manual's text is frozen: a change
  leaves it alone. No gate here builds or checks `site/`.
- `docs/`: engineering notes (not part of the site build).

## Before a change

Read [docs/architecture.md](docs/architecture.md) for the system shape and the
rules that hold across modules, then only what the change touches:

- Server: [server/README.md](server/README.md) and the package comment of
  every package you edit.
- Client: [client/ARCHITECTURE.md](client/ARCHITECTURE.md) and the feature's
  `doc.ts`.
- UI or product behaviour: [docs/DESIGN.md](docs/DESIGN.md).
- Test or demo media: [docs/test-assets.md](docs/test-assets.md).
- Unfinished work: [docs/exec-plans/active/](docs/exec-plans/active/).

`.agents/` holds the skills and decision records the owner adds; it starts
empty.

## Commands

Use the root Task targets (`task --list`).

| Change | Narrowest gate |
| --- | --- |
| server | `task server:test` and `task server:lint`; `task server:test:contract` when an operation or DTO changes; `task server:tlc MODELS=…` when a modelled machine changes (`server/specs/README.md`) |
| client | `task client:check` (the source gate, `task client:lint`: oxlint, oxfmt `--check` and clippy, then `nsh check`) and `task client:test`; `task client:fmt` formats (see `client/ARCHITECTURE.md`) |
| desktop app (macOS) | `task desktop:sandbox`, then `task desktop:sandbox:check`; look at it by hand only in the sandbox app this opens |
| tools | `task tools:test` |
| browser behaviour | the matching `task e2e:test:<slice>` on `task e2e:up` (see `e2e/README.md`) |
| Compose, Dockerfile | `task compose:test`; `task image:build` |
| generated files | `task verify:generated` |
| everything local | `task test` |

## Rules

- **The API contract is `server/internal/httpapi/openapi.json`.** The router
  is built against it and serves it at `/api/openapi.json`; a release build
  refuses to start if an operation has no handler. Change the document and
  the handler together, bump `ContractVersion` in
  `server/internal/httpapi/api.go` (an additive change bumps the minor, a
  change that breaks a client generated before it bumps the major), and keep
  `task server:test:contract` green, then run
  `task client:contract` to regenerate the client's `schema.d.ts`,
  `contractVersion.ts` and `problemRecovery.ts`. Never hand-edit those files or
  cast around a stale type.
- **One strict manifest.** The server reads one complete, schema-versioned
  TOML manifest and nothing else: no code defaults, no environment overrides,
  no file search. `lumilio-server config init --profile <name>` writes one.
- **No secrets in the repository.** The manifest names secret files; their
  values never appear in TOML, environment variables or commits.
- **A tool makes the test data.** `task desktop:sandbox` makes an account and a
  filled library, `task e2e:seed` the account the browser specs start from; when
  one lacks something, extend it instead of setting it up by hand. Media comes
  from Lumilio-Assets. Generate a file only when it has none that fits, then
  consider adding it there ([docs/test-assets.md](docs/test-assets.md)). Never
  use anyone's personal photos, videos or library.
- **Generated files stay generated.** Each has one command (listed in
  `client/ARCHITECTURE.md` and `task generate`); `task verify:generated`
  fails on drift. Format Go with `gofmt` and the client's TypeScript and
  JavaScript with `task client:fmt` (oxfmt); the client's source gate is
  `node client/scripts/gate.mjs lint` and its linters `task client:lint`.
- **Client copy is extract-then-fill.** Every human-facing string is a key in
  `client/locales/*.yml` with `en` and `zh`. Product terms are fixed:
  Repository / 资源库, Storage Location / 存储位置, AI, Lumi Agent, Lumi
  Intelligence (never translated), and the capability labels Image Semantic
  Analysis / 图像语义分析, Person Recognition / 人物识别, OCR Text Recognition /
  OCR文字识别, BioCLIP Species Recognition / BioCLIP物种识别.
  `task terminology:check` enforces them across the client, the site, the
  READMEs and the API contract.
- **Taskfiles own commands, workflows own triggers.** `.github/workflows`
  owns triggers, path filters, runners, native packages, credentials and
  caches; Taskfiles own commands, directories, flags and sequencing. A
  workflow calls a module's task directly; a root `ci:*` task exists only to
  orchestrate several modules. Changing a CI-relevant task updates the
  workflow's path filters in the same change.
- **Documentation is current state.** New and edited comments and docs
  describe what the code does now; history lives in git. Many existing
  comments still cite the design and history the code was written from: clean
  one only when you edit that code for real work, never in bulk.

## Execution plans

Work that spans several pull requests gets a plan in
[docs/exec-plans/active/](docs/exec-plans/active/README.md). A finished plan
is deleted; anything still true moves into the owning document.
