# person-cluster

| | |
|---|---|
| Behaviour source | `migration/inputs/machines/person-cluster.md` (old server at `44d47d07`): its Guards, Writers and Open sections stay the reference for what each transition checks and writes |
| Owner | `internal/people` (the table is declared there with `table.New("person-cluster", ...)`) |
| Kind | persisted |
| State lives in | face_clusters |
| Only writer | `people/store.Clusters` |
| Serialized by | the catalog writer: every transition is one write transaction (DESIGN 6.1) |

## States

| State | Meaning | Initial? | Terminal? | Cite |
| --- | --- | --- | --- | --- |
| Absent | no row (never created, merged away, or emptied), or a row outside the caller's owner scope (DESIGN 6.3; amendment 560) | yes | no | n/a |
| auto | `is_confirmed=0`, `is_hidden=0`: machine-created, unnamed | yes (only creation value) | no | server/internal/people/recognition.go:294-296; faces_00.sql:41-56 (is_confirmed defaults false) |
| auto-hidden | `is_confirmed=0`, `is_hidden=1`, `hidden_at` set | no | no | server/internal/catalog/repo/queries/people.sql:215-224 |
| confirmed | `is_confirmed=1`, `is_hidden=0` (set by rename; a name is mandatory in the request) | no | no | people.sql:197-204; service.go:663-668 |
| confirmed-hidden | `is_confirmed=1`, `is_hidden=1` | no | no | people.sql:197-224 |

Initial: `Absent`, `auto`.

## Events

| Event | Trigger | Cite |
| --- | --- | --- |
| recognize-create | recognition (face apply or rebuild) creates a cluster for a dense face | recognition.go:294 |
| rename | PATCH /api/v1/people/{id}, non-empty name | api/people/people.go:281-293; service.go:663-675 |
| hide | PUT /api/v1/people/{id}/hidden that hides the person | service.go:918-929; people.sql:215-224 |
| unhide | PUT /api/v1/people/{id}/hidden that shows the person | service.go:918-929; people.sql:215-224 |
| set-cover | PUT /api/v1/people/{id}/cover (face must be a member) | service.go:891-916 |
| merge-target | POST /api/v1/people/{id}/merge with this id as target | service.go:771-813 |
| merge-source | this id listed as a source of a merge | service.go:801-808 |
| emptied | last member removed/moved/re-detected away, followed by `refreshClusterRepresentative` | service.go:493-497; people/clustering.go:174-178 |
| rebuild-sweep | `DeleteEmptyFaceClusters` in rebuild reset (all empty clusters, any flags); `DeleteEmptyUnconfirmedFaceClusters` after recognition | clustering.go:76, 130; faces_03.sql:61-76 |
| owner-delete | user deleted | migration:627 |
| restart (or timeout) | none | UNKNOWN: no startup or expiry code touches clusters |

## Event aliases

A declared event, or an input column, that a column of the table decides under another name (DESIGN 5.1).

| Event | Decided by column |
| --- | --- |
| hide / unhide | hide, unhide |
| restart / timeout | restart |

## Table

Cell grammar: DESIGN.md section 5. Every cell is one or more outcomes (`-> state`, `refused(...)`) and a note after ` — `.

Cell write sites: rename people.sql:197-204; hide people.sql:215-224; cover people.sql:206-213; delete faces_00.sql:63-64.

| State | recognize-create | rename | hide | unhide | set-cover |
| --- | --- | --- | --- | --- | --- |
| Absent | -> auto — (INSERT, recognition.go:294) | refused(`sql.ErrNoRows` from the handler's scope check -> 404, api/people/people.go:286-288, 595-598) | refused(404, service.go:919-921) | refused(404) | refused(404, service.go:891-893) |
| auto | refused(creation always inserts a new row; event does not apply to an existing cluster) | -> confirmed ; refused(404: the person read finds no member face on an active Asset, GetPersonByIDScoped, people.sql:123-137, :188; api/people/people.go:285-288) — (service.go:669); refused, the row is unchanged (amendment 560) | -> auto-hidden — (service.go:922) | -> auto — (idempotent, `hidden_at` NULL, people.sql:218-221) | -> auto ; refused(404: the face is not a member of the person, service.go:894-901) — (representative changed, people.sql:206-213; amendment 497) |
| auto-hidden | refused(same) | -> confirmed-hidden ; refused(404: the person read finds no member face on an active Asset, GetPersonByIDScoped, people.sql:123-137, :188; api/people/people.go:285-288) — refused, the row is unchanged (amendment 560) | -> auto-hidden — (idempotent; `hidden_at` kept and `updated_at` refreshed: QUESTIONS E180, accepted; the old statement rewrote `hidden_at`, people.sql:219-220; amendment 562) | -> auto | -> auto-hidden ; refused(404: the face is not a member of the person, service.go:894-901) — amendment 497 |
| confirmed | refused(same) | -> confirmed ; refused(404: the person read finds no member face on an active Asset, GetPersonByIDScoped, people.sql:123-137, :188; api/people/people.go:285-288) — (name replaced); refused, the row is unchanged (amendment 560) | -> confirmed-hidden | -> confirmed | -> confirmed ; refused(404: the face is not a member of the person, service.go:894-901) — amendment 497 |
| confirmed-hidden | refused(same) | -> confirmed-hidden ; refused(404: the person read finds no member face on an active Asset, GetPersonByIDScoped, people.sql:123-137, :188; api/people/people.go:285-288) — refused, the row is unchanged (amendment 560) | -> confirmed-hidden — (`hidden_at` kept and `updated_at` refreshed: QUESTIONS E180; amendment 562) | -> confirmed | -> confirmed-hidden ; refused(404: the face is not a member of the person, service.go:894-901) — amendment 497 |

| State | merge-target | merge-source | emptied | rebuild-sweep (empty cluster) | owner-delete |
| --- | --- | --- | --- | --- | --- |
| Absent | refused(404 from `authorizePerson`, service.go:772-775) | refused(404, service.go:782-785) | -> Absent | -> Absent | -> Absent |
| auto | -> auto ; refused(ErrCrossOwner -> 400: the target and a source have different owners, service.go:788-792; api/people/people.go:604-606) ; refused(ErrMergeNoSource -> person/merge-into-self, 500: no source is left once repeats and the target are dropped, service.go:777-783, 795-797; api/people/people.go:380-381, 603-608; QUESTIONS B27) — (members added; flags unchanged; service.go:799-812; amendment 497); in this order: each listed source's 404 (merge-source `Absent`) and `ErrCrossOwner`, then `ErrMergeNoSource`, all before the transaction (amendment 561) | -> Absent ; refused(ErrCrossOwner -> 400: the target and a source have different owners, service.go:788-792; api/people/people.go:604-606) — (service.go:807; amendment 497) | -> Absent — (service.go:494) | -> Absent — (`DeleteEmptyFaceClusters`, faces_03.sql:70-76) | -> Absent |
| auto-hidden | -> auto-hidden ; refused(ErrCrossOwner -> 400: the target and a source have different owners, service.go:788-792; api/people/people.go:604-606) ; refused(ErrMergeNoSource -> person/merge-into-self, 500: no source is left once repeats and the target are dropped, service.go:777-783, 795-797; api/people/people.go:380-381, 603-608; QUESTIONS B27) — amendment 497; in this order: each listed source's 404 (merge-source `Absent`) and `ErrCrossOwner`, then `ErrMergeNoSource`, all before the transaction (amendment 561) | -> Absent ; refused(ErrCrossOwner -> 400: the target and a source have different owners, service.go:788-792; api/people/people.go:604-606) — amendment 497 | -> Absent | -> Absent | -> Absent |
| confirmed | -> confirmed ; refused(ErrCrossOwner -> 400: the target and a source have different owners, service.go:788-792; api/people/people.go:604-606) ; refused(ErrMergeNoSource -> person/merge-into-self, 500: no source is left once repeats and the target are dropped, service.go:777-783, 795-797; api/people/people.go:380-381, 603-608; QUESTIONS B27) — (keeps name and flags; amendment 497); in this order: each listed source's 404 (merge-source `Absent`) and `ErrCrossOwner`, then `ErrMergeNoSource`, all before the transaction (amendment 561) | -> Absent ; refused(ErrCrossOwner -> 400: the target and a source have different owners, service.go:788-792; api/people/people.go:604-606) — (name lost; amendment 497) | -> Absent — (named person deleted when emptied; no `is_confirmed` check, service.go:493-497) | -> Absent ; -> confirmed — Absent by the reset's DeleteEmptyFaceClusters (clustering.go:76, faces_03.sql:70-76; B25); confirmed when the cluster became empty after the reset and meets only the sweep after recognition, which spares confirmed clusters (clustering.go:130, faces_03.sql:61-68; amendment 497) | -> Absent |
| confirmed-hidden | -> confirmed-hidden ; refused(ErrCrossOwner -> 400: the target and a source have different owners, service.go:788-792; api/people/people.go:604-606) ; refused(ErrMergeNoSource -> person/merge-into-self, 500: no source is left once repeats and the target are dropped, service.go:777-783, 795-797; api/people/people.go:380-381, 603-608; QUESTIONS B27) — amendment 497; in this order: each listed source's 404 (merge-source `Absent`) and `ErrCrossOwner`, then `ErrMergeNoSource`, all before the transaction (amendment 561) | -> Absent ; refused(ErrCrossOwner -> 400: the target and a source have different owners, service.go:788-792; api/people/people.go:604-606) — amendment 497 | -> Absent | -> Absent ; -> confirmed-hidden — Absent by the reset's DeleteEmptyFaceClusters (clustering.go:76, faces_03.sql:70-76; B25); confirmed-hidden when the cluster became empty after the reset and meets only the sweep after recognition, which spares confirmed clusters (clustering.go:130, faces_03.sql:61-68; amendment 497) | -> Absent |

| State | restart (or timeout) |
| --- | --- |
| Absent | -> Absent — resolved (undecided in the input): environment event with no caller to refuse: no effect. Default: refuse |
| auto | -> auto — resolved (undecided in the input): environment event with no caller to refuse: no effect. Default: refuse |
| auto-hidden | -> auto-hidden — resolved (undecided in the input): environment event with no caller to refuse: no effect. Default: refuse |
| confirmed | -> confirmed — resolved (undecided in the input): environment event with no caller to refuse: no effect. Default: refuse |
| confirmed-hidden | -> confirmed-hidden — resolved (undecided in the input): environment event with no caller to refuse: no effect. Default: refuse |

## Unreachable states

None.

## Resolved cells

| State | Event | Outcome | Decided by |
|---|---|---|---|
| Absent | restart | `-> Absent` | environment event with no caller to refuse: no effect. Default: refuse [questions.md F: no line of the input decides the pair, so refuse] |
| auto | restart | `-> auto` | environment event with no caller to refuse: no effect. Default: refuse [questions.md F: no line of the input decides the pair, so refuse] |
| auto-hidden | restart | `-> auto-hidden` | environment event with no caller to refuse: no effect. Default: refuse [questions.md F: no line of the input decides the pair, so refuse] |
| confirmed | restart | `-> confirmed` | environment event with no caller to refuse: no effect. Default: refuse [questions.md F: no line of the input decides the pair, so refuse] |
| confirmed-hidden | restart | `-> confirmed-hidden` | environment event with no caller to refuse: no effect. Default: refuse [questions.md F: no line of the input decides the pair, so refuse] |
