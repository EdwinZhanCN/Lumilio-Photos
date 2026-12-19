# music-track-designation

| | |
|---|---|
| Behaviour source | `migration/inputs/machines/music-track-designation.md` (old server at `44d47d07`): its Guards, Writers and Open sections stay the reference for what each transition checks and writes |
| Owner | `internal/music` (the table is declared there with `table.New("music-track-designation", ...)`) |
| Kind | persisted |
| State lives in | music_tracks.designation |
| Only writer | `music/store.Tracks` |
| Serialized by | the catalog writer: every transition is one write transaction (DESIGN 6.1) |

## States

| State | Meaning | Initial? | Terminal? | Cite |
| --- | --- | --- | --- | --- |
| Absent | no track row (asset not audio, ownerless, or not yet inserted) | yes | no | migration:2595-2602 (trigger conditions) |
| music | default; track appears in music views | yes (column DEFAULT, trigger inserts without the column) | no | migration:980, 2597-2602 |
| other | user (or replayed override) designated the track as not music | no | no | music/service.go:932-937, 518-521 |

Initial: `Absent`, `music`.

## Events

| Event | Trigger | Cite |
| --- | --- | --- |
| asset-audio-created | trigger `music_asset_insert` on INSERT of an AUDIO asset with an owner | migration:2595-2603 |
| asset-owner-or-type-update | trigger `music_asset_owner_update`: upsert on owner/type change; keeps the existing designation (only `owner_id`, `updated_at` updated) | migration:2612-2620 |
| asset-no-longer-audio | trigger `music_asset_no_longer_audio` deletes the row | migration:2606-2610 |
| set-designation | PUT .../designation with `revision` | music/service.go:1118-1120; api/music/music.go:331-342 |
| set-designation-music | set-designation, or patch-track, to designation `music` | music/service.go:932-937, 1118-1120 |
| set-designation-other | set-designation, or patch-track, to designation `other` | music/service.go:932-937, 1118-1120 |
| patch-track | PATCH .../tracks/{id} with `designation` set | music/service.go:932-937, 966, 988-1002 |
| sync | metadata sync after extraction (`SyncTrackFromAssetTx`) | music/service.go:762-790, 849; called from server/internal/assets/service.go:509 |
| reset-overrides | POST .../reset-overrides | music/service.go:1097-1116 |
| asset-delete | `track_id` FK cascade | migration:976 |
| restart (or timeout) | none | UNKNOWN: none found |

## Event aliases

A declared event, or an input column, that a column of the table decides under another name (DESIGN 5.1).

| Event | Decided by column |
| --- | --- |
| set-designation | set-designation-music, set-designation-other |
| restart / timeout | restart |
| set-designation (music) | set-designation-music |
| set-designation (other) | set-designation-other |

## Table

Cell grammar: DESIGN.md section 5. Every cell is one or more outcomes (`-> state`, `refused(...)`) and a note after ` — `.

| State | asset-audio-created | asset-no-longer-audio | set-designation-music | set-designation-other | sync | reset-overrides |
| --- | --- | --- | --- | --- | --- | --- |
| Absent | -> music — (trigger INSERT without `designation`, migration:2597-2602) | -> Absent — (DELETE matches nothing) | refused(`GetTrack` error returned first, music/service.go:882-885; its not-found mapping UNKNOWN: not traced) | refused(same) | -> Absent — (returns nil unless asset is audio with owner, music/service.go:766-768); for an audio asset without a row `UpsertMusicTrack` inserts with `values.Designation` default "music" (music/service.go:611, 849) | refused(`GetTrack` not found) |
| music | -> music — (ON CONFLICT DO NOTHING, migration:2603) | -> Absent — (migration:2606-2610) | -> music ; refused(ErrConflict -> 409: the track's revision is not the expected one; UpdateMusicTrack ... AND revision = expected_revision matches no row, music.sql:138-160, service.go:997-999) — (UPDATE, revision+1, music/service.go:988-1002) [G1]; amendment 496 | -> other ; refused(ErrConflict -> 409: the track's revision is not the expected one; UpdateMusicTrack ... AND revision = expected_revision matches no row, music.sql:138-160, service.go:997-999) — (UPDATE + upsert override `designation='other'`, service.go:988-1017) [G1]; amendment 496 | -> music ; -> other — -> music, or -> other if an override `designation` exists (music/service.go:518-521); otherwise the stored value is kept (:784-786) | -> music — (stored value retained: `values.Designation = source.Designation`, service.go:784-786, after overrides are deleted at :1103) |
| other | -> other — (DO NOTHING) | -> Absent | -> music ; refused(ErrConflict -> 409: the track's revision is not the expected one; UpdateMusicTrack ... AND revision = expected_revision matches no row, music.sql:138-160, service.go:997-999) — (UPDATE + override `designation='music'`) [G1]; amendment 496 | -> other ; refused(ErrConflict -> 409: the track's revision is not the expected one; UpdateMusicTrack ... AND revision = expected_revision matches no row, music.sql:138-160, service.go:997-999) — [G1]; amendment 496 | -> other — (kept from source row or override) | -> music — accepted open item (questions.md E): a reset restores the default designation together with the overrides. Old cell: -> other (stored value retained; reset does NOT restore `music`; service.go:784-786, 1103-1108) |

| State | asset-owner-or-type-update | patch-track (designation set) | asset-delete | restart |
| --- | --- | --- | --- | --- |
| Absent | -> music — (trigger INSERT when the asset is AUDIO with an owner, migration:2612-2620) | refused(same as set-designation) | -> Absent | -> Absent — resolved (undecided in the input): environment event with no caller to refuse: no effect. Default: refuse |
| music | -> music — (owner/updated_at only, migration:2617-2619) | -> music ; -> other ; refused(ErrConflict -> 409: the track's revision is not the expected one; UpdateMusicTrack ... AND revision = expected_revision matches no row, music.sql:138-160, service.go:997-999) — -> music or other per value (same UPDATE as set-designation, music/service.go:988-1002); amendment 496 | -> Absent — (FK cascade, migration:976) | -> music — resolved (undecided in the input): environment event with no caller to refuse: no effect. Default: refuse |
| other | -> other — (designation untouched) | -> music ; -> other ; refused(ErrConflict -> 409: the track's revision is not the expected one; UpdateMusicTrack ... AND revision = expected_revision matches no row, music.sql:138-160, service.go:997-999) — -> music or other per value; amendment 496 | -> Absent | -> other — resolved (undecided in the input): environment event with no caller to refuse: no effect. Default: refuse |

## Unreachable states

None.

## Resolved cells

| State | Event | Outcome | Decided by |
|---|---|---|---|
| other | reset-overrides | `-> music` | accepted open item (questions.md E, migration/QUESTIONS.md): a reset restores the default designation together with the overrides |
| Absent | restart | `-> Absent` | environment event with no caller to refuse: no effect. Default: refuse [questions.md F: no line of the input decides the pair, so refuse] |
| music | restart | `-> music` | environment event with no caller to refuse: no effect. Default: refuse [questions.md F: no line of the input decides the pair, so refuse] |
| other | restart | `-> other` | environment event with no caller to refuse: no effect. Default: refuse [questions.md F: no line of the input decides the pair, so refuse] |
