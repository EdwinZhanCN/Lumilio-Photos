# duplicate-group

| | |
|---|---|
| Behaviour source | `migration/inputs/machines/duplicate-group.md` (old server at `44d47d07`): its Guards, Writers and Open sections stay the reference for what each transition checks and writes |
| Owner | `internal/duplicate` (the table is declared there with `table.New("duplicate-group", ...)`) |
| Kind | persisted |
| State lives in | duplicate_groups |
| Only writer | `duplicate/store.Groups` |
| Serialized by | the catalog writer: every transition is one write transaction (DESIGN 6.1) |

## States

| State | Meaning | Initial? | Terminal? | Cite |
| --- | --- | --- | --- | --- |
| Absent | no row | yes | no | n/a |
| pending | detected, awaiting user decision | yes (only inserted value) | no | server/internal/duplicates/service.go:447-460 (`'pending'`) |
| merged | keeper chosen, others trashed, metadata merged; `keeper_asset_id`, `resolved_at` and `merge_changes` set | no | no | server/internal/catalog/repo/queries/duplicates.sql:160-166 |
| dismissed | user dismissed; `resolved_at` set | no | yes | duplicates.sql:168-173 |

Initial: `Absent`, `pending`.

## Events

| Event | Trigger | Cite |
| --- | --- | --- |
| detect | POST /api/v1/duplicates/detect (admin) per repository | service.go:274; api/duplicates/duplicates.go:192 |
| merge | POST .../groups/{id}/merge: owner-scoped read, then the member checks, the Delete of the duplicates (DESIGN 8.2), then one write transaction that decides again (questions.md E89). A zero group id or keeper id is refused `ErrDuplicateKeeperInvalid` (400) before the read, from the request alone: no outcome (service.go:802-804; amendments 509, 524) | service.go:801-978; api:219 |
| dismiss | POST .../groups/{id}/dismiss | service.go:980; api:289 |
| undo | POST .../groups/{id}/undo: owner-scoped read, the Restore of the members the merge trashed, then one write transaction that decides again and takes `merge_changes` back from the keeper | internal/duplicate/undo.go |
| repository-delete (or owner delete) | FK ON DELETE CASCADE | migration:469-471 |
| restart (or timeout, cancel) | none; no startup recovery, no expiry | UNKNOWN: none found |

## Event aliases

A declared event, or an input column, that a column of the table decides under another name (DESIGN 5.1).

| Event | Decided by column |
| --- | --- |
| restart / timeout / cancel | restart |
| restart / timeout | restart |

## Table

Cell grammar: DESIGN.md section 5. Every cell is one or more outcomes (`-> state`, `refused(...)`) and a note after ` — `.

| State | detect | merge | dismiss | undo |
| --- | --- | --- | --- | --- |
| Absent | -> pending — (bulk INSERT, service.go:445-460) | refused(ErrDuplicateGroupNotFound -> 404, service.go:807-816; api:257-262 area `StatusNotFound`) ; refused(ErrDuplicateGroupAlreadyResolved -> 409: the merge's write transaction finds no row for a group its first read saw pending, a detection having replaced it after the Delete; questions.md E89) — in this order; a group of another owner is outside the caller's scope and reads as no row (service.go:814-816); after the second refusal the duplicates stay in the trash (questions.md E90); the old Mark matched no row and answered 200 (duplicates.sql:160-166) (amendment 524) | refused(ErrDuplicateGroupNotFound -> 404, service.go:982-987) — a group of another owner is outside the caller's scope and reads as no row (service.go:989-991; amendment 524) | refused(ErrDuplicateGroupNotFound -> 404: no row the caller's scope sees) |
| pending | -> Absent — for this row (DELETE pending by repository, service.go:335 and :441; a new row with a new group_id may be inserted) | refused(ErrDuplicateKeeperInvalid -> 400: the keeper is not a member of the group, service.go:831-833) ; refused(ErrDuplicateKeeperInvalid -> 400: a named duplicate is the keeper or not a member, service.go:846-853) ; refused(ErrDuplicateKeeperInvalid -> 400: no duplicate left to trash, service.go:855-857) ; refused(ErrNoTrash: no Delete registered, internal error 500, service.go:869-871; DESIGN 8.2, amendment 473) ; refused(ErrDuplicateKeeperInvalid -> 400: the keeper is not an active Asset, service.go:872-877) ; refused(the Delete refuses the duplicates: its refusal answered as the trash answers it, service.go:880-882; api:263-264, 354-370) ; refused(the merge's write fails after the Delete: the keeper is no longer active or a duplicate's row is gone, internal error 500, service.go:893-896, 1035-1037) ; -> merged — in this order; nothing is trashed or merged before the Delete's refusal (INV-36); after the last refusal the duplicates stay in the trash and the group stays pending (questions.md E90); -> merged by MarkDuplicateGroupMerged, service.go:955 [G1][G2] (amendment 524) | -> dismissed — (service.go:995) [G1] | refused(ErrNotMerged -> 409) |
| merged | -> merged — (row preserved, duplicates.sql:56-61; re-detection can create a new pending group over the same assets) | refused(ErrDuplicateGroupAlreadyResolved -> 409, service.go:817-819) | refused(ErrDuplicateGroupAlreadyResolved -> 409, service.go:992-994) | refused(ErrUndoGone -> 409: a member was purged or the keeper is not active) ; refused(ErrSuperseded -> 409: a later merge of a member stands) ; refused(ErrNoTrash: no Restore registered, internal error 500) ; refused(the Restore refuses the duplicates: its refusal answered as the trash answers it) ; -> pending — in this order; a refusal changes nothing, but for the first two made again in the write after the Restore, when the duplicates are back and the group stays merged; the pending groups that share a member go with the same transaction, as a detection replaces them |
| dismissed | -> dismissed — (row preserved; no suppression: re-detection may create a new pending group) | refused(ErrDuplicateGroupAlreadyResolved -> 409, service.go:817-819) | refused(ErrDuplicateGroupAlreadyResolved -> 409, service.go:992-994) | refused(ErrNotMerged -> 409) |

| State | restart (or timeout) |
| --- | --- |
| Absent | -> Absent — resolved (undecided in the input): default: no change. |
| pending | -> pending — resolved (undecided in the input): environment event with no caller to refuse: no effect. Default: refuse |
| merged | -> merged — resolved (undecided in the input): environment event with no caller to refuse: no effect. Default: refuse |
| dismissed | -> dismissed — resolved (undecided in the input): environment event with no caller to refuse: no effect. Default: refuse |

Added columns: events the input declares without a matrix column.

| State | repository-delete (or owner delete) |
| --- | --- |
| Absent | -> (deleted) — added column: the row goes with its repository or owner |
| pending | -> (deleted) — added column: the row goes with its repository or owner |
| merged | -> (deleted) — added column: the row goes with its repository or owner |
| dismissed | -> (deleted) — added column: the row goes with its repository or owner |

## Unreachable states

None.

## Resolved cells

| State | Event | Outcome | Decided by |
|---|---|---|---|
| Absent | restart | `-> Absent` | default: no change. [input Open; questions.md F] |
| pending | restart | `-> pending` | environment event with no caller to refuse: no effect. Default: refuse [questions.md F: no line of the input decides the pair, so refuse] |
| merged | restart | `-> merged` | environment event with no caller to refuse: no effect. Default: refuse [questions.md F: no line of the input decides the pair, so refuse] |
| dismissed | restart | `-> dismissed` | environment event with no caller to refuse: no effect. Default: refuse [questions.md F: no line of the input decides the pair, so refuse] |
| Absent | repository-delete | `-> (deleted)` | column added (the input declares the event and has no column for it): the row goes with its repository or owner |
| pending | repository-delete | `-> (deleted)` | column added (the input declares the event and has no column for it): the row goes with its repository or owner |
| merged | repository-delete | `-> (deleted)` | column added (the input declares the event and has no column for it): the row goes with its repository or owner |
| dismissed | repository-delete | `-> (deleted)` | column added (the input declares the event and has no column for it): the row goes with its repository or owner |
