# Decision: The package-size rule does not count generated files

Status: implemented 2026-12-03 (owner). It changes the `lines` measure of the
`budgets` rule kind described in the [Atlas README](../../docs/atlas/README.md#rules).

## Problem

`package-size` counted every non-test `.go` file as production lines.
`server/internal/catalog/repo` is the sqlc package: of its 30,894 lines,
30,720 are sqlc output and 174 are hand-written helpers. It therefore carried
a recorded ceiling of 30,677, and because ceilings only fall, every new sqlc
query failed `task atlas:check` (the Places and timeline queries of
2026-12-02 did). The finding's remedy, "split the package or move code out",
is not open: splitting the sqlc package was a non-goal of the
server-structure plan ([catalog database boundary](2026-12-03-catalog-database-boundary.md)),
and table ownership is held by the Atlas `tables` rule instead. The rule
exists so a package stays small enough to read and review whole; nobody reads
or reviews generated code, whose review happens in `queries/*.sql`.

## Decision

A file that Go's convention marks as generated (`ast.IsGenerated`: a
`// Code generated … DO NOT EDIT.` line before the package clause) is still
parsed for every other fact, but its lines are not counted toward the
package's size. `catalog/repo` now measures its hand-written lines, falls
under the default of 5,000, and its ceiling is dropped by `task atlas:lock`.
Hand-written code added to the sqlc package is still counted.

## Alternatives considered

- Exempting `catalog/repo` through the rule's `except` list. It would also
  stop counting the hand-written helpers in that package, so logic could
  grow there unseen, and any other generated package would need its own
  entry.
- Raising the ceiling on each new query. Ceilings only fall by design; a
  ceiling raised by hand stops meaning anything.
- Splitting the sqlc output into several packages. Rejected already by the
  [catalog database boundary](2026-12-03-catalog-database-boundary.md): one
  generated package, ownership checked per table.
