# ocr-index-outbox

| | |
|---|---|
| Behaviour source | `migration/inputs/machines/ocr-index-outbox.md` (old server at `44d47d07`): its Guards, Writers and Open sections stay the reference for what each transition checks and writes |
| Owner | `internal/search` (the table is declared there with `table.New("ocr-index-outbox", ...)`) |
| Kind | persisted |
| State lives in | ocr_index_outbox |
| Only writer | `search/store.OCROutbox` |
| Serialized by | the catalog writer: every transition is one write transaction (DESIGN 6.1) |

## States

| State | Meaning | Initial? | Terminal? | Cite |
| --- | --- | --- | --- | --- |
| (no row) | no instance exists (pseudo-state: the row or key is absent) | yes |  |  |
| pending | Outbox row exists with the asset's current metadata revision (or an older one). | yes | no | Q:25-33 |
| clean | No outbox row. The index holds the document at the last acknowledged revision (or none). | no | no | Q:35-37 |

Initial: `(no row)`, `pending`.

## State aliases

A state of the input matrix written here under the state grammar of DESIGN 5.1.

| Input state | State |
| --- | --- |
| (none, no row) | (no row) |

## Events

| Event | Trigger | Cite |
| --- | --- | --- |
| E1 ocr_saved | OCR result replaced (delete old result, insert new, insert items) then `BumpOCRIndexRevision` and `UpsertOCRIndexOutbox` in the same transaction. | OCR:41-47,56-79; Q:14-33 |
| E2 lifecycle_changed | `assets.lifecycle_state` changes and an `ocr_results` row exists: trigger bumps metadata and upserts the outbox with the metadata revision. | MIG:2097-2112 |
| E3 batch_acknowledged | Coordinator applies an OCR projection batch: `DELETE FROM ocr_index_outbox WHERE asset_id AND revision` equal to the prepared entry's revision. | CH:523-545; Q:35-37 |
| E4 index_rebuilt | Startup opens Bleve; a missing, corrupt, mapping-mismatched or post-restore index is rebuilt from SQLite, then `ClearOCRIndexOutbox`. Here the clear is per Asset the rebuild read, of the rows at or below the revision it read (QUESTIONS E155); an Asset the rebuild did not read takes no event. | BR:18-43,166-170 |
| E5 restart | Restart with pending rows; no write, the scheduler starts a pass. | server/internal/ingest/queue/scheduler.go:107-109 |
| E6 ocr_removed | `DeleteOCRResultByAsset` runs only as part of E1 in production code (no standalone delete found). | OCR:41 |
| E7 asset_purged | An Asset is purged: the follower `ocr_index_follow_asset_delete` of `search/store` (AFTER DELETE ON assets) bumps the Asset's `ocr_index_metadata` revision and upserts its outbox row (withdrawal: the outbox writer deletes the document of an Asset that no longer exists). Neither table references `assets`, so both rows outlive the Asset (followers.tsv; amendments 231, 332) | server/internal/lifecycle/purge.go:181-194 |

## Table

Cell grammar: DESIGN.md section 5. Every cell is one or more outcomes (`-> state`, `refused(...)`) and a note after ` — `.

| State | E1 ocr_saved | E2 lifecycle_changed | E3 batch_acknowledged | E4 index_rebuilt | E5 restart | E6 ocr_removed | E7 asset_purged |
| --- | --- | --- | --- | --- | --- | --- | --- |
| (no row) | -> pending — OCR:56-79 | -> pending ; -> (no row) — only if an `ocr_results` row exists else stays absent MIG:2103,2111; amendment 156 | refused(DELETE matches 0 rows: row already gone or revision differs) — CH:540 | refused(not-applicable) — resolved (undecided in the input): default: refuse | -> (no row) — resolved (undecided in the input): environment event with no caller to refuse: no effect. Default: refuse | -> (no row) — resolved (undecided in the input): environment event with no caller to refuse: no effect. Default: refuse | -> pending ; -> (no row) — `pending` when an `ocr_index_metadata` row exists for the Asset (the upsert selects from it, purge.go:187-194); stays absent when none does (amendment 332) |
| pending | -> pending — (revision+1; outbox row overwritten with new revision) Q:14-33 | -> pending — (revision+1) MIG:2101-2112 | -> clean ; -> pending — if the row's revision equals the entry's; if a newer revision replaced it, stays pending CH:540; Q:35-37; amendment 156 | -> clean ; -> pending — clean when the row's revision is at or below the revision the rebuild read for the Asset; pending when a save after the read wrote a newer one, which the next pass publishes (QUESTIONS E155; the old statement cleared every row, BR:166-170; amendment 441) | -> pending — server/internal/ingest/queue/scheduler.go:149-155 | -> pending — OCR:41-47 | -> pending — (revision+1; the outbox row overwritten with it, purge.go:181-194; amendment 332) |
| clean | -> pending — OCR:56-79 | -> pending ; -> clean — (if `ocr_results` exists) MIG:2101-2112; else stays clean (amendment 156) | refused(no row; duplicate acknowledgement is a no-op) — Q:35-37 | -> clean — BR:166-170 | -> clean | -> clean — resolved (undecided in the input): default: nothing to do. | -> pending — (a `clean` Asset has a metadata row: revision+1 and the outbox row inserted, purge.go:181-194; amendment 332) |

## Unreachable states

None.

## Resolved cells

| State | Event | Outcome | Decided by |
|---|---|---|---|
| (no row) | E4 index_rebuilt | `refused(not-applicable)` | default: refuse [questions.md F: no line of the input decides the pair, so refuse] |
| (no row) | E5 restart | `-> (no row)` | environment event with no caller to refuse: no effect. Default: refuse [questions.md F: no line of the input decides the pair, so refuse] |
| (no row) | E6 ocr_removed | `-> (no row)` | environment event with no caller to refuse: no effect. Default: refuse [questions.md F: no line of the input decides the pair, so refuse] |
| clean | E6 ocr_removed | `-> clean` | default: nothing to do. [input Open; questions.md F] |
