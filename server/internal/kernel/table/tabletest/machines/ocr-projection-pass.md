# ocr-projection-pass

| | |
|---|---|
| Behaviour source | `migration/inputs/machines/ocr-projection-pass.md` (old server at `44d47d07`): its Guards, Writers and Open sections stay the reference for what each transition checks and writes |
| Owner | `internal/search` (the table is declared there with `table.New("ocr-projection-pass", ...)`) |
| Kind | persisted |
| State lives in | ocr_projection_pipeline_state |
| Only writer | `search/store.OCRPass` |
| Serialized by | the catalog writer: every transition is one write transaction (DESIGN 6.1) |

## States

| State | Derivation | Initial? | Terminal? | Cite |
| --- | --- | --- | --- | --- |
| (none) | no row; created lazily when the outbox first has rows | yes | no | SC:149-155 |
| idle | `applied_revision >= projection_version` | no | no | SC:154 |
| running | `projection_version > applied_revision` and `terminal_error IS NULL` | no | no | SC:373 |
| failed | `projection_version > applied_revision` and `terminal_error IS NOT NULL` | no | no (retry reopens) | SC:373; CH:420 |

Initial: `(none)`.

## Events

| Event | Trigger | Cite |
| --- | --- | --- |
| E1 scheduler_pass | `ScheduleOnce` runs `ensureOCRState` first on every pass; opens a pass if the outbox has rows and (no row or the previous pass is idle). | SC:107-109,149-155 |
| E2 batch_applied_more | Coordinator applies a batch with `Complete=false` (more rows remain); acknowledges its entries. | CH:523-545; PR:551-562 |
| E3 batch_applied_complete | Coordinator applies a batch with `Complete=true`: sets `applied_revision = projection_version`, clears `terminal_error`. | CH:546-549 |
| E4 stale_batch | A batch from an older pass arrives (versions differ). | CH:529-531 |
| E5 duplicate_batch | A batch arrives after the pass completed. | CH:532-534 |
| E6 terminal_failure | `ApplyProjectionTerminalFailure` for kind `ocr` writes `terminal_error`. UNKNOWN: no production caller. | CH:420; server/internal/ingest/commit/typed_catalog.go:122 |
| E7 admin_retry | Stage retry for text_search. | RT:63-64 |
| E8 restart | Restart; no startup write; the scheduler pass re-derives a job for a running pass. | SC:373-377 |
| E9 index_rebuilt_at_startup | Bleve rebuild clears the outbox; the pass row is untouched. | server/internal/search/bleveocr/rebuild.go:166 |

## Table

Cell grammar: DESIGN.md section 5. Every cell is one or more outcomes (`-> state`, `refused(...)`) and a note after ` — `.

| State | E1 scheduler_pass | E2 batch_applied_more | E3 batch_applied_complete | E4 stale_batch | E5 duplicate_batch |
| --- | --- | --- | --- | --- | --- |
| (none) | -> running ; -> (none) — if the outbox has rows (INSERT 'all',1,1,0) else stays (none) SC:151-153; amendment 156 | refused(stale: no row, OutcomeStale) — CH:526-528 | refused(stale: no row) — CH:526-528 | refused(stale) — CH:526-528 | refused(stale) — CH:526-528 |
| idle | -> running ; -> idle — (versions both +1) if the outbox has rows, else idle SC:153-154; amendment 156 | refused(duplicate: `applied >= version`) — CH:532-534 | refused(duplicate) — CH:532-534 | refused(stale: versions differ) — CH:529-531 | refused(duplicate) — CH:532-534 |
| running | -> running — (left alone: WHERE `applied >= version` is false, "a pass still running is left alone") SC:154 | -> running — (entries acknowledged only) CH:535-545 | -> idle — CH:546-549 | refused(stale, OutcomeStale: no acknowledgements) — CH:529-531 | refused(duplicate when applied>=version else processed) — CH:532-534 |
| failed | -> failed — (not changed; ensure only updates when applied >= version) SC:154 | -> failed — (acknowledges entries; `terminal_error` not touched until complete) CH:535-545 | -> idle — (clears terminal_error) CH:546-549 | refused(stale) — CH:529-531 | refused(duplicate when applied>=version) — CH:532-534 |

| State | E6 terminal_failure | E7 admin_retry | E8 restart | E9 index_rebuilt_at_startup |
| --- | --- | --- | --- | --- |
| (none) | -> (none) — resolved (undecided in the input): default: nothing to do. | -> (none) — resolved (undecided in the input): default: nothing to do. | -> (none) — resolved (undecided in the input): default: nothing to do. | -> (none) — resolved (undecided in the input): default: nothing to do. |
| idle | refused(UPDATE needs `applied_revision<projection_version`) — CH:420 | refused(no row has `terminal_error`: 0 rows accepted) — server/internal/work/processing/retry.go:210 | -> idle | -> idle |
| running | -> failed ; -> running — CH:420; running (nothing written, OutcomeDuplicate, CH:435-438) when the payload names an earlier pass: the row went idle and E1 opened the next one at a new version (SC:149-155; amendment 495) | refused(no row has `terminal_error`: 0 rows accepted) — server/internal/work/processing/retry.go:210 | -> running — SC:373-377 | -> running — (the next batch finds an empty outbox and completes) |
| failed | -> failed — CH:420 | -> running — (clears `terminal_error`; `projection_version>applied_revision` so the scheduler derives again) server/internal/work/processing/retry.go:210 | -> failed — (scheduler skips `terminal_error IS NOT NULL`) SC:373 | -> failed |

## Unreachable states

None.

## Resolved cells

| State | Event | Outcome | Decided by |
|---|---|---|---|
| (none) | E6 terminal_failure | `-> (none)` | default: nothing to do. [input Open; questions.md F] |
| (none) | E7 admin_retry | `-> (none)` | default: nothing to do. [input Open; questions.md F] |
| (none) | E8 restart | `-> (none)` | default: nothing to do. [input Open; questions.md F] |
| (none) | E9 index_rebuilt_at_startup | `-> (none)` | default: nothing to do. [input Open; questions.md F] |
