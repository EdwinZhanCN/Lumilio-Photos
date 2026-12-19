# face-cluster-membership

| | |
|---|---|
| Behaviour source | `migration/inputs/machines/face-cluster-membership.md` (old server at `44d47d07`): its Guards, Writers and Open sections stay the reference for what each transition checks and writes |
| Owner | `internal/people` (the table is declared there with `table.New("face-cluster-membership", ...)`) |
| Kind | persisted |
| State lives in | face_cluster_members |
| Only writer | `people/store.Members` |
| Serialized by | the catalog writer: every transition is one write transaction (DESIGN 6.1) |

## States

| State | Meaning | Initial? | Terminal? | Cite |
| --- | --- | --- | --- | --- |
| (none) | No `face_items` row has ever had this id (ids are `AUTOINCREMENT`, never reused, migration:650-653). The source of `detect` only; a face id that names no row is `Gone` (amendments 443, 504, 507, 514) | yes (pseudo) | no | service.go:265-318; migration:650-653 |
| Unclustered | face_items row exists with no membership | no (detect takes (none) to it) | no | service.go:304-312 (items created before recognition) |
| automatic | membership with `is_manual=0`, created by recognition or demoted carry-over | no | no | recognition.go:270-277; carryover.go:101-110 |
| manual | membership with `is_manual=1`, created or confirmed by a user correction | no | no | service.go:846-852; faces_04.sql:84-88 |
| Gone | face_items row deleted (membership cascades) | no | yes | migration:626-627 |

Initial: `(none)`.

## Events

| Event | Trigger | Cite |
| --- | --- | --- |
| recognize-assign | plan decides the face joins or founds a cluster | recognition.go:269-277 |
| move | POST .../faces/{faceId}/move (`AssignFaceClusterMemberExclusive` with `is_manual=true`, similarity/confidence 1.0) | service.go:816-863 |
| remove | POST .../faces/{faceId}/remove (`DeleteFaceClusterMember`) | service.go:866-889 |
| merge | POST .../people/{id}/merge: `MoveClusterMembersToClusterManual` sets `cluster_id` and `is_manual=true` for every member of each source | service.go:801-806; faces_04.sql:84-88 |
| redetect | face result re-applied for an asset: manual assignments captured, all face_items of the asset deleted; the new faces are `(none)` x detect (amendment 514) | service.go:247-251, 291-324 |
| detect | face result applied for an asset: one new `face_items` row per detected face, with no membership, after the asset's old faces took `redetect`, in the same transaction (stepped from `(none)`, DESIGN 5.3; amendment 514) | service.go:256-318 |
| carry-over | new faces overlapping captured manual boxes: IoU >= 0.5 -> manual, 0 < IoU < 0.5 -> automatic (confidence = IoU). The old server never reached it: it decoded the stored origin-and-size box (`face_types.go:37-44`) with the corner keys (`carryover.go:33, :75`, `face_types.go:10-15`), so every IoU was 0 and every manual assignment was dropped. The design holds INV-25 as stated, an unrecorded difference (amendment 439) | carryover.go:16, 66-110 |
| rebuild-reset | rebuild deletes automatic memberships in scope; manual kept | clustering.go:63-86; faces_03.sql:44-59 |
| cluster-delete | cluster row deleted (merge source, emptied, sweep) | migration:626 |
| asset-delete | asset delete cascades to face_results/face_items | migration:654 (`face_items.asset_id -> face_results ON DELETE CASCADE`) and migration:678 (`face_results.asset_id -> assets ON DELETE CASCADE`) |
| repository-delete | the Repository row is deleted: the cascade of `face_items.repository_id` removes the face and with it its membership, even when the Asset survives in another Repository (followers.tsv; amendments 231, 332) | migration:673-674 |
| restart (or timeout) | none | UNKNOWN: none found |

## Event aliases

A declared event, or an input column, that a column of the table decides under another name (DESIGN 5.1).

| Event | Decided by column |
| --- | --- |
| restart / timeout | restart |

## Table

Cell grammar: DESIGN.md section 5. Every cell is one or more outcomes (`-> state`, `refused(...)`) and a note after ` — `.

| State | recognize-assign | move | remove | merge (face in a source) | redetect |
| --- | --- | --- | --- | --- | --- |
| (none) | refused(no face row; FK) | refused(404) | refused(404) | refused | refused |
| Unclustered | -> automatic — (INSERT, faces_03.sql:24-42; `is_manual=false` via `sqlc.narg`) | -> manual ; refused(404: GetFaceForCorrectionScoped finds no face: its Asset is not active or it has no Repository, faces_04.sql:75-76) ; refused(ErrCrossOwner -> 400: the face's Asset owner is not the target person's, service.go:829-833; api/people/people.go:604-606) — (INSERT via upsert, service.go:846); the two refusals in this order, after the target person's 404 (no outcome) and before any write (service.go:822-833; amendment 560) | refused(`GetPersonFaceScoped` finds no membership -> 404, service.go:870-877) | refused(not a member) | -> Gone — (face_items deleted, service.go:251 via cleanupExisting) |
| automatic | -> automatic — (ON CONFLICT(face_id): `cluster_id` overwritten, `is_manual` OR-ed, scores max-ed, faces_03.sql:36-41; only reached if a face already clustered is re-assigned, which `recognizePlannedTx` skips: `if clusterOf[face.id] != 0 { continue }`, recognition.go:281) | -> manual ; -> automatic ; refused(404: GetFaceForCorrectionScoped finds no face: its Asset is not active or it has no Repository, faces_04.sql:75-76) ; refused(ErrCrossOwner -> 400: the face's Asset owner is not the target person's, service.go:829-833; api/people/people.go:604-606) — manual by the UPSERT when the target is another person; automatic when the face is already a member of the target: the old service returns before any write, so the flag stays (service.go:841-843; amendment 441); the two refusals come in this order before the early return (service.go:822-843; amendment 560) | -> Unclustered ; refused(GetPersonFaceScoped finds no membership of the named person -> 404, service.go:870-877) — (DELETE, service.go:879); refused when the face is a member of another person (amendment 497) | -> manual — (UPDATE `is_manual=true`, faces_04.sql:84-88) | -> Gone — (old face deleted; assignment not captured because not manual) |
| manual | -> manual — (conflict keeps `is_manual` true; cluster overwritten, faces_03.sql:36-41) | -> manual ; refused(404: GetFaceForCorrectionScoped finds no face: its Asset is not active or it has no Repository, faces_04.sql:75-76) ; refused(ErrCrossOwner -> 400: the face's Asset owner is not the target person's, service.go:829-833; api/people/people.go:604-606) — (UPSERT; same cluster is a no-op, service.go:841-843); the two refusals come in this order before the early return (service.go:822-843; amendment 560) | -> Unclustered ; refused(GetPersonFaceScoped finds no membership of the named person -> 404, service.go:870-877) — (DELETE; manual flag lost, service.go:879); refused when the face is a member of another person (amendment 497) | -> manual | -> Gone — (face_items deleted, service.go:251); the re-detected face is a new instance, `(none)` x detect (amendment 514), carried over by Unclustered x carry-over (carryover.go:101-110; INV-25, amendment 439; amendment 497) |
| Gone | refused(no face row; FK) | refused(404) | refused(404) | refused | refused |

| State | carry-over | rebuild-reset | cluster-delete | asset-delete | restart |
| --- | --- | --- | --- | --- | --- |
| (none) | refused | refused | refused | refused | refused |
| Unclustered | -> automatic ; -> manual — -> automatic or manual on a new face (carryover.go:101-110; never reached in the old server, INV-25 holds here, amendment 439) | -> Unclustered | -> Unclustered | -> Gone | -> Unclustered |
| automatic | -> automatic — resolved (undecided in the input): default: ignore (only new face ids are carried). | -> Unclustered — (faces_03.sql:44-59) | -> Unclustered — (cascade deletes the membership row; the face remains, migration:626) | -> Gone | -> automatic |
| manual | -> manual — resolved (undecided in the input): default: ignore (only new face ids are carried). | -> manual — (kept, faces_03.sql:46-47) | -> Unclustered — (cascade) | -> Gone | -> manual |
| Gone | refused | refused | refused | refused | refused |

| State | repository-delete |
| --- | --- |
| (none) | -> (none) — (no row; nothing to delete) |
| Unclustered | -> Gone — (cascade, migration:673-674; amendment 332) |
| automatic | -> Gone — (cascade; the membership row follows the face, migration:626-627) |
| manual | -> Gone — (cascade; the manual flag is lost with the face) |
| Gone | -> Gone — (no row; nothing to delete) |

Added column: detect, the face apply's insert, stepped from `(none)` (DESIGN 5.3, amendment 514).

| State | detect |
| --- | --- |
| (none) | -> Unclustered — (INSERT, no membership, service.go:297-318); the apply's refusals (the payload without a crop for every face, service.go:233-237; the Asset with no active location, :238-240, :417-419; the people rebuild's fence, DESIGN 6.6) are decided before any face row and are no outcome (amendment 509) |
| Unclustered | -> Unclustered — detect inserts a new row, (none) x detect; an existing face is not changed (amendment 514) |
| automatic | -> automatic — detect inserts a new row, (none) x detect; an existing face is not changed (amendment 514) |
| manual | -> manual — detect inserts a new row, (none) x detect; an existing face is not changed (amendment 514) |
| Gone | -> Gone — detect inserts a new row, (none) x detect; an existing face is not changed (amendment 514) |

## Unreachable states

None.

## Resolved cells

| State | Event | Outcome | Decided by |
|---|---|---|---|
| automatic | carry-over | `-> automatic` | default: ignore (only new face ids are carried). [input Open; questions.md F] |
| manual | carry-over | `-> manual` | default: ignore (only new face ids are carried). [input Open; questions.md F] |
