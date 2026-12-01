# Decision: harden the UI system at the layer each defect came from

Status: implemented, 2026-12-01. This record extracts the decisions of the UI
system hardening plan, which followed a hands-on review of the rebuilt web app
and was deleted on completion. It builds on
[the UI system decision](2026-11-30-ui-system.md).

## Problem

The owner listed ten observations after the light-table rebuild. An audit of
every main page (1440 px light and dark, 390 px phone) and runtime probes found
that they came from seven causes, not ten defects:

- **Motion was hand-written per component.** Popups listed `transform` in
  their transition but animated Tailwind 4's separate `scale` property, so the
  scale jumped and only opacity eased. The viewer mounted on slide 0 and an
  effect slid it to the asset. The shared-element flight found its tile by
  asset id, so in search it returned to Best Matches.
- **Edges had no safe inset.** Time ruler labels were cut off at the top, and
  the Settings rail was narrower than its labels.
- **Responsive behaviour stopped at `flex-wrap`.** On a phone the header took
  three rows, tables scrolled sideways, Settings was a 1126 px hidden tab strip,
  and targets were 20 to 22 px.
- **Theme roles were conflated.** `on-media` (content over a photograph) was
  used as "dark chrome", which pinned Studio and Lumen Intelligence to dark.
- **Typography leaked into prose.** `body` set `tabular-nums`, which widened
  every hyphen in Inter.
- **Copy had no budget per slot.** Many descriptions only restated their
  label.
- **The assistant was a separate place.** This is information architecture,
  not a defect.

## Decision

1. **Motion recipes live in `ui/motion.ts`.** The source-boundary gate rule
   `transition-property-mismatch` rejects a transition list that omits a
   property its class list animates, in `src/ui` too.
2. **Derive at render; never correct with an effect.** The viewer's slide is
   derived from the route, and the viewer mounts only once it knows the slide.
   An external jump moves Swiper with speed 0.
3. **Shared elements are identified by occurrence.** The gallery records the
   activated tile (`rememberViewerOrigin`). `tileFor` returns that tile, then
   the asset's tile in the same group, then the first match. The opening flight
   is a ghost of the tile's loaded picture, uncropping to a box known before the
   full image loads (PhotoSwipe, iOS Photos). For that, the viewer draws a
   picture contained in the stage and never larger than the original. The
   viewer takes focus and returns it to the tile.
4. **Adaptive, not only fluid.**
   - `useMediaQuery(mediaQueries.*)` in `@lumilio/ui` replaces five duplicate
     hooks.
   - On a phone the Assets header collapses its controls into icons and a View
     menu.
   - Settings is a drill-down on a phone.
   - Table columns take `hideBelow` (container queries) and cells may `wrap`.
     A table never gets a fixed min-width.
   - Coarse pointers: buttons step up a density, and small positioned controls
     get a 44 px hit area through `touch-target`.
5. **A `canvas` surface token.** Studio and the map of meaning follow the app
   theme on an achromatic grey. Only the viewer stays black, and only content
   drawn over a photograph uses `on-media`.
6. **Tabular figures are opted into** where numbers align, never on `body`.
7. **Copy budgets are a gate.** The locale rule `copy-budget` holds a
   description to 100 English or 50 Chinese characters and anything else to
   160 or 80. Disclosure text is exempt. Descriptions that only restated their
   label were removed.
8. **A count carries its unit.** `CoverTile` takes `countLabel`.
9. **An audio tile's picture is laid over the tile.** Placed after the text
   block, the lazy image sat below the clip and was never fetched, so artwork
   never showed. A tile without artwork is a sleeve set from the track's tags.

## Deferred: the assistant entry

Two directions were prototyped as clickable pages:

- One field that both searches and asks, with the answer laid above the wall.
- A windowless assistant whose outputs land where the page already keeps
  them: question and sentence in the header, tool calls as editable steps
  beside the manual filters, refs as wall sections, `spark_card` on the time
  ruler, confirmations as the header's primary action.

The owner kept the current docked panel for now. Any new direction should start
from the agent's real outputs (text, tool executions, widgets, confirmations,
receipts, run states) rather than from a chat layout.

## Alternatives that lost

- **Fixing each observation where it was seen.** The same classes of defect
  had siblings on other pages, and nothing stopped them from coming back.
- **A variant library or Storybook for motion.** A shared recipe module plus a
  gate is smaller and holds in review.
- **Widening `touch-target` to set `position: relative`.** It overrode callers'
  absolute placement (the dialog close button). Buttons grow by density
  instead.
