# Client architecture (nsh 0.10)

`client/` is the Lumilio Photos client, an [nsh](https://nsh.dev) v0.10.1 app
in mixed mode: TSX for the UI and Rust `ext/` crates for heavy or native
work. It is built for the web (`nsh package --target web`) and served by the
server, which embeds the build. `task desktop:package` also builds it as the
desktop app, with that server, ffmpeg, exiftool and every library inside the
macOS bundle or the directory Windows installs. Commands live in [`taskfile.yml`](taskfile.yml)
(`task client:check`, `:lint`, `:fmt`, `:test`, `:test:web`, `:package`,
`:dev`).

## Layout and layering

```text
app/              entry (App.tsx), shell, router, the desktop app's window, tray
                  and quitting (desktop.tsx): thin, no product logic
src/features/<f>/ product features: screens, flows, their state, and doc.ts
src/components/   DESIGN.md page grammars and the Entry column (page/), ledger/fact
                  primitives (ledger/), collection states and tiles (collection/)
src/lib/          app-wide helpers: session, i18n (tn), Problem messages
src/platform/     ports to web-only APIs: web implementation + fallback
packages/api/     nshm lumilio-api: session, typed client, query adapter, SSE, Problems
packages/ui/      nshm lumilio-ui: the only importer of nsh/base controls, tokens,
                  icons (icons/ holds their sources), a gallery/ sub-app
ext/              nshm Rust crates used in the app (lumilio-timeline; on the
                  desktops only: lumilio-auth, lumilio-desktop,
                  lumilio-files and lumilio-studio)
crates/           plain Rust core crates, no nsh or wasm-bindgen types
                  (timeline-core, content-hash, studio-core, studio-export,
                  file-upload: files found, hashed and sent off the web,
                  file-download: files saved off the web,
                  auth-session: the refresh cookie off the web, and
                  server-process: lumilio-server as a child process)
host/             the web host: src/ is its source, host.js is built from it;
                  wasm/ holds the BLAKE3 and Studio wasm-bindgen packages its
                  workers load, built from host/crates/, thin wrappers of
                  crates/content-hash and crates/studio-core
locales/          the translation catalogs (_version 2 YAML, en and zh)
scripts/          the source gate and the generators
```

Imports flow downward only: `app` → `src/features` → `src/components` →
`src/lib` / `src/platform` → `packages/*` → `nsh`. `scripts/gate.mjs lint`
enforces the rules a type checker cannot:

- **Engine-neutral code.** Everything runs on QuickJS (headless tests,
  native) and the browser JIT. No `Intl.PluralRules`, `Collator`,
  `DisplayNames`, `Segmenter`, `Locale`, `localeCompare` with a locale,
  `eval`, `new Function`, and no browser globals (`window`, `document`,
  `navigator`, `localStorage`, `Worker`, `EventSource`, ...). Browser APIs go
  through `host/host.js` and a `src/platform` port.
- **Features.** Controls come from `lumilio-ui`, never `nsh/base`. Host APIs
  come from `src/platform`, never `host.*`. Colours come from theme tokens,
  never hex, `rgb()` or palette classes.
- **Reactivity and scroll safety.** No `<View>` with `max-h-*` (a bounded
  growable region is a `<Scroll>`), and no ternary directly wrapping `<List>`,
  `<WebView>` or `<Shell>` (use coarse `computed()` signals with `<If>`, so
  route, query and pagination updates never unmount stateful subtrees).
- **DESIGN.md.** Every routed `src/features/**/*Page.tsx` / `*Section.tsx`
  composes `LedgerPage`, `TablePage`, `WorkbenchPage`, `AreaNavLayout` or
  `EntryColumn` (a wall composes `AssetsPage`, itself a `TablePage`); the
  Shell adds no gutter or scroll. No off-token radius
  (`rounded-xs|xl|2xl|3xl|[…]`) or arbitrary font size anywhere; outside
  `packages/ui` no page-flow `shadow-*`, no facts joined with `·` (use
  `SpecStrip`, `DefinitionList`, `Row` cells or a line each) and no import of
  `packages/ui/src` internals. Locale strings hold the copy budget: a
  description, hint or sentence ≤ 100 EN / 50 ZH characters, anything else
  ≤ 160 / 80 (`…disclosure` keys exempt).
- **Shared structure.** In `src/features` no hand-rolled
  `role="table|row|cell|columnheader"` (use `lumilio-ui/controls` `Table` or
  the Ledger `Group`), `role="alertdialog"` (`ConfirmDialog`) or
  `role="checkbox"` (`Checkbox`, or a `Pressable` toggle where the design
  has a toggle button), and no `marginBottom: -1` (`Group`, `HairlineList`
  and `Table` own the dividers). In `app/` and `src/`: no bare
  `<View role="link">` (`Link` / `TextLink` carry hover, pressed and focus),
  no `token("text-label")` (`LabelText` / `labelStyle` own the label step),
  and every `<Text>` names a theme colour class (`text-fg`, `text-fg-muted`,
  ..., or a part's `partClass.<part>.ink`), except one whose colour is data
  (`style={{ color }}`), so Dark never shows an unthemed default. Every file in
  `themes/` defines exactly `theme.json`'s roles.

## Lint and format

`task client:lint`, which `task client:check` runs after the source gate:

- **oxlint** ([`.oxlintrc.json`](.oxlintrc.json)): the default plugins'
  (eslint, typescript, unicorn, oxc) correctness rules, as errors, over the
  TypeScript and JavaScript. A key destructured beside `...rest` counts as
  used, and a feature's `doc.ts` may import types only its `{@link}`s use and
  ends in `export {}`.
- **oxfmt** `--check` ([`.oxfmtrc.json`](.oxfmtrc.json)): print width 200,
  double quotes, semicolons, trailing commas. `task client:fmt` formats. A
  statement whose layout must stay as written carries `// oxfmt-ignore` under
  a comment that says why.
- **cargo clippy** with `-D warnings`: `crates/*` and `ext/*` with all
  targets, `host/crates/*` for `wasm32-unknown-unknown`. Run from `client/`,
  so rustup uses the default toolchain, not blake3-wasm's pinned nightly.

oxlint and oxfmt are pinned in `package.json` and skip the generated files
below. The pre-commit hook runs oxfmt `--check` and oxlint over the staged
client files.

## Ports

`src/platform/*` is the only way features reach what differs by platform:
`locks`, `files`, `hash`, `upload`, `download`, `webauthn`, `clipboard`,
`storage`, `auth` and `desktop`. On the web a port calls the host. Each name it calls
is granted in `nsh.json` `capabilities.host`, and the host keeps browser objects
(`File`s, credentials) on its side, so the app holds ids. Elsewhere a port uses
nsh's own modules (`Clipboard`, `Storage`, `openUrl`) or an `ext/` crate.
Hashing reads files in the host's worker, never on the page thread, because Rust
in an nshm runs on the page thread on the web. An upload takes an `AbortSignal`
that ends the request in flight. `nsh test` also runs `host.js` headless, where
browser APIs are missing, so a port must not need the host to succeed there.

**Files the user gives the app** are the host's `File`s on the web and paths in
a desktop app: `ext/lumilio-files` asks for them, walks folders, hashes, and
streams them from the disk into the same multipart requests the host sends
(`crates/file-upload`), so their contents never enter the app's memory. A file
written between its hash and its send fails, and Retry hashes it again. On the
web a drop anywhere on the page counts; in a desktop app the views with
`fileDropTarget`'s props take it, which are the Shell and the Upload dialog.
What the system opens the app with (its Dock icon, Open With) goes to that
dialog; `fileTypes` in `nsh.json` names the formats. A
desktop upload follows the environment's proxy variables, not the proxy in the
system's settings.

**Downloads** go through `src/lib/download.ts`. On the web the browser saves
them: it follows a link to an original, and the host fetches what needs the
session's headers. In a desktop app the user first chooses a file, or a folder
for several, and goes on while `ext/lumilio-files` streams the answer there
(`crates/file-download`): until it is whole it is beside its place as a
`lumilio-….part` file, so a failed download leaves what was there, and in a
folder no file is replaced. A request is made once the place is chosen, and a
401 renews the sign-in once. A toast says that it is under way, with Cancel, and
then shows the file in its folder. Signing out and quitting end the downloads.

**Hashing and Studio's rendering** are Rust on every platform. On the web the
host's workers run it as wasm; a desktop app calls `ext/lumilio-files` and
`ext/lumilio-studio`, which its web build does not contain, so a port imports
them where it calls them. `crates/studio-core` is the develop, the same maths
as the preview's shader: its test runs `develop.wgsl` on the machine's GPU
(Vulkan on Linux, where Mesa's `mesa-vulkan-drivers` do without one) and
compares every channel. What surrounds the develop (decoding, the frame, logos,
text, EXIF, encoding) is drawn on a canvas by `host/src/studio-worker.js` and by
`crates/studio-export` off the web, so a change to one goes to both. They read
the original, or the Server's PNG of a format they cannot decode
(`src/features/studio/exportSource.ts`). A desktop
export asks where to save the file; the browser downloads it.

**The map** (`src/platform/map.tsx`) has two implementations of one
`MapView`: Leaflet in the page on the web, and nsh's own views everywhere else
(`src/platform/tile-map/`), because a native client embeds no browser engine.
What decides the result (tile addresses, GCJ-02, clustering, marker sizes) is
in `tile-map/shared.ts`, which both use. The native map downloads its tiles
itself, since nsh's `<Image>` cannot name the app in its `User-Agent`, and
keeps them in `${cacheDir}/map` for as long as the tile server's cache headers
say. Its attribution is always on the map. A touchpad's
scroll pans it and a pinch zooms; a mouse wheel zooms, as on the web.

## State

- **A component body runs once.** Read signals, props and `t()` where they
  are shown, in JSX or in `computed`, never into a body constant; otherwise a
  navigation, a language switch or a new value leaves the view stale. A
  ternary returned from the body (`return loading() ? <Spinner /> : <List />`)
  is chosen once too; choose inside JSX (`return <View>{loading() ? … :
  …}</View>`). `gate.mjs lint` rejects the returned form. The same holds for a
  component that shows nothing in some states: `<>{cond() ? <View/> :
  null}</>`, never `return cond() ? … : null`.
- **A signal read in a body's own code tracks the body.** A read outside JSX,
  `computed` and event handlers (an `if` deciding start-up work) makes the
  component re-run on every change, and its state starts over. Wrap such a
  read in `untracked`.
- **Local UI state** is a `signal` in the component. Derived values use
  `computed`, and effects use `effect` with a returned cleanup.
- **Server state** goes through `@tanstack/query-core` and the adapter in
  `lumilio-api` (`createQuery`, `createInfiniteQuery`, `createMutation`).
  These subscribe while their component lives.
  `environmentManager.setIsServer(() => false)` is set there once, because
  without it query-core never polls on nsh.
- **When the library changed, what shows it reads again.** The Shell keeps the
  pages of recent sections, so a page that loads once goes stale.
  `src/lib/libraryVersion.ts` is the one signal: a command that adds, removes,
  moves or groups assets calls `libraryChanged()`, and the sidebar's processing
  poll does when the Server worked (a scan, an import, another device). The
  Server tells an administrator of all its work and anyone else of their own
  files, so a member sees another's shared photographs after the next change.
  A page with assets or counts of them passes its load to `onLibraryChange`,
  which runs it at once on the page shown and when a hidden one shows again.
  That load leaves what is on screen until the answer, and for good when it
  fails. A list that loads page by page is a `createPagedList`
  (`src/lib/pagedList.ts`), whose `again` does this; a wall's `refresh` also
  keeps the scroll, the selection and the open photo, and reads only as far as
  those reach.
- **Session** (`src/lib/session.ts`): the web client calls the API on the
  origin it was served from; the desktop app decides its Server before the app
  mounts ([Desktop](#desktop)). A session belongs to one Server for the life
  of the process. The access token is in memory and the refresh
  cookie is HttpOnly in a browser and native in a desktop app. CSRF is fetched inside the cross-tab lock, because
  interleaving it with another tab's refresh reads as token reuse and the
  server then revokes every session. Every non-stream request carries a
  timeout. Only a 401 or 403 from refresh ends the session; outages and 5xx
  keep it.
- **Async work starts from events or after mount, never in a render body.**
  A promise started during render may never settle.

## Desktop

`app/desktop.tsx` wraps the app in the desktop app's window;
`src/features/connection` decides the Server before the app mounts.

- **The app owns its Server's process.** `ext/lumilio-desktop` runs the
  `lumilio-server` packaged beside the app's executable: it writes the
  manifest with `config init` at every start, picks the port (6680, or the
  next free one, shown on the sign-in screens), waits for
  `/api/v1/health/ready`, and holds the server's standard input open. When the
  app goes, even killed, that pipe closes and the server shuts down.
- **The UI still talks HTTP only.** The window uses the API a browser on the
  same computer uses. No server code or catalog is linked into the app.
- **Closing the window hides it on macOS and while the Server is shared on the
  local network**, which the tray icon then shows (docs/DESIGN.md, section 5);
  otherwise it quits. Quitting, logging out and shutting down all stop the
  server first, then end the app.
- **A Server that does not start, or ends by itself, is said over the app**,
  with what it wrote last, its logs, Retry, and another folder when its Default
  Storage Location is the reason. Retry starts it under the running app.
- **While the Server works, the computer does not go to sleep by itself.** The
  app asks it every 30 seconds over the host interface whether work waits or an
  upload runs, and until it says no twice holds `caffeinate` on macOS and a
  power request on Windows.
- **Folders on this computer are chosen here, and the app alone hands them
  over.** The Storage page asks the Server for a folder; `ext/lumilio-desktop`
  hears of it over the Server's host interface (`/internal/v1`), whose token it
  makes at every start, gives on standard input and keeps to itself.
  `src/features/folder-requests` opens the system's dialog: at once for a
  request its own window made, known by the key it gave it, and after a question
  for any other. The path never passes through the API. With another Server there
  is none of this.
- **What the user sets for that Server** (Settings, Desktop app: the Default
  Storage Location, sharing on the local network, a Lumi node's address) is a
  preference of the app, passed to `config init`. A change restarts the Server
  under the running app and is taken back when the Server does not start with
  it. First-run setup offers the folder before the Primary Repository is made.
- **Windows's firewall is asked when the Server is shared**, not at
  installation: `LocalServer.allowLan` (`crates/server-process`) has Windows ask
  for an administrator once, and its rule lets private networks reach the
  packaged `lumilio-server.exe` alone. Without the permission the Server is not
  shared. The rule stays when sharing ends and when the app is uninstalled,
  where it lets nothing in: nobody listens.
- **Lumi is the user's own program, not a part of the app.** Settings, Desktop
  app installs it with Lumi's installer into the user's home folder and then
  runs its `lumi` command (`crates/lumi`), as a terminal does: the same
  settings, the same `lumid`. That daemon is no child of the app, which neither
  starts it by itself nor stops it when it ends. The Server finds it at
  `127.0.0.1:50051` and uses any that speaks its protocol; when it reports
  another, Lumi is updated there.
- **Another Server** (an address the user types, or one found in the local
  network) is kept on the device and takes effect by restarting the app.
- **The app does the mDNS**, with the system's own: Bonjour on macOS, the DNS
  client on Windows (`crates/bonjour`). Its Server runs with `--mdns=external`.
  `ext/lumilio-desktop` tells the Server the Lumi nodes, those of the last run
  first, and announces it while it is shared. `ext/lumilio-mdns` finds the
  Servers that the connection page offers.
- **The refresh cookie never enters the app's code.** Every request under
  `/api/v1/auth/` goes through `ext/lumilio-auth` (`crates/auth-session`),
  which keeps the cookie in the macOS keychain or the Windows Credential
  Manager, one per Server; nsh's `fetch` sends the rest. A new cookie is kept
  before its answer is given: the Server takes a replaced one for a stolen one
  and ends every session of the user.
- **macOS may ask the user before it gives the cookie**, as it does after an
  ad hoc signed app is updated. The app reads the cookie before its first
  request, writes it back to learn whether it may, and says what it waits for;
  a request that times out while the keychain is at work goes on. A cookie the
  keychain refuses later is taken out of it, so the next start never shows the
  Server a replaced one. A refusal gets a screen to try again, not the
  sign-in form: the sign-in is still there.
- **The app checks its Server before it signs in** and before each refresh
  (`GET /api/server`): it must be a Lumilio Server that still serves the
  contract the client was generated from. One that is not covers the app with
  what to do. The web client is served by its own Server and checks nothing.
- **The app draws its window's title bar** (nsh.json `window`, 48 points, as
  tall as the top bar). Each bar that reaches the top of the window is a
  `TitleBar` of `lumilio-ui/layout`: it moves the window and keeps clear of the
  system's window controls. A screen without one shows `WindowStrip`. A new
  full-window surface needs either. Headless tests report no title bar area:
  look at it in the packaged app.
- **While someone is signed in** (`app/shell/desktop.ts`), macOS has the app's
  menu: Settings, Upload, the sections, and the commands bound to ⌘ keys
  (`registerShortcuts`). Uploads show as one bar on the Dock or the taskbar,
  and one that ends while the user is in another app sends a system
  notification. The system is asked for that permission at the first upload,
  and macOS gives it only to a signed app.
- **Polled reads run again at once when the computer wakes** (macOS and
  Windows) or its network comes back (macOS and the web): `src/lib/repeat.ts`.
- The server's state is in the app's data directory (`server/`), originals in
  `Lumilio Photos` in the user's Pictures folder.
- **Checking the app by hand uses the sandbox.** `task desktop:sandbox`
  packages it under its own id and opens it with a test administrator and a
  processed library: the files up to 10 MB of Lumilio-Assets' `demo` profile.
  `task desktop:sandbox:reset` starts over without packaging, and
  `task desktop:sandbox:check` checks that the app's own tools read and drew a
  HEIC, an AVIF, a JPEG XL, a raw file, a video and a song of it. State,
  originals and keychain items go by the app's id, so it never touches the
  user's library. It encodes video on the CPU; only the released app's id uses
  the video hardware.

## Screens and splitting

A screen whose components the first screen does not use loads with
`import()`. On the web, nsh then puts its `nsh/base` parts (`TextView`,
`RichEditor`, shaders, ...) in side modules; statically imported, the Agent's
rich text alone more than doubles the main runtime. A side module loads the
first time a component of its part is made, not when the chunk is imported,
so a screen that should open fast also exports a hidden `Warm` view, which
the app mounts a second after the first screen. Native release bundles inline
`import()`, so nothing depends on the split.

- Lazy chunks may use `Combobox`.
- Classes of a split part (`ToastManager`) are made on first use, not at
  module load.
- `task client:package` ends with `scripts/bundle-budget.mjs`: the first
  screen (what `index.html` preloads and nsh fetches at start) stays under
  5.9 MB, `app.js` under 560 KB and the core runtime under 5.0 MB; `Shell`
  and `AssetViewer` stay their own chunks. The dock, shader, menu, overlay
  and toast side modules and those chunks stay off the first screen.
  Auth imports `EntryColumn` directly because the page index also exports
  `AreaNavLayout`, which pulls in the Settings dock.

## UI (`lumilio-ui`)

- nsh links an `nsh/base` part into a chunk when the chunk imports any name
  from it, whether or not the name is used. The controls beyond `Input` and
  `Button` share one part of 540 KB of runtime wasm. The public entries are
  `lumilio-ui` (plain views, `Input`), `lumilio-ui/controls`,
  `lumilio-ui/layout`, `lumilio-ui/overlays`, `lumilio-ui/toast`,
  `lumilio-ui/agent`, `lumilio-ui/carousel` and `lumilio-ui/motion`.
- Product strings arrive as props: the package has no `locales/`.
- Every interactive control has a role and an accessible name, required by
  its props type: `IconButton` and `Field` take `label`.
- Interactive controls wrap `nsh/base` `Button` and share one `ControlSize`
  scale (`sm` = 28 px, `md` = 32 px, `lg` = 40 px). Primary calls to action
  are ink; orange is reserved for accent, selection, focus and progress.
  Foreground and checked states are bound explicitly per semantic role.
- `Field`'s visible label is hidden from assistive technology, because the
  input carries the name. Its error line is the input's
  `accessibilityDescribedBy`.
- `Icon` draws a bundled SVG (`icons.generated.ts`, generated from
  `packages/ui/icons`: the tier-one source and the Lucide list) with
  `tint-current`, in the text colour.
- `Lumi` (`lumilio-ui/agent`) draws the Agent's mascot in one of six poses and
  `lumiPose` picks the pose from the Agent's state. Its cells are in
  `lumiSprites.ts`, which the tier-one `ai` icon is generated from too. Its
  colours are the artwork's, not theme roles.
- Tokens are `theme.json` roles (`bg-bg`, `text-fg-muted`,
  `border-border-strong`, ...). The media roles (`bg-media-black`,
  `text-on-media`, ...) look the same in both appearances, for the
  always-dark viewer. nsh sets the appearance app-wide, so no subtree pins a
  scheme.
- The two looks of [docs/DESIGN.md](../docs/DESIGN.md#two-looks) are two theme
  files: Lumi's is `theme.json`, the app's own, and Light Table's is
  `themes/light-table.json`, which `src/lib/preferences.ts` puts in its place
  with `setTheme` before the first screen and when Appearance changes it. What a
  theme cannot say, a component asks `isLumi()` (`lumilio-ui`): the entry tile,
  the empty collection's tile, the share header, the Agent panel's header, the
  sidebar's bar. `partClass` holds the colour classes of the app's parts, and
  `headingFace()` the face of a heading; a heading that is a name (`named` on
  `Heading` and `PageHeader`) keeps the body face. `lumiArt.ts` draws the tiles.
- The theme maps `rounded-sm/md/lg` to 6/10/14 px (4/6/10 in Light Table). nsh resolves `text-<step>`
  only for Tailwind's own steps, so the 11 px `label` step has one owner:
  `lumilio-ui` `LabelText` (and `labelStyle()` for a text it cannot wrap):
  11 / 16, medium, upper case, 0.06 em tracking, none in Chinese. Group and
  Table heads, SpecStrip and DefinitionList labels, page eyebrows, navigation
  groups and date headers all draw through it. Caption, body, body-strong,
  title, page and display use `text-xs`, `text-sm`, `text-sm font-medium`,
  `text-base`, `text-xl` and `text-2xl`. Tests read labels as drawn
  (`text:PERSONAL`).
- `Link` / `TextLink` are the link role with three pressed states (`wash`:
  the background fades in, darker pressed; `opacity` over media; `none` for a
  navigation row that draws its own selected state); focus is always the
  accent ring. A tile presses its cover 3% smaller
  (`group-active:scale-[0.97]`) and has no hover effect.
- Ledger `Group` rows share one grid without `subgrid` (nsh 0.10 has neither
  it nor `display: contents`): each row measures what it puts in an `auto`
  track (the state badge, the action, a column without a width) in an
  `onLayout` listener, and the group gives every row and the header the
  widest, so a badge in one row never moves another row's cells
  (`app/GroupGeometry.test.tsx`). A `Row` with `onPress` is a row link: a
  link stretched under the row, its leading slot and action still pressable.
  `Table`'s pressable `TableRow` works the same way and stays a row; a cell
  holding its own control is `interactive`.
- The few words `lumilio-ui` draws itself come from `UIStringsContext`,
  which `app/App.tsx` fills from the catalog (the dialog close button). Every
  dismissible `Dialog` shows it; a dialog that also has a footer Close has two
  "Close" buttons, so tests press `role:dialog >> label:Close >> nth=0`
  (`nsh test` rejects an ambiguous selector).
- An input's `onKeyPress` reports only typed text, Backspace and Return; keys
  an input otherwise keeps (arrows, Tab, Escape) are bound with
  `keymap.bind(…, { when: "always", overFocused: true })` while they matter,
  as the agent pickers do.
- A `computed` runs when it is made: one that reads a signal declared further
  down the body throws a ReferenceError.
- `ConfirmDialog` takes a body, `confirmDisabled` and an inline `error`; an
  `onConfirm` that returns a promise keeps it open, waiting and not
  dismissible until it settles (closed when it resolves, open for the error
  when it rejects).
- The type is Inter 400/500/600 (Latin) from the pinned `@fontsource/inter`
  (OFL). `app/fonts.ts` imports them, so nsh registers them before the first
  frame, and `theme.json`'s `font-sans` makes Inter the default family; CJK
  falls back to the platform's fonts. An app ships only files inside its own
  directory, so the fonts are the app's: the `lumilio-ui` gallery keeps the
  system font.
- Lumi's headings use `LumilioRound` (`theme.json`'s `font-heading`), Chiron
  GoRound TC (OFL) at weight 750, cut to the characters of the catalog's titles
  (`assets/fonts/heading.woff2`; `heading-font.txt` lists them).
  `node scripts/heading-font.mjs --check`, part of `task client:check`, fails
  when a heading has a character the font lacks; the script's header says how to
  cut it again.
- Inputs guard submission and picker keys with `compositionGuard`.
  `onCompositionChange` covers editing keys consumed by the native input, and
  hardware keys expose `KeyEvent.isComposing`. In headless tests use
  `app.keyboard.press("enter")` while composing, since `app.submit()`
  refocuses the field and ends composition.
- Motion durations are numbers read with `token("motion-fast")`, because
  `duration-(--x)` is not a class. Use `hoverStyle` and the state props
  rather than arbitrary variants (`[&:hover]:`), which are unknown classes.

## i18n

`locales/*.yml` hold every string: one YAML entry per key with `en` and `zh`
side by side. `nsh check` checks every `t()` key and its `%{params}`. Plurals
use `tn(key, count)` from `src/lib/i18n.ts`: `.one` for 1 and `.other`
otherwise; zh has one form, written under both. Problem messages come from
`src/lib/problem.ts`. Product terms are fixed ([AGENTS.md](../AGENTS.md#rules));
`task terminology:check` holds them.

## Tests

| Layer | Where | Runs |
|---|---|---|
| Headless (QuickJS) | `app/**/*.test.tsx`; `src/**/*.test.ts` (run by path); package `tests/` and `gallery/` sub-apps; the Rust cores' `cargo test` | `task client:test` |
| Web engine | the same app and `src` tests in Chromium | `task client:test:web` |
| Desktop window | the tests that need no stand-in for a crate, in the system's own window off the screen | `task client:test:desktop` (macOS and Windows) |
| E2E | the Playwright suite in the top-level `e2e/` against the Compose stack | `task e2e:*` |

- `nsh test` needs an app entry, and finds tests only under the entry's
  directory. A package's tests therefore live in a `tests/` sub-app that
  depends on the package by `path` and imports only its exports.
- With `--target web` the real `host.js` runs and `host.handlers` is
  rejected. Tests try the handlers and fall back on
  `ERR_NSH_TEST_UNSUPPORTED`. Network stubs use `*` origins.
- `nsh check` validates Tailwind classes. `nsh test` and `nsh package` print
  unknown classes and locale problems as `warn` and still exit 0. The Task
  targets run them through `gate.mjs strict`, which fails on any `warn` but
  one: nsh-core 0.10.1's debug-only "a signal was written in a component body
  / an effect" diagnostic, which nsh-base's own `RadioGroup` and `ToastStack`
  trip (`allowedWarnings` in `gate.mjs`). It cannot name the signal, so an
  `effect()` or component body of ours must not write a signal: derive with
  `computed` / `linkedSignal`, write in listeners, or step deliberately inside
  `untracked`.
- `app/DesignGeometry.test.tsx` holds DESIGN.md geometry headless
  (`layoutTree`, `viewStyle`, `workCounts`): the 224 px Settings rail, 240 px
  Section leads from a 1024 px window, 10 px hairline Groups without shadow,
  nothing wider than a 390 px window, a settled page doing no work.
- Return in an input is `app.submit(selector)`; `keyboard.press("enter")`
  submits headless but not in Chromium. A toast's action is pressed after its
  entering transition (`app.wait(400)`), as a person would.
- A new test is shown to fail before it counts.

### E2E locators

- Use role and name. On the web, nsh names every `Text` with an
  `aria-label` of its own, so `getByLabel` also matches a field's visible
  label. Find fields with `getByRole("textbox", { name })`.
- `getByText` can hit hidden measurement nodes: prefer roles, or filter with
  `{ visible: true }`.
- `Select` is not a native `<select>`: click the combobox, then the option.

## Generated files

| File | Source | Command |
|---|---|---|
| `packages/api/src/contractVersion.ts` | `server/internal/httpapi/openapi.json` | `task client:contract` |
| `packages/api/src/schema.d.ts` | `server/internal/httpapi/openapi.json` | `task client:contract` |
| `packages/api/src/problemRecovery.ts` | the server's Problem registry | `task client:contract` |
| `packages/ui/src/icons.generated.ts` | `packages/ui/icons/` | `task client:icons` |
| `host/host.js` | `host/src/`, `host/wasm/` | `task client:host` |
| `host/wasm/*` | `host/crates/*`, `crates/content-hash`, `crates/studio-core` | `task client:wasm` (needs wasm-pack) |
| `assets/map/lumilio-map.js` | `host/src/map.js`, `src/platform/tile-map/shared.ts`, Leaflet, Supercluster | `task client:map` |
| `src/features/studio/developWgsl.ts` | `src/features/studio/develop.wgsl` | `task client:shaders` |
| `src/features/studio/logoAssets.generated.ts` | `assets/logos/` | `task client:logos` |
| `src/features/*/doc.md` | each feature's `doc.ts` ([feature docs](../docs/feature-docs.md)) | `node scripts/docs.mjs` |
| `nsh.lock` | `nsh.json` and the manifests of its path dependencies | `nsh check` |

`task client:generate` runs them all (but `client:wasm` and `nsh.lock`); `task
verify:generated` regenerates them and fails on a diff. `nsh check` rewrites
`nsh.lock` whenever it differs from the manifests, and `task client:check`
fails when that changes the committed lock.
