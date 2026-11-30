# UI system hardening after the light-table rebuild

Status: active, created 2026-11-30 from a hands-on review of the rebuilt web
app (ten observations by the owner, then an audit of every main page at
1440 × 900 light and dark and at iPhone 13 width, plus runtime probes of
overlay, viewer, and layout behaviour). Phases 0 to 3 landed on 2026-11-30 on
`claude/modest-bohr-nbk0bj`; Phase 4 (the Assistant entry) waits for the
owner's choice of direction. Follow-ups found on the way are listed under
"Open".

Goal: each observation is fixed at the layer that produced it, so the same
class of defect cannot be written again; every sibling the audit found is
fixed with it. This plan does not change the three grammars, the page
verdicts, or the tone of [DESIGN.md](../../DESIGN.md), except where a
section below says so.

## Diagnosis: seven systemic causes

Each observation is listed under the cause that produced it. "Found" items
came from the audit, not from the owner's list.

### 1. Motion is hand-written per component, not a system

- **Overlay exit lag (owner 0).** Every popup class lists
  `transition-[opacity,transform]` but animates `scale-95`. Tailwind 4
  draws `scale-*` and `translate-*` with the individual `scale` and
  `translate` properties, not `transform`, so the scale is never
  transitioned. Measured on the Sort menu: the scale is 0.95 from the first
  exit frame and only the opacity fades over 120 ms. The popup snaps
  smaller, then lingers. The same holds on entry. It is not a DOM-update
  cost: a dialog close measures 3 layouts and 23 style recalcs.
- **Viewer open slides sideways (owner 3).** `AssetBrowser` mounts the
  viewer with `slideIndex = -1`, so Swiper starts on slide 0. An effect then
  sets the real index and `slideTo(index)` animates there at Swiper's
  default 300 ms. Measured: the image appears right of centre, sweeps left,
  then settles. The thumbnail flight waits for the full-size image to load,
  so the page goes black before anything moves.
- **The flight returns to the wrong tile in search (owner 4).** Tiles are
  found with `querySelector('[data-asset-id=…]')`, and the slide index with
  `findBrowseItemIndexByAssetId`. Both return the first occurrence. An asset
  shown in Best Matches and in All Results always resolves to Best Matches.

Mature systems treat motion as tokens plus a small set of named recipes owned
by the component library: Material 3 motion, the Base UI and Radix examples,
Apple's matched-geometry. A shared element is identified by the instance the
person touched, not by its data id: PhotoSwipe's `thumbEl`, Framer's
`layoutId` scoped per list, and the unique `view-transition-name` that the
View Transitions API requires. State that is known at render time is derived
at render time. It is never corrected by an effect, because the correction
becomes visible motion.

### 2. Edges have no safe inset

- **The time ruler's first year label is cut off (owner 1).** Labels sit at
  `top: at%` with `-translate-y-1/2`, inside an `overflow-hidden` column, so
  the label at 0% loses its upper half. The position marker and the hover
  date do the same at both ends.
- **Settings sub-navigation text touches its edge (owner 6).** The rail is
  176 px wide. "Lumen Intelligence" runs to the border, and the active
  highlight has no right inset.
- **Lumen Intelligence has no page inset (owner 6).** A Workbench is
  embedded flush inside the Settings area.
- **Found: Event tiles show a bare count.** Event cover tiles end with a
  right-aligned bare number ("216") under the date.

Mature systems give floating and edge-anchored content a collision padding
(Floating UI `collisionPadding`, and `env(safe-area-inset-*)` on devices).
Each container owns its own padding; content does not carry it.

### 3. Responsive behaviour stops at "wrap"

- **The Assets toolbar takes two or three rows on a phone (owner 10).** The
  header's controls `flex-wrap` under the title at 390 px. Trash and the
  Assistant page do the same.
- **Found: tables overflow sideways.** Tags (368/356 px), Processing
  (450/356 px), and Users (417/356 px) scroll sideways inside their group on
  a phone.
- **Found: the Settings sub-navigation is a hidden scroll strip.** It is
  1126 px of tabs in a 390 px row, with nothing that shows it scrolls.
- **Found: touch targets are too small.** On a coarse pointer, segmented
  options are 22 px tall, switches 20 px, and breadcrumb links 15 px. WCAG
  2.5.8 asks for at least 24 px; Apple and Material use 44 and 48.

Mature systems use adaptive layouts, not only fluid ones: Material's window
size classes, collapsing top-app-bar actions into an overflow menu by
priority, condensed table rows that turn columns into a second line (Polaris
IndexTable), drill-down settings on a phone (iOS Settings), and a density
step for coarse pointers.

### 4. Theme roles are conflated

- **Lumen Intelligence and Studio ignore the light theme (owner 5, 7).**
  Both pin `data-theme="dark"` and draw their chrome with `on-media` tokens.
  `on-media` means content laid over a photograph. In these two places it
  was used to mean "dark chrome".

Spectrum separates `static-white` content over images from themed chrome.
Material 3 separates surface roles from inverse roles. A photograph's
surround is a role of its own: a neutral canvas, not a forced theme.

### 5. Typography leaks numeric rules into prose

- **Found: hyphens render wide everywhere.** `body` sets
  `font-variant-numeric: tabular-nums`, and Inter's tabular set includes the
  hyphen. Measured: ten hyphens are 41% wider. Every file name, user name,
  and identifier renders as "04 - cloudburst".

Mature systems apply tabular figures to numeric columns only.

### 6. Copy has no budget per slot

- **Descriptions are long (owner 8).** 40 English values exceed 120
  characters, and 27 Chinese values exceed 50, up to 410 characters. Every
  Ledger row carries a sentence whether or not the name already says it.
- **The audio tile is one undifferentiated block (owner 2).** It shows the
  file name instead of the track title, with no artist, no album, and no
  format. The tiles of one album look no more alike than tiles of different
  albums.

Mature content systems (GOV.UK, Polaris, Atlassian) set a length per slot,
front-load the noun, and omit help text that restates its label. A media
library places metadata in a fixed hierarchy (title, artist, then duration
and format) and keeps an album's tracks visibly related.

### 7. The Assistant is a separate place

- **The Assistant entry mode (owner 9).** The Assistant is a dock and a
  separate route. It does not take part in the main view or the main search
  field. This is information architecture and needs the owner's direction
  before it is built.

## Fixed contracts

- **Motion recipes live in `@lumilio/ui`.** Popups, dialogs, drawers,
  tooltips, and toasts take their classes from one module. A transition list
  names `scale` and `translate` whenever those utilities animate. The source
  boundary checker rejects `transition-[…transform…]` next to `scale-*` or
  `translate-*`, and rejects any transition list that omits a property the
  same class list animates.
- **The viewer opens on its slide.** The slide index is derived during
  render from the route and the clicked occurrence. An external jump moves
  Swiper with speed 0. Only a person's swipe or arrow key animates between
  slides.
- **Shared elements are identified by occurrence.** Opening the viewer
  records the element that was activated. Closing returns to that element
  when the current asset is the opened asset; otherwise it returns to the
  current asset's tile in the same group, and only then to the first match.
- **The safe inset.** Edge-anchored labels are clamped inside their rail,
  with no half-label at either end. A rail or panel has horizontal padding of
  its own and is wide enough for its longest label in both languages, or it
  wraps.
- **Coarse pointers get 44 px targets.** Primitives grow their hit area
  under `pointer-coarse` without changing their drawn size where the design
  fixes it, and they grow it visibly where the control is the content.
- **Headers never wrap on a phone.** Below `sm`, a page header keeps the
  title and at most two controls on one row. The rest move into an overflow
  menu in a declared priority order.
- **Groups collapse on narrow containers.** A Ledger group with cells
  becomes two-line rows when its container is narrower than its columns. It
  is decided by a container query, not by the viewport.
- **Theme roles.** The viewer (`bg-media-black`) and content over a
  photograph keep the static `on-media` tokens. Studio and Lumen
  Intelligence follow the app theme, on a new neutral `canvas` surface.
  `DESIGN.md` §4 and decision 9 of the UI system decision are amended.
- **Tabular figures only where numbers align.** They are not set on `body`.
  Columns, counts, durations, and timestamps opt in.
- **Copy budgets.** Titles at most 40 characters. A row description at most
  one sentence, 90 English or 45 Chinese characters. A section description
  at most 120 or 60. An alert or dialog body at most 200 or 100. A gate
  enforces this over locale values, with a baseline that can only shrink.

## Execution phases

### Phase 0: lock the failures

Component and flow specs that fail before each fix:

- the popup transition list includes `scale`;
- the viewer mounts with Swiper already on the target slide;
- opening from All Results returns to the All Results tile;
- the ruler's first label lies inside the rail;
- no hyphen widening (`body` has no `tabular-nums`);
- the gates reject the copy and transition patterns.

### Phase 1: primitives and tokens

Motion recipes, transition gate, tabular figures, coarse-pointer density,
and the `canvas` tokens.

### Phase 2: patterns

`PageHeader` overflow, the collapsing `Group`, `CoverTile` counts with a
unit, the `AreaNav` inset and its phone drill-down, and the safe inset on
`TimeRuler`.

### Phase 3: features

Viewer open, close and occurrence; the audio tile; Studio and Lumen on the
theme; the copy rewrite of every value over budget.

### Phase 4: the Assistant entry

After the owner chooses a direction.

## Open

- **Audio artwork.** It never loaded on the wall: the lazy image sat after the
  text block, below the tile's clip, so the browser never saw it in view. It
  is fixed; a flow spec for an audio tile with artwork should lock it.
- **Copy beyond the budget.** The gate catches length, not restatement. Row
  descriptions that only repeat their label (the Ledger default) still need
  a content pass, page by page.
- **`task terminology:check`** already fails on `dev` for words in test names,
  doc comments, and a Music variant prop. That is not this plan's, but it
  blocks the gate.

## Validation boundaries

- The audit script finds, at 390 px, no sideways overflow, no header with
  more than one row of controls, and no interactive target under 44 px on a
  coarse pointer. At 1440 px it finds no regression.
- Measured popup exit: `scale` and `opacity` change together on every frame.
- Measured viewer open from a scrolled wall: the image moves only from the
  clicked tile to the centre, and the wall's `scrollTop` is unchanged after
  close.
- Studio and Lumen Intelligence render on light tokens in the light theme.
- `task web:test` passes, including the boundary and copy gates.
