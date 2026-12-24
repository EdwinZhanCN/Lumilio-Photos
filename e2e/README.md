# Browser E2E

The Playwright suite runs against the isolated Compose stack in
`compose.yml`: the image built from this checkout (`Dockerfile`, target
`e2e`, with `support/server.e2e.toml`), `tools/fakelumen` for Lumen
inference and `tools/fakeollama` for the keyless Agent model. Commands are in
`taskfile.yml` (`task --list | grep e2e:`); `CONTRIBUTING.md` has the short
version.

## Layout

```text
playwright.config.ts   one worker in CI, retries that never turn a run green
fixtures/test.ts       `workspace`: a fresh admin and Repository per attempt
pages/                 page objects (sign-in, wall scope, upload, Agent)
specs/                 one file per journey; the tag in a title is its slice
support/               stack lifecycle, seed, API client, catalogs, media
scripts/assets-sync.ts the pinned test media (`assets.lock.json`)
```

The seed (`support/seed.ts`) leaves a bootstrap admin, open registration, the Primary
Repository and the Agent and ML settings. Every test attempt then gets its own
admin user and Repository from `support/workspace.ts`, so a retry never sees an
earlier attempt's state. Specs that need many files read them through the
container (`support/container.ts`), since storage and app state are named
volumes.

## Slices

A slice is a tag (`@smoke`, `@account`, `@settings`, `@library`,
`@agent-runtime`, …) and a `test:<slice>` task. They share one stack in the
order `task e2e:test` runs them: `@auth-totp` owns the first-admin ceremony
on a fresh stack, `@storage-recovery` re-bootstraps the instance and
`@passkey` reinstalls it from empty volumes, so those two run last.
`@release-smoke` runs against a release-bundle install instead, by hand:
`task image:build`, `task release:smoke:up PULL=false`,
`task e2e:test:release-smoke`, `task release:smoke:down`.

## Locators

- Names come from the client's catalogs: `t(key)` from `support/i18n.ts`
  reads `client/locales/*.yml`; a counted key reads `…_one` / `…_other`.
- nsh gives every Text an aria-label, so `getByLabel` also matches a field's
  visible label: find fields with `getByRole("textbox", { name })`.
- The web build keeps a hidden copy of some text for measuring: scope
  `getByText` with `.filter({ visible: true })`, or use a role locator.
- A `Select` is a combobox: click it, then the option.
- A ledger list's rows are list items and a ledger table row's name is its
  first cell. A definition list or a spec strip is a list with one item per
  label and value: find a fact with
  `getByRole("listitem").filter({ hasText: label })`.
- Tiles are buttons named `Photo: <file name>`; Repository rows and folder
  cards carry `data-testid` with their id or folder name.
