# cloud-import-run

| | |
|---|---|
| Behaviour source | `migration/inputs/machines/cloud-import-run.md` (old server at `44d47d07`): its Guards, Writers and Open sections stay the reference for what each transition checks and writes |
| Owner | `internal/cloud` (the table is declared there with `table.New("cloud-import-run", ...)`) |
| Kind | persisted |
| State lives in | cloud_import_runs |
| Only writer | `cloud/store.ImportRuns` |
| Serialized by | the catalog writer: every transition is one write transaction (DESIGN 6.1) |

## States

| State | Meaning | Initial? | Terminal? | Cite |
| --- | --- | --- | --- | --- |
| Absent | no row | yes | no | n/a |
| queued | row inserted, goroutine not yet marked started | yes | no | sync_service.go:595-604 |
| running | `started_at` set; goroutine downloading/materializing; counters incremented about every 2s | no | no | server/internal/catalog/repo/queries/cloud_credentials.sql:141-147; sync_service.go:872 |
| cancelling | cancel requested; waiting for goroutine to drain | no | no | cloud_credentials.sql:170-176 |
| cancelled | cancel finalized (by handler or at startup) | no | yes (resumable) | cloud_credentials.sql:178-185, 187-193 |
| completed | goroutine finished without error | no | yes | sync_service.go:940-941 |
| failed | goroutine error; `error` set | no | yes (resumable) | sync_service.go:937-939, 830-846, 900, 908 |
| interrupted | goroutine ctx cancelled (credential disconnect/remove) or startup found queued/running | no | yes (resumable) | sync_service.go:936-937; cloud_credentials.sql:195-200 |

Initial: `Absent`, `queued`.

## Events

| Event | Trigger | Cite |
| --- | --- | --- |
| start | POST .../cloud/import, bind or resume; `StartRepositoryImport` inserts a new row under a fresh id, stepped from Absent (amendment 526) | sync_service.go:524-625 |
| mark-started | goroutine begins | sync_service.go:804 |
| finish-ok | consumer returns without an error | sync_service.go:934-942 |
| finish-error | consumer returns an error | sync_service.go:934-942 |
| ctx-cancel | `cancelCredentialWork` on disconnect/remove/reconnect-auth failure cancels the active ctx | sync_service.go:470-479 |
| cancel | POST .../cancel | sync_service.go:695-750 |
| resume | POST .../resume | sync_service.go:752-782 |
| startup-recovery | app start calls `RecoverInterruptedRuns` | sync_service.go:199-211; server/app/app.go:866-868 |
| timeout | none; the cancel handler waits on `active.done` or the request ctx | sync_service.go:731-740 |
| repository-delete | the Repository row is deleted: the cascade of `cloud_import_runs.repository_id` removes the row whatever its status (the removal counts it first as impact, `storage/repo_manager.go:910-913`; followers.tsv; amendments 231, 332) | migration:398 |
| process-shutdown | goroutine ctx is `context.WithCancel(context.Background())`, not tied to app shutdown: UNKNOWN whether shutdown cancels it | sync_service.go:617 |

## Event aliases

A declared event, or an input column, that a column of the table decides under another name (DESIGN 5.1).

| Event | Decided by column |
| --- | --- |
| finish-ok / finish-error | finish-ok, finish-error |

## Table

Cell grammar: DESIGN.md section 5. Every cell is one or more outcomes (`-> state`, `refused(...)`) and a note after ` — `.

| State | start | mark-started | finish-ok | finish-error | ctx-cancel |
| --- | --- | --- | --- | --- | --- |
| Absent | -> queued ; refused(single-flight: a run of the Repository is queued, running or cancelling, "an import is already running for this repository") — the insert under a fresh id (sync_service.go:595-607); the single-flight is the insert's fence, decided for the Repository before the activity (sync_service.go:565-571; questions.md E80's "active"); the binding, credential, provider and admission refusals before it are other rows' (sync_service.go:525-562), no outcome (amendments 509, 526) | refused(no row: `WHERE run_id=? AND status='queued'` matches none, cloud_credentials.sql:146; error logged, goroutine returns, sync_service.go:805-808) | refused(no row) | refused(no row) | -> Absent — resolved (undecided in the input): default: ignore. |
| queued | -> queued — start inserts a new row, Absent x start; an existing run is not changed (amendment 526) | -> running — (cloud_credentials.sql:141-147) | refused(not-applicable) — resolved (undecided in the input): default: refuse | refused(not-applicable) — resolved (undecided in the input): default: refuse | -> queued — the cancellation writes no run row (sync_service.go:470-479); the goroutine still marks the run started under its bookkeeping context (mark-started, sync_service.go:803-808) and finishes it interrupted from running (running x ctx-cancel, sync_service.go:935-937); a failed mark-started leaves the row queued for startup-recovery (sync_service.go:806-808; amendment 494) |
| running | -> running — start inserts a new row, Absent x start; an existing run is not changed (amendment 526) | refused(`status='queued'` false -> sql.ErrNoRows -> goroutine logs and returns; run left `running`, sync_service.go:804-808) | -> completed — (cloud_credentials.sql:161-167) [G2] | -> failed — (same SQL) [G2] | -> interrupted — (sync_service.go:936-937) [G2] |
| cancelling | -> cancelling — start inserts a new row, Absent x start; an existing run is not changed (amendment 526) | refused(`status='queued'` false; goroutine returns without finishing; handler finalizes) | refused(`status NOT IN ('cancelling','cancelled')` matches none, cloud_credentials.sql:167) | refused(same) | refused(same; finish no-op) |
| cancelled | -> cancelled — resolved (undecided in the input): default: ignore. | refused | refused | refused | refused |
| completed | -> completed — resolved (undecided in the input): default: ignore. | refused | refused(none: `NOT IN` passes, so UNKNOWN whether a second finish could overwrite; only one finish per goroutine) | refused(not-applicable) — resolved (undecided in the input): default: refuse | -> completed — resolved (undecided in the input): default: ignore. |
| failed | -> failed — resolved (undecided in the input): default: ignore. | refused | refused(not-applicable) — resolved (undecided in the input): default: refuse | refused(not-applicable) — resolved (undecided in the input): default: refuse | -> failed — resolved (undecided in the input): default: ignore. |
| interrupted | -> interrupted — resolved (undecided in the input): default: ignore. | refused | refused(not-applicable) — resolved (undecided in the input): default: refuse | refused(not-applicable) — resolved (undecided in the input): default: refuse | -> interrupted — resolved (undecided in the input): default: ignore. |

| State | cancel | resume | startup-recovery |
| --- | --- | --- | --- |
| Absent | refused(`sql.ErrNoRows` returned unwrapped by `getImportRun`, sync_service.go:685-688; no mapper for it in api/cloud/cloud.go:531-557 or httpx/problem.go, so HTTP 500) | refused(`sql.ErrNoRows` -> HTTP 500, sync_service.go:753-755) | -> Absent |
| queued | refused(ErrCredentialAccessDenied -> 403: the caller is not an administrator and the run belongs to another user) ; -> cancelling ; -> cancelled — -> cancelling (cloud_credentials.sql:170-176; then cancel ctx, wait, -> cancelled via :178-185, sync_service.go:712,742); the owner refusal first, after the read (sync_service.go:684-693; api/cloud/cloud.go:531-535; amendment 526) | refused(ErrCredentialAccessDenied -> 403: the caller is not an administrator and the run belongs to another user) ; refused(ErrNotResumable -> 409) — the old plain error answered 500 (sync_service.go:757-761); questions.md E77 (amendment 526); the owner refusal first, after the read (sync_service.go:684-693; api/cloud/cloud.go:531-535; amendment 526) | -> interrupted — (cloud_credentials.sql:195-200) |
| running | refused(ErrCredentialAccessDenied -> 403: the caller is not an administrator and the run belongs to another user) ; -> cancelling ; -> cancelled — -> cancelling -> cancelled (same); the owner refusal first, after the read (sync_service.go:684-693; api/cloud/cloud.go:531-535; amendment 526) | refused(ErrCredentialAccessDenied -> 403: the caller is not an administrator and the run belongs to another user) ; refused(ErrNotResumable -> 409) — the old plain error answered 500 (sync_service.go:757-761); questions.md E77 (amendment 526); the owner refusal first, after the read (sync_service.go:684-693; api/cloud/cloud.go:531-535; amendment 526) | -> interrupted — (cloud_credentials.sql:195-200) |
| cancelling | refused(ErrCredentialAccessDenied -> 403: the caller is not an administrator and the run belongs to another user) ; -> cancelled ; -> cancelling — (skips Begin, waits `active.done`, finalizes, sync_service.go:708-742); if request ctx expires: returns error, row stays cancelling (sync_service.go:735-738); amendment 156; the owner refusal first, after the read (sync_service.go:684-693; api/cloud/cloud.go:531-535; amendment 526) | refused(ErrCredentialAccessDenied -> 403: the caller is not an administrator and the run belongs to another user) ; refused(ErrNotResumable -> 409) — the old plain error answered 500 (sync_service.go:757-761); questions.md E77 (amendment 526); the owner refusal first, after the read (sync_service.go:684-693; api/cloud/cloud.go:531-535; amendment 526) | -> cancelled — (cloud_credentials.sql:187-193) |
| cancelled | refused(ErrCredentialAccessDenied -> 403: the caller is not an administrator and the run belongs to another user) ; -> cancelled — (idempotent return, sync_service.go:704-706); the owner refusal first, after the read (sync_service.go:684-693; api/cloud/cloud.go:531-535; amendment 526) | refused(ErrCredentialAccessDenied -> 403: the caller is not an administrator and the run belongs to another user) ; -> cancelled — -> new run `queued` (old row unchanged, sync_service.go:766-782); the resume first waits, at most `ImportDrain` (DESIGN 6.5), for the run's goroutine to return; at that bound it answers "previous cloud import is still draining" and queues no new run, this row unchanged (sync_service.go:762-774; amendment 526); the owner refusal first, after the read (sync_service.go:684-693; api/cloud/cloud.go:531-535; amendment 526) | -> cancelled |
| completed | refused(ErrCredentialAccessDenied -> 403: the caller is not an administrator and the run belongs to another user) ; refused(ErrNotCancellable -> 409) — the old plain error answered 500 (sync_service.go:708-710, 757-761); questions.md E77 (amendment 526); the owner refusal first, after the read (sync_service.go:684-693; api/cloud/cloud.go:531-535; amendment 526) | refused(ErrCredentialAccessDenied -> 403: the caller is not an administrator and the run belongs to another user) ; refused(ErrNotResumable -> 409) — the old plain error answered 500 (sync_service.go:757-761); questions.md E77 (amendment 526); the owner refusal first, after the read (sync_service.go:684-693; api/cloud/cloud.go:531-535; amendment 526) | -> completed |
| failed | refused(ErrCredentialAccessDenied -> 403: the caller is not an administrator and the run belongs to another user) ; refused(ErrNotCancellable -> 409) — the old plain error answered 500 (sync_service.go:708-710, 757-761); questions.md E77 (amendment 526); the owner refusal first, after the read (sync_service.go:684-693; api/cloud/cloud.go:531-535; amendment 526) | refused(ErrCredentialAccessDenied -> 403: the caller is not an administrator and the run belongs to another user) ; -> failed — -> new run `queued` (old row unchanged); the resume first waits, at most `ImportDrain` (DESIGN 6.5), for the run's goroutine to return; at that bound it answers "previous cloud import is still draining" and queues no new run, this row unchanged (sync_service.go:762-774; amendment 526); the owner refusal first, after the read (sync_service.go:684-693; api/cloud/cloud.go:531-535; amendment 526) | -> failed |
| interrupted | refused(ErrCredentialAccessDenied -> 403: the caller is not an administrator and the run belongs to another user) ; refused(ErrNotCancellable -> 409) — the old plain error answered 500 (sync_service.go:708-710, 757-761); questions.md E77 (amendment 526); the owner refusal first, after the read (sync_service.go:684-693; api/cloud/cloud.go:531-535; amendment 526) | refused(ErrCredentialAccessDenied -> 403: the caller is not an administrator and the run belongs to another user) ; -> interrupted — -> new run `queued` (old row unchanged); the resume first waits, at most `ImportDrain` (DESIGN 6.5), for the run's goroutine to return; at that bound it answers "previous cloud import is still draining" and queues no new run, this row unchanged (sync_service.go:762-774; amendment 526); the owner refusal first, after the read (sync_service.go:684-693; api/cloud/cloud.go:531-535; amendment 526) | -> interrupted |

Added columns: events the input declares without a matrix column.

| State | timeout | process-shutdown |
| --- | --- | --- |
| Absent | -> Absent — added column: no timeout exists; none is added (questions.md A8) | -> Absent — added column: an orderly stop cancels the run's context (event ctx-cancel decides the row); a run still active when the process ends is settled by startup-recovery |
| queued | -> queued — added column: no timeout exists; none is added (questions.md A8) | -> queued — added column: an orderly stop cancels the run's context (event ctx-cancel decides the row); a run still active when the process ends is settled by startup-recovery |
| running | -> running — added column: no timeout exists; none is added (questions.md A8) | -> running — added column: an orderly stop cancels the run's context (event ctx-cancel decides the row); a run still active when the process ends is settled by startup-recovery |
| cancelling | -> cancelling — added column: no timeout exists; none is added (questions.md A8) | -> cancelling — added column: an orderly stop cancels the run's context (event ctx-cancel decides the row); a run still active when the process ends is settled by startup-recovery |
| cancelled | -> cancelled — added column: no timeout exists; none is added (questions.md A8) | -> cancelled — added column: an orderly stop cancels the run's context (event ctx-cancel decides the row); a run still active when the process ends is settled by startup-recovery |
| completed | -> completed — added column: no timeout exists; none is added (questions.md A8) | -> completed — added column: an orderly stop cancels the run's context (event ctx-cancel decides the row); a run still active when the process ends is settled by startup-recovery |
| failed | -> failed — added column: no timeout exists; none is added (questions.md A8) | -> failed — added column: an orderly stop cancels the run's context (event ctx-cancel decides the row); a run still active when the process ends is settled by startup-recovery |
| interrupted | -> interrupted — added column: no timeout exists; none is added (questions.md A8) | -> interrupted — added column: an orderly stop cancels the run's context (event ctx-cancel decides the row); a run still active when the process ends is settled by startup-recovery |

| State | repository-delete |
| --- | --- |
| Absent | -> Absent — (no row) |
| queued | -> Absent — (cascade, migration:398; amendment 332) |
| running | -> Absent — (cascade, migration:398; amendment 332) |
| cancelling | -> Absent — (cascade, migration:398; amendment 332) |
| cancelled | -> Absent — (cascade, migration:398; amendment 332) |
| completed | -> Absent — (cascade, migration:398; amendment 332) |
| failed | -> Absent — (cascade, migration:398; amendment 332) |
| interrupted | -> Absent — (cascade, migration:398; amendment 332) |

## Unreachable states

None.

## Resolved cells

| State | Event | Outcome | Decided by |
|---|---|---|---|
| Absent | ctx-cancel | `-> Absent` | default: ignore. [input Open; questions.md F] |
| queued | finish-ok | `refused(not-applicable)` | default: refuse [questions.md F: no line of the input decides the pair, so refuse] |
| queued | finish-error | `refused(not-applicable)` | default: refuse [questions.md F: no line of the input decides the pair, so refuse] |
| cancelled | start | `-> cancelled` | default: ignore. [input Open; questions.md F] |
| completed | start | `-> completed` | default: ignore. [input Open; questions.md F] |
| completed | finish-error | `refused(not-applicable)` | default: refuse [questions.md F: no line of the input decides the pair, so refuse] |
| completed | ctx-cancel | `-> completed` | default: ignore. [input Open; questions.md F] |
| failed | start | `-> failed` | default: ignore. [input Open; questions.md F] |
| failed | finish-ok | `refused(not-applicable)` | default: refuse [questions.md F: no line of the input decides the pair, so refuse] |
| failed | finish-error | `refused(not-applicable)` | default: refuse [questions.md F: no line of the input decides the pair, so refuse] |
| failed | ctx-cancel | `-> failed` | default: ignore. [input Open; questions.md F] |
| interrupted | start | `-> interrupted` | default: ignore. [input Open; questions.md F] |
| interrupted | finish-ok | `refused(not-applicable)` | default: refuse [questions.md F: no line of the input decides the pair, so refuse] |
| interrupted | finish-error | `refused(not-applicable)` | default: refuse [questions.md F: no line of the input decides the pair, so refuse] |
| interrupted | ctx-cancel | `-> interrupted` | default: ignore. [input Open; questions.md F] |
| Absent | timeout | `-> Absent` | column added (the input declares the event and has no column for it): no timeout exists; none is added (questions.md A8) |
| Absent | process-shutdown | `-> Absent` | column added (the input declares the event and has no column for it): an orderly stop cancels the run's context (event ctx-cancel decides the row); a run still active when the process ends is settled by startup-recovery |
| queued | timeout | `-> queued` | column added (the input declares the event and has no column for it): no timeout exists; none is added (questions.md A8) |
| queued | process-shutdown | `-> queued` | column added (the input declares the event and has no column for it): an orderly stop cancels the run's context (event ctx-cancel decides the row); a run still active when the process ends is settled by startup-recovery |
| running | timeout | `-> running` | column added (the input declares the event and has no column for it): no timeout exists; none is added (questions.md A8) |
| running | process-shutdown | `-> running` | column added (the input declares the event and has no column for it): an orderly stop cancels the run's context (event ctx-cancel decides the row); a run still active when the process ends is settled by startup-recovery |
| cancelling | timeout | `-> cancelling` | column added (the input declares the event and has no column for it): no timeout exists; none is added (questions.md A8) |
| cancelling | process-shutdown | `-> cancelling` | column added (the input declares the event and has no column for it): an orderly stop cancels the run's context (event ctx-cancel decides the row); a run still active when the process ends is settled by startup-recovery |
| cancelled | timeout | `-> cancelled` | column added (the input declares the event and has no column for it): no timeout exists; none is added (questions.md A8) |
| cancelled | process-shutdown | `-> cancelled` | column added (the input declares the event and has no column for it): an orderly stop cancels the run's context (event ctx-cancel decides the row); a run still active when the process ends is settled by startup-recovery |
| completed | timeout | `-> completed` | column added (the input declares the event and has no column for it): no timeout exists; none is added (questions.md A8) |
| completed | process-shutdown | `-> completed` | column added (the input declares the event and has no column for it): an orderly stop cancels the run's context (event ctx-cancel decides the row); a run still active when the process ends is settled by startup-recovery |
| failed | timeout | `-> failed` | column added (the input declares the event and has no column for it): no timeout exists; none is added (questions.md A8) |
| failed | process-shutdown | `-> failed` | column added (the input declares the event and has no column for it): an orderly stop cancels the run's context (event ctx-cancel decides the row); a run still active when the process ends is settled by startup-recovery |
| interrupted | timeout | `-> interrupted` | column added (the input declares the event and has no column for it): no timeout exists; none is added (questions.md A8) |
| interrupted | process-shutdown | `-> interrupted` | column added (the input declares the event and has no column for it): an orderly stop cancels the run's context (event ctx-cancel decides the row); a run still active when the process ends is settled by startup-recovery |
