# Frontend rewrite on nsh (web first)

Status: active, created 2026-12-13. **Plan only: nothing is built yet.** The
next step is Phase 0, a set of go/no-go spikes. The owner fixed the shape on
2026-12-13: an atomic rewrite into a new `frontend/`, with `web/` frozen as the
reference. There is no coexistence period.

The toolchain is pinned to nsh **v0.9.0** (released 2026-12-09). The research
basis is:

- all 139 English doc pages of 0.9.0, read in nine topic groups;
- the 0.9.0 release notes;
- container probes run with the real v0.9.0 CLI (see "Evidence already
  verified").

The open questions each spike must answer are listed with the spike.

Goal: `frontend/` is an nsh 0.9 app in mixed mode (TSX plus Rust `ext/` crates)
that publishes a static web build. Its routes and product behaviour match
today's `web/`. The 21 browser E2E specs pass against it. One PR then switches
every consumer (Docker image, Desktop staging, CI, Taskfiles, terminology gate,
skills, docs) from `web/` to `frontend/` and deletes `web/`.

The architecture must not rule out the later native targets (iOS, Android,
desktop) from the same code. Shipping those targets is not part of this plan.

## Non-goals

- **No incremental migration.** Nothing mounts React inside nsh or the reverse,
  and there are no shared runtime modules between `web/` and `frontend/` beyond
  generated contract files.
- **No product redesign.** DESIGN.md's light-table tone, the three page
  grammars and the current information architecture carry over. Visual details
  may change only where nsh cannot express today's look; each such change is
  listed in the parity log.
- **No native app delivery.** iOS, Android, Desktop-on-nsh, OTA updates and
  signed packages are later plans. Phase 0 only records findings that would
  change this plan's architecture.
- **No replacement of Desktop's MyGo host.** Desktop keeps serving the web
  build through `server/app` and `RegisterSPA`.
- **No work on the rc.1 train.** rc.1 ships from `web/`. The cutover lands on
  `dev` only after the `v26.1.0-rc.1` tag; see the rc1-sequence plan.
- **No new features** beyond what parity needs. The exceptions are the server
  prerequisites below, which are additive API changes.

## Decisions (frozen)

| # | Decision | Basis |
|---|---|---|
| D1 | Atomic cutover. `web/` is the frozen reference and `frontend/` is written fresh beside it. | Owner, 2026-12-13 |
| D2 | nsh v0.9.0, mixed mode: TSX for UI and Rust `ext/` nshm crates for heavy or native work. Releases only: nightlies cannot build mixed apps reliably. | Owner and installation docs |
| D3 | No Vite+ in `frontend/`. nsh is the bundler, checker (`nsh check`: tsgo plus `cargo check`) and test runner. oxlint and oxfmt remain only as lint and format, because nsh ships neither. | Probe; CLI docs |
| D4 | `packages/ui` is a TSX nshm built on `nsh/base`, consumed by path. It is the only importer of `nsh/base` controls (the design guide's app `ui` layer) and has its own `gallery/` sub-app. | Owner; design-guides; probe |
| D5 | `packages/api` is a TSX nshm wrapping `openapi-fetch`, `@tanstack/query-core` and session handling, consumed by path. Its npm deps resolve from its own `node_modules`. | Probe (6/6 tests, QuickJS and Chromium) |
| D6 | Server state uses `@tanstack/query-core` through a small signal adapter (`createQuery`, `createMutation`, `createInfiniteQuery`). `environmentManager.setIsServer(() => false)` is mandatory. `queryOptions` is a local identity helper. | Probe: without `setIsServer`, polling never fires |
| D7 | i18n uses `nsh/i18n` with `_version: 2` YAML under `frontend/locales/`, plus a hand-written `tn()` plural helper for en and zh. The locale is named `zh`, not `zh-CN`. No i18next and no `Intl.PluralRules`. | G5: no plurals in nsh/i18n; PluralRules is missing on QuickJS |
| D8 | Engine-neutral code. Every module must behave the same on the browser JIT (web build) and on QuickJS (`nsh test`, native). The banned list is in "Fixed contracts". | G1, G5, G9 |
| D9 | No `capabilities` in `nsh.json` for v1. Declaring them blocks unlisted hosts, and the server origin is chosen by the user. `runtimeOrigin` is declared only if the Places WebView needs `allowOrigin`. | sandbox-and-capabilities |
| D10 | Web-only browser APIs live behind `web.host` (`frontend/host/host.js`, via `createHost`, `host.call`, `hostEvent` and `player.registerComponent`). Features reach them only through `src/platform/*` ports, which also have headless fakes and later native implementations. | G7 |
| D11 | Rust lives in plain core crates (no nsh, no wasm-bindgen types) with thin adapters: an nshm `ext/` crate for in-app use, and a wasm-bindgen build for web Workers started by `host.js`. Heavy CPU work (hashing, full-resolution export) never runs on the web page thread, because Rust in an nshm runs on the page thread on web. | G7, G9 R2 |
| D12 | The browse grid is a `List` over a Rust-owned `ReadonlyListSource`, with one item per packed justified row plus header items. Packing, hit-testing, selection and the scrubber model live in Rust. No JS array of 100k assets. | G2, G9 |
| D13 | The Playwright E2E suite against the Compose stack is the parity authority. `nsh test` (headless) and `nsh test --target web` are the fast layers below it. | G8, G9 |

## Decisions pending Phase 0

Each row has a recommendation that holds unless its spike fails.

| # | Question | Recommendation | Spike |
|---|---|---|---|
| P1 | How the viewer opens over the grid | An in-tree viewer overlay mounted in the same update, so `sharedElement`/`sharedBounds` can pair. Fallback: a pushed `NavPage` with a fade (pairs never form across a NavStack push). | S3 |
| P2 | Stable media URLs | An HttpOnly media cookie for same-origin requests. Media URLs then carry no token, and content-addressed renditions get `immutable` caching. `mt` stays for share links and external players. Fallback: a stable per-session media token that rotates only on re-login. | S5, server S-1 |
| P3 | Places map | An inline-`html` WebView running Leaflet and the clustering plugin as bundled assets. A Canvas map is the fallback for native, out of scope here. | S10 |
| P4 | HLS playback | Keep today's delivery (progressive). Add HLS only if the spike shows `<Video>` plays it on Chrome, Firefox and Safari. | S11 |
| P5 | Music audio | `AudioPlayer` on web. Background audio and now-playing are deferred to native plans. | S11 |
| P6 | Sub-path hosting (`web.base`) | Root only (`"/"`), as `web/` serves today. A runtime prefix needs an `index.html` rewrite and is out of scope unless the owner asks. | S4 |
| P7 | Agent transcript | `TextView markdown options={{streaming}}` for markdown, math and code, with `extensions` and `renderCustom` for asset and chart nodes. `RichEditor` for the composer. | S12 |
| P8 | Code splitting | One bundle, with web split bundles only for Studio and Agent if cold start misses its budget. Native splitting is unproven, so splitting must not be load-bearing. | S14 |

## Fixed contracts

The work must not violate these.

1. **`web/` freeze.** Only these land in `web/` until cutover: generated
   contract updates (`schema.d.ts`, `problemRecovery.ts`, icons from their
   generators) and fixes for release blockers on the rc.1/rc.2 train. A
   behaviour fix that lands in `web/` gets a parity-log entry so `frontend/`
   gets the same fix.
2. **Additive API.** Server API changes during the rewrite are additive only, so
   the frozen `web/` keeps working. `task dto` generates
   `web/src/lib/http-commons/schema.d.ts` and
   `frontend/packages/api/src/schema.d.ts` from the same OpenAPI document.
   Neither copy is edited by hand.
3. **URLs.** `frontend/` serves the same paths as `web/src/app/router/routes.tsx`:
   about 70 routes, including deep links, share links and the paths E2E opens.
   A route table test pins them.
4. **Toolchain pin.** The nsh CLI, the `web` component and the nsh crates on
   crates.io are one version (v0.9.0). A version bump is its own PR, which runs
   every frontend gate and updates this pin. CI verifies the release tarball's
   `.sha256`.
5. **Engine-neutral code (D8).** The following are banned in `frontend/src` and
   `packages/*`, enforced by a lint and grep gate:
   - `Intl.PluralRules`, `Intl.Collator`, `Intl.DisplayNames`,
     `Intl.Segmenter`, `Intl.Locale`, and `localeCompare` with a locale;
   - `eval` and `new Function`, because release hardening removes them;
   - DOM and browser globals (`window`, `document`, `navigator`,
     `localStorage`, `Worker`, `XMLHttpRequest`, `EventSource`,
     `BroadcastChannel`).

   Allowed uses: `frontend/host/` for anything web-only, and `Storage` from
   `nsh` for persistence. Every unit test runs headless (QuickJS), so a native
   gap fails CI.
6. **Layering.**
   - Features import UI controls only from `@lumilio/ui` (`packages/ui`).
   - Features never import `nsh/base` controls, write raw colours, radii or
     font sizes, or call `host.*`.
   - `packages/ui` carries no product strings. Labels arrive as props, so the
     package needs no `locales/` (open question G5 #6).
   - Gate: an import-boundary lint, plus a grep for hex, `rgb()` and palette
     classes in features.
7. **Accessibility is the test surface.**
   - Every interactive `ui` component has a role and an accessible name.
     `IconButton` and `Dialog` require a label prop at the type level.
   - `Field` sets `accessibilityLabel` from its visible label and points
     `accessibilityDescribedBy` at its error line.
   - Headings use `role="header"` with a level. Landmarks use `web={{element}}`.
8. **Session security model unchanged.** It keeps the Bearer access token in
   memory, the HttpOnly refresh cookie, CSRF on refresh, and one refresh at a
   time across tabs. Web Locks are reached through the host on web, and the
   lock is in-process on native.
9. **Local-first.** No CDN at run time: fonts, Leaflet, syntax and emoji data
   are all bundled or same-origin. ML/AI stays optional, so every Lumen-backed
   surface has its disabled state.

## Target layout

```text
frontend/
├── nsh.json             name, id, version, "entry": "app/App.tsx", theme,
│                        tailwind, locales, timeZones, web.{base,host,history},
│                        dependencies (path: packages/*, ext/*)
├── package.json         pnpm workspace root (oxlint, oxfmt, docts, scripts only)
├── pnpm-workspace.yaml  packages/*
├── taskfile.yml         frontend:* targets
├── ARCHITECTURE.md      successor of web/ARCHITECTURE.md
├── theme.json           shadcn cssVars: Lumilio semantic roles and number tokens
├── app/
│   ├── App.tsx          mount(), providers, error boundary, shell
│   ├── tsconfig.json    extends ../.nsh/tsconfig.json
│   └── router/          route table, parse(url) ⇄ urlOf(route), per-section NavStacks
├── src/
│   ├── features/<name>/ the same 17 feature names as web/src/features, each with doc.ts
│   ├── platform/        ports: files, upload, hash, auth-ceremony (WebAuthn),
│   │                    locks, download, clipboard, storage, url
│   │                    (web / headless-fake implementations)
│   └── lib/             format (Intl subset), i18n (tn), media (AssetImage), charts,
│                        shortcuts (keymap registry), toast, forms
├── packages/
│   ├── ui/              TSX nshm "lumilio-ui": tokens, motion, Icon, every control, gallery/
│   └── api/             TSX nshm "lumilio-api": schema.d.ts (generated), client, session,
│                        problem recovery (generated), query adapter, SSE-over-fetch parser
├── ext/
│   ├── lumilio-timeline/ nshm: justified packing, ReadonlyListSource, selection, scrubber
│   └── lumilio-media/    nshm: thumbhash → data URI, colour extraction
├── crates/              plain Rust core crates (no nsh types): timeline-core, media-core,
│                        develop-core (CPU develop pipeline + export + EXIF, golden-tested)
├── host/
│   ├── host.js          web host: file and folder pickers, streaming upload with progress,
│   │                    BLAKE3 Worker, Web Locks, WebAuthn, downloads
│   └── workers/         wasm-bindgen builds of the core crates
├── locales/<area>/<feature>.yml   _version: 2, en and zh side by side
├── assets/              icons (.svg, generated), Leaflet bundle, images
└── e2e/                 Playwright config and the 21 specs (moved from web/e2e at cutover)
```

The existing `wasm/` crates (blake3, export, studio, thumbnail) become the
`crates/` cores plus `host/workers` builds. `wasm/` is deleted at cutover.

## Evidence already verified

These were verified in this container with v0.9.0 before the plan was written.

- **Workspace packages.** A workspace package resolves through pnpm symlinks.
  `openapi-fetch` and `query-core` run under QuickJS in `nsh test`.
- **Polling needs `setIsServer`.** Polling works only with
  `setIsServer(() => false)`: 1 request becomes 4 in 3.5 s, against 1 without
  it.
- **Web build.**
  - Sizes: `app.js` 38 KB (11 KB brotli), runtime wasm 4.1 MB (1.0 MB brotli),
    `nsh.js` 249 KB (68 KB brotli).
  - In Chromium it rendered in 376 ms, polling worked, and a press worked.
  - `getByRole("button")` resolves.
  - `getByText` hits a hidden aria-hidden measurement node, so E2E needs role
    locators or `.filter({ visible: true })`.
- **`packages/ui`.** The same `nsh/base` component written as a path nshm and as
  a pnpm package both pass `nsh check` and `nsh test`. A bad prop or an unknown
  class is reported with the package's `file:line`. A gallery sub-app (its own
  `nsh.json` depending on `path: ".."`) passes check and test.
- **Path nshm with npm deps.** A path nshm that imports npm deps from its own
  `node_modules` works.
- **Container setup.** nsh's rustls downloader rejects the container proxy CA.
  CI and the container must pre-seed the TypeScript checker tgz and
  `nsh-web.tar.gz`, after verifying sha512 and sha256 (see the CI section).

## Server prerequisites (additive, land on `dev` before or during Phase 1)

- **S-1 Stable media URLs (P2).** Media URLs today carry
  `?mt=<10-minute token>` (`auth.media_token_ttl`, `assetmedia`, `people`).
  The URL rotates every 10 minutes, which defeats nsh's URL-keyed image memory
  cache, its 256 MiB disk cache and the browser HTTP cache. The fix:
  - Accept an HttpOnly, `SameSite=Lax` media cookie scoped to the media paths.
    It is issued and rotated with the session refresh.
  - Serve content-addressed renditions with `Cache-Control: private,
    max-age=31536000, immutable` and an `ETag`.
  - Keep `mt` for share links and external players.
  - Contract change via `task dto`, an E2E for an expired session (media is
    refused), and an `.agents/decisions/` record.
- **S-2 Static handler for nsh output.** Applies to `server/internal/api/spa.go`,
  `deploy/reverse-proxy/*` and the Docker Caddy config:
  - Serve precompressed `.br` and `.gz` with `Content-Encoding` and
    `Vary: Accept-Encoding`, and `.wasm` as `application/wasm`.
  - Cache rules: `index.html` and `manifest.webmanifest` get `no-cache`; every
    other file gets `public, max-age=31536000, immutable`.
  - SPA fallback only for an extension-less `GET` that accepts `text/html`.
  - The CSP allows `script-src 'self' 'wasm-unsafe-eval'` and
    `img-src 'self' blob: data:`.
  - Re-examine `Cross-Origin-Embedder-Policy: credentialless`. nsh needs no
    SharedArrayBuffer, and COEP may break the Places WebView iframe (S10).
  - Unit tests in `spa_test.go`.
- **S-3 Grid data shape.** The grid packs from
  `{id, width, height, takenAt}` pages. It also needs bucket counts and offsets
  from `POST /api/v1/assets/timeline`, which the toolbar month matrix already
  uses. Optionally add `{dominantColor | thumbhash}` to the browse DTO for
  placeholders (S0 decides). Additive.
- **S-4 Optional `nsh-params`.** The server may inject
  `<script type="application/json" id="nsh-params">` (setup state, locale) into
  `index.html` so the first screen needs no extra round trip. This is not
  needed for parity, so do it only if cold start misses its budget.

## Execution phases

Feature sizes come from the 2026-12-13 inventory of `web/src/features`,
measured as files and LOC.

### Phase 0 — Go/no-go spikes (about two weeks; throwaway code on a spike branch)

Each spike writes its verdict, numbers and doc citations into this plan's
`Status:` and the pending-decision table. **Hard gates** stop the plan on
failure, and the owner decides re-scoping. **Soft gates** switch to the listed
fallback.

| Spike | What it proves | Pass criterion | Gate |
|---|---|---|---|
| S1 Grid | 100k-asset justified grid on web: `ReadonlyListSource` from `ext/lumilio-timeline`, packed rows, sticky month and day headers via `stickyHeaderIndices`, `scrollToIndex` scrubbing, bucket placeholders, drag-select via responders | Chrome on a mid laptop: fling p95 frame ≤ 16.7 ms; DOM nodes bounded (they do not grow with the asset count); no blank rows after a 2 s settle; not worse than `web/` on the same seed. Headless `--trace` work counts are recorded as budgets. | Hard |
| S2 Viewer | Horizontal paging `List` of zoomable `Scroll`s (`centerContent`), pinch and Ctrl+wheel zoom, swipe-down dismiss, neighbour `Image.prefetch`, and whether an image re-decodes sharply at 4× (G6 Q13) | Smooth paging; a zoomed image is not soft, or a full-res swap works; keyboard ←/→/Esc | Hard |
| S3 Shared element | Viewer overlay mounted in the same update as the tile dropping its key inside a `List`; `sharedElement` vs `sharedBounds`; clipping by the scroll view | Morph pairs on web; otherwise the fallback fade is accepted (P1) | Soft |
| S4 Router | ~70-route table, `parse`/`urlOf`, one `NavStack` per section kept mounted, `UrlScheme.setUrl/on("change")`, `web.history` with dialogs as history entries, deep-link reload through the S-2 fallback, back/forward | Every `web/` route opens from a cold reload; back/forward matches `web/` on the E2E flows | Hard |
| S5 Session | `packages/api` against the real server: refresh cookie and CSRF, a 401 → single refresh across two tabs (host Web Locks), SSE parsed from the fetch stream (agent, upload lifecycle), media through the S-1 cookie prototype; native cookie behaviour checked headless | No double refresh; SSE reconnects; media loads without `mt` | Hard |
| S6 Passkeys | WebAuthn through `host.call` from a press handler: does user activation survive the crossing? Conditional UI token? | Register and sign in with a virtual authenticator in Chromium | Soft (fallback: a host-rendered button through `player.registerComponent`) |
| S7 Upload | `host.js` file and folder picker (webkitdirectory), multi-GB streaming upload with progress, BLAKE3 in a Worker from the existing crate, folder drag-drop | 5 GB file and a 2k-file folder without page jank or memory growth beyond chunk size | Hard |
| S8 E2E surface | DOM output of `accessibilityLabel` on inputs, `testID` (→ `data-testid`?), `role="header"`, `Select`, `Tooltip`; port `login` and `browse` specs | Both specs pass against the spike with only the locator changes listed in "E2E parity" | Hard |
| S9 Studio | The 13-parameter develop WGSL in `ShaderEffect` on WebGL2 (64 KiB source, ≤ 4096 B uniforms), slider → uniform latency, preview resolution; `develop-core` CPU export matches the preview within a golden tolerance | 60 Hz slider drag; golden diff below threshold | Soft (fallback: Rust-rendered preview at a lower rate) |
| S10 Places | Leaflet and clustering in an inline-`html` WebView on web: tile loading, `postMessage` bridge, CSP `frame-src`, COEP | Map pans, clusters and opens an asset | Soft (fallback: list view and a static tile mini-map) |
| S11 Media | `<Video>`: progressive seeking on multi-GB files, HLS on three browsers; `AudioPlayer` queue and gapless behaviour | Parity with today's video and music specs | Soft |
| S12 Agent | `TextView` streaming at SSE rates on long replies, math (KaTeX parity), code, `extensions` for asset cards while streaming; `RichEditor` composer with zh IME | No visible stutter; `music-agent` spec flow works | Soft |
| S13 Styling facts | Container queries (docs contradict each other), `tint-current` inheritance into `Icon`, arbitrary variants, number tokens in `duration-*`, an always-dark viewer surface via dedicated tokens | Each fact recorded; the `packages/ui` API adjusted | Soft |
| S14 Toolchain and cost | `nsh-compat/releases/` lists v0.9.0 (is the compatibility promise in force?); mixed app `nsh package --target web` on `ubuntu-24.04` with cached `~/.nsh` and cargo; cold start with query-core, openapi-fetch, ui and i18n bundled; web split bundles for Studio and Agent | Cold start ≤ today's `web/` on the same machine; CI time recorded | Hard for CI viability, soft for budgets |

Phase 0 ends with a written verdict. If any hard gate fails, this plan pauses
and the owner decides.

### Phase 1 — Foundation

1. **Scaffold.**
   - `frontend/` per the target layout, with pnpm, oxlint and oxfmt, and
     docts over `src/features/*/doc.ts`.
   - Gates: the import-boundary and banned-API lint (contracts 5 and 6),
     `nsh check` with warnings treated as errors (including
     `warn nsh.json` and unknown classes).
2. **Taskfile and CI.**
   - Add `frontend:check`, `frontend:test` (headless),
     `frontend:test:web` (`--target web`) and `frontend:package`, following
     lumilio-add-task-target.
   - Add a workflow job on `ubuntu-24.04` that pins `NSH_VERSION=v0.9.0`
     (sha256 verified), runs `nsh component add web`, installs Rust with
     `wasm32-unknown-unknown`, and caches `~/.nsh`, cargo and pnpm.
   - Add path filters for `frontend/**`.
   - Wire `verify:generated` to the frontend generated files.
3. **Generators** also write to `frontend/`:
   - `task dto` writes `packages/api/src/schema.d.ts`;
   - the problem catalog writes `packages/api/src/problemRecovery.ts`;
   - the icon pipeline emits `.svg` files plus a typed `icons.ts`.
4. **`packages/api`.**
   - Client and session (contract 8), query adapter (D6) and SSE parser.
   - Problem recovery mapping.
   - Headless tests with `network` stubs, including SSE `parts`, `clock` and
     `workCounts` budgets.
5. **Platform ports** (D10): a web `host.js` implementation plus headless fakes
   for files, upload, hash, locks, auth-ceremony, download, clipboard and
   storage.
6. **i18n.**
   - A conversion script, registered as a Task target with its command
     recorded, takes `web/src/locales/{en,zh}/translation.json` to
     `frontend/locales/**/*.yml`. It maps `{{x}}` to `%{x}` and `_one`/`_other`
     to `.one`/`.other`, and zh `.one` copies `.other`.
   - `tn()`, and a `lib/format` module limited to the Intl subset QuickJS has.
   - The terminology registry stays canonical; the conversion keeps its keys.
   - The script is idempotent and reruns at cutover to catch strings that
     landed in `web/` meanwhile.
7. **`packages/ui` core set and gallery.**
   - Components: `Icon`, `Button`, `IconButton`, `Input`, `Textarea`, `Field`,
     `Checkbox`, `Switch`, `Select`, `Combobox`, `Tabs`, `ToggleGroup`, `Menu`,
     `ContextMenu`, `Popover`, `Tooltip`, `Dialog`, `ConfirmDialog`, `Sheet`,
     `Toast` (built on `ToastManager`, rendered into the topmost dialog),
     `ListItem`, `Surface`, `Badge`, `Avatar`, `Separator`, `Empty`,
     `Skeleton`, `Spinner`, `Progress`, `Slider`.
   - Scales and kits: one size scale per control, motion tokens, and a
     `theme.json` carrying today's tokens (including the `on-media` role and
     safe insets).
   - The gallery shows every component × variant × size × state in light and
     dark.
8. **App shell.**
   - Router (S4 design), `ResizablePanelGroup` sidebar shell,
     `ErrorBoundary`, toasts, a global shortcut registry (`keymap.load`
     root table plus `onAction`, with `Command` palette items from the same
     registry), and the theme and locale toggles persisted in `Storage`.
9. **Docs.** `frontend/ARCHITECTURE.md`: state ownership with signals and
   `resource`, thin routes, test layers, and the port rules.

### Phase 2 — Auth, setup, settings shell (auth 51/4631, users 3/148, part of settings)

- Login, logout, TOTP enrol and verify (`OtpInput`), recovery codes, bootstrap
  and setup guards, and passkeys (S6 path).
- Language switch and the session-expiry flows.
- Specs: `login`, `auth-session`, `auth-totp-bootstrap`, `language-switch`.

### Phase 3 — Browse core (assets 119/16199, part of studio's viewer hooks)

- Timeline grid (S1).
- Viewer (S2, S3) with info panel, EXIF and the mini-map.
- Selection and bulk actions: per-tile `ContextMenu` or one shared menu,
  decided by the S1 cost measurement.
- Keyboard grid navigation (focusable container with `captureKeys`).
- Toolbar month matrix (timeline offsets), search, filters (`DatePicker`
  range), and trash.
- Specs: `browse`, `trash`, `video-semantic-regression`, and the browse half
  of `capabilities`.

### Phase 4 — Upload, repositories, storage (upload 40/3648, repositories 57/6967)

- Upload through the S7 ports.
- Repository and storage-location admin: `DataTable` with app-kept
  multi-select, and `Tree` for folders.
- Scan, recovery, and backup flows.
- Specs: `upload`, `scan`, `storage-admin`, `storage-recovery`,
  `backup-recovery`, `release-smoke`.

### Phase 5 — Organise and share (collections 54/4386, events 20/1688, people 9/1144, share 19/1588, places)

- Albums and collections, events with the route strip (`Canvas`), people and
  the merge flow, places (S10), share links, and the public share pages.
- Specs: `events`, `people-merge`, `share-links`.

### Phase 6 — Music, Agent, notifications (music 31/4647, lumilio 49/4779, notifications 6/304)

- Music library: `DataTable`, with queue reordering on a `List` plus pan
  responders, since no component reorders rows.
- Player (`AudioPlayer`).
- Agent island and panel: `TextView` streaming, `RichEditor` composer, tool
  cards, and trust prompts.
- Notifications.
- Specs: `music`, `music-agent`, `agent-runtime`, `agent-trust`.

### Phase 7 — Studio (studio 60/10223)

- Develop panel with 13 sliders driving the `ShaderEffect` preview (S9).
- Crop, rotate and straighten, frames and text overlays.
- History.
- Export through `develop-core` in a host Worker, with EXIF written by Rust and
  golden-image tests.
- Colour picks via `ColorPicker`.
- The depth effect runs in Rust (shaders cannot bind a second texture).

### Phase 8 — Monitor, settings, cloud, manage (monitor 50/5746, settings 49/4424, cloud 7/607, manage 2/34)

- Monitor charts on `Plot`: time ticks generated by `lib/charts`, since Plot
  has no time scale.
- The Lumen map of meaning on `Canvas`, with a Rust quadtree for hit-testing
  in `ext/lumilio-media` or a new crate.
- Processing stage grid, the remaining settings (`SplitView`), and cloud.
- Spec: the rest of `capabilities`.

### Phase 9 — Parity gate and cutover (one PR, after the rc.1 tag)

1. **Parity gate.**
   - All 21 Playwright specs pass against the `frontend/` build on the Compose
     stack in CI (every slice).
   - Every parity-log entry is resolved or accepted by the owner.
   - The headless and `--target web` suites are green.
   - Performance budgets: S1, S14 and the route cold-start numbers are no worse
     than `web/`.
   - A manual smoke follows `rc-smoke-checklist` on the frontend build.
2. **Cutover.** This changes about 150 files and about 555 `web/` references
   outside `web/`, plus 69 files that use the `web:` task namespace:
   - Image and serving:
     - `server/Dockerfile`: a frontend stage with nsh, Rust and pnpm, and
       `.nsh/out/<Name>` copied to `/app/web`, or rename the `web_root`
       contents only, never the config key;
     - `e2e/support/server.e2e.toml` paths;
     - the Caddy and reverse-proxy examples.
   - Desktop: `desktop/cmd/devtool` staging (`LUMILIO_WEB_DIST_PREBUILT` and
     `vp` calls) and `.github/workflows/release.yml`.
   - Taskfiles: the root `taskfile.yml` includes, `verify:generated` and the
     generators; delete the `web:` namespace and point workflows at
     `frontend:*`.
   - Every `.github/workflows/*.yml` path filter.
   - `server/tools/terminology/terms.go`: read
     `frontend/locales/**/*.yml`.
   - Skills to rewrite: `lumilio-ui`, `lumilio-integration-spec` (which
     becomes nsh test specs), `lumilio-e2e-spec` (new locator rules),
     `lumilio-frontend-i18n`, `lumilio-feature-doc`, `lumilio-write-a-test`,
     `lumilio-select-checks`, `lumilio-z-index` (nsh overlay layering) and
     `lumilio-add-task-target`.
   - Docs: CLAUDE.md, CONTRIBUTING.md, `docs/architecture.md`, Atlas views
     that anchor web code, DESIGN.md references, `docs/vite-plus.md`
     (delete), `docs/docts.md`, `site/docs` developer pages, and the README
     files.
   - Delete `web/` and `wasm/`.
3. **Complete this plan.** Extract D1–D13 and the resolved P1–P8 into
   `.agents/decisions/`, move leftovers to the tech-debt tracker, and delete
   this file.

## Testing layers

| Layer | Runner | Owns |
|---|---|---|
| Rust unit and golden | `cargo test` in `crates/` and `ext/` | Packing, selection, hashing, develop pipeline, EXIF, thumbhash |
| Headless | `nsh test` (QuickJS, `platform: "web"` where relevant) | Components, flows with `network` stubs (including SSE), `clock`, `modules` fakes, `host.handlers`, accessibility tree, `workCounts()` budgets, JUnit and coverage |
| Web engine | `nsh test --target web` (headless Chromium) | Browser-JIT differences, trusted input, host module |
| E2E (parity authority) | Playwright against the Compose stack | The 21 specs, unchanged in intent |

Today's Vitest component and flow specs are rewritten as headless nsh tests.
They are not ported line by line. The rule from `web/` carries over: a new
test must be shown to fail first.

## E2E parity rules

- **Locators.** Use role and label locators. The 38 uses of `getByText` change
  to `getByRole` or take `.filter({ visible: true })`, because the web build
  duplicates text in a hidden measurement node.
- **Select.** `Select` is not a native `<select>`, so specs click the combobox
  and then the option instead of calling `selectOption`.
- **testID.** Use `testID` only where role and name are ambiguous, after S8
  confirms its DOM mapping.
- **Spec intent.** A spec's assertions about data and API facts do not change.
  A change to a spec's intent needs an owner-accepted parity-log entry.

## Risk register

| # | Risk | Mitigation |
|---|---|---|
| R1 | Pre-1.0 framework churn (883 PRs in 0.9). It is unconfirmed whether 0.9.0 is the first release covered by the compatibility promise. | Pin exactly (contract 4); S14 checks `nsh-compat`; upgrades only per minor release, each with the full gate |
| R2 | The Rust API is outside the compatibility promise; 0.9 removed Rust aliases | D11: keep nsh types only in thin `ext/` adapters |
| R3 | Web is the first target but has the least published performance evidence (none for web; layout is Taffy, not CSS) | Hard gates S1, S2 and S14 before any parity work |
| R4 | QuickJS on native hides costs that the web JIT absorbs | Heavy work in Rust; `workCounts` budgets run headless from Phase 1 |
| R5 | Engine divergence (Intl, plurals, collation) | Contract 5; `tn()`; sorting on the server or in Rust; headless runs of every i18n test |
| R6 | No pilot safety net in an atomic rewrite | Phase 0 pilots the riskiest screens; `web/` stays deployable until the Phase 9 PR merges |
| R7 | Ecosystem gaps (Leaflet, KaTeX-DOM, Base UI, dnd-kit, vidstack, swiper, sonner, qrcode) | Each has a planned replacement: WebView, TextView math, `packages/ui`, pan responders, `<Video>`, paging `List`, `ToastManager`, and QR generated in Rust (`media-core`) as a data URI |
| R8 | About 95k LOC rewrite scope; the reference keeps moving during rc.2 | Contract 1 (freeze and parity log); phase-by-phase spec gating; the i18n script reruns at cutover |
| R9 | Media URL rotation defeats image caches | S-1 before Phase 3 |
| R10 | Mixed app forces Cargo builds; CI time; proxy CA blocks nsh's downloader in some environments | Cache `~/.nsh` and cargo; pre-seed the components with checksums; `ubuntu-24.04` |
| R11 | Test-harness maturity gaps (label selector ambiguity, `ERR_NSH_TEST_COVERED` strictness) | Accessible-name contract 7; E2E stays the authority |
| R12 | Unsigned nsh binaries and supply chain; nshm build scripts run with app permissions | sha256 verification in CI; review `nsh.lock` diffs |

## Validation boundaries

The plan is done when all of the following hold.

- **Parity.** Every one of the 21 Playwright specs passes in CI against the
  `frontend/` build, and none was weakened (see "E2E parity rules").
- **Performance.**
  - The 100k-asset grid meets the S1 budget in CI-recorded measurements.
  - Cold start and route switches are no worse than `web/` on the same
    machine.
  - Headless `workCounts` budgets guard the grid, the viewer and agent
    streaming.
- **Engine neutrality.**
  - Banned-API and import-boundary gates are green.
  - Every unit and flow test passes headless (QuickJS) and under
    `--target web`.
- **Contracts.**
  - `task verify:generated` is clean, with `schema.d.ts` and
    `problemRecovery.ts` generated for `frontend/`.
  - The route-table test pins every `web/` path.
  - The terminology gate reads the YAML locales, and no key or placeholder
    goes missing between en and zh (`nsh check`).
- **Serving.**
  - Docker, Desktop and the reverse-proxy examples serve the nsh output with
    the S-2 headers.
  - Media loads without `mt` on same-origin sessions and is refused after
    logout.
- **Clean cutover.** `web/` and `wasm/` are gone; no `web:` task, workflow
  filter, skill or doc reference remains; `task test` runs the frontend gates.
