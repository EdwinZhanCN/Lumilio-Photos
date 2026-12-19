# Frontend nsh DESIGN.md & Agent Island Parity

Status: active (created 2026-12-16 on branch `spike/frontend-nsh-phase-0`).
Phases 0–6 established layouts and automated checks on radxa-x4.
Visual inspection was partial. The source audit below tracks further
fixes and open work. The owner authorized sync, verification and the
upgrade to pinned v0.10.0 on 2026-12-16 and v0.10.1 on 2026-12-19.

Goal: bring `frontend/` (nsh v0.9.0 → v0.10.0) into strict visual, structural, and
interaction parity with [`docs/DESIGN.md`](../../DESIGN.md) and the frozen
React reference `web/` — specifically by (1) upgrading to nsh `v0.10.0` to
unlock shared-element transitions, swiper/carousel gesture fixes, lazy-chunk
`Combobox`, IME `isComposing`, `role="status"`, and theme `radius-*`/`text-*`
tokens, (2) landing the shared `lumilio-ui/agent` Island/Composer/Steps/Approval
moment, and (3) assembling every screen from the three DESIGN.md page grammars
(`LedgerPage`, `TablePage`, `WorkbenchPage`) and `AreaNavLayout` instead of
hand-rolled per-feature `<View>` stacks.

## Why this plan exists

Phases 1–8 of [`frontend-nsh-rewrite.md`](./frontend-nsh-rewrite.md) achieved
functional and E2E parity (all 21 ported specs passing), and the 2026-12-16 UI
hardening pass fixed tokens, dark-mode contrast, control sizes, and 390 px
overflows. However, comparing the live nsh build (`:6681`) side by side against
the frozen React `web/` build (`:6682`) revealed two structural gaps:

1. **Missing Page Grammar & Ledger layer (`DESIGN.md` §3 & §8).** `web/` builds
   pages exclusively from `web/src/components/page/` and
   `web/src/components/ledger/`. `frontend/` lacked this layer, and
   `frontend/app/Shell.tsx` wrapped every route in a blanket `p-6`, so
   `SettingsArea` had no full-height `border-r` divider and Settings/Ledger
   pages rendered as ungrouped single-column `<View class="gap-6">` stacks
   instead of 240 px two-column `Section`s with 10 px-radius hairline `Group`
   containers and `Row`s.
2. **Missing "The island" moment (`DESIGN.md` §3 Moments).** `frontend/src/features/agent/Island.tsx`
   rendered a bare `Field` + `IconButton` + in-flow `IslandTrace` instead of the
   unified spring-morphed Search/Agent pill with perimeter `RimLight`,
   `TraceStage`, `ApprovalCard`, `AgentSteps`, and `AgentComposer`.

## Non-goals

- **No changes to frozen `server/`, `web/`, or `deploy/`.**
- **No unpinned nsh upgrades.** Per Contract 4 (`frontend-nsh-rewrite.md` R1),
  keep the CLI, web component and Rust dependencies on the same release.
  The current pin is `v0.10.1`.
- **No product redesign beyond `docs/DESIGN.md`.** `web/` at `:6682` is the
  visual and behavioural reference; every deviation required by nsh is
  recorded in the parity notes below.
- **No weakening of existing unit or E2E locators.** Preserve accessible roles
  and labels (`role="link"`, `accessibilityState.current`, `getByRole` names).

## Fixed contracts & environment

- **Remote build/test host (`radxa-x4`).** All `nsh check`, `nsh test`,
  `nsh package`, and rootless `podman` commands run on `radxa-x4` via
  `compute sync radxa-x4` and `rex -S radxa-x4 do -s e0dda4 -e 'local r = rex.exec.session(...); print(r.output)'`
  (session `e0dda4` = `Lumilio Photos`).
- **Live side-by-side comparison containers on `radxa-x4`:**
  - Shared backend: `lumilio-demo-nsh-server:6680` (`localhost/lumilio-photos-demo:44d47d07`)
  - Frozen React `web/` reference: `http://192.168.68.87:6682` (container `lumilio-demo-react-web`, Caddy reverse proxy to `lumilio-demo-nsh-server:6680`)
  - nsh `frontend/` live build: `http://192.168.68.87:6681`
- **nsh v0.9.0 layout & reactivity constraints (frozen):**
  - No responsive Tailwind prefixes (`sm:`, `md:`, `lg:`). nsh 0.10 does lay
    out CSS grid (`display: "grid"`, `gridTemplateColumns` with `auto-fill`;
    `TileGrid` uses it). `Section` follows web/'s `lg:` with nsh's reactive
    `windowSize()` (two columns, a 240 px `w-60` lead, from a 1024 px
    window); `Group`/`Row` stack tabular cells below a `600 px` Ledger
    (`LedgerWidthContext`), and `AreaNavLayout` switches at `768 px`.
  - No `:first-child` pseudo-class in Taffy: `Group` wraps rows in
    `style={{ marginBottom: -1 }}` inside `overflow-hidden rounded-lg border border-border`
    and every `Row` draws `border-b border-border`, avoiding double borders
    without requiring a `first` prop.
  - No `Combobox` in lazy chunks **while on v0.9.0** (fixed in v0.10.0 by
    `longbridge/nsh#6182`; once Phase 0.5 lands and passes the packaged split-chunk
    probe, `Combobox` is unlocked in lazy chunks and `ARCHITECTURE.md` is updated).
  - No `max-h-*` on `<View>` (`gate.mjs lint`): use `<Scroll>`.
  - No top-level signal ternary `return cond() ? ... : ...` in `.tsx`
    (`gate.mjs lint`): choose inside JSX with `<If>` / `<Each>` and keep pure
    helpers in `.ts` files (e.g. `relativeTime.ts`).
  - Engine neutrality (contract 5): `Timestamp` feature-detects
    `Intl.RelativeTimeFormat` and falls back to `Intl.DateTimeFormat` on QuickJS.
  - `AreaNavLayout` items keep `role="link"` and
    `accessibilityState={{ current: active() ? "page" : false }}` for E2E parity.
  - The incremental `Shell.tsx` migration is over: `ownsLayout`, the padded
    `p-4`/`p-6` wrapper and `LEDGER_SECTIONS` are gone; every page owns its
    gutter and scroll (Phase 5).

## Guardrails & enforcement (aligning with `web/` and going beyond)

`web/` stayed faithful to `docs/DESIGN.md` because rules lived in automated
gates (`web/scripts/ui-gates.ts`) and TypeScript types rather than prose. Add
and enforce the following constraints as Phases 0.5–6 land:

### A. Parity guardrails (matching `web/` so pages cannot drift back)

1. **Page Grammar & Pattern completeness:**
   - Every routed `*Page.tsx` / `*Section.tsx` must compose one of `LedgerPage`,
     `TablePage`, `WorkbenchPage`, `AreaNavLayout`, or the centred 360 px Entry
     template. No feature-local `function Row(...)` helpers or ad-hoc
     `<Heading level={1}>` + `<View class="gap-6">` page layouts.
   - Add `frontend/src/components/collection/` (`CoverTile`, `PersonTile`,
     `EmptyState`, `CollectionState`) mirroring `web/src/components/collection/`,
     using a discriminated status union (`loading | empty | filtered-empty | error | ready`)
     so missing states fail type-checking.
   - Status pages (`StoragePage`, `ProcessingPage`) must use `LedgerPage kind="status"`,
     which requires `StatusSentence` at the type level.
   - `AreaNavLayout` on narrow viewports (`< 768 px`) should upgrade from the
     temporary wrapped chip strip to `web/`'s iOS-Settings-style root drill-down
     (section list at index, full-bleed section once chosen, breadcrumb back).
2. **DESIGN.md static gates in `frontend/scripts/gate.mjs` (ported from `web/scripts/ui-gates.ts`):**
   - Reject arbitrary/off-token font sizes and radii (once v0.10.0 `#5823`/`#5885`
     wires `theme.json` `radius-*` and `text-*` into Tailwind steps, allow only
     `rounded-sm|md|lg|full|none` and the 7 DESIGN.md type steps).
   - Reject page-flow shadows (`shadow-*` allowed only inside floating overlay
     primitives: `Menu`, `Popover`, `Dialog`, expanded `AgentIsland`).
   - Reject fact-joining separators (`·`, `•`, `|`) in feature TSX text and
     `frontend/locales/**/*.yml` — force `SpecStrip`, `DefinitionList`, tabular
     `Row` cells, or two-line name/caption.
   - Reject direct imports into `packages/ui/src/*` internals outside `packages/ui`.
   - Enforce `copy-budget` on human-facing strings (description/hint ≤ 100 EN /
     50 ZH chars; general ≤ 160 EN / 80 ZH; `…disclosure` exempt).
3. **Selection-matrix & overlay invariants:**
   - At most one `variant="primary"` (ink) CTA per surface; dialog footers fix
     Cancel left, primary right; irreversible actions use `ConfirmDialog` with
     verb+object button copy.
   - Async actions bind `pending` without changing button width; modals block
     dismissal while `pending` and render localized Problem errors inside.

### B. Beyond-`web/` guardrails (leveraging nsh v0.10.0 + Rust)

1. **Headless structural layout & style regression assertions (v0.10.0 `#6164`, `#5467`, `#5569`):**
   - Add fast QuickJS `nsh test` assertions using `app.layoutTree()` and
     `app.viewStyle` on key screens (Settings, Assets, Utilities, Viewer) to pin
     DESIGN.md geometry directly:
     - `1280 px`: Settings `AreaNavLayout` rail = `224 px` flush with top bar;
       Ledger `Section` left column = `240 px`; `Group` border radius = `10 px`
       with `1 px` border and zero shadow.
     - `390 px`: every visible node satisfies `x + width <= 390` (zero
       horizontal overflow) and interactive hit targets ≥ `28 px` (touch ≥ `44 px`).
2. **Deterministic `workCounts()` & 60 Hz frame budgets:**
   - Guard timeline scrolling, filter changes, single-item selection, and Agent
     streaming with headless `workCounts()` upper bounds (streaming chunks only
     re-render the active step; settled turns = `0` work).
   - Keep S1 (100k-asset grid) and S9 (Studio 60 Hz develop drag) budgets green
     across upgrades.
3. **Cross-platform & native-readiness discipline:**
   - Guard every Enter-to-submit input (`SearchField`, `AgentIsland`,
     `AgentComposer`, `InlineEdit`) with `KeyEvent.isComposing` (v0.10.0 `#5104`).
   - Use continuous native physics (`animation="shared"`, `Overlay.closing`,
     nested zoom-pan handoff `#6042`/`#6046`/`#6131`, spring height/rim) while
     strictly honouring `reduceMotion()` and DESIGN.md Rule 5 (nothing moves
     unless something changed).
   - Never add a browser-only `host.js` call without a matching `src/platform`
     port fallback (D10, Contract 5).
4. **Bundle & split-chunk budget gate:**
   - Add a `frontend` counterpart to `web/scripts/check-bundle-budget.ts` after
     `nsh package` to cap first-screen JS/wasm weight (preventing accidental
     static imports of `TextView`/`RichEditor`/`WebView`/shaders) and run the
     packaged split-chunk navigation probe automatically.
5. **Living gallery & updated `lumilio-ui` skill:**
   - Every new or changed primitive/pattern gets a Light+Dark specimen in
     `frontend/packages/ui/gallery` with a headless test; rewrite
     `.claude/skills/lumilio-ui/SKILL.md` for `frontend/` at cutover.

## Execution phases

### Phase 0 — Foundation: `lumilio-ui/agent` primitives & Page Grammar / Ledger layer (verified on `radxa-x4`)

Completed locally (`node frontend/scripts/gate.mjs lint` exits 0):

- **`lumilio-ui/agent` (`frontend/packages/ui/src/agent/` + `frontend/packages/ui/nsh.json`):**
  - `model.tsx`, `strings.tsx` (`AgentStringsProvider`), `RimLight.tsx` (native
    `<Canvas>` animated perimeter comet & amber wait breath), `FoldChips.tsx`,
    `AgentPicker.tsx`, `TraceStage.tsx`, `ApprovalCard.tsx`, `AgentSteps.tsx`,
    `AgentComposer.tsx`, `AgentIsland.tsx`, `index.tsx`.
  - Gallery specimen & headless tests: `frontend/packages/ui/gallery/AgentGallery.tsx`,
    `frontend/packages/ui/gallery/Agent.test.tsx`, mounted in `gallery/App.tsx`.
- **Page Grammar layer (`frontend/src/components/page/`):**
  - `PageHeader.tsx`, `LedgerPage.tsx` (with `LedgerWidthContext`),
    `Section.tsx` (240 px left column ≥ 840 px), `AreaNav.tsx`
    (`AreaNavLayout` with full-height `w-56 border-r border-border`),
    `TablePage.tsx`, `WorkbenchPage.tsx`, `SidePanel.tsx`, `index.ts`.
- **Ledger & Facts layer (`frontend/src/components/ledger/`):**
  - `Group.tsx` (`Group` + `Row` with optional `lead`, tabular `columns`,
    `state`, `action`, overflow `Menu`, `onPress`), `AttentionGroup.tsx`,
    `facts.tsx` (`SpecStrip`, `DefinitionList`, `CapacityBar`, `StatusSentence`),
    `relativeTime.ts`, `Timestamp.tsx`, `index.ts`.
- **First Settings proof (`Shell.tsx` + `SettingsArea.tsx` + 2 sections):**
  - `frontend/app/Shell.tsx`: added `ownsLayout` for `/settings/:section`.
  - `frontend/app/shell/SettingsArea.tsx`: rebuilt on `AreaNavLayout` with
    `LEDGER_SECTIONS` (`appearance`, `about`).
  - `frontend/src/features/settings/AppearanceSection.tsx`: rebuilt on
    `LedgerPage` + `PageHeader` + `Section` + `Group` + `Row`.
  - `frontend/src/features/settings/about/AboutSection.tsx`: rebuilt on
    `LedgerPage` + `PageHeader` + `Section` + `DefinitionList` + `Group` + `Row`.
  - `frontend/ARCHITECTURE.md`: documented `src/components/` in layout & import flow.

- [x] Local lint and remote v0.9.0 checks passed. Gallery passed 13/13 and app passed 110/110.
- [x] Phase 0.5 CLI and web component installed, CI archive digest verified,
  Rust and package pins updated, vendor patch removed.
- [x] v0.10.0 Chromium probe in `spikes/nsh/combobox` fetched the lazy JS
  and Combobox wasm after opening the picker and selected Kyoto.
- [x] Gallery 17/17 including the four IME paths, polite status role and
  light/dark radius, border and typography checks. A deliberately unknown
  Tailwind class made `gate.mjs strict -- nsh check` fail as expected.
- [x] Phase 0.5 warning allowlist landed in `gate.mjs` (see Phase 0.5).
  On radxa-x4: `task check` passed; headless `task test` passed (app
  110/110, every `src/` suite, API 7/7, gallery 18/18; 452 allowlisted
  upstream warnings, zero others).
- [ ] `task test:web` (final tree, 116 tests): all pass but
  `Studio.test.tsx` › "a slider changes the develop". `Storage.test.tsx`
  failed only on a saturated worker (25 s of a 30 s budget when idle) and
  passes. The Studio failure is upstream: nsh v0.10.0's web host never
  queues `Op::SetListened` for TSX component event handlers, so `Slider`'s
  `has_listeners()` gate drops `onChange` on `--target web` (reproduced on
  gallery `Slider.test.tsx` and a 30-line standalone `nsh/base` `Slider`
  app). **Fixed upstream** after v0.10.0 in `longbridge/nsh#6420` / PR
  `#6422` (merged on `main`, op 316). No duplicate issue filed.
- [x] On 2026-12-19 the v0.10.1 pin (`b799cb0`) restored Slider drag in
  Chromium on radxa-x4. Both Studio tests and the gallery Slider test
  passed without changing the tests or the app. The extra full gallery
  Web run improved from 18/23 on v0.10.0 to 19/23 on v0.10.1. Both
  versions failed the same Agent mode selection test and three IME
  tests that require `compose`, unsupported by the Web driver.
- [x] `task package` (strict, zero warnings): web runtime built in 15 min,
  `.nsh/out/Lumilio Photos` 12.7 MB. Split intact: `Shell`, `AssetViewer`,
  `controls`, `PublicSharePage`, `BootstrapScreen` and `repositories` are
  their own chunks; the nsh side modules (shader, menu, overlays, toast,
  audio, crypto) their own wasm. First screen: `app` 477 KB + `nsh.js`
  278 KB + core `nsh.wasm` 4.5 MB. The timed agent-open probe
  (`spikes/nsh/split.mjs`) needs a signed-in Server and runs in Phase 6
  against the redeployed `:6681` build.

### Phase 0.5 — Upgrade nsh toolchain from v0.9.0 to v0.10.0

Upgrade early so Phases 1–5 build directly on v0.10.0's fixes and primitives
([release notes](https://github.com/longbridge/nsh/releases/tag/v0.10.0)):

- **Toolchain & pins:**
  - Upgrade `nsh` CLI on `radxa-x4` to `v0.10.0`; update `frontend/ext/lumilio-timeline/Cargo.toml`
    (`nsh-core = "=0.10.0"`), `frontend/packages/{ui,api}/nsh.json` (`"nsh": ">=0.10.0"`),
    `frontend/ARCHITECTURE.md`, and `docs/exec-plans/active/frontend-nsh-rewrite.md` (Contract 4 pin).
  - Delete obsolete v0.9.0 workaround files: `frontend/.cargo/config.toml` and
    `frontend/scripts/patch-nsh-testing.sh` (fixed upstream by `#5115`), plus any
    Taskfile step invoking `patch-nsh-testing.sh`.
- **Breaking-change sweep:**
  - Verify `theme.json` `radius-*` (`4px` / `6px` / `10px`) now drives Tailwind
    `rounded-sm`/`md`/`lg` cleanly (`#5823`, `#5885`); drop redundant inline
    `style={{ borderRadius: 10 }}` where `rounded-lg` now matches DESIGN.md.
  - Fix any unknown Tailwind class or strict CSS style warnings surfaced by
    `nsh check` (`#5136`, `#5260`–`#6238`) under `gate.mjs strict`.
  - Audit `Combobox`/`Slider` refs if any caller reads host `ViewRef` (now
    `ref.node`, `#5632`, `#5776`).
  - Run full `frontend:check`, `frontend:test`, `frontend:test:web`,
    `frontend:package` + split-chunk runtime probe to confirm event batching
    (`#6257`), test input modality (`#5817`), and lazy-chunk `Combobox` (`#6182`)
    are all green.
- **Warning gate allowlist (owner decision 2026-12-16):** nsh v0.10.0 stays
  pinned and unpatched (no `[patch.crates-io]`, no vendored crates).
  `gate.mjs strict` still fails on every warning except one exact pattern,
  `allowedWarnings` in `frontend/scripts/gate.mjs`:
  `/^warn a signal was written in (?:a component body|an effect): .*\(reported in debug builds only\)$/`.
  It is nsh-core 0.10.0's debug-only `warn_write`
  (`nsh-core-0.10.0/src/reactive.rs:1815-1844`), which the hybrid Rust headless
  runner trips inside nsh-base 0.10.0's own `RadioGroup`/`Radio` (`roving.rs`)
  and `ToastStack`/`Toast` (`status_line.rs`). `strict` prints how many it let
  through. The message does not name the signal, so it would also hide a write
  of ours: the Phase 0.5 audit of every `effect()` in `frontend/` found two in
  `packages/ui/src/agent/RimLight.tsx` (`drawn.set` inside an effect and
  `measuredPerimeter.set` inside the tracked Canvas `draw`), now a
  `linkedSignal` and an `onLayout`-fed `computed`. The other effects write only
  in `untracked` or after an `await`; `AnimatedValue.set` is not a signal.
  **TODO:** delete the entry once an nsh release stops reporting inside
  nsh-base's `RadioGroup` and `ToastStack`. Until then, review new `effect()`
  and component-body writes by hand.
- **Worker environment for `test:web` / `package`:** besides the v0.10.0 CLI
  and `~/.cargo/bin` on `PATH`, export `CHROME_PATH` (Playwright's
  `~/.cache/ms-playwright/chromium-*/chrome-linux64/chrome`), `ZIG` (the
  `ziglang` package in `~/.local/share/lumilio-nsh/compiler`),
  `CC_wasm32_unknown_unknown=spikes/wasm-clang` and
  `AR_wasm32_unknown_unknown="$ZIG ar"` (`spikes/README.md`); zstd-sys needs
  them for the web runtime of `ext/lumilio-timeline`.
- **Immediate v0.10.0 wins to adopt right after upgrade:**
  - `role="status"` (`#5101`) on `StatusSentence` and neutral/success `Alert`.
  - `KeyEvent.isComposing` (`#5104`) guard in `AgentIsland` and `AgentComposer`
    so CJK IME Enter confirmation never submits a prompt prematurely.
  - Re-enable `Combobox` in `TagPicker.tsx` if cleaner than the custom workaround
    (`#6182`, `#5196`, `#6225`).

### Phase 1 — Wire `lumilio-ui/agent` into TopBar, Island, Panel & TurnView

Status (2026-12-16): verified on radxa-x4 with Phases 2–4 (slot 0, strict):
`task check` passed; `task test` passed (app 111/111 including the three
Agent specs, every `src/` suite including `trace.test.ts`, API 7/7, gallery
18/18; 303 allowlisted upstream warnings, zero others). The island's Done pill
is named by its text ("Done" and the step meta), as web/'s; only the chevron
is "Show the steps".

- `src/features/agent/strings.tsx` (`LumilioAgentStrings`, wraps the Shell),
  `trace.ts` (+ `trace.test.ts`: web/'s `islandTrace` / `panelStep` /
  `runningStep` on the nsh store, approval state from the receipt),
  `composer.ts` (`/` modes, lazily loaded `@` candidates, the capability
  gate: the island is search-only only when the Server says
  `llm.availability` is not `ready`).
- `stream.ts` / `store.ts` now read `tool_execution` side events into
  `Turn.tools` (web/'s tool blocks); a stopped or failed run settles running
  steps as cancelled.
- `Island.tsx` is `AgentIsland` in a 36 px `IslandSlot`; the top bar stacks
  above the page (`zIndex: 1`, nsh 0.10 native stacking only) so the 256 px
  expanded island opens over the page instead of pushing it. `TopBar.tsx`
  drops `SearchField` / `IslandToggle` / `IslandTrace`; narrow is web/'s
  search icon that expands; `⌘K` focuses the island through `islandRef`.
- `Panel.tsx` uses `AgentComposer`; `TurnView.tsx` uses `AgentSteps` for
  tool steps and `ApprovalCard` (web/'s ConfirmBlock outcome copy) for the
  paused action.
- `app/Agent.test.tsx`: the receipt test opens the steps list and selects the
  approval step (web/'s island shows the receipt there); a new test covers
  tool steps in the panel and the panel's ApprovalCard.

Reference files in `web/`:
- `web/src/app/shell/NavBar.tsx`
- `web/src/features/agent/components/TopBarIsland.tsx` (or island wrapper)
- `web/src/features/agent/components/AgentPanel.tsx` / `TurnView`

Targets in `frontend/`:
- Wrap signed-in `Shell` (or `App`) in `AgentStringsProvider` populated from
  `nsh/i18n` (`t("lumilio.*")` keys) so product copy stays i18n-driven.
- `frontend/app/shell/TopBar.tsx` + `frontend/src/features/agent/Island.tsx`:
  replace the separate `SearchField` + `IslandToggle` + `IslandTrace` with
  `AgentIsland` (one unified 36 px pill that expands to 256 px for `/`, `@`,
  trace, and approval; search-only when Agent is disabled; `⌘K`/`Ctrl K` focuses
  search via `islandRef`).
- `frontend/src/features/agent/Panel.tsx` + `TurnView.tsx`:
  - Replace `PromptField` with `AgentComposer` (shared `/` mode & `@` mention
    candidates + `RimLight` while running/awaiting).
  - Render tool/thinking steps via `AgentSteps` and pending/resolved actions via
    `ApprovalCard`.
- Verify all agent unit/flow tests and packaged web chunk split (no `Combobox`,
  P8 warm-up preserved).

### Phase 2 — Complete Settings & Administration Ledger Parity (remaining 7 sections)

Status (2026-12-16): verified (`task check` + `task test` green, see Phase 1). All nine sections
render `LedgerPage`; `LEDGER_SECTIONS` and the padded `<Scroll>` fallback are
gone from `SettingsArea.tsx`. `src/features/settings/SaveBar.tsx` mirrors
web/'s. `lumilio-ui/controls` `Switch` gained `hideLabel` (a Ledger row
names it). `AreaNavLayout` is web/'s drill-down below 768 px (`atIndex`: the
root is the section list; `settingsRedirect(path, phone)` keeps `/settings`
on a phone); the narrow top bar shows the last two crumbs so a section leads
back to Settings. Cloud's confirm copy is web/'s verb + object ("Disconnect
Family"); `app/Cloud.test.tsx` names it.

Migrate each section to `LedgerPage` + `PageHeader` + two-column `Section` +
`Group` + `Row`, adding each section id to `LEDGER_SECTIONS` in
`SettingsArea.tsx` (and deleting `LEDGER_SECTIONS` + the fallback `<Scroll>`
once all 9 are migrated). Also extract a shared `SaveBar` component in
`frontend/src/features/settings/SaveBar.tsx` matching `web/src/features/settings/components/SaveBar.tsx`.

| # | `frontend/` target | `web/` reference | Key DESIGN.md elements |
|---|---|---|---|
| 2.1 | `src/features/settings/account/AccountSection.tsx` | `web/src/features/settings/flows/account/{AccountSection,ProfileSection,SecuritySection}.tsx` | Two-column Profile `Section` (`Group` with Display name, Username, Avatar photo, Role) + Security `Section` (`Group` with Password, Authenticator app, Passkeys rows). |
| 2.2 | `src/features/settings/ai/AISection.tsx` | `web/src/features/settings/flows/ai/AISection.tsx` | Two-column Lumilio Agent `Section` (`Group` of `Row`s for enable switch, provider, model, base URL, API key + Validate button) + Lumen Intelligence `Section` (`Group` of capability `Row`s with tier-1 icons `semantic`/`video`/`species`/`ocr`/`person`) + `SaveBar`. |
| 2.3 | `src/features/settings/cloud/CloudSection.tsx` | `web/src/features/settings/flows/cloud/CloudSection.tsx` | `PageHeader` with "Add credential" action; two-column `Section` + `Group` of credential `Row`s (state `Badge`, primary action + overflow `Menu` for Disconnect/Remove). |
| 2.4 | `src/features/settings/users/UsersSection.tsx` | `web/src/features/settings/flows/users/UsersSection.tsx` | `PageHeader` + tabular `Group` (`Role`, `State`, `Last sign-in` `Timestamp`) with row action opening `UserDialog`. |
| 2.5 | `src/features/settings/server/{ServerSection,BackupSection}.tsx` | `web/src/features/settings/flows/server/*.tsx` | Unencrypted-connection `Alert`; two-column `Section`s for Health check, Reverse geocoding (`Group` + `SaveBar`), Backups (`Group` + `SaveBar` + tabular backup list), Runtime info (`DefinitionList` with monospace values). |
| 2.6 | `src/features/repositories/storage/StoragePage.tsx` | `web/src/features/repositories/flows/storage/StoragePage.tsx` | `LedgerPage kind="status"` + `StatusSentence` (with last-check caption) + `AttentionGroup` + one `Group` per Storage Location (`lead` with monospace path, `CapacityBar`, `SpecStrip` used/free/total; tabular Repository `Row`s with contextual action + overflow `Menu`) + Activity `Section`. |
| 2.7 | `src/features/monitor/ProcessingPage.tsx` | `web/src/features/monitor/flows/processing/ProcessingPage.tsx` | `LedgerPage kind="status"` + `PageHeader` (Diagnostics action) + `StatusSentence` + `AttentionGroup` for failed/stalled files + tabular Pipeline `Group` (stage, waiting, running, failed with `Count zeroMuted`, `Timestamp`). |

### Phase 3 — Library Ledger Pages Parity

Status (2026-12-16): verified (`task check` + `task test` green, see Phase 1).
`src/components/collection/` (`EmptyState`, `CollectionState` over the
`CollectionStatus` union, `LoadMore`, `CoverTile`, `PersonTile`, `TileGrid`).
nsh 0.10 has CSS grid (`display: "grid"`, `gridTemplateColumns` with
`auto-fill`), so `TileGrid` uses web/'s tracks; the v0.9 "no grid" constraint
above no longer holds. Utilities, Tags, Folders, Shared links and Insights
are on `LedgerPage`; `Shell.tsx`'s `GRAMMAR_PATTERNS` opts their routes out
of the padded wrapper. MessageCenter rows use `Timestamp`, the bell shows the
unread count, See all is a link button.

Migrate remaining Ledger pages to `LedgerPage` + `PageHeader` + `Section` +
`Group` + `Row`, and add their route kinds to `Shell.tsx`'s `ownsLayout`:

- `src/features/collections/utilities/UtilitiesPage.tsx` (single `Group` of
  clickable `Row`s with tier-1 icons and right-aligned counts; no tiles)
- `src/features/collections/folders/FoldersPage.tsx` (tree rows grouped by Repository)
- `src/features/collections/tags/TagsPage.tsx` (sortable tabular `Group` of tag + count)
- `src/features/share/SharedLinksPage.tsx` (state filter segmented/tabs with counts + tabular `Group`, Copy action + Revoke in overflow)
- `src/features/collections/insights/InsightsPage.tsx` (`Section`s of `Group`s with single straight neutral bar + tabular counts)
- `app/shell/MessageCenter.tsx` (Ledger rows inside Popover: sentence, `Timestamp`, action, "See all" → `/settings/processing`)

### Phase 4 — Table Grammar Pages Parity

Status (2026-12-16): verified (`task check` + `task test` green, see Phase 1).

- `AssetsPage` renders `TablePage scroll="content" inset`: `PageHeader`
  (title, count, the controls as actions) or the caller's header, the
  `SelectionBar` in its place while selecting, notices + `FilterChips` in
  the toolbar. A new `lead` prop carries what used to sit above the wall (an
  Event's `RouteStrip`, a folder's subfolders). Every wall route is in
  `Shell.tsx`'s `GRAMMAR_PATTERNS`.
- `TablePage` gained `inset` (keep the gutter around a self-scrolling child).
- Albums, Events, Places, People, Pinboard, Edited: `TablePage` +
  `CollectionState` + `TileGrid` of `CoverTile` / `PersonTile`
  (`PersonTile.countLabel` keeps the unit: "3 assets").
- Music: library (tracks table, album tiles, artists `Group`), album, artist
  (`SpecStrip` replaces the `·`-joined facts), playlist on `TablePage`; the
  track page on `LedgerPage` with `DefinitionList` facts. Its Save is
  secondary so Play stays the surface's one primary action.
- `PublicSharePage`: `TablePage` + `CollectionState` + `TileGrid`.

Migrate media/collection pages to `TablePage` + `PageHeader` + `SelectionBar` +
`FilterChips`, and add them to `Shell.tsx`'s `ownsLayout`:

- `src/features/assets/AssetsPage.tsx` (Table model: `TablePage scroll="content"`,
  `PageHeader` with title + muted count + 3-way segmented control All/Photos/Videos
  + quiet Sort/Scope/Filter/Select controls; `SelectionBar` replaces header on
  selection; `FilterChips` in `toolbar`; Trash retention sentence + quiet
  destructive Empty trash action)
- Collection index & detail pages: `AlbumsPage` / `AlbumPage`, `EventsPage` /
  `EventPage` (contact sheets + route strip), `PeoplePage` / `PersonPage` (64 px
  circle `leading`), `PlacesPage` / `PlacePage`, `PinboardPage`, `LikedPage`,
  `EditedPage`, `ClassifierPage`, `TagPage`, `FolderPage`, `PublicSharePage`
- `src/features/music/{MusicPage,MusicAlbumPage,MusicArtistPage,MusicPlaylistPage,MusicTrackPage}.tsx`
  (Albums cover tiles, Artists/Playlists/Tracks tables, MusicAlbumPage 200 px
  artwork `leading` header)

### Phase 5 — Workbench Grammar & Entry Screens Parity

Status (2026-12-16): structure landed and verified (`task check` + `task
test` green on radxa-x4, app 111/111). Studio (`surround="canvas"`, docked
320 px `SidePanel`), Map (thin bar), Lumen (`canvas`, 240 px `SidePanel`),
Duplicates (web/'s bar, `role="status"` sentence, `CollectionState`; one
fact a line), the viewer (`surround="black"`, on-media 360 px `SidePanel`,
the filmstrip as footer). `src/components/page/EntryColumn.tsx` is web/'s
`EntryShell` layout (360 px, 480 px first-run, no card) for sign-in,
register, bootstrap, the primary-repository gate, MFA and password change.
`Shell.tsx` has no padded wrapper.

Viewer motion (v0.10.0), landed and tested:

- **API as shipped.** `animation="shared"`, `onTransitionStart` /
  `onTransitionEnd` / `onGestureCancel` (and iOS `zoomTransition`) are
  `NavStack` page props; the viewer is not a page of a stack. Between views
  nsh 0.10 offers `sharedElement` / `sharedTransition`: a view that leaves and
  one that comes in the same commit with the same key are one element
  (`nsh-core/src/core/shared.rs`), placed at once under reduced motion.
- **Into an asset and back** (`src/features/assets/hero.ts`): `hero` says
  where the element is (`{ id, at: "wall" | "viewer" }`). A tile carries the
  key only while the element is at it (a wall of thousands carries none);
  the press arms it, the viewer's laid-out page takes it (the tile's keyed
  picture leaves as the viewer's comes in: it grows), Close on that photo
  gives it back (it shrinks into the tile), paging or the exit's end drops it.
  `moveHero` arms nothing under `reduceMotion()`. Headless frames are layout
  frames, so `app/Assets.test.tsx` holds who carries the key.
- **`Overlay.closing`.** The viewer is `lumilio-ui/overlays` `Lightbox`, an
  `Overlay` (not a dialog root, so it can share elements with the wall):
  it fades in; closing, it keeps mounted while it fades out, takes no
  Escape, back or presses (the overlay box itself is `pointerEvents: none`:
  nsh-testing's hit test, like the platforms, routes presses on its area to
  it otherwise), drops the chrome and the pager (whose pan and zoom would
  hold touches) and leaves the accessibility tree. `AssetsPage` keeps it
  through the fade; a tile pressed meanwhile opens a fresh viewer, which a
  paused-clock test holds (it failed with the overlay holding presses).
  Trade-off: an `Overlay` has no dialog focus containment, so Tab can leave
  the open viewer; Escape and the bar still close it.
- **Swiper.** ←/→ already snap with `scrollToIndex({ animated: true })`; the
  zoomable page `Scroll` inside the paging `List` relies on v0.10's native
  zoom/pager handoff (no code change); neighbours warm through
  `List.onPrefetch` (plus the settled page's ±1 and the wall's next page).

Migrate Workbench pages to `WorkbenchPage` + `SidePanel` and polish Entry
screens, then delete `ownsLayout` and the legacy `p-4`/`p-6` wrapper from
`Shell.tsx`:

- `src/features/assets/viewer/{AssetViewer,InfoPanel,InfoExtras}.tsx`
  (`WorkbenchPage surround="black"`, docked `SidePanel width={360} onMedia`,
  `SpecStrip` + `DefinitionList`). Leverage nsh v0.10.0 viewer capabilities:
  - **Into an asset and back** (`DESIGN.md` §3 Moments): shared-element transition
    (`animation="shared"`, `onTransitionStart`/`onTransitionEnd`/`onGestureCancel`,
    `#5284`, `#5633`, `#5233`, `#5828`) + `Overlay` `closing` prop (`#6151`) so
    dismissal never blocks underlying wall interaction.
  - **Fullscreen swiper / zoom carousel polish**: rely on `#6042` (inner zoomed
    scroll yields ancestor pans on web), `#6046` (blocking JS responder stops
    outer pans), `#6131` (edge-to-pager handoff), `#5565` (animated programmatic
    snap scrolls for `←`/`→`), and `List.onPrefetch` (`#5276`) for neighbour
    prefetching.
- `src/features/studio/StudioPage.tsx` (`WorkbenchPage surround="canvas"`, left
  tool rail, docked right `SidePanel`)
- `src/features/places/MapPage.tsx` (`WorkbenchPage`, docked right asset grid panel)
- `src/features/monitor/lumen/LumenPage.tsx` (`WorkbenchPage surround="canvas"`,
  docked `SidePanel width={240}`, bottom `StatusSentence`)
- `src/features/collections/duplicates/DuplicatesPage.tsx` (status sentence +
  equal-height side-by-side candidate sets)
- Entry screens (`LoginScreen`, `RegisterScreen`, `MFAPage`,
  `ChangePasswordPage`, `BootstrapScreen`): centred 360 px column on `bg`, no
  card/shadow, `Alert` with `fg` text.
- Remove `ownsLayout` from `frontend/app/Shell.tsx` once every route owns its
  grammar.

### Phase 6 — Side-by-Side Verification & Demo Redeploy

Status (2026-12-16): guardrails landed; full-suite verification on radxa-x4
in progress.

- `gate.mjs lint` enforces the DESIGN.md rules of Guardrails A2 (page
  grammar on every routed `*Page` / `*Section`, off-token radius and font
  size, page-flow shadow, `·` fact joins, `packages/ui/src` internals, copy
  budget); each rule was shown to fire on a probe file and a probe locale
  key. Fixing the joins it found: MusicSelection, DiagnosticsDialog,
  InfoExtras, ExportDialog, WidgetCard, AddRepositoryWizard (now web/'s
  "Step 2 of 4" with the step title in the body; `app/Storage.test.tsx`
  names both).
- `app/DesignGeometry.test.tsx` (Guardrails B1/B2, headless): rail 224 px
  under the top bar, Section lead 240 px at 1280, Group radius 10 / border 1 /
  no shadow, no view wider than a 390 px window on Assets, the phone
  Settings list and a section (with the breadcrumb back), and zero commits
  or layouts on a settled Ledger page. It caught two regressions, both
  fixed: `Section` switched on content width (832 px inside Settings, so no
  lead column at 1280) and `PageHeader` actions overflowed 390 px (now
  `max-w-full`).
- **Signed-in capture coverage on radxa-x4**. The run produced 240
  screenshots (120 pairs across `:6681` and `:6682`). Only about eight
  static screenshots were inspected. Automated overflow checks covered
  more pages but could not detect missing content or interaction states.
  The 96 follow-up captures of Storage, Account, the viewer and Island
  also do not establish visual parity. Specific changes in that pass
  included the Storage Locations section, relative times and capacity
  track, narrow Ledger stacking, viewer insets and Share placement.
  The demo had no ready LLM, so signed-in captures showed search only.
  The Storage name truncated at 1280 px. The missing Playlists tab, brand
  mark, Upload label and Entry content are addressed in the source pass.
- **Agent Island gallery comparison** (2026-12-17, radxa-x4): the ten
  discrete island states of web/'s `/__ui` gallery (pill: search,
  search-only, agent with chips, running, done; expanded: `/` picker, `@`
  picker, approval, done detail, trace list) now have an nsh twin,
  `packages/ui/gallery/IslandStates.tsx` (web/'s sample data copied to
  `agentSamples.ts`, mounted in `App.tsx`, alone in `IslandStatesHost.tsx`,
  covered by `Agent.test.tsx`). Captured side by side at 1280 and 390 px,
  light and dark (web/ under `vp dev`, nsh through `app.screenshot` with
  `--target web`). Those stills were compared then; the 2026-12-17
  second pass did not re-capture them (it found the pickers' arrow, Tab and
  Escape keys never ran, see below). Fixed from it: Stop is a filled square (island and
  composer), the picker heading is web/'s uppercase `text-label`, picker
  rows have no gap between title and subtitle (the fourth mode fits
  again), and the Settings rail group labels are uppercase too (the
  sidebar test now waits for `PERSONAL`, the text as drawn).
  Kept on purpose: nsh highlights the picker's active row on open; web/'s
  `GlideHighlight` means to (opacity 1) but measures 0 × 0 on first paint,
  so web/ shows no highlight until the pointer or an arrow moves it.
  Not comparable from stills: the rim light (animated in both).
  **Decided by the owner (2026-12-17):** (1) Send stays disabled while the
  `/` or `@` picker is open; nsh does not copy web/'s bare `/` / `@`
  submit (a web/ bug, not a parity target). (2) The app bundles Inter
  like web/: see "Inter" below.
- **Inter** (2026-12-17): web/ loads `@fontsource/inter` 400/500/600
  (Latin); the nsh app registered no font, so Chromium fell back to a
  system sans without a medium face, on every screen. `app/fonts.ts` now
  imports the same three files from the pinned `@fontsource/inter` 5.3.0
  (a frontend dependency, the package Studio's font faces come from), so
  nsh registers them before the first frame, and `theme.json`'s
  `font-sans` (web/'s stack: Inter, PingFang SC, Microsoft YaHei, Noto Sans
  SC, system-ui) makes Inter every text's default. CJK falls back to the
  platform's fonts as on web/ (checked on `:6681`, zh). An app ships only
  files inside its own directory, so the fonts belong to the app; the
  `lumilio-ui` gallery keeps the system font. **Cost:** +325 KB on the
  first screen, 72 KB of fonts plus nsh's WOFF decoder (+252 KB in
  `nsh.*.wasm`), which a font registered before the first frame pulls into
  the core: 5,626,469 B of the 5,900,000 B budget. If the headroom is
  needed later, Latin TTFs (no decoder) would trade it for larger font
  files. `bundle-budget.mjs` now decodes `index.html`'s URL-encoded paths
  (a pnpm store path's `+` is `%2B`).
- `scripts/bundle-budget.mjs` runs at the end of `task frontend:package`
  (Guardrails B4): 5.30 MB of a 5.9 MB first screen on the Phase 0.5 build
  (5.63 MB with Inter, 2026-12-17),
  `Shell` and `AssetViewer` split, side modules off the first screen.

1. Run full frontend gates on `radxa-x4`:
   - `node frontend/scripts/gate.mjs lint`
   - `task frontend:check`
   - `task frontend:test`
   - `task frontend:test:web`
   - `task frontend:package` + split-chunk runtime probe
2. Rebuild/redeploy the live nsh demo container on `radxa-x4` (`:6681`).
3. Run Playwright visual/layout comparison between `:6681` (nsh) and `:6682`
   (React `web/`) across Settings (all 9 sections), Assets, Utilities, Storage,
   Processing, Viewer, Music, and Agent Island in Light & Dark, English &
   Chinese, 1280 px & 390 px.

## Validation boundaries

This plan is done when every check below passes:

- **Grammar coverage:** Every signed-in page in `frontend/` renders through
  `LedgerPage`, `TablePage`, or `WorkbenchPage` (and `SettingsArea` through
  `AreaNavLayout`), and collection screens use `src/components/collection/`
  (`CollectionState`, `CoverTile`, `PersonTile`, `EmptyState`); `Shell.tsx` has
  no blanket `p-6` page wrapper.
- **Automated guardrails:** `frontend/scripts/gate.mjs` enforces the ported
  DESIGN.md static rules (page grammar, off-token radius/font/shadow,
  fact-separator, `packages/ui` internal-import boundary, copy budget), headless
  `app.layoutTree()` / `app.viewStyle` structural tests lock key geometry at
  1280 px & 390 px, and `workCounts()` + packaged bundle/split-chunk budget
  checks pass.
- **DESIGN.md §9 checklist:** Across Light & Dark, en & zh, 1280 px & 390 px:
  - Settings & Ledger pages show 240 px two-column `Section`s on wide viewports
    and hairline `rounded-lg` `Group` boxes with aligned `Row`s.
  - Status pages (`StoragePage`, `ProcessingPage`, `LumenPage`) open with a
    `StatusSentence` and conditionally mount `AttentionGroup` only when items
    need attention.
  - Top bar renders the unified `AgentIsland` (`lumilio-ui/agent`) and the
    Agent panel uses `AgentComposer`, `AgentSteps`, and `ApprovalCard`.
  - No raw hex/palette colours, no `nsh/base` in features, no `max-h-*` on `<View>`,
    zero `gate.mjs` or `nsh check` warnings (including v0.10.0 unknown-class checks);
    `nsh` pinned cleanly at `v0.10.0` with `patch-nsh-testing.sh` removed.
- **Zero regressions:** All headless tests, `--target web` tests, `packages/ui`
  gallery tests (`App.test.tsx`, `Agent.test.tsx`), and ported E2E specs pass on
  `radxa-x4`.

## Session handoff notes (2026-12-16, end of day)

- **Branch:** `spike/frontend-nsh-phase-0`, all work uncommitted.
- **Verified on radxa-x4 (slot 0, strict gates):** `gate.mjs lint`;
  `task check`; `task test` 116/116 + every `src/` suite + API 7/7 + gallery
  18/18 (324 allowlisted upstream warnings, zero others); `task package`
  with `bundle-budget.mjs` (5.30 MB of 5.9 MB, split intact); `task
  test:web` all but the upstream Slider drag (Phase 0.5 checklist).
- **`:6681` redeployed** with the final build (`app.ff2e548eca.js`) by
  copying `.nsh/out/Lumilio Photos` into `lumilio-demo-nsh-caddy:/srv`
  (the image bakes `/srv`; no new container).
- **Worker environment** for `test:web` / `package`: see Phase 0.5.
- **Side-by-side comparison** against `:6682` ran signed in with
  credentials the owner supplied in the session (never written to a file);
  findings are reported in the session, not here.
- **Next:** report the Slider drag upstream; viewer focus containment
  (Phase 5 trade-off); the copy and visual deltas the comparison found.

## Session handoff before the source audit (2026-12-17)

- **Owner decisions:** Send stays disabled while the `/` or `@` picker is
  open; the app bundles Inter 400/500/600 within the first-screen budget
  (details under Phase 6, "Agent Island gallery comparison" and "Inter").
- **Earlier radxa-x4 run (slot 0, strict gates)**
  `gate.mjs lint` clean; `task check` ok; `task test` app 116/116, every
  `src/` suite, API and gallery 19/19 (324 allowlisted upstream warnings,
  zero others); `task package` ok with `bundle-budget.mjs`: 5,626,469 B of
  5,900,000 B, `Shell` / `AssetViewer` split, side modules off the first
  screen; `task test:web` app 115/116, the one failure the upstream Studio
  Slider drag (unchanged), and its second step, which the task skips after
  that failure, run on its own: all 48 `src/` suites pass in Chromium.
- **`:6681` redeployed** from that package (`app.0530e0d1dd.js`; Inter
  served from `assets/node_modules/.pnpm/@fontsource%2Binter@5.3.0/...`).
  Signed-out captures against `:6682` (1280, light and dark, en and zh):
  the same Inter glyphs and medium weights, CJK on the platform's fonts,
  no overflow.
- The earlier review missed the Entry copy and transport warning. The
  next pass includes those gaps and the Music library.

## Source audit and fixes (2026-12-17)

The review started with shared controls and shell code. It then traced
feature screens to their React components, translation keys, data sources
and state branches. A translation-key inventory helped locate omissions.
Dynamic keys, decomposed components and different platform APIs mean that
an inventory alone cannot certify a screen.

### Shared UI and frame

- Compared the button, input, selection, menu and overlay implementations
  in `packages/ui/src` with `web/src/ui`. Restored outline, hover, pressed,
  focus and disabled treatment and checked menu state.
- Compared the two shells including SideBar, TopBar, AccountMenu,
  MessageCenter, SystemStatusLine and SettingsArea. Restored the logo,
  uppercase groups, orange current indicator, row feedback, labelled
  Upload button, platform shortcut and account identity and actions.
  Navigation retains link roles and current state.

### Screens and flows

- **Auth**. Traced Login, Register, Bootstrap, repository setup, MFA and
  password change against the auth flows. Restored the shared mark and
  Entry guidance, username placeholder, hint and transport warning.
- **Map, Places, People and Events** (Map, Places and the Assets wall
  below were not re-opened by the second pass). Compared the collection flows,
  scope controls, geocoding states and event actions. The header sums
  cluster photo counts. The four-column Visible area grid has its own
  loading, retry, empty, paging and viewer paths. It docks at the right
  on wide screens and below the map on phones. The generated Leaflet
  page applies the dark filter to tiles alone. Kept direct marker open
  and cluster zoom alongside the selected-place scope for existing E2E.
- **Assets**. Compared browse, wall, filter and viewer flows. Added query,
  filtered and similar-result feedback, retry and explicit location
  permission handling. Selection and viewer changes contribute to Agent.
- **Settings, repositories and monitor**. Reviewed the nine Settings
  sections, Storage setup, Processing and Lumen. Added user and setup
  guidance. The Storage truncation and uncommon diagnostic states still
  need render coverage.
- **Collections and sharing**. Reviewed Albums, Folders, Tags, Utilities,
  Duplicates, Insights and Share. Updated link feedback, shared scope
  selection and public photo navigation with permission-aware download.
- **Music**. Added the Playlists landing tab and creation flow, covers,
  counts, track filters, sorting, paging and playback actions.
- **Studio**. Checked the editor and develop controls. The Chromium
  slider failure remains tracked separately below.
- **Agent**. Compared the context store, browse and viewer contributors,
  Island and AgentPanelView. Both composers share removable chips. Sending
  snapshots active asset IDs and clears exclusions. New conversation
  clears the thread. Sign-out also clears contributors and pending work.
  Added welcome content, status, usage, maximise and restore, and a
  persisted 320–640 px dock width with drag and keyboard adjustment.
  Send stays disabled with a picker open and its first row is highlighted
  immediately.

## Systemic classes and second source pass (2026-12-17)

### Systemic classes, fixed at the root

1. **Tables and column heads.** `lumilio-ui/controls` `TableHeaderCell` draws
   web/'s `text-label` (11 px, upper case, tracked) through `LabelText`, with
   web/'s invisible sort chevron so a sortable head keeps its width. Tags,
   Music (tracks, playlists, artists), Diagnostics, Activity, Recovery and
   Folders use the shared `Table` or the Ledger `Group`; the feature-local
   `marginBottom: -1` hacks are gone (the shared `Group`, `HairlineList` and
   `Table` own their dividers). A pressable `TableRow` stays a row (a press
   layer under the cells; cells holding a control are `interactive`);
   `TableSectionRow` is web/'s "Disc 2" row.
2. **Group column alignment.** nsh 0.10 has neither `subgrid` nor
   `display: contents`, so `Group` keeps web/'s tracks itself: each row
   measures what it puts in an `auto` track (the state badge, the action, a
   column without a width) in an `onLayout` listener, and every row and the
   header take the widest. Columns without a width size to their widest
   cell, as web/'s `auto` (the 108 px default is gone). `Row onPress` is
   web/'s stretched row link (leading slot and action stay pressable).
   `app/DesignGeometry.test.tsx` holds it on `app/Group.fixture.tsx` (a row
   with a badge and an action between two without): against the old Group
   it failed (`row-b 184+72` instead of the header's `385+72`), against the
   new one it passes. **Processing** turned out not to fit a Group: at
   1280 px its pipeline is ~510 px wide, and four fixed columns plus a
   reserved badge track left the stage names 0 px; the old Group had wrapped
   the badge onto its own line. web/ draws it as `PipelineTable` (a Table,
   the badge after the stage's name, the unit as a caption, Running dropped
   below a 384 px table and Last activity below 480 px), and so does the
   port now.
3. **Label type.** `LabelText` / `labelStyle()` in `lumilio-ui` are the one
   owner of the 11 px step (no 0.06 em tracking in Chinese, as web/'s
   `:lang(zh)`): Group/Table heads, SpecStrip and DefinitionList labels,
   page eyebrows, AreaNav and SideBar groups, wall date headers, menu
   headings, the bell's count, the agent picker and approval labels.
4. **Interactive states and ARIA.** `Link` / `TextLink` carry hover, pressed
   and focus for every link; tiles press their cover 3% smaller with no hover
   effect (web/). The three alertdialogs are `ConfirmDialog`s, which now take
   a body, `confirmDisabled`, an inline `error`, and an `onConfirm` promise
   that keeps them open and undismissable until it settles. FacesDialog
   follows web/'s toggle tiles (`aria-pressed`), not a checkbox.
5. **Spacing, copy, colour.** Processing stage captions; web/-styled `Tabs`
   (words 20 px apart, ink underline, count only above zero and in the tab's
   name); every `<Text>` names a theme colour (ErrorBoundary and the Storage
   sentence did not).
6. **Gates** (`gate.mjs lint`, each shown firing on a probe file): no
   hand-rolled `role="table|row|cell|columnheader|alertdialog|checkbox"` and
   no `marginBottom: -1` in `src/features`; no bare `<View role="link">` and
   no `token("text-label")` in `app/` and `src/`; every `<Text>` has a theme
   colour class (`*.test.tsx` / `*.fixture.tsx` and data colours exempt);
   the page-grammar rule reads code, not comments (MFAPage and
   ChangePasswordPage had passed on a comment), and accepts `EntryShell`.

Also from the pass, in shared code: Dialog widths are web/'s 400/520/720 px
and every dismissible dialog has web/'s close button (named by the app's
`UIStrings`, provided in `app/App.tsx`); Cancel is outline; Field labels are
web/'s body-strong `fg` with a quiet asterisk, the hint above the error, the
error with its icon; a pending button's spinner is decorative (its name was
said twice); a pressed ghost IconButton only takes `accent-text`;
`Skeleton` fills its column by default; `SpecStrip` is one row of
`minmax(0, 120px)` slots; the entry column is top-aligned below 640 px; the
`/` and `@` pickers bind their arrows, Tab and Escape with `keymap`
(`onKeyPress` reports only typed text, Backspace and Return, so they never
ran). Codex's half-edit (`RegistrationFields.tsx`, a dynamic i18n key that
failed `nsh check`) is finished on web/'s PasswordStrength and RecoveryCodes.

### Source pass by domain (web/ TSX opened beside each port)

- **Settings** (Account incl. its dialogs, Appearance, AI, Cloud, Server,
  Geocoding, Backups, About, SettingsArea; Users not re-opened). Restored
  the Password dialog, passkey support messages, Group/Row dialogs, link
  actions in About, pending and disabled states, savedFlag.
- **Monitor and Lumen** (ProcessingPage, PipelineTable, FailedStage,
  Diagnostics/QueueList, LumenPage and its bar/panel/reindex dialog).
  5 s polling as web/'s `refetchInterval`, CollectionState states, header
  buttons, FailedStage on Ledger rows, Lumen frame/bar/foot/panel.
- **Collections and share** (Albums + form dialog, Tags/Tag page,
  Folders/Folder page, Utilities, Edited, Favourites, classifiers,
  Insights, Duplicates, Shared links, Share dialog, Public share). Scope
  everywhere web/ has it, Duplicates rebuilt, Shared links Tabs/menus,
  Public share justified rows; Download there was a GET to a POST-only
  endpoint and could never work (now `downloadPost`).
- **Studio** (workspace, editor, top bar, tool rail, panels, status bar,
  crop, frame/templates, text, export). Rebuilt on web/'s Workbench layout.
- **Auth** (Entry shell, browser-security notice, login/registration/
  bootstrap/MFA/password change/primary setup, PasswordStrength,
  RecoveryCodes, CopyButton, OneTimeCodeInput, TOTP/passkey setup).
- **Music** (library, album/artist/playlist/track pages, track table, sort
  menu, like/favourite/rating, artwork, pagination, dock, Now playing,
  queue, lyrics). Tabs are web/'s tab list (the test presses
  `role:tablist`); artwork never shows an icon stand-in.
- **Storage, viewer, people, events, upload, pinboard** (Storage panel and
  its dialogs, ScanHistory, Details, Info panel parts, TimeJump, Person
  page, Merge, Event page and edit dialog, upload dialog and tray,
  Pinboard).
- **Agent context bus and panel** (contextStore, browse and viewer
  contributors, AgentPanelView/ChatDock/panel and island stores,
  availability). A dropped chip returns for new context (web/'s
  unregister-on-change), five availability states read again while the
  panel is open, New conversation keeps the composer, web/'s unavailable
  panel and connection alert.

**Second pass completed (2026-12-18):** opened and audited every screen
listed above against its `web/` reference (`MapFlow`/`PlacesPanel`,
`PlacesFlow`, `BrowseHeaderControls`/`AssetsSelectionBar`/`FilterTool`,
`UsersSection`/`UserDetailDialog`/`ResetAccess`, `AddRepositoryModal`,
`RepositoryCandidateModal`, `EventMergeDialog`/`EventMoveModal`/`EventAddMediaModal`,
`AssetViewerActions`, `MusicAgentResult`, `ChatMessages`, `AgentPicker`).

- **Fixed in this pass:**
  - `UsersSection.tsx`: `Dialog` `dismissible`/`error`/`description` (`@username`),
    Cancel `secondary`, Save `pending`, `Group`/`Row` `Timestamp` rows for
    Last sign-in & Created, `ConfirmDialog` awaits `resetAccess()` with
    inline `resetFailure`, temporary password `Copy` via `Clipboard.writeText`.
  - `MusicSelection.tsx`: `bounded` shown only when `truncated` is true,
    checkboxes & Move up/down hidden in read-only `ApprovalCard` mode and
    disabled while `disabled`, rows clickable to audition from that track,
    bordered `<Scroll>` list with hairlines/hover, `hideLabel` compact inputs
    with Enter submit, `role="status"` / `role="alert"` load/error states.
  - `AddRepositoryWizard.tsx`: `dismissible`, `error` prop, Back `secondary`,
    Create `pending`, `required` fields, `Disclosure` for advanced storage
    folder, `DefinitionList` + `role="status"` `Spinner` in Review step.
  - `CandidatesDialog.tsx`: `size="lg"`, `dismissible`, `pending`, Back/Close
    `secondary`, `Group`/`Row` with `candidateTone` badges, `Skeleton` loading,
    retry on error.
  - `EventDialogs.tsx`: fixed `AddToEventDialog` `w-160` narrow overflow
    (`w-full min-w-0` in `size="lg"`), added `busy`/`pending`/`dismissible`/
    `error` prop and `secondary` Cancel across Merge/Move/Add dialogs.
  - `ViewerMoreDialogs.tsx`: `AlbumPickDialog` uses `Group`/`Row` with
    per-row `pending` Add button, `dismissible` and inline `error`;
    `RetryProcessingDialog` uses `dismissible`, `error` prop, `pending`,
    `secondary` Cancel and `LabelText` category headings.
  - `FilterTool.tsx` / `AssetsPage.tsx`: `Popover` `align="end"` + `title`;
    `Add tags` dialog `size="sm"` with `secondary` Cancel; `Add to Album`
    dialog `size="md"` with hairline rows; `ConfirmDialog` awaits
    `runConfirmed()`.
- **Remaining / intentional deltas noted for cutover:**
  - `UsersSection`: `AvatarPickerDialog` not yet ported; Reset access is
    hidden for self (matches `app/Users.test.tsx`).
  - `MapPage` / `PlacesPage`: `MapPage` shows `Spinner` instead of a 12-cell
    `Skeleton` grid while loading and does not cap stacked phone panel height
    (`max-h-[45dvh]`); `PlacesPage` lacks loading `Skeleton` tiles and keeps
    `Open Map` (switches to `Map` when empty and non-admin/geocoding on).
  - `AssetsPage`: phone header wraps controls instead of collapsing them into
    `web/`'s `View` menu; `searchByImage` is always offered rather than gated
    on semantic analysis; `Add to Album` / `Add tags` dialogs lack server-side
    in-dialog pending/error states (`useSelectionActions`).
  - `AddRepositoryWizard`: creatable candidate folder chips and
    `Select` fallback when > 5 Storage Locations are not yet ported.
  - `CandidatesDialog`: `focusDirectoryName` highlight and
    `PortableFactsNote` are not yet ported.
  - `TurnView` / `Panel` / `AgentPicker`: `TurnScope` context badges omit
    counts; dropped mentions show warning lines below instead of icon + tooltip;
    `Panel.tsx` lacks `followLatest` auto-scroll; `Turn` stores tool calls
    separately from `text` so interleaved tool/text segments flatten;
    `AgentPicker` keeps instant highlight instead of `GlideHighlight` stagger.
  - **Signed-in `:6681` vs `:6682` captures** (`69168dac` / `app.8d0507b604.js`,
    60 shots total across Light/Dark, en/zh, 1280/390; zero horizontal overflow
    on every view, `viewer-info`, `viewer-more`, `places`, `map` (Light & Dark),
    `music` (1280), `settings/storage`, `settings/processing`, `settings/server`,
    and `settings/appearance` visually match `web/`):
    - `settings/server` logs `404 /api/v1/settings/backup-restores/latest`
      identically on **both** `:6681` and `:6682` (no restore record in demo DB).
    - **New defects caught:** `UsersSection` truncates `lumilio-de...` and wraps
      `@lumilio-demo` at 1280 px (and borders `Active` instead of plain check +
      text); `MusicPage` Playlists table truncates `Like...` at 390 px (fits in
      `web/`); `AddRepositoryWizard` Step 1 omits `Cancel` beside `Next` and the
      `"Family Media"` placeholder; `AssetsPage` toolbar wraps `Select` onto a
      second row at 1280 px because `Search by image...` is always rendered.
    - **Follow-up capture gap:** `:6681` `light-zh-1280` remained in English
      because `nsh` does not expose `pref:language` in `localStorage` and the
      radio click did not switch locale — re-verify Chinese rendering after
      Phase 3 redeploy.

**web/ bugs not copied:** health-check Reset to 5 s (default is 30 s); the
raw role in the permissions sentence; silent failures of the backup
schedule, Back up now, event/people rebuilds; enabling the Agent or
Validate with no provider; the avatar and cover pickers' doubled titles; a
validation error shown twice; "No" passkeys before the answer loads;
Studio's Duplicate keeping the layer id, "Saved" over a newer edit, empty
Undo steps from Reset and an un-cleared Reset border; a second pin Remove
cancelling the first; the upload dialog flashing "unavailable" while
Repositories load; the browse exclusion clearing on every page load; a
stale `?offset` stranding Music pagination; the public share's Download
(see above).

**Trade-offs (engine or 1–2 px):** no `subgrid` (measured tracks, above);
Processing drops Last activity below a 480 px table where web/'s
container query says 512 (the port's table is ~510 px at 1280); no filled
icons (liked, favourite, rated show as pressed/accent outlines); links wash
instead of underlining on hover; no shadow on the docked Agent panel and
the upload tray (the page-flow shadow rule); playlist reorder by Move
up/down instead of dragging; Studio's compare toggles instead of hold, its
slider values are text, colour wells are swatches plus hex; upload's
"offline" is the Server being unreachable (no `navigator.onLine` under
contract 5); 12 px mono for web/'s 12.5 px.

**Answered by the owner (2026-12-17):** (1) the viewer info panel's
single-photo map: yes, and the map is no longer a WebView (OpenStreetMap
blocked its tiles; [frontend-nsh-idioms.md](./frontend-nsh-idioms.md) M1,
done there); (2) upload tray Pause/Resume/Retry, the job queue and the
speed graph: yes (idioms plan, Phase 4); (3) Now playing's background from
the artwork: later (web/'s neutral fallback stays).

### Verification (radxa-x4, slot 0, nsh v0.10.0, final tree)

- `gate.mjs lint` clean; `task check` (strict, app + API tests + gallery)
  clean.
- `task test`: app 121/121 (incl. the new Group fixture test), all 44 `src/`
  suites, API 7/7, gallery 22/22 (incl. the picker keys, ledger parts and
  async confirm); 335 allowlisted upstream warnings, no others.
- `task test:web`: app 120/121. The failure is the upstream `Slider` drag
  (Studio "a slider changes the develop"), rerun alone on an idle worker
  with an instrumented copy: the thumb is on screen, the drag leaves the
  value unchanged; the assertion is unchanged. The task then skips its `src/`
  step, run on its own: 44/44 in Chromium.
- `task package` (strict): 12.9 MB; first screen 5,644,218 B of 5,900,000 B
  (`app.js` 484,113 B of 560 KB, +17.7 KB on the previous build); split and
  side modules hold.
- The Group test was shown failing on the old Group first (`row-b 184+72`
  where the header is `385+72`).
- `:6681` redeployed twice (`podman cp` into `lumilio-demo-nsh-caddy:/srv`):
  the second, `app.88f8719658.js`, after the visual check found two-line
  table rows ~68 px tall where web/'s are 48 (TableCell padding).
- Visual check: Auth on `:6681` signed out (1280 and 390, light, dark, zh).
  Processing, Tags and Music from the same package on a throwaway Server
  (the probe harness's own admin, empty library: Tags shows its empty
  state, Music its Liked row and empty tabs); signed-in pages were not
  captured on `:6681` itself (no demo credentials in this session).
