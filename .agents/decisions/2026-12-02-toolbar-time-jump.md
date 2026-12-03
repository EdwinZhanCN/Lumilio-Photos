# Decision: The collection is jumped by a toolbar month matrix

Status: implemented 2026-12-02 (owner). It replaces the right-edge time ruler
described in [DESIGN.md](../../docs/DESIGN.md).

## Problem

A ruler drawn from the months already loaded cannot show the rest of a
collection, and years with few assets stack on top of each other at the
bottom of that ruler. A column of hairlines also spends a permanent strip of
the wall on a control that is idle most of the time.

## Decision

The browse toolbar carries a date control. Opening it shows every year of the
current filter as one row of twelve months. A month's darkness is its share
of the busiest month, and the month in view carries the accent ring. Choosing
a month scrolls to it when it is already loaded, and otherwise reopens the
wall at that month's list offset from `POST /api/v1/assets/timeline`. The wall
keeps its full width. A date hint appears at the right edge only while the
wall is scrolling.

## Alternatives considered

- Repairing the right-edge ruler with a full histogram, a minimum gap between
  year labels, and a jump on release. It still reserves a column of the wall
  for a control that is usually idle, and sparse years stay visually crushed
  even when their labels no longer overlap.
- An Immich-style virtual timeline that estimates every month's height and
  fetches only the visible month. It reaches any month without an offset
  jump, and it requires replacing the paged wall, including both gallery
  layouts, before the navigation itself can be judged.
- Apple Photos' year, month, and all scales. That is a second way of looking
  at the collection, not the control for moving through the wall the person
  is already in.

## Consequences

- `POST /api/v1/assets/timeline` returns one bucket per month with the
  collapsed browse row's offset, using the same filter and sort as the wall.
- Search results and pinned agent results do not show the control: their
  order is not the calendar order the offsets describe.
