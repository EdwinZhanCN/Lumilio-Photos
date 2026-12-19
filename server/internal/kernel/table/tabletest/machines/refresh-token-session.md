# refresh-token-session

| | |
|---|---|
| Behaviour source | `migration/inputs/machines/refresh-token-session.md` (old server at `44d47d07`): its Guards, Writers and Open sections stay the reference for what each transition checks and writes |
| Owner | `internal/auth` (the table is declared there with `table.New("refresh-token-session", ...)`) |
| Kind | persisted |
| State lives in | refresh_tokens (column `session_id`: the browser session a row belongs to; set new by every Issue but the rotation, which copies it; amendment 131) |
| Only writer | `auth/store.RefreshTokens` |
| Serialized by | the catalog writer: every transition is one write transaction (DESIGN 6.1) |

## States

| State | Meaning | Initial? | Terminal? | Cite |
| --- | --- | --- | --- | --- |
| (none) | No `refresh_tokens` row has the presented token. The source of `Issue`, and the row a cookie that names no row is stepped from (amendments 443, 504, 507) | yes (pseudo) | no | server/internal/auth/service.go:557-578; server/internal/catalog/repo/queries/users.sql:124-127 |
| active | Row exists, `is_revoked = 0`, `expires_at` in the future. Usable once for refresh. | no (Issue takes `(none)` to it: row inserted active with a random 32-byte hex token) | no | server/internal/auth/service.go:557-581; server/internal/catalog/repo/queries/users.sql:124-127 |
| expired | Row unrevoked but `expires_at` has passed. Derived, never written by a timer. | no | no | server/internal/auth/service.go:336-340 |
| revoked | `is_revoked = 1`. Rows are never deleted by any code path found (no cleanup, no DELETE on `refresh_tokens`). | no | yes | server/internal/catalog/repo/queries/users.sql:137-144 |

Initial: `(none)`.

## Events

| Event | Trigger (who/what raises it) | Cite |
| --- | --- | --- |
| Issue | New row inserted active by: password login without MFA, MFA verify, passkey login, registration, required-password-change completion, refresh rotation, and the replacement session after TOTP enable/disable, recovery regenerate, passkey add/delete. Creates a new instance; not a transition of an existing row: stepped from `(none)` (amendment 507). Every Issue sets a new `session_id`, except the refresh rotation, which copies the presented row's in its one transaction (amendment 131) | server/internal/auth/service.go:300,371,508-527; server/internal/auth/mfa.go:268,328,395,581; server/internal/auth/passkeys.go:268,396,475; server/internal/auth/password_change.go:105; registration server/internal/auth/passkeys.go:170 |
| Refresh | `POST /api/v1/auth/refresh` with cookie + `X-CSRF-Token`; rate limited per IP and per token | server/internal/api/auth/tokens.go:74-115; server/internal/auth/service.go:304-377 |
| Logout | `POST /api/v1/auth/logout`; with no cookie it only clears the cookie. One transaction revokes every unrevoked row of the presented row's `session_id`, whatever the presented row's state (amendment 131). Its writer submission takes a deadline started from `Cleanup` (`wait.Cleanup.Start(clock)`), not one derived from the request, so a client that goes away does not withdraw it; the 200 is sent only after the transaction (amendment 132; old `CleanupContext`, server/internal/auth/service.go:474-477) | server/internal/api/auth/tokens.go:117-146; server/internal/auth/service.go:475-484 |
| RevokeAllForUser | Password change, admin reset-access / break-glass, TOTP enable/disable, recovery-code regeneration, passkey add/delete, required-password-change completion, refresh-token reuse detection | server/internal/catalog/repo/queries/users.sql:140-144; callers listed under Writers |
| ReplacedByNewSession | A request that already carries a refresh cookie obtains a new session; the old cookie's token is revoked | server/internal/api/auth/session.go:45-57 |
| RevokeUninstalledSession | A session the request just issued whose refresh cookie cannot be installed (the cookie policy fails, or revoking the request's previous cookie fails with anything but `ErrTokenNotFound`) is revoked: the ReplacedByNewSession statement on the just-issued row (alias, amendment 486) | server/internal/api/auth/session.go:48,54 |
| UserDisabled | Admin sets `is_active=false`. Writes nothing on this table; effect is lazy at next refresh and immediate for access tokens | server/internal/catalog/repo/queries/users.sql:59-68; server/internal/auth/service.go:349-353,408 |
| TTLElapses | `expires_at` passes. No timer, no sweeper | server/internal/auth/service.go:336 |
| ServerRestart | Process restart or crash. Rows persist; no startup code reads or changes `refresh_tokens`; secrets come from the key file so tokens survive restart. No handling | server/internal/auth/service.go:158-168 |

## Event aliases

A declared event, or an input column, that a column of the table decides under another name (DESIGN 5.1).

| Event | Decided by column |
| --- | --- |
| RevokeUninstalledSession | ReplacedByNewSession (the just-issued row alone, which is `active`; amendment 486) |

## Table

Cell grammar: DESIGN.md section 5. Every cell is one or more outcomes (`-> state`, `refused(...)`) and a note after ` — `.

| State | Refresh | Logout | RevokeAllForUser | ReplacedByNewSession |
| --- | --- | --- | --- | --- |
| (none) | refused(ErrTokenNotFound: no row has the token; auth/session-expired 401, the cookie cleared) — server/internal/auth/service.go:305-308; server/internal/api/auth/tokens.go:103-110 | refused(ErrTokenNotFound: no row has the token; ignored, the answer is 200 with the cookie cleared) — server/internal/auth/service.go:478-482; server/internal/api/auth/tokens.go:142 | -> (none) — no row, the statement matches nothing server/internal/catalog/repo/queries/users.sql:140-144 | refused(ErrTokenNotFound: the request's previous cookie names no row; ignored, the new session is installed) — server/internal/api/auth/session.go:52-53 |
| active | -> revoked — (`RevokeRefreshToken` before issuing the replacement, service.go:366-368; the replacement copies this row's `session_id` in the same transaction, amendment 131; the other eligibility failures — user inactive :349-353, `password_change_required` :354-357, `auth_version` mismatch :358-361 — also -> revoked) | -> revoked — and every unrevoked row of its session -> revoked (amendment 131) (service.go:483) | -> revoked — (users.sql:140-144) | -> revoked — (session.go:52; the presented row only, not its session: the row the request just issued is of the same session, amendment 131) |
| expired | -> revoked — (service.go:336-339; answers `ErrExpiredToken`; HTTP maps to `auth/session-expired` 401 and clears the cookie, tokens.go:104-110) | -> revoked — and every unrevoked row of its session -> revoked (amendment 131) (`GetRefreshTokenByToken` filters only `is_revoked = false`, users.sql:129-131; then service.go:483) | -> revoked — (users.sql:140-144; predicate has no expiry test) | -> revoked — (session.go:52) |
| revoked | -> revoked — and every unrevoked token of that user -> revoked (reuse detection, service.go:313-333; answers `ErrInvalidToken` -> `auth/session-expired` 401) | -> revoked — every unrevoked row of its session -> revoked, so a logout whose cookie a refresh has just rotated still ends the session (amendment 131, I-2); a token that names no row is `(none)` x Logout (amendment 507). The answer stays 200 with the cookie cleared. Old cell: refused(`ErrTokenNotFound` because `GetRefreshTokenByToken` has `is_revoked = false`, users.sql:129-131) | -> revoked — (no-op; predicate `is_revoked = false` matches nothing, users.sql:143-144) | refused(`ErrTokenNotFound` ignored, session.go:52-53) |

| State | UserDisabled | TTLElapses | ServerRestart |
| --- | --- | --- | --- |
| (none) | -> (none) — no row, nothing written | -> (none) — no row, nothing written | -> (none) — no row, nothing written |
| active | -> active — (row untouched; the next Refresh revokes it, service.go:349-353; access tokens fail at once, service.go:408) | -> expired — (derived, service.go:336) | -> active — (no code, no write) |
| expired | -> expired — (row untouched; next Refresh -> revoked at service.go:336-339) | -> expired — (no change) | -> expired — (no code) |
| revoked | -> revoked — (no change) | -> revoked — (no change) | -> revoked — (no code) |

Added columns: events the input declares without a matrix column.

| State | Issue |
| --- | --- |
| (none) | -> active — (row inserted with a random 32-byte hex token, the user's auth_version, the assurance and expiry now + TTL; the refresh rotation copies the presented row's session_id, every other Issue sets a new one, amendment 131) server/internal/auth/service.go:557-578; server/internal/catalog/repo/queries/users.sql:124-127 |
| active | -> active — added column: Issue inserts a new row, `(none)` x Issue; an existing row is not changed (amendment 507) |
| expired | -> expired — added column: Issue inserts a new row, `(none)` x Issue; an existing row is not changed (amendment 507) |
| revoked | -> revoked — added column: Issue inserts a new row, `(none)` x Issue; an existing row is not changed (amendment 507) |

## Unreachable states

None.

## Resolved cells

| State | Event | Outcome | Decided by |
|---|---|---|---|
| active | Issue | `-> active` | column added (the input declares the event and has no column for it): Issue inserts a new instance; an existing row is not changed |
| expired | Issue | `-> expired` | column added (the input declares the event and has no column for it): Issue inserts a new instance; an existing row is not changed |
| revoked | Issue | `-> revoked` | column added (the input declares the event and has no column for it): Issue inserts a new instance; an existing row is not changed |
