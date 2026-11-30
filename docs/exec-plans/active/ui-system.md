# UI system: `@lumilio/ui` and the design system

Status: active, created 2026-11-30; scope widened the same day to include a
visual refresh, the selection matrix, and the mandatory-state list. No phase
has landed. Decisions D1–D7 are frozen (owner approved 2026-11-30). P1–P3 are
proposed and wait for the owner. The open questions below are each closed by
the phase that names them, and their answers are written back into this file
in the same PR.

Goal: every control and surface in `web/` is rendered by one primitive
imported from `@lumilio/ui`; one interaction kind has one implementation;
daisyUI component classes appear only inside `web/src/ui`; and the tokens for
text hierarchy, type scale, radius, and elevation are a closed set documented
in [DESIGN.md](../../DESIGN.md) and enforced by
`web/scripts/check-source-boundaries.ts`. Which primitive serves which job,
and which states a surface must handle, are written down once and enforced as
far as the type system and the checker can carry them. On that base the app
receives a refreshed visual language in one deliberate step (Phase 7). This
is not a migration to shadcn/ui.

## Non-goals

- Adopting shadcn/ui or its visual language, or removing daisyUI. The stock
  daisyUI theme list, `lumilio`, `lumilio-dark`, and the theme picker stay.
- A real workspace package. `@lumilio/ui` is an alias until a second consumer
  exists (D3).
- Storybook or a pixel-snapshot gate (D4).
- Redesigning routes, information architecture, product copy, or
  terminology. The refresh changes tokens, primitive styling, and a small set
  of page patterns; it does not move features between pages.
- Rebuilding feature-owned domain surfaces: the gallery grid, asset viewer,
  public lightbox, map, studio canvas, chat transcript, and music dock keep
  their own layout. Only the controls inside them move to primitives.
- Toasts. `sonner` stays, owned by `features/notifications`.
- The VitePress site and the native Desktop UI.

## Audit (2026-11-30, `dev` at 3a11ad1)

Counts are from `grep` over the 327 non-test TSX files in `web/src` and are
evidence, not baselines. The gate produces the real per-family baselines when
each family lands.

| Area | Today |
| --- | --- |
| Shared primitives | `components/ui` holds 8 files: `Modal`, `AnchoredMenu`, `EmptyState`, `ErrorFallback`, `InlineTextEditor`, `PageHeader`, `RatingComponent`, `UserAvatar`. There is no Button, Tooltip, Select, Tabs, or Field. `features/auth/components/ui` is a second, feature-private kit (`Buttons`, `Fields`, `Feedback`, `Progress`, `Shell`). |
| Buttons | `btn` appears about 890 times in 142 files, in 67 distinct class combinations. The ghost circle small button alone is written in five class orders. |
| Modal dialogs | `Modal` is imported by 15 files. Ten other files write `<dialog>` directly, and ten files hand-roll a `fixed inset-0` layer (some are viewers, which is legitimate; some are dialogs). |
| Menus | Four mechanisms: `AnchoredMenu` (portal, caller supplies an estimated `menuWidth`/`menuHeight`), the daisyUI `dropdown` class (10 feature files), `<details>` (8 files), and feature-built `SettingsDropdown`, `MusicSortDropdown`, `MusicMoreMenu`, `MoreMenu`, `TagPickerMenu`. |
| Tooltips | CSS-only `tooltip` + `data-tip`; no collision handling, clipped by `overflow`. |
| Text hierarchy | 13 opacity steps of `text-base-content/N`, from `/25` to `/85`. |
| Type scale | 13 arbitrary sizes; `text-[10px]` and `text-[11px]` account for 58 uses. |
| Radius, shadow | 17 radius variants (`rounded-[1.75rem]` 16 times) and 7 shadow steps. |
| Fixed colours | About 190 `white`/`black`/palette utilities, mostly on media overlays, with no token. |
| Token bridge | `App.css` already aliases shadcn names (`--color-muted-foreground`, …) to daisyUI variables for `streamdown`. No app code uses them. |
| i18n gap | `Modal` hard-codes `aria-label="Close"`. |
| Expressive surfaces | Product character today lives in: the assistant pyramid (`components/assistant/LumilioAvatar.tsx`, `pyramid.css`); the Monitor visuals (`ProcessingTray` on Rive with a static fallback, `CapabilityOrbit`, `monitor.css`); the Music library (`MusicLibrary.css`, 479 lines); the Collections tiles (`RailCard`, `ImgStackView`, `PeopleCollectionGrid`); the Home widget board and `LiveBadge`; the sign-in and setup transitions (`screen-in`, `success-ring`); the asset viewer and gallery thumbnail overlays. |
| Expression that leaked | The Collections tile radius `rounded-[1.75rem]` is retyped in 11 files instead of owned by `RailCard`. Its gradient placeholder is duplicated in `RailCard` and `PeopleCollectionGrid`. `PeopleCollectionGrid` hard-codes a slate `rgba(15,23,42,…)` shadow that ignores the theme. `monitor.css` defines its own focus ring. `App.css` holds feature CSS (`.search-btn`, `.search-controls`, `.fab`) globally. Five feature stylesheets (about 940 lines) each use their own units and conventions. |
| Tests bound to classes | `e2e/specs/trash.spec.ts` (`.modal-open`), `PhotoExportDialog.test.tsx` (`.modal-box`), `StoragePanel.spec.tsx` (`.alert-error`). |

The root cause is the missing component layer. daisyUI is a class library, so
every call site assembles its own component, and behaviour (positioning,
keyboard, focus, dismissal) is reinvented per feature.

## Decisions (frozen 2026-11-30)

- **D1 — daisyUI stays as the styling and theme layer.** shadcn's value is
  its architecture (source in the repository, headless behaviour, a variant
  vocabulary, semantic tokens), and that is what this plan takes. A full
  migration lost because it would redo the theme picker and both custom
  themes and still need restyling to the Lumilio look. Mixing shadcn's visual
  components beside daisyUI's lost because two radius, ring, and size
  conventions on one screen is the problem this plan removes. A single complex
  component may still be vendored from shadcn source into `src/ui` and
  restyled; the existing token aliases make it follow the theme.
- **D2 — Base UI (`@base-ui/react`, 1.9.0 at creation) is the one headless
  behaviour library.** It owns positioning, keyboard navigation, focus,
  dismissal, portals, and ARIA wiring for Menu, Popover, Tooltip, Select,
  Combobox, Tabs, and disclosure. Its `date-fns` peers are optional and are
  not installed. Radix lost on maintenance momentum; React Aria lost on API
  weight for this codebase; continuing to hand-roll lost because
  `AnchoredMenu`'s estimated-size positioning would have to be rebuilt for
  every other popup kind. No feature imports `@base-ui/react` directly.
- **D3 — Alias first.** `@lumilio/ui` resolves to `web/src/ui/index.ts`
  through `tsconfig.json` `paths` and the Vite alias. The boundary checker
  gives the isolation a package would. Promotion to a workspace package
  happens when a second consumer exists and does not change any import.
- **D4 — No Storybook.** Each primitive has a Browser Mode component test
  (`*.test.tsx`), and a DEV-only gallery route renders every primitive and
  variant under the theme picker for review.

- **D5 — A selection matrix, organised by the job the user is doing.** It
  answers "what do I build for this?" with Use / Avoid / Instead rows and
  thresholds that can be checked, not adjectives. It is written in Phase 1,
  before the primitive catalogue is frozen, because it decides the catalogue.
- **D6 — A mandatory-state list** for forms, collections, overlays, and
  asynchronous actions.
- **D7 — The system is delivered to agents as a skill.** Following the
  z-index precedent, the tables live in the skill next to the procedure and
  `DESIGN.md` owns the intent, so there is one copy of each rule. A general
  design skill (Impeccable) may be layered on top for audit and polish under
  the limits in the contracts below.

## Proposed (2026-11-30, waiting for the owner)

- **P1 — Design the refresh first, switch it on last.** The refreshed
  language is chosen in Phase 1 so that the variant vocabulary and token set
  fit it, and its colour, radius, and depth values exist from then on as a
  `lumilio-next` theme pair that can be tried on the real app at any time.
  Primitives ship with today's look through Phases 2–6, and Phase 7 switches
  the default. The alternative, building primitives in the new look from the
  start, leaves `dev` half old and half new for the whole migration and makes
  an intended change indistinguishable from a regression in review.
- **P2 — Rules are pushed to the hardest level that can hold them:** prop
  type, then checker rule, then component test, then skill text, then prose.
  The skill and `DESIGN.md` carry only what the first three cannot express.
- **P3 — Per-primitive guidance is generated, not copied.** Each primitive's
  doc comment carries its Use / Avoid / Instead lines, and the catalogue
  table is generated from them under `task verify:generated`, the way feature
  `doc.md` files are. The job-oriented matrix stays hand-written. Start
  hand-written if this proves heavy; adopt it at the first drift.

## Fixed contracts

- **Layering.** `src/ui` is the lowest visual layer. It imports React,
  `@base-ui/react`, `lucide-react`, and its own files, and nothing else from
  `src`: no `@/lib`, `@/components`, `@/contexts`, `@/features`, router,
  query, store, or i18n. `components`, features, and `app` import it only
  through `@lumilio/ui`.
- **Four layers, strictest at the bottom.**

  | Layer | Lives in | What it is | Freedom |
  | --- | --- | --- | --- |
  | Tokens | `App.css` | colour, type, radius, elevation, motion | closed set |
  | Primitives | `src/ui` | controls any product has: button, dialog, menu, field | closed variants, no local styling |
  | Patterns | `components/<family>` | compositions several features share: page header, collection hero, collection tile, collection states | composes primitives; a shape of its own is allowed once and named |
  | Signature surfaces | the owning feature | what makes the product itself: gallery, viewer, assistant avatar, Monitor visuals, Music library, Home board, sign-in and setup moments | free in form, bound in materials |

  Character comes from the tokens and from a short list of signature
  surfaces, not from controls that differ page to page. Studio fonts and
  frames are user content, not interface, and sit outside this system.
- **Signature surfaces are registered and bound in materials.** The registry
  in the `lumilio-ui` skill names each one, what it expresses, and where it
  may appear. A registered surface may own its geometry, layout, custom CSS,
  and animation. It may not own colour, type, or motion values outside the
  tokens, and every control inside it is a primitive: it does not restyle a
  focus ring, a button, or a menu. It follows the theme, honours reduced
  motion with an equivalent static form (as `ProcessingTray` does), and
  handles the mandatory states. The checker relaxes only the geometry rules,
  and only for registered paths. A look used by a third call site becomes a
  pattern with a named token (the Collections tile radius is the first).
  Adding a surface to the registry is a design decision recorded like the
  Monitor visual decisions were.
- **Decoration has places, not a ban.** Expression is allowed on collection
  covers, empty states, onboarding, the assistant, and the registered
  surfaces. Settings, forms, tables, dialogs, and toolbars stay plain.
  `DESIGN.md`'s blanket "avoid decorative gradients" is rewritten to say so.
- **Strings come from outside.** `ui` contains no human-readable literal.
  Per-instance text is a prop. Default accessible names that every instance
  needs (close, clear, loading, more actions) come from a `ui` strings
  provider that `app` fills once from i18n, so extract-then-fill and the
  terminology registry are unaffected. A primitive that renders only an icon
  requires its accessible name in its prop type.
- **Class ownership.** daisyUI component classes (`btn`, `modal`, `dropdown`,
  `menu`, `badge`, `alert`, `tooltip`, `tabs`, `input`, `select`, `toggle`,
  `checkbox`, `loading`, `skeleton`, `join`, `collapse`, `card`, and the rest
  of the daisyUI 5 component list with their modifiers) are written only
  under `src/ui`. Colour and layout utilities (`bg-base-200`, `text-primary`,
  `flex`, `gap-2`) stay free everywhere. A primitive's `className` prop is
  for placement (margin, width, grid position), not appearance.
- **One mechanism per interaction kind.**

  | Kind | Primitive | Replaces |
  | --- | --- | --- |
  | Blocking task or confirmation | `Dialog`, `ConfirmDialog` | `Modal`, raw `<dialog>`, hand-rolled dialog overlays |
  | List of actions | `Menu` | `AnchoredMenu`, `dropdown` + `menu`, `<details>` menus, feature "more" menus |
  | Non-modal panel anchored to a trigger | `Popover` | `dropdown` panels (upload queue, message center, filters) |
  | Explanation on hover or focus | `Tooltip` | `tooltip` + `data-tip` |
  | Pick one value | `Select`; `Combobox` when the list is searched | `SettingsDropdown`, `MusicSortDropdown`, `TagPickerMenu`, `select` |
  | Switch between peer views | `Tabs` | `tabs` |
  | Show or hide a section | `Disclosure` | `collapse`, `<details>` as disclosure |
  | Side panel that keeps the page visible | `Drawer` | daisyUI `drawer` outside the app shell, hand-rolled side panels |
  | Rename or edit one short value in place | `InlineEdit` | `InlineTextEditor` (which keeps its i18n wiring as a pattern over it) |

  Fullscreen viewers and lightboxes are not dialogs; they stay feature-owned
  at `z-lightbox`.
- **Closed variant vocabulary.** A primitive exposes named variants, not
  class strings. The Button set is frozen in Phase 2 from the 67 observed
  combinations (proposal: `variant` solid | soft | outline | ghost | link,
  `tone` neutral | primary | danger, `size` xs | sm | md, plus `IconButton`
  with `shape` square | circle).
- **Closed token set.** Tokens are Tailwind theme variables in `App.css`
  derived from daisyUI variables, so every theme inherits them.

  | Concern | Closed set (names and values frozen in Phase 1) | Forbidden outside `src/ui` once gated |
  | --- | --- | --- |
  | Text hierarchy | four roles: default, muted, subtle, faint | `text-base-content/N` |
  | Type scale | Tailwind steps plus one `2xs` step | `text-[…]` |
  | Radius | `selector`, `field`, `box`, `media`, `full`, `none` | `rounded-[…]`, then named Tailwind steps |
  | Elevation | three levels: raised, overlay, modal | named `shadow-*` steps |
  | On-media | foreground and scrim tokens for controls over photos and video | `text-white`, `bg-black/N`, `border-white` on media |
  | Layering | the existing z-index tokens ([lumilio-z-index](../../../.agents/skills/lumilio-z-index/SKILL.md)); `ui` popups apply them | unchanged |

  The shadcn-named aliases remain a compatibility surface for vendored and
  third-party components only.
- **The gate is AST-based and its baseline only shrinks.** The rules live in
  `check-source-boundaries.ts`, read `className` expressions and class-helper
  arguments from the TypeScript AST (never a line regex, so `role="menu"` and
  `type="checkbox"` are not findings), and ship a failing and a passing
  fixture each. A family's rule turns on in the PR that lands its primitive,
  with the existing uses recorded per file in a baseline. The checker fails
  on any use not in the baseline, and regenerating the baseline can remove
  entries but never add them. No new Task target is added, so workflow
  wiring changes only where Phase 1 says.
- **Migration PRs are behaviour-preserving for the user.** Through Phases
  2–6 a PR changes how a control is built, not what it does, says, or looks
  like. A deliberate visual change before Phase 7 (a merged text step) is its
  own PR with before and after screenshots from the gallery.
- **The selection matrix is closed in both directions.** Every row names a
  primitive or pattern that exists, and every primitive and pattern appears
  in at least one row. A new primitive lands with its row. Minimum coverage:

  | Question | Decided by |
  | --- | --- |
  | Edit in place, in a `Popover`, in a `Dialog`, in a `Drawer`, or on its own route | number of fields, whether the page behind must stay visible, whether the state needs a URL (back button, deep link, refresh) |
  | `Menu` or visible buttons | number of actions and how often each is used |
  | Media grid, `Table`, or list | whether the item is a picture, how many comparable attributes it has, whether it sorts |
  | `Tooltip`, inline hint, or `Alert` | whether the user must read it to proceed |
  | Toast, inline status, or the monitor | how long the work runs and whether it can fail later |
  | Primary, secondary, and destructive actions | one primary per surface; fixed footer order; where a destructive action sits and when it needs `ConfirmDialog` instead of undo |

  The destructive rule follows the product: moving an asset to the trash is
  reversible and gets undo, not a confirmation; purging originals or removing
  a repository names the object and the consequence in a `ConfirmDialog`.
- **Mandatory states are props, not reminders.** The required set:

  | Surface | Required states |
  | --- | --- |
  | Asynchronous action | idle, pending (no second submit, size unchanged, `aria-busy`), failed with a retry path |
  | Collection (grid, table, list) | loading, empty, filtered-empty with a way to clear the filter, error, ready; plus load-more pending and load-more failed where it paginates |
  | Form | field label, hint, error, required, disabled; form dirty, submitting, submit failed (localized Problem), saved |
  | Overlay | focus in and back, dismissal blocked while its action is pending, a failure shown inside the overlay |
  | Optional capability (ML, cloud) | unavailable, with the base workflow still usable |

  `Button` takes `pending`. A collection pattern takes a status union and a
  renderer per state, so a missing state is a type error. `Dialog` takes its
  actions as named slots, so footer order is fixed by the primitive. The
  gallery shows every primitive in every state.
- **A general design skill never outranks the project's rules.** Impeccable
  is used to find problems (audit, critique) and to finish a page inside the
  system. A fix it proposes uses existing tokens and primitives; a finding
  that needs a new token, variant, or primitive becomes a design-system PR,
  not a local override. It is not run on Phase 2–6 migration PRs, which must
  not change appearance.

## Open questions

| Question | Closed by | Default if evidence is neutral |
| --- | --- | --- |
| Dialog mechanism. Native `<dialog>.showModal()` puts the dialog in the browser top layer and makes the rest of the document inert, so a popup portaled to `body` (Select, Menu, Tooltip) and the toast region sit behind it and cannot be used. Either popups portal into the open dialog, or `Dialog` moves to Base UI's dialog under `z-modal`. | Phase 0 spike | Base UI dialog, so all layers share the z-index token scale |
| Barrel cost. One `@lumilio/ui` entry may pull every primitive into a shared chunk. | Phase 1, measured with `vp run test:bundle` (420 KiB gzip entry budget) | One entry; per-family sub-paths only if the measurement demands it, which amends the layering contract |
| Variant helper. | Phase 1 | No library: daisyUI modifiers are already classes, so a lookup table plus `cx` (moved from `features/auth/components/ui/classNames.ts`) is enough |
| Token values: the four text percentages, the `2xs` size, the `media` radius. | Phase 1, checked for WCAG AA on `base-100` and `base-200` in both Lumilio themes | — |
| Refresh direction: colour restraint, radius, density, type, borders versus shadows, motion. Today's `--radius-box: 1.1rem` and `--radius-field: 0.8rem` are round for a UI that [DESIGN.md](../../DESIGN.md) calls calm and dense. | Phase 1, owner picks from two or three directions shown in the gallery on real screens | — |
| Whether `Drawer` earns a primitive, or every such case is a route or a `Dialog`. | Phase 1, by writing the matrix | No `Drawer` |

## Execution phases

Every PR targets `dev`. Phases 2–6 are split by feature directory so each PR
stays reviewable and lowers the baseline.

### Phase 0 — Lock the current behaviour

- Replace the three class-bound test locators (see the audit) with role and
  name locators, so a migration cannot fail a test for the wrong reason.
- Extend `Modal.test.tsx` and `AnchoredMenu.test.tsx` into characterization
  tests of what must survive: focus moves in and returns to the trigger,
  Escape closes only the top layer, `dismissable={false}` holds, children
  mount only while open.
- Run the dialog spike against these scenarios: a Select and a Menu inside an
  open dialog are usable; a toast raised while a dialog is open is visible
  and clickable; a confirmation opens over a dialog and Escape closes only
  it; a tooltip inside the asset viewer is visible. Record which scenarios
  fail today and close the dialog question above.
- Confirm `@base-ui/react` installs cleanly under the Vite+ catalog and
  React 19, and record its cost in the entry chunk.

### Phase 1 — Foundation

- Create `web/src/ui` with its public `index.ts`; add the `@lumilio/ui` alias
  to `tsconfig.json` and `vite.config.ts`; add `ui` to the checker's
  lower-layer roots with the layering rule and its fixtures.
- Add the strings provider and wire it in `app`.
- Define the token set in `App.css`; gate `text-base-content/N`, `text-[…]`,
  and `rounded-[…]` with their baselines.
- Add the DEV-only gallery route and assert it is absent from the production
  build.
- Add `web/src/ui/**` to the `browser_smoke` path filter in
  `.github/workflows/ci.yml`, since every browser journey now depends on it.
- Write the selection matrix and the mandatory-state list, and freeze the
  primitive catalogue from them.
- Write the signature-surface registry from the audit's candidates, confirmed
  by the owner, and name the expressive tokens they share (tile radius, lift
  shadow, placeholder gradient, the overlay motion pair).
- Choose the refresh direction and add the `lumilio-next` theme pair (P1).
- Rewrite the Component Guidance section of [DESIGN.md](../../DESIGN.md) as
  the design system's intent; add the `src/ui` row to
  [web/ARCHITECTURE.md](../../../web/ARCHITECTURE.md); add the `lumilio-ui`
  skill holding the matrix, the state list, and the token tables, and list it
  in `CLAUDE.md`.

### Phase 2 — Buttons

`Button`, `IconButton`, `ButtonGroup`, `Spinner`. Freeze the variant
vocabulary. Migrate static `className` call sites with a codemod and the rest
by hand. Fold `features/auth/components/ui/Buttons.tsx` in. Gate `btn`,
`join`, and `loading`.

### Phase 3 — Overlays

`Dialog`, `ConfirmDialog`, `Menu`, `Popover`, `Tooltip`. Classify each raw
`<dialog>` and `fixed inset-0` file as dialog or viewer in the PR, and migrate
the dialogs. Collapse the four menu mechanisms. Delete `Modal`,
`AnchoredMenu`, and the feature "more" menus. Update the z-index skill table
for the new popup owners. Gate `modal`, `dropdown`, `menu`, `tooltip`, and
`<dialog>` outside `src/ui`.

### Phase 4 — Form controls and selection

`Field` (label, hint, and error wiring), `Input`, `Textarea`, `Checkbox`,
`Switch`, `Radio`, `Slider`, `Select`, `Combobox`, `Tabs`. Replace
`SettingsDropdown`, `MusicSortDropdown`, `TagPickerMenu`, and
`features/auth/components/ui/Fields.tsx`. Gate the matching families.

### Phase 5 — Feedback and surfaces

`Badge`, `Alert`, `Skeleton`, `Progress`, `Panel`, `Disclosure`, `Kbd`,
`Table`, `Avatar`, and the remaining families. Make `RailCard` the single
owner of the Collections tile and remove its copies; move the feature CSS in
`App.css` to its features. Add the collection-state
pattern under `components/collection` that makes the collection states
exhaustive. Retire `components/ui`: its
survivors depend on `@/lib` (`ErrorFallback`, `InlineTextEditor`,
`RatingComponent`, `UserAvatar`, `EmptyState`, `PageHeader`), so they are
patterns and move to named families under `components/`. Retire the rest of
`features/auth/components/ui`. Gate every remaining daisyUI component class.

### Phase 6 — Tokens

Migrate text hierarchy, type scale, radius, elevation, and on-media colours
to the closed set; gate the named Tailwind radius and shadow steps; delete
the empty baseline file.

### Phase 7 — Refresh

Runs only after Phase 6, because a token switch reaches only what goes
through tokens. Make the refreshed values the default for `lumilio` and
`lumilio-dark`, apply the structural changes inside `src/ui` (density,
control anatomy, motion), and adjust the page patterns (list page, detail
page, settings page, task dialog). Then audit each route against the matrix
and the state list, with Impeccable as the second reader, and fix findings
inside the system.

## Validation boundaries

- **Ownership.** The checker reports no daisyUI component class, no
  `<dialog>`, and no `@base-ui/react` import outside `src/ui`, and no import
  from `src/ui` into the rest of `src`. The baseline is empty and removed.
- **One implementation.** `Modal`, `AnchoredMenu`, `SettingsDropdown`,
  `MusicSortDropdown`, the feature "more" menus, `components/ui`, and
  `features/auth/components/ui` no longer exist.
- **Token closure.** No `text-base-content/N`, arbitrary font size, arbitrary
  radius, or raw shadow step remains outside `src/ui`.
- **Behaviour, as Browser Mode component tests.** Menu: arrow keys,
  typeahead, Escape returns focus to the trigger. Popups flip and stay in the
  viewport with no size supplied by the caller. Select and Menu work inside a
  Dialog. A toast is visible and clickable above an open Dialog. A
  ConfirmDialog over a Dialog closes alone on Escape. A Tooltip is visible
  inside the asset viewer. An icon-only button without an accessible name
  does not type-check.
- **Themes.** The gallery is correct in `lumilio`, `lumilio-dark`, and one
  light and one dark stock daisyUI theme. Muted and subtle text meet WCAG AA
  on `base-100` and `base-200` in both Lumilio themes.
- **No regression.** `task web:test` passes on every PR, with the Playwright
  slices that
  [lumilio-select-checks](../../../.agents/skills/lumilio-select-checks/SKILL.md)
  maps to the touched features. The production entry chunk stays within the
  420 KiB gzip budget and contains no gallery code.
- **States.** Every collection in the app renders through the
  collection-state pattern, so loading, empty, filtered-empty, and error are
  each present. A pending button keeps its width and ignores a second click,
  proven by a component test.
- **Matrix.** Every primitive and pattern has a row and every row resolves;
  the route audit finds no surface built against its row.
- **Refresh.** The two Lumilio themes carry the refreshed language on every
  route with no page-local override, and the stock daisyUI themes still
  render correctly.
- **i18n.** `ui` holds no user-facing literal, the hard-coded `Close` label
  is gone, and `task terminology:check` passes.
- **Docs.** `DESIGN.md`, `web/ARCHITECTURE.md`, the z-index skill, and the
  `lumilio-ui` skill describe the system as built. On completion D1–D7, the
  accepted proposals, and the closed questions are extracted to `.agents/decisions/` and
  this file is deleted.
