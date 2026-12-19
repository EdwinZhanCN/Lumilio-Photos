# semantic-vector-index

| | |
|---|---|
| Behaviour source | `migration/inputs/machines/semantic-vector-index.md` (old server at `44d47d07`): its Guards, Writers and Open sections stay the reference for what each transition checks and writes |
| Owner | `internal/search` (the table is declared there with `table.New("semantic-vector-index", ...)`) |
| Kind | persisted |
| State lives in | semantic_vector_index_state |
| Only writer | `search/store.VectorIndex` |
| Serialized by | the catalog writer: every transition is one write transaction (DESIGN 6.1) |

## States

| State | Meaning | Initial? | Terminal? | Cite |
| --- | --- | --- | --- | --- |
| flat_clean | `mode='flat'`, `rebuild_pending=0`; exact search | yes | no | MIG:2743-2746 |
| flat_pending | `mode='flat'`, `rebuild_pending=1`; row count reached 5000 or startup found a mismatch | no | no | MIG:2685-2703; VI:22,74-104 |
| ann_clean | `mode='ann'`, `rebuild_pending=0`; trained on `trained_row_count` rows | no | no | VI:372-381 |
| ann_pending | `mode='ann'`, `rebuild_pending=1`; population left the training band or fell below 5000 | no | no | MIG:2671-2683 |

Initial: `flat_clean`.

## Events

| Event | Trigger | Cite |
| --- | --- | --- |
| E1 embedding_inserted | AFTER INSERT on `search_embeddings`: mirrors the vector row, `row_count+1`; sets pending if flat and count >= 5000, or ann with training and count >= 2x trained. | MIG:2685-2703 |
| E2 embedding_deleted | AFTER DELETE on `search_embeddings`: `row_count-1` (floor 0); sets pending if ann and count < 5000, or ann with training and count*2 < trained. | MIG:2671-2683 |
| E3 startup_reconcile | `migrateCatalog` calls `Reconcile` at every catalog open: repairs derived rows or a `row_count` mismatch (sets `row_count` to the counted rows and pending). E3 is the repair only. The policy the old `Reconcile` runs next (`return maintain(...)`, VI:103, in transactions of its own) is the policy step's own event, E4 to E9, taken after E3 from the state E3 left, in the same write transaction (DESIGN 5.2 item 7; amendment 441). | VI:72-104; server/internal/catalog/migration.go:117 |
| E4 maintain_flat_to_ann | Policy step: flat, rowCount >= 5000: train, install model, `mode='ann'`, `trained_row_count=rowCount`, pending 0. | VI:140-145,277-385 |
| E5 maintain_ann_retrain | Policy step: ann, pending, and trained is 0 or rowCount >= 2x or rowCount*2 < trained: retrain. | VI:146-150 |
| E6 maintain_to_flat | Policy step: rowCount < 5000 and mode ann: `rebuild` to flat, `mode='flat'`, `trained_row_count=0`. | VI:139-143,244-275 |
| E7 maintain_clear_pending | Policy step with nothing to change (flat below threshold, or ann still within its band). | VI:139-142,152-155,212-221 |
| E8 training_failed | ANN training errors: fall back to exact flat rebuild. | VI:223-242 |
| E9 training_snapshot_changed | Inserts/deletes raced the training snapshot; nothing installed, pending stays set. | VI:226-232,350-362 |
| E10 maintain_called_after_write | Exported `Maintain` ("embedding writes can call it after commit"). UNKNOWN: no production caller found; only `Reconcile` is called (`grep -rn "vectorindex\." app internal` found only `Reconcile` and `CurrentMode`). | VI:106-114 |
| E11 semantic_reset | Reindex with reset deletes all `search_embeddings` (row-by-row delete triggers fire). | server/internal/search/indexing/service.go:513 |

## Table

Cell grammar: DESIGN.md section 5. Every cell is one or more outcomes (`-> state`, `refused(...)`) and a note after ` — `.

| State | E1 embedding_inserted | E2 embedding_deleted | E3 startup_reconcile | E4 maintain_flat_to_ann | E5 maintain_ann_retrain | E6 maintain_to_flat |
| --- | --- | --- | --- | --- | --- | --- |
| flat_clean | -> flat_pending ; -> flat_clean — when `row_count+1 >= 5000`, else flat_clean MIG:2689-2696; amendment 156 | -> flat_clean — (only ann sets pending on delete) MIG:2672-2682 | -> flat_clean ; -> flat_pending — flat_pending when the counted rows differ from `row_count` (repaired, pending set, VI:88-101); else flat_clean. The policy step follows as its own event (amendment 441) | refused(requires rebuild_pending) — VI:128-130 | refused(requires ann) — VI:146 | refused(requires ann) — VI:141-144 |
| flat_pending | -> flat_pending — MIG:2689-2696 | -> flat_pending | -> flat_pending — (`row_count` repaired when it differs; pending stays) VI:88-101. The policy step follows as its own event: E7 below the threshold, E4, E8 or E9 at or above it (amendment 441) | -> ann_clean — VI:372-381 | refused(requires ann) — VI:146 | refused(requires ann: mode already flat) — VI:141-143 |
| ann_clean | -> ann_pending ; -> ann_clean — when `trained>0 and row_count+1 >= trained*2`, else ann_clean MIG:2689-2696; amendment 156 | -> ann_pending ; -> ann_clean — when count < 5000 or count*2 < trained, else ann_clean MIG:2672-2682; amendment 156 | -> ann_clean ; -> ann_pending — ann_pending when the counted rows differ from `row_count` (repaired, pending set, VI:88-101); else ann_clean. The policy step follows as its own event (amendment 441) | refused(requires flat) — VI:145 | refused(requires pending) — VI:128-130 | refused(requires pending) — VI:128-130 |
| ann_pending | -> ann_pending — MIG:2689-2696 | -> ann_pending | -> ann_pending — (`row_count` repaired when it differs; pending stays) VI:88-101. The policy step follows as its own event: E6, E5, E7, E8 or E9 (amendment 441) | refused(requires flat) — VI:145 | -> ann_clean — VI:372-381 | -> flat_clean — VI:141-143,260-266 |

| State | E7 maintain_clear_pending | E8 training_failed | E9 training_snapshot_changed | E10 maintain_called_after_write | E11 semantic_reset |
| --- | --- | --- | --- | --- | --- |
| flat_clean | refused(no pending to clear) — VI:128-130 | refused(not-applicable) — resolved (undecided in the input): default: refuse | refused(not-applicable) — resolved (undecided in the input): default: refuse | refused(not-applicable) — resolved (undecided in the input): default: refuse | -> flat_clean — (row_count reaches 0; no pending set in flat on delete) MIG:2672-2682 |
| flat_pending | -> flat_clean — (rowCount < 5000) VI:139-142 | -> flat_clean — (exact rebuild, pending 0) VI:236-241 | -> flat_pending — (pending stays, retried by the next maintain) VI:226-232 | refused(not-applicable) — resolved (undecided in the input): default: refuse | -> flat_pending |
| ann_clean | refused(no pending) — VI:128-130 | refused(not-applicable) — resolved (undecided in the input): default: refuse | refused(not-applicable) — resolved (undecided in the input): default: refuse | refused(not-applicable) — resolved (undecided in the input): default: refuse | -> ann_pending — (count falls below 5000) MIG:2672-2682 |
| ann_pending | -> ann_clean — (still within training band) VI:152-155 | -> flat_clean — (fallback rebuild) VI:236-241 | -> ann_pending — VI:226-232 | refused(not-applicable) — resolved (undecided in the input): default: refuse | -> ann_pending |

## Unreachable states

None.

## Resolved cells

| State | Event | Outcome | Decided by |
|---|---|---|---|
| flat_clean | E8 training_failed | `refused(not-applicable)` | default: refuse [questions.md F: no line of the input decides the pair, so refuse] |
| flat_clean | E9 training_snapshot_changed | `refused(not-applicable)` | default: refuse [questions.md F: no line of the input decides the pair, so refuse] |
| flat_clean | E10 maintain_called_after_write | `refused(not-applicable)` | default: refuse [questions.md F: no line of the input decides the pair, so refuse] |
| flat_pending | E10 maintain_called_after_write | `refused(not-applicable)` | default: refuse [questions.md F: no line of the input decides the pair, so refuse] |
| ann_clean | E8 training_failed | `refused(not-applicable)` | default: refuse [questions.md F: no line of the input decides the pair, so refuse] |
| ann_clean | E9 training_snapshot_changed | `refused(not-applicable)` | default: refuse [questions.md F: no line of the input decides the pair, so refuse] |
| ann_clean | E10 maintain_called_after_write | `refused(not-applicable)` | default: refuse [questions.md F: no line of the input decides the pair, so refuse] |
| ann_pending | E10 maintain_called_after_write | `refused(not-applicable)` | default: refuse [questions.md F: no line of the input decides the pair, so refuse] |
