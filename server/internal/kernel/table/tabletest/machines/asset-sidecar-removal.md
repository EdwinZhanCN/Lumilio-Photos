# asset-sidecar-removal

| | |
|---|---|
| Behaviour source | `migration/inputs/machines/asset-sidecar-removal.md` (old server at `44d47d07`): its Guards, Writers and Open sections stay the reference for what each transition checks and writes |
| Owner | `internal/sidecar` (the table is declared there with `table.New("asset-sidecar-removal", ...)`) |
| Kind | persisted |
| State lives in | asset_sidecar_removals |
| Only writer | `sidecar/store.Removals` |
| Serialized by | the catalog writer: every transition is one write transaction (DESIGN 6.1) |

## States

| State | Derivation | Initial? | Terminal? | Cite |
| --- | --- | --- | --- | --- |
| (none) | no instance exists (pseudo-state: the row or key is absent) | yes |  |  |
| queued | row exists, repository `active`, `retry_after` NULL or past | yes | no | Q:162-179 |
| deferred | row exists, repository `active`, `retry_after` in the future (busy 5s, failure 60s) | no | no | DR:24-30; Q:213-218 |
| parked | row exists but repository is not `active`, whatever `retry_after`; not listed | no | no | Q:174-175 |

The derivation is a partition, in this order: (none), parked, deferred, queued (amendment 442). `retry_after` is a field of a parked row, not its state: it decides between queued and deferred when the repository is active again (E6).

Initial: `(none)`, `queued`.

## Events

| Event | Trigger | Cite |
| --- | --- | --- |
| E1 entry_deleted | BEFORE DELETE on a bound file entry (purge, move, remove missing): inserts removals at the entry's path and at the path last published; sets `entry_id` NULL, `updated_at` now, `retry_after` NULL. | MIG:2315-2333 |
| E2 entry_rebound_to_unqueued_asset | AFTER UPDATE of path/state/asset/content on an entry whose published record names another asset and the new asset has no outbox row: inserts removal at the old published path with `entry_id`. | MIG:2282-2312 |
| E3 drain_removed_or_owned | Drain removed the file, or found another entry holds the path, or the removal is superseded; `CompleteAssetSidecarRemoval` deletes the row. | RM:150-167; Q:205-211 |
| E4 drain_defer | Repository busy (5s) or failing (60s); `DeferAssetSidecarRemoval`. | RM:75-102,153-158; Q:213-218 |
| E5 retry_elapsed | Wall clock passes `retry_after`. | Q:176 |
| E6 repository_inactive_or_active | Repository reachability changes. | Q:174-175 |
| E7 repository_removed | Repository row deleted (cascade). | MIG:293 |
| E8 restart | Process restart; scheduler asks `Due`. | SC:384-390 |

## Event aliases

A declared event, or an input column, that a column of the table decides under another name (DESIGN 5.1).

| Event | Decided by column |
| --- | --- |
| E2 entry_rebound | E2 entry_rebound_to_unqueued_asset |

## Table

Cell grammar: DESIGN.md section 5. Every cell is one or more outcomes (`-> state`, `refused(...)`) and a note after ` — `.

| State | E1 entry_deleted | E2 entry_rebound_to_unqueued_asset | E3 drain_removed_or_owned | E4 drain_defer |
| --- | --- | --- | --- | --- |
| (none) | -> queued ; -> parked — MIG:2319-2330; parked when the entry's repository is not active (the derivation; amendment 442) | -> queued ; -> parked — MIG:2288-2296; parked as under E1 (amendment 442) | refused(DELETE matches no row) — Q:205-211 | refused(UPDATE matches no row) — Q:213-218 |
| queued | -> queued — (`updated_at` refreshed, `entry_id` NULL, `retry_after` NULL) MIG:2326-2330 | -> queued — (`entry_id`, `updated_at` refreshed) MIG:2294-2298 | -> (none) ; -> queued — (none) when the row's `updated_at` equals the one the drain read; queued when the path was queued again since the read (E1 or E2 moved `updated_at`): the DELETE matches nothing Q:205-211 (amendment 441) | -> deferred ; -> queued — deferred under the same `updated_at` fence; queued when the path was queued again since the read: the UPDATE matches nothing Q:213-218 (amendment 441) |
| deferred | -> queued — (`retry_after` cleared) MIG:2326-2330 | -> queued — MIG:2294-2298 | -> (none) — Q:205-211 | -> deferred — (new `retry_after`) Q:213-218 |
| parked | -> parked — (row refreshed) MIG:2326-2330 | -> parked — MIG:2294-2298 | -> (none) ; -> parked — `CompleteAssetSidecarRemoval` is fenced by `updated_at` only, not by reachability (Q:205-211): a removal the drain read while the repository was active, finished, and whose repository left active before the acknowledgement is forgotten; parked when the fence misses (amendment 442) | -> parked — `DeferAssetSidecarRemoval` has no reachability guard (Q:213-218): under the `updated_at` fence it writes `retry_after`, a field of a parked row (the derivation), so the row stays parked and is deferred or queued when the repository is active again (E6); parked also when the fence misses and nothing is written (amendment 442) |

| State | E5 retry_elapsed | E6 repository_inactive_or_active | E7 repository_removed | E8 restart |
| --- | --- | --- | --- | --- |
| (none) | -> (none) — resolved (undecided in the input): default: nothing to do. | refused(not-applicable) — resolved (undecided in the input): default: refuse | -> (none) — resolved (undecided in the input): environment event with no caller to refuse: no effect. Default: refuse | -> (none) — resolved (undecided in the input): default: nothing to do. |
| queued | -> queued — resolved (undecided in the input): default: nothing to do. | -> parked — Q:174-175 | -> (none) — MIG:293 | -> queued — SC:384-390 |
| deferred | -> queued — Q:176 | -> parked — Q:174-175 | -> (none) — MIG:293 | -> deferred |
| parked | -> parked — resolved (undecided in the input): default: nothing to do. | -> queued ; -> deferred ; -> parked — queued, or deferred while `retry_after` is still in the future, when the repository is active again (Q:174-176); parked when it moves between states that are not active (offline, identity_error, maintenance; repository-reachability), which the derivation reads as parked (amendment 493) | -> (none) — MIG:293 | -> parked |

## Unreachable states

None.

## Resolved cells

| State | Event | Outcome | Decided by |
|---|---|---|---|
| (none) | E5 retry_elapsed | `-> (none)` | default: nothing to do. [input Open; questions.md F] |
| (none) | E6 repository_inactive_or_active | `refused(not-applicable)` | default: refuse [questions.md F: no line of the input decides the pair, so refuse] |
| (none) | E7 repository_removed | `-> (none)` | environment event with no caller to refuse: no effect. Default: refuse [questions.md F: no line of the input decides the pair, so refuse] |
| (none) | E8 restart | `-> (none)` | default: nothing to do. [input Open; questions.md F] |
| queued | E5 retry_elapsed | `-> queued` | default: nothing to do. [input Open; questions.md F] |
| parked | E5 retry_elapsed | `-> parked` | default: nothing to do. [input Open; questions.md F] |
