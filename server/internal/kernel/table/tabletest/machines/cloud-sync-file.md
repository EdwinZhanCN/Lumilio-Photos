# cloud-sync-file

| | |
|---|---|
| Behaviour source | `migration/inputs/machines/cloud-sync-file.md` (old server at `44d47d07`): its Guards, Writers and Open sections stay the reference for what each transition checks and writes |
| Owner | `internal/cloud` (the table is declared there with `table.New("cloud-sync-file", ...)`) |
| Kind | persisted |
| State lives in | cloud_sync_files |
| Only writer | `cloud/store.SyncFiles` |
| Serialized by | the catalog writer: every transition is one write transaction (DESIGN 6.1) |

## States

| State | Meaning | Initial? | Terminal? | Cite |
| --- | --- | --- | --- | --- |
| Absent | remote key never recorded; will be downloaded | yes | no | server/internal/ingest/cloud/syncstore.go:67-80 |
| Synced | row with `etag` and `asset_id` set | no | no | server/internal/catalog/repo/queries/cloud_sync.sql:19-23 |
| Synced-deduped | row with `etag` and `asset_id IS NULL` (content already present, or the asset was later deleted) | no | no | ingest/cloud/consumer.go:68-75; migration:432 |

Initial: `Absent`.

## Events

| Event | Trigger | Cite |
| --- | --- | --- |
| list-check | import checks `IsFileSynced(repo, provider, remoteKey, etag)` for each listed file | ingest/cloud/ingest_source.go:149 |
| materialized | consumer finishes a candidate (new asset or deduped) and calls `MarkFileSynced` | ingest/cloud/consumer.go:66-76 |
| remote-etag-changed | listing returns a different etag for the same key | syncstore.go:80 (`row.Etag == etag`) |
| asset-deleted | referenced asset row removed | migration:432 |
| repository-delete (or credential-delete) | FK cascade | migration:427,431 |
| bind | rebinding deletes the cursor only, not these rows | sync_service.go:509; UNKNOWN: no code deletes file rows |
| restart (or crash) | no handling; a file whose mark failed is re-downloaded | consumer.go:76-82 |
| timeout | none | UNKNOWN: none found |

## Event aliases

A declared event, or an input column, that a column of the table decides under another name (DESIGN 5.1).

| Event | Decided by column |
| --- | --- |
| restart / crash | restart |
| repository/credential-delete | repository-delete |

## Table

Cell grammar: DESIGN.md section 5. Every cell is one or more outcomes (`-> state`, `refused(...)`) and a note after ` — `.

| State | list-check | materialized | remote-etag-changed | asset-deleted | repository-delete (or credential-delete) |
| --- | --- | --- | --- | --- | --- |
| Absent | -> Absent — (returns not-synced: `sql.ErrNoRows` -> false, syncstore.go:75-77; file is downloaded) | -> Synced ; -> Synced-deduped — -> Synced if the asset is new, -> Synced-deduped if the materializer deduped (UPSERT, cloud_sync.sql:19-23; asset nil -> NULL, syncstore.go:84; consumer.go:68-75) | refused(no row) | refused(no row) | -> Absent |
| Synced | -> Synced — (skip when `row.Etag == etag`, syncstore.go:80) | -> Synced ; -> Synced-deduped — the UPSERT overwrites etag, local_hash, asset_id and synced_at (cloud_sync.sql:19-23); Synced-deduped when the re-materialized file deduplicated and asset_id is written NULL (consumer.go:67-75, syncstore.go:83-92; amendment 494) | -> Synced — (not skipped: file is re-downloaded and re-materialized; row updated on `materialized`) | -> Synced-deduped — (FK SET NULL, migration:432; etag kept so the file is not re-downloaded) | -> Absent — (cascade) |
| Synced-deduped | -> Synced-deduped — (skip when etag equal) | -> Synced ; -> Synced-deduped — -> Synced or Synced-deduped (UPSERT) | -> Synced-deduped — (re-download) | -> Synced-deduped | -> Absent |

| State | bind | restart |
| --- | --- | --- |
| Absent | -> Absent — (bind deletes only the cursor, sync_service.go:509) | -> Absent — resolved (undecided in the input): environment event with no caller to refuse: no effect. Default: refuse |
| Synced | -> Synced — (rows untouched) | -> Synced — resolved (undecided in the input): environment event with no caller to refuse: no effect. Default: refuse |
| Synced-deduped | -> Synced-deduped — (rows untouched) | -> Synced-deduped — resolved (undecided in the input): environment event with no caller to refuse: no effect. Default: refuse |

Added columns: events the input declares without a matrix column.

| State | timeout |
| --- | --- |
| Absent | -> Absent — added column: none exists |
| Synced | -> Synced — added column: none exists |
| Synced-deduped | -> Synced-deduped — added column: none exists |

## Unreachable states

None.

## Resolved cells

| State | Event | Outcome | Decided by |
|---|---|---|---|
| Absent | restart | `-> Absent` | environment event with no caller to refuse: no effect. Default: refuse [input Open; questions.md F] |
| Synced | restart | `-> Synced` | environment event with no caller to refuse: no effect. Default: refuse [input Open; questions.md F] |
| Synced-deduped | restart | `-> Synced-deduped` | environment event with no caller to refuse: no effect. Default: refuse [input Open; questions.md F] |
| Absent | timeout | `-> Absent` | column added (the input declares the event and has no column for it): none exists |
| Synced | timeout | `-> Synced` | column added (the input declares the event and has no column for it): none exists |
| Synced-deduped | timeout | `-> Synced-deduped` | column added (the input declares the event and has no column for it): none exists |
