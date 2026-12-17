# Decision: frontend (nsh 0.9) UI, reactivity, and responsive parity contracts

Status: implemented, 2026-12-16. This record extracts the durable decisions of
the `frontend/` UI, reactivity, and parity hardening plan, which ran against
`nsh v0.9.0`, `web/src/ui/`, and Light/Dark Playwright audits before deleting
its plan on completion. It extends [the UI system decision](2026-11-30-ui-system.md)
and [the web UI hardening decision](2026-12-01-ui-system-hardening.md) onto the
nsh rewrite.

## Problem

An audit of the packaged `frontend/` build against frozen `web/` in Light and
Dark mode (1440×900 and 390×844) plus headless/web test probes surfaced four
systemic defect classes:

- **Stateful subtrees lived inside high-frequency ternaries.** `App.tsx` read
  `path()` inside its outer ternary, unmounting `Shell`, `SideBar`,
  `SystemStatusLine`, and `MapPage`'s `<WebView>` on every navigation or map
  pan/zoom query update. `AssetsWall.tsx` read `state()` and `rows().length` in
  the ternary wrapping `<List>`, snapping scroll position back to `0` on
  `loadMore()`.
- **Bounded lists used `<View class="max-h-*">` without `<Scroll>`.** Eight
  popovers and dialogs (including `TimeJumpControl`, `MessageCenter`,
  `AssetsPage` Add-to-Album, `ScanHistoryDialog`, `FacesDialog`, `PersonPicker`,
  `EventDialogs`, and `PlayerDock`) spilled rows outside their cards instead of
  scrolling inside a single scroll owner.
- **Theme tokens, `nsh/base` wrappers, and dark-mode contrast drifted from
  `DESIGN.md` and `web/src/ui/`.** `frontend/theme.json` bound `primary` to
  orange instead of ink (`fg`/`ink-fg`); `<Input>`, `<TextArea>`, `IconButton`,
  and bare `<Icon>` omitted explicit semantic foreground tokens (producing
  black-on-dark controls at 1.18 contrast); `Button`/`IconButton`/`Toast`
  rebuilt pressables from `<View role="button">` instead of `nsh/base` `Button`;
  `Progress` forwarded `0..1` fractions into a `max=100` bar; `Switch` relied
  solely on `:checked` pseudo-classes on its thumb; and control heights diverged
  (`28 / 34 / 36 px`) across toolbars.
- **Narrow viewports (`< 768 px`) kept the 220 px desktop sidebar pinned open**,
  crushing content and clipping toolbars, and detail headers (`AlbumPage`,
  `EventPage`, `PlacePage`) lacked nested breadcrumbs and right-aligned actions.

## Decision

1. **Ink primary CTA, orange reserved for accent/selection/focus/progress.**
   `frontend/theme.json` maps `primary` / `primary-foreground` to ink (`fg` /
   `ink-fg`) with dedicated `primary-hover`, `primary-active`, `active`,
   `destructive-hover`, and `destructive-active` tokens in both light and dark
   palettes. Orange remains on `accent`, `ring`, and `sidebar-primary`.
2. **`lumilio-ui` wraps `nsh/base` controls on one `ControlSize` scale.**
   - Interactive triggers (`Button`, `IconButton`, `Pressable`, interactive
     `ListItem`, `Toast` actions) wrap `nsh/base` `Button`. The sole intentional
     exception is `AssetsWall`'s outer `Tile` (`<View role="button">`) when it
     nests an interactive stack-badge `<Pressable>` so HTML never nests
     `<button>` inside `<button>`.
   - `ControlSize = "sm" | "md" | "lg"` maps uniformly to `h-7` (28 px) / `h-8`
     (32 px) / `h-10` (40 px) across `Button`, `IconButton`, `Field`,
     `PasswordInput`, `SearchField`, `Select`, and `SegmentedControl`.
   - Every input, icon button, and popup binds explicit `text-fg*` / `bg-*`
     semantic tokens, and `App.tsx` sets `text-fg` at the root.
   - `Switch` and `Checkbox` bind `props.checked` explicitly onto track/thumb
     and indicator classes (`ml-4` / `ml-0` with transitions on `Switch`) so
     state renders identically across web, native, and headless engines.
   - `Progress` normalizes `0..1` fractions (`<= 1`) and `0..100` percentages
     into `0..100` for `BaseProgress` and exposes `tone="accent" | "neutral"`.
   - All icons come from `<Icon />` (no literal `×`, `›`, or `♪` glyphs);
     `Dialog` bounds height (`maxHeight: "85%"`) with internal `<Scroll>` and a
     platform-aware backdrop; `Select` enforces trigger width and scrolling.
3. **Coarse-signal `<If>` / `<Each>` boundaries and single scroll owners,
   enforced by `frontend/scripts/gate.mjs`.**
   - Stateful subtrees (`Shell`, `SideBar`, `List`, `WebView`, `Scroll`) mount
     behind coarse boolean/discriminator `computed()` signals with `<If>` (never
     high-frequency ternaries reading `path()`, `loadingMore`, or `rows().length`).
   - `List` `keyExtractor` uses domain/stable keys (never array indices).
   - Growable height-bounded regions use `<Scroll class="max-h-*">`, never
     `<View class="max-h-*">`.
   - Async data fetches driven by reactive keys use `resource()` or explicit
     sequence/cancellation guards rather than unguarded `effect()` promises.
   - `frontend/scripts/gate.mjs lint` statically rejects `<View ... max-h-*>`
     and ternary expressions directly wrapping `<List>`, `<WebView>`, or
     `<Shell>`.
   - `frontend/app/ParityRegression.test.tsx` locks shell mount stability across
     route/query changes, `MapPage` zoom stability, `AssetsWall` scroll
     preservation across `loadMore()`, and `TimeJumpControl` bounded scrolling.
4. **Adaptive Shell and unified page header spines.**
   - Below 768 px (`Shell.tsx` `onLayout`), `SideBar` collapses into a flush
     left `Sheet` drawer (`padded={false} hideHeader`), `TopBar` switches to a
     drawer menu button + expandable search, and `SettingsArea` collapses its
     sub-navigation horizontally.
   - `AssetsPage` separates function headers (`AlbumPage`, `EventPage`,
     `PlacePage`, `PersonPage`) into a full-width top row with nested
     `useBreadcrumbs` and right-aligned actions above a `size="sm"` toolbar row
     constrained with `min-w-0 max-w-full flex-wrap`.

## Alternatives that lost

- **Keeping `primary` orange in `theme.json` and adding a separate `"ink"`
  variant.** Left every default primary CTA (`Continue`, `Add Repository`,
  `Apply`) out of alignment with `DESIGN.md` and required touching every call
  site; fixing the semantic token at the theme layer aligned the entire app.
- **Relying only on CSS `:checked` pseudo-selectors on `BaseSwitch`'s thumb.**
  `checked:translate-x-4` did not displace the inner thumb in `nsh v0.9.0`'s web
  runtime; binding `props.checked` directly to `ml-4` / `ml-0` with transitions
  works identically in Chromium and headless layout tests.
- **Ad-hoc per-page scroll fixes without a static gate.** Without `gate.mjs`
  rejecting `<View max-h-*>` and ternaries around `<List>`/`<WebView>`/`<Shell>`,
  future features would reintroduce overflow and scroll-reset regressions.
