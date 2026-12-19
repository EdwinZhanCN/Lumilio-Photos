# asset-pipeline-stage

| | |
|---|---|
| Behaviour source | `migration/inputs/machines/asset-pipeline-stage.md` (old server at `44d47d07`): its Guards, Writers and Open sections stay the reference for what each transition checks and writes |
| Owner | `internal/pipeline` (the table is declared there with `table.New("asset-pipeline-stage", ...)`) |
| Kind | persisted |
| State lives in | asset_pipeline_stages (asset_id, stage) |
| Only writer | `pipeline/store.Stages` |
| Serialized by | the catalog writer: every transition is one write transaction (DESIGN 6.1) |

## States

| State | Derivation | Initial? | Terminal? | Cite |
| --- | --- | --- | --- | --- |
| (none) | no instance exists (pseudo-state: the row or key is absent) | yes |  |  |
| pending | `desired_version > applied_version`, `terminal_error IS NULL`, and no current failure row with `retry_after` in the future. Includes a retried generation with 1..4 earlier failures. | yes (INSERT writes desired=1, applied=0) | no | PC:81; SC:199-202 |
| backing_off | Like pending but a current failure row has `retry_after > now`; the scheduler does not derive the job and an existing job snoozes. Cooldown `15s * 2^(n-1)`, n capped at 5. | no | no | SC:202; PF:58-65; PFA:33-35 |
| applied | `applied_version >= desired_version` (equal by CHECK, MIG:216-217). | no | no, a new request reopens it | CH:703 |
| terminal | `terminal_error` set (`unsupported_media` or `processing_retry_exhausted`) with `applied_version < desired_version`. | no | no, only a new request (retry/reprocess/other request) reopens it | AF:49-55; CH:682 |

Initial: `(none)`, `pending`.

## Events

| Event | Trigger | Cite |
| --- | --- | --- |
| E1 request_stage | `RequestAssetStagesTx`: activation (ingest and missing-stage backfill), reprocess, admin stage retry, reindex enrich, album enrich. Always bumps `desired_version` by 1 and clears `terminal_error`. | PC:59-97; server/internal/assets/activation.go:88,94; server/internal/assets/reprocess.go:106; server/internal/work/processing/retry.go:118; server/internal/search/indexing/service.go:524; server/internal/assets/albums/albums.go:327,384,405 |
| E2 stage_success | Worker finished; coordinator `applyAssetStages` with no terminal error. | CH:656-721 |
| E3 failure_retriable | Worker error that is not unsupported media and is not the 5th failure. | AF:34-68; PFA:48 |
| E4 failure_unsupported | Worker error wraps `pipeline.ErrUnsupportedMedia`. | AF:49-51; PFA:48; PF:16 |
| E5 failure_exhausted | The failure being recorded is the 5th (`failures >= 5`). | AF:52-55; PF:14 |
| E6 cooldown_elapsed | Wall clock passes `retry_after`; no write. | SC:202 |
| E7 asset_purged | `assets` row deleted (FK cascade). | MIG:190,211 |
| E8 asset_inactive_or_content_changed | `assets.lifecycle_state != 'active'` or `assets.content_id != source_content_id`; no write to the row. | PF:36-43; SC:200-201 |
| E9 restart | Process restart; no startup code touches these rows; the scheduler re-derives. | SC:195-202; server/app/app.go:826-829 |
| E10 enrich_prerequisite_unready | Enrich job runs while a prerequisite stage (photo: derivatives; video: derivatives, transcode; audio: transcode) of the same fence/version is unapplied or terminal; the job returns without work. | PC:110-148; PFA:29-32 |

## Table

Cell grammar: DESIGN.md section 5. Every cell is one or more outcomes (`-> state`, `refused(...)`) and a note after ` — `.

| State | E1 request_stage | E2 stage_success | E3 failure_retriable | E4 failure_unsupported | E5 failure_exhausted |
| --- | --- | --- | --- | --- | --- |
| (none) | -> pending — PC:81 | refused(stale: no row, OutcomeStale) — CH:669-671 | refused(stale: not current, OutcomeStale) — AF:40-42 | refused(stale: not current) — AF:40-42 | refused(stale: not current) — AF:40-42 |
| pending | -> pending — (desired+1; priority = MIN of old and new while unfinished; any failure row stops matching) PC:81 | -> applied ; refused(stale: the outcome's source fence, pipeline version or desired version is not the row's, OutcomeStale) — `applied` for the current outcome, CH:703; CH:669-677 (a job derived before a reprocess or a content change; amendment 253) | -> backing_off ; refused(duplicate) ; refused(stale) — `backing_off` for the current outcome, AF:56-61; refused(duplicate) when `PreviousFailures` is not the stored count (AF:43-45, OutcomeDuplicate); refused(stale) when the outcome is not current (AF:40-42, OutcomeStale) (amendment 253) | -> terminal ; refused(duplicate) ; refused(stale) — `terminal` for the current outcome, AF:49-51,65-66; refused(duplicate) and refused(stale) as E3 (AF:40-45; CH:687-688, :709-710) (amendment 253) | -> terminal ; refused(duplicate) ; refused(stale) — `terminal` for the current outcome, AF:52-55,65-66; refused(duplicate) and refused(stale) as E3 (AF:40-45; CH:687-688, :709-710) (amendment 253) |
| backing_off | -> pending — (desired+1; failure row no longer current so count resets to 0) PC:81; PF:37-43 | -> applied ; refused(stale: the outcome's source fence, pipeline version or desired version is not the row's, OutcomeStale) — `applied` for the current outcome, CH:703; CH:669-677 (a job derived before a reprocess or a content change; amendment 253) | -> backing_off ; refused(duplicate) ; refused(stale) — `backing_off` for the current outcome, AF:56-61; refused(duplicate) when `PreviousFailures` is not the stored count (AF:43-45, OutcomeDuplicate); refused(stale) when the outcome is not current (AF:40-42, OutcomeStale) (amendment 253) | -> terminal ; refused(duplicate) ; refused(stale) — `terminal` for the current outcome, AF:49-51,65-66; refused(duplicate) and refused(stale) as E3 (AF:40-45; CH:687-688, :709-710) (amendment 253) | -> terminal ; refused(duplicate) ; refused(stale) — `terminal` for the current outcome, AF:52-55,65-66; refused(duplicate) and refused(stale) as E3 (AF:40-45; CH:687-688, :709-710) (amendment 253) |
| applied | -> pending — (desired+1; priority = new priority) PC:81 | refused(duplicate, OutcomeDuplicate, receipts re-settled) ; refused(stale: the outcome's source fence, pipeline version or desired version is not the row's, OutcomeStale) — duplicate for an outcome of the row's generation, CH:698-704; stale, tested first, when the generation is not the row's, CH:669-677 (a job derived before a reprocess whose newer generation applied; amendments 253, 499) | refused(stale: `applied<desired` false) — PF:43; AF:40-42 | refused(stale) — PF:43; AF:40-42 | refused(stale) — PF:43; AF:40-42 |
| terminal | -> pending — (`terminal_error=NULL`, desired+1) PC:81 | -> applied ; refused(stale: the outcome's source fence, pipeline version or desired version is not the row's, OutcomeStale) — `applied` for the current outcome, CH:703-706 (the success path does not test `terminal_error`; only an in-flight job can reach this); CH:669-677 (a job derived before a reprocess or a content change; amendment 253) | refused(stale: `terminal_error IS NULL` required) — PF:43 | refused(stale) — PF:43 | refused(stale) — PF:43 |

| State | E6 cooldown_elapsed | E7 asset_purged | E8 asset_inactive_or_content_changed | E9 restart | E10 enrich_prerequisite_unready |
| --- | --- | --- | --- | --- | --- |
| (none) | -> (none) — resolved (undecided in the input): default: nothing to do. | -> (none) — resolved (undecided in the input): default: nothing to do. | -> (none) — resolved (undecided in the input): default: nothing to do. | -> (none) — resolved (undecided in the input): default: nothing to do. | -> (none) — resolved (undecided in the input): default: nothing to do. |
| pending | refused(no cooldown pending) — SC:202 | -> (none) — MIG:211 | -> pending — (row unchanged; not executable while inactive or fence differs) PF:36-43; SC:200-201 | -> pending — SC:195-202 | -> pending — (job returns nil; row unchanged) PFA:29-32 |
| backing_off | -> pending — SC:202 | -> (none) — MIG:190,211 | -> backing_off — PF:36-43 | -> backing_off — (`retry_after` persisted) SC:202 | -> backing_off — PFA:29-32 |
| applied | -> applied — resolved (undecided in the input): default: nothing to do. | -> (none) — MIG:211 | -> applied | -> applied | -> applied — resolved (undecided in the input): default: nothing to do. |
| terminal | -> terminal — resolved (undecided in the input): default: nothing to do. | -> (none) — MIG:211 | -> terminal | -> terminal | -> terminal — resolved (undecided in the input): default: nothing to do. |

## Unreachable states

None.

## Resolved cells

| State | Event | Outcome | Decided by |
|---|---|---|---|
| (none) | E6 cooldown_elapsed | `-> (none)` | default: nothing to do. [input Open; questions.md F] |
| (none) | E7 asset_purged | `-> (none)` | default: nothing to do. [input Open; questions.md F] |
| (none) | E8 asset_inactive_or_content_changed | `-> (none)` | default: nothing to do. [input Open; questions.md F] |
| (none) | E9 restart | `-> (none)` | default: nothing to do. [input Open; questions.md F] |
| (none) | E10 enrich_prerequisite_unready | `-> (none)` | default: nothing to do. [input Open; questions.md F] |
| applied | E6 cooldown_elapsed | `-> applied` | default: nothing to do. [input Open; questions.md F] |
| applied | E10 enrich_prerequisite_unready | `-> applied` | default: nothing to do. [input Open; questions.md F] |
| terminal | E6 cooldown_elapsed | `-> terminal` | default: nothing to do. [input Open; questions.md F] |
| terminal | E10 enrich_prerequisite_unready | `-> terminal` | default: nothing to do. [input Open; questions.md F] |
