# user-mfa-factors

| | |
|---|---|
| Behaviour source | `migration/inputs/machines/user-mfa-factors.md` (old server at `44d47d07`): its Guards, Writers and Open sections stay the reference for what each transition checks and writes |
| Owner | `internal/auth` (the table is declared there with `table.New("user-mfa-factors", ...)`) |
| Kind | derived |
| State lives in | auth.MFAStatus(totp, passkeys, recovery codes) |
| Only writer | `none (pure function)` |
| Serialized by | nothing: a pure function of facts read in one snapshot |

## States

| State | Meaning | Initial? | Terminal? | Cite |
| --- | --- | --- | --- | --- |
| none | No TOTP credential, no passkeys, no recovery codes. Login is password only. | yes | no | server/internal/catalog/repo/queries/mfa.sql:1-29; server/internal/auth/mfa.go:282-288 (via service.go) |
| totp | TOTP credential exists with 10 recovery codes (8 chars from `ABCDEFGHJKLMNPQRSTUVWXYZ23456789`, stored as hashes); zero passkeys. Login returns an MFA challenge. | no | no | server/internal/auth/totp.go:21-25; server/internal/auth/mfa.go:172-279 |
| totp_passkeys | TOTP plus at least one passkey. Invariant: a passkey never exists without TOTP. | no | no | server/internal/auth/passkeys.go:36-40; server/internal/auth/mfa.go:605-618 |

Initial: `none`.

## Events

| Event | Trigger (who/what raises it) | Cite |
| --- | --- | --- |
| EnableTOTP | `POST /auth/mfa/totp/enable` with valid setup token + code (see pending-totp-enrollment) | server/internal/auth/mfa.go:172-279 |
| DisableTOTP | `POST /auth/mfa/totp/disable` with a `totp_disable` security proof; removes recovery codes, TOTP credential and every passkey | server/internal/auth/mfa.go:281-333 |
| RegenerateRecovery | `POST /auth/mfa/recovery-codes/regenerate` with a `recovery_regenerate` proof | server/internal/auth/mfa.go:335-405 |
| AddPasskey | `POST /auth/mfa/passkeys/verify` with a valid enrollment challenge and a `passkey_mutation` proof (see passkey-ceremony) | server/internal/auth/passkeys.go:324-401 |
| DeleteNonLastPasskey | `DELETE /auth/mfa/passkeys/{id}` with a proof, other passkeys remain | server/internal/auth/passkeys.go:431-481 |
| DeleteLastPasskey | Same, the user's only passkey | server/internal/auth/passkeys.go:431-481 |
| ResetFactors | Admin reset-access or break-glass: deletes passkeys, TOTP credential and recovery codes | server/internal/auth/users.go:403-431 |
| TotpCodeAccepted | A correct, not yet used TOTP code at login or security verify: stores the matched step in `last_used_counter`; a code that matches no step is TotpCodeWrong (amendment 511) | server/internal/catalog/repo/queries/mfa.sql:103-109; server/internal/auth/mfa.go:688-714 |
| TotpCodeReplayed | A correct code whose step is `<= last_used_counter`; a code that matches no step is TotpCodeWrong (amendment 511) | server/internal/catalog/repo/queries/mfa.sql:103-109 |
| TotpCodeWrong | A TOTP code at login MFA verify or security verify that matches no step of the window (wrong length or no step of `-skew..+skew`): decided after the credential lookup and before `UseTOTPCode`; nothing written (amendment 511) | server/internal/auth/mfa.go:688-704; server/internal/auth/totp.go:43-57 |
| PasskeyLoginAccepted | Successful passkey assertion: updates sign count and flags; a sign count that regresses is `passkey-ceremony` VerifyLoginBad and raises no event here (E167, E305) | server/internal/catalog/repo/queries/passkeys.sql:39-50; server/internal/auth/passkeys.go:215-269 |
| ServerRestart | Restart/crash; no handling | n/a in code |

## Table

Cell grammar: DESIGN.md section 5. Every cell is one or more outcomes (`-> state`, `refused(...)`) and a note after ` — `.

| State | EnableTOTP | DisableTOTP | RegenerateRecovery | AddPasskey | DeleteNonLastPasskey | DeleteLastPasskey |
| --- | --- | --- | --- | --- | --- | --- |
| none | -> totp — (mfa.go:210-253: upsert credential, 10 new recovery codes, `auth_version + 1`, revoke all refresh tokens) | refused(`ErrMFANotEnabled`, mfa.go:289-293; HTTP 409/400 mapping at api/auth/mfa.go:270-274) | refused(`ErrMFANotEnabled`, mfa.go:343-346) | refused(`ErrTOTPRequiredForPasskey` at begin (`passkey-ceremony` BeginEnroll, amendment 508), passkeys.go:278-283, and at verify, :341-345) | refused(`ErrPasskeyNotConfigured`: `!status.TOTPEnabled \/\/ status.PasskeyCount == 0`, passkeys.go:440-442) | refused(`ErrPasskeyNotConfigured`, passkeys.go:440-442) |
| totp | -> totp — (credential secret replaced, `credential_version + 1`, `last_used_counter` reset to the enrolment code step, recovery codes regenerated, sessions revoked; mfa.sql:77-101; mfa.go:224-253) | -> none — (mfa.go:297-318; deletes recovery codes, TOTP, passkeys) | -> totp — (mfa.go:356-380) | -> totp_passkeys — (passkeys.go:376-387) | refused(`ErrPasskeyNotConfigured`: count 0, passkeys.go:440-442) | refused(`ErrPasskeyNotConfigured`: count 0, passkeys.go:440-442) |
| totp_passkeys | -> totp_passkeys — (TOTP replaced; passkeys are kept, mfa.go:224-253) | -> none — (mfa.go:303-310) | -> totp_passkeys — (mfa.go:356-380) | -> totp_passkeys — (passkeys.go:376-387; duplicate credentials excluded in the ceremony, passkeys.go:299) | -> totp_passkeys ; refused(ErrPasskeyCredentialNotFound) — (`DeleteUserWebAuthnCredential` + `auth_version + 1`, passkeys.go:449-466; refused when the id names no passkey of the user: the delete matches no row and the transaction, proof included, rolls back, passkeys.sql:52-55, passkeys.go:449-458, 404 at api/auth/passkeys.go:273-274; amendment 486) | -> totp ; refused(ErrPasskeyCredentialNotFound) — (passkeys.go:449-466; refused as DeleteNonLastPasskey when the id names no passkey of the user, passkeys.go:449-458; amendment 486) |

| State | ResetFactors | TotpCodeAccepted | TotpCodeReplayed | TotpCodeWrong | PasskeyLoginAccepted | ServerRestart |
| --- | --- | --- | --- | --- | --- | --- |
| none | -> none — (users.go:420-429, deletes of nothing) | refused(`ErrMFANotEnabled`: no credential row, mfa.go:688-696) | refused(`ErrMFANotEnabled`, mfa.go:688-696) | refused(ErrMFANotEnabled: no credential row; the lookup comes before the code) — server/internal/auth/mfa.go:688-696 | refused(`ErrPasskeyNotConfigured`, passkeys.go:232-234) | -> none — (no code) |
| totp | -> none — (users.go:420-429) | -> totp — (`last_used_counter` raised, mfa.sql:103-109) | refused(`UseTOTPCode` affects 0 rows -> `ErrInvalidMFACode`, mfa.go:706-711) | refused(ErrInvalidMFACode: the code matches no step of the window; nothing written, last_used_counter unchanged) — decided before UseTOTPCode (amendment 511) server/internal/auth/mfa.go:701-703; server/internal/auth/totp.go:43-57 | refused(`ErrPasskeyNotConfigured`: `status.PasskeyCount == 0`, passkeys.go:232-234) | -> totp — (no code) |
| totp_passkeys | -> none — (users.go:420-429) | -> totp_passkeys — (mfa.sql:103-109) | refused(`ErrInvalidMFACode`, mfa.go:706-711) | refused(ErrInvalidMFACode: the code matches no step of the window; nothing written, last_used_counter unchanged) — decided before UseTOTPCode (amendment 511) server/internal/auth/mfa.go:701-703; server/internal/auth/totp.go:43-57 | -> totp_passkeys — (usage update, passkeys.sql:39-50; assurance `passkey`, passkeys.go:268) | -> totp_passkeys — (no code) |

## Unreachable states

None.

## Resolved cells

None: the input matrix had no undecided cell.
