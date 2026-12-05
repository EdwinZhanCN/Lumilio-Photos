---
name: lumilio-layered-icons
description: Use when drawing, changing, or adding a tier-one icon (a noun of the
  product: navigation, administration, asset types, capabilities, derived
  views) or its hover motion in Lumilio Photos — the 16-unit layered drawing
  procedure, planes and opacities, rigid groups and moving parts, the closed
  set, and the regenerate and verify commands.
---

# Draw A Tier-One Icon In The Layered Style

Intent lives in [DESIGN.md](../../../docs/DESIGN.md) ("Icons", "Icon motion").
This skill is the drawing procedure as this project uses it.

The owner's original `layered-svg-icons` skill was not available to vendor.
This file records the project's override of it and the procedure we follow; it
is not a copy of that skill. The original pairs colours per layer. This
project does not: there is no palette.

## Where things live

| What | Path |
| --- | --- |
| Editable source (parts per icon) | `web/src/ui/icon/source/icons.ts` |
| Path builders (rounded rect, ring, circle, rounded polygon, heart, star) | `web/src/ui/icon/source/shapes.ts` |
| Generator | `web/src/ui/icon/generate.ts` |
| Generated map name to SVG body (never hand-edited) | `web/src/ui/icon/icons.generated.tsx` |
| Component, `IconName`, `iconNames`, `iconHostProps`, `playIconGesture` | `web/src/ui/icon/Icon.tsx` |
| Hover and tap motion | `web/src/ui/icon/icons.css` |
| Review surface | `IconGallery` in the DEV gallery (`/__ui`) |

Features import `Icon` from `@lumilio/ui` only.

## The drawing

- 16-unit grid, `viewBox="0 0 16 16"`, shown at 16 px or 32 px only. Keep
  coordinates on the half unit so edges stay sharp at both sizes. Curves may
  fall between; straight edges may not.
- Filled rounded silhouettes. No strokes, ever. A line is a thin filled bar
  (1 unit wide, round ends). A ring is two subpaths under `evenodd`.
- Planes, drawn bottom to top, every one `currentColor` at a set opacity:
  `body` 0.34 (the object), `front` 0.62 (a nearer face or a second object),
  `mark` 1 (the key mark: the one thing that says what it is), `rim` 0.16 (an
  inset ring of the body, 1 unit in, `ring()` in `shapes.ts`).
- Two or three planes, not five. Overlap is depth: translucent planes darken
  where they cross, which is intended. Where it is not, cut the rear plane to
  its visible sliver (see `assets`, `duplicates`).
- One hue only: the text colour around it. `fg-muted` at rest,
  `accent-text` where you are, `fg-faint` in an empty state.
- Draw in the source, never in the generated file. Add an icon as a list of
  `body/front/mark/rim(d, { part?, group? })` calls.

## Rigid groups and moving parts

- Every rigid object is one `group`; its parts are contiguous in the list and
  move together (the pin with its dot, the tag with its hole, the book with
  its ribbon).
- Every real moving part is its own path with a `part` name (the lid, a
  knob, a ring, the rear photograph). Generated classes: `lm-g-<group>`,
  `lm-p-<part>`.
- Nothing inside a rigid object moves by itself.

## Motion (twelve icons only)

Holds (300 ms each way, keep the pose while the pointer rests): assets,
folders, trash, settings. Gestures (500 to 800 ms once, damped overshoot):
events, people, places, albums, tags, favourites, music, utilities. Every
other icon is static: if no honest motion exists, it does not move.

Rules: at most 2.5 units of travel and 15 degrees; begins 90 ms after the
pointer arrives; keyed on `[data-icon-host]:hover` inside `@media (hover:
hover)` and `prefers-reduced-motion: no-preference`; never on focus. A touch
tap calls `playIconGesture(element)` (sets `data-icon-play` once); holds are
skipped. The host element spreads `iconHostProps`. Pivot points are user
units of the 16-unit drawing.

## The closed set

About thirty-eight, listed by `iconNames`: navigation (assets, events, people,
places, map, albums, folders, tags, favourites, pinboard, music, utilities, trash, settings),
administration (storage, processing, lumen, repository, storage-location,
users, account, appearance, ai, cloud-import, server, about), asset
types (photo, video, audio, document), capabilities (semantic, person, ocr,
species), derived views (duplicates, shared-links, insights, edited).

A noun earns an icon only by gaining a place in navigation or a kind badge;
everything else is a word. Verbs and controls are Lucide line icons (tier
two), never drawn here. Adding a name amends DESIGN.md and this list.

## Regenerate and verify

From `web/` with `node_modules/.bin` on PATH:

    node src/ui/icon/generate.ts          # write icons.generated.tsx
    vp fmt src/ui/icon --write            # output is already format-stable
    node src/ui/icon/generate.ts --check  # exit 1 when stale (generated-files gate)
    CI=1 vp test run src/ui/icon          # freshness, grid, currentColor

Then look: render every icon at 16 px, 32 px and enlarged on `bg-sunken` and
dark, check recognisability, balance, and half-unit edges, and fix the source.
Try the motion in the gallery rows.
