# security-verification

| | |
|---|---|
| Behaviour source | `migration/inputs/machines/security-verification.md` (old server at `44d47d07`): its Guards, Writers and Open sections stay the reference for what each transition checks and writes |
| Owner | `internal/auth` (the table is declared there with `table.New("security-verification", ...)`) |
| Kind | persisted |
| State lives in | auth_security_verifications |
| Only writer | `auth/store.SecurityVerifications` |
| Serialized by | the catalog writer: every transition is one write transaction (DESIGN 6.1) |

## States

| State | Meaning | Initial? | Terminal? | Cite |
| --- | --- | --- | --- | --- |
| (none) | No `auth_security_verifications` row has the presented token. The source of `Issue`, and the row a token that names no row is stepped from (amendments 443, 504, 507) | yes (pseudo) | no | server/internal/auth/mfa.go:415-493; server/internal/catalog/repo/queries/security_verifications.sql:1-21 |
| issued | Row exists, `consumed_at IS NULL`, `expires_at` in the future, user's `auth_version` unchanged. | no (Issue takes `(none)` to it) | no | server/internal/catalog/repo/queries/security_verifications.sql:1-31; server/internal/auth/mfa.go:33,415-493 |
| consumed | `consumed_at` set by exactly one mutation. | no | yes | server/internal/catalog/repo/queries/security_verifications.sql:32-41 |
| expired | Not stored: 5 minutes after issue, or the user's `auth_version` moved (lookup requires equality). | no | yes | server/internal/auth/mfa.go:33; server/internal/catalog/repo/queries/security_verifications.sql:22-31 |

Initial: `(none)`.

## Events

| Event | Trigger (who/what raises it) | Cite |
| --- | --- | --- |
| ConsumeMatching | The mutation whose purpose equals the row's purpose runs with the token | server/internal/auth/mfa.go:495-525 |
| ConsumeWrongPurpose | A mutation of another purpose presents the token | server/internal/auth/mfa.go:495-525 |
| TTLElapses | 5 minutes after issue; no sweeper | server/internal/auth/mfa.go:33,439 |
| AuthVersionBump | Any change of the user's `auth_version`, including by the very mutation that consumed another proof | server/internal/catalog/repo/queries/users.sql:70-96,146-151 |
| ReusePresented | Same token presented again after consumption | server/internal/auth/mfa.go:495-525 |
| ServerRestart | Restart/crash; no handling | server/internal/auth/mfa.go (no recovery code) |
| Issue | `POST /api/v1/auth/security/verify` by a signed-in user with the current password and, while TOTP is on, a TOTP or recovery code: inserts the proof for the purpose with the user's auth_version and expiry now + 5 min, in the transaction that consumes the factor. The current password is compared before the transaction (mfa.go:420-422), after the active-user check and before the purpose (amendment 509); the factor's own refusal is its machine's cell (`user-mfa-factors` TotpCodeWrong and TotpCodeReplayed, `recovery-code` Consume), taken first in the same transaction and answered `ErrInvalidSecurityProof` (mfa.go:444-462) (amendments 507, 511) | server/internal/auth/mfa.go:415-493; server/internal/api/auth/mfa.go:83-122 |

## Table

Cell grammar: DESIGN.md section 5. Every cell is one or more outcomes (`-> state`, `refused(...)`) and a note after ` — `.

| State | ConsumeMatching | ConsumeWrongPurpose | TTLElapses | AuthVersionBump | ReusePresented | ServerRestart |
| --- | --- | --- | --- | --- | --- | --- |
| (none) | refused(ErrInvalidSecurityProof: no row has the token) — server/internal/catalog/repo/queries/security_verifications.sql:22-31; server/internal/auth/mfa.go:495-512 | refused(ErrInvalidSecurityProof: no row has the token) — server/internal/catalog/repo/queries/security_verifications.sql:22-31; server/internal/auth/mfa.go:495-512 | -> (none) — no row, nothing written | -> (none) — no row, nothing written | refused(ErrInvalidSecurityProof: no row has the token) — server/internal/catalog/repo/queries/security_verifications.sql:22-31; server/internal/auth/mfa.go:495-512 | -> (none) — no row, nothing written |
| issued | -> consumed — (security_verifications.sql:32-41 via mfa.go:508-523) | refused(`ErrInvalidSecurityProof` 401: lookup has `purpose = ?4`, security_verifications.sql:22-31; mfa.go:507-513) — -> stays issued | -> expired — (derived, security_verifications.sql:22-31) | -> expired — (derived, `auth_version = ?3`, security_verifications.sql:22-31) | -> consumed — (same as ConsumeMatching: the first presentation is the consumption, mfa.go:495-525) | -> issued — (no code) |
| consumed | refused(`ErrInvalidSecurityProof`: `consumed_at IS NULL` fails, security_verifications.sql:22-31) | refused(`ErrInvalidSecurityProof`) | -> consumed — (no change) | -> consumed — (no change) | refused(`ErrInvalidSecurityProof`, mfa.go:507-513) | -> consumed — (no code) |
| expired | refused(`ErrInvalidSecurityProof`, security_verifications.sql:22-31) | refused(`ErrInvalidSecurityProof`) | -> expired — (no change) | -> expired — (no change) | refused(`ErrInvalidSecurityProof`) | -> expired — (no code) |

Added column: Issue, the proof's insert, stepped from `(none)` (DESIGN 5.3, amendment 507).

| State | Issue |
| --- | --- |
| (none) | -> issued ; refused(ErrUserNotFound: the user is not active; nothing written) ; refused(ErrInvalidCurrentSecret: the current password does not match the stored hash; nothing written) ; refused(ErrInvalidSecurityProof: the purpose is none of totp_setup, totp_disable, recovery_regenerate, passkey_mutation; nothing written) ; refused(ErrInvalidSecurityProof: TOTP is on and the method is neither totp nor recovery_code; nothing written) — refusals in this order; auth/mfa-invalid 401 for the last three; the password is compared before the transaction (amendment 509) server/internal/auth/mfa.go:416-425,444-475; server/internal/api/auth/mfa.go:113-117 |
| issued | -> issued — Issue inserts a new row, `(none)` x Issue; an existing proof is not changed (E245) |
| consumed | -> consumed — Issue inserts a new row, `(none)` x Issue; an existing proof is not changed (E245) |
| expired | -> expired — Issue inserts a new row, `(none)` x Issue; an existing proof is not changed (E245) |

## Unreachable states

None.

## Resolved cells

None: the input matrix had no undecided cell.
