# asset-sidecar-entry

| | |
|---|---|
| Behaviour source | `migration/inputs/machines/asset-sidecar-entry.md` (old server at `44d47d07`): its Guards, Writers and Open sections stay the reference for what each transition checks and writes |
| Owner | `internal/sidecar` (the table is declared there with `table.New("asset-sidecar-entry", ...)`) |
| Kind | persisted |
| State lives in | asset_sidecar_entries |
| Only writer | `sidecar/store.Entries` |
| Serialized by | the catalog writer: every transition is one write transaction (DESIGN 6.1) |

## States

| State | Derivation | Initial? | Terminal? | Cite |
| --- | --- | --- | --- | --- |
| (none) | no instance exists (pseudo-state: the row or key is absent) | yes |  |  |
| current | row `path` = entry's path, `skip` NULL, `asset_id` = entry's asset, `revision >= outbox.revision` | no | no | Q:35-44,109-122 |
| stale | row exists and its `path` differs from the entry's (a rename left the old sidecar), or no `skip` and the asset differs or the revision is lower | no | no | Q:38-43 |
| skipped_name_too_long | `skip='sidecar_name_too_long'` at the entry's path: name over the portable limit; holds until the path changes, whatever the asset and revision (the drain tests the path only, DR:287) | no | no | MIG:257-258; server/internal/storage/assetsidecar/doc.go:18-22 |
| skipped_obstructed | `skip='sidecar_path_obstructed'` at the entry's path: a non-file holds the sidecar path; tried again on the asset's next drain | no | no | MIG:257-258 |

The derivation is a partition, in this order: (none); stale when the path differs; skipped_* by the `skip` value; current when the asset is the entry's and the revision is no lower than its outbox's; stale otherwise (amendment 442). A record is compared with the entry's binding when the state is read, not with what the drain read: a record written at the revision the drain read is already stale when a change moved the outbox revision, the path or the entry's asset since.

Initial: `(none)`.

## Events

| Event | Trigger | Cite |
| --- | --- | --- |
| E1 recorded_ok | Ack records the entry at the revision, path and asset the drain read, no skip. The outcome is the state the record has against the entry's binding afterwards (amendment 442). | DR:326-340; Q:79-100 |
| E2 recorded_skip | Ack records a typed skip, as E1. | DR:329-336; Q:79-100 |
| E3 outbox_revision_bumped | The asset's outbox revision rises (fact or entry trigger). No write to this row. | MIG:2181-2312 |
| E4 entry_path_changed | Entry path changes (rename/move). No direct write, except E5. | MIG:2282-2312 |
| E5 entry_rebound_to_unqueued_asset | Trigger deletes this row when the entry is bound to an asset with no outbox row. | MIG:2298-2301 |
| E6 entry_or_asset_deleted | Entry or asset row deleted (cascade). | MIG:254-255 |
| E7 older_revision_record | A late ack for an older revision arrives. | Q:79-100 |

## Table

Cell grammar: DESIGN.md section 5. Every cell is one or more outcomes (`-> state`, `refused(...)`) and a note after ` — `.

| State | E1 recorded_ok | E2 recorded_skip | E3 outbox_revision_bumped | E4 entry_path_changed | E5 entry_rebound_to_unqueued_asset | E6 entry_or_asset_deleted | E7 older_revision_record |
| --- | --- | --- | --- | --- | --- | --- | --- |
| (none) | -> current ; -> stale ; -> (none) — Q:85-92; stale when a change since the drain read the entry moved the outbox revision, the path or the entry's asset (amendment 442); (none) when the entry or the Asset was deleted since the drain read it: the INSERT selects nothing and nothing is recorded (Q:93-94; amendment 441) | -> skipped_name_too_long ; -> skipped_obstructed ; -> stale ; -> (none) — -> skipped_name_too_long or skipped_obstructed per the skip value Q:85-92; stale when the path changed since the drain read it (amendment 442); (none) as under E1 (Q:93-94; amendment 441) | -> (none) — resolved (undecided in the input): default: nothing to do. | -> (none) — resolved (undecided in the input): default: nothing to do. | -> (none) — resolved (undecided in the input): default: nothing to do. | -> (none) — resolved (undecided in the input): default: nothing to do. | -> current ; -> stale ; -> (none) — Q:85-92 (first insert has no revision to lose to); stale and (none) as under E1 (Q:93-94; amendments 441, 442) |
| current | -> current ; -> stale — (revision updated; `WHERE revision <= excluded.revision`) Q:95-100; stale as under (none) x E1 (amendment 442); current also when the Asset was deleted since the drain read it: the INSERT selects nothing and the record stays as it was (Q:93-94; amendment 442) | -> skipped_name_too_long ; -> skipped_obstructed ; -> stale ; -> current — -> skipped_* Q:95-100; stale when the path changed since the drain read it; current when the Asset was deleted since the drain read it: the INSERT selects nothing and the record stays as it was (Q:93-94; amendment 442) | -> stale — Q:38-41 | -> stale — Q:42-43 | -> (none) — MIG:2298-2301 | -> (none) — MIG:254-255 | refused(update skipped: stored revision is higher) — Q:99-100 |
| stale | -> current ; -> stale — Q:95-100; stale when the record is behind the entry's binding again (as under (none) x E1) or the Asset was deleted since the drain read it: the INSERT selects nothing and the record stays as it was (Q:93-94; amendment 442) | -> skipped_name_too_long ; -> skipped_obstructed ; -> stale — -> skipped_* Q:95-100; stale when the path changed since the drain read it or the Asset was deleted since the drain read it: the INSERT selects nothing and the record stays as it was (Q:93-94; amendment 442) | -> stale | -> stale | -> (none) — MIG:2298-2301 | -> (none) — MIG:254-255 | refused(stored revision higher) — Q:99-100 |
| skipped_name_too_long | -> current ; -> stale ; -> skipped_name_too_long — Q:95-100 (path changed to a representable name); stale as under (none) x E1; skipped_name_too_long when the Asset was deleted since the drain read it: the INSERT selects nothing and the record stays as it was (Q:93-94; amendment 442) | -> skipped_name_too_long ; -> skipped_obstructed ; -> stale — -> skipped_* Q:95-100; stale when the path changed since the drain read it; the same skip also when the Asset was deleted since the drain read it: the INSERT selects nothing and the record stays as it was (Q:93-94; amendment 442) | -> skipped_name_too_long — (holds until path changes; row still counts as not up to date when revision lower, so the drain re-evaluates) Q:38-41 | -> stale — Q:42-43 | -> (none) — MIG:2298-2301 | -> (none) — MIG:254-255 | refused(stored revision higher) — Q:99-100 |
| skipped_obstructed | -> current ; -> stale ; -> skipped_obstructed — Q:95-100; stale as under (none) x E1; skipped_obstructed when the Asset was deleted since the drain read it: the INSERT selects nothing and the record stays as it was (Q:93-94; amendment 442) | -> skipped_name_too_long ; -> skipped_obstructed ; -> stale — -> skipped_* Q:95-100; stale when the path changed since the drain read it; the same skip also when the Asset was deleted since the drain read it: the INSERT selects nothing and the record stays as it was (Q:93-94; amendment 442) | -> skipped_obstructed — (retried on next drain) Q:38-41 | -> stale — Q:42-43 | -> (none) — MIG:2298-2301 | -> (none) — MIG:254-255 | refused(stored revision higher) — Q:99-100 |

## Unreachable states

None.

## Resolved cells

| State | Event | Outcome | Decided by |
|---|---|---|---|
| (none) | E3 outbox_revision_bumped | `-> (none)` | default: nothing to do. [input Open; questions.md F] |
| (none) | E4 entry_path_changed | `-> (none)` | default: nothing to do. [input Open; questions.md F] |
| (none) | E5 entry_rebound_to_unqueued_asset | `-> (none)` | default: nothing to do. [input Open; questions.md F] |
| (none) | E6 entry_or_asset_deleted | `-> (none)` | default: nothing to do. [input Open; questions.md F] |
