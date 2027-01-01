# share-link

| | |
|---|---|
| Behaviour source | `migration/inputs/machines/share-link.md` (old server at `44d47d07`): its Guards, Writers and Open sections stay the reference for what each transition checks and writes |
| Owner | `internal/share` (the table is declared there with `table.New("share-link", ...)`) |
| Kind | persisted |
| State lives in | share_links |
| Only writer | `share/store.Links` |
| Serialized by | the catalog writer: every transition is one write transaction (DESIGN 6.1) |

## States

| State | Meaning | Initial? | Terminal? | Cite |
| --- | --- | --- | --- | --- |
| (none) | No instance exists yet: the link before its insert. The source of Create only; a missing row that an id or a token names is `deleted` (amendment 443). | yes (pseudo) | no | server/internal/catalog/repo/queries/share_links.sql:1-13 |
| active | `status = 'active'` and `expires_at` in the future: public token resolves. | no (Create takes `(none)` to it: insert default `'active'`) | no | server/internal/catalog/repo/queries/share_links.sql:1-13,47-50 |
| expired | `status = 'active'` but `expires_at <= now`: public access answers that it expired; owner can still read, edit, extend, revoke or delete it. Derived. | no | no | server/internal/catalog/repo/queries/share_links.sql:47-50,42-45 |
| revoked | `status = 'revoked'`, `revoked_at` set. Public access answers that it was revoked. | no | no (can still be deleted) | server/internal/catalog/repo/queries/share_links.sql:34-40 |
| deleted | Row removed; token resolves to nothing. | no | yes | server/internal/catalog/repo/queries/share_links.sql:42-45 |

Initial: `(none)`.

A row that is not there is `deleted` for every event that names an existing link by its id or its token (the old server answers `ErrShareLinkNotFound` whether the row was deleted or never existed, `service.go:353-365,469-478`); `(none)` is only the source of Create, whose instance has no id or token before its insert (amendment 443).

## Events

| Event | Trigger (who/what raises it) | Cite |
| --- | --- | --- |
| Create | `POST /api/v1/share-links` (resolves source into an asset-id snapshot) or the events API creating a snapshot link | server/internal/sharing/service.go:312-343,115-150; server/internal/api/events/events.go:441 |
| PublicAccess | Any public operation presenting the token (resolve + serve); only `GET /public/shares/{token}` also bumps the view counter. The token read (`share/store.Links.Resolve`) takes the event and returns a `store.Grant`; the counter is `Links.RecordView(grant)`, a write of its own that takes the event again from the state at its instant and refuses a link no longer active. The handler logs that refusal (or any error of the counter) and still answers 200 from the grant: the old handler logs a failed `RecordView` and answers (public.go:104-106), and `IncrementShareLinkView` has no state guard (share_links.sql:52-56). Token access is authorized by the token, not an owner (DESIGN 6.3, INV-07; amendment 443) | server/internal/sharing/service.go:469-482; server/internal/api/sharing/public.go:100-106 |
| Revoke | `POST /api/v1/share-links/{id}/revoke`. A link already revoked keeps its `revoked_at` (QUESTIONS E256); `status` and `updated_at` are written as in the old statement: `SET status = 'revoked', revoked_at = COALESCE(revoked_at, now), updated_at = now` (amendment 443) | server/internal/sharing/service.go:436-448; server/internal/catalog/repo/queries/share_links.sql:34-40 |
| Extend | `PATCH /api/v1/share-links/{id}` with `extend_days`: new expiry = max(now, current expiry) + clamp(days, 1..365, default 30) | server/internal/sharing/service.go:367-434 |
| UpdateSettings | `PATCH` without `extend_days`: title, description, `allow_download`, `include_originals` | server/internal/sharing/service.go:367-410 |
| Delete | `DELETE /api/v1/share-links/{id}` | server/internal/sharing/service.go:450-467 |
| TTLElapses | `expires_at` passes. No timer, sweeper, or status write | server/internal/catalog/repo/queries/share_links.sql:47-50 |
| ServerRestart | Restart/crash: row persists, no startup code touches share links | n/a in code |
| AssetPurged | An Asset whose id the link's `asset_ids` names is purged: the follower `share_links_follow_asset_delete` of `share/store` (AFTER DELETE ON assets) deletes the link (followers.tsv; amendments 231, 332) | server/internal/lifecycle/purge.go:166-174 |
| OwnerRemoved | The owner's `users` row is deleted: `share_links.owner_id … ON DELETE CASCADE` deletes every link of the owner (the `fk` row `M:1386 share_links.owner_id` of followers.tsv, held by rule `fk-action`). No operation of the old server or of the contract deletes a user, so no Go code raises it (amendment 443) | server/migrations/000001_storage_baseline.up.sql:1386 |

## Table

Cell grammar: DESIGN.md section 5. Every cell is one or more outcomes (`-> state`, `refused(...)`) and a note after ` — `.

| State | PublicAccess | Revoke | Extend | UpdateSettings | Delete |
| --- | --- | --- | --- | --- | --- |
| (none) | refused(`ErrShareLinkNotFound`: no row, service.go:473) | refused(`ErrShareLinkNotFound` 404, service.go:443) | refused(`ErrShareLinkNotFound` 404, service.go:360) | refused(`ErrShareLinkNotFound` 404, service.go:400) | refused(`ErrShareLinkNotFound` 404, service.go:464) |
| active | -> active — (`view_count + 1` on the metadata endpoint only, share_links.sql:52-56; serving otherwise changes nothing) | -> revoked — (share_links.sql:34-40) | -> active — (`expires_at` moved, share_links.sql:28-32) | -> active — (share_links.sql:21-26) | refused(`ErrShareLinkNotDeletable` 400: `status = 'revoked' OR expires_at < now` matches no row, share_links.sql:42-45; service.go:450-467) |
| expired | refused(`ErrShareLinkExpired` -> 410 `share/link-expired`: `expires_at > now` fails, share_links.sql:47-50; public.go:415-426) | -> revoked — (no status guard, share_links.sql:34-40) | -> active — (stored status is still `active`, expiry restarts from now: `base = now` when expired, service.go:415-434; share_links.sql:28-32) | -> expired — (share_links.sql:21-26; row not re-validated) | -> deleted — (share_links.sql:42-45) |
| revoked | refused(`ErrShareLinkRevoked` -> 410 `share/link-revoked`: `status = 'active'` fails, share_links.sql:47-50) | -> revoked — (idempotent; accepted open item (questions.md E256): `revoked_at` is kept, `updated_at` moves; the old statement overwrote `revoked_at`, share_links.sql:34-40; amendment 443) | -> revoked — (expiry column moves, status stays revoked: no status predicate, share_links.sql:28-32) | -> revoked — (share_links.sql:21-26) | -> deleted — (share_links.sql:42-45) |
| deleted | refused(`ErrShareLinkNotFound`: no row, service.go:473) | refused(`ErrShareLinkNotFound` 404, service.go:443) | refused(`ErrShareLinkNotFound` 404, service.go:360) | refused(`ErrShareLinkNotFound` 404, service.go:400) | refused(`ErrShareLinkNotFound` 404, service.go:464) |

| State | Create | TTLElapses | ServerRestart | AssetPurged | OwnerRemoved |
| --- | --- | --- | --- | --- | --- |
| (none) | -> active — (the insert writes `status = 'active'` and a new id and token hash, share_links.sql:1-13; service.go:312-343; amendment 443) | -> (none) — (no row) | -> (none) — (no row) | -> (none) — (no row; the follower deletes nothing) | -> (none) — (no row; the cascade deletes nothing) |
| active | -> active — (a new, separate row; this instance unaffected, share_links.sql:1-13) | -> expired — (derived, share_links.sql:47-50) | -> active — (no code) | -> deleted ; -> active — `deleted` when `asset_ids` names the purged Asset, whatever the status (the follower has no status predicate, purge.go:169-174); `active` otherwise (amendment 332) | -> deleted — (cascade with the owner row, M:1386; no operation deletes users; amendment 443) |
| expired | -> expired — (new separate row created active) | -> expired — (no change) | -> expired — (no code) | -> deleted ; -> expired — as active (purge.go:169-174; amendment 332) | -> deleted — (cascade with the owner row, M:1386; amendment 443) |
| revoked | -> revoked — (new separate row created active) | -> revoked — (no change) | -> revoked — (no code) | -> deleted ; -> revoked — as active (purge.go:169-174; amendment 332) | -> deleted — (cascade with the owner row, M:1386; amendment 443) |
| deleted | -> deleted — resolved (undecided in the input): default: a new share is a new instance with a new id; nothing reuses a deleted token. | -> deleted — (no change) | -> deleted — (no code) | -> deleted — (no row; the follower deletes nothing, amendment 332) | -> deleted — (no row; the cascade deletes nothing; amendment 443) |

Added columns: OwnerRemoved, an event the input does not declare (its Owner scope line names the cascade, migration:1386), added as in `music-playback-session` (amendment 443). Added row: `(none)`, the source of Create (DESIGN 5.3, amendment 443).

## Unreachable states

None.

## Resolved cells

| State | Event | Outcome | Decided by |
|---|---|---|---|
| deleted | Create | `-> deleted` | default: a new share is a new instance with a new id; nothing reuses a deleted token. [input Open; questions.md F] |
