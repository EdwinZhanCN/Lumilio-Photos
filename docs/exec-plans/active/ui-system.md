# UI system: `@lumilio/ui` and the design system

Status: active, created 2026-11-30. No phase has landed. Decisions D1–D4 are
frozen (owner approved 2026-11-30); the open questions below are each closed
by the phase that names them, and their answers are written back into this
file in the same PR.

Goal: every control and surface in `web/` is rendered by one primitive
imported from `@lumilio/ui`; one interaction kind has one implementation;
daisyUI component classes appear only inside `web/src/ui`; and the tokens for
text hierarchy, type scale, radius, and elevation are a closed set documented
in [DESIGN.md](../../DESIGN.md) and enforced by
`web/scripts/check-source-boundaries.ts`. This is a consolidation of how the
UI is built. It is not a visual redesign, and it is not a migration to
shadcn/ui.

## Non-goals

- Adopting shadcn/ui or its visual language, or removing daisyUI. The stock
  daisyUI theme list, `lumilio`, `lumilio-dark`, and the theme picker stay.
- A real workspace package. `@lumilio/ui` is an alias until a second consumer
  exists (D3).
- Storybook or a pixel-snapshot gate (D4).
- Changing page layout, routes, information hierarchy, product copy, or
  terminology.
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

## Fixed contracts

- **Layering.** `src/ui` is the lowest visual layer. It imports React,
  `@base-ui/react`, `lucide-react`, and its own files, and nothing else from
  `src`: no `@/lib`, `@/components`, `@/contexts`, `@/features`, router,
  query, store, or i18n. `components`, features, and `app` import it only
  through `@lumilio/ui`.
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
- **Every PR is behaviour-preserving for the user.** A migration PR changes
  how a control is built, not what it does or says. A deliberate visual
  change (a radius value, a merged text step) is its own PR with before and
  after screenshots from the gallery.

## Open questions

| Question | Closed by | Default if evidence is neutral |
| --- | --- | --- |
| Dialog mechanism. Native `<dialog>.showModal()` puts the dialog in the browser top layer and makes the rest of the document inert, so a popup portaled to `body` (Select, Menu, Tooltip) and the toast region sit behind it and cannot be used. Either popups portal into the open dialog, or `Dialog` moves to Base UI's dialog under `z-modal`. | Phase 0 spike | Base UI dialog, so all layers share the z-index token scale |
| Barrel cost. One `@lumilio/ui` entry may pull every primitive into a shared chunk. | Phase 1, measured with `vp run test:bundle` (420 KiB gzip entry budget) | One entry; per-family sub-paths only if the measurement demands it, which amends the layering contract |
| Variant helper. | Phase 1 | No library: daisyUI modifiers are already classes, so a lookup table plus `cx` (moved from `features/auth/components/ui/classNames.ts`) is enough |
| Token values: the four text percentages, the `2xs` size, the `media` radius. | Phase 1, checked for WCAG AA on `base-100` and `base-200` in both Lumilio themes | — |
| Radius values. `--radius-box: 1.1rem` and `--radius-field: 0.8rem` are round for a UI that [DESIGN.md](../../DESIGN.md) calls calm and dense. | Phase 1, owner decision from gallery screenshots | Keep today's values |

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
- Rewrite the Component Guidance section of [DESIGN.md](../../DESIGN.md) into
  the design system (tokens, the primitive catalogue, which primitive serves
  which job); add the `src/ui` row to
  [web/ARCHITECTURE.md](../../../web/ARCHITECTURE.md); add a
  `lumilio-ui-primitive` skill and list it in `CLAUDE.md`.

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
`Table`, `Avatar`, and the remaining families. Retire `components/ui`: its
survivors depend on `@/lib` (`ErrorFallback`, `InlineTextEditor`,
`RatingComponent`, `UserAvatar`, `EmptyState`, `PageHeader`), so they are
patterns and move to named families under `components/`. Retire the rest of
`features/auth/components/ui`. Gate every remaining daisyUI component class.

### Phase 6 — Tokens

Migrate text hierarchy, type scale, radius, elevation, and on-media colours
to the closed set; gate the named Tailwind radius and shadow steps; delete
the empty baseline file.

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
- **i18n.** `ui` holds no user-facing literal, the hard-coded `Close` label
  is gone, and `task terminology:check` passes.
- **Docs.** `DESIGN.md`, `web/ARCHITECTURE.md`, the z-index skill, and the
  `lumilio-ui-primitive` skill describe the system as built. On completion
  D1–D4 and the closed questions are extracted to `.agents/decisions/` and
  this file is deleted.
