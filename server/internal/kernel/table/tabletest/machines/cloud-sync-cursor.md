# cloud-sync-cursor

| | |
|---|---|
| Behaviour source | `migration/inputs/machines/cloud-sync-cursor.md` (old server at `44d47d07`): its Guards, Writers and Open sections stay the reference for what each transition checks and writes |
| Owner | `internal/cloud` (the table is declared there with `table.New("cloud-sync-cursor", ...)`) |
| Kind | persisted |
| State lives in | cloud_sync_cursors |
| Only writer | `cloud/store.Cursors` |
| Serialized by | the catalog writer: every transition is one write transaction (DESIGN 6.1) |

## States

| State | Meaning | Initial? | Terminal? | Cite |
| --- | --- | --- | --- | --- |
| Absent | no row; next import starts at the first provider page (`GetCursor` returns "" on `sql.ErrNoRows`) | yes | no | server/internal/ingest/cloud/syncstore.go:43-56; ingest_source.go:117-121 |
| Saved | row holds the last page's opaque `cursor_value` (default '') | no | no | server/internal/catalog/repo/queries/cloud_sync.sql:5-9 |

Initial: `Absent`.

## Events

| Event | Trigger | Cite |
| --- | --- | --- |
| save-page | import goroutine after a page's candidates are all materialized, only `if page.Cursor != nil` | ingest/cloud/ingest_source.go:227-231 |
| bind-reset | `BindRepositoryCredentialAndStartImport` (POST .../cloud/sources) deletes the cursor before starting | ingest/cloud/sync_service.go:507-515 |
| repository-delete (or credential-delete) | FK cascade | migration:418,421 |
| credential-remove | `RetireCloudCredential` keeps the row; no cursor delete | sync_service.go:457; UNKNOWN: no code deletes cursors on remove |
| import-start (or resume) | read via `GetCursor`; a resumed run is a new run row that starts from the saved cursor | ingest_source.go:117; sync_service.go:752-782 |
| restart (or crash) | no handling; cursor stays as last saved page | UNKNOWN: none found |
| timeout | none | UNKNOWN: none found |

## Event aliases

| Event | Decided by column |
|---|---|
| repository-delete / credential-delete | repository-delete |
| import-start / resume | import-start |
| restart / crash | restart |
| repository/credential-delete | repository-delete |

## Table

Cell grammar: DESIGN.md section 5. Every cell is one or more outcomes (`-> state`, `refused(...)`) and a note after ` — `.

| State | save-page | bind-reset | repository-delete (or credential-delete) | import-start | restart |
| --- | --- | --- | --- | --- | --- |
| Absent | -> Saved — (INSERT, cloud_sync.sql:5-9) | -> Absent ; refused(import running) — accepted open item (questions.md E): a bind is refused while an import run of the Repository is active; otherwise the cursor is deleted. Old cell: -> Absent (DELETE matches nothing, cloud_sync.sql:11-13) | -> Absent | -> Absent — (read only, begins at first page) | -> Absent |
| Saved | -> Saved — (UPSERT overwrites `cursor_value`, cloud_sync.sql:8-9) | -> Absent ; refused(import running) — accepted open item (questions.md E): a bind is refused while an import run of the Repository is active; otherwise the cursor is deleted. Old cell: -> Absent (cloud_sync.sql:11-13) | -> Absent — (cascade) | -> Saved — (read only; paging continues from it) | -> Saved |

Added columns: events the input declares without a matrix column.

| State | credential-remove | timeout |
| --- | --- | --- |
| Absent | -> Absent — added column: retiring a credential keeps its cursors | -> Absent — added column: none exists |
| Saved | -> Saved — added column: retiring a credential keeps its cursors | -> Saved — added column: none exists |

## Unreachable states

None.

## Resolved cells

| State | Event | Outcome | Decided by |
|---|---|---|---|
| Absent | bind-reset | `-> Absent ; refused(import running)` | accepted open item (questions.md E, migration/QUESTIONS.md): a bind is refused while an import run of the Repository is active; otherwise the cursor is deleted |
| Saved | bind-reset | `-> Absent ; refused(import running)` | accepted open item (questions.md E, migration/QUESTIONS.md): a bind is refused while an import run of the Repository is active; otherwise the cursor is deleted |
| Absent | credential-remove | `-> Absent` | column added (the input declares the event and has no column for it): retiring a credential keeps its cursors |
| Absent | timeout | `-> Absent` | column added (the input declares the event and has no column for it): none exists |
| Saved | credential-remove | `-> Saved` | column added (the input declares the event and has no column for it): retiring a credential keeps its cursors |
| Saved | timeout | `-> Saved` | column added (the input declares the event and has no column for it): none exists |
