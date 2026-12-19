# Frontend architecture (nsh 0.10)

`frontend/` is Lumilio Photos rewritten on [nsh](https://nsh.dev) v0.10.0. It
replaces `web/` in one cutover
([plan](../docs/exec-plans/active/frontend-nsh-rewrite.md)). Until then
`web/` is the frozen reference: same URLs, same product behaviour, same
Server contract. Commands live in [`taskfile.yml`](taskfile.yml)
(`task frontend:check`, `:test`, `:test:web`, `:package`).

## Layout and layering

```text
app/              entry (App.tsx), shell, router: thin, no product logic
src/features/<f>/ product features: screens, flows, their state
src/components/   DESIGN.md page grammars and the Entry column (page/), ledger/fact
                  primitives (ledger/), collection states and tiles (collection/)
src/lib/          app-wide helpers: session, i18n (tn), Problem messages
src/platform/     ports to web-only APIs (D10): web implementation + fallback
packages/api/     nshm lumilio-api: session, typed client, query adapter, SSE, Problems
packages/ui/      nshm lumilio-ui: the only importer of nsh/base controls, tokens, icons
host/src/         the web host's source; host/host.js is built from it (task frontend:host)
locales/          generated from web/src/locales (_version 2 YAML); do not edit
```

Imports flow downward only: `app` → `src/features` → `src/components` → `src/lib` /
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
- **Reactivity & scroll safety.** `gate.mjs lint` also rejects `<View>` with
  `max-h-*` (use `<Scroll>` for bounded growable regions) and ternary
  expressions directly wrapping `<List>`, `<WebView>`, or `<Shell>` (use coarse
  `computed()` signals with `<If>` so route/query/pagination updates never
  unmount stateful subtrees).
- **Routes (contract 3).** `app/router/paths.ts` holds exactly the frozen
  `web/` routes.
- **DESIGN.md (ported from `web/scripts/ui-gates.ts`).** Every routed
  `src/features/**/*Page.tsx` / `*Section.tsx` composes `LedgerPage`,
  `TablePage`, `WorkbenchPage`, `AreaNavLayout` or `EntryColumn` (a wall
  composes `AssetsPage`, itself a `TablePage`); the Shell adds no gutter or
  scroll. No off-token radius (`rounded-xs|xl|2xl|3xl|[…]`) or arbitrary
  font size anywhere; outside `packages/ui` no page-flow `shadow-*`, no facts
  joined with `·` (use `SpecStrip`, `DefinitionList`, `Row` cells or a line
  each) and no import of `packages/ui/src` internals. Locale strings hold the
  copy budget: a description, hint or sentence ≤ 100 EN / 50 ZH characters,
  anything else ≤ 160 / 80 (`…disclosure` keys exempt).
- **Shared structure (design-parity systemic classes).** In `src/features`
  no hand-rolled `role="table|row|cell|columnheader"` (use `lumilio-ui/controls`
  `Table` or the Ledger `Group`), `role="alertdialog"` (`ConfirmDialog`) or
  `role="checkbox"` (`Checkbox`, or a `Pressable` toggle where web/ has a
  toggle button), and no `marginBottom: -1` (`Group`, `HairlineList` and
  `Table` own the dividers). In `app/` and `src/`: no bare
  `<View role="link">` (`Link` / `TextLink` carry hover, pressed and focus),
  no `token("text-label")` (`LabelText` / `labelStyle` own the label step),
  and every `<Text>` names a theme colour class (`text-fg`, `text-fg-muted`,
  ...), except one whose colour is data (`style={{ color }}`), so Dark never
  shows an unthemed default.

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

- Lazy chunks may use `Combobox` as of v0.10.0 (longbridge/nsh#6182).
  From `spikes/nsh/combobox`, run `nsh check && nsh package --target web && node probe.mjs`
  with Playwright available and `CHROME_PATH` set. The probe opens the lazy
  picker in Chromium and selects Kyoto after loading the JS and wasm parts.
  The product TagPicker still uses checkboxes for remote suggestions,
  pinned selections and the optional create action.
- Classes of a split part (`ToastManager`) are made on first use, not at
  module load.
- `task frontend:package` ends with `scripts/bundle-budget.mjs`: the first
  screen (what `index.html` preloads and nsh fetches at start) stays under
  5.9 MB, `app.js` under 560 KB and the core runtime under 5.0 MB; `Shell`
  and `AssetViewer` stay their own chunks. The dock, shader, menu, overlay
  and toast side modules and those chunks stay off the first screen.
  Auth imports `EntryColumn` directly because the page index also exports
  `AreaNavLayout`, which pulls in the Settings dock.

## UI (`lumilio-ui`)

- nsh links an `nsh/base` part into a chunk when the chunk imports any
  name from it, whether or not the name is used. The controls beyond
  `Input` and `Button` share one part of 540 KB of runtime wasm. The public entries are `lumilio-ui` (plain views, `Input`), `lumilio-ui/controls`,
  `lumilio-ui/layout`, `lumilio-ui/overlays`, `lumilio-ui/toast`, `lumilio-ui/agent`,
  `lumilio-ui/carousel` and `lumilio-ui/motion`.

- Product strings arrive as props: the package has no `locales/`.
- Every interactive control has a role and an accessible name, required
  by its props type (contract 7): `IconButton` and `Field` take `label`.
- Interactive controls wrap `nsh/base` `Button` and share one `ControlSize`
  scale (`sm` = 28 px, `md` = 32 px, `lg` = 40 px), ink primary CTAs with
  orange reserved for accent/selection/focus/progress, and explicit semantic
  foreground/checked bindings ([decision](../.agents/decisions/2026-12-16-frontend-nsh-ui-and-reactivity-contracts.md)).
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
- The theme maps `rounded-sm/md/lg` to 4/6/10 px. nsh resolves `text-<step>`
  only for Tailwind's own steps, so the 11 px `label` step has one owner:
  `lumilio-ui` `LabelText` (and `labelStyle()` for a text it cannot wrap):
  11 / 16, medium, upper case, 0.06 em tracking, none in Chinese (web/'s
  `:lang(zh) .text-label`). Group and Table heads, SpecStrip and
  DefinitionList labels, page eyebrows, navigation groups and date headers
  all draw through it. Caption, body, body-strong, title, page and display
  use `text-xs`, `text-sm`, `text-sm font-medium`, `text-base`, `text-xl`
  and `text-2xl`. Tests read labels as drawn (`text:PERSONAL`).
- `Link` / `TextLink` are the link role with web/'s states (`wash`: the
  background fades in, darker pressed; `opacity` over media; `none` for a
  navigation row that draws its own selected state); focus is always the
  accent ring. A tile presses its cover 3% smaller (`group-active:scale-[0.97]`)
  and has no hover effect, as web/'s.
- Ledger `Group` rows share web/'s grid without `subgrid` (nsh 0.10 has
  neither it nor `display: contents`): each row measures what it puts in an
  `auto` track (the state badge, the action, a column without a width) in an
  `onLayout` listener, and the group gives every row and the header the
  widest, so a badge in one row never moves another row's cells
  (`app/DesignGeometry.test.tsx`). A `Row` with `onPress` is web/'s row link:
  a link stretched under the row, its leading slot and action still
  pressable. `Table`'s pressable `TableRow` works the same way and stays a
  row; a cell holding its own control is `interactive`.
- The few words `lumilio-ui` draws itself come from `UIStringsContext`,
  which `app/App.tsx` fills from the catalog (the dialog close button). Every
  dismissible `Dialog` shows it, as web/'s; a dialog that also has a footer
  Close has two "Close" buttons, so tests press `role:dialog >> label:Close
  >> nth=0` (`nsh test` rejects an ambiguous selector).
- An input's `onKeyPress` reports only typed text, Backspace and Return; keys
  an input otherwise keeps (arrows, Tab, Escape) are bound with
  `keymap.bind(…, { when: "always", overFocused: true })` while they matter,
  as the agent pickers do.
- A `computed` runs when it is made: one that reads a signal declared further
  down the body throws a ReferenceError (Studio's `before`).
- `ConfirmDialog` takes a body, `confirmDisabled` and an inline `error`; an
  `onConfirm` that returns a promise keeps it open, waiting and not
  dismissible until it settles (closed when it resolves, open for the error
  when it rejects), web/'s contract.
- The type is Inter 400/500/600 (Latin), the faces `web/` loads, from the
  pinned `@fontsource/inter` (OFL). `app/fonts.ts` imports them, so nsh registers them before
  the first frame, and `theme.json`'s `font-sans` makes Inter the default
  family; CJK falls back to the platform's fonts. An app ships only files
  inside its own directory, so the fonts are the app's: the `lumilio-ui`
  gallery keeps the system font.
- Inputs guard submission and picker keys with `compositionGuard`.
  `onCompositionChange` covers editing keys consumed by the native input.
  Hardware keys additionally expose `KeyEvent.isComposing`. In headless
  tests use `app.keyboard.press("enter")` while composing since
  `app.submit()` refocuses the field and ends composition.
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
- `nsh check` validates Tailwind classes. `nsh test` and `nsh package` print unknown classes and locale problems
  as `warn` and still exit 0. The Task targets run them through
  `gate.mjs strict`, which fails on any `warn` but one: nsh-core 0.10.0's
  debug-only "a signal was written in a component body / an effect"
  diagnostic, which nsh-base's own `RadioGroup` and `ToastStack` trip
  (`allowedWarnings` in `gate.mjs`; the design-parity plan has the removal
  TODO). It cannot name the signal, so an `effect()` or component body of
  ours must not write a signal: derive with `computed` / `linkedSignal`,
  write in listeners, or step deliberately inside `untracked`.
- `app/DesignGeometry.test.tsx` holds DESIGN.md geometry headless
  (`layoutTree`, `viewStyle`, `workCounts`): the 224 px Settings rail, 240 px
  Section leads from a 1024 px window, 10 px hairline Groups without shadow,
  nothing wider than a 390 px window, a settled page doing no work.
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
