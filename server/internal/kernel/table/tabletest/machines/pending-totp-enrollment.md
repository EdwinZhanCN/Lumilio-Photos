# pending-totp-enrollment

| | |
|---|---|
| Behaviour source | `migration/inputs/machines/pending-totp-enrollment.md` (old server at `44d47d07`): its Guards, Writers and Open sections stay the reference for what each transition checks and writes |
| Owner | `internal/auth` (the table is declared there with `table.New("pending-totp-enrollment", ...)`) |
| Kind | persisted |
| State lives in | pending_totp_enrollments |
| Only writer | `auth/store.TOTPEnrollments` |
| Serialized by | the catalog writer: every transition is one write transaction (DESIGN 6.1) |

## States

| State | Meaning | Initial? | Terminal? | Cite |
| --- | --- | --- | --- | --- |
| (none) | No `pending_totp_enrollments` row has ever had this id. The source of `BeginSetupAgain`'s insert (amendment 507); a setup token that names no row is `deleted` (amendment 443) | yes (pseudo) | no | server/internal/auth/mfa.go:121-157; server/internal/catalog/repo/queries/mfa.sql:45-62 |
| pending | Row exists, `consumed_at IS NULL`, `expires_at` in the future, `auth_version` equals the user's current value. Setup token usable. | no (BeginSetupAgain takes `(none)` to it) | no | server/internal/catalog/repo/queries/mfa.sql:36-43,45-62; server/internal/auth/mfa.go:31-32,150-160 |
| consumed | `consumed_at` set by a successful enable. | no | yes | server/internal/catalog/repo/queries/mfa.sql:68-75 |
| expired | Not stored. 10 minutes after creation (`totpSetupTokenTTL`), or the user's `auth_version` moved on (the lookup requires equality), so the row can never match again. | no | yes | server/internal/auth/mfa.go:32; server/internal/catalog/repo/queries/mfa.sql:36-43 |
| deleted | Row removed because the same user began setup again (rows of all states for that user are deleted), or the user was removed (cascade; no code deletes users). | no | yes | server/internal/catalog/repo/queries/mfa.sql:64-66; server/internal/auth/mfa.go:145 |

Initial: `(none)`.

## Events

| Event | Trigger (who/what raises it) | Cite |
| --- | --- | --- |
| BeginSetupAgain | The user calls `totp/setup` with a valid `totp_setup` proof (the first setup too): every row of the user is deleted, each its row's step, then the new row is inserted, `(none)` x BeginSetupAgain, in one transaction (amendment 507) | server/internal/auth/mfa.go:121-170 |
| EnableOk | `totp/enable` with this setup token and a correct 6-digit code for the stored secret | server/internal/auth/mfa.go:172-279 |
| EnableBadCode | Same, code wrong | server/internal/auth/mfa.go:200-203 |
| TTLElapses | 10 minutes after creation. No timer or sweeper | server/internal/auth/mfa.go:32,139 |
| AuthVersionBump | Any change of the user's `auth_version` (password change, reset, passkey add/delete, TOTP enable/disable, recovery regenerate) | server/internal/catalog/repo/queries/users.sql:70-96,146-151 |
| ServerRestart | Restart/crash; rows persist; no startup handling | server/internal/auth/mfa.go (no recovery code) |

## Table

Cell grammar: DESIGN.md section 5. Every cell is one or more outcomes (`-> state`, `refused(...)`) and a note after ` — `.

| State | BeginSetupAgain | EnableOk | EnableBadCode | TTLElapses | AuthVersionBump | ServerRestart |
| --- | --- | --- | --- | --- | --- | --- |
| (none) | -> pending ; refused(ErrUserNotFound: the user is not active; nothing written) — the new row with a new id, the encrypted secret, the user's auth_version and expiry now + 10 min, inserted after the user's rows were deleted; the user is checked before the transaction (mfa.go:122-125), so ErrUserNotFound comes before the proof's refusal, security-verification's cell, which is taken first in the transaction (amendment 509) server/internal/auth/mfa.go:121-157; server/internal/catalog/repo/queries/mfa.sql:45-62 | refused(ErrExpiredMFAToken: no row) — server/internal/auth/mfa.go:183-191 | refused(ErrExpiredMFAToken: no row) — server/internal/auth/mfa.go:183-191 | -> (none) — no row | -> (none) — no row | -> (none) — no row |
| pending | -> deleted — (`DeletePendingTOTPEnrollments`, mfa.sql:64-66; the new row is `(none)` x BeginSetupAgain, taken next in the same transaction, amendment 507) | -> consumed — (mfa.sql:68-75 via mfa.go:213) | -> pending — (refused `ErrInvalidMFACode` 401 `auth/mfa-invalid`, mfa.go:200-203; row not consumed) | -> expired — (derived, mfa.sql:36-43) | -> expired — (derived: `auth_version = ?3` no longer matches, mfa.sql:36-43; enable then answers `ErrExpiredMFAToken`, mfa.go:191-197) | -> pending — (no code) |
| consumed | -> deleted — (`DeletePendingTOTPEnrollments`, mfa.sql:64-66; the new row is `(none)` x BeginSetupAgain, taken next in the same transaction, amendment 507) | refused(`ErrExpiredMFAToken`: `consumed_at IS NULL` fails, mfa.sql:36-43; mfa.go:191-197) | refused(`ErrExpiredMFAToken`, same lookup before the code is checked, mfa.go:183-197) | -> consumed — (no change) | -> consumed — (no change) | -> consumed — (no code) |
| expired | -> deleted — (`DeletePendingTOTPEnrollments`, mfa.sql:64-66; the new row is `(none)` x BeginSetupAgain, taken next in the same transaction, amendment 507) | refused(`ErrExpiredMFAToken`, mfa.go:191-197) | refused(`ErrExpiredMFAToken`, mfa.go:191-197) | -> expired — (no change) | -> expired — (no change) | -> expired — (no code) |
| deleted | -> deleted — no row of this id to delete; the begin answers 200 and its new row is `(none)` x BeginSetupAgain (amendment 507) server/internal/auth/mfa.go:145-157 | refused(`ErrExpiredMFAToken`: no row, mfa.go:191-197) | refused(`ErrExpiredMFAToken`, mfa.go:191-197) | -> deleted — (no change) | -> deleted — (no change) | -> deleted — (no code) |

## Unreachable states

None.

## Resolved cells

None: the input matrix had no undecided cell.
