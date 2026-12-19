# asset-sidecar-outbox

| | |
|---|---|
| Behaviour source | `migration/inputs/machines/asset-sidecar-outbox.md` (old server at `44d47d07`): its Guards, Writers and Open sections stay the reference for what each transition checks and writes |
| Owner | `internal/sidecar` (the table is declared there with `table.New("asset-sidecar-outbox", ...)`) |
| Kind | persisted |
| State lives in | asset_sidecar_outbox |
| Only writer | `sidecar/store.Outbox` |
| Serialized by | the catalog writer: every transition is one write transaction (DESIGN 6.1) |

## States

| State | Derivation | Initial? | Terminal? | Cite |
| --- | --- | --- | --- | --- |
| (none) | no instance exists (pseudo-state: the row or key is absent) | yes |  |  |
| due | `applied_revision < revision`, `retry_after` NULL or past, and not waiting: (a) the asset has no present/missing file entry at all, (b) an entry of the asset in an active repository is not up to date, or (c) every present/missing file entry is up to date (the drain's records, or an entry's delete, left none behind; not yet acknowledged). `Outbox.Due`, the drain's selection, lists (a) and (b) only, as `ListDueAssetSidecarFacts` does (Q:5-52): a row due by (c) is published by the acknowledgement that follows the batch's records in the same transaction (E3), else it stays until its next change (amendment 442). | yes (first INSERT: revision 1, applied 0) | no | Q:5-52,102-124; MIG:278-280 |
| deferred | `applied_revision < revision` and `retry_after` in the future (repository busy 5s, or failed 1min), whatever the entries. | no | no | DR:24-30; Q:126-133 |
| waiting | `applied_revision < revision`, retry passed, at least one present/missing file entry is not up to date, and every such entry sits in a repository that is not `active`; not listed, no pass. | no | no | Q:5-9,23-45 |
| published | `applied_revision = revision`. The row is kept. | no | no (any later change re-queues it) | Q:102-124 |

An entry is *up to date* when its record names the Asset at a revision no lower than the outbox's and at the entry's current path (a typed skip counts), as `ListDueAssetSidecarFacts` and `AcknowledgeAssetSidecarOutbox` test it (Q:39-44,117-123). The four derivations with a row are a partition, in this order: published, deferred, waiting, due (amendment 442). The state is derived from facts other machines change too (an entry recorded by `asset-sidecar-entry` E1/E2, an entry deleted, trashed or bound to another Asset): those change no outbox column and take no event here; the next event of this table is decided from the state derived at that moment of its transaction (DESIGN 5.2 item 7).

Initial: `(none)`, `due`.

## Events

| Event | Trigger | Cite |
| --- | --- | --- |
| E1 fact_changed | `assets.rating` or `assets.liked` updated to a different value (trigger `asset_sidecar_facts_update`); user tag inserted, deleted (if asset exists), updated, or renamed (triggers `asset_sidecar_user_tag_*`, `asset_sidecar_tag_rename`). Upsert: revision+1, `updated_at` = now, `retry_after` NULL. | MIG:2181-2256 |
| E2 entry_rebound | A file entry with an asset in state present/missing is inserted or its path/state/asset/content changes (triggers `asset_sidecar_entry_insert`, `asset_sidecar_entry_update`). Only UPDATEs an existing row: revision+1, `restored_revision` follows revision, `updated_at` and `retry_after` untouched. | MIG:2266-2312 |
| E3 drain_ack | Drain pass wrote every entry; coordinator runs `AcknowledgeAssetSidecarOutbox`, after the batch's records of the Asset's entries in the same transaction, so the cell is the state those records left (amendment 442). | DR:326-358; Q:102-124; CH:554-556 |
| E4 drain_defer | Drain met a busy (5s) or failing (60s) repository; coordinator runs `DeferAssetSidecarOutbox`. | DR:24-30,344-351; Q:126-133 |
| E5 retry_elapsed | Wall clock passes `retry_after`; no write. | Q:22 |
| E6 restore_from_sidecar | Scan binds an entry to an asset whose facts are restored from the entry's sidecar; the facts update fires E1, then `MarkAssetSidecarRestored` overwrites `updated_at` with the sidecar's time and sets `restored_revision = revision`. | Q:153-160 |
| E7 requeue_catalog_wins | Scan finds the catalog's facts win over an entry's sidecar; `RequeueAssetSidecar` bumps revision. | Q:220-229 |
| E8 asset_purged | Asset row deleted (cascade). | MIG:274 |
| E9 repository_leaves_active | A repository the asset's entries sit in stops being `active`, or becomes active again. | Q:23-45 |
| E10 restart | Process restart; no startup write, the scheduler asks `Due`. | SC:384-390 |

## Table

Cell grammar: DESIGN.md section 5. Every cell is one or more outcomes (`-> state`, `refused(...)`) and a note after ` — `.

| State | E1 fact_changed | E2 entry_rebound | E3 drain_ack | E4 drain_defer | E5 retry_elapsed |
| --- | --- | --- | --- | --- | --- |
| (none) | -> due ; -> waiting — MIG:2185-2190 (INSERT revision 1); waiting when the Asset has present/missing file entries and all sit in repositories that are not active (the derivation; amendment 442) | -> (none) — (trigger UPDATE matches no row; "An Asset never queued has no facts to publish", MIG:2260-2261,2270-2277) | refused(no row; acknowledge UPDATE matches 0) — Q:102-124 | refused(no row; UPDATE matches 0) — Q:126-133 | -> (none) — resolved (undecided in the input): default: nothing to do. |
| due | -> due ; -> waiting — (revision+1, `retry_after` NULL) MIG:2185-2190; every record is then behind the revision: due when the Asset has no entry or one in an active repository, else waiting (amendment 442) | -> due ; -> waiting — (revision+1) MIG:2270-2277; due or waiting as under E1 (amendment 442) | -> published ; -> due — only if revision equals the batch revision and every present/missing entry holds it at its current path (due (a), or (c) after the batch's records), else stays due Q:102-124; amendments 156, 442 | -> deferred ; -> due — deferred while `revision` matches the batch's and `applied<revision` (Q:126-133); due when a change written since the drain read the Asset moved `revision`: the UPDATE matches nothing and the row is due at once (Q:126-128; amendment 441) | -> due — resolved (undecided in the input): default: nothing to do (E5 only matters for deferred). |
| deferred | -> due ; -> waiting — (revision+1, `retry_after` NULL: "a new change clears it") MIG:2185-2190; due or waiting as under due x E1 (amendment 442) | -> deferred — (revision+1; `retry_after` kept) MIG:2270-2277 | -> published ; -> deferred — (ack clears `retry_after`) Q:104-107; deferred when the statement matches nothing: the revision is not the batch's (an entry change bumps it and keeps `retry_after`, MIG:2302-2308) or an entry is not up to date (Q:107-124; amendment 442) | -> deferred — (new `retry_after`) Q:126-133 | -> due ; -> waiting — Q:22; the row is derived again once `retry_after` has passed: waiting when every entry behind sits in a repository that is not active (amendment 442) |
| waiting | -> due ; -> waiting — if some entry's repository is active else waiting MIG:2185-2190; Q:23-45; amendment 156 | -> due ; -> waiting — (revision+1) MIG:2270-2277; due when the changed entry, or another now behind the revision, sits in an active repository (amendment 442) | -> waiting — the statement matches nothing: an entry in a repository that is not active is not up to date (Q:117-123). A batch meets a waiting row: the drain read it due, wrote the entries of active repositories and skipped the others (DR:180-182), so its records leave it waiting; or a repository left active during the pass (amendment 442) | -> deferred ; -> waiting — `DeferAssetSidecarOutbox` has no reachability guard (Q:126-133): deferred while the revision is the batch's, waiting when a change moved it (amendment 442) | -> waiting — resolved (undecided in the input): default: nothing to do (E5 only matters for deferred). |
| published | -> due ; -> waiting — (revision+1; applied stays) MIG:2185-2190; due or waiting as under due x E1 (amendment 442) | -> due ; -> waiting — (revision+1) MIG:2270-2277; amendment 442 | refused(`applied_revision < revision` false: 0 rows) — Q:114 | refused(`applied_revision < revision` false: 0 rows) — Q:131 | -> published — resolved (undecided in the input): default: nothing to do (E5 only matters for deferred). |

| State | E6 restore_from_sidecar | E7 requeue_catalog_wins | E8 asset_purged | E9 repository_leaves_active | E10 restart |
| --- | --- | --- | --- | --- | --- |
| (none) | -> (none) — `MarkAssetSidecarRestored` matches no row (Q:153-160). The facts update of a restore fires E1 first, its own column (DESIGN 5.2 item 7), so a restore of an Asset never queued reaches E6 from the state E1 left; (none) is left only when the facts did not change (amendment 442) | refused(UPDATE matches no row) — Q:220-229 | -> (none) — resolved (undecided in the input): default: nothing to do. | -> (none) — resolved (undecided in the input): default: nothing to do. | -> (none) — resolved (undecided in the input): default: nothing to do. |
| due | -> due — (`updated_at` set to sidecar time, `restored_revision`=revision) Q:153-160 | -> due ; -> waiting — (revision+1) Q:220-229; due or waiting as under due x E1 (amendment 442) | -> (none) — MIG:274 | -> waiting ; -> due — if no entry repository is active Q:23-45; else stays due (amendment 156) | -> due — SC:384-390 |
| deferred | -> deferred — Q:153-160 | -> deferred — (revision+1, `retry_after` kept) Q:220-229 | -> (none) — MIG:274 | -> deferred — `retry_after` is still in the future; the row is derived again at E5 (Q:22-45; amendment 442) | -> deferred — (`retry_after` is persisted) Q:22 |
| waiting | -> waiting — Q:153-160 | -> due ; -> waiting — (revision+1) Q:220-229; due when an entry now behind the revision sits in an active repository (amendment 442) | -> (none) — MIG:274 | -> due ; -> waiting — when a repository becomes active Q:23-45; else stays waiting: another repository left active, or none of its entries' repositories came back (amendment 156) | -> waiting |
| published | -> due ; -> waiting — accepted open item (questions.md E46): a restore re-queues the row (revision+1; the old MarkAssetSidecarRestored, Q:153-160, left it published). This cell is only reachable if the facts did not change. Every record is then behind the revision: due or waiting as under due x E1 (amendments 442, 493) | -> due ; -> waiting — (revision+1) Q:220-229; amendment 442 | -> (none) — MIG:274 | -> published | -> published |

## Unreachable states

None.

## Resolved cells

| State | Event | Outcome | Decided by |
|---|---|---|---|
| (none) | E5 retry_elapsed | `-> (none)` | default: nothing to do. [input Open; questions.md F] |
| due | E5 retry_elapsed | `-> due` | default: nothing to do (E5 only matters for deferred). [input Open; questions.md F] |
| waiting | E5 retry_elapsed | `-> waiting` | default: nothing to do (E5 only matters for deferred). [input Open; questions.md F] |
| published | E5 retry_elapsed | `-> published` | default: nothing to do (E5 only matters for deferred). [input Open; questions.md F] |
| (none) | E8 asset_purged | `-> (none)` | default: nothing to do. [input Open; questions.md F] |
| (none) | E9 repository_leaves_active | `-> (none)` | default: nothing to do. [input Open; questions.md F] |
| (none) | E10 restart | `-> (none)` | default: nothing to do. [input Open; questions.md F] |
| published | E6 restore_from_sidecar | `-> due ; -> waiting` | accepted open item (questions.md E, migration/QUESTIONS.md): treat as due |
