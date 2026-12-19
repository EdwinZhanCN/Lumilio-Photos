# Frontend: nsh 0.10 Idioms

Status: active (created 2026-12-17 on branch `spike/frontend-nsh-phase-0`).
Phase 0 (the map) and **Phase 1** (motion tokens, reduced-motion gate,
Switch/Progress transitions, popup enter/exit, press sink & semantic state
variants, thumbnail placeholder/fadeDuration, and Slider `onChangeEnd`) are
done and verified on radxa-x4, headless and in Chromium. Phase 2 is done
(2026-12-17, the owner's go: "the flagged points are all real, fix them"),
and so are Phase 3's links and toaster and Phase 4's Agent Markdown and
upload tray. Phase 3's section stacks and Settings landed in `0f2d6f4e`,
the viewer in `6e373bb4`. The Agent now uses native panels and sheets.
Phase 3 still needs a clean parity run before cutover.
Phase 4's form and data controls remain open. The pin is nsh v0.10.1
(`b799cb0`). The original audit used the `v0.10.0` tag (its
`examples/gallery`, `examples/nsh-gallery-ui` and `website/` docs).

**v0.10.1 verification (2026-12-19, radxa-x4).** The CLI, Web component
and Rust crates moved together. All four frontend gates passed. Headless
and Chromium each passed 140 app tests (including Studio Slider drag and
reset) and 252 tests in 50 `src/` suites. Headless also passed API 7/7
and gallery 23/23. The headless driver now commits the current IME
candidate on Enter. Gallery tests compose the chosen character before
Enter and still require a separate submit. The extra gallery Chromium
run and its four pre-existing failures are recorded in the parity plan.
The first screen was 5,791,044 B of 5,900,000 B, including 4,953,311 B
of core WASM against a 5,000,000 B limit. The split held. Playwright
verified viewer history and Agent panel resizing on the packaged app.

Goal: `frontend/` uses what nsh 0.10 already provides instead of
hand-built equivalents that are slower, lose state, or do not work. These
are native motion, `List`/`Carousel`/`NavStack`, async `computed` and
`linkedSignal`, `Plot`, `TextView`, and native components through the web
host. Screens keep their parity with `web/` and `DESIGN.md`.
[`frontend-nsh-design-parity.md`](./frontend-nsh-design-parity.md) owns
the look. This plan owns the means. It is not a redesign.

## Non-goals

- Changing `server/`, `web/` or `deploy/` (frozen).
- New product behaviour beyond `web/`. The exception is what the owner
  asked for on 2026-12-17: the viewer's map (Phase 0) and the upload
  tray's Pause/Resume/Retry with its speed graph (Phase 4).
- Now playing's artwork colour (the owner deferred it on 2026-12-17).

## How the survey was done

Four read-only passes compared the v0.10.0 gallery, gallery-ui and element
docs with `frontend/`. The slices were lists/media/gestures/motion,
overlays/navigation/keyboard, controls/data/text, and ui-library
architecture/reactivity. Each finding below is marked:

- **verified**: checked against nsh source or docs and our code while
  writing this plan;
- **reported**: from the survey, to be confirmed when its phase starts.

## Decisions (frozen)

- **M1. Maps are a native component, never a WebView** (2026-12-17).
  - On the web, `<WebView html>` is an `<iframe srcdoc>` sandboxed without
    `allow-same-origin` (`crates/nsh-platform-web/web/nsh.js` `op_web`, the
    same in 0.9.0). Its opaque origin sends no Referer. OpenStreetMap
    answers tile requests that have none with HTTP **200** and its "403
    Access blocked" picture.
  - So S10's "24 tiles loaded, 0 errors" counted the blocked picture as a
    success. The owner saw that picture on `:6681`, while `web/` drew real
    tiles.
  - Fix: `lumilio.map` is a native component (`src/platform/map.tsx`). The
    web host registers it (`player.registerComponent`), and Leaflet draws
    in the page itself (`host/src/map.js`).
  - `scripts/gen-map-lib.mjs` bundles Leaflet 1.9.4 and Supercluster 8.0.1
    (frontend's own pinned packages) into `assets/map/lumilio-map.js`. The
    app ships that file with `?url`, and the host imports it with the first
    map, so the first screen carries none of it.
  - Headless tests drive the map through `app.nativeProps` and
    `app.nativeEvent`. A native target registers the same name from the
    app's crate later. Until then its view stays empty.
- **M3. The viewer holds the app dark** (2026-12-17, owner report).
  - web/ pins the viewer, and every menu, popover, dialog and tooltip it
    opens, to the dark theme (`ThemeScope`, `data-theme="dark"` carried to
    portals). nsh's appearance belongs to the whole app (`setColorScheme`;
    `token()` and classes have no subtree scope), so in the light theme
    the viewer's menus, info panel badges, fields, tag popover and dialogs
    were light.
  - Fix: `holdDarkScheme()` (`src/lib/preferences.ts`) shows the app dark
    until released, then the user's theme again. The viewer holds it from
    the end of its `Lightbox` fade in (`onEntered`), when it covers the
    app, to the start of its fade out, so the page under it never changes
    while it shows through.
  - Kept on purpose: the viewer chrome and info text use the on-media roles,
    which do not move during the fades.
- **M2. Shared elements pair only within one layout root** (verified).
  - `Overlay` is a root (`nsh-core/src/core/mod.rs` `is_root`; `shared.rs`
    `shared_root`; `animation.md`: "views pair within a Dialog or an
    overlay, but not across one").
  - Phase 3 moved the signed-in viewer out of the overlay into the same
    layout root as the wall. Public shares and the locating indicator
    still use `Lightbox` and have no shared transition.

## Execution phases

### Phase 0: the map (done 2026-12-17)

- `MapPage` is on `MapView`, as `web/`'s MapFlow does it:
  - it starts at the URL view or the first named place, then fits the
    first photographs;
  - a marker selects (the panel lists the selection and names the place;
    Zoom to fits it);
  - a press on the bare map clears the selection;
  - the bar zooms through `MapRef`;
  - the Repository scope resets the page through `linkedSignal`, not
    through writes in a fetcher.
- The viewer's info panel has `web/`'s single-photo map (`h-48`, Leaflet's
  zoom buttons) and follows the photo when paging.
- The map follows the theme tokens (`token()` → CSS variables), dark mode,
  and the region preference. With `china` it uses Gaode tiles and converts
  between GCJ-02 and WGS-84, which `MapPage` ignored before.
- Removed: `mapHtml.ts` (179 KB), `gen-map-html.mjs`, and the `webview`
  capability.
- Added: `task frontend:map`, and `gen-map-lib.mjs --check` in
  `task frontend:check`.
- Still open: `web/`'s LocationSection map in the filter (the `bounds`
  prop draws its box).

### Phase 1: native motion and control fixes (done 2026-12-18)

- **Slider `onChangeEnd`** (done):
  - Studio `ValueSlider` opens an `EditGesture` on the drag's first change
    and closes it on `onChangeEnd` (2026-12-17).
  - `ServerSection` health-check interval writes only in `onChangeEnd` (live
    readout via `draftSeconds`).
  - `PlayerDock` and `NowPlaying` seek sliders call `seek()` only in
    `onChangeEnd` (live readout via `seeking`).
- **Switch, Progress** (done):
  - `Switch` uses `checked:bg-primary` on the track and
    `checked:translate-x-4` with `motion.transform` on the thumb.
  - `Progress` keeps `BaseProgress` `value` / `indeterminate` for screen
    readers while `w-full` + `follow()` drives `scaleX` (`transformOrigin: "0% 50%"`),
    jumping immediately under `reduceMotion()`.
- **Motion tokens and reduced motion** (done):
  - Added `packages/ui/src/motion.ts` (exported as `lumilio-ui/motion`):
    theme durations (`token("motion-*")`), springs, `follow()`,
    `tileFadeDuration()`, and shared Tailwind transition classes that all
    include `motion-reduce:transition-none`.
  - Migrated every `duration-*` and transition class in `packages/ui`,
    `app/` and `src/` to `lumilio-ui/motion` (`Lightbox` uses
    `motionDuration.base()` / `motionDuration.baseExit()`).
  - `scripts/gate.mjs lint` rejects raw `duration-*` classes and
    `transition*` class strings without `motion-reduce:` outside
    `packages/ui/src/motion.ts` (verified firing on a probe file).
- **Popup entrance/exit** (done): `popupStartingClass` /
  `popupEndingClass` (`opacity-0 scale-95`) and `motion.popup` wired on
  `Menu`, `ContextMenu`, `Popover`, `Select`, and `Combobox`.
- **Press sink and semantic state variants** (done): `Button` and
  `IconButton` use `motion.press` (`active:scale-[0.97]`,
  `motion-reduce:active:scale-100`) and `aria-pressed:`; tiles use
  `motion.pressSurface`; `Checkbox` uses `checked:`/`indeterminate:`,
  `ToggleGroup` uses `aria-pressed:`, `SegmentedControl` and `RadioList`
  use `checked:`, `ListItem` and `AgentPicker` use `selected:`.
- **Images** (done): `AssetViewer` large `<Image>` passes the cached small
  thumbnail as `placeholder`; `AssetsWall` tiles pass
  `fadeDuration={tileFadeDuration()}` (120 ms, 0 under reduced motion).
- **Verification on `radxa-x4` (nsh v0.10.0, strict):** `gate.mjs lint`
  clean; `task frontend:check` clean; `task frontend:test` clean (zero
  unknown-class warnings); `task frontend:package` clean (18.0 MB; first
  screen unchanged at 5,675,539 B / 5,900,000 B, `app.js` 484,113 B);
  `task frontend:test:web` app 136/137 (only the upstream `Studio.test.tsx`
  `Slider` drag); gallery `App.test.tsx --target web` 11/12 (the 1 failure
  is nsh-testing's `compose` not yet implemented on web).

### Phase 2: reactivity and lists

- **Fetch races** (done). `FoldersPage`, `InsightsPage` and the tag and
  classifier counts (`useTagAssetCount`) load through async `computed`,
  whose `ResourceInfo.signal` aborts the superseded load (`bounded()` in
  `lib/session.ts` keeps the session's timeout on it). Music, People and
  Processing already guard theirs by hand; left as they are.
- **Viewer index** (done): `linkedSignal` of the URL's tile, and one effect
  that scrolls the pager to the index, as a `Carousel` follows its own.
- **Wall rows** (done): `<Each key="index">`; a failed thumbnail is the
  asset's, not the recycled tile view's.
- **Scroll date hint** (done): `scrollValue` + `interpolate` into a
  `translate` (nsh animates only a sticky view's `top`), shown on throttled
  scroll events.
- **Wall load-more jitter** (done; owner report). `timeline-core` returned
  a month's header as the first changed item whenever the next page
  continued the month, so the `List` spliced, and re-measured, every row of
  that month on screen. It now returns the first item that differs (the old
  last row). The footer keeps one height, the next page loads two viewports
  ahead, and `onPrefetch` warms the next rows' thumbnails.
- **Viewer pager** (done; owner report). It behaves as nsh's `Carousel`:
  no scroll bar, one page per fling (`disableIntervalMomentum`), Home/End,
  a rest of a superseded scroll moves nothing, and the `List` is made
  again at the page shown when the stage width changes. Without the last,
  Chromium keeps the pages off screen at their old measured width after
  the info panel opens, so the offsets and paging snaps fall between
  pages deep in the pager (it rested on 47 of 50): the test fails there,
  not headless. A re-snap on `onContentSizeChange` did not fix it.
- **Collection grids** (done). Albums, Places, People, Events, Music,
  Edited, Duplicates and the public share are a `TileList`
  (`components/collection`): `List numColumns={n}` with
  `viewport="parent"` inside the page's own `Scroll`, rebuilt when n
  changes, loading the next page by itself (owner: yes, 2026-12-17) above
  a fixed-height footer with Retry.
- **Stack viewer as a `Carousel`** (done). A stack is bounded, which is
  what `Carousel` is for: every `CarouselItem` is a live view the carousel
  registers (`nsh-base/src/carousel.rs`, `register`), with no recycling,
  so the library-wide viewer stays a `List horizontal pagingEnabled`.
  `lumilio-ui/carousel` styles it (`MediaCarousel*`): slides, and a
  scrolling row of thumbnail pagination items whose indicator springs
  natively.

- **Map to viewer** (done; owner report). `/assets/:id` opened the viewer
  only on a loaded tile, and AssetsPage loaded the viewer's code only when
  it was created with an asset, so a photo picked on the map (usually past
  the wall's first page, on the page kept since start) showed nothing. Now
  the page loads the code with any routed asset and looks for the asset
  page by page under web/'s "Locating asset…" layer; one the wall lacks
  closes it. `browse.loadMore` also freed its in-flight page only after
  that page's state landed, so a reaction to the state (the locate) could
  not ask for the next; a page now frees the way just before its state.
- **Viewer bar and info** (done; owner report). web/'s order and icons
  (Ask is the tier-one `ai`), a filled heart that pops, Download with
  Download Original and Export photo (the Server's export, through the
  shared `components/photoExport` dialog), More with icons and Similar,
  Share and Edit moving into More below 640 px, the info a bottom sheet
  there, edge buttons shown on hover at 40 px over a scrim, menus aligned
  to their trigger's end, rated stars filled, outlined badges as web/'s,
  the picture never larger than the original, and the OCR "Open
  Processing" link (the page now passes `navigate`).
- **Late baseline refinements** (2026-12-17, verified on `radxa-x4` 2026-12-18):
  - `host/src/map.js` sets `Inter, ui-sans-serif, system-ui, sans-serif` on
    `.leaflet-container` (rebuilt `assets/map/lumilio-map.js`).
  - `src/features/assets/viewer/InfoExtras.tsx` drops `tone="onMedia"` on
    the OCR "Open Processing" `TextLink` to match `web/` (`accent-text`)
    and adds `min-w-0 shrink` on the preceding sentence so it wraps cleanly.
  - `app/Places.test.tsx` adds two tests covering map-to-viewer locating
    (second page and in-flight first page), missing-asset close, and M3's
    `dark` prop transition (`info-map` true, `places-map` false after close).
  - `app/Assets.test.tsx` adds a test covering the viewer bar order, `More`
    (`Similar`), `Download` (`Download Original` and `Export photo`), and
    the Server export request (`download.fetch`).
  - `src/features/studio/ExportDialog.tsx` moved to shared
    `src/components/photoExport/ExportDialog.tsx` (re-exported by `index.ts`).
  - Baseline gates on `radxa-x4` (after `task frontend:install:ci` for
    `leaflet 1.9.4` / `supercluster 8.0.1`): `gate.mjs lint` clean (69
    routes); `task frontend:check` clean; `task frontend:test` clean (app
    137/137, 50 `src/` suites, API 7/7, gallery 23/23; 410 allowlisted
    upstream warnings, zero others); `task frontend:test:web` app 136/137
    (only the upstream `Slider` drag failure in `Studio.test.tsx`, also
    reproduced on gallery `Slider.test.tsx` and a 30-line standalone
    `nsh/base` `Slider` app) plus 50/50 `src/` suites in Chromium;
    `task frontend:package` clean (18.0 MB total; first screen 8 files,
    5,675,539 B of 5,900,000 B: `nsh.wasm` 4,838,686 B, `app.js` 484,113 B,
    `nsh.js` 277,587 B, Inter 400/500/600 72,388 B; `lumilio-map.js`
    187 KB, `nsh-text-view`, `nsh-math`, `nsh-plot`, `nsh-shader`,
    `nsh-carousel`, `nsh-audio`, `nsh-menu`, `nsh-overlays`, `nsh-toast`,
    `nsh-crypto`, `lumilio-timeline` and Studio fonts all stay `onDemand`).

### Phase 3: navigation (owner approved)

- **Sections and Settings (2026-12-19).** The last five sections stay
  mounted. Each owns a NavStack. A drill-down keeps the list mounted,
  and native back restores its saved URL. URL changes update the stack
  after the reactive pass. A superseded change is cancelled. Hidden
  sections retain layout and scroll but take no input. PageActive gates
  breadcrumbs, shortcuts, polls and Agent selection. Studio, one-off
  flows and sections left with a viewer open are evicted on exit.
  Settings uses a SplitView with a fixed 224 px rail and one column on
  phones. Sibling settings share a detail surface.
  App writes the address after the page push to avoid duplicate entries.
  Forward to a popped page arrives as a same-origin URL open. The section
  hides its pages while the stack remains in the browser history depth.
  List/detail pops finish synchronously so immediate Forward can recreate
  the detail. The Playwright probe covered two back/forward cycles on an
  album and a visit to Music followed by Back to that album and its list.
- **Package boundary.** In the radxa-x4 comparison NavStack alone kept
  the baseline core size. SplitView added 402,955 B to the core through
  the page barrel imported by EntryShell. Importing EntryColumn directly
  keeps the dock module lazy. The package gate checks for that side
  module. Inter and both byte limits are unchanged. On radxa-x4 slot 0
  the first screen measured 5,695,564 B and the core measured 4,858,563 B.
- **Verification.** Check, package and headless tests passed (138 app
  tests). Playwright covered history, Settings at 1280 and 390 px, Chinese
  after a reload, Music and the wall. Three additional Settings probes
  failed at the same assertions on the 3.1 baseline and the candidate
  (Account Permissions list items, Completed deliveries in Diagnostics,
  Runtime configuration list items). Chromium passed 137/138 app tests.
  On v0.10.0 the Studio slider failed (longbridge/nsh#6420). The full parity
  suite remains open.
- **Viewer (2026-12-19).** A NavStack covers the whole signed-in shell.
  The wall supplies its browse and callbacks to the viewer page. Native
  Back restores the wall URL at the start of the pop so a subsequent
  Forward can reopen the photo. The wall and the viewer share an asset
  key. The virtual pager binds after layout, so a fitted image participates
  in the push itself and hands off to the pager when the transition ends.
  Paging away immediately removes that image. Reduced motion skips it.
  The viewer holds the dark scheme from push until route disposal so the
  info map can open during entry. The map regression and all 138 headless
  app tests pass. Check and package passed with unchanged first-screen
  and core sizes. Chromium recorded changes to both position and size
  between the tile and the fitted image. Playwright verified rating,
  paging, Escape, immediate reopening, Back and Forward under both
  motion preferences. With reduced motion no animation was recorded.
  A second dismissal callback could reopen the viewer during a pop.
  Only the start of a native pop updates the URL.
- **Links and overlays.**
  - `lumilio-ui` `Link` on nsh `Link` with `href`, `openWith="app"` and
    `current`, so middle/Cmd-click and the browser's link menu work
    (done in `11a0faa9`).
  - The toaster uses an `Overlay` with a role per tone (done in `11a0faa9`).
  - The Agent uses a ResizablePanelGroup with a transparent spacer so
    the rest of the window stays interactive. The width is saved on
    resize and clamped to 320–640 px. At widths below 1024 px and when
    maximised it uses a Sheet. Escape belongs to that sheet. The panel
    no longer registers an app-wide shortcut.
  - On radxa-x4 both new panel tests passed headless and in Chromium.
    Playwright dragged the panel from 400 to 525 px, reloaded at that
    width and dismissed the 800 px sheet without closing the viewer.
    ArrowRight on the handle resized the panel and kept the same photo.
    Check, package and all 140 headless app tests passed.
    The 3.3 Chromium run passed 137/138 before removal of the duplicate
    dismissal callback. The combined 3.4 run passed 139/140. Both
    stopped at the same Studio slider failure (longbridge/nsh#6420).
    First screen and core stayed at 5,695,564 B and 4,858,563 B.

### Phase 4: elements the app should be using

- **Agent replies** (done): `lumilio-ui/agent` `AgentMarkdown` on
  `TextView` (streaming), links through `openReplyLink` (app paths to the
  Agent's navigation, `http(s)`/`mailto` outside). `nsh.json` now grants
  `openUrl` for those schemes: without it every `openExternal` (View
  original, licences) was refused.
- **Upload tray** (done): Pause/Resume (requests not yet sent wait at the
  job's gate; a slot semaphore of the Server's `max_in_flight_requests`),
  Retry with the host's kept files, a queue of jobs, a blocked state, and
  the speed graph as a `Plot` (`Area`/`Line`). Open: a large file's retry
  starts a new session and sends it whole.
- **Forms and data controls**:
  - Filter dates: `DatePicker range`.
  - Numeric settings: `NumberInput` (commit on submit/blur).
  - Music: `Pagination compact`.
  - Insights and Agent histograms: `Plot` + `Bar`.
  - Paths: `textOverflow: "ellipsis-middle"`.
  - Agent `/` and `@` pickers: in an `Overlay` anchored at the caret
    (`onCaretMove` `pageBounds`).
  - Theme menu items: `menuitemradio`. ⌘K label: `keymap.label`.
- **Kept on purpose**: the ledger `Group`. `DataTable` has fixed row
  heights and scrolls in its own box, `Table` needs given widths, and grid
  has no subgrid.

## Validation boundaries

- Phase 0:
  - The `:6681` map shows real tiles: no "Access blocked" picture, in
    light and dark.
  - The viewer's info map follows the photo.
  - `app/Places.test.tsx` drives viewport → photos → selection → clear
    headless.
- Every phase:
  - `task frontend:check`, `task frontend:test` and
    `task frontend:test:web` on radxa-x4. Warnings stay inside
    `allowedWarnings`.
  - `task frontend:package` within the first-screen budget.
  - A screenshot check in light and dark (nsh Design Guides finishing
    checklist).
- Phase 1: a drag on a Studio slider adds one undo step. Switches and
  progress bars move under motion and jump under reduced motion.
- Phase 3:
  - Section switches keep scroll and state.
  - Browser back/forward walks drill-downs.
  - The wall-to-viewer picture moves (`onTransitionStart`/`End` fire on
    the `NavPage`).
  - The Playwright parity suite (D13) stays green.
