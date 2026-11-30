# UI system: the light table, `@lumilio/ui`, and every page rebuilt

Status: active, created 2026-11-30 and rewritten the same day after the owner
widened the scope to a new product tone and delegated every open choice. No
phase has landed. All decisions below are frozen; the plan has no open
questions. The target design is [DESIGN.md](../../DESIGN.md); the evidence
and the alternatives that lost are in
[the product-tone decision](../../../.agents/decisions/2026-11-30-product-tone-light-table.md).

Goal: the web app is the product `DESIGN.md` describes. Every page follows
one of three grammars (Table, Ledger, Workbench); every control is a
primitive from `@lumilio/ui` built on Base UI and the project's own tokens;
the information architecture is the one in `DESIGN.md` section 5; daisyUI,
the stock theme gallery, and the decorative surfaces are gone; and the rules
are enforced by prop types and by `web/scripts/check-source-boundaries.ts`
rather than by convention.

## Non-goals

- Compatibility with the current look, page structure, or navigation. Where
  `DESIGN.md` says rebuild or retire, the old page is replaced, not adapted.
- Changing server behaviour beyond what a page target needs to display
  (see "Data the targets need").
- A workspace package (D3), Storybook, or a pixel-snapshot gate (D4).
- The VitePress site and the native Desktop UI.
- Mobile-first redesign. Every page must work at 390 px, but the design is
  desktop-first.

## Decisions (frozen 2026-11-30)

- **D1 — The tone is the light table; `DESIGN.md` is the specification.**
  Tone, the five rules, the three grammars, the moments, the token
  values, the navigation, and the verdict and target for every page are
  there and are not restated here.
- **D2 — Base UI (`@base-ui/react`, 1.9.0 at creation) is the one headless
  behaviour library.** It owns positioning, keyboard, focus, dismissal,
  portals, and ARIA. No feature imports it directly. Radix lost on
  maintenance momentum, React Aria on API weight, hand-rolling on cost.
- **D3 — `@lumilio/ui` is an alias** to `web/src/ui/index.ts` until a second
  consumer exists. One public entry; primitives are side-effect-free
  modules, and Phase 2 confirms the entry chunk stays inside its budget.
- **D4 — No Storybook.** Each primitive has a Browser Mode component test and
  appears, in every variant and state, on a DEV-only gallery route.
- **D5 — The project owns its tokens and daisyUI is removed.** Primitives are
  styled with Tailwind utilities on the tokens in `DESIGN.md` section 4.
  daisyUI stays installed only while unmigrated pages still use its classes;
  Phase 9 removes the plugin. This reverses the plan's original first
  decision; the reasons are in the decision record.
- **D6 — Two themes**, Light and Dark, plus follow-system. The stock theme
  gallery and `themes: all` are removed in Phase 1.
- **D7 — Materials first, then structure.** Phase 1 changes the tokens for
  the whole app at once, so every page, old or rebuilt, shares colour,
  radius, and type from the first PR. Pages are then rebuilt one grammar at
  a time. There is no feature flag and no long-lived branch.
- **D8 — `Dialog` is Base UI's dialog under `z-modal`, not native
  `<dialog>`.** A native modal dialog sits in the browser top layer and makes
  the rest of the document inert, so popups portaled to `body` and the toast
  region cannot be used above it. One layering system, the z-index tokens,
  covers every floating layer.
- **D9 — Rules go to the hardest level that can hold them:** prop type, then
  checker rule, then component test, then the skill, then prose.
- **D10 — No variant library.** A primitive maps its variant props to class
  lists in a lookup table and joins them with `cx`.
- **D11 — The selection matrix, the mandatory states, and the token tables
  live in the `lumilio-ui` skill**, hand-written, one copy. `DESIGN.md` owns
  intent. Until Phase 2 creates the skill, this plan holds them.
- **D12 — Audits use `DESIGN.md` section 9** on screenshots of every route in
  both themes and both languages. A general design skill may be a second
  reader; it is never required and never outranks `DESIGN.md`.

## Audit (2026-11-30, `dev` at 3a11ad1)

Counts are from `grep` over the 327 non-test TSX files in `web/src`; the
gate produces the real baselines.

| Area | Today |
| --- | --- |
| Shared primitives | `components/ui` has 8 files and no Button, Tooltip, Select, Tabs, or Field. `features/auth/components/ui` is a second private kit. |
| Buttons | `btn` about 890 times in 142 files, 67 class combinations. |
| Dialogs | `Modal` in 15 files; ten more write `<dialog>`; ten hand-roll `fixed inset-0`. |
| Menus | Four mechanisms: `AnchoredMenu`, the `dropdown` class (10 files), `<details>` (8 files), feature-built menus. |
| Tokens | 13 text opacities, 13 arbitrary font sizes, 17 radii, 7 shadows, about 190 fixed colours. |
| Tests bound to classes | `e2e/specs/trash.spec.ts` (`.modal-open`), `PhotoExportDialog.test.tsx` (`.modal-box`), `StoragePanel.spec.tsx` (`.alert-error`). |
| Pages | Reviewed route by route on a seeded instance; findings are in the decision record. |

## Fixed contracts

- **Layers.** Tokens (`App.css`), primitives (`src/ui`), patterns
  (`components/<family>`), pages (features). `src/ui` imports React,
  `@base-ui/react`, `lucide-react`, and itself; nothing else from `src`.
  Patterns compose primitives and may import `@/lib`. A page composes
  patterns and does not lay itself out.
- **Strings come from outside `ui`.** Per-instance text is a prop. Default
  accessible names come from a `ui` strings provider that `app` fills from
  i18n. An icon-only primitive requires its accessible name in its type.
- **Primitive catalogue (closed).** `Button`, `IconButton`, `ButtonGroup`,
  `Spinner`; `Dialog`, `ConfirmDialog`, `Menu`, `Popover`, `Tooltip`,
  `Drawer` (narrow screens only); `Field`, `Input`, `Textarea`, `Checkbox`,
  `Switch`, `RadioGroup`, `Slider`, `Select`, `Combobox`,
  `SegmentedControl`, `Tabs`, `InlineEdit`; `Badge`, `Alert`, `Skeleton`,
  `ProgressBar`, `Kbd`, `Avatar`, `Table`, `Disclosure`; and `Icon`, which
  renders the tier-one set. Adding one amends this list and the matrix in
  the same PR.
- **Icons.** Tier-one icons are the closed set in `DESIGN.md`, drawn with
  the owner's layered-svg-icons skill under one project override: every
  plane is `currentColor` at a set opacity, and the skill's colour palette is
  not used. Their editable source and generator live beside `src/ui`; the
  generated components group each rigid object and keep each real moving
  part as its own path, as the Icon motion rules in `DESIGN.md` require, and
  are covered by `task verify:generated`. Features take
  tier-one icons only from `@lumilio/ui` and may import `lucide-react` for
  verbs. The twelve navigation icons in the design specimen are test
  drawings, to be redrawn, not sources.
- **Feedback motion belongs to the primitive.** Press, toggle, tick,
  selection, and count change are implemented once inside `@lumilio/ui`
  from the motion tokens; a feature does not animate a control.
- **Button vocabulary (closed).** `variant`: `ink` (the one primary),
  `outline`, `ghost`, `danger`, `link`. `size`: `sm` 28 px, `md` 32 px,
  `lg` 40 px. `pending` disables a second activation and keeps the width.
- **Pattern catalogue.** `TablePage`, `LedgerPage`, `Section`, `Group`,
  `Row`, `SpecStrip`, `DefinitionList`, `Timestamp`, `StatusSentence`, `AttentionGroup`, `CapacityBar`, `WorkbenchPage`,
  `SidePanel`, `PageHeader`, `CoverTile`, `PersonTile`, `SelectionBar`,
  `EmptyState`, `CollectionState`. The media grid stays in
  `features/assets` behind its public entry.
- **Selection matrix.**

  | The person needs to | Use | Not |
  | --- | --- | --- |
  | change one short value where it is shown | `InlineEdit` | a dialog |
  | do something reversible (trash, remove from album) | do it, then a toast with Undo | a confirmation |
  | do something irreversible (purge originals, remove a Repository, revoke a link) | `ConfirmDialog` naming the object and the consequence, `danger` button labelled verb plus object | a generic "Are you sure?" |
  | create or edit one thing with 2–8 fields | `Dialog` | a route |
  | create something in up to five steps | `Dialog` with a step count | a route |
  | read or edit an object's properties while seeing it | `SidePanel` in a Workbench | a dialog |
  | reach a state that needs a URL, has more than 8 fields, or has sub-navigation | a route | a dialog |
  | pick one of up to 5 always-visible options | `SegmentedControl` | `Select` |
  | pick one of 6 or more; 15 or more searched | `Select`; `Combobox` | a menu |
  | switch between up to 5 peer views of a page | `Tabs` | sidebar entries |
  | act on an item with 1–3 actions | visible buttons: at most one `ink`, the rest `ghost` | a menu |
  | act on an item with 4 or more, or rare, actions | `Menu`; destructive last, after a separator | a row of buttons |
  | filter a collection | `Popover`; applied filters as removable chips | a dialog |
  | understand a control (optional, one sentence) | `Tooltip` | — |
  | read something required to proceed | hint text under the field | a tooltip |
  | learn that a section has a problem | `Alert` at the top of that section | a toast |
  | learn that an action finished | toast, 5 s | an alert |
  | follow background work | the upload tray, the sidebar status line, Processing | a toast |
  | look at assets | the media grid | a table |
  | list entities that share one or more facts | `Row`s with cells in a `Group`; a header row from two cells up | cards, facts joined in a line |
  | show several measurements of one object | `SpecStrip` | a joined line |
  | show properties and their values | `DefinitionList` | a joined line |
  | show a kind, format, or state | `Badge` | text in a joined line |
  | show when something happened | `Timestamp` in the trailing cell | text in a joined line |
  | browse collections that have a cover | `CoverTile`s | rows |

  One `ink` button per surface. In a dialog footer the order is Cancel,
  then the primary, right-aligned, fixed by `Dialog`'s named action slots.
  In a page header the primary is rightmost.
- **Mandatory states.**

  | Surface | Required | Enforced by |
  | --- | --- | --- |
  | Asynchronous action | idle; pending with no second activation and no size change; failed with a retry path | `Button` `pending`; component test |
  | Collection | loading, empty, filtered-empty with a way to clear, error, ready; load-more pending and failed where it paginates | `CollectionState` takes a status union and a renderer per state |
  | Form | label, hint, error, required, disabled per field; dirty, submitting, failed (localized Problem), saved per form | `Field` props; form pattern |
  | Overlay | focus in and back; no dismissal while its action is pending; failure shown inside | `Dialog` props; component test |
  | Status page | a status sentence; an attention group only when needed; the healthy state said in words | `LedgerPage` requires `StatusSentence` when `kind="status"` |
  | Optional capability | unavailable, with the base workflow usable and a link to Processing | the capability pattern in each feature |

- **The gate.** Rules live in `check-source-boundaries.ts`, read `className`
  expressions and class-helper arguments from the TypeScript AST, and ship a
  failing and a passing fixture each. Gated outside `src/ui`: daisyUI
  component classes; `@base-ui/react` imports; `<dialog>`; arbitrary font
  sizes and radii; `text-base-content/N`; named Tailwind radius and shadow
  steps; fixed palette colours. Gated everywhere, including locale files:
  a middle dot, bullet, or pipe used to join facts in JSX text or a
  translation value. Existing uses are recorded per file in a
  baseline when a rule turns on; the baseline can lose entries and never
  gain them. No new Task target is added.
- **Data stays honest.** A rebuilt page never invents a number to fill a
  target. If the API does not expose a fact the target shows, the phase
  extends the DTO first.

## Data the targets need

Each page phase starts by checking these against the OpenAPI contract and
extends it through
[lumilio-api-contract-change](../../../.agents/skills/lumilio-api-contract-change/SKILL.md)
where a field is missing.

| Target | Needs |
| --- | --- |
| Storage | per-location path, used and total capacity, reachability; per-Repository item count, last scan time, missing and trash counts |
| Processing | per-item failures with a human-readable reason and retry; per-stage last activity; node address and capabilities |
| Events | a date range and a place name per event |
| Places | human place names |
| Sidebar status line | one summarised processing state |
| Storage activity | events that can be rendered as sentences (actor display name, verb, object name) |
| The time ruler | asset counts per month for the current scope and filter |
| Arriving, on the wall | a compact colour placeholder per asset, computed at ingest and delivered with the asset list before its thumbnail exists; an asset must be listable before processing finishes |
| Arriving, in the upload tray | client-side only: a running total of files and bytes finished, a smoothed rate and time left, and a half-minute throughput history, none of which the upload process keeps today (it tracks per-file progress and status); files ordered so that small and on-screen ones go first; local previews, which exist, with a neutral frame for formats the browser cannot decode |
| Contact sheets | four frames per Event chosen for spread and quality (the quality scores exist); located assets in capture order for the route |
| Best matches | search results in relevance order with a marked cut between best matches and the rest |
| The map of meaning | a two-dimensional position per asset derived from its Image Semantic Analysis embedding, stable between visits, with a new asset placed from its nearest neighbours so the map does not reshuffle; subject names for regions; an average colour and a small thumbnail per asset, served as atlases; nearest neighbours per asset; the list of assets not yet read; a feed of finished inferences scoped to the viewer; per-capability coverage and per-node rate. Rendering needs WebGL with level of detail for collections of 100,000 assets. Today the runtime is polled every five seconds and exposes none of these. |

## The map of meaning: regions and their names

Frozen 2026-11-30 as the starting design; the numbers are starting values to
tune on real collections, since no real embeddings were available when this
was written.

- **Regions come from the collection, not from a fixed taxonomy.** Assets are
  clustered in the embedding space (reduced by PCA), hierarchically, two or
  three levels deep, by bisecting k-means in the Server so that no Python
  dependency is added. A fixed list of categories was rejected: it gives every
  collection the same map and a large "other".
- **A name is chosen by distinctiveness, not by similarity alone.** For a
  cluster and a candidate term, the score is the mean similarity of the
  cluster's assets to the term minus the mean similarity of the comparison
  set (the rest of the collection for a top-level cluster, the sibling
  clusters for a child). Raw similarity favours generic terms; the difference
  cancels that bias and the model's own offset.
- **Candidates, in priority order:** the person's own words where a term
  covers most of the cluster and is rare outside it (tags, album names,
  recognised people, place names), then BioCLIP species, then the shipped
  vocabulary below. A configured LLM may rephrase a chosen name; nothing
  depends on it.
- **The shipped vocabulary is small, curated, and lives in Photos.** About
  1,000 concepts in two tiers: roughly 150 broad ones that may name a
  top-level region, and the rest as their children. Zero-shot accuracy falls
  as the candidate set grows and abstract words do the most damage, so the
  list is pruned, not accumulated. Synonyms are prompts of one concept, never
  competing concepts. Sources, as candidates to curate from: the Recognize
  Anything tag list (4,585 tags with an aligned Chinese file) with its verbs,
  adjectives, and abstractions removed; Places365 for scenes, merged to
  coarser ones; the event types of the photo-album event datasets; and the
  document-like classes the product already has. Excluded: species (BioCLIP
  names them), brands, and any attribute of a person (age, gender, ethnicity,
  body, emotion); people appear only as occasions and compositions (portrait,
  group, selfie). Licences of each source list are confirmed before a term
  ships, with attribution.
- **Storage and scoring reuse the classifier mechanism.** A concept is a row
  like a classifier definition: slug, parent, English and Chinese display
  names, three to seven prompts, an optional threshold. Prototypes are built
  through the node's text embedding task, cached per model and dimension, and
  scored in the Server against stored image vectors, so no asset is
  re-inferred and names keep working with the node offline. Prompts are
  lower-cased English in the form the model documents ("this is a photo of
  …"); Chinese is display only. Lumi stays a generic node: a vocabulary
  belongs in a model package only when it is the model's own label universe
  and too large to embed by request, as BioCLIP's is.
- **No new index.** A thousand prototypes are scored by plain matrix product.
  Neighbours for hovering and for placing a new asset use the existing Vec1
  table with its owner filter. HNSW was rejected: it would be a second derived
  index beside Vec1, and its deletes, filtered recall, and persistence outside
  SQLite transactions are the documented weak points at this scale.
- **The vocabulary is tuned by measurement.** Each concept's wins, margins,
  and collisions are logged per recomputation on a set of real collections
  held for this; a concept that never wins, or wins only narrowly against a
  sibling, is merged or removed. Thresholds are calibrated on the stored
  (truncated) vectors, since the model's sigmoid scores are not calibrated
  for a fixed cut-off. The centroid-difference score is checked against a
  per-term z-score across clusters before either is fixed.
- **To verify first:** whether text reaches the SigLIP 2 text tower
  lower-cased. Neither the Server nor Lumi lower-cases it in code; the
  bundled tokenizer may. The model was trained on lower-cased text.
- **No name is better than a wrong one.** A cluster is named only when its
  best term clears a score threshold and a margin over the runner-up.
  Unnamed regions stay unnamed; there is no "Other". Two regions with the
  same name are merged when adjacent and otherwise told apart by a second
  term.
- **How many.** At most nine names on screen at once, five to nine at the
  overview. A name is drawn only when its region spans at least 140 px and
  holds at least 20 visible assets; larger and more stable regions win
  collisions. The top-level count is chosen by the data within five to nine.
  Below about 150 embedded assets the map shows no names.
- **Names hold still.** Clustering is recomputed on a schedule or after the
  collection grows by a tenth, never per asset. New clusters are matched to
  old ones by overlap and keep the old name and position; a name changes only
  when the new term wins by a margin. Assets arriving in between join the
  nearest existing cluster.
- **The person can correct it.** A region can be renamed or its name hidden;
  the override follows the cluster through recomputation. A region's centroid
  is a prototype vector, so a region can be saved as a classifier-backed view
  in Utilities.

## Execution phases

Every PR targets `dev` and passes `task web:test` plus the Playwright slices
that
[lumilio-select-checks](../../../.agents/skills/lumilio-select-checks/SKILL.md)
maps to what it touched.

### Phase 0 — Lock what must survive

- Replace the three class-bound test locators with role and name locators.
- Extend `Modal.test.tsx` and `AnchoredMenu.test.tsx` into characterization
  tests of behaviour the new primitives must keep: focus in and back, Escape
  closes the top layer only, non-dismissable holds, children mount only
  while open.
- Record the routes that will redirect and add a spec that each old URL
  still resolves.

### Phase 1 — Materials

- Replace the `lumilio` and `lumilio-dark` theme values in `App.css` with
  the `DESIGN.md` tokens, expressed both as the new token names and as the
  legacy daisyUI variable names, so unmigrated pages shift with them. Map
  the legacy primary to `fg` (ink), and info and secondary to neutral, so
  blue and purple leave the interface at once.
- Remove `themes: all`, the theme gallery, and the stock-theme preference
  values (they fall back to follow-system). Appearance becomes three rows.
- Set the type scale, the Chinese line height, tabular numerals, radii, the
  two shadows, the motion tokens, and the one focus ring.
- Remove the looping animations and the live-dot pulse.

### Phase 2 — Foundation

- Create `web/src/ui`, the `@lumilio/ui` alias (`tsconfig.json`,
  `vite.config.ts`), the strings provider, and the layering rule with its
  fixtures. Add `web/src/ui/**` to the `browser_smoke` path filter in
  `.github/workflows/ci.yml`.
- Turn on the token gates with their baselines.
- Add the DEV-only gallery route; assert it is absent from the production
  build and that the entry chunk stays within the 420 KiB gzip budget.
- Create the `lumilio-ui` skill from the matrix, the states, and the token
  tables above; list it in `CLAUDE.md`; add the `src/ui` row to
  [web/ARCHITECTURE.md](../../../web/ARCHITECTURE.md); update the z-index
  skill for Base UI popups.

### Phase 3 — Primitives and patterns

Build the whole primitive catalogue and the pattern catalogue against the
gallery, each with its component test, including the Feedback motions of
`DESIGN.md` section 4. Draw the tier-one icon set, install the icon skill
under `.agents/skills` with the project override, and add the generator.
Turn on the daisyUI class gate, the
`<dialog>` gate, and the Base UI import gate, each with its baseline. No page
changes in this phase.

### Phase 4 — The Ledger pages, counter-examples first

1. The Settings area: left sub-navigation, `/settings/<section>` routes,
   redirects from `?tab=`.
2. Processing, to its target; retire the tray and the overview tiles;
   redirect `/server-monitor`. Lumen Intelligence first as its docked panel alone (coverage, nodes,
   attention) so the grid charts and the orbit can be retired; the map lands
   in Phase 8.
3. Storage, to its target; redirect `/storage`.
4. The remaining Settings sections; Users.
5. Shared links, Utilities, Folders and Tags indexes, Insights,
   Notifications.

### Phase 5 — Shell and navigation

The sidebar, the top bar with the single search field, the sidebar status
line, the upload dialog and tray, the assistant panel. Assets is served at
`/`. Add Asset (资源) to the terminology registry and change the Chinese
sidebar label for Assets from 资源库, which names a Repository, to 资源.
Retire the Home board and the Collections hub with redirects. Register the
new navigation labels in the terminology registry.

### Phase 6 — The Table pages

Assets (type switch, header controls, scrubber, selection bar, video and
audio tiles), search results, Albums,
Events, People, Favourites, Trash, tag and folder detail, the public share,
Music.

### Phase 7 — The Workbench pages

The asset viewer, Places, Studio, Duplicates.

### Phase 8 — Entry and moments

Sign-in, registration, MFA, password change, first-run setup, and the
moments of `DESIGN.md` section 3: the time ruler, into an asset and back,
Arriving (the wall and the upload tray), contact sheets with the route
strip, best matches, the map of
meaning for Lumen Intelligence, the assistant glyph, the expanded music
player, and the per-icon hover motions. Register Lumen Intelligence in the
terminology registry. Each moment lands with a component test
that it plays once and that reduced motion removes its movement.

### Phase 9 — Close

Remove the daisyUI plugin and the legacy variable names. Delete
`components/ui`, `features/auth/components/ui`, the feature stylesheets the
rebuilds made empty, and the empty baseline. Audit every route per D12 and
fix what it finds.

## Validation boundaries

- **Grammar.** Every route renders through `TablePage`, `LedgerPage`, or
  `WorkbenchPage`, and matches its row in `DESIGN.md` section 6.
- **Ownership.** The checker reports nothing: no daisyUI class anywhere, no
  `<dialog>` or `@base-ui/react` import outside `src/ui`, no import from
  `src/ui` into the rest of `src`, no off-token size, colour, radius, or
  shadow. daisyUI is not a dependency.
- **One implementation.** `Modal`, `AnchoredMenu`, the feature menus and
  dropdowns, `components/ui`, and `features/auth/components/ui` no longer
  exist.
- **Retired surfaces are gone.** No Rive runtime, orbit, grid chart, widget
  board, gradient tile, theme gallery, or collections hub ships.
- **Behaviour, as Browser Mode component tests.** Menu: arrow keys,
  typeahead, Escape returns focus. Popups stay in the viewport with no size
  supplied by the caller. Select and Menu work inside a Dialog. A toast is
  usable above an open Dialog. A ConfirmDialog over a Dialog closes alone on
  Escape. A pending button keeps its width and ignores a second click. An
  icon-only button without a name does not type-check.
- **States.** Every collection renders through `CollectionState`. Processing
  and Storage each show a true status sentence in the healthy, busy, and
  failing cases, proven by flow specs against MSW.
- **Tone.** The section 9 checklist passes on every route in Light and Dark,
  English and Chinese, at 1280 px and 390 px. With photographs hidden, the
  only chromatic pixels are accent on selected, focused, or active elements
  and status colours on icons and their words.
- **Contrast.** Text tokens meet WCAG AA on `bg` and `bg-sunken` in both
  themes (measured values are in `DESIGN.md`).
- **Navigation.** Every pre-existing URL resolves, directly or by redirect.
- **No regression.** `task web:test` and the mapped Playwright slices pass
  on every PR; `task terminology:check` passes; the entry chunk stays within
  budget.
- **Completion.** The decisions here that are not already in the product-tone
  record are extracted to `.agents/decisions/`, the owning docs describe the
  system as built, and this file is deleted.
