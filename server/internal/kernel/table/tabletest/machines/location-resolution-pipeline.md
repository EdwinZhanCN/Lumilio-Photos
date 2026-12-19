# location-resolution-pipeline

| | |
|---|---|
| Behaviour source | `migration/inputs/machines/location-resolution-pipeline.md` (old server at `44d47d07`): its Guards, Writers and Open sections stay the reference for what each transition checks and writes |
| Owner | `internal/place` (the table is declared there with `table.New("location-resolution-pipeline", ...)`) |
| Kind | persisted |
| State lives in | location_resolution_pipeline_state |
| Only writer | `place/store.Resolution` |
| Serialized by | the catalog writer: every transition is one write transaction (DESIGN 6.1) |

## States

| State | Meaning (predicate) | Initial? | Terminal? | Cite |
| --- | --- | --- | --- | --- |
| Absent | no row | yes | no | n/a |
| pending | `projection_version > applied_revision AND terminal_error IS NULL` | yes (first request inserts version 1, applied 0) | no | server/internal/work/pipeline/catalog.go:181-188; scheduler.go:363 |
| applied | `applied_revision = projection_version` | no | no | server/internal/places/service.go:954 |
| terminal-failed | `terminal_error IS NOT NULL`; scheduler skips | no | no (cleared by request) | catalog_handlers.go:418; scheduler.go:363 |

Initial: `Absent`, `pending`.

## Events

| Event | Trigger | Cite |
| --- | --- | --- |
| request | `RequestLocationResolutionTx(geocodingRevision)`: upsert `source_revision=MAX(old,new)`, `projection_version+1`, `terminal_error=NULL`; callers: geocoding settings update when enabled (system/settings.go:474-476), a complete location projection publish when geocoding enabled (places/service.go:444-448), retry handler (work/processing/retry.go:199) | catalog.go:181-188 |
| apply-partial | commit with `Prepared.Complete=false` (25-cluster batches or pending backoff) | places/service.go:951-953 |
| apply-complete | commit with `Complete=true` and `projectionVersion>0` | places/service.go:954-958 |
| apply-disabled | geocoding disabled at commit time and the settings revision is still `prepared.Revision`: `applied_revision=projection_version`, no item written. Checked after the revision (commit-stale wins when both hold; amendment 440) | places/service.go:892-905 |
| commit-stale | settings revision differs from `prepared.Revision` (checked before whether geocoding is enabled, so a batch prepared at a revision that disabling geocoding moved past is stale, not apply-disabled; amendment 440), or row source/version differs | places/service.go:892-894, 899; catalog_handlers.go:503-505 |
| commit-duplicate | `applied >= version` | catalog_handlers.go:506-508 |
| terminal-failure | `ApplyProjectionTerminalFailure` kind `location_resolution` | catalog_handlers.go:418; UNKNOWN: no production caller found |
| retry | retry handler when `terminal_error IS NOT NULL` | work/processing/retry.go:196-200 |
| restart (or timeout, cancel) | no startup code; scheduler selects pending row each pass; per-batch snooze `NextDelay` >= 1s while clusters wait for backoff | scheduler.go:363; places/service.go:866-876 |

## Event aliases

A declared event, or an input column, that a column of the table decides under another name (DESIGN 5.1).

| Event | Decided by column |
| --- | --- |
| restart / timeout / cancel | restart |

## Table

Cell grammar: DESIGN.md section 5. Every cell is one or more outcomes (`-> state`, `refused(...)`) and a note after ` — `.

| State | request | apply-partial | apply-complete | apply-disabled | commit-stale | commit-duplicate |
| --- | --- | --- | --- | --- | --- | --- |
| Absent | -> pending — (INSERT version 1, applied 0, catalog.go:186) | refused(OutcomeStale, no row, catalog_handlers.go:497-499) | refused(OutcomeStale) | refused(OutcomeStale) | -> Absent | -> Absent — resolved (undecided in the input): default: ignore. |
| pending | -> pending — (version+1, error cleared, catalog.go:186) | -> pending — (places/service.go:951-953) | -> applied — (places/service.go:954) [G1] | -> applied — (places/service.go:901, only at the claimed revision) [G1] | -> pending — (no write; the row is not derived again until a request moves its source revision to the geocoding revision, amendment 440) | refused(not-applicable) — resolved (undecided in the input): default: refuse |
| applied | -> pending — (version+1 makes version>applied, catalog.go:186) | refused(duplicate: `applied >= version`, catalog_handlers.go:506-508) | refused(duplicate) | refused(duplicate) | -> applied | -> applied — (no write) |
| terminal-failed | -> pending — (`terminal_error=NULL`, catalog.go:186) | refused(not-applicable) — resolved (undecided in the input): default: refuse | refused(not-applicable) — resolved (undecided in the input): default: refuse | refused(not-applicable) — resolved (undecided in the input): default: refuse | -> terminal-failed | -> terminal-failed — resolved (undecided in the input): default: ignore. |

| State | terminal-failure | retry | restart |
| --- | --- | --- | --- |
| Absent | refused(`UPDATE ... WHERE scope=?` matches none, catalog_handlers.go:418) | -> Absent — (query selects none, retry.go:196) | -> Absent — resolved (undecided in the input): default: ignore. |
| pending | -> terminal-failed ; -> pending — (`applied_revision<projection_version`, catalog_handlers.go:418); pending (nothing written, OutcomeDuplicate, catalog_handlers.go:435-438) when source_revision or projection_version moved since the delivery (request; amendment 495) | -> pending — (not selected) | -> pending — (scheduler.go:363, and only while due: see Deriving) |
| applied | refused(`applied_revision<projection_version` false, catalog_handlers.go:418) | -> applied — (not selected) | -> applied |
| terminal-failed | -> terminal-failed — (overwrite) | -> pending — (retry.go:199 -> catalog.go:186) | -> terminal-failed — (scheduler skips) |

## Deriving

Amendment 440. The deriver's read (`place/store.Resolution.Derive`, legacy `ingest/queue/scheduler.go:363`) returns
the one delivery, keyed by (`source_revision`, `projection_version`), exactly when `place.ResolutionDue(row,
revision)` says so, where `revision` is `place_geocoding.revision` (1 while no row exists, amendment 440 item 3)
read in the same snapshot as the row:

| Row | Due |
| --- | --- |
| Absent | no |
| applied (`projection_version <= applied_revision`) | no |
| terminal-failed (`terminal_error IS NOT NULL`) | no |
| pending, `source_revision` = `revision` | yes |
| pending, `source_revision` < `revision` | no: no delivery can apply it (prepare and commit compare the batch's revision with the settings, places/service.go:787, 892-894), and only a request moves `source_revision` |

The last row is the old server's row that disabling geocoding leaves pending (the PATCH moves the revision and
requests nothing, `system/settings.go:339-341, 474-476`). It stays `pending` here as it did there, and the
processing summary counts it as the old one did (`work/processing/summary.go:272`); what differs is that the old
scheduler derived a delivery for it on every pass, each of which ended stale, while this deriver derives none (the
wake after a finished delivery, DESIGN 7.3 (b), would otherwise derive it again at once; DESIGN 7.3 "A source's due
predicate covers its staleness test"). `source_revision > revision` cannot occur: the revision only grows and a
request writes `MAX(old, new)`. A re-enabling PATCH requests at the new revision and the row is due again.

## Unreachable states

None.

## Resolved cells

| State | Event | Outcome | Decided by |
|---|---|---|---|
| Absent | commit-duplicate | `-> Absent` | default: ignore. [input Open; questions.md F] |
| pending | commit-duplicate | `refused(not-applicable)` | default: refuse [questions.md F: no line of the input decides the pair, so refuse] |
| terminal-failed | apply-partial | `refused(not-applicable)` | default: refuse [questions.md F: no line of the input decides the pair, so refuse] |
| terminal-failed | apply-complete | `refused(not-applicable)` | default: refuse [questions.md F: no line of the input decides the pair, so refuse] |
| terminal-failed | apply-disabled | `refused(not-applicable)` | default: refuse [questions.md F: no line of the input decides the pair, so refuse] |
| terminal-failed | commit-duplicate | `-> terminal-failed` | default: ignore. [input Open; questions.md F] |
| Absent | restart | `-> Absent` | default: ignore. [input Open; questions.md F] |
