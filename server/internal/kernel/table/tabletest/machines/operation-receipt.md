# operation-receipt

| | |
|---|---|
| Behaviour source | `migration/inputs/machines/operation-receipt.md` (old server at `44d47d07`): its Guards, Writers and Open sections stay the reference for what each transition checks and writes |
| Owner | `internal/receipt` (the table is declared there with `table.New("operation-receipt", ...)`) |
| Kind | persisted |
| State lives in | catalog_operation_receipts |
| Only writer | `receipt/store.Receipts` |
| Serialized by | the catalog writer: every transition is one write transaction (DESIGN 6.1) |

## States

| State | Meaning | Initial? | Terminal? | Cite |
| --- | --- | --- | --- | --- |
| (none) | no instance exists (pseudo-state: the row or key is absent) | yes |  |  |
| pending | Created, not settled. `applied_version`=0. | yes (every INSERT writes it) | no | server/migrations/000001_storage_baseline.up.sql:354-355 |
| completed | Settled OK. `applied_version`=`desired_version` (or 1 for ingest/backup), `terminal_error` NULL. | no | yes | server/internal/ingest/commit/catalog_handlers.go:645,802 |
| failed | Settled with `terminal_error` (a stable code). | no | yes | server/internal/ingest/commit/catalog_handlers.go:723-738,802 |

Initial: `(none)`, `pending`.

## Events

| Event | Trigger (who/what raises it) | Cite |
| --- | --- | --- |
| E1 create_ingest | Upload commit transaction, same tx as the staging commit row. | server/internal/ingest/upload/service.go:254; server/internal/work/pipeline/catalog.go:53 |
| E2 create_reprocess | `POST /api/v1/assets/{id}/reprocess`; receipt id is also passed as the correlation id so each requested stage links to it. | server/internal/assets/reprocess.go:99-106; server/internal/catalog/repo/queries/operation_receipts.sql:4-5 |
| E3 create_retry | `POST /api/v1/admin/processing/stages/{stage}/retry` for a per-file stage with at least one terminal row; one receipt per call. | server/internal/work/processing/retry.go:111-121 |
| E4 create_reindex | `POST /api/v1/assets/indexing/rebuild` when at least one requested task is enabled. | server/internal/search/indexing/service.go:366-370; server/internal/work/pipeline/catalog.go:212 |
| E5 create_rebuild | Location rebuild request (owned by the places/location area). | server/internal/places/service.go:78 |
| E6 create_backup | `POST /api/v1/settings/backups` (force=true, interactive) or the hourly backup scheduler (force=false, maintenance). | server/internal/system/backup.go:122-123; server/internal/ingest/queue/scheduler.go:501-503,515-519; server/internal/work/pipeline/catalog.go:266 |
| E7 ingest_done_ok | Ingest macro job succeeded and the coordinator applied the ingest receipt. | server/app/pipeline_runtime.go:257; server/internal/ingest/commit/catalog_handlers.go:780-808 |
| E8 ingest_done_terminal | Ingest macro job hit a quarantined staging commit; receipt gets the quarantine code (default `staging_quarantined`). Also an ingest attempt that finds no staging commit row (removed with its Repository, `repository-staging-commit` `(no row) x claim`): receipt `failed` with code `commit_missing`, in one transaction (amendment 103) | server/app/pipeline_runtime.go:247-252; server/internal/ingest/sourcing/source.go:53-58 |
| E9 backup_done | Backup macro job finished (snapshot written or run skipped); coordinator applies kind `backup` with no terminal error. | server/app/pipeline_runtime.go:229-234; server/internal/ingest/commit/catalog_handlers.go:625-653 |
| E10 linked_stage_terminal | An asset stage linked to a reprocess/retry/reindex receipt reached `terminal_error`. | server/internal/ingest/commit/catalog_handlers.go:696-701,721-738 |
| E11 linked_stages_applied | The last linked stage applied (every link has `applied_version >= desired_version`) and the reindex request, if any, has `requested_revision <= applied_revision`. | server/internal/ingest/commit/catalog_handlers.go:705-718,740-762 |
| E12 reindex_last_page | Last reindex page committed; completes if no linked stage is outstanding. | server/internal/work/pipeline/catalog.go:239-253 |
| E13 reindex_terminal_failure | `ApplyProjectionTerminalFailure` kind `asset_reindex`. UNKNOWN: no production caller (only the definition at server/internal/ingest/commit/typed_catalog.go:122; callers are tests). | server/internal/ingest/commit/catalog_handlers.go:421-422 |
| E14 rebuild_scopes_published | Last location scope of a rebuild receipt published; or the rebuild matched zero scopes (completed in the request tx). | server/internal/ingest/commit/catalog_handlers.go:481-484; server/internal/places/service.go:113-115 |
| E15 duplicate_or_late_settle | A redelivered job acknowledges an already settled receipt. | server/internal/ingest/commit/catalog_handlers.go:802-808,645-651 |
| E16 restart_or_crash | Process stops with receipt pending; startup runs a scheduler pass. No code touches receipts at startup. | server/app/app.go:826-829; server/internal/ingest/queue/scheduler.go:163-183,395-418,431-454 |
| E17 queue_db_replaced | QueueDB lost or rebuilt; receipt rows are in the catalog and untouched. | server/app/queuedb_recovery_test.go:25-103 (evidence); server/internal/ingest/queue/scheduler.go:28-31 |
| E18 linked_asset_purged | Asset row deleted; `asset_pipeline_state` cascades, then the link rows cascade (`ON DELETE CASCADE`); receipt row untouched. | server/migrations/000001_storage_baseline.up.sql:202,207,211 |
| E19 linked_asset_inactive | Asset leaves `lifecycle_state='active'` (trash/missing); its stages are not derived into jobs. | server/internal/ingest/queue/scheduler.go:200-201 |

## Event aliases

A declared event, or an input column, that a column of the table decides under another name (DESIGN 5.1).

| Event | Decided by column |
| --- | --- |
| E1 | E1 create_ingest |
| E2 | E2 create_reprocess |
| E3 | E3 create_retry |
| E4 | E4 create_reindex |
| E5 | E5 create_rebuild |
| E6 | E6 create_backup |

## Table

Cell grammar: DESIGN.md section 5. Every cell is one or more outcomes (`-> state`, `refused(...)`) and a note after ` — `.

Cite key: CH = server/internal/ingest/commit/catalog_handlers.go; PC = server/internal/work/pipeline/catalog.go; SC = server/internal/ingest/queue/scheduler.go; MIG = server/migrations/000001_storage_baseline.up.sql; RT = server/internal/work/processing/retry.go. Row `(none)` is "no row exists" and is not a state.
Table A: creation events (E1-E6)

| State | E1 create_ingest | E2 create_reprocess | E3 create_retry | E4 create_reindex | E5 create_rebuild | E6 create_backup |
| --- | --- | --- | --- | --- | --- | --- |
| (none) | -> pending — (PC:53) | -> pending — (server/internal/catalog/repo/queries/operation_receipts.sql:4-5) | -> pending — (RT:113) | -> pending — (PC:212) | -> pending — (server/internal/places/service.go:78) | -> pending — (PC:266) |
| pending | refused(receipt_id is a fresh uuid per request; PRIMARY KEY, MIG:346-347) | refused(receipt_id is a fresh uuid per request, PRIMARY KEY: as E1) — same as E1 | refused(receipt_id is a fresh uuid per request, PRIMARY KEY: as E1) — same as E1 | refused(receipt_id is a fresh uuid per request, PRIMARY KEY: as E1) — same as E1 | refused(receipt_id is a fresh uuid per request, PRIMARY KEY: as E1) — same as E1 | refused(receipt_id is a fresh uuid per request, PRIMARY KEY: as E1) — same as E1 |
| completed | refused(PRIMARY KEY, MIG:346-347) | refused(PRIMARY KEY) | refused(PRIMARY KEY) | refused(PRIMARY KEY) | refused(PRIMARY KEY) | refused(PRIMARY KEY) |
| failed | refused(PRIMARY KEY) | refused(PRIMARY KEY) | refused(PRIMARY KEY) | refused(PRIMARY KEY) | refused(PRIMARY KEY) | refused(PRIMARY KEY) |

Table B: settle events (E7-E13)

| State | E7 ingest_done_ok | E8 ingest_done_terminal | E9 backup_done | E10 linked_stage_terminal | E11 linked_stages_applied | E12 reindex_last_page | E13 reindex_terminal_failure |
| --- | --- | --- | --- | --- | --- | --- | --- |
| (none) | refused(OutcomeStale, no row: CH:786-789) | refused(OutcomeStale: CH:786-789) | refused(OutcomeStale: CH:631-634) | refused(settle UPDATE matches no row: CH:723-738) | refused(CH:740-762 matches no row) | refused(PC:252 matches no row) | refused(CH:422 matches no row) |
| pending | -> completed — (CH:802; only if kind='ingest' and subject = commit id, else error CH:793-795) | -> failed — (CH:802) | -> completed — (CH:645; kind must equal payload kind else error CH:636-638) | -> failed — (CH:723-738; kinds reprocess/retry/reindex only) | -> completed — (CH:740-762; kinds reprocess/retry/reindex only) | -> completed ; -> pending — (PC:252) completed when no linked stage is outstanding after the page's own stage requests; else stays pending, to be completed by E11 when the last linked stage applies (CH:755-761; amendment 491) | -> failed — (CH:422; no production caller) |
| completed | refused(UPDATE ... state='pending' matches 0 rows -> OutcomeDuplicate: CH:802,806-808) | refused(same: CH:802,806-808) | refused(CH:645,649-651 OutcomeDuplicate) | refused(CH:727 `receipt.state='pending'`) | refused(CH:741 `receipt.state='pending'`) | refused(PC:252 `state='pending'`) | refused(CH:422 `state='pending'`) |
| failed | refused(CH:802,806-808) | refused(CH:802,806-808) | refused(CH:645,649-651) | refused(CH:727) | refused(CH:741; a failed receipt is never completed even if all stages later apply) | refused(PC:252) | refused(CH:422) |

Table C: rebuild, redelivery, crash, queue, asset events (E14-E19)

| State | E14 rebuild_scopes_published | E15 duplicate_or_late_settle | E16 restart_or_crash | E17 queue_db_replaced | E18 linked_asset_purged | E19 linked_asset_inactive |
| --- | --- | --- | --- | --- | --- | --- |
| (none) | refused(CH:483 matches no row) | refused(OutcomeStale: CH:633,788) | -> (none) — resolved (undecided in the input): default: nothing to do. | -> (none) — resolved (undecided in the input): default: nothing to do. | -> (none) — resolved (undecided in the input): default: nothing to do. | -> (none) — resolved (undecided in the input): default: nothing to do. |
| pending | -> completed — (CH:483; places/service.go:114 for zero scopes; only kind='rebuild') | -> pending — (state unchanged; settle statements guard on `state='pending'` and the job is not re-derived once settled) | -> pending — (no startup code writes receipts; SC:163,395,431 re-derive jobs) | -> pending — (receipt in catalog, SC:28-31) | -> pending — (receipt not touched; if it was linked only to this asset it can never reach E11: UNKNOWN, see Open) | -> pending — (stages wait; SC:201) |
| completed | refused(CH:483 `receipt.state='pending'`) | refused(OutcomeDuplicate CH:806-808) | -> completed — (no code touches it) | -> completed | -> completed | -> completed |
| failed | refused(CH:483) | refused(CH:806-808) | -> failed | -> failed | -> failed | -> failed |

## Unreachable states

None.

## Resolved cells

| State | Event | Outcome | Decided by |
|---|---|---|---|
| (none) | E16 restart_or_crash | `-> (none)` | default: nothing to do. [input Open; questions.md F] |
| (none) | E17 queue_db_replaced | `-> (none)` | default: nothing to do. [input Open; questions.md F] |
| (none) | E18 linked_asset_purged | `-> (none)` | default: nothing to do. [input Open; questions.md F] |
| (none) | E19 linked_asset_inactive | `-> (none)` | default: nothing to do. [input Open; questions.md F] |
