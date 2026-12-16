# Frontend architecture (nsh 0.9)

`frontend/` is Lumilio Photos rewritten on [nsh](https://nsh.dev) v0.9.0. It
replaces `web/` in one cutover
([plan](../docs/exec-plans/active/frontend-nsh-rewrite.md)). Until then
`web/` is the frozen reference: same URLs, same product behaviour, same
Server contract. Commands live in [`taskfile.yml`](taskfile.yml)
(`task frontend:check`, `:test`, `:test:web`, `:package`).

## Layout and layering

```text
app/              entry (App.tsx), shell, router: thin, no product logic
src/features/<f>/ product features: screens, flows, their state
src/lib/          app-wide helpers: session, i18n (tn), Problem messages
src/platform/     ports to web-only APIs (D10): web implementation + fallback
packages/api/     nshm lumilio-api: session, typed client, query adapter, SSE, Problems
packages/ui/      nshm lumilio-ui: the only importer of nsh/base controls, tokens, icons
host/src/         the web host's source; host/host.js is built from it (task frontend:host)
locales/          generated from web/src/locales (_version 2 YAML); do not edit
```

Imports flow downward only: `app` → `src/features` → `src/lib` /
`src/platform` → `packages/*` → `nsh`. `scripts/gate.mjs lint` enforces the
rules a type checker cannot:

- **Engine-neutral code (contract 5).** Everything runs on QuickJS (headless
  tests, native) and the browser JIT. No `Intl.PluralRules`, `Collator`,
  `DisplayNames`, `Segmenter`, `Locale`, `localeCompare` with a locale,
  `eval`, `new Function`, and no browser globals (`window`, `document`,
  `navigator`, `localStorage`, `Worker`, `EventSource`, ...). Browser APIs go
  through `host/host.js` and a `src/platform` port.
- **Features (contract 6).** Controls come from `lumilio-ui`, never
  `nsh/base`. Host APIs come from `src/platform`, never `host.*`. Colours come
  from theme tokens, never hex, `rgb()` or palette classes.
- **Routes (contract 3).** `app/router/paths.ts` holds exactly the frozen
  `web/` routes.

## Ports (D10)

`src/platform/*` is the only way features reach what differs by platform:
`locks`, `files`, `hash`, `upload`, `download`, `webauthn`, `clipboard` and
`storage`. On the web a port calls the host. Each name it calls is granted
in `nsh.json` `capabilities.host` (D9), and the host keeps browser objects
(`File`s, credentials) on its side, so the app holds ids. Elsewhere a port
uses nsh's own modules (`Picker`, `Clipboard`, `Storage`, `openUrl`).
Hashing and uploads read files in the host's worker, never on the page
thread (D11). An upload takes an `AbortSignal` that ends the request in
flight. `nsh test` also runs `host.js` headless, where browser APIs are
missing, so a port must not need the host to succeed there.

## State

- **A component body runs once.** Read signals, props and `t()` where they
  are shown, in JSX or in `computed`, never into a body constant. Otherwise
  a navigation, a language switch or a new value leaves the view stale.
  This happened with the sidebar's labels and active row and with
  `Select`'s trigger. A ternary returned from the body
  (`return loading() ? <Spinner /> : <List />`) is chosen once too; choose
  inside JSX (`return <View>{loading() ? … : …}</View>`). `gate.mjs lint`
  rejects the returned form (PinButton, ActivityLog, PlaceName and
  FieldGuide had it).
- **A signal read in a body's own code tracks the body.** A read outside
  JSX, `computed` and event handlers (an `if` deciding start-up work) makes
  the component re-run on every change, and its state starts over. Wrap
  such a read in `untracked`. This happened when App read the path to find
  a public share link: every navigation restarted App, and the sign-in was
  lost.
- **Local UI state** is a `signal` in the component. Derived values use
  `computed`, and effects use `effect` with a returned cleanup.
- **Server state** goes through `@tanstack/query-core` and the adapter in
  `lumilio-api` (`createQuery`, `createInfiniteQuery`, `createMutation`).
  These subscribe while their component lives. `environmentManager.setIsServer(() => false)`
  is set there once, because without it query-core never polls on nsh.
- **Session** (`src/lib/session.ts`, contract 8): the access token is
  in memory and the refresh cookie is HttpOnly. CSRF is fetched inside the
  cross-tab lock: interleaving it with another tab's refresh reads as token
  reuse, and the Server then revokes every session (S5). Every non-stream
  request carries a timeout. Only a 401 or 403 from refresh ends the
  session; outages and 5xx keep it.
- **Async work starts from events or after mount, never in a render body.**
  A promise started during render (`Image.prefetch` in S2) never settled.

- A component that shows nothing in some states chooses in JSX
  (`<>{cond() ? <View/> : null}</>`), never `return cond() ? … : null`:
  that choice is made once, in the body.

## Screens and splitting (P8)

A screen whose components the first screen does not use loads with
`import()`. On the web, nsh then puts its `nsh/base` parts (`TextView`,
`RichEditor`, shaders, ...) in side modules. Statically imported, Agent's
rich text grew the main runtime from 4.1 MB to 9.1 MB. A side module loads
the first time a component of its part is made, not when the chunk is
imported. So a screen that should open fast also exports a hidden `Warm`
view, which the app mounts a second after the first screen. Native release
bundles inline `import()`, so nothing depends on the split.

- **A lazy chunk must not import `Combobox`** (nsh 0.9.0, fixed
  post-0.9.0 in `longbridge/nsh#6168` / `#6182`): its part traps
  the split web runtime with `RuntimeError: null function` as the chunk
  loads, while headless and `--target web` tests (the unsplit dev runtime)
  pass. The packaged-site probes in `spikes/nsh/e2e-*` are what catch a
  part that breaks the split; run them after adding an nsh/base part to a
  lazy chunk.
- Classes of a split part (`ToastManager`) are made on first use, not at
  module load.

## UI (`lumilio-ui`)

- nsh links an `nsh/base` part into a chunk when the chunk imports any
  name from it, whether or not the name is used. The controls beyond
  `Input` and `Button` share one part of 540 KB of runtime wasm. Hence
  four entries: `lumilio-ui` (plain views, `Input`), `lumilio-ui/controls`,
  `lumilio-ui/overlays` and `lumilio-ui/toast`. A screen that imports only
  the index, such as the signed-out login, stays at the 4.1 MB floor.

- Product strings arrive as props: the package has no `locales/`.
- Every interactive control has a role and an accessible name, required
  by its props type (contract 7): `IconButton` and `Field` take `label`.
- `Field`'s visible label is hidden from assistive technology, because
  the input carries the name. Its error line is the input's
  `accessibilityDescribedBy`.
- `Icon` draws a bundled SVG (`icons.generated.ts`, from `web/`'s tier-one
  source and the Lucide icons `web/` uses) with `tint-current`, in the
  text colour.
- Tokens are `theme.json` roles (`bg-bg`, `text-fg-muted`,
  `border-border-strong`, ...). The media roles (`bg-media-black`,
  `text-on-media`, ...) look the same in both appearances, for the
  always-dark viewer. nsh sets the appearance app-wide, so no subtree
  pins a scheme.
- Motion durations are numbers read with `token("motion-fast")`, because
  `duration-(--x)` is not a class. Use `hoverStyle` and the state props
  rather than arbitrary variants (`[&:hover]:`), which are unknown classes.

## i18n

`node scripts/convert-locales.mjs` (`task frontend:locales`) converts
`web/src/locales` to `locales/*.yml`. `nsh check` checks every `t()` key and
its `%{params}`. Plurals use `tn(key, count)` from `src/lib/i18n.ts`: `.one`
for 1 and `.other` otherwise. zh has one form, so the converter copies it.
Problem messages come from `src/lib/problem.ts`.

## Tests

| Layer | Where | Runs |
|---|---|---|
| Headless (QuickJS) | `app/**/*.test.tsx`; `src/**/*.test.ts` (run by path); package `tests/` and `gallery/` sub-apps | `task frontend:test` |
| Web engine | the same app and `src` tests in Chromium | `task frontend:test:web` |
| E2E | the frozen Playwright specs against the Compose stack (at cutover) | `web/e2e` today |

- `nsh test` needs an app entry, and finds tests only under the entry's
  directory. A package's tests therefore live in a `tests/` sub-app that
  depends on the package by `path` and imports only its exports.
- With `--target web` the real `host.js` runs and `host.handlers` is
  rejected. Tests try the handlers and fall back on
  `ERR_NSH_TEST_UNSUPPORTED`. Network stubs use `*` origins.
- `nsh test` and `nsh package` print unknown classes and locale problems
  as `warn` and still exit 0. The Task targets run them through
  `gate.mjs strict`, which fails on any `warn`.
- A new test is shown to fail before it counts.

### E2E locators

- Use role and name. On the web, nsh names every `Text` with an
  `aria-label` of its own, so `getByLabel` also matches a field's visible
  label. Find fields with `getByRole("textbox", { name })`.
- `getByText` can hit hidden measurement nodes: prefer roles, or filter
  with `{ visible: true }`.
- `Select` is not a native `<select>`: click the combobox, then the
  option.

- Return in an input is `app.submit(selector)`; `keyboard.press("enter")`
  submits headless but not in Chromium. A toast's action is pressed after
  its entering transition (`app.wait(400)`), as a person would.

## Generated files

| File | Command |
|---|---|
| `packages/api/src/schema.d.ts`, `problemRecovery.ts` | `task dto` (runs `frontend:contract`) |
| `packages/ui/src/icons.generated.ts` | `task frontend:icons` |
| `locales/*.yml` | `task frontend:locales` |
| `host/host.js` | `task frontend:host` |

`task verify:generated` regenerates all of them and fails on a diff.
