# storage-location-status

| | |
|---|---|
| Behaviour source | `migration/inputs/machines/storage-location-status.md` (old server at `44d47d07`): its Guards, Writers and Open sections stay the reference for what each transition checks and writes |
| Owner | `internal/storage` (the table is declared there with `table.New("storage-location-status", ...)`) |
| Kind | persisted |
| State lives in | storage_locations.status |
| Only writer | `storage/store.Locations` |
| Serialized by | the catalog writer: every transition is one write transaction (DESIGN 6.1). A reconcile event is written only from a reading taken under the Location's lease: a pass that found a difference takes the lease `TryOnly`, reads the row and the disk again, and writes what that reading computed (DESIGN 6.6, amendment 076) |

## States

| State | Meaning | Initial? | Terminal? | Cite |
| --- | --- | --- | --- | --- |
| (none) | No Storage Location row for this id. The source of `register`, and the row an id that names no row is stepped from (amendments 443, 504) | yes (pseudo) | no | server/internal/storage/storage_locations.go:971-980 |
| active | Reconciler found the directory present, `.lumilioroot` loadable and carrying the registered id. Also the status every registration writes. | no (register takes (none) to it) | no | server/migrations/000001_storage_baseline.up.sql:1083; server/internal/storage/storage_locations.go:976; server/internal/storage/storage_locations.go:1015-1024 |
| offline | `os.Stat(path)` failed or the path is not a directory. | no | no | server/internal/storage/storage_locations.go:1017-1018 |
| error | Directory present but `.lumilioroot` cannot be loaded, or it carries a different identity than the row. Needs a human. | no | no | server/internal/storage/storage_locations.go:1019-1022 |
| maintenance | A Storage Location reconnect (relocate) has entered its barrier; persisted so reads and `BeginRepositoryActivity` callers see it. | no | no | server/internal/storage/storage_locations.go:774-777 |

Initial: `(none)`.

## Events

| Event | Trigger | Cite |
| --- | --- | --- |
| register | `addStorageLocation`, `ensureDefaultStorageLocation`, fresh-default switch call `registerStorageLocation`, which upserts with status active | server/internal/storage/storage_locations.go:971-980 |
| reconcile-healthy | Reconcile pass finds dir + valid matching marker | server/internal/storage/storage_locations.go:1023-1024 |
| reconcile-absent | Reconcile pass: dir missing / not a directory | server/internal/storage/storage_locations.go:1017-1018 |
| reconcile-bad-marker | Reconcile pass: marker unreadable or id differs | server/internal/storage/storage_locations.go:1019-1022 |
| reconnect-begin | Reconnect enters Location + child maintenance in its own committed transaction | server/internal/storage/storage_locations.go:766-795 |
| reconnect-commit | Reconnect cutover transaction upserts the row active at the new path | server/internal/storage/storage_locations.go:875-881 |
| reconnect-abort | Any failure after maintenance committed: deferred restore of the previous status | server/internal/storage/storage_locations.go:796-812 |
| crash-restart | Process restart with a running reconnect/switch journal and the row still at the old path and in maintenance | server/internal/storage/lifecycle_operation.go:845-866 |
| delete | `DeleteStorageLocation` (external only) or `DeleteUnusedDefaultStorageLocation` | server/internal/storage/storage_locations.go:1088-1133; server/internal/storage/storage_locations.go:376 |
| timeout (TTL) | None. No status expires; the reconciler is the only time-driven writer (every minute: server/app/storage_reconciler.go:21-37; at boot: server/app/app.go:509). | - |
| shutdown (or context cancel) | Reconcile aborts on first update error and returns it; no status is rolled back. A reconnect cancelled after `reconnect-begin` restores the status it read, on `Cleanup` (amendment 253) | server/internal/storage/storage_locations.go:1031-1033, :796-805 |
| external-fs-change | Unplug, remount, marker edit: only observed by the next reconcile pass | server/app/storage_reconciler.go:6-8 |

## Table

Cell grammar: DESIGN.md section 5. Every cell is one or more outcomes (`-> state`, `refused(...)`) and a note after ` — `.

Events group 1 (reconciler and registration).

| State | register | reconcile-healthy | reconcile-absent | reconcile-bad-marker |
| --- | --- | --- | --- | --- |
| (none) | -> active — (upsert with status `active`; amendment 504) server/internal/storage/storage_locations.go:971-980 | refused(not found: the `:one` update matches no row) — (amendment 504) server/internal/storage/storage_locations.go:1026-1033 | refused(not found: the `:one` update matches no row) — (amendment 504) server/internal/storage/storage_locations.go:1026-1033 | refused(not found: the `:one` update matches no row) — (amendment 504) server/internal/storage/storage_locations.go:1026-1033 |
| active | -> active — (upsert overwrites status) server/internal/catalog/repo/queries/storage_locations.sql:18 | -> active — (UpdateStorageLocationFromDisk, name refreshed from marker) server/internal/storage/storage_locations.go:1026-1031 | -> offline — server/internal/storage/storage_locations.go:1018 | -> error — server/internal/storage/storage_locations.go:1020 |
| offline | -> active — server/internal/catalog/repo/queries/storage_locations.sql:18 | -> active — server/internal/storage/storage_locations.go:1015 | -> offline — (rewrites same value) server/internal/storage/storage_locations.go:1018 | -> error — server/internal/storage/storage_locations.go:1020 |
| error | -> active — server/internal/catalog/repo/queries/storage_locations.sql:18 | -> active — server/internal/storage/storage_locations.go:1015 | -> offline — server/internal/storage/storage_locations.go:1018 | -> error — (rewrites same value) server/internal/storage/storage_locations.go:1022 |
| maintenance | -> active — (upsert is unconditional; callers reach it only for new ids or after the request replay check) server/internal/catalog/repo/queries/storage_locations.sql:18 | -> active ; refused(skipped) — released `-> active` when the pass takes the Location's lease (`TryOnly`) and no `running` journal names the Location: the flag has no owner (its command's restore was lost); one transaction writes `active` if the row still reads `maintenance`, and the next pass computes the status from the disk (startup step 4's release in the running process; amendment 077, remedy a). Otherwise skipped (`if storageLocation.Status == ...Maintenance { continue }`) server/internal/storage/storage_locations.go:1012-1014 | -> active ; refused(skipped) — as reconcile-healthy (amendment 077) server/internal/storage/storage_locations.go:1012-1014 | -> active ; refused(skipped) — as reconcile-healthy (amendment 077) server/internal/storage/storage_locations.go:1012-1014 |

Events group 2 (reconnect, recovery, delete).

| State | reconnect-begin | reconnect-commit | reconnect-abort | crash-restart | delete |
| --- | --- | --- | --- | --- | --- |
| (none) | refused(ErrStorageLocationNotFound) — the relocation's read of the row misses (amendment 504) server/internal/storage/storage_locations.go:649-652 | refused(ErrStorageLocationNotFound) — the relocation's read of the row misses (amendment 504) server/internal/storage/storage_locations.go:649-652 | refused(ErrStorageLocationNotFound) — the relocation's read of the row misses (amendment 504) server/internal/storage/storage_locations.go:649-652 | -> (none) — (a create journal rolled back writes no row; amendment 504) server/internal/storage/lifecycle_operation.go:958-971 | refused(ErrStorageLocationNotFound) — the delete's read of the row misses (amendment 504) server/internal/storage/storage_locations.go:1093-1096 |
| active | -> maintenance — server/internal/storage/storage_locations.go:774-777 | refused(not-applicable) — resolved (undecided in the input): default: refuse; commit is only written after the maintenance statement committed. | -> active — resolved (undecided in the input): default: no-op. | -> active — resolved (undecided in the input): default: no-op; startup reconcile recomputes status (server/app/app.go:509). | -> (deleted) ; refused — -> (row deleted) if kind external and no child repository, else refused(ErrStorageLocationInUse) server/internal/storage/storage_locations.go:1122,1138 |
| offline | -> maintenance — (same statement; no precondition on prior status) server/internal/storage/storage_locations.go:774-777 | refused(not-applicable) — resolved (undecided in the input): default: refuse (no maintenance was entered). | refused(not-applicable) — resolved (undecided in the input): default: refuse (no maintenance was entered). | -> offline — resolved (undecided in the input): environment event with no caller to refuse: no effect. Default: refuse (no maintenance was entered). | -> (deleted) — -> (row deleted) same guards server/internal/storage/storage_locations.go:1133 |
| error | -> maintenance — server/internal/storage/storage_locations.go:774-777 | refused(not-applicable) — resolved (undecided in the input): default: refuse (no maintenance was entered). | refused(not-applicable) — resolved (undecided in the input): default: refuse (no maintenance was entered). | -> error — resolved (undecided in the input): environment event with no caller to refuse: no effect. Default: refuse (no maintenance was entered). | -> (deleted) — -> (row deleted) same guards server/internal/storage/storage_locations.go:1133 |
| maintenance | refused(a second reconnect cannot hold the Location lifecycle mutex: ErrRepositoryBusy "Storage Location is busy") — server/internal/storage/storage_locations.go:693-696 | -> active ; refused(ErrStorageLocationExists: another Location's row holds the path, `UNIQUE(path)`; nothing written, SL:881-883; checked before the barrier at SL:686, where the old server answers ErrStorageLocationOverlap) — (amendment 504) server/internal/storage/storage_locations.go:875-883 | -> active ; -> offline ; -> error — the status read before `reconnect-begin` (`registered.Status`), restored by the deferred write on `CleanupContext` (`storage_locations.go:796-805`); never `maintenance`, which `reconnect-begin` alone writes (amendment 253; was `-> (recomputed)`, which let `Step` accept `maintenance`) | -> active ; refused — (only when row path still equals `OldPath`; released before roll-forward replay) server/internal/storage/lifecycle_operation.go:845-866; if path equals neither old nor new: refused(ErrLifecycleRecoveryRequired) server/internal/storage/lifecycle_operation.go:870-871 | refused(ErrRepositoryBusy "Storage Location is busy": lifecycle mutex held) — server/internal/storage/storage_locations.go:1101-1103 |

Added columns: events the input declares without a matrix column.

| State | timeout (TTL) | shutdown (or context cancel) | external-fs-change |
| --- | --- | --- | --- |
| (none) | -> (none) — added column: no row, nothing written (amendment 504) | -> (none) — added column: no row, nothing written (amendment 504) | -> (none) — added column: no row, nothing written (amendment 504) |
| active | -> active — added column: no status expires | -> active — added column: no status is rolled back | -> active — added column: observed only by the next reconcile pass |
| offline | -> offline — added column: no status expires | -> offline — added column: no status is rolled back | -> offline — added column: observed only by the next reconcile pass |
| error | -> error — added column: no status expires | -> error — added column: no status is rolled back | -> error — added column: observed only by the next reconcile pass |
| maintenance | -> maintenance — added column: no status expires; a flag no command owns is released by the reconciler when no command holds the lease (reconcile-*, amendment 077) | -> active ; -> offline ; -> error ; -> maintenance — a reconnect cancelled after `reconnect-begin` restores the status it read on `Cleanup` (as `reconnect-abort`, `storage_locations.go:796-805`); a withdrawn write leaves `maintenance` for the reconciler (reconcile-*, amendment 077) (amendment 253) | -> maintenance — added column: observed only by the next reconcile pass |

## Unreachable states

None.

## Resolved cells

| State | Event | Outcome | Decided by |
|---|---|---|---|
| active | reconnect-commit | `refused(not-applicable)` | default: refuse; commit is only written after the maintenance statement committed. [input Open; questions.md F] |
| active | reconnect-abort | `-> active` | default: no-op. [input Open; questions.md F] |
| active | crash-restart | `-> active` | default: no-op; startup reconcile recomputes status (server/app/app.go:509). [input Open; questions.md F] |
| offline | reconnect-commit | `refused(not-applicable)` | default: refuse (no maintenance was entered). [input Open; questions.md F] |
| offline | reconnect-abort | `refused(not-applicable)` | default: refuse (no maintenance was entered). [input Open; questions.md F] |
| offline | crash-restart | `-> offline` | environment event with no caller to refuse: no effect. Default: refuse (no maintenance was entered). [input Open; questions.md F] |
| error | reconnect-commit | `refused(not-applicable)` | default: refuse (no maintenance was entered). [input Open; questions.md F] |
| error | reconnect-abort | `refused(not-applicable)` | default: refuse (no maintenance was entered). [input Open; questions.md F] |
| error | crash-restart | `-> error` | environment event with no caller to refuse: no effect. Default: refuse (no maintenance was entered). [input Open; questions.md F] |
| active | timeout | `-> active` | column added (the input declares the event and has no column for it): no status expires |
| active | shutdown | `-> active` | column added (the input declares the event and has no column for it): no status is rolled back |
| active | external-fs-change | `-> active` | column added (the input declares the event and has no column for it): observed only by the next reconcile pass |
| offline | timeout | `-> offline` | column added (the input declares the event and has no column for it): no status expires |
| offline | shutdown | `-> offline` | column added (the input declares the event and has no column for it): no status is rolled back |
| offline | external-fs-change | `-> offline` | column added (the input declares the event and has no column for it): observed only by the next reconcile pass |
| error | timeout | `-> error` | column added (the input declares the event and has no column for it): no status expires |
| error | shutdown | `-> error` | column added (the input declares the event and has no column for it): no status is rolled back |
| error | external-fs-change | `-> error` | column added (the input declares the event and has no column for it): observed only by the next reconcile pass |
| maintenance | timeout | `-> maintenance` | column added (the input declares the event and has no column for it): no status expires; released by the reconciler when no command holds the lease (amendment 077) |
| maintenance | shutdown | `-> active ; -> offline ; -> error ; -> maintenance` | column added (the input declares the event and has no column for it): a cancelled reconnect restores the status it read on `Cleanup`; a withdrawn write leaves `maintenance` for the reconciler (amendment 253) |
| maintenance | external-fs-change | `-> maintenance` | column added (the input declares the event and has no column for it): observed only by the next reconcile pass |
