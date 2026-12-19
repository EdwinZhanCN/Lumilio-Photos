# login-challenge

| | |
|---|---|
| Behaviour source | `migration/inputs/machines/login-challenge.md` (old server at `44d47d07`): its Guards, Writers and Open sections stay the reference for what each transition checks and writes |
| Owner | `internal/auth` (the table is declared there with `table.New("login-challenge", ...)`) |
| Kind | memory |
| State lives in | stateless signed token (claims) |
| Only writer | `ops.Challenges` |
| Serialized by | nothing: a pure function of facts read in one snapshot |

## States

| State | Meaning | Initial? | Terminal? | Cite |
| --- | --- | --- | --- | --- |
| anonymous | No credential presented yet. | yes | no | server/internal/auth/service.go:257 |
| mfa_pending | Password verified, TOTP enabled: client holds an MFA challenge token valid 5 minutes, listing `mfa_methods` (`passkey`, `totp`, `recovery_code` subset). | no | no | server/internal/auth/service.go:282-288; server/internal/auth/mfa.go:31,584-602,605-664 |
| password_change_pending | Password verified but `users.password_change_required = 1`: client holds a password-change token valid 10 minutes. Checked before MFA. | no | no | server/internal/auth/service.go:273-275; server/internal/auth/password_change.go:16-19,28-51 |
| session_issued | Access token + refresh cookie issued (see refresh-token-session). Challenge tokens are not invalidated by this. | no | yes | server/internal/auth/service.go:299-300; server/internal/auth/mfa.go:581 |

Initial: `anonymous`.

## Events

| Event | Trigger (who/what raises it) | Cite |
| --- | --- | --- |
| PasswordOkPlain | Username + password correct, no password change required, TOTP not enabled | server/internal/auth/service.go:257-300 |
| PasswordOkMFA | Same but TOTP enabled | server/internal/auth/service.go:282-288 |
| PasswordOkChangeRequired | Same but `password_change_required` (set by admin reset or break-glass) | server/internal/auth/service.go:273-275 |
| PasswordBad | Unknown username, inactive user, or wrong bcrypt password: all answer `auth/invalid-credentials` 401 | server/internal/auth/service.go:259-271; server/internal/api/auth/signin.go:158-162 |
| MFAVerifyOk | `POST /auth/mfa/verify` with a valid token and an unused TOTP code or unused recovery code | server/internal/auth/mfa.go:527-582 |
| MFAVerifyBad | Wrong/replayed code, method not in the token's `methods`, token for a user whose `auth_version` changed or who is inactive, or TOTP disabled meanwhile | server/internal/auth/mfa.go:527-572 |
| ChallengeExpires | 5 minutes (MFA) or 10 minutes (password change) elapse. Checked only when the token is presented | server/internal/auth/mfa.go:31,755-775; server/internal/auth/password_change.go:17,53-68 |
| PasswordChangeOk | Valid token + policy-compliant new password; conditional UPDATE succeeds | server/internal/auth/password_change.go:73-106 |
| PasswordChangeBad | Invalid/expired/replayed token, or weak password (`ErrWeakPassword` 400) | server/internal/auth/password_change.go:73-100; server/internal/api/auth/signin.go:184-193 |
| SecurityMutation | Any `auth_version` bump for the user (TOTP enable/disable, recovery regenerate, passkey add/delete, password change, admin reset) while a token is outstanding | server/internal/catalog/repo/queries/users.sql:70-96,146-151 |
| ServerRestart | Restart or crash. Tokens remain verifiable (key file persists); no handling | server/internal/auth/service.go:158-168 |

## Table

Cell grammar: DESIGN.md section 5. Every cell is one or more outcomes (`-> state`, `refused(...)`) and a note after ` — `.

Pending tokens are not tracked, so a new login from any state starts an independent attempt and leaves older tokens valid until their own TTL.

| State | PasswordOkPlain | PasswordOkMFA | PasswordOkChangeRequired | PasswordBad | MFAVerifyOk | MFAVerifyBad |
| --- | --- | --- | --- | --- | --- | --- |
| anonymous | -> session_issued — (service.go:290-300) | -> mfa_pending — (service.go:282-288) | -> password_change_pending — (service.go:273-275) | refused(`ErrUserNotFound`/`ErrInvalidPassword` -> `auth/invalid-credentials`, service.go:259-271) | refused(no token to present: `ErrInvalidMFAToken`, mfa.go:755-775) | refused(`ErrInvalidMFAToken`, mfa.go:755-775) |
| mfa_pending | -> session_issued — (new independent attempt; the earlier token stays valid, service.go:290-300) | -> mfa_pending — (new token issued; older stays valid, mfa.go:584-602) | -> password_change_pending — (service.go:273-275) | refused(service.go:259-271; pending token unaffected) | -> session_issued ; refused(challenge already used: another verification of the token holds its reservation) ; refused(auth/rate-limited: the spent-token ledger is full of unexpired entries) — (mfa.go:581; the token's id is reserved in ops.Challenges before the transaction and released when no session is issued; DESIGN 6.4, amendments 426, 508) | -> mfa_pending — (token not consumed; attempt refused with `auth/mfa-invalid` 401, mfa.go:527-572, api/auth/mfa.go:151-158) |
| password_change_pending | -> session_issued — only if `password_change_required` was cleared meanwhile (service.go:273-300) | -> mfa_pending — (service.go:282-288 when flag cleared) | -> password_change_pending — (new token, service.go:273-275) | refused(service.go:259-271) | refused(no mfa token held; `ErrInvalidMFAToken`, mfa.go:755-775) | refused(`ErrInvalidMFAToken`, mfa.go:755-775) |
| session_issued | -> session_issued — (another session row, service.go:300) | -> mfa_pending — (service.go:282-288) | -> password_change_pending — (service.go:273-275) | refused(service.go:259-271; existing session unaffected) | refused(challenge already used) — accepted open item (questions.md E): a challenge is single-use per successful verification. Old cell: -> session_issued (second session from the same, unconsumed token with a fresh code; TOTP replay blocked by counter, mfa.sql:103-109) | refused(mfa.go:527-572) |

| State | ChallengeExpires | PasswordChangeOk | PasswordChangeBad | SecurityMutation | ServerRestart |
| --- | --- | --- | --- | --- | --- |
| anonymous | refused(nothing to expire) ; -> anonymous — -> anonymous (no code) | refused(`ErrInvalidPasswordChangeToken`, password_change.go:53-68) | refused(`ErrInvalidPasswordChangeToken` -> 401, signin.go:190-192) | -> anonymous — (no tokens outstanding) | -> anonymous — (no code) |
| mfa_pending | -> anonymous — (`ErrExpiredMFAToken` when presented, mfa.go:765-767; HTTP `auth/mfa-invalid`) | refused(wrong token purpose, mfa token has `Purpose` `mfa_login`; `parsePasswordChangeToken` rejects, password_change.go:64) | refused(password_change.go:64) | -> anonymous — (`user.AuthVersion != claims.AuthVersion` -> `ErrInvalidMFAToken`, mfa.go:537-539) | -> mfa_pending — (token still verifiable, no handling) |
| password_change_pending | -> anonymous — (`ErrInvalidPasswordChangeToken` after TTL: jwt parse error, password_change.go:60-62) | -> session_issued — (password_change.go:73-105; also revokes all refresh tokens, :96) | -> password_change_pending — (token not consumed on failure, except weak password which fails before the UPDATE, password_change.go:78-81) | -> anonymous — (SQL needs `auth_version = ?2`, users.sql:94; no row -> `ErrInvalidPasswordChangeToken`, password_change.go:91-93) | -> password_change_pending — (no handling) |
| session_issued | -> session_issued — (no effect on the issued session) | refused(single use: after success `password_change_required = false` and `auth_version` advanced, users.sql:87-96) | refused(same, users.sql:94-95) | -> session_issued — (issued refresh rows are revoked by the mutation; see refresh-token-session) | -> session_issued — (rows persist) |

## Unreachable states

None.

## Resolved cells

| State | Event | Outcome | Decided by |
|---|---|---|---|
| session_issued | MFAVerifyOk | `refused(challenge already used)` | accepted open item (questions.md E, migration/QUESTIONS.md): a challenge is single-use per successful verification |
