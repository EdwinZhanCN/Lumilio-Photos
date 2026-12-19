# asset-reindex-request

| | |
|---|---|
| Behaviour source | `migration/inputs/machines/asset-reindex-request.md` (old server at `44d47d07`): its Guards, Writers and Open sections stay the reference for what each transition checks and writes |
| Owner | `internal/search` (the table is declared there with `table.New("asset-reindex-request", ...)`) |
| Kind | persisted |
| State lives in | asset_reindex_requests |
| Only writer | `search/store.Reindex` |
| Serialized by | the catalog writer: every transition is one write transaction (DESIGN 6.1) |

## States

| State | Derivation | Initial? | Terminal? | Cite |
| --- | --- | --- | --- | --- |
| (none) | no instance exists (pseudo-state: the row or key is absent) | yes |  |  |
| paging | `requested_revision > applied_revision` (a page is due; `cursor` is NULL for the first page, else the decimal offset of the next page) | yes (INSERT: requested=1, applied=0) | no | PC:215; SC:395 |
| finished | `applied_revision = requested_revision` | no | yes (nothing bumps `requested_revision` again after finish) | PC:244 |

Initial: `(none)`, `paging`.

## Events

| Event | Trigger | Cite |
| --- | --- | --- |
| E1 request | `POST /api/v1/assets/indexing/rebuild` with at least one enabled task; request transaction writes receipt and request row. A request whose tasks are all disabled creates nothing and returns `Disabled`. | IX:321-370; PC:190-219 |
| E2 page_committed_more | Coordinator applies a prepared page that `HasMore`: requests `enrich` for each candidate, then `requested_revision+1`, new `cursor`. | CH:561-590; IX:524-529; PC:221-237 |
| E3 page_committed_last | Coordinator applies the final page (no more): requests `enrich` for candidates, then `applied_revision = requested_revision` and attempts to complete the receipt. | CH:561-590; IX:531; PC:239-253 |
| E4 page_redelivered_or_stale | A job whose revision is not the row's `requested_revision` reaches prepare or apply, whatever the row's state: the old apply compares the revision before it compares `applied` (CH:574-577). A job at the row's revision after finish is E2, E3 or E5 on `finished` (duplicate) (amendment 441). | IX:439,505-510; CH:566-577; PR:588-596 |
| E5 settings_disable_all_tasks | At page time every requested task is disabled by effective ML config; the prepared page has no candidates and `HasMore=false`, so it finishes. | IX:455 |
| E6 terminal_failure | `ApplyProjectionTerminalFailure` kind `asset_reindex`. UNKNOWN: no production caller found. | CH:421-422 |
| E7 repository_deleted | The scoped repository row is deleted (FK cascade). | MIG:234 |
| E8 restart | Process restart; no startup write; scheduler re-derives a page job. | SC:395-418; server/app/app.go:826-829 |
| E9 receipt_row_gone | The receipt row is deleted (no production code does so). | MIG:233 |

## Table

Cell grammar: DESIGN.md section 5. Every cell is one or more outcomes (`-> state`, `refused(...)`) and a note after ` — `.

| State | E1 request | E2 page_committed_more | E3 page_committed_last | E4 page_redelivered_or_stale | E5 settings_disable_all_tasks |
| --- | --- | --- | --- | --- | --- |
| (none) | -> paging — PC:215 | refused(stale: no row, OutcomeStale) — CH:569-571 | refused(stale: no row) — CH:569-571 | refused(stale: no row) — CH:569-571 | -> (none) — resolved (undecided in the input): default: nothing to do. |
| paging | refused(each request has a new receipt id; PK, MIG:233) | -> paging — (requested+1, cursor set; only if `requested_revision` equals the page's and `applied<requested`) PC:228 | -> finished — PC:244 (rows affected 0 if requested_revision differs: silent no-op PC:247-249) | -> paging — (prepare returns empty page when `requestedRevision != expectedRevision`; apply returns OutcomeStale) IX:439; CH:574-575 | -> finished — IX:455; PC:244 |
| finished | refused(PK, MIG:233) | refused(duplicate: `applied >= requested` -> OutcomeDuplicate) — CH:576-577 | refused(duplicate) — CH:576-577 | -> finished — no change either way: OutcomeStale when the job's revision is not the row's `requested_revision` (checked first, CH:574-575), OutcomeDuplicate when it is (CH:576-577) (amendment 441) | refused(prepare returns empty: `appliedRevision >= requestedRevision`) — IX:439 |

| State | E6 terminal_failure | E7 repository_deleted | E8 restart | E9 receipt_row_gone |
| --- | --- | --- | --- | --- |
| (none) | -> (none) — resolved (undecided in the input): default: nothing to do. | -> (none) — resolved (undecided in the input): default: nothing to do. | -> (none) — resolved (undecided in the input): default: nothing to do. | -> (none) — resolved (undecided in the input): default: nothing to do. |
| paging | -> paging — resolved (undecided in the input): default: nothing to do; the code path exists but is unwired (UNKNOWN: whether a rewrite should ever fail a reindex). | -> (none) — MIG:234 | -> paging — SC:395-418 | -> (none) — MIG:233 |
| finished | -> finished — resolved (undecided in the input): default: nothing to do; the code path exists but is unwired (UNKNOWN: whether a rewrite should ever fail a reindex). | -> (none) — MIG:234 | -> finished | -> (none) — MIG:233 |

## Unreachable states

None.

## Resolved cells

| State | Event | Outcome | Decided by |
|---|---|---|---|
| (none) | E5 settings_disable_all_tasks | `-> (none)` | default: nothing to do. [input Open; questions.md F] |
| (none) | E6 terminal_failure | `-> (none)` | default: nothing to do. [input Open; questions.md F] |
| (none) | E7 repository_deleted | `-> (none)` | default: nothing to do. [input Open; questions.md F] |
| (none) | E8 restart | `-> (none)` | default: nothing to do. [input Open; questions.md F] |
| (none) | E9 receipt_row_gone | `-> (none)` | default: nothing to do. [input Open; questions.md F] |
| paging | E6 terminal_failure | `-> paging` | default: nothing to do; the code path exists but is unwired (UNKNOWN: whether a rewrite should ever fail a reindex). [input Open; questions.md F] |
| finished | E6 terminal_failure | `-> finished` | default: nothing to do; the code path exists but is unwired (UNKNOWN: whether a rewrite should ever fail a reindex). [input Open; questions.md F] |
