# asset-stack

| | |
|---|---|
| Behaviour source | `migration/inputs/machines/asset-stack.md` (old server at `44d47d07`): its Guards, Writers and Open sections stay the reference for what each transition checks and writes |
| Owner | `internal/stack` (the table is declared there with `table.New("asset-stack", ...)`) |
| Kind | persisted |
| State lives in | asset_stacks |
| Only writer | `stack/store.Stacks` |
| Serialized by | the catalog writer: every transition is one write transaction (DESIGN 6.1) |

## States

| State | Meaning | Initial? | Terminal? | Cite |
| --- | --- | --- | --- | --- |
| Absent | no stack row | yes | no | n/a |
| manual | `stack_kind='manual'`, created by a user selection of at least 2 media items | no | no | service.go:750-818 |
| burst | `stack_kind='burst'`, created by detection; `group_key` unique among bursts (partial unique index, migration:1968-1969) | no | no | service.go:671-748 |

Initial: `Absent`.

## Events

| Event | Trigger | Cite |
| --- | --- | --- |
| create-manual | POST /api/v1/assets/stacks | service.go:750; api/stacks/stacks.go:132-170 |
| detect-burst-new | auto-detect (HTTP detect, the analyze commit or the `stack-detection` repair; the pipeline's detection runs only when no asset of the Repository has a first metadata read outstanding, and a deferred one is a Repository request the repair pays, DESIGN 12, amendments 071, 462) finds a cluster with no existing burst stack for its `group_key` and enough members (3, or 2 when `group_key` starts with `exif:`) | service.go:671-748, 713-719 |
| detect-burst-extend | detect (as detect-burst-new, under the same condition for the pipeline, amendment 071) finds a cluster whose `group_key` already has a burst stack: new members appended | service.go:680-707 |
| remove-member | DELETE /api/v1/assets/{id}/stack | service.go:855-882 |
| normalize | `NormalizePresentationStack` after any membership change: drops out-of-scope members, dissolves if fewer than 2 remain, compacts positions, repairs cover | service.go:393-459 |
| structural-merge | detection merges media items (RAW+JPEG, live photo); memberships of the merged items are consolidated or kept | service.go:505-570, 1015-1028 |
| delete-stack | `DeleteStack` service method | service.go:884-903; UNKNOWN: no HTTP or pipeline caller found (grep of server/internal) |
| repository-delete | the repository-removal transaction: `stackstore.RehomeStacks`, called by `storage/compose.RemoveRepository` after the media items are re-homed and before the purge (amendment 304), re-homes a stack with a member in another Repository, then the cascade of `asset_stacks.repository_id` deletes the rest (followers.tsv; amendments 231, 253, 257) | migration:311; `storage/repo_manager.go:1086-1109` |
| member-purged | an Asset purge deletes a media item that was a member (the membership cascades): the follower `asset_stacks_follow_member_delete` of `stack/store` (AFTER DELETE ON asset_stack_members WHEN its media item no longer exists) deletes the stack left with fewer than two members (followers.tsv; amendments 231, 332) | lifecycle/purge.go:226-236 |
| restart (or timeout) | none | UNKNOWN: none found |

## Event aliases

A declared event, or an input column, that a column of the table decides under another name (DESIGN 5.1).

| Event | Decided by column |
| --- | --- |
| restart / timeout | restart |

## Table

Cell grammar: DESIGN.md section 5. Every cell is one or more outcomes (`-> state`, `refused(...)`) and a note after ` — `.

| State | create-manual | detect-burst-new | detect-burst-extend | remove-member | normalize (after a membership change) |
| --- | --- | --- | --- | --- | --- |
| Absent | -> manual ; refused(fewer than two assets, or assets that resolve to fewer than two media items: nothing is written; 400 for fewer than two ids, api/stacks/stacks.go:143-145, the service's plain error otherwise, service.go:751-753, 766-768, both before the transaction, service.go:776) — (INSERT, service.go:785-795) [G1]. The old code then runs `NormalizePresentationStack` in the same transaction (service.go:805): that is the event normalize, taken after this one from the state it left (DESIGN 5.2 item 7; amendments 441, 502) | -> burst — (INSERT, service.go:722-733) [G2]. The old code then runs `NormalizePresentationStack` in the same transaction (service.go:739): that is the event normalize, taken after this one from the state it left (DESIGN 5.2 item 7; amendments 441, 502) | refused(no burst stack for the key; falls to new, service.go:709-711) | refused(no membership: returns nil, service.go:856-858) | refused(`GetStackScope` no rows -> nil, service.go:394-396) |
| manual | refused(new row; a member already stacked -> `ErrAssetAlreadyStacked` -> 409, service.go:771-774; api/stacks/stacks.go:163-165) | -> manual — resolved (undecided in the input): detection never touches members of a manual stack | refused(only burst stacks match the key) | -> manual — member removed (service.go:869). The old code then runs `NormalizePresentationStack` in the same transaction (service.go:872): that is the event normalize, taken after this one from the state it left; a stack left with fewer than two members is dissolved there (service.go:418-428) (DESIGN 5.2 item 7; amendments 441, 502) | -> manual ; -> Absent — Absent when fewer than two members are kept (service.go:418-428); manual otherwise: out-of-scope members detached, positions compacted, the cover repaired (service.go:393-459; amendment 441) |
| burst | refused(same, member already stacked) | refused(`group_key` unique index, migration:1968-1969; the existing stack is extended instead) | -> burst — (members added, service.go:683-698). The old code then runs `NormalizePresentationStack` in the same transaction (service.go:694): that is the event normalize, taken after this one from the state it left (DESIGN 5.2 item 7; amendment 441) | -> burst — member removed (service.go:869). The old code then runs `NormalizePresentationStack` in the same transaction (service.go:872): that is the event normalize, taken after this one from the state it left; a stack left with fewer than two members is dissolved there (service.go:418-428) (DESIGN 5.2 item 7; amendments 441, 502) | -> burst ; -> Absent — as manual (service.go:393-459; amendment 441) |

| State | structural-merge | delete-stack | repository-delete |
| --- | --- | --- | --- |
| Absent | -> Absent | refused(owner lookup `sql.ErrNoRows`, service.go:885-888) | -> Absent |
| manual | -> manual ; -> Absent — `manual`: single shared membership kept (service.go:517-536), or unchanged when members span stacks (`len(memberships) > 1` returns, service.go:513-515); `Absent`: a live-photo merge deletes the video media item, its membership cascades (migration:302), and `NormalizePresentationStack` dissolves a stack left with fewer than two members (service.go:1017-1026, 418-428; amendment 332) | -> Absent — (service.go:894-897) | -> manual ; -> Absent — `manual` when a member's media item lives in another Repository: `stackstore.RehomeStacks` (amendment 304) re-homes the stack there before the Repository row is deleted (`storage/repo_manager.go:1084-1109`; DESIGN 6.3 rule A, amendments 231, 257); `Absent` otherwise, by the cascade of `asset_stacks.repository_id` (migration:311) (amendment 253; was `-> Absent` only). Its order is the composition's: `storage/compose.RemoveRepository` calls `assetstore.RehomeMediaItems` first and `stackstore.RehomeStacks` second, the legacy order (repo_manager.go:1053-1083 then 1084-1109; amendment 304), so "another Repository" is read after the media items moved (amendment 332) |
| burst | -> burst ; -> Absent — (same as manual: kept, or dissolved by the live-photo merge's normalize, service.go:1017-1026, 418-428; amendment 332) | -> Absent | -> burst ; -> Absent — `burst` when a member's media item lives in another Repository: `stackstore.RehomeStacks` (amendment 304) re-homes the stack there before the Repository row is deleted (`storage/repo_manager.go:1084-1109`; DESIGN 6.3 rule A, amendments 231, 257); `Absent` otherwise, by the cascade of `asset_stacks.repository_id` (migration:311) (amendment 253; was `-> Absent` only). Its order is the composition's: `storage/compose.RemoveRepository` calls `assetstore.RehomeMediaItems` first and `stackstore.RehomeStacks` second, the legacy order (repo_manager.go:1053-1083 then 1084-1109; amendment 304), so "another Repository" is read after the media items moved (amendment 332) |

| State | member-purged |
| --- | --- |
| Absent | -> Absent — (no stack; the follower deletes nothing) |
| manual | -> manual ; -> Absent — `Absent` when fewer than two members remain (purge.go:226-236); `manual` otherwise (amendment 332) |
| burst | -> burst ; -> Absent — as manual (purge.go:226-236; amendment 332) |

| State | restart (or timeout) |
| --- | --- |
| Absent | -> Absent — resolved (undecided in the input): environment event with no caller to refuse: no effect. Default: refuse |
| manual | -> manual — resolved (undecided in the input): environment event with no caller to refuse: no effect. Default: refuse |
| burst | -> burst — resolved (undecided in the input): environment event with no caller to refuse: no effect. Default: refuse |

## Unreachable states

None.

## Resolved cells

| State | Event | Outcome | Decided by |
|---|---|---|---|
| manual | detect-burst-new | `-> manual` | detection never touches members of a manual stack [input Open; questions.md F] |
| Absent | restart | `-> Absent` | environment event with no caller to refuse: no effect. Default: refuse [questions.md F: no line of the input decides the pair, so refuse] |
| manual | restart | `-> manual` | environment event with no caller to refuse: no effect. Default: refuse [questions.md F: no line of the input decides the pair, so refuse] |
| burst | restart | `-> burst` | environment event with no caller to refuse: no effect. Default: refuse [questions.md F: no line of the input decides the pair, so refuse] |
