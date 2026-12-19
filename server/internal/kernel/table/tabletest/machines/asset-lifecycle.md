# asset-lifecycle

| | |
|---|---|
| Behaviour source | `migration/inputs/machines/asset-lifecycle.md` (old server at `44d47d07`): its Guards, Writers and Open sections stay the reference for what each transition checks and writes |
| Owner | `internal/asset` (the table is declared there with `table.New("asset-lifecycle", ...)`) |
| Kind | persisted |
| State lives in | assets.lifecycle_state |
| Only writer | `asset/store.Assets` |
| Serialized by | the catalog writer: every transition is one write transaction (DESIGN 6.1) |

## States

| State | Meaning | Initial? | Terminal? | Cite |
| --- | --- | --- | --- | --- |
| (none) | pseudo-state: no Asset row yet | yes (pseudo) | no | server/internal/storage/scan/hash.go:223 |
| active | at least one of the Asset's entries is `present` or `pending_hash` | yes (column DEFAULT; every Asset insert starts here and a trigger corrects it when the first entry binds) | no | M:2024, M:35 |
| missing | no entry is present/pending_hash and at least one is `missing` | no | no | M:2025 |
| trashed | no entry is present/pending_hash/missing and at least one is `trashed` | no (an adopted trashed Asset is inserted as active and flipped by the entry-insert trigger in the same transaction) | no | M:2026, server/internal/storage/scan/lifecycle.go:251-254, :289-295 |
| (gone) | pseudo-state: the Asset row is gone; it exists only while it has an entry | no | yes (pseudo) | P:195-196, M:33-34, `asset_id ... ON DELETE RESTRICT` on entries at M:1169 |

Initial: `(none)`, `active`.

## State aliases

A state of the input matrix written here under the state grammar of DESIGN 5.1.

| Input state | State |
| --- | --- |
| (deleted) | (gone) |

## Events

| Event | Trigger (who/what raises it) | Cite |
| --- | --- | --- |
| L1 recompute_active | any entry insert/delete/state-or-asset_id update leaves the Asset with >=1 entry in `present` or `pending_hash` | M:2024 |
| L2 recompute_missing | after an entry write the Asset has no present/pending_hash entry and >=1 `missing` entry (e.g. walk marks sole copy missing; trash of one copy while another is missing) | M:2025 |
| L3 recompute_trashed | after an entry write the Asset has no present/pending_hash/missing entry and >=1 `trashed` entry (trash commit of last present copy; trash adoption) | M:2026 |
| L4 recompute_null | after an entry write the Asset has no entry, or only `unsupported` entries: the CASE yields NULL and `lifecycle_state <> NULL` is not true, so no row is updated | M:2023-2027 (CASE has no ELSE), comment M:2014-2016 |
| L5 asset_insert | `InsertOwnerContentAsset` by hash commit, adopt-trash, upload/import | server/internal/storage/scan/hash.go:223, server/internal/storage/scan/lifecycle.go:251, server/internal/catalog/repo/queries/content_assets.sql:15 |
| L6 asset_purged | `PurgeEntriesTx` / `PurgeRepositoryEntriesTx` delete the last entry of the Asset and then the Asset (the only way an Asset is deleted) | P:29-78, P:108-117, P:195-196 |
| L7 direct_write | application SQL setting the column | no such code; only the CHECK guards the value (M:36) |
| L8 restart_or_crash | process restart, crash, context cancel | no startup code recomputes or repairs the column; it is repaired only by the next entry write that fires a trigger |

## Table

Cell grammar: DESIGN.md section 5. Every cell is one or more outcomes (`-> state`, `refused(...)`) and a note after ` — `.

Cell notation: `-> X` = the state after the event; a self-transition `-> X` means the trigger's `WHERE lifecycle_state <> (computed)` excludes the row (no UPDATE, no side effects).

| State | L1 recompute_active | L2 recompute_missing | L3 recompute_trashed | L4 recompute_null |
| --- | --- | --- | --- | --- |
| (none) | refused(no Asset row; trigger UPDATE matches 0 rows) — M:2031-2040 | refused(same) — M:2031-2040 | refused(same) — M:2031-2040 | refused(same) — M:2031-2040 |
| active | -> active — (excluded by `<>`) M:2031-2040 | -> missing — M:2069-2095 (update trigger), M:2043-2067 (insert), M:2017-2041 (delete) | -> trashed — M:2069-2095, M:2043-2067, M:2017-2041 | -> active — (NULL comparison: no UPDATE) M:2017-2041 |
| missing | -> active — M:2069-2095, M:2043-2067, M:2017-2041 | -> missing — (excluded by `<>`) M:2031-2040 | -> trashed — M:2069-2095, M:2043-2067, M:2017-2041 | -> missing — (NULL comparison) M:2017-2041 |
| trashed | -> active — M:2069-2095, M:2043-2067, M:2017-2041 | -> missing — M:2069-2095, M:2043-2067, M:2017-2041 | -> trashed — (excluded by `<>`) M:2031-2040 | -> trashed — (NULL comparison) M:2017-2041 |
| (gone) | refused(no row) — M:2031-2040 | refused(no row) — M:2031-2040 | refused(no row) — M:2031-2040 | refused(no row) — M:2031-2040 |

| State | L5 asset_insert | L6 asset_purged | L7 direct_write | L8 restart_or_crash |
| --- | --- | --- | --- | --- |
| (none) | -> active — M:35 | refused(no row; `DELETE FROM assets WHERE asset_id IN ...` matches nothing) — P:195-196 | refused(no row) — M:15 | -> (none) — resolved (undecided in the input): default: persist the stored value and recompute on the next entry write; no startup repair exists. Consequence: a stale value (for example after restoring a catalog snapshot) is never corrected until an entry of the Asset changes. UNKNOWN: whether any backup/restore path rewrites the column (not searched; backup is another area). |
| active | refused(asset_id PRIMARY KEY, UNIQUE(owner_id, content_id)) — M:16, M:48 | -> (gone) — P:109-117, P:195-196 | refused(not-applicable) — resolved (undecided in the input): default: refuse; nothing but the CHECK prevents a direct UPDATE (comment at M:30-34 is the only enforcement). | -> active — resolved (undecided in the input): default: persist the stored value and recompute on the next entry write; no startup repair exists. Consequence: a stale value (for example after restoring a catalog snapshot) is never corrected until an entry of the Asset changes. UNKNOWN: whether any backup/restore path rewrites the column (not searched; backup is another area). |
| missing | refused(same PK/UNIQUE) — M:16, M:48 | -> (gone) — P:109-117, P:195-196 | refused(not-applicable) — resolved (undecided in the input): default: refuse; nothing but the CHECK prevents a direct UPDATE (comment at M:30-34 is the only enforcement). | -> missing — resolved (undecided in the input): default: persist the stored value and recompute on the next entry write; no startup repair exists. Consequence: a stale value (for example after restoring a catalog snapshot) is never corrected until an entry of the Asset changes. UNKNOWN: whether any backup/restore path rewrites the column (not searched; backup is another area). |
| trashed | refused(same PK/UNIQUE) — M:16, M:48 | -> (gone) — P:109-117, P:195-196 | refused(not-applicable) — resolved (undecided in the input): default: refuse; nothing but the CHECK prevents a direct UPDATE (comment at M:30-34 is the only enforcement). | -> trashed — resolved (undecided in the input): default: persist the stored value and recompute on the next entry write; no startup repair exists. Consequence: a stale value (for example after restoring a catalog snapshot) is never corrected until an entry of the Asset changes. UNKNOWN: whether any backup/restore path rewrites the column (not searched; backup is another area). |
| (gone) | -> active — (a new row may be inserted for the same content; new asset_id) H:223 | refused(no row) — P:195-196 | refused(no row) — M:15 | refused(no row) — M:15 |

## Unreachable states

None.

## Resolved cells

| State | Event | Outcome | Decided by |
|---|---|---|---|
| (none) | L8 restart_or_crash | `-> (none)` | default: persist the stored value and recompute on the next entry write; no startup repair exists. Consequence: a stale value (for example after restoring a catalog snapshot) is never corrected until an entry of the Asset changes. UNKNOWN: whether any backup/restore path rewrites the column (not searched; backup is another area). [input Open; questions.md F] |
| active | L7 direct_write | `refused(not-applicable)` | default: refuse; nothing but the CHECK prevents a direct UPDATE (comment at M:30-34 is the only enforcement). [input Open; questions.md F] |
| active | L8 restart_or_crash | `-> active` | default: persist the stored value and recompute on the next entry write; no startup repair exists. Consequence: a stale value (for example after restoring a catalog snapshot) is never corrected until an entry of the Asset changes. UNKNOWN: whether any backup/restore path rewrites the column (not searched; backup is another area). [input Open; questions.md F] |
| missing | L7 direct_write | `refused(not-applicable)` | default: refuse; nothing but the CHECK prevents a direct UPDATE (comment at M:30-34 is the only enforcement). [input Open; questions.md F] |
| missing | L8 restart_or_crash | `-> missing` | default: persist the stored value and recompute on the next entry write; no startup repair exists. Consequence: a stale value (for example after restoring a catalog snapshot) is never corrected until an entry of the Asset changes. UNKNOWN: whether any backup/restore path rewrites the column (not searched; backup is another area). [input Open; questions.md F] |
| trashed | L7 direct_write | `refused(not-applicable)` | default: refuse; nothing but the CHECK prevents a direct UPDATE (comment at M:30-34 is the only enforcement). [input Open; questions.md F] |
| trashed | L8 restart_or_crash | `-> trashed` | default: persist the stored value and recompute on the next entry write; no startup repair exists. Consequence: a stale value (for example after restoring a catalog snapshot) is never corrected until an entry of the Asset changes. UNKNOWN: whether any backup/restore path rewrites the column (not searched; backup is another area). [input Open; questions.md F] |
