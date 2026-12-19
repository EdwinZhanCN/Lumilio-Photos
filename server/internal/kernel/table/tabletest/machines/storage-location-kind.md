# storage-location-kind

| | |
|---|---|
| Behaviour source | `migration/inputs/machines/storage-location-kind.md` (old server at `44d47d07`): its Guards, Writers and Open sections stay the reference for what each transition checks and writes |
| Owner | `internal/storage` (the table is declared there with `table.New("storage-location-kind", ...)`) |
| Kind | persisted |
| State lives in | storage_locations.kind |
| Only writer | `storage/store.Locations` |
| Serialized by | the catalog writer: every transition is one write transaction (DESIGN 6.1) |

## States

| State | Meaning | Initial? | Terminal? | Cite |
| --- | --- | --- | --- | --- |
| (none) | No Storage Location row for this id. The source of `ensure-default`, `add-external` and `replace-unused-default` when they insert a row, and the row an id that names no row is stepped from (amendments 443, 504) | yes (pseudo) | no | server/internal/storage/storage_locations.go:162-165,971-980 |
| default | The Location named by `[storage].path` config; holds the primary repository and ordinary children. Not removable or reconnectable through the generic path. | no (ensure-default / replace-unused-default take (none) to it) | no | server/internal/storage/storage_locations.go:63-181; server/internal/storage/storage_location_actions.go:81-83 |
| external | User-attached Location; may be reconnected and detached. | no (add-external takes (none) to it) | no | server/internal/storage/storage_locations.go:467-571 |

Initial: `(none)`.

## Events

| Event | Trigger | Cite |
| --- | --- | --- |
| ensure-default | App start `EnsureDefaultStorageLocation` with the configured path, after storage commands are recovered (DESIGN 8.2 step 4, amendment 082). Ensure-default, switch-default and replace-unused-default take a request id that names the attempt (new per generation), not `SHA1(path)` (amendment 081) | server/app/app.go:483; server/internal/storage/storage_locations.go:63 |
| add-external | HTTP/host-action add of a Storage Location. The instance is the Location whose id the marker at the path carries (a new id when the path has no marker). Before the row's step, and in no cell: the path's validation, the runtime claim (`runtime-storage-ownership` `claim`), the marker's load, and the journal's begin, replay or conflict (`lifecycle-operation`) (SL:468-518; amendment 534). The add steps this cell twice (amendment 535). First `store.Locations.AdmitExternal`, a `db.Read` that steps the cell against the rows as they are and answers its refusal, in the cell's order, or admits (the instance's own row at the path, or an insert to come), writing nothing; the add runs it in its first journal step, after the claim and before any disk write, so a refusal fails the row at `prepared` (SL:521-541). Then `store.Locations.AddExternal`, in the add's catalog step, steps the same cell again against the rows in its write transaction and inserts or refuses; both share one decision function of the store | server/internal/storage/storage_locations.go:461-571 |
| switch-default (identity-preserving move) | Configured default path changed to a tree carrying the same `.lumilioroot` id; relocate with `allowDefault=true` | server/internal/storage/storage_locations.go:184-260; server/internal/storage/storage_locations.go:644-655 |
| replace-unused-default | Configured default path changed while the registered default has no repositories | server/internal/storage/storage_locations.go:261 (eligibility), 299 (replace), 376,428 (delete) |
| reconnect-external | Reconnect upsert writes the row's own kind back | server/internal/storage/storage_locations.go:875-877 |
| delete | `DeleteStorageLocation`: external only | server/internal/storage/storage_locations.go:1097-1098; server/internal/catalog/repo/queries/storage_locations.sql:57-63 |
| crash-restart | Journaled create/switch operations are rolled forward/back at startup | server/internal/storage/lifecycle_operation.go:931-971 (create), 825-880 (switch) |
| timeout (or external fs change) | None: kind is never derived from disk | - |

## Table

Cell grammar: DESIGN.md section 5. Every cell is one or more outcomes (`-> state`, `refused(...)`) and a note after ` — `.

| State | ensure-default | add-external | switch-default | replace-unused-default | reconnect-external | delete | crash-restart |
| --- | --- | --- | --- | --- | --- | --- | --- |
| (none) | -> default ; refused(ErrStorageLocationExists: another row holds the configured path) — (the upsert inserts the configured default with `StorageLocationKindDefault`; `UNIQUE(path)` refuses a path another row holds, server/migrations/000001_storage_baseline.up.sql:1081; amendment 504) server/internal/storage/storage_locations.go:162-165,971-980 | -> external ; refused(ErrStorageLocationInvalid: another row holds the path, "database and .lumilioroot identities differ", SL:525-527) ; refused(ErrStorageLocationOverlap: the path overlaps a registered Location, SL:537-539) — (upsert; amendment 504; the identity refusal before the overlap, amendment 534) server/internal/storage/storage_locations.go:525-550 | refused(ErrStorageLocationNotFound) — the relocation's read of the row misses (amendment 504) server/internal/storage/storage_locations.go:649-652 | -> default ; refused(ErrStorageLocationExists: another row holds the fresh path, `UNIQUE(path)`; the transaction writes nothing, the unused default's delete included) — (the fresh default is inserted in the transaction that deleted the unused one, after that delete; amendments 083, 504, 505. TODO(port): the old code answers an internal error after deleting the unused default outside a transaction, SL:376-383,982, its upsert conflicting on the id only; no answer to carry over, so the cell refuses as `(none)` x ensure-default does and keeps the old default) server/internal/storage/storage_locations.go:383 | refused(ErrStorageLocationNotFound) — the relocation's read of the row misses (amendment 504) server/internal/storage/storage_locations.go:649-652 | refused(ErrStorageLocationNotFound) — the delete's read of the row misses (amendment 504) server/internal/storage/storage_locations.go:1093-1096 | -> (none) — (a create journal rolled back writes no row; amendment 504) server/internal/storage/lifecycle_operation.go:958-971 |
| default | -> default — (upsert with `StorageLocationKindDefault` on same id; no replay: the request id names the attempt, a new one per generation, so a rolled-back or completed journal of an earlier start is never the answer; a registered default at the configured path is written nothing new; DESIGN 8.2 step 4, amendment 081) server/internal/storage/storage_locations.go:165 | -> default ; refused(ErrStorageLocationInvalid: another row holds the path, SL:525-527) ; refused(ErrStorageLocationOverlap: the path overlaps a registered Location, SL:537-539) ; refused(StorageLocationConflictError: the row is registered at another path, actions relocate or none when its registered path still carries the marker, SL:949-961) — `-> default` when the row is at the path: it is returned unchanged and its journal completes, nothing written to the row (SL:528-533); the refusals in this order (amendment 534) server/internal/storage/storage_locations.go:525-561,949-961 | -> default — (row path moves, kind preserved) server/internal/storage/storage_locations.go:877 | -> (deleted) ; refused — the unused default row is deleted; the fresh default's insert is (none) x replace-unused-default, taken next in the same transaction (amendment 504); refused while the default has a Repository, a Primary or a pending command (`storage.DecideFreshDefault`, evaluated in `storage/store.Locations.ReplaceUnusedDefault`, DESIGN 8.2 step 4, amendment 455; "the registered default Storage Location is in use", server/internal/storage/storage_locations.go:380-382) (amendment 083) server/internal/storage/storage_locations.go:376,428 | refused(ErrStorageLocationNotRemovable unless allowDefault) — server/internal/storage/storage_locations.go:653-655 | refused(ErrStorageLocationNotRemovable) — server/internal/storage/storage_locations.go:1097-1098 | -> default — (rolled forward by `recoverSwitchDefaultStorageOperation`) server/internal/storage/lifecycle_operation.go:825-880 |
| external | refused(not-applicable) — resolved (undecided in the input): the bootstrap never touches an existing external row | -> external ; refused(ErrStorageLocationInvalid: another row holds the path, SL:525-527) ; refused(ErrStorageLocationOverlap: the path overlaps a registered Location, SL:537-539) ; refused(StorageLocationConflictError: the row is registered at another path, actions relocate or none when its registered path still carries the marker, SL:949-961) — `-> external` when the row is at the path: it is returned unchanged and its journal completes, nothing written to the row (SL:528-533); the refusals in this order (amendment 534) server/internal/storage/storage_locations.go:525-561,949-961 | refused(ErrStorageLocationNotRemovable) — resolved (undecided in the input): reconnect guard | refused(not-applicable) — resolved (undecided in the input): only the default row is replaced | -> external — (upsert keeps `registered.Kind`) server/internal/storage/storage_locations.go:877 | -> (deleted) ; refused — -> (row deleted) when no child, else refused(ErrStorageLocationInUse) server/internal/storage/storage_locations.go:1122,1133,1138 | -> external — (create rolled forward or back) server/internal/storage/lifecycle_operation.go:931-971 |

Added columns: events the input declares without a matrix column.

| State | timeout (or external fs change) |
| --- | --- |
| (none) | -> (none) — added column: kind is never derived from disk; no row, nothing written (amendment 504) |
| default | -> default — added column: kind is never derived from disk |
| external | -> external — added column: kind is never derived from disk |

## Unreachable states

None.

## Resolved cells

| State | Event | Outcome | Decided by |
|---|---|---|---|
| external | ensure-default | `refused(not-applicable)` | the bootstrap never touches an existing external row [input Open; questions.md F] |
| external | switch-default | `refused(ErrStorageLocationNotRemovable)` | reconnect guard [input Open; questions.md F] |
| external | replace-unused-default | `refused(not-applicable)` | only the default row is replaced [input Open; questions.md F] |
| default | timeout | `-> default` | column added (the input declares the event and has no column for it): kind is never derived from disk |
| external | timeout | `-> external` | column added (the input declares the event and has no column for it): kind is never derived from disk |
