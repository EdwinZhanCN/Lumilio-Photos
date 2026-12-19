# music-playback-session

| | |
|---|---|
| Behaviour source | `migration/inputs/machines/music-playback-session.md` (old server at `44d47d07`): its Guards, Writers and Open sections stay the reference for what each transition checks and writes |
| Owner | `internal/music` (the table is declared there with `table.New("music-playback-session", ...)`) |
| Kind | persisted |
| State lives in | music_playback_sessions |
| Only writer | `music/store.PlaybackSessions` |
| Serialized by | the catalog writer: every transition is one write transaction (DESIGN 6.1) |

## States

| State | Meaning | Initial? | Terminal? | Cite |
| --- | --- | --- | --- | --- |
| (none) | No `music_playback_sessions` row of the owner has the id. The source of the POST's insert (`CreateAnother`), and the row an id that names no session of the owner is stepped from (amendments 443, 507, 537) | yes (pseudo) | no | server/internal/catalog/repo/queries/music.sql:505-527 |
| active | `status = 'active'` and `expires_at` in the future: entries can be listed. | no (CreateAnother takes (none) to it: the insert writes 'active') | no | server/internal/catalog/repo/queries/music.sql:505-516; server/internal/music/service.go:1951 |
| lapsed | `status` still `'active'` but `expires_at <= now`. Derived at read time only; treated exactly like expired. | no | no | server/internal/music/service.go:1951 |
| expired | `status = 'expired'` written by the delete endpoint. | no | yes | server/internal/catalog/repo/queries/music.sql:547-550 |
| deleted | CHECK-permitted value; no statement ever writes it and no row is ever removed except by owner cascade. | no | yes | server/migrations/000001_storage_baseline.up.sql:920 |

Initial: `(none)`.

## Events

| Event | Trigger (who/what raises it) | Cite |
| --- | --- | --- |
| ListEntries | `GET .../{id}/entries` | server/internal/music/service.go:1947-1971 |
| ExpireRequest | `DELETE .../{id}` (answers 204, 404 if no such owned session) | server/internal/music/service.go:1973-1979; server/internal/api/music/music.go:706-717 |
| TTLElapses | 30 minutes after creation. No timer | server/internal/music/service.go:24,1917 |
| CreateAnother | A new `POST` creates an independent session; old sessions are not replaced or expired. The POST's own session is stepped from `(none)`; an existing session is not changed (amendment 537) | server/internal/music/service.go:1904-1945 |
| ServerRestart | Restart/crash: rows persist; nothing recovers or expires them | n/a in code |
| OwnerRemoved | User row deleted (cascade). No code deletes users | server/migrations/000001_storage_baseline.up.sql:916 |

## Table

Cell grammar: DESIGN.md section 5. Every cell is one or more outcomes (`-> state`, `refused(...)`) and a note after ` — `.

| State | ListEntries | ExpireRequest | TTLElapses | CreateAnother | ServerRestart | OwnerRemoved |
| --- | --- | --- | --- | --- | --- | --- |
| (none) | refused(ErrNotFound -> 404: no session of the owner has the id; sql.ErrNoRows, service.go:1947-1950; api/music/music.go:783-784) | refused(ErrNotFound -> 404, service.go:1973-1976; api/music/music.go:706-717, :783-784) | -> (none) — no row | -> active — the insert (music.sql:505-516; service.go:1904-1945); the source's refusals before it (sort, artist id, an unknown source, ErrPlaybackTooLarge) are the request's and other rows', no outcome (amendments 509, 526) | -> (none) — no row | -> (none) — no row |
| active | -> active — (read only; no TTL extension, service.go:1947-1971) | -> expired — (music.sql:547-550) | -> lapsed — (derived, service.go:1951) | -> active — (unaffected; new row inserted, music.sql:505-516) | -> active — (no code) | -> (deleted) — resolved (undecided in the input): cascade with the owner row (no operation deletes users) |
| lapsed | refused(`ErrPlaybackExpired` -> 410 Gone: `!ExpiresAt.After(now)`, service.go:1951-1953; music.go:779-780) | -> expired — (no status/expiry guard in the UPDATE, music.sql:547-550; the preceding read only requires the row to exist, service.go:1974) | -> lapsed — (no change) | -> lapsed — (unaffected) | -> lapsed — (no code) | -> (deleted) — resolved (undecided in the input): cascade with the owner row (no operation deletes users) |
| expired | refused(`ErrPlaybackExpired` 410: `Status != "active"`, service.go:1951-1953) | -> expired — (idempotent; only `updated_at` moves, music.sql:547-550) | -> expired — (no change) | -> expired — (unaffected) | -> expired — (no code) | -> (deleted) — resolved (undecided in the input): cascade with the owner row (no operation deletes users) |
| deleted | refused(`ErrPlaybackExpired` 410: `Status != "active"`, service.go:1951-1953) | -> expired — (UPDATE has no status predicate, music.sql:547-550; unreachable in practice) | -> deleted — (no change) | -> deleted — (unaffected) | -> deleted — (no code) | -> (deleted) — resolved (undecided in the input): cascade with the owner row (no operation deletes users) |

## Unreachable states

No cell of this table leads to these states from an initial state. They stay declared because the HTTP contract or the catalog can hold the value (questions.md A7); every event in them is decided above.

- `deleted`

## Resolved cells

| State | Event | Outcome | Decided by |
|---|---|---|---|
| active | OwnerRemoved | `-> (deleted)` | cascade with the owner row (no operation deletes users) [input Open; questions.md F] |
| lapsed | OwnerRemoved | `-> (deleted)` | cascade with the owner row (no operation deletes users) [input Open; questions.md F] |
| expired | OwnerRemoved | `-> (deleted)` | cascade with the owner row (no operation deletes users) [input Open; questions.md F] |
| deleted | OwnerRemoved | `-> (deleted)` | cascade with the owner row (no operation deletes users) [input Open; questions.md F] |
