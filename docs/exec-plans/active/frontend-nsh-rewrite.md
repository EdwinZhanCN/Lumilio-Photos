# Frontend rewrite on nsh (web first)

Status: active, created 2026-12-13. **Phase 0 done; verdict: go** (see
"Phase 0 verdict"). **Phase 1 done** (see its "Progress"); **Phase 2 done, except the items that need later phases** (see
its "Phase 2 status"); **Phase 3 in progress** (the wall, header, filters,
search, viewer, selection actions and Trash are in); **Phase 4 in
progress** (upload, Storage, scan, backups, storage recovery and
`release-smoke` are in); **Phase 5 mostly done** (share links, albums, Events, people, places and
collections; see its "Progress"); **Phase 6 mostly done** (music, the Agent and notifications; all its
frozen specs pass); **Phase 7 in progress** (Studio: develop, crop, undo,
save, export); **Phase 8 done** (every Settings section, Processing with its failed
files and Diagnostics, and the sidebar status line). **UI, reactivity, dark-mode,
and narrow-shell parity hardening done on 2026-12-16**
([decision](../../../.agents/decisions/2026-12-16-frontend-nsh-ui-and-reactivity-contracts.md)):
`theme.json` ink CTA roles, `lumilio-ui` `nsh/base` alignment & `ControlSize`
scale, coarse `<If>`/`<Each>` reactive boundaries, `<Scroll>` bounds, `gate.mjs`
regression rules, and Light + Dark + 390 px Playwright audit clean. Every frozen
`web/e2e` spec has a passing port on the Radxa. **DESIGN.md Page Grammar &
Agent Island visual parity is tracked and handed off in
[`frontend-nsh-design-parity.md`](./frontend-nsh-design-parity.md)** (Phase 0
primitives + `SettingsArea`/`Appearance`/`About` landed locally on 2026-12-16).
All verification runs on Radxa X4 (Intel N100), one of the owner's workers. The
details are under "Phase 0 measurements".

- **Hard gates passed:** S1 grid, S2 viewer, S4 router, S5 session, S7
  upload and S14 CI viability.
- **S8 E2E surface:** the frozen login spec passes with no locator changes.
  The frozen browse spec has only `test.fixme` cases, so its gate moves to
  Phase 3.
- **Soft gates passed:**
  - S3 shared element, with `sharedElement`;
  - S6 passkeys, with explicit host grants (the owner revised D9 on
    2026-12-13 after the packaged host refused calls without them);
  - S10 places;
  - S11 media, for progressive video and the audio queue;
  - S12 agent, with prewarming;
  - S9 studio, for correctness (speed matches `web/` in software GL).
- **S13 styling facts:** recorded.
- **Open for the owner:**
  - S14 cold start passes on loopback; on a slow link it misses its soft
    budget because nothing in the frozen stack compresses responses.
    Owner decided on 2026-12-15 to accept this until Server backlog B-2
    adds response compression and caching. With `import()` and a warm-up,
    the rich components stay out of the first download: an agent first
    screen of 4.9 s instead of 8.9 s, and the screen opens in 71 ms once
    warmed (P8).
  - S9 Studio: **closed on 2026-12-15.** On Radxa's N100 iGPU (headless
    Chromium with `--use-angle=gl-egl` or `--use-angle=vulkan`, plus
    `--ignore-gpu-blocklist --enable-gpu`), the develop-shader slider drag
    holds p95 16.7 ms, max 16.8 ms: 60 Hz. The preview still matches the
    CPU develop within 1/255. See Phase 7, "S9 at 60 Hz on the N100".

The owner fixed the shape on
2026-12-13: an atomic rewrite into a new `frontend/`, with `web/` frozen as the
reference. There is no coexistence period.

Owner decisions on 2026-12-13, after the first draft:

- nsh 0.9.0 is the first release covered by nsh's compatibility promise. The
  owner confirmed this from the official announcement; the `nsh-compat` entry
  is not merged yet.
- The Studio depth feature (transformers.js depth estimation,
  `web/src/features/studio/modules/depth`) is dropped and not rewritten.
- The server is not touched. Every server change the rewrite would benefit from
  is recorded under "Server backlog" and is outside this plan.

The toolchain is pinned to nsh **v0.10.0** (parity Phase 0.5, 2026-12-16). The research
basis is:

- all 139 English doc pages of 0.9.0, read in nine topic groups;
- the 0.9.0 release notes;
- container probes run with the real v0.9.0 CLI (see "Evidence already
  verified").

The open questions each spike must answer are listed with the spike.

Goal: `frontend/` is an nsh 0.10 app in mixed mode (TSX plus Rust `ext/` crates)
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
- **No release work.** rc.1 is deferred until both rewrites are near
  parity ([decision](../../../.agents/decisions/2026-12-13-rc1-deferred-for-the-rewrites.md)).
  The next release has a plan of its own, written then.
- **No coupling to the Server rewrite.** `EdwinZhanCN/lumilio-server-next`
  replaces `server/` and keeps its HTTP contract (`contract/openapi.json`,
  taken from `dev` at `44d47d07`). `frontend/` targets that contract, so it
  runs against either Server. The order of the two cutovers is the owner's
  call.
- **No new features** beyond what parity needs.
- **No server changes.** Go code, the API, server configuration and the static
  handler stay as they are on `dev`. `frontend/` consumes them unchanged. The
  "Server backlog" section lists what is deferred and how the frontend copes
  meanwhile. The only `server/` paths the cutover touches are build and tooling
  wiring that names `web/` (the Dockerfile web stage and the terminology tool's
  locale path), with no change in behaviour.
- **No Studio depth feature.** Depth estimation with
  `@huggingface/transformers` and the depth-mask layers built on it are removed
  with this plan. The parity log records the removal; nothing replaces it.

## Decisions (frozen)

| # | Decision | Basis |
|---|---|---|
| D1 | Atomic cutover. `web/` is the frozen reference and `frontend/` is written fresh beside it. | Owner, 2026-12-13 |
| D2 | nsh v0.10.0, mixed mode: TSX for UI and Rust `ext/` nshm crates for heavy or native work. 0.9.0 is the first release under nsh's compatibility promise (TSX/JS surface, types, Tailwind, package formats; not Rust). Releases only: nightlies cannot build mixed apps reliably. | Owner (official announcement), compatibility and installation docs |
| D3 | No Vite+ in `frontend/`. nsh is the bundler, checker (`nsh check`: tsgo plus `cargo check`) and test runner. oxlint and oxfmt remain only as lint and format, because nsh ships neither. | Probe; CLI docs |
| D4 | `packages/ui` is a TSX nshm built on `nsh/base`, consumed by path. It is the only importer of `nsh/base` controls (the design guide's app `ui` layer) and has its own `gallery/` sub-app. | Owner; design-guides; probe |
| D5 | `packages/api` is a TSX nshm wrapping `openapi-fetch`, `@tanstack/query-core` and session handling, consumed by path. Its npm deps resolve from its own `node_modules`. | Probe (6/6 tests, QuickJS and Chromium) |
| D6 | Server state uses `@tanstack/query-core` through a small signal adapter (`createQuery`, `createMutation`, `createInfiniteQuery`). `environmentManager.setIsServer(() => false)` is mandatory. `queryOptions` is a local identity helper. | Probe: without `setIsServer`, polling never fires |
| D7 | i18n uses `nsh/i18n` with `_version: 2` YAML under `frontend/locales/`, plus a hand-written `tn()` plural helper for en and zh. The locale is named `zh`, not `zh-CN`. No i18next and no `Intl.PluralRules`. | G5: no plurals in nsh/i18n; PluralRules is missing on QuickJS |
| D8 | Engine-neutral code. Every module must behave the same on the browser JIT (web build) and on QuickJS (`nsh test`, native). The banned list is in "Fixed contracts". | G1, G5, G9 |
| D9 | List each required method by exact name in `capabilities.host` in `nsh.json`. Set `capabilities.network.hosts` to `["*"]` for user-selected server origins. Keep API requests and credentials scoped to the selected server. `runtimeOrigin` is declared only if the Places WebView needs `allowOrigin`. | Owner, 2026-12-13, S6 and [capabilities](https://nsh.dev/docs/sandbox-and-capabilities/) |
| D10 | Web-only browser APIs live behind `web.host` (`frontend/host/host.js`, via `createHost`, `host.call`, `hostEvent` and `player.registerComponent`). Features reach them only through `src/platform/*` ports, which also have headless fakes and later native implementations. | G7 |
| D11 | Rust lives in plain core crates (no nsh, no wasm-bindgen types) with thin adapters: an nshm `ext/` crate for in-app use, and a wasm-bindgen build for web Workers started by `host.js`. Heavy CPU work (hashing, full-resolution export) never runs on the web page thread, because Rust in an nshm runs on the page thread on web. | G7, G9 R2 |
| D12 | The browse grid is a `List` over a Rust-owned `ReadonlyListSource`, with one item per packed justified row plus header items. Packing, hit-testing, selection and the scrubber model live in Rust. No JS array of 100k assets. | G2, G9 |
| D13 | The Playwright E2E suite against the Compose stack is the parity authority. `nsh test` (headless) and `nsh test --target web` are the fast layers below it. | G8, G9 |

## Decisions pending Phase 0

Each row has a recommendation that holds unless its spike fails.

| # | Question | Recommendation | Spike |
|---|---|---|---|
| P1 | How the viewer opens over the grid | An in-tree viewer overlay mounted in the same update, so `sharedElement`/`sharedBounds` can pair. Fallback: a pushed `NavPage` with a fade (pairs never form across a NavStack push). | S3 |
| P2 | Media URLs while the server is unchanged | Use today's `?mt=` URLs exactly as `web/` does. Reuse one token until shortly before it expires, so URLs stay stable for most of each 10-minute window, and measure the cache misses this causes in S1/S2. Stable URLs are backlog B-1. | S1, S2, S5 |
| P3 | Places map | An inline-`html` WebView running Leaflet and the clustering plugin as bundled assets. A Canvas map is the fallback for native, out of scope here. | S10 |
| P4 | HLS playback | Keep today's delivery (progressive). Add HLS only if the spike shows `<Video>` plays it on Chrome, Firefox and Safari. | S11 |
| P5 | Music audio | `AudioPlayer` on web. Background audio and now-playing are deferred to native plans. | S11 |
| P6 | Sub-path hosting (`web.base`) | Root only (`"/"`), verified for all 69 S4 paths through `RegisterSPA` on Radxa. A runtime prefix needs an `index.html` rewrite and is out of scope unless the owner asks. | S4 |
| P7 | Agent transcript | `TextView markdown options={{streaming}}` for markdown, math and code, with `extensions` and `renderCustom` for asset and chart nodes. `RichEditor` for the composer. | S12 |
| P8 | Code splitting | Heavy screens load with `import()`: Agent (`TextView`, `RichEditor`), Studio (`ShaderEffect`, `Slider`) and any other screen whose components the first screen does not use. A hidden `Warm` view mounted a second after the first screen loads their side modules. On the web this keeps the main runtime at the about 4.1 MB floor. Native release bundles inline `import()`, so splitting is not load-bearing. | S14 (split bundles), nsh #3081/#3122/#3146 |

## Fixed contracts

The work must not violate these.

1. **`web/` freeze.** Only these land in `web/` until cutover: generated
   contract updates (`schema.d.ts`, `problemRecovery.ts`, icons from their
   generators) and fixes for data loss in an existing install. A
   behaviour fix that lands in `web/` gets a parity-log entry so `frontend/`
   gets the same fix.
2. **API as-is.** This plan makes no server API changes. If `dev`'s API changes
   through other work, it must stay compatible with the frozen `web/`, so
   the frozen `web/` keeps working. `task dto` generates
   `web/src/lib/http-commons/schema.d.ts` and
   `frontend/packages/api/src/schema.d.ts` from the same OpenAPI document.
   Neither copy is edited by hand.
3. **URLs.** `frontend/` serves the same paths as `web/src/app/router/routes.tsx`:
   about 70 routes, including deep links, share links and the paths E2E opens.
   A route table test pins them.
4. **Toolchain pin.** The nsh CLI, the `web` component and the nsh crates on
   crates.io are one version (v0.10.0). A version bump is its own PR, which runs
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

## Server backlog (outside this plan)

The owner decided on 2026-12-13 not to change the server for this rewrite. These
items are recorded so a later plan can pick them up. Each one says how
`frontend/` works without it.

- **B-1 Stable media URLs.** Media URLs carry `?mt=<token>`, and the token lives
  10 minutes (`auth.media_token_ttl`, `assetmedia`, `people`). nsh's image memory
  cache, its 256 MiB native disk cache and the browser HTTP cache all key on the
  full URL, so every rotation means re-downloads.
  - *Meanwhile:* reuse one token per window (P2); the S1/S2 measurements record
    the cost.
  - *Later:* an HttpOnly media cookie for same-origin requests, plus `immutable`
    caching and an `ETag` for content-addressed renditions. `mt` stays for share
    links.
- **B-2 Static handler tuned for nsh output.** `server/internal/api/spa.go`
  serves any file under `web_root` and falls back to `index.html`. That already
  serves the nsh build: Go knows the `.wasm` MIME type, and extension-less paths
  get the SPA fallback. What it lacks:
  - the precompressed `.br`/`.gz` copies with `Content-Encoding`;
  - `no-cache` for `index.html` and the manifest, and `immutable` for hashed
    files;
  - a CSP.
  - *Meanwhile:* larger transfers and heuristic caching. S14 measures cold start
    through the current handler. S10 checks whether the existing
    `Cross-Origin-Embedder-Policy: credentialless` breaks the Places WebView.
- **B-3 Grid data shape.** The grid packs from what the current endpoints return:
  `POST /api/v1/assets/timeline` bucket counts and offsets (already used by the
  toolbar month matrix), plus the browse pages with width and height.
  - *If S1 finds a gap* (missing dimensions, no cheap placeholder colour), the
    spike works around it client-side and records the gap here. It does not
    change the server.
- **B-4 `nsh-params` injection.** The server could put setup state and locale
  into `index.html` so the first screen needs no extra round trip. This is only
  worth doing if cold start misses its budget.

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
| S4 Router | ~70-route table, `parse`/`urlOf`, one `NavStack` per section kept mounted, `UrlScheme.setUrl/on("change")`, `web.history` with dialogs as history entries, deep-link reload through the current `RegisterSPA` fallback, back/forward | Every `web/` route opens from a cold reload; back/forward matches `web/` on the E2E flows | Hard |
| S5 Session | `packages/api` against the real server: refresh cookie and CSRF, a 401 → single refresh across two tabs (host Web Locks), SSE parsed from the fetch stream (agent, upload lifecycle), media token reuse and renewal (P2); native cookie behaviour checked headless | No double refresh; SSE reconnects; no broken media at token expiry | Hard |
| S6 Passkeys | WebAuthn through `host.call` from a press handler: does user activation survive the crossing? Conditional UI token? | Register and sign in with a virtual authenticator in Chromium | Soft (fallback: a host-rendered button through `player.registerComponent`) |
| S7 Upload | `host.js` file and folder picker (webkitdirectory), multi-GB streaming upload with progress, BLAKE3 in a Worker from the existing crate, folder drag-drop | 5 GB file and a 2k-file folder without page jank or memory growth beyond chunk size | Hard |
| S8 E2E surface | DOM output of `accessibilityLabel` on inputs, `testID` (→ `data-testid`?), `role="header"`, `Select`, `Tooltip`; port `login` and `browse` specs | Both specs pass against the spike with only the locator changes listed in "E2E parity" | Hard |
| S9 Studio | The 13-parameter develop WGSL in `ShaderEffect` on WebGL2 (64 KiB source, ≤ 4096 B uniforms), slider → uniform latency, preview resolution; `develop-core` CPU export matches the preview within a golden tolerance | 60 Hz slider drag; golden diff below threshold | Soft (fallback: Rust-rendered preview at a lower rate) |
| S10 Places | Leaflet and clustering in an inline-`html` WebView on web: tile loading, `postMessage` bridge, CSP `frame-src`, COEP | Map pans, clusters and opens an asset | Soft (fallback: list view and a static tile mini-map) |
| S11 Media | `<Video>`: progressive seeking on multi-GB files, HLS on three browsers; `AudioPlayer` queue and gapless behaviour | Parity with today's video and music specs | Soft |
| S12 Agent | `TextView` streaming at SSE rates on long replies, math (KaTeX parity), code, `extensions` for asset cards while streaming; `RichEditor` composer with zh IME | No visible stutter; `music-agent` spec flow works | Soft |
| S13 Styling facts | Container queries (docs contradict each other), `tint-current` inheritance into `Icon`, arbitrary variants, number tokens in `duration-*`, an always-dark viewer surface via dedicated tokens | Each fact recorded; the `packages/ui` API adjusted | Soft |
| S14 Toolchain and cost | Mixed app `nsh package --target web` on `ubuntu-24.04` with cached `~/.nsh` and cargo; cold start with query-core, openapi-fetch, ui and i18n bundled; web split bundles for Studio and Agent | Cold start ≤ today's `web/` on the same machine; CI time recorded | Hard for CI viability, soft for budgets |

Phase 0 ends with a written verdict. If any hard gate fails, this plan pauses
and the owner decides.

#### Phase 0 measurements, 2026-12-13

- S1 on Radxa X4, Fedora 44. From `spikes/nsh`, `cargo test --release
  --manifest-path crates/timeline-core/Cargo.toml` passed 3/3. The fixture
  exercises 100,000 tiles at 300, 639, 640, 1023, 1024 and 1440 px, with
  1,036 date headers. It checks tile centers, gaps, scrub targets and
  reverse selection across dates. A drag across a day header initially
  hit asset 95 instead of 100. Resolving the vertical offset from the
  initial row fixed the failing test. The numbered tiles isolate layout.
  Measured on the idle worker (load 0.5 to 1.1) at 1280×800 with the same
  synthetic 100,000-photo library on both sides. `spikes/nsh/browser.mjs`
  ran the nsh grid. `spikes/nsh/grid-web.mjs` ran the frozen `web/` from
  the Server image, logged in through the real Server, with only the list,
  timeline and thumbnail routes faked. Each fling is a 12,000 px wheel
  gesture at 4,000 px/s, followed by a 2 s settle.

  | Grid | Fling p95 | Worst frame | DOM nodes after each fling | Blank after settle |
  |---|---|---|---|---|
  | `web/` (frozen), 5 flings | 16.67 ms | 33 to 150 ms | 534 to 557 | 0 of 20 visible tiles |
  | nsh, 5 flings | 16.7 to 16.8 ms | 16.8 ms | 262 to 275 | none |

  **S1 pass.** The fling p95 is one frame on both sides, a difference only
  in rAF timestamp rounding. The nsh grid never dropped a frame and kept
  half the DOM. Its node count stayed flat after jumping to assets 50,000
  and 99,999 and back (258 to 262). Three repeat runs gave a first label
  at 319 to 329 ms. `web/` showed its first tile 549 ms after navigating
  to `/assets`. After five flings it had loaded only 1,450 assets over 29
  list calls, because it pages forward from the top. Caveats: nsh tiles
  are numbered views without images, while `web/` drew a tiny JPEG.
  Thumbnail decode and media-token rotation in the grid belong to
  Phase 3's budget tests. Drag selection is covered by the Rust tests and
  the headless test, not by a browser gesture.
- S2 in `spikes/viewer` on Radxa (Chromium 159, 1280×760). It is a
  horizontal `pagingEnabled` `List` of 50 zoomable `Scroll` pages
  (`centerContent`, zoom 1 to 8), each showing a 4000×3000 PNG with a block
  of 4 px stripes. **S2 pass.** Key paging with ←/→ ran at frame p95
  16.8 ms, max 50 ms. A 400 px wheel delta paged exactly once; ten 90 px
  deltas paged twice, a trackpad tuning item. Ctrl+wheel zoomed to 1.25×.
  A touch pinch reached 4.96×. At that zoom the stripes stayed crisp: 21
  crossings per 100 px against the 21 a full-resolution decode predicts,
  at full contrast. The fit view aliases rather than blurs. Zoomed in, a
  vertical drag panned instead of dismissing. Esc and a swipe down
  dismissed. Neighbour `Image.prefetch` requests went out and resolved,
  the first in 280 ms. Three findings change the design:
  - A prefetch started during a component's render never settles, while
    the same call after render resolves. Effects such as prefetch run from
    events or after mount, never in a render body.
  - A zoomable `Scroll` page keeps touch pans from its paging `List`, even
    at zoom 1 and with `scrollable` off. A plain page pages under raw CDP
    touch. The viewer pages on the outer view's `onPanEnd` at fit, and
    touch paging then works with pinch intact. CDP's
    `synthesizeScrollGesture` touch never reaches nsh, so probes use raw
    touch events.
  - `onViewableItemsChange` lagged the shown page by one after wheel and
    touch paging. The current photo comes from `onScrollEnd`'s settled
    offset.
- S3 in `spikes/shared` on Radxa. A `List` of 200 px tiles drops a tile's
  key in the same commit that mounts a full-window overlay holding a
  960×720 photo with that key. Each animation frame sampled the overlay's
  frame. **S3 pass with `sharedElement`; P1 holds.** On open the photo
  started at the tile's exact frame and reached its own frame over about
  13 to 14 distinct sampled frames, within the default 300 ms. That held
  with the tile in view and with the tile pushed 122 px above the list's
  top edge. On close the tile morphed back from the overlay. Three
  caveats:
  - `sharedBounds` morphed on open but did not morph back on close.
  - A clipped tile's morph starts from its full, unclipped frame, so the
    hidden part shows outside the scroll view in the first frames.
  - By close, the list had scrolled the pressed tile fully into view, so
    the return lands where the tile now is.
- S4 in `spikes/router`. Both URL codec tests failed with a literal-only
  matcher. Both passed on Radxa under `nsh test` and `nsh test --target web`
  with Chromium 159. The 69 distinct paths include the Settings index and
  its child pages, public shares and retired paths. The tests cover encoded
  slashes, duplicate query parameters, fragments and static route priority.
  In a second run, `spikes/nsh/history.mjs` read the frozen route definitions
  independently and opened all 69 paths in Chromium through the unchanged
  `RegisterSPA` handler. Each returned 200 with cross-origin isolation and
  displayed the expected route. Five mounted stacks, six navigation actions,
  five steps back and forward and a reload with an open `Dialog` passed.
  This checks the [web history integration](https://nsh.dev/docs/web/).
  The route labels do not exercise the actual login, viewer and browse flows.
- S5 in `spikes/session` against the frozen Server image
  (`lumilio-photos-demo:44d47d07`) on Radxa, served same-origin through
  `RegisterSPA`, with an 8 s access token and a 20 s media token.
  **S5 pass.** Headless, 6/6 tests pass. They cover split CRLF in the SSE
  parser, one refresh for five concurrent 401s, Last-Event-ID reconnects,
  media-token reuse, and the host lock calls. A sixth test, shown failing
  first, keeps the session through a refresh outage or 5xx. Only a 401 or
  403 ends it. In Chromium two tabs shared the refresh cookie. Three rounds
  of five concurrent 401s per tab each produced one refresh POST per tab,
  with zero overlaps and no refused refresh or expiry. The control run
  disables the host Web Lock. In it a tab was signed out by refresh-token
  reuse detection (1 refused refresh, 5 expiries), even though no refresh
  POSTs overlapped. Interleaving the CSRF fetch and the refresh is enough
  to cause it, so the lock must cover both. SSE over `fetch` streamed
  incrementally. After a Server restart past the access-token lifetime, the
  stream reconnected through a refresh and resumed. Media tokens renewed 5 s
  before expiry, with one URL per token, every URL loaded and no image
  errors. Two findings follow. Every non-stream request needs a timeout:
  a fetch left pending during shutdown would wedge the single-flight
  media-token promise. And the frozen Server does not end SSE streams on
  SIGTERM, so `podman stop` waited the 5 s grace and then killed it.
- S6. On Chromium 159 the first packaged run with the original D9 failed before WebAuthn:
  `host.call("Register")` was refused. The [host grant rules](https://nsh.dev/docs/sandbox-and-capabilities/#host)
  require an explicit allowlist even in a standalone app. The revised D9
  makes these grants explicit. **S6 pass with named grants.** After
  granting only `passkeys.register` and `passkeys.authenticate`, Chromium's
  virtual CTAP2 authenticator emitted one registration and one assertion.
  With the revised D9, the same packaged probe also fetched the expected
  response from a second loopback origin selected at runtime. An unlisted
  `probe.unlisted` method was rejected with `ERR_ACCESS_DENIED`.
  User activation was true at both host entries. Conditional mediation
  reported available. The generated `nsh/types.d.ts` lists `username`
  but lacks the frozen login form's `username webauthn` autocomplete token.
  The packaged field emitted only `username`. Conditional autofill still
  needs a web-specific field. This probe exercises explicit button presses,
  not a Server login. See [reproduction steps](../../../spikes/README.md).
- S7. The upload smoke probe streamed 13,000,001 bytes in chunks of at most
  5 MiB with a BLAKE3 worker. Folder selection and drag-and-drop yielded
  the same 107 unique digests, including a nested directory. The receiver
  independently hashed the bytes. The full run with concurrent Rust builds
  transferred 5,000,000,000 bytes in 108.291 s. Picking and dropping a
  nested directory produced the same 2,000 distinct hashes in 29.417 s
  and 33.819 s respectively. All three showed progress. Sampled page
  heap growth peaked at 1,668,340 bytes. Chromium recorded one 102 ms
  long task for the file, one 160 ms task for the folder picker and none
  for the drop. The loopback sink checks transport integrity only.
  On the idle worker (load 0.6 to 1.5) two full runs sampled the upload
  worker over CDP. **S7 pass.** The 5,000,000,000-byte file took 38.6 s and
  38.7 s, about 130 MB/s, with no long tasks. Page heap growth stayed at
  1.6 to 1.7 MB. The worker's JS heap peaked at 0.5 MB. Its backing store
  rose and fell with collection and did not track bytes sent. It sampled
  11 KB first, 15.7 MB at the median and 24.5 MB last, with a 47 MB peak.
  That peak is about nine 5 MiB chunks awaiting collection. The 2,000-file
  folder and drop took 7.6 to 7.7 s each with identical digest sets. The
  worker backing store grew about 77 bytes per file. The second run had
  no long tasks; the first had one 51 ms task in the folder picker.
- S8. Chromium exposed the labelled `Input` as a textbox, accepted text
  entry and found one `getByTestId("username")` match. The input itself
  lacked `data-testid`. A level-one header matched by role. The combobox
  opened and selecting a Chinese option changed the controlled value.
  The tooltip appeared on hover but had zero matches by tooltip role.
  Both cases in the frozen `browse.spec.ts` are `test.fixme`. A skipped
  run does not verify album removal or the stack representative picker.
  In a second run, `spikes/shell` added a two-step login on `nsh/base`
  `Input` and a shell with a `web={{element: "nav"}}` landmark named Main.
  It reuses the S5 session client. The packaged app ran as `web_root` of
  the frozen Server image on Radxa. The frozen `login.spec.ts` and
  `login.page.ts` ran byte-identical. Only the workspace fixture was swapped
  for one seeded admin, and the i18n helper's locale path changed. **Login
  passes with no locator changes** (`getByLabel` exact, `getByRole` button,
  URL `/`, and navigation by name). With the landmark's label removed, the
  same spec fails at the navigation check. `browse.spec.ts` has nothing
  runnable to port, so its gate moves to Phase 3. There the real browse
  flows (grid, selection, scope `Select`) get specs.
- S9 in `spikes/studio` on Radxa. `gen.mjs` copies the frozen develop WGSL
  helpers verbatim from `developShaders.ts` and wraps them in
  `ShaderEffect`'s `fn shade(uv)`. The 3×3 neighbourhood comes through
  `sample_content`. The result is 6.9 KB of WGSL with 13 `f32` uniforms
  (52 B), far inside the 64 KiB and 4,096 B limits. `develop-cpu.mjs` is a
  line-for-line CPU port of the same maths and stands in for
  `develop-core` as the golden reference.
  **S9 soft pass for correctness; speed matches `web/` on the same
  rasterizer.**
  - The preview matched the CPU result within 1/255 on every channel of
    every interior pixel of a 640×480 test image, for three settings:
    identity (MAE 0, max 0), a 13-parameter edit and a strong opposite
    edit (MAE below 0.001, max 1).
  - A slider drag drove 60 uniform changes and brightened the preview
    (mean level 102 to 152). With a one-sample shader the same drag held
    p95 16.8 ms, so the uniform path keeps 60 Hz.
  - The develop shader dragged at p95 100 ms. Radxa's headless Chromium
    renders through SwiftShader, a software rasterizer on the N100. There
    the frozen `web/` GLSL develop shader in raw WebGL2
    (`studio-webgl.mjs`) ran at p50 83 ms and p95 133 ms. So `ShaderEffect`
    is no slower than today. The 60 Hz criterion needs a hardware GPU and
    is unmeasured here.
  - An unstyled `nsh/base` `Slider` has zero size and an invisible thumb.
    `packages/ui` must give it a height and track, range and thumb
    classes. The thumb then sits on the box's top edge.
- S10 in `spikes/places`, served by the frozen Server image through
  `RegisterSPA` on Radxa, with its COOP/COEP headers. An inline-`html`
  `WebView` runs Leaflet 1.9.4, its CSS and Supercluster. These are the
  frozen `web/`'s copies, inlined by `gen.mjs` so no CDN is used. It shows
  5,000 points and OSM tiles, as `web/` does. **S10 pass.** The app page
  stayed `crossOriginIsolated`. The WebView is an `about:srcdoc` frame
  that is not isolated, and COEP `credentialless` did not block the
  cross-origin tiles: 24 loaded at first and 52 after interaction, with 0
  errors. A mouse drag panned the map. A cluster click expanded it to
  zoom 3. A photo marker reached the app through
  `window.nsh.postMessage` (`opened=1729`). `capabilities.webview.hosts`
  lists only `tile.openstreetmap.org`. The frozen Server sends no CSP, so
  `frame-src` waits for backlog B-2. **Corrected 2026-12-17:** the pass was
  false. The srcdoc frame's opaque origin sends no Referer, and
  OpenStreetMap answers such tile requests with HTTP 200 and an "Access
  blocked" picture, which the count took for tiles. The map is now a
  native component drawn in the page
  ([frontend-nsh-idioms.md](./frontend-nsh-idioms.md) M1).
- S11 in `spikes/media` on Radxa, with Chromium 159 and a Range-capable
  loopback server. **S11 pass for progressive video and the queue.** The
  file was 2.23 GB: a 30-minute 1280×720 VP9 WebM at about 10 Mbit/s.
  `<Video>` played it, and `ref.seek` to 50%, 90% and 10% was playing and
  advancing past the target within 845, 1,228 and 1,085 ms. That took 10
  Range requests in all. An `AudioPlayer` queue of three Opus tracks, with
  the next two preloaded and each started on `end`, played to the end. The
  gaps, measured from `end` to the next track's first `progress`, were
  256 and 286 ms. `progress` fires about four times a second, so these
  bound the gap rather than prove it gapless. `AudioPlayer` has no gapless
  queue. HLS was not tried: P4 keeps progressive delivery, and the worker
  has only Chromium.
- S12 in `spikes/agent` on Radxa. A 15,940-character reply streamed into
  `TextView` with `options={{ streaming: true, math: true }}`, 12 characters
  every 20 ms (about 600 chars/s), over 28 s. It had 40 sections of
  headings, bold, inline and display math, tables, TypeScript code and two
  `[[asset:…]]` references each. A `pattern` extension and `renderCustom`
  rendered the references as cards. **S12 soft pass with prewarming.**
  - Frames held p50 16.7 ms and p95 16.8 ms over about 1,610 frames.
  - All 80 cards rendered. No raw TeX or card syntax showed. Built-in
    math typeset without a `renderMath`, and the code was highlighted.
  - Cold, the first formula and code block caused long tasks of 561 to
    573 ms in the first second, then about 200 ms tasks up to 3.4 s.
    Rendering a hidden formula and code block at start removed the
    561 ms task. The longest was then 200 ms. So the agent surface
    prewarms math and syntax data before the first reply.
    Upstream has no other remedy. `docs/dev/web.md` at v0.9.0 says the
    syntaxes file is fetched the first time a code block highlights.
    #5012 (KaTeX fonts gated on math) is in v0.9.0. The incremental
    streaming of tables and lists (#5841) landed after the pin, and
    #5867 is open, so both wait for a bump.
  - `RichEditor` and a multiline `Input` both took CDP IME composition
    correctly. While "ni" was composing, the text held `hi 你` with
    `composing=true`, and the commit gave `hi 你好`.
    `createRichEditor` rejects a `placeholder` option. It is a
    `RichEditor` prop.
  - **Bundle cost and the split fix.** Imported statically, `TextView`
    and `RichEditor` grew the main runtime wasm from 4.1 MB to 9.1 MB.
    Behind `import()`, the main module stayed at 4.17 MB. The parts became
    on-demand side modules (`rich-editor`, `text-view`, `math` and their
    shared pieces) and functionality was unchanged. See "Split bundles"
    under S14. The `music-agent` flow was not run: it needs the agent
    backend.
- S13 in `spikes/styling`, run headless with `platform: "web"` on Radxa.
  It used an inline `nsh.json` theme with `media` and `on-media` colours,
  a `motion-fast` number token and a `gap-tile` length. Facts:
  - Container queries work. `@container` with `@md:flex-row` laid its
    children in a column at 390 px and in a row at 1200 px.
  - `text-primary` inherits into nested text in each appearance:
    `#2255cc` light, `#88aaff` dark.
  - Arbitrary values `w-[123px] h-[45px] bg-[#ff8800]` resolve exactly.
  - Token lengths work in classes: `gap-(--gap-tile)` gave 2 points.
  - The always-dark viewer surface works through dedicated tokens.
    `bg-media text-on-media` stayed `#000000` on `#ffffff` in both
    appearances, and `dark:` variants switch.
  - Arbitrary variants (`[&:hover]:`) are unknown classes. Use
    `hoverStyle` and the state props instead.
  - Number tokens do not work in `duration-(--token)`. `duration-150`
    and `duration-[250ms]` are accepted, and
    `style={{ transitionDuration: token("motion-fast") }}` type-checks.
    So `packages/ui` motion tokens are numbers read with `token()`.
  - `tint-current` is accepted, and no headless API reads an image's tint.
    A packaged-gallery screenshot showed icons drawn in the text colour
    (Phase 1 progress).
  - **`nsh check` does not report unknown classes.** `nsh test` and
    `nsh package` print `warn <file>:<line>: unknown class` but exit 0.
    The Phase 1 gate therefore fails on `warn` lines in bundler output.
- S14 on the same worker. The [v0.9.0 release](https://github.com/longbridge/nsh/releases/tag/v0.9.0)
  Linux x86_64 CLI passed SHA-256 verification and reported `24aaed6`.
  With Rust 1.100.1 and the wasm32-unknown-unknown target, the unmodified
  `nsh init --template mixed baseline` app passed its first `nsh check`
  in 219.848 s. Playwright 1.65.1 launched Chromium 159.0.8154.6.
  The first web build needed a wasm C compiler for zstd-sys. Using
  Zig 0.14.1 from a local Python environment, the retry took 21 min 40.725 s,
  including other concurrent builds on the worker. The packaged 5.6 MB
  app rendered in Chromium and its Rust-backed button changed the text.
  This baseline has no Lumilio dependencies.
  **CI viability on `ubuntu-24.04` passes.** `spikes/ci/ubuntu-24.04.sh`
  built the mixed grid probe in a clean `ubuntu:24.04` container on Radxa
  from the verified v0.9.0 CLI tarball, with no Zig. The first attempt
  installed only `clang`, and `zstd-sys` failed for wasm32 for want of
  `llvm-ar`. With apt `clang llvm`, the cold run passed, with fresh rustup,
  `nsh component add web` and an empty cargo registry:
  - apt and rustup: 64 s;
  - `nsh check`: 272 s, of which the cargo check took 1 min 28 s;
  - `nsh package --target web`: 829 s, of which the web runtime took
    8 min 51 s.
  CI needs `clang` and `llvm` on the runner, plus cargo and `~/.nsh` caches
  for warm runs.
  The cold-start comparison ran with `spikes/nsh/coldstart.mjs` on Radxa.
  The frozen Server image served its own `web/` build and then
  `spikes/shell`, both through the unchanged `RegisterSPA`. The shell
  bundles query-core 5.100.9, openapi-fetch 0.17.0, `nsh/i18n` YAML and the
  S5 session client: app JS is 53.5 KB, or 14 KB brotli. Each figure is the
  median of 7 fresh browser contexts, timed from navigation to a visible
  Username field on `/login`:

  | Build | Loopback | 10 Mbit/s, 40 ms | Same, behind a gzip proxy | Requests | Raw transfer |
  |---|---|---|---|---|---|
  | `web/` (frozen) | 344 ms | 2,939 ms | 1,456 ms (879 KB) | 47 | 2,660 KB |
  | nsh shell | 317 ms | 4,934 ms | 2,420 ms (1,485 KB) | 10 | 4,370 KB |

  **On loopback, cold start passes** (no worse than `web/`). That covers
  Desktop and the LAN. **On a slow link it misses the soft budget** by
  1.7×, with or without compression. The frozen handler and every
  `deploy/` proxy example send responses uncompressed, so the 4.1 MB
  runtime wasm goes out raw. The precompressed `.br` files that
  `nsh package` writes would bring it to about 1.0 MB (backlog B-2). Even
  that stays above `web/`'s 879 KB gzip for the login route. The runtime
  wasm is a fixed floor, so slow-link cold start depends on B-2 plus
  long-lived caching of hashed files. Adding an `encode` line to the
  reverse-proxy examples is a `deploy/` change for the owner to decide.

  **Split bundles.** The owner pointed to nsh PRs #3081, #3122 and #3146
  (on-demand `nsh/base` parts and the shader compiler as side modules).
  All three merged before v0.9.0: comparing each merge commit with the
  tag gives `behind_by` 0. They target Rust-root apps. A TSX app already
  gets the same split from `import()`. On the web, `nsh package` builds
  split bundles. Gates are planned per entry and per chunk, so a part or
  feature that only a lazy chunk imports becomes a side module
  (`docs/dev/web.md`, "Runtimes linked for each app", at v0.9.0).
  `spikes/nsh/split.mjs` measured the agent and Studio spikes rewritten
  that way. The first screen names no heavy component, the screen loads
  with `import()` on press, and the link is 10 Mbit/s, 40 ms,
  uncompressed. Medians of 5 fresh contexts:

  | Build | Main wasm | First screen | First open of the screen | Bytes before first screen |
  |---|---|---|---|---|
  | Agent, static import | 9.12 MB | 8,941 ms | 170 ms | 9,290 KB |
  | Agent, `import()` | 4.17 MB | 4,921 ms | 4,895 ms | 4,450 KB |
  | Agent, `import()` + warm, pressed after 10 s | 4.17 MB | 4,905 ms | **71 ms** | 4,450 KB |
  | Agent, `import()` + warm, pressed after 3 s | 4.17 MB | 4,926 ms | 2,344 ms | 4,450 KB |
  | Studio, static import | 5.67 MB | 5,931 ms | 383 ms | 5,930 KB |
  | Studio, `import()` | 4.16 MB | 4,924 ms | 1,865 ms | 4,441 KB |
  | Studio, `import()` + warm, pressed after 10 s | 4.16 MB | 4,449 ms | **331 ms** | 4,441 KB |

  - `import()` alone fetches only the chunk's JS, a few KB. In v0.9.0 a
    part's side module loads the first time a component of the part is
    made. Nothing prefetches it in the background, as a request trace
    of the press showed. **Warm** is the fix: a second after the first
    screen, the app imports the chunk and mounts a hidden `Warm` view
    holding one of each heavy component. That loads the side modules
    while the user is on the first screen. If the user arrives later,
    the screen opens as fast as a static build.
  - Studio's shader compiler became `nsh-shader` (961 KB). The S9 pixel
    check passed unchanged on the split build. The agent spike's
    streaming, cards and IME passed unchanged too.
  - Native release bundles inline `import()` (`docs/dev/native-pipeline.md`,
    "Split bundles"), so the split is not load-bearing for native (P8).
  - Upstream context. The about 1 MB brotli core runtime is a known floor:
    nsh issues #1039 and #4441 are open, and several trims are already in
    v0.9.0 (#4974, #5040, #4871). The CJK cold-start text-measurement
    fixes (#5103, #5128, from issue #5121) landed after v0.9.0. They are
    left out under the pin and should help `zh` first screens at the next
    bump.

#### Phase 0 verdict, 2026-12-13

**Go.** Every hard gate passed on Radxa X4: S1, S2, S4, S5, S7 and S14 CI
viability, plus the runnable half of S8. No hard gate failed, so the plan
does not pause. Every soft gate passed or kept its recommendation. The
findings change these rules for Phase 1 and later:

- **Requests.** Every non-stream request carries a timeout. Only a 401 or
  403 from refresh ends the session; an outage or a 5xx keeps it. One host
  Web Lock covers both the CSRF fetch and the refresh (S5).
- **Effects.** Prefetches and other async effects start from events or
  after mount, never in a render body (S2).
- **Viewer.**
  - The current photo comes from `onScrollEnd`'s settled offset (S2).
  - At fit, touch paging goes through the outer view's `onPanEnd` (S2).
  - Keys go through `keymap.bind`, scoped to a mounted component (S2).
  - The viewer overlay uses `sharedElement`, and P1 holds (S3).
- **Warnings gate.** The Phase 1 gate reads `warn` lines from `nsh test`
  and `nsh package`, because `nsh check` does not report unknown classes
  (S13).
- **Styles.**
  - Motion tokens are numbers read with `token()`.
  - Use `hoverStyle` instead of arbitrary variants (S13).
  - `packages/ui` gives `Slider` its size and parts (S9).
- **CI.** The runner installs `clang` and `llvm` (S14).
- **Agent.** The agent surface prewarms math and syntax data (S12).
- **Splitting.** Heavy screens load with `import()` and are warmed after
  the first screen (P8, S14 split bundles).

**Decisions for the owner:**

1. **Slow-link cold start (S14, B-2).** Splitting heavy screens with
   `import()` plus a warm-up (P8) keeps the first download at the core
   runtime. A static build of the agent screen would cost 9.1 MB. Even
   so, over a 10 Mbit/s, 40 ms link the first screen stays about 1.7×
   slower than `web/`. Nothing in the frozen stack compresses responses,
   and the about 1 MB brotli core is an open upstream floor (#1039,
   #4441). Owner decision (2026-12-15): accept the current slow-link
   cost for this rewrite and keep response compression and caching in
   Server backlog B-2 (without modifying `server/` or `deploy/` proxy
   examples).
2. **Studio at 60 Hz (S9).** Correctness passed. Frame rate matched
   `web/` only under software GL. Owner decision (2026-12-15): Radxa has
   N100 iGPU drivers, so re-test S9 directly on Radxa with Chromium GPU/ANGLE
   flags (instead of SwiftShader or moving to another worker) to close the
   criterion. **Done, 2026-12-15: 60 Hz on the iGPU** (Phase 7).

### Phase 1 — Foundation

#### Progress, 2026-12-13

Verified on Radxa X4 unless noted. In place:

- **Scaffold (step 1).** `frontend/` has `nsh.json`, with the entry
  `app/App.tsx`, the `theme.json` file, D9 capabilities, `web.host` and
  `history`, and `lumilio-api` and `lumilio-ui` as path nshm.
  - `theme.json` carries today's `--lm-*` roles in both appearances, the
    shadcn names `nsh/base` reads, the always-dark media tokens and the
    motion numbers.
  - The pnpm workspace root has `pnpm-lock.yaml` and `nsh.lock`.
  - `scripts/gate.mjs lint` covers the banned APIs (contract 5), the
    feature layering (contract 6) and the 69 frozen routes (contract 3).
    It was shown to fail on a probe file.
  - `gate.mjs strict` fails any `nsh` command that prints `warn`.
- **Taskfile and CI (step 2).** `frontend/taskfile.yml` defines `check`,
  `test`, `test:web`, `package`, `install`, `install:ci`, `locales` and
  `openapi-types`. The root Taskfile includes it.
  - `.github/workflows/ci.yml` has a `frontend` path filter and job and a
    `ci-required` entry. The job pins `NSH_VERSION=v0.9.0` and checks the
    tarball against `NSH_SHA256`, which matches the release's published
    `.sha256`.
  - `spikes/ci/frontend-job.sh` ran the job's steps in a clean Node 24
    container in 50 s: download and digest check, `nsh component add web`,
    frozen install, check, test and package.
- **Generators (step 3), partly.** After generating, `task dto` runs
  `frontend:contract`. That copies the generated `schema.d.ts` and
  `problemRecovery.ts` into `packages/api`. `verify:generated` diffs both
  and `frontend/locales`.
  - `scripts/generate-icons.mjs` (`frontend:icons`, in `verify:generated`)
    writes `packages/ui/src/icons.generated.ts`: 38 tier-one icons from
    `web/`'s layered source, with planes as `fill-opacity`, and the 130
    Lucide icons `web/src` imports, as `lucide/<name>`. These are SVG
    strings in one typed module of 68 KB. A module was chosen over loose
    `.svg` files so the bundle carries them with no fetch.
  - `packages/api/src/problem.ts` ports the frozen normalization
    unchanged.
  - `src/lib/problem.ts` ports the localization from i18next to
    `nsh/i18n`, so `nsh check` checks all 66 message keys against the
    converted locales. `LoginScreen` shows its errors through it, as
    `web/` does.
  - `nsh test` discovers tests only under the entry directory (`app/`).
    `frontend:test` therefore runs each `src/**/*.test.ts` file by path,
    because a directory argument is taken as an entry.
- **`packages/api` (step 4).**
  - The session holds the S5 rules: request timeouts, outages not ending
    the session, and CSRF under the lock.
  - Also: the SSE parser and stream, media-token reuse, `openapi-fetch`
    over the generated schema, and the query-core adapter with
    `setIsServer`.
  - Its 7 headless tests pass.
- **Platform ports (step 5).** Each port in `src/platform` uses the web
  host where `platform.os` is `web`, and nsh's own APIs elsewhere:
  - `locks` (Web Locks, with an in-process fallback);
  - `files` (pick files or a folder; dropped folders arrive walked, with
    paths);
  - `hash` (BLAKE3 in the host's worker);
  - `upload` (chunked with `Content-Range` and a final `X-Content-Hash`,
    progress events, and an `AbortSignal` that ends the request in flight);
  - `download`, `webauthn` (the Server's JSON options in, credential JSON
    out), `clipboard` (nsh `Clipboard`) and `storage` (nsh `Storage`).

  Each host call the app makes is granted by exact name in `nsh.json`
  (D9). nsh copies `web.host` as one module, so
  `scripts/build-host.mjs` writes `host/host.js` from `host/src/`. It
  inlines the worker, which is the frozen BLAKE3 wasm-bindgen glue with its
  33 KB wasm in base64, started from a Blob URL. `frontend:check` and
  `verify:generated` keep the build fresh. `spikes/nsh/host.mjs` ran the
  built module in Chromium on Radxa, and every function passed:
  - locks serialized;
  - both picked files hashed equal to Node's BLAKE3, 13 MB in 67 ms;
  - the 13 MB upload arrived as four 4 MiB ranges with the auth header,
    progress and the matching digest;
  - an abort 400 ms into a slowed upload rejected with `aborted`, with
    0 of 14 chunks accepted;
  - a picked folder and a dropped folder each gave all 6 paths;
  - the download kept its file name;
  - a virtual authenticator registered and signed in.
- **i18n (step 6).** `scripts/convert-locales.mjs` writes 39 area files with
  2,733 keys and has a `--check` mode. `nsh check` reported no placeholder
  warnings once zh `.one` was written as 1 where English names no count.
  `tn()` is in `src/lib/i18n.ts`.
- **`packages/ui` (step 7), started.** `Button`, `IconButton` (label
  required by type), `Field`, `Heading` and `Icon` exist.
  - `Field` links its error line with `accessibilityDescribedBy`.
  - `Icon` draws a bundled SVG with `tint-current`. It is decorative
    unless it is given a label.
  - The `packages/ui/gallery` sub-app shows every variant and size, the
    disabled and error states and the icons. A toggle switches the
    appearance: nsh sets the appearance app-wide with `setColorScheme`,
    and has no per-subtree scheme.
  - Its 4 headless tests cover names and roles, disabled presses, the
    field error, and tokens in light and dark.
  - `spikes/nsh/icons.mjs` screenshots the packaged gallery. In both
    appearances the icon row draws in `text-primary`; in dark the mean ink
    is (156, 98, 50) on (16, 15, 14). This settles S13's open
    `tint-current` question.
- **App shell (step 8), started.** The root restores the cookie session,
  then shows login or the shell with the Main `nav` landmark over the S4
  router. An `ErrorBoundary` wraps it.
  - `src/lib/shortcuts.ts` is the shortcut registry. It binds through
    `keymap` while the registering component lives and lists what is
    bound, for the command palette and hints. `web/` has no global
    registry, so no product shortcut was added.
  - The fixture test was shown to fail without the list cleanup. nsh
    already unbinds a `keymap.bind` made during render.
  - `lumilio-ui`'s `createToaster` drives `ToastStack` and `Toast` from a
    `ToastManager`. A toast's value crosses into Rust as data, so an
    action's function would not survive. The messages therefore stay in a
    JS map by id.
  - The gallery test shows a toast, runs its action and waits for it to
    animate out before dismissing the next.
  - **Size finding.** Re-exported from `lumilio-ui`'s index, the toaster
    grew the app's main runtime wasm from 4,144,150 to 4,684,090 bytes,
    although the app never shows a toast yet. nsh links an `nsh/base` part
    into every chunk that imports any name from it, because gates are
    planned per chunk from its imports. Importing `lumilio-ui/controls`,
    `/overlays` or `/toast` alone, or all three, gives the same
    4,684,090 bytes. The 540 KB is one shared part of the `nsh/base`
    controls, linked once by the first control beyond `Input` and
    `Button`.
  - `lumilio-ui` therefore has four entries: the index (plain views and
    `Input`), `/controls`, `/overlays` and `/toast`. The split does not
    stack savings. It keeps a screen that needs none of these, such as
    the signed-out login first screen, at the 4.1 MB floor. The shell
    pays the 540 KB once, when it first needs a control, or warms it in
    after the first screen (P8).
- **`packages/ui` core set (step 7), continued.**
  - The index adds `Badge`, `Separator`, `Surface`, `ListItem`, `Empty`,
    `Skeleton` and `Spinner`.
  - `/controls` holds `Checkbox`, `Switch`, `Select`, `Combobox`, `Tabs`,
    `ToggleGroup`, `Slider`, `Progress` and `Avatar`.
  - `/overlays` holds `Menu`, `ContextMenu`, `Popover`, `Tooltip`,
    `Dialog`, `ConfirmDialog` and `Sheet`.
  - Each has a required name (contract 7), and `Dialog` is named by its
    title.
  - The gallery shows them all, and its 8 headless tests pass on Radxa.
    They cover the checkbox, switch and toggles changing state, the
    select's popup picking an option, a menu selection, opening and
    closing a dialog, and confirming a destructive action.
  - `Select`'s popup is not modal: in a test its options follow the
    other matching texts.

- **Docs (step 9).** `frontend/ARCHITECTURE.md` states the layering,
  state ownership, splitting with warm-up, the UI and i18n rules, the test
  layers and the E2E locators that Phase 0 and this phase established.

- **Shell parity and preferences (step 8).**
  - `app/shell/navigation.ts` is `web/`'s destinations and active-row rule,
    unchanged. Its 34 cases, ported from Vitest, pass. nsh's `test` has no
    `.each`, so each case is its own test.
  - `app/shell/SideBar.tsx` rebuilds `web/`'s sidebar on nsh: the same
    sections, link rows with `aria-current`, and the Lumen row for admins
    only. The account menu and status line come with Phase 2.
  - `src/lib/preferences.ts` keeps the theme (`{ followSystem, mode }`, as
    in `web/`) and the language (`en`, `zh` or the system's) through the
    storage port. It applies them with `setColorScheme` and `setLocale`
    before the first screen.
  - The app test opens with saved preferences and gets the Chinese login
    title and the dark theme. It was shown to fail without the load.
  - In tests, a selector that starts with `/` is a regex, so route checks
    read `texts()`.

**Phase 1 status.** Everything the plan lists is in place, verified on
Radxa. The plan's step 8 originally named a `ResizablePanelGroup`
sidebar and command-palette items from the shortcut registry, which
`web/` does not have (its sidebar is fixed, and only the agent panel
resizes). Owner decision (2026-12-15): keep both out for parity with
`web/`, leaving the shell matching `web/` and the registry without a
palette. Totals at this point:
- headless: app 42, `src` 4, `packages/api` 7, gallery 8;
- web engine: 46;
- package: 6.1 MB, with a 4.18 MB main runtime;
- the frozen login spec passes, and the CI dry run passes in 57 s.

1. **Scaffold.**
   - `frontend/` per the target layout, with pnpm, oxlint and oxfmt, and
     docts over `src/features/*/doc.ts`.
   - Gates: the import-boundary and banned-API lint (contracts 5 and 6),
     and `nsh check`. A wrapper fails on any `warn` line that
     `nsh test` or `nsh package` prints, such as `warn nsh.json` or an
     unknown class. Both exit 0 on warnings, and `nsh check` does not
     report unknown classes (S13).
2. **Taskfile and CI.**
   - Add `frontend:check`, `frontend:test` (headless),
     `frontend:test:web` (`--target web`) and `frontend:package`, following
     lumilio-add-task-target.
   - Add a workflow job on `ubuntu-24.04` that pins `NSH_VERSION=v0.9.0`
     (sha256 verified), runs `nsh component add web`, installs Rust with
     `wasm32-unknown-unknown` and apt `clang llvm` (`zstd-sys` needs
     `llvm-ar` for wasm32, S14), and caches `~/.nsh`, cargo and pnpm.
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

#### Progress, 2026-12-13

Verified on Radxa.

- **Sign-in with MFA.** `src/features/auth/state.ts` holds the user from
  `/auth/me`, sign-in, MFA verification and sign-out. Sign-out uses the new
  `session.logout()`, which revokes under the refresh lock with a fresh
  CSRF proof (`web/`'s `logoutBrowserSession`).
  - `LoginScreen` gains `web/`'s MFA step: a numeric code field
    (`inputmode=numeric`) that submits on the sixth digit, a switch to
    recovery codes, and back to sign-in. It uses the frozen locale keys.
  - `app/shell/AccountMenu.tsx` puts `web/`'s account menu at the
    sidebar's foot: account, appearance, the three theme choices, and sign
    out to `/login`.
- **Lazy shell (P8).** `app/App.tsx` loads `./Shell` with `import()`. Signed
  out, the first screen's runtime wasm is 4,191,688 bytes. The account
  menu's controls part goes to side modules (458, 124 and 342 KB), which a
  hidden `Warm` view loads a second after the login screen shows.
- **Evidence.**
  - Headless app tests: 8, including the TOTP step (the sixth digit
    posts `{mfa_token, code, method: "totp"}`) and sign-out from the menu.
  - The frozen login spec passes against the package.
  - `spikes/nsh/e2e-mfa/specs/mfa-signout.spec.ts` ran against the frozen
    Server. It enables TOTP for the admin through the API: a
    `security/verify` with the password, then setup and enable. It then
    signs in through the MFA step with a fresh code, confirms the login
    response carried no token, and signs out from the account menu in the
    navigation back to `/login`. This mirrors the second half of
    `auth-totp-bootstrap`.
- **Parity-log entry (owner).** The frozen `auth-totp-bootstrap.spec.ts`
  asserts `localStorage.auth_token` after the MFA login. `frontend/`
  keeps the access token in memory (contract 8), so that assertion cannot
  hold. Its intent is no session before MFA and a session after. The
  proposed equivalent asserts the login response's missing token and the
  signed-in shell, as the probe does.
- **Appearance and language.** `src/features/settings/AppearanceSection.tsx`
  ports `web/`'s Appearance tab, shown at `/settings/appearance` and
  `/settings?tab=appearance`.
  - Theme and language are `SegmentedControl`s, a new control in
    `lumilio-ui/controls` on nsh's `RadioGroup` and `Radio`. Region is a
    `Select`.
  - `<html lang>` follows the language shown, through nsh's `<Head lang>`.
  - `spikes/nsh/e2e-lang/specs/language-settings.spec.ts` uses the frozen
    spec's helpers unchanged. It passed against the frozen Server: switch
    to 中文, `lang` becomes `zh`, a reload keeps it and the sidebar reads
    设置, then back to English. The Storage and Assets halves of
    `language-switch` wait for Phases 4 and 3.
  - **Reactivity finding.** An nsh component body runs once. The
    sidebar's labels and active row, and `Select`'s trigger, had been
    computed in the body and stayed stale after a language switch. The
    new app test failed on that before the fix. They are now read in JSX,
    and the rule is in `frontend/ARCHITECTURE.md`.
  - `src/lib/reactivity.test.tsx` pins the engine fact the lazy shell
    relies on. A child created inside an expression that reads one signal
    receives a prop from another signal without its body running again.
    So `Shell` keeps its state across navigations.
- **First-run setup.** `src/features/auth/bootstrap/` ports `web/`'s
  bootstrap flow, with registration and Primary Repository setup:
  - the admin account with language and region;
  - the Primary Repository, created from the Server's
    `setup/primary-target` review, with its assessment token and risks;
  - TOTP, with a QR code generated in JS by `qrcode-generator` from the
    otpauth URI and an optional setup key;
  - the admin passkey (security verify with a code, then the
    `webauthn.create` port);
  - the recovery codes behind a saved checkbox;
  - the first photographs.

  The app checks `setup/status` at start and sends a fresh install to
  `/bootstrap`. The screen loads with `import()`, so the signed-out
  runtime stays at 4,191,932 bytes.
  - The headless app test walks the whole wizard and checks the call
    order: register, verify, TOTP setup, primary, enable.
  - **The frozen `auth-totp-bootstrap.spec.ts` passes**
    (`spikes/nsh/e2e-boot`) against a fresh frozen Server: admin,
    storage, TOTP enable, passkey skip, recovery codes, open the library,
    sign out from the account menu, then a password login gated by TOTP
    with the code auto-submitted. The port changes only the field
    locators (role and name) and the final `localStorage` check (parity
    log above).
  - The probe serves on `localhost`, as the E2E stack does: on
    `127.0.0.1` the Server reports passkeys unavailable, because an IP
    address cannot be a WebAuthn RP ID.
  - Open: QR generation moves to the Rust media core (risk register R7),
    and `web/`'s password-strength meter is not ported yet.
- **Passkey sign-in.** Continue asks `login/options` for the username, as
  `web/`'s identify step does. When the account has a passkey and the
  browser and deployment can use one, the passkey step offers "Sign in with
  a passkey", with "Use password instead" and Back.
  - `spikes/nsh/e2e-passkey` (new; `web/` has no browser passkey spec)
    passes against a fresh frozen Server with Chromium's virtual
    authenticator. First-run setup enrols the passkey through the host's
    `webauthn.create`; after sign-out, the login form signs in through
    `webauthn.get`. The authenticator sees exactly one registration and
    then one assertion.
  - ui `Button` gained `leadingIcon`, shown in the gallery.
- **Required password change and session expiry.**
  - A login (or MFA verify) that answers `requires_password_change` opens
    the "Choose a new password" step, which completes through
    `password-change/complete` and signs in.
  - When the session ends (the refresh is refused), the app returns to
    `/login` with `web/`'s notice ("Your session expired. Sign in again."),
    also when that happens during the start-up restore. App tests cover
    both.
  - Ported from `auth-session.spec.ts`: the browser-logout test
    (`spikes/nsh/e2e-session`) passes. One change: it reads the CSRF proof
    from `auth/csrf` with the browser's refresh cookie instead of from
    `localStorage` (parity log above).
  - The other `auth-session` tests drive the API only (replay, origin and
    CSRF, lockout) and pass unchanged once the stack runs. The last one
    ("exhausted session clears user A") seeds `localStorage.auth_token`
    and waits on the Assets wall, so it is ported with Phase 3.
- **Primary Repository setup guard.**
  `src/features/auth/primary/PrimarySetupPanel.tsx` ports `web/`'s panel
  with every review state:
  - loading, and the load failure with Check Again;
  - Default Storage Location not ready (per-state copy and its path);
  - no review;
  - adopt (identity, the recovery facts with the plural held-trash count,
    layout repair, disclosure);
  - blocked (per-state copy);
  - create (name with validation and hint, the fixed location, the
    storage-layout radio list with the immutability warning, the
    assessment problem).

  Behaviour:
  - Reported risks must be acknowledged, and the acknowledgement resets
    with every reload of the review.
  - A review-changed Problem reloads the review.
  - First-run setup's storage step and the new `PrimaryRepositoryGate`
    share the panel. The gate holds a signed-in install without a
    Primary Repository until one is created or adopted, then re-reads
    setup status.
  - A degraded install stays usable under `web/`'s "Storage recovery is
    required" banner with Check Again.
  - The gate loads with `import()` only when needed (signed-out runtime
    unchanged, 4,191,932 bytes).

  Supporting changes:
  - `src/features/repositories/model.ts` holds the start of the Phase 4
    feature: name and folder validation, layout labels, risk labels.
    `web/`'s `repositorySetup.test.ts` is ported as 18 loop cases.
  - ui gained `Alert` (danger and warning are `alert`; a note or a success
    is a polite live region, since nsh has no `status` role), `RadioList`
    (a vertical radio group with descriptions), and `Field` `hint` and
    `disabled`. The gallery covers them.
  - App tests: create behind the gate (the button stays disabled until
    the risk is acknowledged; the request body is checked), adopt (the
    facts are shown; the body is checked), and the degraded banner.
- **Phase 2 status.** Every item in the scope list above is in place:
  - login and logout;
  - TOTP enrolment and verification;
  - recovery codes;
  - the bootstrap and setup guards;
  - passkeys;
  - the language switch;
  - the session-expiry flows.

  For the specs: `login`, `auth-totp-bootstrap` and the browser-logout
  test of `auth-session` pass ported, and `language-switch` has its
  Settings half. The rest waits on later phases:
  - the `language-switch` halves on `/storage` and `/assets` (Phases 3 and
    4);
  - the password-strength meter and Settings → Security (password change,
    authenticator, passkeys, recovery codes): Phase 8 settings, as
    `web/` places them in Settings → Account.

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

#### Progress, 2026-12-13

- **Browse model.** `src/features/assets/model/` holds `web/`'s
  `browseItems`, `assetGroups`, `mediaTypes`, `sort`, `bestMatches` and
  `timelineRuler`, copied with only their imports rewritten, so they stay
  comparable line for line. Their tests (38) run on QuickJS. Two engine
  changes:
  - `formatAssetGroupLabel` uses nsh/i18n's `t`.
  - `getViewerTimeZone` reads `localeSettings().timeZone`: QuickJS throws on
    `Intl.DateTimeFormat()` without a locale (contract 5).

  `src/lib/assets.ts` holds the asset types, the metadata guards and
  `assetUrls`, with the media token as a signal (P2). `src/test/assets.ts`
  is `web/`'s `assetFixture`.
- **Timeline (D12).** `crates/timeline-core` (plain Rust) and
  `ext/lumilio-timeline` (the nshm bridge) grew out of S1:
  - groups of aspect ratios packed into justified rows with `web/`'s
    settings (220/180/140 px targets, 2 px gaps, 30 % tolerance; the last
    row keeps the target);
  - a header item per group (none for search and flat groups);
  - appending a page re-packs only the last group, and a resize re-packs
    all;
  - hit-testing, drag and shift-range selection, and the scrubber.

  Its 7 tests run in `task frontend:test`. `web/` packs with Immich's
  justified-layout WASM; the rule is the same, but rows may break at
  different tiles, which no spec observes.
- **Assets wall.** `src/features/assets/browse.ts` pages
  `/api/v1/assets/list` (50 at a time, collapsed stacks, the viewer's time
  zone) into groups. Each page becomes a new `ReadonlyListSource` snapshot
  whose `spliceFrom` names the rows that changed. `AssetsWall.tsx` is a
  `List` over it:
  - group headers with label and count (`web/`'s spacing);
  - tiles named as `web/` names them ("Photo: IMG_1.jpg, 1:15 duration"),
    with the small thumbnail, the video duration, and a warning mark when
    the thumbnail fails;
  - selection (ring and inset) by modifier-click;
  - loading-more, empty and error states.

  `/` and `/assets` show it, as in `web/`. JS keeps the loaded browse
  items, one per tile: the viewer and actions need their DTOs, while
  packing and selection stay in Rust.
  - App tests (`app/Assets.test.tsx`): month groups, tile names, the second
    page merging into February and opening December (offsets 0 then 50,
    the request's filter and stack mode checked), and the empty state.
  - `spikes/nsh/e2e-wall` (new) passes against the frozen Server. It uploads
    three JPEGs (screenshots of coloured pages: no media files) through the
    API. After sign-in, each tile is found by name and keeps its photo's
    aspect ratio within 2 %, and every thumbnail decodes through the media
    token.
- **Build cost of the first Rust ext.** With an app-level Rust ext, nsh
  builds its runtime from source into `frontend/target` (nsh-core, nsh-js,
  the QuickJS JIT stdlib). Cold, that took 22 min for the headless runtime
  on the N100. CI now installs rustup's wasm32 target and `clang llvm`, and
  caches `frontend/target` and the cargo registry. The cold dry run of the
  job (`spikes/ci/frontend-job.sh`: a clean Node 24 container that
  installs rustup, fetches the patched nsh-testing, builds both runtimes
  from source, then runs check, test and package) passed in 3,366 s while
  sharing the N100's three cores with other runs; warm runs reuse the
  cache. The Radxa toolchain note
  is that rustup lives in `~/.cargo/bin`, which the login shell does not put
  on PATH; Fedora's own `rustc` has no wasm32 `core` (E0463).
- **Header row.** `AssetsPage.tsx` holds `web/`'s header:
  - the title and count;
  - the All / Photos / Videos switch;
  - Sort (Date Captured / Recently Added);
  - the Repository scope (`/api/v1/storage/targets`, "All Repositories",
    the Primary Repository by its product term), a device preference
    (`browseRepositoryId`);
  - Select, which turns presses into selection (`aria-pressed`).

  Type and sort are URL state through `web/`'s `browseRouteState`, and
  `filter.ts` is ported with both tests (copied as the browse model was).
  The request filter is built as `web/` builds it: the user filter, the
  scope's `repository_id`, and photos and videos only while no type is
  chosen. A new query starts the wall over through `Browse.setQuery`.
  Shell switches pages on a `computed` page kind, so moving within Assets
  (a filter, opening a photo) keeps the wall mounted.
  - App test: each control changes the list request (`type: "PHOTO"`,
    `sort_by: "recently_added"`, `repository_id`), and in Select mode a
    press selects one tile and not its neighbour.
- **Viewer.** `viewer/AssetViewer.tsx` ports S2 onto the real wall, loaded
  with `import()` when a photo opens:
  - URL state `/assets/:assetId`, as in `web/`, replaced while paging;
  - ui's new `FullScreen` layer on the media surround;
  - the 48 px bar (Close, the capture date through `web/`'s
    `formatCaptureStamp`, "N of total");
  - a horizontal paging `List` over the loaded tiles, with zoomable pages
    (1 to 8×) and the large rendition;
  - the web video with its poster for videos;
  - ←/→ through `keymap`, Escape, and swipe down or sideways at fit;
  - neighbour prefetch after a page settles, loading the wall's next page
    near the end.

  App test: a tile opens it at "2 of 3", → shows "3 of 3", and Close
  returns to the wall. `e2e-wall` against the frozen Server: the wall's
  first tile opens `/assets/<uuid>` with the large rendition decoded at
  "1 of N", → moves the URL to the next photo at "2 of N", and Escape
  returns to `/assets`. Open: the info panel, the filmstrip for stacks,
  the bar's tools (favourite, share, edit, download, more), the shared
  element transition (S3), and opening a photo that is not loaded yet.
- **nsh-testing patch.** `nsh test --target web` with a Rust ext failed to
  compile nsh-testing 0.9.0 for wasm32: `Screen::chain` is compiled out
  there while the pointer hit test calls it. This is upstream
  longbridge/nsh#5348, fixed on main by #5115 after v0.9.0.
  The v0.10.0 upgrade removed the vendor script and Cargo override.
- **`auth-session`: all five tests are covered.** "Exhausted session clears
  user A before user B data loads" is ported (`spikes/nsh/e2e-session`) and
  passes against the frozen Server. User A's private photo shows under the
  Primary Repository scope, chosen through `web/`'s unchanged
  `chooseBrowseScope` helper on nsh's Select. After the refresh cookie is
  revoked and the page reloads, the app is at `/login` with no token keys.
  User B signs in and lands back on `/assets`; A's photo is absent both
  while B's list request is held and after it completes, and the Server
  confirms B cannot see it. Port changes (parity log): no Compose
  workspace (token from a login, the Primary Repository, a screenshot
  JPEG), the CSRF proof from `auth/csrf`, expiry by revoke and reload, and
  no `localStorage` token reads.
  - Returning to the page: `web/`'s ProtectedRoute keeps the page in
    history state and returns there after sign-in. nsh's `setUrl` carries
    no state, so the app keeps it as `pref:returnTo` in the device storage
    while signed out (never `/`, `/login` or `/bootstrap`) and clears it
    at the next sign-in. The other three `auth-session` tests drive the
    API only.
- **Filters and chips.** `filtering/FilterTool.tsx` is `web/`'s popover on
  `web/`'s `filterState` reducer (copied, 10 tests). It covers type, liked,
  rating, composition, grouping, file name with its operator, dates,
  camera, lens and tags (options from `filter-options` and `tags`), with
  locked fields, Reset and Apply. `filtering/chips.ts` is
  `useBrowseChips`'s labels. ui gained `FilterChips`; Clear filters keeps
  the header's type. The location section came later (see below); still
  open: a calendar for the dates, which take YYYY-MM-DD as `web/`'s date
  inputs send.
  - App test: Liked plus a file name applied together reach the list
    request, the chips show, and removing the Liked chip leaves the file
    name filter.
- **Search.** The shell gained `web/`'s 48 px top bar (`app/shell/TopBar.tsx`):
  the section's name and the one search field (ui `SearchField`). The field
  follows `?q=` on searchable pages and submits through `web/`'s
  `searchTarget`, copied with its 5 tests. With `?q=` the wall reads
  `/api/v1/assets/search` (top 9, `enhancement_mode: "auto"`, results
  paged by `results_total_visible`). When the Server marks the cut, the
  best matches are one row 1.5× taller (`bestMatchRowCount` and
  `splitBestMatches`, with the timeline's new per-group scale and an 8th
  crate test), and the query is a removable chip. Open: ⌘K focus, search
  by image, and the similar-to (`?similar=`) query.
  - App test: Enter in the field sends the search request, the best
    matches and the results show, and removing the query chip returns to
    the list.
- **Selection bar and Trash.** Selecting replaces the header row with
  ui's new `SelectionBar` (clear, "N selected", the actions). The library's
  actions are one Actions menu; its first item is Move to Trash, which runs
  at once (`/api/v1/assets/trash`) and whose toast carries Undo
  (`/restore`) for 8 s. The selection resolves to asset ids as `web/`'s
  `resolveBrowseSelectedAssetIds` does (a stack by its representative).
  - `AssetsPage lifecycle="trashed"` is `web/`'s `LifecycleAssetsFlow` for
    the Trash: `/storage/:repositoryId/trash` and `/collections/trash`,
    every kind of asset in the Trash, the retention sentence, Restore N
    (toast with Undo) and Delete permanently (an alert dialog naming the
    count) as the bar's buttons, and Empty trash in the header (confirmed).
    `src/features/assets/lifecycle.ts` holds the four commands, and
    `src/lib/toast.ts` is the app's one toaster, mounted last in the shell
    so toasts paint over the page.
  - `/collections/:albumId` shows the album's wall (`album_id`) under its
    name; the album page proper is Phase 5.
  - App test: Move to Trash, its toast and Undo send trash then restore
    for the same id; on the Trash page, Restore 1 asset and Delete
    permanently (only after confirming in the alert dialog) send restore
    then delete-permanently.
  - **The frozen `trash.spec.ts` passes** (`spikes/nsh/e2e-trash`) against
    the frozen Server, through `web/`'s unchanged `selectAsset` and
    `runBulkAction` helpers. It moves a photo to Trash from the scoped
    gallery and checks the original is gone and the Trash holds the same
    bytes. It restores it from the Repository's Trash and checks the
    original's bytes are back, the Trash file is gone and the album still
    holds it, and shows it on the album's page. It trashes it again,
    deletes it permanently after the confirmation, and checks the files,
    the catalog, the album and the 404. Port changes: an uploaded
    screenshot in the Primary Repository instead of a scanned fixture, and
    `podman exec` in the probe's container instead of `docker compose
    exec`.
- **Finding: Combobox in a lazy chunk traps the split web runtime.** With
  the filter's tag picker on nsh/base's `Combobox`, the packaged site threw
  `RuntimeError: null function` as the shell chunk loaded after sign-in,
  before rendering anything. Headless and `--target web` tests (the dev
  runtime, unsplit) passed. Bisected on Radxa: the shell without the
  Assets page, top bar or toaster still trapped; a clean rebuild of the
  runtime, reverting the ext's new methods, and leaving out
  `lumilio-ui/toast` all still trapped; dropping only `Combobox` fixed it.
  No upstream issue matches (searched longbridge/nsh); post-0.9.0
  side-module fixes such as #5596, #5722 and #5755 are about other cases.
  The tag section is now `web/`'s TagPickerMenu shape (a query field, the
  chosen tags checked first, then the Server's 20 matches) on Field,
  Checkbox and Scroll. Rule until the next nsh: a lazy chunk must not
  import `Combobox`; packaged-site probes guard it, since the unit tests
  cannot. Reported upstream as `longbridge/nsh#6168` (minimal mixed-mode
  `Select + Menu + Combobox` repro) and fixed in `longbridge/nsh#6182`
  (`e7bba16`, post-v0.9.0).
- **Time jump.** `TimeJumpControl.tsx` is `web/`'s toolbar month button
  and year-by-month heat matrix (density levels from `web/`'s
  `timelineRuler`), over `/api/v1/assets/timeline` for the wall's scope,
  filter and sort (`timeline.ts`). The month shown comes from the List's
  first viewable item's group (each group keeps its month, as
  `groupMonthKey` gives it, and its first tile). A loaded month scrolls the
  List to its header; an unloaded one reopens the wall at the month's list
  offset (`BrowseQuery.startOffset`) under "Viewing from …" with Back to
  latest, as `web/` does. App test: jumping to an unloaded December
  requests offset 50 and shows the banner, and Back to latest requests
  offset 0 again. The quiet date hint at the wall's edge came later (see
  below).
- `app.submit(selector)` is the nsh/test step for Return in an input:
  `keyboard.press("enter")` submitted headless but not in Chromium.
- **Selection actions.** The Actions menu now holds `web/`'s Set Rating
  (5 to 1, Unrated) and Liked (Liked, Unliked) submenus, Download All and
  Move to Trash. ui's `Menu` gained submenus (nsh/base `Submenu`, whose
  trigger keeps the menu open with `closeOnSelect={false}`) and
  separators, with a gallery test. Rating and liked update each selected
  asset (`PUT /assets/{id}/rating`, `/like`) and toast the count.
  Download All is `web/`'s `downloadAssets`: up to ten originals one by
  one, more as the Server's archive through a new host function
  `download.fetch` (a POST with the session's headers, saved under the
  response's file name), granted in `nsh.json` beside `download.url`.
  App test: Set Rating → Rating 5 on two selected assets sends both PUTs.
  Open: Add tags…, Add to album… (dialogs) and Stack selected.
- Two Chromium-only test findings: a press within the toast's entering
  transition does not reach its action (the test waits 400 ms, as a
  person would), and `app.submit` rather than `keyboard.press("enter")`
  for Return in an input.
- **Viewer info panel and tools.** `viewer/InfoPanel.tsx` is `web/`'s
  photo, video and audio info views in one 360 px column that pushes the
  picture. It shows:
  - the file and when it was made;
  - RAW and format badges;
  - spec strips (resolution, dimensions, size; ISO, focal length,
    aperture, shutter; duration);
  - camera, lens and exposure bias;
  - the coordinates;
  - a rating of five stars and Unrated, and the description (ui's new
    `TextArea`, saved when the focus leaves);
  - the tags: hand-added ones are checked toggles, unchecked to remove,
    as in `web/`'s picker; the others are badges. A field adds a tag.

  Edits show at once, revert on failure, and patch the loaded item
  (`Browse.patch`). The bar gained Like (optimistic), a Download menu
  (Download Original), and Info, plus Previous and Next at the edges. ui's
  `IconButton` gained `pressed`.
  - App test: the facts of a FUJIFILM X-T5 photo show, the tags show, and
    4 stars and the heart send `rating 4` and `liked true`. `e2e-wall`
    against the frozen Server: the panel shows the dimensions, 3 stars
    saves, and the Server's asset reports rating 3.
  - Open: the place name and mini-map (Places, Phase 5), OCR text, the
    species reference, Extract EXIF, Share and Edit (Studio, Phase 7), the
    More menu, the filmstrip for stacks, and the shared-element transition
    (S3).
- **Add tags and Add to Album.** The Actions menu gained both, as `web/`'s
  dialogs. Add tags uses the shared `filtering/TagPicker` (query, chosen,
  matches, and `web/`'s Create "name" row) and applies every tag to every
  selected asset; Add to Album lists `/api/v1/albums` with counts. App
  test: Create "trip" then Apply 1 tags posts the tag for both selected
  assets, and Add on the Holiday album posts the asset to album 7.
- **Stacks.** A stack tile shows `web/`'s count badge (the kind's icon and
  the members, or "2 of 7" when a filter matches part of it, named
  "View 3 related assets"), and Actions gained Stack selected
  (`POST /api/v1/assets/stacks`, enabled from two). App test: the badge
  names the burst's three members, and Stack selected posts the two
  selected ids. Open: the stack carousel the badge opens in `web/`.
- **Next:** Phase 4 (upload, Repositories, storage), then the viewer's
  remaining parts.

### Phase 4 — Upload, repositories, storage (upload 40/3648, repositories 57/6967)

- Upload through the S7 ports.
- Repository and storage-location admin: `DataTable` with app-kept
  multi-select, and `Tree` for folders.
- Scan, recovery, and backup flows.
- Specs: `upload`, `scan`, `storage-admin`, `storage-recovery`,
  `backup-recovery`, `release-smoke`.

#### Progress, 2026-12-13

- **Upload.** S7 sent raw chunks to a loopback sink; the Server takes
  `web/`'s multipart protocol. The host gained `upload.form` (granted in
  `nsh.json`): text fields, then each part a picked file or a byte range
  of one, sent by XHR with `upload.progress` events, aborted by
  `upload.abort`. `src/features/upload/process.ts` is `web/`'s pipeline on
  it:
  - each file hashed by the BLAKE3 worker;
  - files up to 10 MiB in multipart batches to `/api/v1/assets/batch`
    (`single_<session>`, `repository_id`);
  - larger files through an upload session (`/assets/batch/sessions`,
    resumable from `received_chunks`), then `chunk_<session>_<i>_<n>`
    parts up to the Server's in-flight limit, retried with backoff, with
    `X-Upload-Fingerprint`;
  - accepted receipts awaited through `/assets/batch/operations`, after
    which `libraryVersion` makes the walls reload.

  Differences from `web/`: a fixed batch of ten small files (`web/` sizes
  batches adaptively), no duplicate precheck yet (advisory there), and
  receipts polled instead of streamed.
  - `web/`'s upload model (accepted formats, intake, validation, blocked
    reasons, format, graph, job summary, transfer meter) is copied with
    its 33 tests, typed on a `FileLike` (picked files have no DOM `File`).
  - `UploadDialog.tsx` is `web/`'s dialog (Repository, defaulting to the
    Primary Repository; Choose files or a folder; staged and left-out
    counts; Upload), opened from the top bar's Upload button.
    `UploadTray.tsx` is a compact tray: progress with Cancel, then
    "N files uploaded in …", duplicates, failures and files not sent.
  - App test with the host played headless: one JPEG and one text file
    are chosen, the text file is left out, the form posts to Family's
    `repository_id`, the tray reports the upload, and the wall reloads.
- **Viewer delete.** The viewer is now a region named "Asset viewer". Its
  More actions menu holds Move to Trash, which asks first and sends
  `DELETE /api/v1/assets/{id}`. The delete preview came later (see
  below).
- **The frozen `upload.spec.ts` passes** (`spikes/nsh/e2e-upload`) against
  the frozen Server, through `web/`'s unchanged `uploadThroughDialog`:
  upload through the dialog, the photo on the scoped wall, the album,
  Move to Trash from the album's viewer, Restore from the Trash, and the
  photo back in its album. Port changes: the Primary Repository and a
  screenshot JPEG instead of the Compose workspace's.
- **A reactivity bug found and recorded.** `UploadTray`, ui's
  `FilterChips`, `AccountMenu` and the info panel's spec strip chose
  `return cond() ? … : null` in their bodies, a choice made once. The tray
  stayed hidden. They now choose in JSX, and `ARCHITECTURE.md` states the
  rule.
- **Settings area.** `app/shell/SettingsArea.tsx` is `web/`'s
  `SettingsAreaLayout`: Personal, Media and Server groups in a
  sub-navigation, with Storage, Processing, AI and Users for admins only.
  It also has `web/`'s redirects (`/settings` and the retired `?tab=` open
  a section, Account by default; `/storage` is `/settings/storage`). Its
  own sections are Appearance and Storage so far; the rest name
  themselves until Phase 8. The shell passed `isAdmin={false}` to the
  sidebar; it now reads the user's role, so admins see Lumen Intelligence
  as in `web/`.
- **Storage page.** `src/features/repositories/storage/` holds:
  - `web/`'s storage view model and storage labels (copied, with the
    labels' 3 tests), the state copy, and the time formatting on
    `Intl.DateTimeFormat`;
  - `StoragePage.tsx`: Add Repository, then one table per Storage Location
    (`table`, `row`, `cell` and column headers as `web/`'s ledger Group).
    Each row shows the name (the Primary Repository by its term), Assets,
    Last scan (`verifications/latest`, else "Never"), a state when not
    normal, and an Actions menu with Scan now;
  - `AddRepositoryWizard.tsx`: `web/`'s four steps. Details (the storage
    folder follows the name until edited), Storage Location (the default
    preselected), layout, then Review, which asks `/storage/assessments`
    about the exact target, requires the risks acknowledged, and creates
    with the assessment token.

  App test: Settings → Storage shows the location and the Primary
  Repository, the wizard sends the assessment and then the create with
  its token, and Scan now posts the verification. Open: capacity,
  activity, attention notices, Missing and Trash links, rename, remove,
  reconnect, recovery, maintenance, verification history, the inspector,
  and folder candidates.
- **The frozen `scan.spec.ts` and `storage-admin.spec.ts` pass**
  (`spikes/nsh/e2e-scan`, `e2e-storage`) against the frozen Server.
  Storage-admin creates a Repository through the wizard; the folder exists
  in the container; the row reads 0; a copied file is scanned from the
  row's menu; the operation completes, recorded as manual and requested
  by the admin; and after a reload Last scan is a time and Assets reads 1.
  Port changes (parity log): fields by role and name; a row by
  `getByTestId("repository-row-<id>")`, because nsh sets `data-testid` but
  no custom attribute such as `data-repository-id`; and `podman exec` and
  `podman cp` instead of Compose.
- **Database backups.** Settings → Server holds `web/`'s `BackupSection`
  (`src/features/settings/server/`):
  - the automatic schedule (on, interval, keep last) through
    `/settings/system`;
  - the backups table: Back up now (listed as it finishes), Refresh, and
    per backup Restore plus a More actions menu with Download and Delete;
  - Restore confirmed in an alert dialog, then followed as a durable
    operation across the Server's restart (the receipt kept as
    `pref:restoreOperationId`, else the latest one);
  - a completed restore reloads the whole page through a new host function
    `page.reload` (the app's realm alone would keep the old document).
    Download goes through `download.fetch` as a GET saved under the
    backup's name.

  App test: Back up now creates and lists the new backup, Download asks
  the host for a GET under that name, and Restore posts only after the
  alert dialog and shows the restoring notice. Open: the rest of Server
  settings (runtime facts, health checks, geocoding).
- **The frozen `backup-recovery.spec.ts` passes** (`spikes/nsh/e2e-backup`)
  against the frozen Server. Back up now produces a routine snapshot.
  Download saves it under its own name. Restore, confirmed, completes; the
  page reloads itself, and a Repository created after the snapshot is
  gone. A corrupt backup's restore is refused with a 500 and the data
  stays. Port changes: a token from a login, and the corrupt fixture
  written with `podman exec`.
- **Drop anywhere.** Files dropped onto the signed-in app (the host's
  `files.dropped`) upload to the Repository used last, kept as
  `pref:uploadRepositoryId` and also the dialog's default; unsupported
  formats are left out. App test: a dropped JPEG posts with the remembered
  `repository_id` and the tray reports it.
- **Storage recovery.** Ported from `web/`:
  - `RepositoryDialogs.tsx`: Remove from Lumilio (the Server's removal
    impact, the name typed to confirm, files kept) and Rename;
  - `CandidatesDialog.tsx`: Open existing Repository from the page's More
    storage actions. It lists the folders directly inside the Default
    Storage Location as the Server classified them. Open, Use as moved
    original and Add as separate Repository each go through the Server's
    `open_repository` review of exactly that folder, with its risks
    acknowledged and its token. A stale review is reviewed again;
  - `RecoveryDialog.tsx`: the Recovery inventory (the Trash a Repository
    brought, linked to its Trash view, and its receipts);
  - `TrashHoldNotice.tsx` on Trash pages: inherited trashed files held
    until you decide, with Keep with normal retention
    (`/assets/accept-retention`) for a Repository.
- **The frozen `storage-recovery.spec.ts` main test passes**
  (`spikes/nsh/e2e-recovery`) against the frozen Server. It covers remove
  keeping the files, Open existing through the review, the inherited
  Trash held across a real container restart, reconnect after a move, a
  byte-identical copy added as a separate Repository, rename, the
  Recovery inventory, and the Trash hold notice and restore.
  - The port runs the frozen flow through probe stand-ins of its fixture
    and helpers (a regular Repository and a scan fixture made through the
    API; `podman exec`, `cp` and `restart`).
  - Locator changes (parity log): rows and folder cards by `testID`
    (`repository-row-<id>`, `repository-candidate-<folder>`), since nsh
    sets no custom attributes, and fields by role and name.
  - The reinstall test also passes. The probe's setup hands specs its run
    command (`PROBE_RUN_ARGS`); `reinstallKeepingStorage` stops the
    container, empties `/data/app-state` with a one-off container, and
    starts a new Server generation. The browser's first-run ceremony then
    finds the kept Primary Repository and shows "A Primary Repository is
    already here" with its held Trash. Adopt keeps its identity, marker
    and originals; the trashed file is held and restores with its rating,
    like and tags back. The probe's `bootstrapSession` waits for the next
    TOTP window after a replay rejection, as `web/`'s helper does.
  - Open: the inventory's preserved items with Export and Delete.
- **`release-smoke` passes** (`spikes/nsh/e2e-release`, on a fresh probe
  Server). The full journey runs through the frozen test's own steps:
  - setup wizard, upload, browse and open;
  - an album with a cover and a share link, both made through the API;
  - backup, restore, and the state still there after it.

  Parity changes:
  - the API checks sign in with the password and a TOTP code of the secret
    setup enrolled, because no token is in localStorage (contract 8);
  - fields are found by role and name.
- **Next:** Phase 5.

### Phase 5 — Organise and share (collections 54/4386, events 20/1688, people 9/1144, share 19/1588, places)

- Albums and collections, events with the route strip (`Canvas`), people and
  the merge flow, places (S10), share links, and the public share pages.
- Specs: `events`, `people-merge`, `share-links`.

#### Progress, 2026-12-13

- **Share links** (`src/features/share`), ported from `web/`:
  - `ShareDialog`: from a selection's Actions → Share. It has title, note,
    expiry presets, and download and originals switches, then shows the
    one-time link (the Server keeps an HMAC of the token) with Copy
    (`Clipboard.writeText`). nsh's Input has no read-only mode, so the
    link field ignores edits.
  - `SharedLinksPage` at `/collections/shared-links`: a table with state
    filters, and extend, revoke and delete from each row's menu. Revoke
    and delete confirm first. As in `web/`, it has no Link column.
  - `PublicSharePage` at `/s/<token>`. It loads with `import()` outside
    the session gate: `App` neither restores the session nor sends the
    visit to `/login`. Its requests are plain `fetch`, with no
    Authorization. It shows the title as h1, the note, the expiry,
    Download when allowed, and the thumbnails. A 404 (revoked, expired or
    unknown) says the link is no longer available.
  - App tests: `app/Share.test.tsx` (2). The Shared links page is reached
    through the return-to page after a sign-in. `web/` reaches it from
    Utilities, which comes later in this phase.
  - **The frozen `share-links.spec.ts` passes unchanged**
    (`spikes/nsh/e2e-share`, through probe stand-ins of its fixture). It
    covers create from the gallery, a logged-out recipient with no
    authorized request, revoke from Shared links, and 404 with the
    unavailable page.
  - Open: the public lightbox, album/person/utility share sources (their
    pages), and the Utilities page that links Shared links.
- **Albums** (`src/features/collections/albums`):
  - `AlbumsPage`: cover tiles with Load more.
  - `AlbumFormDialog`: New album and Edit details. A new album needs a
    name and a cover; the cover comes from a photo picker, which is the
    Assets wall where a press picks.
  - `AlbumPage`: wraps the Assets page's album variant. The header shows
    the name, note and created date, with Edit details, Share (album
    source) and Delete album (confirmed). A selection gets Remove from
    this album (confirmed).
  - AssetsPage gained two slots for this, a `header` and extra
    `selectionActions`, so collections depends on assets and not the
    reverse.
  - App tests: `app/Albums.test.tsx` (2). No frozen spec covers the album
    pages. `upload.spec` covers Add to Album and passes.
- **Events** (`src/features/events`):
  - `model.ts` is copied from `web/`. It calls `formatRange` only where
    the engine has it and otherwise joins the two dates with a dash.
  - `EventsPage` has Visible / All and Rebuild Events when there are
    none.
  - `EventPage` is the Event variant of the wall. It sits under a
    `<header>` with the title (name, else dates), count and facts, plus
    Share (the Event's own snapshot endpoint, through `ShareDialog`) and
    Edit name and visibility. A merged Event's address shows its
    survivor.
  - App test: `app/Events.test.tsx`.
  - **The frozen `events.spec.ts` passes unchanged** (`spikes/nsh/e2e-events`).
    Its fixture's pinned photograph is stood in by a screenshot JPEG with
    the same kind of facts (capture time and GPS), written by a minimal
    EXIF writer (`support/exif.ts`).
  - Open: the route strip, Add assets, Merge, and the per-selection
    corrections.
- **People** (`src/features/people`):
  - `PersonPage` is the person variant of the wall, under a `<header>`.
    The header holds the avatar, the name (renamed in place), Review faces
    (the faces' crops), and More actions: Share, Merge people,
    Hide/Show.
  - `MergeDialog` is `web/`'s merge dialog with its person picker: a
    search, checkboxes, Review merge, then a confirmation.
  - App test: `app/People.test.tsx`.
  - The frozen `people-merge.spec.ts` passes on the ML probe (see Phase
    7's "Frozen specs, 2026-12-14").
  - The People index, the faces dialog's corrections, and the people
    filter (the index's Visible / All) came later (see below).
- **Parity change: no `<main>` landmark around pages.** `web/`'s top bar
  and page headers are `<header>` elements outside any `<main>`, so they
  are banners. The `events` spec finds the title in a banner, and the
  agent page object uses the banner. The Shell's page column is no longer
  `<main>`; the TopBar and the Event and person headers are `<header>`.
- **Finding: a signal read in a component body's own code tracks the
  body.** App read the path in a plain `if`, to send a public share link
  past the session gate. Every navigation then re-ran App, which restarted
  its start-up and lost the sign-in. This broke the Chromium sign-in tests
  and the `upload` probe; headless tests did not show it. The fix is
  `untracked`, and the rule is in `frontend/ARCHITECTURE.md`.
- **People index** (`PeoplePage`): avatar tiles with Visible / All. The
  People app test now goes People → person. The unavailable state, scope
  and paging came later (see below).
- **Places** (`src/features/places`), on S10's design:
  - `PlacesPage`: named places as cover tiles with their qualifier.
  - `PlacePage`: the wall with `place_key`, plus Show on map.
  - `MapPage`: Leaflet and Supercluster in an inline-`html` `WebView` with
    OSM tiles. `scripts/gen-map-html.mjs` generates `mapHtml.ts` from the
    frozen `web/`'s installed Leaflet 1.9.4 and Supercluster 8. The app
    puts the points into the page; a press posts the place key back.
    Zoom uses `injectJavaScript`. `nsh.json` grants `webview.hosts`
    `tile.openstreetmap.org`.
  - The gate skips files whose first line is `// Generated by scripts/…`,
    since they are checked through their generator. The map page is a
    browser document, with browser globals and colours.
  - App test: `app/Places.test.tsx`. A Map probe needs named places,
    which need a geocoding provider the probe Server lacks; S10 verified
    the WebView mechanics.
  - Open: `web/`'s per-photo markers (the Map shows one marker per named
    place) and the lat/lng/zoom URL state.
- **Utilities, Favourites and the classifier views**
  (`src/features/collections/utilities`):
  - `UtilitiesPage` is `web/`'s table of derived views, with the counts
    the API has: duplicate sets, the classifiers' zero-shot tag counts,
    and active links. Edited and Insights show a dash; `web/` keeps the
    Edited list in browser storage.
  - `LikedPage` (Favourites) and `ClassifierPage` (Documents, Receipts,
    Illustrations: zero-shot tag) are walls of their filter, through a
    generic `constraint` slot on AssetsPage (base path and filter).
  - App test: `app/Collections.test.tsx`.
  - The App sidebar test now waits for the real People page.
- **Transport failures handled.** The wall's list load, the time-jump
  histogram and the Trash hold notice now catch a failed request: the
  wall shows its error state, and the other two stay hidden. Before, the
  wall stayed loading. The headless suite (82) runs with no unhandled
  rejection.
- **Tags and Folders** (`collections/tags`, `collections/folders`):
  - `TagsPage` lists tags with search and source (All, Manual, AI);
    `TagPage` is the wall of a tag name and source.
  - `FoldersPage` lists each Repository's top folders; `FolderPage` shows
    the subfolders and a recursive wall of the folder.
  - Their URL keys are `web/`'s (base64url of the identity's JSON).
    `model/keys.ts` writes out the UTF-8 and base64url steps that `web/`
    did with `btoa`/`escape`, which QuickJS lacks. `keys.test.ts` checks
    the keys against Node's output.
  - App test: the second test in `Collections.test.tsx`.
  - The folder tree's inline expansion and the tags table's column sort
    came later (see below).
- **Duplicates** (`collections/duplicates/DuplicatesPage.tsx`):
  - `web/`'s review: sets by status, with the sentence the summary
    supports.
  - Each candidate shows its facts. Keep this one confirms before the
    others move to Trash (merge); Dismiss set leaves them all.
  - Candidates carry `duplicate-candidate-<asset>` test ids, since every
    candidate's button reads Keep this one.
  - App test: the third test in `Collections.test.tsx`.
- **Moved to later phases:** Utilities' Edited view, which lists Studio's
  edits, goes to Phase 7. Insights, a page of charts, goes to Phase 8 with
  the `Plot` work.
- **The Event route strip** (`events/RouteStrip.tsx`) is `web/`'s strip
  on nsh's `Canvas`:
  - `web/`'s adapter for the route: the Event's assets in the
    whole-world box, ordered by capture time.
  - `web/`'s projection, copied: equirectangular, with longitude
    shortened by latitude.
  - Theme colours come through `token()`.
  - The draw-once reveal is an animated `lineDashOffset`, so it runs
    without JS, followed by the end marker's `globalAlpha`. It is still
    under `reduceMotion`, and once per session per Event.
  - A Chromium screenshot showed the line with its filled start and
    hollow end on the sunken strip.
  - Tests: `RouteStrip.test.ts` (projection, repeats) and the Events app
    test, where two located photos make the strip appear.
- **Wall headers place the count.** `header` may be a function of the
  wall's total. The Event, album, person and place headers put the count
  beside the title, before their actions. Before, the count followed the
  actions.
- **Event corrections** (`events/EventDialogs.tsx`, `EventPage.tsx`):
  - Add assets uses a picker: the library's wall in selection.
  - Merge Events uses `web/`'s Event picker (search, check, Review
    merge, then confirm).
  - A selection gets Set as cover and Split before selected (one media
    item), Move to another Event (the picker, single), and Remove from
    Event (confirmed).
  - These correct by media item. AssetsPage's `selectionActions` now get
    the selection as logical media, through `web/`'s
    `selectedLogicalMedia` (copied, with its test). Their menu entries
    can depend on it.
  - `browse.selectedItems()` now reads the selection signal, so views of
    the selected items follow it. The picker's count uses the reactive
    `selection()`.
  - App test: the second test in `Events.test.tsx`.
- **Faces corrections** (`people/FacesDialog.tsx`):
  - Review faces lists the person's faces as checkable crops, or "No
    crop" where none exists.
  - Set as cover takes one face; Move to another person goes through the
    person picker; Remove from this person is confirmed.
  - `PersonPicker` is shared by Merge people and Move faces, as in
    `web/`.
  - App test: the People test sets a cover and moves a face.
- **Next:** Phase 5's review against `web/`'s feature list, then Phase 6.

### Phase 6 — Music, Agent, notifications (music 31/4647, lumilio 49/4779, notifications 6/304)

- Music library: `DataTable`, with queue reordering on a `List` plus pan
  responders, since no component reorders rows.
- Player (`AudioPlayer`).
- Agent island and panel: `TextView` streaming, `RichEditor` composer, tool
  cards, and trust prompts.
- Notifications.
- Specs: `music`, `music-agent`, `agent-runtime`, `agent-trust`.

#### Progress, 2026-12-14

- **Music, first slice** (`src/features/music`):
  - `model.ts` is `web/`'s music model, copied with its tests.
  - `player.ts` is `web/`'s player provider as module state: one queue,
    one nsh `AudioPlayer` per track (web audio URL with the media token),
    and the Server playback sessions for a source (an album).
  - `PlayerDock` (region "Music player": the track, previous, play/pause,
    next, time, queue, Close player) is mounted once by the Shell, so
    sound and dock outlive the page.
  - `MusicPage` has Tracks, Albums and Artists; `MusicAlbumPage` has
    Play album and the album's tracks by number.
  - `nsh.json` grants `audio`. Without it, `AudioPlayer` throws
    `ERR_ACCESS_DENIED`; the dock now shows a player error.
  - App test: `app/Music.test.tsx`.
- **Breadcrumbs.** `src/lib/breadcrumbs.ts` is `web/`'s
  `useBreadcrumbs`: a page publishes its trail and the TopBar draws a
  `navigation` named Breadcrumb. The music spec follows its Music link.
- **The frozen `music.spec.ts` passes** (`spikes/nsh/e2e-music`).
  - The pinned Bandcamp files are stood in by tones ffmpeg writes on the
    Radxa with the same tags (two AAC remaster tracks over 190 s, one FLAC
    original). The Server imports their tags and the editions separate.
  - Parity change: nsh's web `AudioPlayer` plays through `new Audio()`,
    which is not in the document. The port's `page.locator("audio")` is
    therefore the newest `Audio` the page made, recorded by an init
    script. The spec's checks hold on it: playing without error, the src
    kept across the breadcrumb navigation, a new src after Next track,
    and paused with no src after Close player.
  - Open: the overview, playlists, artist and track pages, likes,
    ratings, lyrics, shuffle, repeat, volume, the saved queue, and now
    playing.
- **Model fixtures on the probe stack.** `spikes/nsh/fixtures.mjs` builds
  `fakeollama` and `fakelumen` from `server/tools` with Go on the Radxa
  and runs them on loopback ports when `PROBE_ML=1`. The probe manifest's
  `[lumen]` names fakelumen as the static node. Setup applies
  `web/e2e/support/seed.ts`'s Agent and ML settings.
  - `e2e-agentcheck` verified this: capabilities report the model
    `ready`, and `/api/v1/agent/chat` streams the fixture's plain answer.
- **Agent, first slice** (`src/features/agent`):
  - `stream.ts`: SSE over the session's streaming fetch, with `sseParser`
    and its test.
  - `store.ts`: one thread; send (with the viewer's asset as context),
    resume with confirm or cancel, stop by the exact run, and receipt
    reconciliation from the effect.
  - `TurnView`, the top bar `Island` (toggle, prompt, Stop) and its
    `IslandTrace`, and the `<aside>` `AgentPanel`.
  - The trace is in flow inside the `<header>`, so the bar grows. As an
    absolute overlay it sat under the page that follows the bar, and
    presses reached the page.
  - The viewer has "Ask Lumilio about this asset". While a modal viewer is
    open it shows the panel beside the photo; outside the modal the
    panel would be inert. The Shell's copy steps aside meanwhile
    (`viewerHostsPanel`).
  - App test: `app/Agent.test.tsx` (stream, fold, expand, panel
    follow-up; confirm, resume, receipt), passing in both engines.
- **The frozen `agent-runtime.spec.ts` passes, all 8 tests**
  (`spikes/nsh/e2e-agent`, `PROBE_ML=1`). They cover plain chat, viewer
  context reading OCR (with the cross-owner refusal), approved and
  rejected album mutations through resume, the stale duplicate
  confirmation, Stop, provider failure, and confirmation isolation.
  - Probe stand-ins: per-attempt users and Repositories (as
    `provisionWorkspace`), a generated JPEG, and the probe Server's log
    file for `e2eServerLogsSince`.
  - Parity changes (`pages/agent.page.ts`):
    - the prompt and follow-up are textboxes, because nsh's `Input` takes
      no role;
    - a receipt is read in the panel's polite live region instead of
      `role=status`, because nsh has no status role (longbridge/nsh has
      no issue for one).
- **Turn scope** (`agent-trust`):
  - The island's `/` picker (a listbox of Quick Actions) sets the turn's
    mode. The `@` picker (Mention: albums) adds mentions.
  - Both show as chips with Remove until sent. The request carries `mode`
    and `mentions`.
  - The panel shows each turn's scope as a group ("Scope sent to Lumilio
    Agent"), with a note for a mention the Server dropped.
  - While a confirmed action resumes, Confirm is gone and Stop shows.
  - The top bar's row grows (`min-h-12`) to hold the pickers in flow.
- **The frozen `agent-trust.spec.ts` passes** (same probe, same parity
  changes).
- **Music selection and playlists** (`music-agent`):
  - `MusicSelection` (music feature) is `web/`'s `MusicAgentResult`. It
    reads the ref in its thread and offers per-track checkboxes, move
    up/down, Audition, and Refine and Save playlist follow-ups with the
    selection attached (mode `curate`).
  - Turns keep the `widget_show` results. The confirmation wording is
    `web/`'s `confirmationCopy` ("Create “title” with N tracks?").
  - A committed receipt with a playlist links to it (Open playlist),
    through the navigator the Shell gives the Agent.
  - `MusicPlaylistPage` shows the title and entries, with Play all.
  - The panel scrolls its turns, and the island's expanded trace is no
    longer height-capped; capped or unscrolled, the page covered the
    buttons.
- **The frozen `music-agent.spec.ts` passes** (`spikes/nsh/e2e-agent`,
  `PROBE_ML=1`), with the music port's parity changes (tagged tones, and
  recorded `Audio` elements for `page.locator("audio")`) and the textbox
  prompt. **All four of Phase 6's frozen specs pass**: `music`,
  `music-agent`, `agent-runtime` and `agent-trust`.
- **Notifications** (`src/lib/notifications.ts`,
  `app/shell/MessageCenter.tsx`):
  - `web/`'s session list: every `toast` is also kept, newest first, at
    most 200.
  - The top bar's bell is labelled "Notifications, N unread" and opens a
    popover with the newest 20. It has Mark all as read and Clear all;
    closing it marks the shown ones read, and See all opens Processing.
  - App test: the Shared links test opens it after a revoke.
- **Toasts sit bottom-right**, as `web/`'s sonner default. The top-right
  stack covered the top bar's bell.
- (Since done, below: pins, `@` mentions of every kind, and the music
  pages and player. `web/` keeps no conversation history on the Server,
  so the panel keeps the session's turns in memory, as `web/` does.)
- **Artist page, shuffle, repeat, volume.**
  - `MusicArtistPage` (`/music/artists/:artistId`) shows the artist,
    their counts and tracks, Play and Shuffle (a Server query session of
    the artist), and Edit artist (a rename at the artist's revision).
  - `player.ts` gains `web/`'s rules: shuffle picks another available
    track at random; repeat cycles off → all (the queue wraps) → one
    (the track restarts on end); volume is 0–1, through nsh's
    `AudioPlayer` `volume` option and property.
  - The dock has Shuffle, Repeat, Mute/Unmute and a Volume slider.
  - Probe `e2e-music-artist` (its own run, since the frozen music spec
    counts every track):
    - the artist's tracks in the Server's order, playing;
    - mute and volume on the real `Audio` element;
    - repeat-all wrapping from the last track to the first;
    - the rename, as the Server keeps it.
    `e2e-music` still passes.
- **Track page** (`MusicTrackPage`, `/music/tracks/:trackId`, reached
  from each track row's Track details):
  - the track and Play; the details (album link, duration, format,
    designation, file); the artwork and Regenerate artwork;
  - Correct metadata: corrections saved as overrides at the track's
    revision, never written to the file; Reset (after confirming) drops
    them.
  - The artist probe also corrects a title, checks the Server's title
    and overrides, and resets it.
  - Its first build crashed the whole app. Setting the track re-rendered
    the form before its draft existed. The draft is now set first, and
    the form waits for both.
- **Every page scrolls.** No page except the walls (virtual lists), the
  Studio, the map and Settings had a scroll container. Long pages (100
  music tracks, a track's metadata form) could not reach their end; the
  probes had passed only because their content was short. The Shell
  now wraps every other page in a `Scroll`.
- **Open: a Dialog that stayed on screen.** Edit artist was mounted as
  `{editing() ? <Dialog open …/> : null}`. After its save (an `await`,
  then `editing.set(false)`), the dialog stayed in the Chromium
  document, with no error shown. The always-mounted form
  (`open={editing()}`) closes, so that is what `MusicArtistPage` uses.
  Other dialogs mount the same way and close after an `await` in their
  probes (storage, events, people merge, share), so the trigger is
  narrower. Repro: `e2e-music-artist` with the conditional form. No
  upstream issue matches (#5745 may be related). Find a minimal repro
  before filing.
  - Later finding (Studio export): a closing Dialog stays in the
    document for a moment (its exit) with its role and name. A dialog
    reopened at once is therefore briefly two. Probes wait for the old
    one to leave (`toHaveCount(0)`) before reopening. The artist case
    may be the same thing caught mid-exit.
  - A minimal fixture under `nsh test` (both engines) shows one dialog
    throughout, since it counts nsh's own tree, not the DOM.
- **Like and rating** on the track page (`web/`'s MusicLikeButton and
  MusicRating): the Asset's like and its zero to five stars, with Clear
  rating. After one changes, only the track is re-read, so an unsaved
  correction in the form is kept. The artist probe likes the track and
  rates it 4; the Server reports both.
- **Playlist editing** (`MusicPlaylistPage`):
  - the title and description, its entries (Unavailable when the audio is
    gone), Play all and Shuffle;
  - Edit playlist (title and description at the revision); Delete
    playlist (confirmed; the audio is kept), back to Music;
  - Remove entry; Move up/down. `web/` drags; each move here is one
    reorder at the revision, with `web/`'s "Move %{title} up/down"
    words.
  - The artist probe seeds a two-track playlist through the API, moves
    the second up, removes one, renames it and deletes it. The Server
    reports each change (404 after delete).
  - Observed (frozen Server, as `web/`): a track correction sends every
    field, the artist name too. After the artist was renamed, that
    re-links the track to an artist under the file's name.
- **Add to playlist** (`AddToPlaylistDialog`, from the track page; `web/`'s
  MusicPlaylistAction):
  - pick a playlist (an idempotent add at its revision), or Create
    playlist with a title and add the track there;
  - a playlist created before a failed add is reused on retry;
  - the idempotency key falls back where `crypto.randomUUID` is missing,
    as the uploads do.
  - The artist probe creates "Made here" from the track page; the Server
    lists that track in it.
- **Lyrics** (`LyricsEditor` on the track page, `web/`'s MusicLyrics
  editable): plain text or LRC, saved at the lyrics' revision. No lyrics
  yet is an empty text at revision 0. `lyrics.ts` (LRC parsing, the
  active line) is copied with its tests, for the now-playing view.
  - The track page's Correct metadata and Lyrics are named groups, since
    each has its own Save changes. The artist probe saves LRC lyrics,
    and the Server returns them.
- **Named groups on Server settings.** The health check interval and
  reverse geocoding each have a Reset. Once geocoding loaded, the
  settings probe's Reset was ambiguous (one failure in four gates). Each
  section is now a named group, and the probe scopes to it: three
  passing runs.
- **Full gate after Phase 8 and the music, Studio and crop work:** check,
  both engines, and all 22 probe runs passed. The one failure was this
  ambiguity.
- **Saved playback** (`playbackStorage.ts`, copied from `web/` with its
  tests; `player.ts` `keepPlayback`):
  - saves the queue, the track and its position, volume, repeat and
    shuffle per user (`lumilio:music:playback:v1:<id>`, nsh `Storage`)
    every 3 s and when the dock goes;
  - restores it paused at sign-in, and Play resumes at the saved
    position;
  - the dock, mounted once by the Shell, keeps it.
  - The artist probe reloads after a save. The dock returns on the same
    track, paused, with repeat on; Play plays.
- **Now playing** (`NowPlaying.tsx`, a right-hand sheet from the dock's
  Now playing; `web/`'s MusicNowPlaying, first slice):
  - the track's artwork, title and artist; Seek and the time;
  - the lyrics, fetched per track while open. Timed lines follow
    playback, the current one selected, and a line pressed seeks there.
    Plain lyrics show as text.
  - Not yet: its queue section (the dock's queue panel serves) and the
    artwork colour surface.
  - The artist probe plays the track with saved LRC and opens Now
    playing. Pressing "Second line" moves the audio past 5 s and marks
    that line selected.
- **Agent widgets and the Pinboard** (`agent/widgets/WidgetCard.tsx`,
  `agent/PinboardPage.tsx`; `web/`'s modules/widgets and flows/pins):
  - An asset result (`widget_show`) in a turn is a card over its ref, in
    one of four views: Cover, Mosaic, Stat, Timeline. It has a View
    switcher and Pin (`POST /agent/pins`, then a Pinboard link).
  - `/collections/pinboard` lists the pins as the same cards, over the
    pin. Rename and change view are PATCHes undone on failure; Remove
    hides the card and deletes after 5 s unless Undo.
  - `format.ts` is `web/`'s helpers, with tests.
  - Probe `e2e-agent/specs/pinboard.spec.ts` (ML stack): the fake model
    has no scenario that calls the Server's `show` tool. The probe adds
    the one `widget_show` side event that tool sends (its exact shape)
    for the ref `filter_assets` really made; the rest is the real
    Server's. Pin, then on the Pinboard: Stat, rename, Remove → Undo →
    Remove. The Server reports each step, ending with no pins. All 14
    `e2e-agent` probes pass.
  - Lesson, again: Pin's "Pinned" state was a ternary in the
    component's return, which nsh evaluates once. The pin was saved
    (200) but the UI never changed. The choice now sits in JSX.
    Seeding a signal from a prop in a component body is `untracked`.
- **`@` mentions of every kind, in the island and the panel.**
  - `mentionSources.ts` is `web/`'s person, album, pin, camera and lens
    sources, with cases ported as tests.
  - The candidates load once, the first time `@` opens: people, albums,
    pins (empty while the Agent is off) and the asset filter options.
  - The island's field became `PromptField`, the composer shared by
    island and panel (`web/`'s panel takes mentions too).
  - The Pinboard probe mentions the new pin from the panel. The chat
    request carries `{ type: "pin", id, label }`.
- **Map: photo markers and URL state** (Phase 5's leftover;
  `places/MapPage.tsx`, `scripts/gen-map-html.mjs`):
  - After each move the map posts its viewport. The page reads that
    box's photos (`/assets/map-points`, `web/`'s normalized bbox) and
    hands them in.
  - The map clusters them as thumbnails with a count (Supercluster): a
    cluster pressed zooms in, a photo pressed opens `/assets/<id>`.
  - The viewport stays in the URL (`lat`, `lng`, `zoom`, replace
    navigation), which also opens the map there.
  - Parity bug found: the frontend map fitted, and judged emptiness by,
    the named places (`/locations/places`). Those exist only with
    geocoding on, so with it off (the default) a map of located photos
    showed "No assets have a location yet". It now uses `web/`'s
    `/locations/clusters` (GPS groups).
  - Probe `e2e-map` (its own run): three photos with EXIF GPS (two in
    Kyoto, one in Lisbon), opened by URL over Kyoto. The cluster
    thumbnail reads 2, a press parts it and the URL follows, and a
    photo press opens that photo.
- **Full gate, 2026-12-15 (after lyrics, the saved queue, Now playing,
  the widgets and Pinboard, mentions and the map):** check, both
  engines, and all 23 probe runs passed on the Radxa:
  - the 19 directories, `e2e-map` among them;
  - `e2e-agent` with 14;
  - `e2e-boot`, `e2e-passkey` and `e2e-release`.
- **Feature docs, all features: done.**
  - All 14 `src/features/<name>/doc.ts` are in, in `web/`'s structure:
    `# Feature`, ownership paragraph, then exactly `## State`,
    `## Flows` (one Mermaid diagram) and `## Data`.
  - `scripts/docs.mjs` is docts on nsh (the frontend has no oxlint):
    every `{@link X}` and every code-like Mermaid node needs an
    `import type`. A bare node id is its label, so ids count; a labelled
    node takes a plain id.
  - `nsh check` type-checks the imports. A dead symbol fails with TS2305,
    proven by a deliberate bad import.
  - It renders `doc.md`, with each link pointing at its file.
    `frontend:check` runs `docs.mjs --check` (structure, links, and
    freshness).
- **Studio, first slice** (`src/features/studio`):
  - `scripts/gen-develop-wgsl.mjs` generates `developWgsl.ts` from the
    frozen develop shader, as S9 did.
  - `developConfig.ts` holds `web/`'s slider ranges and the uniform
    mapping.
  - `StudioPage` (`/studio?assetId=`) has the develop `ShaderEffect`
    preview over the large thumbnail, the Light, Color and Detail
    sliders with readouts, rotation and flips, Reset all, and a "before"
    view showing the photo itself. The viewer's Edit opens it.
  - Two fixes: the effect needs its own size (S9), and Studio refreshes
    the media token itself, because it may be the first page opened.
    Without the token its media URLs failed and the preview was empty.
  - App test: `app/Studio.test.tsx` (Edit opens Studio; a dragged slider
    changes the readout; Reset all; rotation).
  - Probe `spikes/nsh/e2e-studio` checks it on the packaged site against
    the frozen Server: the preview shows an uploaded photo (mean
    brightness 96), raising Exposure brightens it (133), and Reset all
    restores it within 2. In Chromium app tests images load outside the
    network stubs, so pixels are the probe's.
  - **Save** writes `web/`'s version 1 sidecar (`PUT
    /assets/{id}/sidecar`, develop only for now), and opening Studio
    loads it. The probe saves, checks the stored exposure through the
    API, and reloads: Save is disabled again and the preview is still
    brightened.
  - **Export** goes through a second host Worker, built like the BLAKE3
    one: `scripts/build-host.mjs` inlines the frozen `studio-wasm`
    wasm-bindgen glue and module from `web/src/wasm/studio`.
    - The host's `studio.export` fetches the original (media token URL),
      turns and flips it on an `OffscreenCanvas`, and develops it with
      `process_rgba`, `web/`'s CPU develop. It then encodes a JPEG and
      saves it. Nothing runs on the page thread.
    - An nsh ext was not used: on the web it has no threads (nsh-core's
      `blocking` and `background` are not in wasm32).
    - Port: `platform/download.ts` `exportDeveloped`; the capability is
      granted in `nsh.json`.
    - Golden check in the probe: the export of the brightened photo (full
      800×600) has mean 132.83 against the GPU preview's 132.86.
  - **Crop** uses `web/`'s `cropMath.ts`, copied with its tests (3
    `toBeCloseTo` checks rewritten as absolute differences, which nsh/test
    lacks).
    - The aspect presets and Reset crop set a centered box in source
      pixels, stored in the sidecar's `adjustments.crop`.
    - The preview clips the photo to the box inside the effect's child.
    - The export Worker crops the source before turning it, as `web/`'s
      `applyGeometry` does.
    - The probe exports a 1:1 crop of the 800×600 photo and gets
      600×600.
  - **Undo** is `web/`'s history: every edit keeps the state before it
    (at most 50). The Undo button and Mod+Z return to it. Tested in the
    Studio app test.
    - At first, adding Undo crowded the panel's header row: Save was
      pushed off-screen at 1280 px, and the heading wrapped one letter
      per line. The app test passed; only the packaged-site probe caught
      it, when Save could not be pressed. The actions now wrap under the
      heading.
  - Open: dragging the crop box, frames, text, the export dialog
    (formats, sizes, metadata), and the 60 fps check on a GPU host.
- **Frozen specs, 2026-12-14:**
  - `capabilities.spec.ts` passes unchanged (`spikes/nsh/e2e-ported`):
    the packaged site is cross-origin isolated.
  - `browse.spec.ts` holds only two `test.fixme` placeholders, so there
    is nothing to run. Its album bulk-remove path is covered by
    `app/Albums.test.tsx`.
  - **`people-merge.spec.ts` passes** (`spikes/nsh/e2e-agent`,
    `PROBE_ML=1`): fakelumen replays the recorded face recognition, the
    portraits cluster into two people, and the person page's header
    merges them. The probe needs the pinned portraits:
    `spikes/nsh/fetch-assets.mjs` fetches pinned assets over HTTPS (the
    Radxa has no git-lfs and system packages are off-limits). It checks
    `assets.json` against `assets.lock.json`'s `manifestSha256` and each
    file against its catalogued SHA-256, into the cache layout
    `web/e2e/support/assets.ts` reads.
  - Parity change: the picker's search field is a textbox. nsh renders
    no `type=search` input, so there is no `searchbox` role, and
    longbridge/nsh has no issue for one.
  - **`video-semantic-regression.spec.ts` passes** (`e2e-agent`,
    `PROBE_ML=1`, the pinned `e2e` videos fetched the same way). It
    covers photo and video semantic indexing with fakelumen, searching
    "ocean waves" from the top bar, opening the matched video at its best
    moment, and ingest and playback with ML disabled.
    - For it, opening a search match carries its `bestTsMs` as `?t_ms=`,
      as `web/`'s `openViewer` does, and the viewer seeks the video there
      on `onLoad`. Closing drops `t_ms`.
    - The player is a region named "Video Player - <file>" (`web/`'s
      vidstack name), through a new `assets.mediaViewer.videoPlayer`
      string, en and zh.
    - Parity change: the top bar's search field is a textbox, as in
      `people-merge`.
- **Every frozen `web/e2e` spec now has a passing port on the Radxa,**
  except `browse.spec.ts`, which holds only `test.fixme` placeholders.
  - **Probe stack:** `capabilities`, `login`, `auth-session`,
    `auth-totp-bootstrap`, `language-switch`, `trash`, `upload`, `scan`,
    `storage-admin`, `backup-recovery`, `storage-recovery`,
    `share-links`, `events`, `release-smoke` and `music`.
  - **ML probe stack:** `agent-runtime`, `agent-trust`, `music-agent`,
    `people-merge` and `video-semantic-regression`.
- `develop-core`, a Rust crate with its own golden tests, replaces
  `studio-wasm` when `wasm/` moves into `crates/` (cutover).
- **The crop box, dragged** (`studio/CropOverlay.tsx`, `web/`'s
  CropOverlay):
  - The Crop toggle shows the whole photo under the box, with the
    outside dimmed (`bg-scrim`). Dragging inside moves the box; any of
    its eight handles resizes it, free or held to the chosen aspect
    (`cropMath`).
  - The box follows the pointer live and commits once on release, so one
    drag is one Undo.
  - Drags use nsh's `PanResponder` (React Native's: `dx`/`dy`). A `View`
    has only `onPanStart`/`onPanEnd`, with no move event.
  - It works in the unrotated photo, as the preview rotates the clipped
    photo afterwards.
  - `e2e-studio` drags the bottom-right handle 200 × 150 display px on
    the 800 × 600 photo; the export is 550 × 413, as computed. One Undo
    returns the whole photo.
- **The export dialog** (`studio/ExportDialog.tsx`, `web/`'s
  StudioExportDialog over the shared PhotoExportDialog):
  - format (JPEG, PNG, WebP), quality (not for PNG), size (the maximum, a
    percent, or a long edge), and the file name;
  - the output's pixel size, shown as the settings change;
  - the controls lock while it runs, and a failure is kept inside.
  - `src/lib/photoExport/model.ts` is `web/`'s photo-export model,
    copied with its tests.
  - The host worker takes the type, the quality and `maxEdge` (the long
    edge after the crop).
  - `e2e-studio` routes every export through the dialog. It adds a PNG at
    a 400 px long edge: PNG bytes, a `-lumilio.png` name, 400 × 300.
  - Not yet: the source metadata `web/` carries into JPEG and WebP.
- **Text layers, first slice** (`studio/TextLayers.tsx`; `web/`'s
  TextPanel and TextOverlay):
  - `layers.ts` is `web/`'s layer model, copied with its 11 tests.
    Positions and sizes are fractions of the edited image, so preview
    and export agree.
  - The panel adds a layer and edits its text, size, colour, alignment,
    case and position, or removes it; a layer is dragged on the preview
    (`PanResponder`).
  - The overlay sits outside the photo's rotation and flips, over the
    turned crop, as the export draws it.
  - Layers are saved in the sidecar's `layers`, read back with
    `normalizeLayers`, and count as unsaved changes. They are in Undo:
    each history entry is the develop and the layers; a panel change is
    one step, and a drag is one step taken when it starts.
  - The host worker draws them after the develop (`web/`'s
    drawTextLayer: font, tracking, alignment, line height, rotation,
    opacity, solid fill, shadow). Stroke and background are not drawn
    yet.
  - Contract 6 is narrowly exempted for image content colours. A file
    declaring "content colours (contract 6)" in its first lines skips
    only the raw-colour rule, as `layers.ts` (`web/`'s defaults) and the
    text panel's colour choices need.
  - `e2e-studio` adds "LUMILIO": the overlay shows it, the sidecar holds
    `text:LUMILIO`, and the export has 329 white text pixels on the grey
    gradient. Undo then restores "Your text", and a second Undo removes
    the layer.
- **Text styling.**
  - The panel adds Rotation, Opacity, Shadow and Outline (`web/`'s
    panel has no background toggle; a background block comes from frame
    presets and is drawn when present).
  - The preview rotates, fades and shows the background block. nsh's
    Text draws no shadow or outline, so those show only in the export.
  - The worker draws the outline under the fill (twice as wide, since a
    stroke straddles the path), plus the shadow and the background
    block. `web/` merges stroke and fill on a scratch canvas before the
    shadow; here the shadow falls from each pass.
  - `e2e-studio` turns the outline on: the export has 309 white glyph
    pixels and 308 black outline pixels (the photo's darkest grey is
    0x30). Undo steps back through the outline, the text and the layer.
  - The Studio's side panel now scrolls: the page is exempt from the
    Shell's scroll (its preview fills the height), and the panel had
    outgrown the window. The probe found it.
- **Export metadata, JPEG** (`host/src/studio-worker.js`; `web/`'s
  preserveExif without ExifTool):
  - the original's EXIF segment is carried onto a JPEG export with
    `web/`'s two corrections: Orientation 1 (the turn is in the pixels)
    and the pixel dimensions set to the export's;
  - the embedded thumbnail (IFD1) is dropped, since it would still show
    the unedited photo;
  - this carries every tag, not only `web/`'s allowlist; PNG goes
    without;
  - WebP carries it too, as in `web/`: an `EXIF` chunk (the TIFF data)
    with the extended header the format needs (VP8X with the EXIF flag
    and the canvas size; added to a simple VP8/VP8L file, or flagged on
    an extended one), with the RIFF size updated;
  - the dialog shows `web/`'s metadata note for JPEG and WebP, and its
    PNG note for PNG.
  - `e2e-studio`'s photo now has EXIF GPS (the e2e-events writer). The
    JPEG export carries the segment, its IFD0 still points at the GPS
    IFD, no thumbnail IFD follows, and it decodes. A WebP export has
    VP8X with the EXIF flag and an EXIF chunk pointing at the GPS IFD,
    and decodes at 400 × 300.
- **Full gate, 2026-12-15, later (after text layers, the outline, Undo,
  JPEG metadata, the docs and the Studio panel's scroll):** check (with
  `docs.mjs --check`), both engines, and all 23 probe runs passed on the
  Radxa.
- **Fonts (owner decided, 2026-12-15).** nsh has
  `registerFont(source: string | Uint8Array)`, and the host can load the
  same faces with `FontFace` for the export worker. Owner decision: keep
  all seven families from `web/` (including `Noto Sans SC`) with no
  trimming, bundled as Studio-lazy assets.
- **Weight, italic, letter spacing, line height** on text layers
  (`web/`'s TextPanel fields). The preview applies them (`letterSpacing`
  in px). The export already drew them; until `web/`'s fonts are
  bundled they use the default face.
  - `e2e-studio` picks weight 800, and the sidecar keeps
    `LUMILIO:800:outline`. The export's white glyph pixels rise from 309
    to 555, the bolder face. Undo steps back through the weight first.
- **Frames, first slice: the border** (`studio/FramePanel.tsx`;
  `web/`'s Frame tab and CanvasControls):
  - `canvasSpec.ts` is `web/`'s canvas model, copied with its 12 tests,
    plus a `backgroundColor` helper for the flat preview.
  - The panel sets the border width and extra at the bottom (fractions
    of the photo's short edge, as `web/`'s), a solid colour, and Reset
    border.
  - The preview fits the framed output into 640 × 480, draws the frame
    behind the photo, and offsets the photo by half the border
    difference; text sits over the framed output.
  - The frame is in the sidecar's `canvas`, in Undo (one step per
    change, as the sliders' are) and in the unsaved state.
  - The worker composes the developed photo inside the border (solid,
    gradient or frosted) before the text.
  - The export dialog shows the framed size. Its long edge is turned
    back into the photo's, because the worker scales the photo before
    framing.
  - `e2e-studio`: a 0.05 white border, saved as the sidecar's pad and
    exported at a 400 px long edge, gives exactly 400 × 307 (the photo
    372 × 279 in a 14 px border), with a white corner. Ten Undos remove
    it.
  - Then the rest of CanvasControls:
    - the background (solid, a gradient with from, to and angle, or
      frosted with blur and brightness);
    - the outer and photo corners, and the vignette;
    - the worker draws them in `web/`'s order: background → photo (inner
      radius) → vignette (radial multiply) → outer corners (cleared to
      transparent).
  - The preview shows the corners and a flat background; the vignette,
    the gradient and the frosting show in the export.
  - A choice made before any border is kept, and an inactive frame saves
    as null.
  - `e2e-studio` adds outer corners and a 0.5 vignette. The WebP's
    corner alpha is 0, and the white border's top middle reads 210 (the
    maths says about 209). Reset border clears the frame in one step,
    and Undo brings it back.
  - Not yet: the scrim, the presets (`web/`'s templates, which need the
    fonts), and logos.
- **Full gate, 2026-12-15, after WebP metadata, text weights and the
  frame:** check, both engines, and all 23 probe runs passed on the
  Radxa.
- **Search leftovers (Phase 3): ⌘K and Similar.**
  - ⌘K / Ctrl+K focuses the top bar's search (`web/`'s TopSearch),
    turning the Agent's island off first. `SearchField` takes an input
    ref. The wall probe presses it, and the search field is focused.
  - `?similar=<id>` is a search by that asset (`web/`'s useAssetsSearch:
    `similar_to_asset_id` replaces the text and its enhancement), with
    the best-matches layout as for text.
  - The viewer's Similar (`viewer/SimilarRail.tsx`, `web/`'s
    AssetSimilarRail) shows up to eight hits from the page's
    `result_items`. A hit opens `/assets/<hit>?similar=<id>`; See all
    opens the similar wall.
  - Probe `e2e-agent/specs/similar.spec.ts` (ML stack; fakelumen embeds
    three uploaded photos): the rail lists the Server's neighbours, a
    hit opens with the query kept, and See all opens the similar wall,
    which searches and shows them. Two probe lessons:
    - an upload's batch receipt carries no asset id (look it up by
      filename);
    - nsh's requests stream their bodies, so Playwright's `postData()` is
      empty; check the request and its result instead.
  - Search by image (`web/`'s visualSearch and AssetBrowser):
    - the header's "Search by image…" picks a picture (`pickFiles`, the
      host keeps the file);
    - the browse posts it to `/assets/search/by-image` as a form through
      the host's multipart sender (`uploadForm`, as uploads go), with
      the filter, page and viewer time zone;
    - the picture is page state, not in the URL, as in `web/`; a typed
      query or a similar search replaces it, and its chip names it.
    - The similar probe picks one of its pictures through the browser's
      file chooser. The by-image request answers 200, the chip and the
      results show, and removing the chip returns to the list.
- **The viewer's info panel, finished but for the mini-map and species**
  (`viewer/InfoExtras.tsx`; `web/`'s PhotoInfoView and
  FullScreenBasicInfo):
  - the place: the location cluster at the photo's geohash (`web/`'s
    useAssetLocationCluster; `lib/geohash.ts` copied with its tests);
  - a photo's stored OCR text, with its region count and Copy;
  - View EXIF, the original's raw EXIF in a dialog (`web/`'s
    ExifDataDisplay rules).
  - Each part is mounted per asset.
  - The map probe opens a located photo's info: the Place row and the
    OCR section show, and View EXIF lists the GPS fields the photo was
    written with.
- **The viewer's More actions** (`viewer/ViewerMoreDialogs.tsx`;
  `web/`'s AssetViewerActions and RetryProcessingDialog): Share (the
  share dialog, one asset), Add to album (an album picked from the
  list), View original (outside the app, with the media token), Retry
  Processing (the stages this type supports, by category, or a forced
  full retry), then Move to trash.
  - The retry stage names are `web/`'s English defaults
    (`config/retryTasks.ts`), never in its catalog. They are in
    `locales.own.json` with Chinese.
  - The map probe retries Thumbnail Generation: the reprocess call
    answers and the confirmation shows. It then adds the photo to an
    album whose cover is another photo; the Server lists it there
    afterwards, and not before.
- **The field guide** (`viewer/fieldGuide.ts` copied with its tests;
  `InfoExtras.tsx` `FieldGuide`; `web/`'s AssetFieldGuide and
  SpeciesReferenceTrigger):
  - BioCLIP's best three species with score bars and the first one's
    taxonomy, shown only while there is something to say;
  - each species opens its reference (iNaturalist and Wikipedia, fetched
    when opened, links opened outside the app).
  - App test (both engines): the viewer's info shows a stubbed photo's
    OCR lines, then its species (Barasingha, 0.94, Cervidae). Reference
    asks by scientific name and shows the summary.
  - No mini-map: an earlier note listed one, but `web/`'s viewer has
    none.
- **Stacks open in the viewer** (`assets/stack.ts`; `web/`'s
  StackCarouselOverlay, useStackCarouselAssets and ViewerFilmstrip):
  - the wall's stack badge is a button;
  - the stack's members are read in their positions (`/assets/{id}/stack`,
    each member's asset in parallel, the cover reused, failures and
    duplicates dropped);
  - they open in the same viewer over a fixed list (`fixedBrowse`: the
    parts of `Browse` the viewer reads), with a filmstrip under the
    photo, outside its pan gestures.
  - App test (both engines): the badge opens three members in position
    order (1 of 3), and the filmstrip moves to the third (3 of 3).
  - Found on the way: the viewer counts pages as
    `rows() && loadedCount`, so a fixed list's version must start at 1.
    At 0 the viewer saw no pages, drew nothing, and snapped back to the
    first.
- **Full gate after search, the info panel, More actions and stacks:**
  everything passed except `people-merge`. The new "Search by image…"
  button had crowded a person page's header, squeezing its text into a
  one-letter column and hiding the edit menu. Like `web/`'s
  searchEnabled, the button is now only on the main wall (not a person,
  album, event, place, scoped wall or the Trash). All 15 `e2e-agent`
  probes pass again.
- **The wall's quiet date hint** (`web/`'s ScrollDateHint): the month the
  wall shows, at its right edge only while scrolling (gone 700 ms after the
  last move), placed by how far down. The wall test now sees it appear on
  a scroll and go once scrolling stops (both engines).
- **The filter's location section** (`web/`'s LocationSection): the box's
  four edges, and Pick on map, which builds the box from a centre and a
  radius in km (`centerToBBox`); Clear empties it.
  - The filter popover outgrew the window and did not scroll, so the
    sections below Date were out of reach. The sections now scroll, and
    Reset and Apply stay fixed below them.
  - Probe (`e2e-map`): a 5 km box around Kyoto, applied, puts `bbox` in
    the URL and leaves the two Kyoto photos on the wall, not Lisbon's.
  - Not here: Use current location (needs a geolocation port) and a
    calendar for the dates.
- Phase 3 has no open items left.
- **Utilities' Edited and Insights** (moved from Phase 5 to Phases 7 and
  8, and not done until now). Utilities linked both routes, but neither
  page existed.
  - Edited (`collections/utilities/EditedPage.tsx`,
    `studio/recentEdits.ts`): `web/`'s list of the last 12 assets opened
    or saved in Studio, on nsh's Storage under `web/`'s key. It shows
    cover tiles that reopen Studio, plus Clear list, confirmed.
    Utilities now shows its count, not a dash.
  - Insights (`collections/insights/`): `web/`'s four sections (focal
    lengths, bodies and lenses, hours, years). Each row has a neutral
    bar scaled to its section's largest value, plus its count. The
    sections follow the Repository scope, whose select shows only with
    more than one Repository. A year is its days summed, and one failed
    year fails the section.
  - Tests: `recentEdits.test.ts` and `insights.test.ts` (the rows).
    Studio's app test then sees Utilities count 1 asset and Edited list
    it and clear it. A Collections app test checks every section and a
    year's sum (both engines).
  - Probes against the frozen Server:
    - `e2e-studio`: Edited lists the photo opened in Studio and reopens
      it.
    - `e2e-map`: Insights' Years shows the three 2025 photos, and no
      section fails.
  - One `e2e-map` run timed out with no artifacts kept. The next four
    runs passed.
- **Full gate after stacks, the date hint, the location filter, Edited and
  Insights:** check, both test engines, the package, and all 23 probe runs
  (including `e2e-agent`'s 15 and the three fresh-Server probes) passed on
  the Radxa.
- **The viewer's delete preview** (`viewer/ViewerMoreDialogs.tsx`
  `TrashDialog`, `web/`'s AssetDeleteImpact). Move to Trash confirms over
  `POST /assets/delete-impact`: the assets, files and size, the
  Repositories, and the retention days.
  - Confirm waits for the preview. A failed preview offers Retry.
  - A failed delete stays in the dialog as an alert, as `web/`'s viewer
    test expects. Before, it closed the dialog with a toast.
  - App test (both engines): the preview's figures and request, a
    failure kept in the dialog, then a second confirm trashes the photo.
  - Probe (`e2e-map`, frozen Server): the preview's retention sentence
    and one file, then Lisbon leaves the wall.
- **Tags sort; folders open in place** (Phase 5 leftovers):
  - Tags: the Tag and Assets headers sort, as in `web/`'s TagsFlow. A
    second press reverses the order, and equal counts sort by name.
    - Names compare with `localeCompare`. `web/`'s `Intl.Collator` is
      missing on QuickJS, and the gate refuses it (contract 5).
    - nsh has no `aria-sort`, so the direction shows only as the
      header's arrow.
  - Folders: each row's chevron ("Show/Hide subfolders of …", marked
    expanded) opens its subfolders under it, indented. They load only
    when opened, as in `web/`'s FolderNode and FolderBranch, with
    loading, "No subfolders." and a Retry on failure.
  - The Collections app test (both engines) checks both: the order after
    each header press, and 2025 opening to Trip, Trip with no
    subfolders, and closing.
- **The People index, completed** (`web/`'s PeopleFlow):
  - With nobody recognised and `/capabilities`' face_recognition task
    explicitly unavailable, the page says "People are not available". It
    is not an error, and it links to Processing.
  - It follows the Repository scope (its select shows with more than
    one Repository).
  - It shows the total beside the title, and loads 24 at a time with
    Load more. Like `web/`, it re-asks for the first `limit` each time.
  - App tests (both engines): the unavailable state, with no alert, and
    its link to Processing; "No people yet" when the capability works;
    and paging, where 24 are shown, then 30 after Load more, from
    requests for 0+24 and 0+48.
- **Parity audit, 2026-12-15: pinned routes with no page.** Every route
  in `app/router/paths.ts` was checked against Shell and App. These fall
  to "other" and draw nothing:
  - `/lumen` (Lumen Intelligence). The sidebar links to it for admins.
    Done later (see below).
  - `/register`, which `web/`'s sign-in links to as "Create an account".
    Done later.
  - `/storage/:repositoryId/missing`, `web/`'s Missing view. Done later.
  - `web/`'s legacy redirects: `/collections`, `/lumilio`,
    `/server-monitor`, `/bootstrap/register`, `/upload` (opens the upload
    dialog) and `/password-change-required` (here the change is a
    sign-in step, so a bare visit goes to sign-in).

  The storage page still lacks most of `web/`'s row commands: Cancel
  scan, Scan history, Details (the inspector), Remove missing items,
  Empty trash, Detect stacks, Detect duplicates, Rebuild location, Cloud
  sources, Review missing and native Reconnect. It also lacks capacity,
  the activity log, attention notices, Remove Storage Location, and
  native host actions. These, the inventory's preserved items, and the
  public lightbox and share sources are the open parity items.
- **Legacy redirects** (`app/router/legacy.ts`, `web/`'s legacyRedirects):
  - `/collections` goes to Albums and `/lumilio` to the Pinboard, both
    keeping their query.
  - `/server-monitor` goes to `/lumen` for `?tab=ml|capabilities`, and
    to Processing otherwise.
  - `/upload` opens the upload dialog on the wall.
  - Signed in, `/bootstrap`, `/bootstrap/register` and
    `/password-change-required` go home.
  - Tests: `legacy.test.ts`, and the `e2e-wall` probe
    `legacy-redirects.spec.ts` on the packaged site.
  - Found on the way: `frontend:package` writes the bundle before its
    strict check fails on a warning (here an unknown class). A run that
    greps only for "packaged" probes a build that failed. Match "warn"
    and "Failed" too.
- **The Missing view and the storage row's commands:**
  - `/storage/:repositoryId/missing` is AssetsPage with
    `lifecycle: "missing"`, `web/`'s LifecycleAssetsFlow for that state.
    It holds every kind of asset that is missing in the Repository,
    with `web/`'s note and empty state. Remove missing items works on
    the selection or, from the header, the whole view, confirmed with
    the count. No files are deleted.
  - A storage row's one visible action is `web/`'s RepositoryRowAction:
    Cancel scan while scanning, Review missing when files are missing,
    otherwise Scan now. Scan now's toast says it is queued, or that it
    joined a scan already running.
  - The row menu is `web/`'s RepositoryMenuItems:
    - Scan now, or Cancel scan (the latest scan, if it still runs);
    - Remove missing items and Empty trash for the whole Repository,
      each confirmed with the Repository named;
    - Detect stacks, Detect duplicates and Rebuild location, each
      reporting in a toast;
    - Recovery inventory;
    - Rename, which shows only when the Server allows it;
    - Cloud sources (Settings → Cloud import);
    - Remove, which shows only when the Server allows it.
  - The lifecycle calls live in the storage API. Assets already imports
    repositories, so importing assets' commands from repositories
    would make a feature cycle.
  - App test (both engines): Review missing opens the view and removes
    the Repository's missing items. Detect stacks, Rebuild location and
    Empty trash send their requests. The first Storage test now scans
    from the row's own button. `e2e-scan`, `e2e-storage`,
    `e2e-recovery` and `e2e-trash` pass again on the frozen Server.
  - Scan history (`ScanHistoryDialog.tsx`, `web/`'s
    VerificationHistoryModal and scanCopy): the Repository's scans,
    newest first and selected, each with its status and time. A
    selected run is read again for its facts: status, mode, start,
    finish, seen, new, changed, read errors and operation.
  - Details (`DetailsDialog.tsx`, `web/`'s RepositoryInspector):
    storage, filesystem, capacity, state, assets and scan. Trash and
    recovery figures show only when they are not zero. Each withheld
    action is explained in the refused command's own words. The mount
    point and `/storage/diagnostics`' identity follow (mount, effective
    identity, case behaviour, marker, lock holder).
  - Tests: the Storage app test (both engines) selects an older scan
    and sees its mode and operation. It also opens Details and sees the
    marker and the case behaviour, with no zero Trash figure. The
    `e2e-map` probe opens both for the frozen Server's Primary
    Repository without a failure, and Details shows its marker identity
    and filesystem.
- **The storage page's status, attention and maintenance:**
  - `storageStatus.ts` is a copy of `web/`'s, reading the raw
    diagnostics DTO (`target_type`). Above the tables, the status
    sentence names the first problem in bold, then the rest, then that
    all storage is reachable. It adds the free space only when every
    reachable Location was measured, counting shared storage once.
    `storageStatus.test.ts` covers the facts and the summary.
  - The "Checked …" caption is a clock time. `web/`'s relative time
    needs `Intl.RelativeTimeFormat`, which the frontend does not use
    anywhere yet.
  - The Attention group ("Needs attention", `web/`'s attentionCopy)
    lists unreachable Locations, offline Repositories and those needing
    attention, each with its one action (Review recovery or Details).
    Repositories with missing files get Review missing.
  - The page's More menu adds Download support bundle, and Maintenance
    with Rebuild events and Rebuild people.
  - The Storage app test (both engines) checks the sentence, the
    Attention row and both rebuild requests. The `e2e-map` probe saves
    the support bundle as JSON from the frozen Server.
- **Dialogs scroll** (`lumilio-ui` Dialog): the dialog is capped at the
  window's height, and a body taller than that scrolls between the
  title and the footer. Before, the Primary Repository's Details ran
  off the bottom of a 720-pixel window with Close out of reach. A
  screenshot on the probe shows the body scrolling and Close at the
  bottom.
- Still open on the storage page: the activity log, Remove Storage
  Location, and native host actions (Reconnect, Authorize Storage
  Location, reveal).
- **Full gate after the storage work:** check, headless, the package and
  all 23 probe runs passed. Chromium failed one test: the album cover
  picker. The Dialog's new scrolling body held the wall (a virtual list
  that scrolls itself), and a press on a tile no longer picked it. The ui
  Dialog now takes `scrollBody={false}`, used by the three dialogs that
  hold a wall: the album cover, an Event's Add assets, and Account's
  avatar. Albums, Events and Account pass in Chromium again.
- **Lumen Intelligence** (`/lumen`, admins; `monitor/lumen/`, `web/`'s
  LumenIntelligencePage):
  - `web/`'s map layers are never served (`useLumenMap` is always
    "unavailable"), so the map engine is not ported. The map says it
    is not available yet, and the subject search and commands are
    disabled.
  - The docked panel is `web/`'s LumenSummaryPanel:
    - Needs attention, for unavailable or incompatible nodes and
      degraded discovery;
    - Understood, each capability's coverage, with Reindex and "No
      connected node provides this.";
    - Nodes.
  - The foot's sentence comes from `lumenStatus`, copied with its 7
    tests. Coverage is polled every 15 s and the nodes every 5 s; a
    failed poll keeps the last facts.
  - The Reindex dialog reads only the missing assets, unless "every
    asset" is checked. It names the capabilities the settings turn off.
  - App test (both engines): the sentence, an unavailable node, OCR
    with no node providing it, and both reindex requests with the
    turned-off notice.
  - `e2e-map` probe (frozen Server): a true sentence for its two
    photos, coverage read, and the map's label. A Lumen node turned out
    to be discoverable on the probe network, so the probe accepts
    whichever true sentence the facts give.
- **Studio fonts** (owner decision, 2026-12-15: all seven families):
  - `fonts.ts` is a copy of `web/`'s font model. `fontFaces.ts` holds
    `web/`'s 27 faces from the same `@fontsource` 5.3.0 packages,
    pinned in `frontend/package.json`.
  - The faces are `?url` imports, so each is an app file loaded only by
    `registerFont` when Studio opens. A plain `.woff2` import would
    register before the first frame. A `?url` import must be a relative
    path, so it points into `node_modules`.
  - The Text panel gains Font (the seven families), weights from the
    family, and Italic only where the family has it.
  - The preview and the export both resolve the family and weight as
    `web/` does: Han text in Noto Sans SC, a weight snapped to a
    shipped face. The export worker adds the faces its layers name to
    its own font set. The host turns the `asset:/` URL into the served
    file.
  - The package grows from 8.6 to 12.3 MB.
  - `fonts.test.ts`: every claimed weight has a face, and the snapping
    and Han rules hold.
  - `e2e-studio` (packaged site): no font is requested before Studio,
    and all 27 come from the app's origin. The preview's computed
    family is Plus Jakarta Sans, then Playfair Display after a change,
    and Noto Sans SC for 海滩.
- **S9 at 60 Hz on the N100** (`spikes/nsh/gpu-renderer.mjs`, and
  `studio.mjs` / `studio-webgl.mjs` now take `CHROME_ARGS`):
  - `/dev/dri/renderD128` is open to the compute account, and Mesa's
    iris and Vulkan drivers are installed. Playwright's default launch
    renders on SwiftShader. `--use-angle=gl-egl` gives "ANGLE (Intel,
    Mesa Intel(R) Graphics (ADL-N), OpenGL ES 3.2)", and
    `--use-angle=vulkan --enable-features=Vulkan` gives Mesa's Intel
    Vulkan 1.4 driver; both also need `--ignore-gpu-blocklist
    --enable-gpu`. `--use-gl=egl` stays on SwiftShader.
  - The develop ShaderEffect, 60 exposure changes at 640×480:

    | Renderer | p50 | p95 | max |
    |---|---|---|---|
    | SwiftShader | 16.7 ms | 100 ms | 133 ms |
    | N100, ANGLE GL ES | 16.7 ms | 16.7 ms | 16.8 ms |
    | N100, ANGLE Vulkan | 16.7 ms | 16.7 ms | 16.8 ms |

    `web/`'s raw-WebGL2 develop on the iGPU is p95 16.8 ms on both
    backends (max 33.3 ms once, on Vulkan), so the rewrite is at least
    as smooth. Correctness on the GPU is MAE 0.002, max 1 of 255, for
    the edit and the strong presets.
  - S9's 60 Hz criterion is met; Studio's soft fallback (a Rust-rendered
    preview) is not needed.
- **Full gate after Lumen and the fonts:** check, both engines, the
  package (12.3 MB) and 21 of the 23 probe runs passed.
  - Two probes failed once: `music-artist` and the Agent run's
    `video-semantic-regression`. Both passed when rerun alone, and
    `music-artist` passed three more times.
  - The whole run was slower than usual (e.g. `e2e-recovery` 1.1 min,
    up from 57 s), so these are recorded as load flakes to watch, not
    fixed.
- **`/register`** (`auth/register/RegisterScreen.tsx`, `web/`'s
  RegisterPage over useRegistrationFlow):
  - The sign-in screen's "New to Lumilio Photos? Create an account"
    opens it.
  - A username and matching passwords create the account and sign in
    (`/auth/register/start`). Then come TOTP setup (QR code and key),
    a passkey when the browser and Server offer one, and the recovery
    codes. Skip for now on TOTP opens the library.
  - It reuses first-run setup's calls (`bootstrap/flow.ts`).
  - App start leaves a signed-out `/register` where it is. A signed-in
    visit goes home.
  - Like `web/`, its username field reads "Admin username": one key is
    shared with first-run setup. Parity keeps it; renaming the term is
    a terminology-registry change for the owner.
  - App test (both engines): mismatched passwords are refused before
    any request, then the account is registered (the username
    lower-cased), TOTP setup is offered, and Skip opens the library.
  - Probe `e2e-wall/specs/register.spec.ts` (frozen Server): a new
    user registers through the UI, sees the Server's QR code, skips,
    and lands in the library under their name.
- **Storage Activity** (`storage/ActivityLog.tsx`, `activityCopy.ts`
  converted mechanically from `web/`'s): the Storage page's Activity
  section shows `/storage/audit` as sentences, named from the view
  while the object is registered. The newest 8 show first, with Show
  all, and failed or refused actions are marked. The Storage app test
  (both engines) sees "Created the Repository Family." and a refusal.
- **Finding, fixed in three places, now a gate rule.** A component that
  returns `cond() ? a : b` at the top of its body never changes,
  because the body runs once (the PinButton bug of Phase 6).
  ActivityLog stayed on its spinner, and the same shape was in the
  storage Attention group and in the viewer's PlaceName and FieldGuide.
  All four now choose inside JSX. `gate.mjs lint` rejects a `.tsx` line
  `return x() ? (`/`null`/`<` that does not start with JSX; a planted
  example is caught, and the tree passes. Storage and Assets pass in
  both engines.
- **Storage Location headers and removal** (`web/`'s
  StorageLocationSection lead and RemoveStorageLocationModal):
  - Each location shows its name, an External badge, its folder from
    the diagnostics, a capacity bar when measured, and Used, Free and
    Total.
  - Its menu has Add Repository, which opens the wizard with that
    location chosen, and Remove Storage Location. Removal is withheld,
    with `web/`'s reason, while the location holds Repositories.
  - The removal dialog names the folder and the Repository count, then
    detaches the registration only (`/storage/locations/{id}/detach`).
  - A location with no Repositories says so in its table.
  - The Storage app test (both engines) checks an empty external
    location: its path, 3 GB used, the note, and Remove sending the
    detach with its toast.
  - `e2e-map`, `e2e-scan`, `e2e-storage` and `e2e-recovery` pass on the
    frozen Server. The map probe now finds the repository row's own
    menu, since the location's menu also starts with "Actions for".
- Still open on the storage page: the native host actions (Reconnect,
  Authorize Storage Location, reveal), which `web/` offers only when a
  Desktop host serves them. The web build has none, so they wait for
  the Desktop target.
- **Owner answers, 2026-12-15:**
  - Fonts: done as above.
  - Depth: dropped.
  - 60 fps: re-measured on the Radxa's N100 iGPU with GPU/ANGLE flags,
    not on another worker. Done; see the entry above.
  - Combobox upstream report: filed as `longbridge/nsh#6168` and fixed
    upstream in `longbridge/nsh#6182`. The packaged v0.10.0 lazy picker
    passed the Chromium selection probe in `spikes/nsh/combobox`.
- **Depth (owner decided, 2026-12-15: dropped).** `web/` runs Depth Anything
  V2 through transformers.js on WebGPU, fetching the model from Hugging
  Face against the local-first no-CDN rule, and headless Chromium on
  Radxa has no WebGPU. Owner confirmed removing Depth completely (matching
  the 2026-12-13 Non-goals decision; nothing replaces it).
- **Studio frames, 2026-12-16.** The working tree includes the 22
  presets from `web/`, EXIF expansion, camera logos and gradient scrims.
  The editor keeps the submitted snapshot as its saved state so that
  edits made during a save remain dirty. The request omits absent optional
  fields and uses the generated sidecar types.
  - On Linux ARM64, `task frontend:check` and all 50 Studio tests passed
    with nsh 0.9.0 headless (48 unit tests and two app tests). These cover
    JSON serialization and restoration of all 22 presets. Restoring the
    old save behavior made the app test fail at the Save button after
    removing a frame during the PUT. The fix made the same test pass.
  - When applying an overlay, Studio samples the large thumbnail after
    crop, rotation, flips, develop and scrim. The export worker renders
    once at up to 960 px and returns one luminance per caption. Each
    caption uses dark ink at 0.55 or above and white otherwise. A missing
    sample keeps white ink. A later selection or edit supersedes the result.
    Regenerated the host with `task frontend:host`.
  - A local Chromium 145 probe packaged StudioPage with nsh 0.9.0 and
    stubbed HTTP responses. On an 800 × 600 white photo, Settings only
    gave dark ink. The bottom strip measured 127–133 in the preview and
    128–134 in the JPEG. With a dark left half and a white right half,
    Corners saved white text on the left and dark text on the right.
    The preview now draws shadows for text and logos. The white Hasselblad
    mark on white had a minimum channel value of 201 in preview and 196
    in export. Switching to Full during a delayed sample kept Full.
    This probe did not exercise the full Compose stack.

### Phase 8 — Monitor, settings, cloud, manage (monitor 50/5746, settings 49/4424, cloud 7/607, manage 2/34)

- Monitor charts on `Plot`: time ticks generated by `lib/charts`, since Plot
  has no time scale.
- The Lumen map of meaning on `Canvas`, with a Rust quadtree for hit-testing
  in `ext/lumilio-media` or a new crate.
- Processing stage grid, the remaining settings (`SplitView`), and cloud.
- Spec: the rest of `capabilities`.

#### Progress, 2026-12-15

- `capabilities.spec.ts` passes (see Phase 7's "Frozen specs").
- **Account settings** (`settings/account/AccountSection.tsx`):
  - The profile's display name saves through `/users/me/profile`;
    username and role are shown.
  - Security has Password (Change opens `/change-password`) and the
    authenticator and passkey state from `/auth/mfa`.
  - `auth/password/ChangePasswordPage` is `web/`'s `ChangePasswordFlow`
    (current, new, confirm; `PATCH /users/me/password`), then signs out
    to the login screen.
  - App test: `app/Account.test.tsx` (both engines).
  - Open: the avatar, and the authenticator, passkey and permissions
    dialogs.
- **Users** (`settings/users/UsersSection.tsx`), for administrators:
  - The user directory: name, role, status and last sign-in.
  - A user's dialog changes username, display name, role and active
    (`PATCH /users/{id}`), and resets access after a confirmation. That
    shows the temporary password; every MFA factor is cleared.
  - Signed-in administrators can neither deactivate themselves nor reset
    their own access.
  - App test: `app/Users.test.tsx` (both engines).
- **About** (`settings/about/AboutSection.tsx`) shows the product, the
  version ("Not reported by this server", as `web/` shows it without a
  stamped build), the terms (by language), the licence, the notices and
  the repository. Links open outside the app (`platform/download.ts`
  `openExternal`). App test: the second test in `Account.test.tsx`.
- **AI** (`settings/ai/AISection.tsx`):
  - `llmProviders.ts` and the draft's pure parts (`aiDraft.ts`: draft
    from settings, save payload, validation request) are copied from
    `web/` with their tests.
  - The page covers the Agent switch, provider, model, base URL, API key
    (stored, or cleared), Validate connection, and the Lumen task
    switches. It saves as one draft and validates first while the Agent
    is on, as `web/` does.
  - Probe `e2e-agent/specs/ai-settings.spec.ts` on the ML stack: the
    stored provider and model show. fakeollama answers only its scenario
    prompts, so the Server's validation ("Reply with OK only.") fails, as
    it does for `web/`. The page shows the localized failure, and with
    the Agent off an OCR toggle saves.
- **Settings content scrolls.** The section column is a `Scroll` under
  the fixed settings navigation. Before, a long section such as AI could
  not reach its Save, which the probe found.
- **Processing** (`features/monitor/`, first slice):
  - `processing.ts` holds `web/`'s facts, tone and status sentence and
    the stage and unit words, with `tn` for plurals.
  - The page shows the sentence, Needs attention with Retry all (POST
    stage retry, "N queued for retry"), and the pipeline table.
  - Not yet: per-file failures and retries, queues, Diagnostics.
  - App test `Processing.test.tsx`.
- **Cloud import** (`settings/cloud/CloudSection.tsx`):
  - saved credentials with their state: Reconnect, Disconnect and Remove
    behind a confirmation;
  - Add credential: choose a provider, fill its fields, answer the
    verification challenge;
  - a reconnect that needs verification opens on the challenge.
  - Provider words are the Server's keys, shown through
    `lib/i18n.ts` `tServer`.
  - App test `Cloud.test.tsx` covers disconnect, plus add with an SMS
    challenge (the exact create and verify bodies).
- Probe `e2e-settings/specs/processing-cloud.spec.ts` on the frozen
  Server: one pipeline row per reported stage, the Retry all count, no
  saved credentials, and the provider dialog lists the Server's providers.
  Nothing is connected.
- **Strings `web/` lacks.** `web/` names the video region "Video Player -
  name" through its media library, not its catalog. Such strings live in
  `frontend/locales.own.json`, which `convert-locales.mjs` merges; it
  refuses a key `web/` has. The freshness check had caught a hand edit to
  the generated `assets.yml`.
- **Two-factor** (`auth/mfa/MFAPage.tsx` at `/mfa`, `web/`'s MFAFlow):
  - set up: current password, then the QR and setup key, a code, and the
    recovery codes;
  - when on: regenerate the recovery codes, or disable, each confirmed
    with the password and an authenticator or recovery code;
  - each change adopts the replacement session the Server returns;
  - `?mfa=setup` and `?action=disable|regenerate` open their step, as in
    `web/`.
  - The Account authenticator row's Manage opens `web/`'s dialog, which
    leads there.
  - The QR helper moved to `auth/qr.ts`, shared with bootstrap. Both QRs
    are named images ("Authenticator QR code"): nsh's `Image` takes no
    image role, so a `View role="image"` wraps it, as in RouteStrip.
  - Probe `e2e-mfa-settings/specs/two-factor-settings.spec.ts` (frozen
    Server, its own run) turns two-factor on from Account, regenerates
    the codes with an old recovery code, and turns it off with a fresh
    authenticator code (the Server refuses a reused one). `e2e-boot` and
    `e2e-mfa` still pass.
- **Passkeys** (`settings/account/PasskeysDialog.tsx`, from the
  passkeys row's Manage):
  - shows the enrolled passkeys (created, last used, Remove) and Add
    Passkey;
  - each change is confirmed with the password and an authenticator or
    recovery code (`passkey_mutation`) and adopts the replacement session;
  - Add waits for TOTP, and says when the engine or the Server offers no
    passkeys.
  - The two-factor probe adds and removes a passkey with a CDP virtual
    authenticator between enabling and regenerating, each confirmed with
    a different recovery code.
- **Avatar and permissions.** The Account avatar is a photo chosen on
  the Assets wall in a dialog, as the album cover is. It is saved with
  the display name; Remove photo clears it. The role's View permissions
  opens `PermissionsDialog` (`web/`'s `permissions.ts` words: the seven
  stock permissions, Granted or Not granted, then any custom one). Probe
  `e2e-settings/specs/account-profile.spec.ts` uploads a photo, picks
  it, saves it and checks that `/auth/me` keeps it, then removes it. It
  also checks the dialog's rows and grants against `/auth/me`. Account
  now has everything `web/`'s has.
- **Server settings** (`settings/server/ServerSection.tsx`):
  - the unencrypted-connection warning;
  - the health check interval: a 1–50 s slider; a local preference
    (`healthCheckIntervalMs` in `lib/preferences.ts`) that the status
    line polls with;
  - reverse geocoding: a draft saved to the Server's settings;
  - Backups, as before;
  - the runtime configuration the Server reports, a labelled list (nsh
    has no `dl`).
- **The sidebar status line** (`app/shell/SystemStatusLine.tsx`; Phase
  2 had left it for the monitor work):
  - `lib/health.ts` polls `/api/v1/health` at that interval, re-read
    before each wait;
  - for an administrator, `monitor/statusLine.ts` reads processing
    every 5 s;
  - `web/`'s `resolveSystemStatus` picks one line: Server not reachable,
    N need attention, Processing N assets, or Up to date. It is a link
    to Processing for an administrator, and nothing shows before a fact
    is known.
  - The pollers stop through nsh's `cleanup`.
  - App test `Status.test.tsx` covers the admin's count opening
    Processing, and a failed health check showing "Server not reachable"
    to a member.
  - Probe `e2e-settings/specs/server-settings.spec.ts`: the line opens
    Processing; the interval survives a reload and resets; a geocoding
    language saves to the Server; the runtime list shows the Server's
    environment and log level.
- **Processing, finished.**
  - `FailedStage.tsx`: each failing stage lists its failed files, five
    at a time up to fifty, with Show more. Each file shows its reason,
    a Retry (`/assets/{id}/reprocess` with the stage's task, from
    `web/`'s STAGE_TASK) and Details (stage, reason, attempts, last
    attempt, asset).
  - `DiagnosticsDialog.tsx`: the delivery totals; a table with one row
    per queue (remaining, errors, latest activity); for a queue with
    errors, its samples (kind, state, attempt, message) with Copy error,
    which copies `web/`'s operator text verbatim.
  - `queues.ts` is `web/`'s queue vocabulary and `formatDuration`; their
    pure cases are ported in `queues.test.ts`.
  - The Processing app test now also covers a file's retry body, its
    details, and a queue's error sample.
  - The settings probe opens Diagnostics and matches the Server's queue
    count.
- **Phase 8 status.** Every Settings section `web/` has is in, each with
  an app test or a probe on the Radxa. The last full gate (before
  FailedStage and Diagnostics) passed: check, both engines, and all 21
  probe runs, including e2e-settings, e2e-mfa-settings and the ML
  e2e-agent.

### Phase 9 — Parity gate and cutover (one PR, when the owner schedules it)

1. **Parity gate.**
   - All 21 Playwright specs pass against the `frontend/` build on the Compose
     stack in CI (every slice).
   - Every parity-log entry is resolved or accepted by the owner.
   - The headless and `--target web` suites are green.
   - Performance budgets: S1, S14 and the route cold-start numbers are no worse
     than `web/`.
   - A smoke run of the core flows against the frontend build. The retired
     rc smoke checklist (git `5ac439c`,
     `docs/exec-plans/active/rc-smoke-checklist.md`) maps each flow to its
     spec.
2. **Cutover.** This changes about 150 files and about 555 `web/` references
   outside `web/`, plus 69 files that use the `web:` task namespace:
   - Image and serving:
     - `server/Dockerfile` (build stage only): a frontend stage with nsh, Rust
       and pnpm, with `.nsh/out/<Name>` copied to `/app/web`. The `web_root`
       config key and the server code stay unchanged;
     - `e2e/support/server.e2e.toml` paths;
     - the Caddy and reverse-proxy examples, only where they name `web/` paths.
   - Desktop: `desktop/cmd/devtool` staging (`LUMILIO_WEB_DIST_PREBUILT` and
     `vp` calls) and `.github/workflows/release.yml`.
   - Taskfiles: the root `taskfile.yml` includes, `verify:generated` and the
     generators; delete the `web:` namespace and point workflows at
     `frontend:*`.
   - Every `.github/workflows/*.yml` path filter.
   - `server/tools/terminology/terms.go` (a repository tool, not server
     runtime): read `frontend/locales/**/*.yml`.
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
- **Fields.** Find fields with `getByRole("textbox", { name })`, not
  `getByLabel`. On the web, nsh names every `Text` with an `aria-label` of
  its own (`docs/dev/web.md` at v0.9.0: text runs are placed spans, so the
  label carries the words). A visible field label therefore matches
  `getByLabel` too, even when `aria-hidden`. The ported
  `spikes/nsh/e2e-ported/pages/login.page.ts` differs from the frozen page
  object only in those two locators.
- **Spec intent.** A spec's assertions about data and API facts do not change.
  A change to a spec's intent needs an owner-accepted parity-log entry.

## Known `web/` defects the rewrite fixes instead of porting

These were tracker items against the frozen `web/`
([decision](../../../.agents/decisions/2026-12-13-rc1-deferred-for-the-rewrites.md)).
Each one is a parity-log entry whose `frontend/` behaviour is the fixed one.

- **Stop cannot abort a chunked upload mid-file.**
  `web/src/lib/upload/uploadTransport.ts` `uploadFileInChunks` takes no
  abort signal. The upload port (S7) takes one, and Stop ends the request in
  flight.
- **Share UI controls have no accessible names.**
  - `AssetExportDialog.tsx` has icon-only Share, Studio and Add to album
    buttons.
  - `PublicShareGrid.tsx` has tiles that hold only an `alt=""` image.

  Contract 7 requires a name on each, and the share specs then drive them
  directly instead of going through the gallery bulk action.
- **`useMergePeople` casts its response.** `packages/api` uses the generated
  type for the merge response with no cast. If the type looks wrong, the
  fault is in the contract, which is recorded for the Server rewrite rather
  than cast around.
- **Download support bundle saved nothing.** `web/`'s Storage menu
  refetched `/storage/support-bundle` and dropped the response. Here it
  is downloaded as `lumilio-support-bundle-<date>.json`.

## Risk register

| # | Risk | Mitigation |
|---|---|---|
| R1 | Pre-1.0 framework churn (883 PRs in 0.9). 0.9.0 is the first release under the compatibility promise, so TSX code written against it keeps running on later releases; behaviour outside the promise (Rust, CLI, test strictness, CLDR output) can still change. | Pin exactly (contract 4); upgrades only per minor release, each with the full gate |
| R2 | The Rust API is outside the compatibility promise; 0.9 removed Rust aliases | D11: keep nsh types only in thin `ext/` adapters |
| R3 | Web is the first target but has the least published performance evidence (none for web; layout is Taffy, not CSS) | Hard gates S1, S2 and S14 before any parity work |
| R4 | QuickJS on native hides costs that the web JIT absorbs | Heavy work in Rust; `workCounts` budgets run headless from Phase 1 |
| R5 | Engine divergence (Intl, plurals, collation) | Contract 5; `tn()`; sorting in Rust; headless runs of every i18n test |
| R6 | No pilot safety net in an atomic rewrite | Phase 0 pilots the riskiest screens; `web/` stays deployable until the Phase 9 PR merges |
| R7 | Ecosystem gaps (Leaflet, KaTeX-DOM, Base UI, dnd-kit, vidstack, swiper, sonner, qrcode) | Each has a planned replacement: WebView, TextView math, `packages/ui`, pan responders, `<Video>`, paging `List`, `ToastManager`, and QR generated in Rust (`media-core`) as a data URI |
| R8 | About 95k LOC rewrite scope; the reference keeps moving during rc.2 | Contract 1 (freeze and parity log); phase-by-phase spec gating; the i18n script reruns at cutover |
| R9 | Media URL rotation defeats image caches while the server is unchanged | P2 token reuse; S1/S2 measure the cost; B-1 in the server backlog |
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
- **Serving.** Docker, Desktop and the E2E stack serve the nsh output through
  the unchanged `RegisterSPA` handler. Deep-link reloads work, and media stays
  visible across a media-token rotation.
- **Clean cutover.** `web/` and `wasm/` are gone; no `web:` task, workflow
  filter, skill or doc reference remains; `task test` runs the frontend gates.
