---
name: lumilio-ui
description: Use when building or changing any screen, control, dialog, menu,
  form, list, or page layout in web/ — which `@lumilio/ui` primitive or
  `components/` pattern serves which job, the token utilities, the states
  every surface must handle, and the gates that enforce them.
---

# Build UI From `@lumilio/ui` And The Three Grammars

[DESIGN.md](../../../docs/DESIGN.md) owns intent: the tone, the five rules,
the grammars, the moments, and the verdict for every page. This skill owns the
one copy of the selection matrix, the mandatory states, the token utilities,
and the primitive and pattern contracts.

## Layers

| Layer | Path | May import |
| --- | --- | --- |
| Tokens | `web/src/styles/App.css` | — |
| Primitives | `web/src/ui`, imported only as `@lumilio/ui` | React, `@base-ui/react`, `lucide-react`, itself |
| Patterns | `web/src/components/<family>` | `@lumilio/ui`, `@/lib`, `lucide-react` |
| Pages | `web/src/features/*`, `web/src/app` | patterns, `@lumilio/ui`, `lucide-react` (verbs only) |

- No feature, component, or app module imports `@base-ui/react` or a path
  inside `src/ui`. The one exception is the DEV-only gallery route, which
  `app` imports as `@lumilio/ui/gallery`.
- `src/ui` holds no user-facing copy. Per-instance text is a prop. Default
  accessible names come from `useUiStrings()`; `app` fills
  `UiStringsProvider` from i18n.
- A primitive maps variant props to class lists in a lookup table and joins
  them with `cx`. No variant library.
- A page composes patterns and does not lay itself out.
- A new primitive amends the catalogue below and the matrix in the same PR.

## Token utilities

Only these. No arbitrary values (`text-[13px]`, `rounded-[20px]`), no
`text-base-content/N`, no fixed palette colours (`text-blue-500`,
`bg-white`, `#fff`), no other radius or shadow step.

| Kind | Utilities |
| --- | --- |
| Surface | `bg-bg` page, `bg-bg-sunken` sidebar, table head, wells, `bg-bg-raised` menus, popovers, dialogs, `bg-hover` pointer over a control, `bg-accent-soft` selected row |
| Line | `border-border` hairlines and group outlines, `border-border-strong` control outlines |
| Text | `text-fg`, `text-fg-muted` secondary, `text-fg-subtle` captions and labels, `text-fg-faint` disabled, placeholders, zero values, `text-accent-text` links and the selected label, `text-ink-fg` on an ink button |
| Accent | `accent` selection ring, focus ring, active marker, progress. Never a background, a heading colour, or a button |
| Status | `text-danger`, `text-warning`, `text-success` on an icon and its word only |
| Canvas | `bg-canvas`: the achromatic grey around a picture being judged (Studio, the map of meaning); follows the theme |
| Over media | `bg-media-black` viewer, `bg-media-panel` panels docked to it, `text-on-media`, `text-on-media-muted`, `border-on-media-border`, `bg-on-media-hover`, `bg-scrim` |
| Type | `text-label` (11/16, 500, upper-case Latin), `text-caption` (12/16), `text-body` (14/20, the default), `text-body font-medium` (row names, button labels), `text-title` (16/24, 600), `text-page` (20/28, 600), `text-display` (28/36, 600, first run only), `font-mono text-mono` (technical strings) |
| Weight | `font-normal`, `font-medium`, `font-semibold` |
| Radius | `rounded-sm` 4 px, `rounded-md` 6 px, `rounded-lg` 10 px, `rounded-full`, `rounded-none` |
| Shadow | `shadow-overlay` menus, popovers, tooltips; `shadow-modal` dialogs. Nothing in the page flow |
| Motion | the recipes in `ui/motion.ts` (`popupMotion`, `dialogMotion`, `scrimMotion`, `edgePanelMotion`, `pressMotion`), built from `duration-fast` / `-exit` (hover, press, toggle), `duration-base` / `-exit` (menu, popover, tooltip), `duration-slow` / `-exit` (dialog, panel, viewer), `ease-enter`, `ease-exit`. A transition list names what moves: Tailwind 4 animates `scale-*` and `translate-*` as the `scale` and `translate` properties, not `transform` (gate: `transition-property-mismatch`) |
| Touch | `touch-target` on a small positioned control gives a coarse pointer a 44 px hit area without changing what is drawn; buttons step up a density under `pointer-coarse` by themselves |
| Responsive | `useMediaQuery(mediaQueries.phone | narrow | coarse | reducedMotion)`; a component that adapts to its own width uses a container query (`@container`, `@max-md:`) |
| Layers | `z-sticky`, `z-dropdown`, `z-overlay`, `z-modal`, `z-lightbox`, `z-agent`, `z-tooltip`, `z-toast` ([lumilio-z-index](../lumilio-z-index/SKILL.md)) |
| Space | the 4 px grid: page gutter `px-6`, between sections `gap-8`, label to group `gap-2` |

Controls are 32 px (`md`), 28 px in dense toolbars and tables (`sm`), 40 px on
first-run screens only (`lg`). The focus ring is global; do not restyle it.

## Selection matrix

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

One `ink` button per surface. In a dialog footer the order is Cancel, then
the primary, right-aligned, fixed by `Dialog`'s named action slots. In a page
header the primary is rightmost. No character joins two facts (no middle dot,
bullet, pipe, slash, or dash) in JSX text or a translation value.

## Mandatory states

| Surface | Required | Enforced by |
| --- | --- | --- |
| Asynchronous action | idle; pending with no second activation and no size change; failed with a retry path | `Button` `pending`; component test |
| Collection | loading, empty, filtered-empty with a way to clear, error, ready; load-more pending and failed where it paginates | `CollectionState` takes a status union and a renderer per state |
| Form | label, hint, error, required, disabled per field; dirty, submitting, failed (localized Problem), saved per form | `Field` props; form pattern |
| Overlay | focus in and back; no dismissal while its action is pending; failure shown inside | `Dialog` props; component test |
| Status page | a status sentence; an attention group only when needed; the healthy state said in words | `LedgerPage` requires `status` when `kind="status"` |
| Optional capability | unavailable, with the base workflow usable and a link to Processing | the capability pattern in each feature |

## Primitive catalogue (closed)

All from `@lumilio/ui`. Every primitive forwards `ref`, accepts `className`
for placement only (margin, grid position, width), and spreads the remaining
native props onto its root.

### Actions

```tsx
<Button variant="ink|outline|ghost|danger|link" size="sm|md|lg" pending
        leadingIcon={<Upload />} trailingIcon={…} fullWidth
        render={<Link to="/x" />}>Label</Button>     // default: outline, md, type="button"
<IconButton label="Close" icon={<X />} variant="ghost|outline|ink|danger"
            size="sm|md|lg" pressed pending tooltip={false} onMedia />  // label is required by type
<ButtonGroup>…</ButtonGroup>                          // joins adjacent outline buttons
<Spinner size={16} label="Loading" />                 // the only thing allowed to repeat
```

`pending` keeps the width, shows a spinner in place of the leading icon, sets
`aria-busy`, and ignores activation. `onMedia` draws the control for a
photograph or the black viewer (`text-on-media`, `bg-on-media-hover`). Press
feedback (3%, 6% for an icon button) is built in.

### Overlays

```tsx
<Dialog open onOpenChange title="New album" description="…" size="sm|md|lg"
        step={{ current: 2, total: 4 }}
        primaryAction={{ label, onClick, pending, disabled, variant: "ink|danger", form: "form-id" }}
        secondaryAction={{ label, onClick }}          // optional, left of Cancel
        cancelLabel="Cancel" hideCancel
        error={<Alert tone="danger">…</Alert>}        // failure shown inside
        dismissible={!pending}>                        // false blocks Escape, backdrop, and Close
  body
</Dialog>
<ConfirmDialog open onOpenChange title="Delete 12 assets permanently?"
               description="This cannot be undone." confirmLabel="Delete 12 assets"
               tone="danger|default" onConfirm pending error />
<Menu trigger={<IconButton label="More" icon={<MoreHorizontal />} />} align="start|end" side="bottom|top|right|left">
  <MenuLabel>…</MenuLabel>
  <MenuItem icon={<Pencil />} onSelect={…} disabled shortcut="⌘E">Rename</MenuItem>
  <MenuItem render={<Link to="…" />}>Open</MenuItem>
  <MenuCheckboxItem checked onCheckedChange>…</MenuCheckboxItem>
  <MenuRadioGroup value onValueChange><MenuRadioItem value="a">…</MenuRadioItem></MenuRadioGroup>
  <MenuSeparator />
  <MenuItem danger icon={<Trash2 />} onSelect={…}>Delete</MenuItem>
</Menu>
<ContextMenu content={<>…MenuItems…</>}>target</ContextMenu>
<Popover trigger={…} title="Filter" align side open onOpenChange>content</Popover>
<Tooltip content="One sentence" side="top"><IconButton … /></Tooltip>
<Drawer open onOpenChange side="left|right|bottom" title="…">…</Drawer>  // narrow screens only
```

`Dialog` is Base UI's dialog under `z-modal`, never native `<dialog>`: popups
and the toast region stay usable above it. Popups portal to `body`, stay in
the viewport without a size from the caller, and use `z-dropdown`
(`z-tooltip` when opened from inside a dialog or the viewer, which Base UI's
positioner handles through the shared portal layer class).

### Forms

```tsx
<Field label="Name" hint="Shown on the share page." error={problemText} required disabled>
  <Input size="sm|md|lg" leadingIcon={<Search />} trailing={<Kbd>⌘K</Kbd>} invalid />
</Field>
<Textarea rows={3} />
<PasswordInput />                                      // Input with a reveal toggle
<Checkbox checked onCheckedChange indeterminate label="…" description="…" />
<Switch checked onCheckedChange label="…" description="…" />
<RadioGroup value onValueChange orientation="vertical|horizontal"
            options={[{ value, label, description, disabled }]} />
<Slider value onValueChange min max step aria-label="…" />
<Select value onValueChange placeholder size aria-label
        options={[{ value, label, disabled }]} />
<Combobox value onValueChange options inputValue onInputValueChange loading
          placeholder emptyText multiple aria-label />
<SegmentedControl value onValueChange size aria-label
                  options={[{ value, label, icon }]} />
<Tabs value onValueChange tabs={[{ value, label, count, disabled }]} aria-label />
<TabPanel value="a" active={value}>…</TabPanel>
<InlineEdit value onCommit={async (next) => …} aria-label placeholder validate />
```

`Field` wires label, hint, and error to the control through context (`id`,
`aria-describedby`, `aria-invalid`, `required`, `disabled`). A control used
without a visible label requires `aria-label`.

### Display

```tsx
<Badge tone="neutral|warning|danger|success|accent" icon={<TriangleAlert />}>RAW</Badge>
<Alert tone="neutral|warning|danger|success" title="…" action={<Button …/>}>sentence</Alert>
<Skeleton className="h-4 w-32" />                      // static, no shimmer
<ProgressBar value={31} max={100} tone="neutral|accent" aria-label="…" />
<Kbd>⌘K</Kbd>
<Avatar name="Ada" src size={24|32|64} />
<Table><TableHead><TableRow><TableHeaderCell align="left|right" width sort onSort hideBelow="sm|md|lg">…
       <TableBody><TableRow selected onClick><TableCell align numeric muted mono wrap hideBelow>…
// hideBelow drops a secondary column when the table's container is narrower than
// the breakpoint, so a table never scrolls sideways on a phone; `wrap` lets the
// column that gives way wrap. Never give a table a fixed min-width.
<Disclosure title="Details" defaultOpen>…</Disclosure>
<Icon name="assets" size={16|32} />                    // the tier-one set
<Count value={12} />                                   // slides when the number changes
```

`Badge` is neutral and outlined by default; it takes a colour only for a
warning or a failure. `Alert` has `fg` text with the status colour on its icon
and title. Tier-one icon names are the union `IconName`; a host that should
play the icon's hover motion spreads `iconHostProps` onto itself.

## Pattern catalogue

```tsx
import { TablePage, LedgerPage, WorkbenchPage, PageHeader, Section, SidePanel, SelectionBar } from "@/components/page";
import { Group, Row, SpecStrip, DefinitionList, Timestamp, StatusSentence, AttentionGroup, CapacityBar } from "@/components/ledger";
import { CoverTile, PersonTile, EmptyState, CollectionState, FilterChips } from "@/components/collection";

<TablePage header={<PageHeader title="Assets" count={301} actions={…} />}
           selection={<SelectionBar count={3} onClose actions={…} />}   // replaces the header while set
           toolbar={<FilterChips … />}>
  grid
</TablePage>

<LedgerPage kind="status" header={<PageHeader title="Storage" actions={…} />}
            status={<StatusSentence tone="ok|busy|attention" caption="Checked 2 minutes ago">All storage is reachable, with 53.1 GB free.</StatusSentence>}
            attention={<AttentionGroup>…Rows…</AttentionGroup>}>
  <Section label="Repositories" description="One sentence." action={…}>
    <Group columns={[{ label: "Assets", align: "right", width: 84 }, …]}>
      <Row icon="repository" name="Family" description="…" mono="/data/family"
           cells={[<Count …/>, <Timestamp value={…} />]} state={<Badge tone="warning">Missing files</Badge>}
           action={<Button size="sm">Scan</Button>} menu={<>…MenuItems…</>} to="/…" />
    </Group>
  </Section>
</LedgerPage>
<LedgerPage kind="plain" header={…}>…</LedgerPage>

<WorkbenchPage surround="black|canvas|page" bar={…} leftRail={…}
               panel={<SidePanel title="Info" onClose width={360}>…</SidePanel>}>object</WorkbenchPage>

<PageHeader title count facts="One line of facts." breadcrumb={…} actions={…} />
<SpecStrip items={[{ label: "Used", value: "12.4 GB" }, { label: "Free", value: null }]} />  // null draws a dash
<DefinitionList items={[{ label: "Camera", value: "X-T5" }]} />
<Timestamp value={isoOrDate} />                        // relative text, exact time on hover
<CapacityBar used={…} total={…} aria-label="…" />
<CoverTile to cover={url} title caption countLabel="216 assets" action />   // text below the picture, 4 px radius; a count carries its unit
<PersonTile to src name count />
<EmptyState icon="albums" title sentence action />
<CollectionState status="loading|empty|filtered-empty|error|ready"
                 loading={…} empty={…} filteredEmpty={{ onClear }} error={{ problem, onRetry }}>ready</CollectionState>
```

The media grid stays in `features/assets` behind its public entry.

## The gate

`web/scripts/check-source-boundaries.ts` reads `className` expressions and
class-helper arguments from the TypeScript AST. Outside `src/ui` it rejects
daisyUI component classes, `@base-ui/react` imports, `<dialog>`, arbitrary
font sizes and radii, `text-base-content/N`, off-token radius and shadow
steps, and fixed palette colours. Everywhere, locale files included, it
rejects a middle dot, bullet, or pipe joining facts. Everywhere, `src/ui`
included, it rejects a transition list that leaves out a property its class
list animates. In locale files it holds each value to its slot's budget
(`copy-budget`): a description, hint, or help line at most 100 English or 50
Chinese characters, anything else at most 160 or 80; a `…disclosure` key is
exempt, because a Disclosure is where long explanation belongs. Each rule has a failing
and a passing fixture. Existing uses sit in a per-file baseline that can lose
entries and never gain them; fix the code, never extend the baseline.

## Verify

- A new or changed primitive appears in every variant and state on the
  DEV-only gallery (`/__ui`) and has a Browser Mode component test beside it.
- `vp node scripts/check-source-boundaries.ts` reports nothing new.
- The screen passes `DESIGN.md` section 9 in Light and Dark, English and
  Chinese, at 1280 px and 390 px: at 390 px no sideways scroll, a page
  header on one row, and no control a finger cannot hit.
