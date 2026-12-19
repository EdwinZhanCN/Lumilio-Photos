# location-projection

| | |
|---|---|
| Behaviour source | `migration/inputs/machines/location-projection.md` (old server at `44d47d07`): its Guards, Writers and Open sections stay the reference for what each transition checks and writes |
| Owner | `internal/place` (the table is declared there with `table.New("location-projection", ...)`) |
| Kind | persisted |
| State lives in | location_projection_state |
| Only writer | `place/store.Projection` |
| Serialized by | the catalog writer: every transition is one write transaction (DESIGN 6.1) |

## States

| State | Meaning (predicate) | Initial? | Terminal? | Cite |
| --- | --- | --- | --- | --- |
| Absent | no row | yes | no | n/a |
| dirty | `source_revision > published_revision AND terminal_error IS NULL` (a new row is created dirty: source 1, published 0) | yes (first fact) | no | migration:2458-2470; scheduler.go:337 |
| clean | `source_revision = published_revision` | no | no | server/internal/catalog/repo/queries/locations.sql:22-28 |
| terminal-failed | `terminal_error IS NOT NULL AND published_revision < source_revision`; scheduler skips it | no | no (cleared by source advance or retry) | server/internal/ingest/commit/catalog_handlers.go:428; scheduler.go:337 |

Initial: `Absent`, `dirty`.

## Events

| Event | Trigger | Cite |
| --- | --- | --- |
| source-advance | triggers `location_projection_asset_delete`, `_asset_facts_update`, `_entry_delete`, `_entry_insert`, `_entry_update`: upsert, `source_revision+1` | migration:2455-2570 |
| rebuild-request | POST /api/v1/locations/rebuild: `source_revision+1`, `RequestLocationProjectionTx`, link in `location_projection_receipt_scopes` | server/internal/places/service.go:70-122 (UPDATE at :103), work/pipeline/catalog.go:164-179 |
| mark-dirty | `MarkLocationProjectionScopeDirty`: `source_revision+1`, clears terminal_error | locations.sql:14-20 |
| apply-partial | commit with `Prepared.Complete=false`: mutations applied, `published_revision` unchanged | places/service.go:423-424 |
| apply-complete | commit with `Complete=true`: `PublishLocationProjectionRevision` | places/service.go:426-436 |
| commit-stale | commit's revision no longer equals row | catalog_handlers.go:462-472, places/service.go:434-436 |
| commit-duplicate | `Complete && published >= source` | catalog_handlers.go:473-475 |
| terminal-failure | `ApplyProjectionTerminalFailure` for kind `location` | catalog_handlers.go:423-428; UNKNOWN: no production caller found |
| retry | retry handler re-requests rows with terminal_error | work/processing/retry.go:161-205 |
| scope-delete | repository or owner deleted | migration:820-824 (cascade) |
| restart | no startup code for this table; scheduler selects dirty rows each pass | ingest/queue/scheduler.go:337 |
| timeout (or cancel) | none | UNKNOWN: none found |

## Table

Cell grammar: DESIGN.md section 5. Every cell is one or more outcomes (`-> state`, `refused(...)`) and a note after ` — `.

| State | source-advance | rebuild-request | apply-partial | apply-complete | commit-stale | commit-duplicate |
| --- | --- | --- | --- | --- | --- | --- |
| Absent | -> dirty — (INSERT ... source 1 published 0, migration:2458-2470) | -> Absent — resolved (undecided in the input): with no scope the receipt is accepted and completed at once; no row appears | refused(commit sees no row -> OutcomeStale, catalog_handlers.go:465-467) | refused(OutcomeStale, same) | -> Absent | -> Absent — resolved (undecided in the input): default: no-op. |
| dirty | -> dirty — (source+1, migration:2470) | -> dirty — (source+1, places/service.go:103) | -> dirty — (places/service.go:423) | -> clean — (locations.sql:22-28) [G1] | -> dirty — (no write, OutcomeStale) | refused(not-applicable) — resolved (undecided in the input): default: refuse |
| clean | -> dirty — (source+1) | -> dirty — (source+1) | -> clean — resolved (undecided in the input): default: ignore. | refused(`published >= source` -> OutcomeDuplicate, catalog_handlers.go:473-475) | -> clean | -> clean — (no write) |
| terminal-failed | -> dirty — (source+1 and trigger `location_projection_clear_terminal_on_source_advance` clears error, migration:2506-2517) | -> dirty — (clears terminal_error via catalog.go:173, plus source+1) | -> terminal-failed — resolved (undecided in the input): default: ignore. | -> terminal-failed — resolved (undecided in the input): default: ignore. | -> terminal-failed | -> terminal-failed — resolved (undecided in the input): default: ignore. |

| State | terminal-failure | retry | scope-delete | restart |
| --- | --- | --- | --- | --- |
| Absent | refused(`UPDATE ... WHERE repository_id=? AND owner_id=?` matches none, catalog_handlers.go:428) | -> Absent — resolved (undecided in the input): default: no-op. | -> Absent | -> Absent — resolved (undecided in the input): default: no-op. |
| dirty | -> terminal-failed ; -> dirty — (catalog_handlers.go:428 `AND published_revision<source_revision`); dirty (nothing written, OutcomeDuplicate, catalog_handlers.go:435-438) when source_revision moved since the delivery (source-advance, rebuild-request, mark-dirty; amendment 495) | -> dirty — (no row selected: `WHERE terminal_error IS NOT NULL`, retry.go:161) | -> Absent | -> dirty — (scheduler re-derives, scheduler.go:337) |
| clean | refused(`published_revision<source_revision` fails, catalog_handlers.go:428) | -> clean — (not selected) | -> Absent | -> clean |
| terminal-failed | -> terminal-failed — (overwrite, catalog_handlers.go:428) | -> dirty — (RequestLocationProjectionTx sets terminal_error NULL, catalog.go:173) | -> Absent | -> terminal-failed — (scheduler skips, scheduler.go:337) |

Added columns: events the input declares without a matrix column.

| State | mark-dirty | timeout (or cancel) |
| --- | --- | --- |
| Absent | -> Absent — added column: source_revision + 1 and terminal_error cleared; an UPDATE that matches no row changes nothing | -> Absent — added column: none exists |
| dirty | -> dirty — added column: source_revision + 1 and terminal_error cleared; an UPDATE that matches no row changes nothing | -> dirty — added column: none exists |
| clean | -> dirty — added column: source_revision + 1 and terminal_error cleared; an UPDATE that matches no row changes nothing | -> clean — added column: none exists |
| terminal-failed | -> dirty — added column: source_revision + 1 and terminal_error cleared; an UPDATE that matches no row changes nothing | -> terminal-failed — added column: none exists |

## Unreachable states

None.

## Resolved cells

| State | Event | Outcome | Decided by |
|---|---|---|---|
| Absent | rebuild-request | `-> Absent` | with no scope the receipt is accepted and completed at once; no row appears [input Open; questions.md F] |
| Absent | commit-duplicate | `-> Absent` | default: no-op. [input Open; questions.md F] |
| dirty | commit-duplicate | `refused(not-applicable)` | default: refuse [questions.md F: no line of the input decides the pair, so refuse] |
| clean | apply-partial | `-> clean` | default: ignore. [input Open; questions.md F] |
| terminal-failed | apply-partial | `-> terminal-failed` | default: ignore. [input Open; questions.md F] |
| terminal-failed | apply-complete | `-> terminal-failed` | default: ignore. [input Open; questions.md F] |
| terminal-failed | commit-duplicate | `-> terminal-failed` | default: ignore. [input Open; questions.md F] |
| Absent | retry | `-> Absent` | default: no-op. [input Open; questions.md F] |
| Absent | restart | `-> Absent` | default: no-op. [input Open; questions.md F] |
| Absent | mark-dirty | `-> Absent` | column added (the input declares the event and has no column for it): source_revision + 1 and terminal_error cleared; an UPDATE that matches no row changes nothing |
| Absent | timeout | `-> Absent` | column added (the input declares the event and has no column for it): none exists |
| dirty | mark-dirty | `-> dirty` | column added (the input declares the event and has no column for it): source_revision + 1 and terminal_error cleared; an UPDATE that matches no row changes nothing |
| dirty | timeout | `-> dirty` | column added (the input declares the event and has no column for it): none exists |
| clean | mark-dirty | `-> dirty` | column added (the input declares the event and has no column for it): source_revision + 1 and terminal_error cleared; an UPDATE that matches no row changes nothing |
| clean | timeout | `-> clean` | column added (the input declares the event and has no column for it): none exists |
| terminal-failed | mark-dirty | `-> dirty` | column added (the input declares the event and has no column for it): source_revision + 1 and terminal_error cleared; an UPDATE that matches no row changes nothing |
| terminal-failed | timeout | `-> terminal-failed` | column added (the input declares the event and has no column for it): none exists |
