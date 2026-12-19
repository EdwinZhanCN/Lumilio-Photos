# trash-retention

| | |
|---|---|
| Behaviour source | `migration/inputs/machines/trash-retention.md` (old server at `44d47d07`): its Guards, Writers and Open sections stay the reference for what each transition checks and writes |
| Owner | `internal/trash` (the table is declared there with `table.New("trash-retention", ...)`) |
| Kind | persisted |
| State lives in | trash_retention (per trashed entry; legacy repository_entries columns) |
| Only writer | `trash/store.Retention` |
| Serialized by | the catalog writer: every transition is one write transaction (DESIGN 6.1) |

## States

| State | Meaning | Initial? | Terminal? | Cite |
| --- | --- | --- | --- | --- |
| (none) | no trashed entry | yes (pseudo) | no | - |
| held | trashed entry with `trash_hold = 'inherited'`: the Trash adopted a file whose sidecar this catalog never wrote (a repository opened, copied or adopted into a new catalog, or a catalog restored from before the delete). Never expires automatically | yes (adoption) | no | M:1178-1183, L:198-200, T:rebuild.go:131-140 |
| retained | trashed, `trash_hold IS NULL`, `trashed_at >= now - retention` | yes (a user delete) | no | Q:335-348 |
| expired | trashed, `trash_hold IS NULL`, `trashed_at < now - retention`: eligible for the next expiry pass; not a stored value | no | no | Q:405-414 |
| (purged) | entry deleted (by expiry, delete-permanently or empty trash) | no | yes (pseudo) | T:purge.go:255-280 |

Initial: `(none)`, `held`, `retained`.

## Events

| Event | Trigger (who/what raises it) | Cite |
| --- | --- | --- |
| H1 trash_commit | a user delete (or its recovery) commits a file as trashed; `trashed_at` = the request time | L:41-83, Q:335-362, T:delete.go:306-331 |
| H2 adopt_inherited | `Rebuild` finds an info sidecar whose `trash_id` is unknown; the entry is inserted with the sidecar's `deleted_at` as `trashed_at` and `trash_hold = 'inherited'`; never for a `trash_id` a `running` trash journal names, read inside the adopt transaction (amendment 063) | L:209-316, T:rebuild.go:136-140, amendment 063 |
| H3 accept_retention | the user accepts ordinary retention for selected Assets or one repository's held files: `trash_hold = NULL`, `trashed_at = now` | T:hold.go:44-101, Q:434-460 |
| H4 cutoff_passes | wall clock advances so `trashed_at < now - retention` becomes true | Q:405-414 |
| H5 expire_pass | the maintenance loop (first at start, then every hour) lists expired unheld entries per active repository and purges them | T:purge.go:46-96, server/app/trash_maintenance.go:16, :42-52 |
| H6 restore | Restore commits the entry as present; clears `trash_id`, `trashed_at`, `trash_hold`; also when the trashed row is deleted because its path is taken (`repository-entry` C3) | Q:364-383, Q:385-390 |
| H7 purge_explicit | delete-permanently or empty trash removes the entry regardless of hold or age | Q:399-403, Q:501-506, T:purge.go:101-149, :284-330 |
| H8 restart | process restart; there is no timer state to restore; the first pass runs immediately | server/app/trash_maintenance.go:42 |
| H9 repository_removed | the storage command that removes a Repository deletes its entries (`repository-entry` D2); the retention row of each deleted entry goes with it by `trash_retention.entry_id REFERENCES repository_entries ON DELETE CASCADE`, declared in `trash/store`'s schema (DESIGN 6.3 rule A, `followers.tsv`; amendment 240). The old server had hold and `trashed_at` as columns of the entry row, deleted with it (amendment 064) | P:80-106, amendment 064 |

## Table

Cell grammar: DESIGN.md section 5. Every cell is one or more outcomes (`-> state`, `refused(...)`) and a note after ` — `.

| State | H1 trash_commit | H2 adopt_inherited | H3 accept_retention | H4 cutoff_passes |
| --- | --- | --- | --- | --- |
| (none) | -> retained ; -> expired — Q:335-348, L:46-52; `expired` when the request time is older than the retention at the commit: `trashed_at` is the request time (T:delete.go:84-85, :207), and recovery commits a journal later with the same `deleted_at` (T:recover.go:193), so a journal whose Repository stayed offline past the retention is committed `expired` (Q:405-414; amendment 500) | -> held ; refused(journal-running) — L:284-295, Q:350-362; refused when the adopt transaction reads the `running` rows of `trash_operations` and skips a record whose `trash_id` one of them names: that record is this catalog's own Delete or Restore, which recovery commits (amendment 063, remedy 1) | refused(no trashed entry; `WHERE state = 'trashed' AND trash_hold IS NOT NULL` matches nothing) — Q:434-445 | refused(no entry) — Q:405-414 |
| held | refused(not-applicable) — resolved (undecided in the input): default: refuse (an already trashed entry is never committed again; see repository-entry). | refused(a known `trash_id` is skipped) — L:218-224 | -> retained — (`trashed_at` := acceptance time) Q:434-445 | -> held — (the listing requires `trash_hold IS NULL`) Q:405-414 |
| retained | refused(not-applicable) — resolved (undecided in the input): default: refuse (an already trashed entry is never committed again; see repository-entry). | refused(a known `trash_id` is skipped) — L:218-224 | refused(`trash_hold IS NOT NULL` fails; 0 rows, no audit) — Q:434-445, T:hold.go:77-79 | -> expired — Q:405-414 |
| expired | refused(not-applicable) — resolved (undecided in the input): default: refuse (an already trashed entry is never committed again; see repository-entry). | refused(a known `trash_id` is skipped) — L:218-224 | refused(`trash_hold IS NOT NULL` fails) — Q:434-445 | -> expired |
| (purged) | refused(a new commit creates a new entry; this is (none) -> retained) — L:53-75 | refused(no row) — L:218-224 | refused(no row) — Q:434-445 | refused(no row) — Q:405-414 |

| State | H5 expire_pass | H6 restore | H7 purge_explicit | H8 restart | H9 repository_removed |
| --- | --- | --- | --- | --- | --- |
| (none) | refused(nothing listed) — Q:405-414 | refused(`ReasonNotTrashed`) — T:restore.go:86-91 | refused(`ReasonNotTrashed` for delete-permanently; empty trash finds nothing) — T:purge.go:122-127, :313-315 | -> (none) | -> (none) — (no retention row; nothing to delete) amendment 064 |
| held | -> held — (skipped: `trash_hold IS NULL` is required) Q:405-414 | -> (none) — Q:364-383 | -> (purged) — Q:399-403, Q:501-506, T:purge.go:137-148 | -> held | -> (purged) — (the retention row is deleted in the transaction that deletes the entry, `repository-entry` `trashed x D2`) P:80-106, amendment 064 |
| retained | -> retained — (not listed: `trashed_at >= cutoff`) Q:405-414 | -> (none) — Q:364-383 | -> (purged) — T:purge.go:137-148 | -> retained | -> (purged) — (the retention row is deleted in the transaction that deletes the entry, `repository-entry` `trashed x D2`) P:80-106, amendment 064 |
| expired | -> (purged) ; -> expired — (file unlinked, entry and orphaned Asset deleted) T:purge.go:66-95, :201-227; `expired` when the pass leaves it for the next one: its Repository is not `active` or cannot be opened, another action holds its claim, or the unlink or the purge failed (T:purge.go:42-45, :57-65, :74-82, :83-92) (amendment 253) | -> (none) — (wins if it claims the entry before the pass; the pass then skips it) T:restore.go:92-96, T:purge.go:74 | -> (purged) — T:purge.go:137-148 | -> (purged) ; -> expired — (the pass at start expires it, or leaves it as `H5` does) server/app/trash_maintenance.go:42, T:purge.go:46-96 (amendment 253) | -> (purged) — (the retention row is deleted in the transaction that deletes the entry, `repository-entry` `trashed x D2`) P:80-106, amendment 064 |
| (purged) | refused(no row) — T:purge.go:211 | refused(no row; `ReasonNotTrashed`) — T:restore.go:86-91 | refused(no row) — T:purge.go:122-127 | -> (purged) | -> (purged) — (no row) amendment 064 |

## Unreachable states

None.

## Resolved cells

| State | Event | Outcome | Decided by |
|---|---|---|---|
| held | H1 trash_commit | `refused(not-applicable)` | default: refuse (an already trashed entry is never committed again; see repository-entry). [input Open; questions.md F] |
| retained | H1 trash_commit | `refused(not-applicable)` | default: refuse (an already trashed entry is never committed again; see repository-entry). [input Open; questions.md F] |
| expired | H1 trash_commit | `refused(not-applicable)` | default: refuse (an already trashed entry is never committed again; see repository-entry). [input Open; questions.md F] |
