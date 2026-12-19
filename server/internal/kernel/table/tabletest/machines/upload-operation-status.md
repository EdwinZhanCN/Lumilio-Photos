# upload-operation-status

| | |
|---|---|
| Behaviour source | `migration/inputs/machines/upload-operation-status.md` (old server at `44d47d07`): its Guards, Writers and Open sections stay the reference for what each transition checks and writes |
| Owner | `internal/upload` (the table is declared there with `table.New("upload-operation-status", ...)`) |
| Kind | derived |
| State lives in | upload.OperationStatus(receipt, listable) |
| Only writer | `none (pure function)` |
| Serialized by | nothing: a pure function of facts read in one snapshot |

## States

| State | Derivation | Initial? | Terminal? | Cite |
| --- | --- | --- | --- | --- |
| (none) | no instance exists (pseudo-state: the row or key is absent) | yes |  |  |
| pending | Receipt `pending`, or receipt `completed` while the asset is not yet listed | yes | no | US:411-414; Q:7-35 |
| completed | Receipt `completed` and listed (an inactive asset reads as listed) | no | no (E7: an asset that returns to active before its first analyze reads `pending` again, amendment 007; E8: the primary of its media item changes to an asset without a first analyze, amendment 020) | US:411-414; US:397 |
| failed | Receipt `failed` (terminal error set); `problem` reference `UploadProcessingFailed` is attached | no | yes | US:419; UP:594-598 |

Initial: `(none)`, `pending`.

## Events

| Event | Trigger | Cite |
| --- | --- | --- |
| E1 receipt_created | Upload commit creates the ingest receipt in the same transaction as the staging commit. | US:254; server/internal/work/pipeline/catalog.go:48-57 |
| E2 receipt_completed | Ingest macro job settled the receipt `completed`. | server/internal/ingest/commit/catalog_handlers.go:780-808 |
| E3 receipt_failed | Receipt settled `failed` (quarantined staging commit). | server/app/pipeline_runtime.go:247-252 |
| E4 analyze_applied | First `analyze` of the media item's primary asset applies, or ends terminal, or records a failure row. | Q:26-33 |
| E5 asset_leaves_active | The asset becomes trashed/missing/purged, or is in no media item. | Q:21-25 |
| E6 poll | Client reads the endpoint or stream tick fires. | UP:526-557 |
| E7 asset_returns_active | The asset goes back to active (`asset-lifecycle` `missing -> active`, `trashed -> active`) while the listable fact may still be unset (`asset-pipeline-stage` E8: analyze does not run while the asset is inactive). | amendment 007; Q:9-35 |
| E8 primary_changed | The primary asset of the asset's media item changes while the asset stays active: a structural merge moves it into another media item and re-picks the primary (`asset-stack` `structural-merge`), or the primary asset leaves active and the primary is re-picked. The listable fact read is the primary's (E4, Q:21-33). | amendment 020; stacks/service.go:475-572 |
| E9 staging_commit_removed | The upload's staging commit is deleted with its Repository (`repository_staging_commits.repository_id ... ON DELETE CASCADE`, M:1236-1237; `DeleteRepository`, server/internal/storage/repo_manager.go:1117). No statement deletes the receipt, so it stays while the owner's read joins it to a staging commit that is gone (amendment 501). | M:1236-1237; Q:36-40; US:403-407 |

## Table

Cell grammar: DESIGN.md section 5. Every cell is one or more outcomes (`-> state`, `refused(...)`) and a note after ` — `.

| State | E1 receipt_created | E2 receipt_completed | E3 receipt_failed | E4 analyze_applied | E5 asset_leaves_active | E6 poll |
| --- | --- | --- | --- | --- | --- | --- |
| (none) | -> pending — US:254 | refused(no receipt to settle) | refused(no receipt to settle) | -> (none) — resolved (undecided in the input): default: nothing to do (listing only influences the pending/completed split). | -> (none) — resolved (undecided in the input): default: nothing to do (listing only influences the pending/completed split). | -> (none) — (omitted from the list) US:405-407 |
| pending | refused(one receipt per upload commit) | -> pending ; -> completed — -> pending if not yet listed, else -> completed US:411-414 | -> failed — US:419 | -> completed ; -> pending — if the receipt is already completed, else pending US:411-414; amendment 157 | -> completed ; -> pending — if the receipt is already completed (asset reads as listed), else pending US:411-414; Q:15-16; amendment 157 | -> pending — US:411-414 |
| completed | refused(one receipt) | refused(already settled; duplicate acknowledgement ignored) — catalog_handlers.go:802-808 | refused(already settled) — catalog_handlers.go:802-808 | -> completed — resolved (undecided in the input): default: nothing to do (listing only influences the pending/completed split). | -> completed — (listed stays true, or turns true) US:411 | -> completed |
| failed | refused(one receipt) | refused(already settled) | refused(already settled) | -> failed — resolved (undecided in the input): default: nothing to do (listing only influences the pending/completed split). | -> failed — resolved (undecided in the input): default: nothing to do (listing only influences the pending/completed split). | -> failed |

Added columns: events the design adds (amendments 007, 020).

| State | E7 asset_returns_active | E8 primary_changed |
| --- | --- | --- |
| (none) | -> (none) — no receipt; listing only influences the pending/completed split | -> (none) — no receipt; listing only influences the pending/completed split |
| pending | -> pending — the receipt is still pending (a completed receipt with an inactive asset reads `completed`, so it is not in this row) | -> pending ; -> completed — -> completed when the receipt is completed and the new primary's first analyze has been attempted, else pending (Q:9-35) |
| completed | -> pending ; -> completed — -> pending when the listable fact is unset (the first analyze has not run), else -> completed. The same function `upload.OperationStatus`; the HTTP behaviour stays the old server's (Q:9-35). INV-12 holds unless the asset has returned to active since (DESIGN 14) | -> pending ; -> completed — -> pending when the new primary's listable fact is unset (its first analyze has not been attempted), else -> completed. The same function; the HTTP behaviour stays the old server's (Q:9-35; amendment 020, reading (a)) |
| failed | -> failed — the receipt is settled failed; listing does not change it | -> failed — the receipt is settled failed; listing does not change it |

Added column: a write of the old code that no event of the input named (amendment 501).

| State | E9 staging_commit_removed |
| --- | --- |
| (none) | -> (none) — no receipt, or one already read as `(none)` |
| pending | -> (none) — the owner's read joins the receipt to its staging commit (Q:36-40), finds none, and the receipt is left out of the list (US:403-407; amendment 501) |
| completed | -> (none) — the owner's read joins the receipt to its staging commit (Q:36-40), finds none, and the receipt is left out of the list (US:403-407; amendment 501) |
| failed | -> (none) — the owner's read joins the receipt to its staging commit (Q:36-40), finds none, and the receipt is left out of the list (US:403-407; amendment 501) |

## Unreachable states

None.

## Resolved cells

| State | Event | Outcome | Decided by |
|---|---|---|---|
| (none) | E4 analyze_applied | `-> (none)` | default: nothing to do (listing only influences the pending/completed split). [input Open; questions.md F] |
| (none) | E5 asset_leaves_active | `-> (none)` | default: nothing to do (listing only influences the pending/completed split). [input Open; questions.md F] |
| completed | E4 analyze_applied | `-> completed` | default: nothing to do (listing only influences the pending/completed split). [input Open; questions.md F] |
| failed | E4 analyze_applied | `-> failed` | default: nothing to do (listing only influences the pending/completed split). [input Open; questions.md F] |
| failed | E5 asset_leaves_active | `-> failed` | default: nothing to do (listing only influences the pending/completed split). [input Open; questions.md F] |
| (none), pending, completed, failed | E7 asset_returns_active | see the added column | amendment 007, reading (a): the event is added and `completed` is not terminal |
| (none), pending, completed, failed | E8 primary_changed | see the added column | amendment 020, reading (a): the event is added beside E7 |
