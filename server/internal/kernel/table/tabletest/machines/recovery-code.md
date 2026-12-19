# recovery-code

| | |
|---|---|
| Behaviour source | `migration/inputs/machines/recovery-code.md` (old server at `44d47d07`): its Guards, Writers and Open sections stay the reference for what each transition checks and writes |
| Owner | `internal/auth` (the table is declared there with `table.New("recovery-code", ...)`) |
| Kind | persisted |
| State lives in | user_mfa_recovery_codes |
| Only writer | `auth/store.RecoveryCodes` |
| Serialized by | the catalog writer: every transition is one write transaction (DESIGN 6.1) |

## States

| State | Meaning | Initial? | Terminal? | Cite |
| --- | --- | --- | --- | --- |
| (none) | No `user_mfa_recovery_codes` row has ever had this id. The source of `ReplaceSet`'s inserts (amendment 507); a presented code that names no row is `deleted` (amendment 443) | yes (pseudo) | no | server/internal/auth/mfa.go:232-243,359-371; server/internal/catalog/repo/queries/mfa.sql:119-121 |
| unused | `used_at IS NULL`; counts toward `recovery_codes_remaining`. | no (ReplaceSet takes `(none)` to it) | no | server/internal/catalog/repo/queries/mfa.sql:119-121,1-29 |
| used | `used_at` set by a successful consumption. Row kept until the whole set is replaced. | no | no (removed with its set) | server/internal/catalog/repo/queries/mfa.sql:123-128 |
| deleted | Row removed when the set is regenerated, TOTP is disabled, or access is reset. | no | yes | server/internal/catalog/repo/queries/mfa.sql:115-117 |

Initial: `(none)`.

## Events

| Event | Trigger (who/what raises it) | Cite |
| --- | --- | --- |
| Consume | Correct code presented at MFA login or at security verification | server/internal/auth/mfa.go:716-739,436-460 |
| ConsumeAgain | The same code presented again | server/internal/catalog/repo/queries/mfa.sql:123-128 |
| ReplaceSet | `EnableTOTP` or `RegenerateRecoveryCodes`: delete all rows of the user, insert 10 new hashes; each old row is its row's step, each of the ten new rows `(none)` x ReplaceSet, taken after the deletes in the same transaction (amendment 507) | server/internal/auth/mfa.go:232-243,359-371 |
| DropSet | `DisableTOTP`, admin reset-access, break-glass | server/internal/auth/mfa.go:300; server/internal/auth/users.go:426 |
| ServerRestart | Restart/crash; no handling | n/a in code |

## Table

Cell grammar: DESIGN.md section 5. Every cell is one or more outcomes (`-> state`, `refused(...)`) and a note after ` — `.

| State | Consume | ConsumeAgain | ReplaceSet | DropSet | ServerRestart |
| --- | --- | --- | --- | --- | --- |
| (none) | refused(ErrInvalidMFACode: no row) — server/internal/auth/mfa.go:728-735 | refused(ErrInvalidMFACode: no row) — server/internal/auth/mfa.go:728-735 | -> unused — (CreateUserRecoveryCode, ten new rows after the user's rows were deleted) server/internal/auth/mfa.go:232-243,359-371; server/internal/catalog/repo/queries/mfa.sql:119-121 | -> (none) — no row | -> (none) — no row |
| unused | -> used — (mfa.sql:123-128 via mfa.go:728-735) | -> used — (this is the first consumption; same statement, mfa.sql:123-128) | -> deleted — (mfa.sql:115-117; the new set is `(none)` x ReplaceSet, amendment 507) | -> deleted — (mfa.sql:115-117) | -> unused — (no code) |
| used | refused(`ErrInvalidMFACode`: `used_at IS NULL` fails, `sql.ErrNoRows`, mfa.sql:123-128; mfa.go:728-735) | refused(`ErrInvalidMFACode`, mfa.go:728-735) | -> deleted — (mfa.sql:115-117; the new set is `(none)` x ReplaceSet, amendment 507) | -> deleted — (mfa.sql:115-117) | -> used — (no code) |
| deleted | refused(`ErrInvalidMFACode`: no row, mfa.go:728-735) | refused(`ErrInvalidMFACode`) | -> deleted — (no change; new rows are different instances) | -> deleted — (no change) | -> deleted — (no code) |

## Unreachable states

None.

## Resolved cells

None: the input matrix had no undecided cell.
