# passkey-ceremony

| | |
|---|---|
| Behaviour source | `migration/inputs/machines/passkey-ceremony.md` (old server at `44d47d07`): its Guards, Writers and Open sections stay the reference for what each transition checks and writes |
| Owner | `internal/auth` (the table is declared there with `table.New("passkey-ceremony", ...)`) |
| Kind | memory |
| State lives in | ops.Ceremonies (bounded map, TTL) |
| Only writer | `ops.Ceremonies` |
| Serialized by | one `cell.Cell` (leaf critical section, no wait inside; DESIGN 6.4) |

## States

| State | Meaning | Initial? | Terminal? | Cite |
| --- | --- | --- | --- | --- |
| idle | Client holds no challenge. | yes | no | server/internal/auth/passkeys.go:178 |
| login_challenge | A `passkey_login` challenge token (options JSON + token) was handed out. | no | no | server/internal/auth/passkeys.go:178-212,26-27 |
| enroll_challenge | A `passkey_enroll` challenge token was handed out to a signed-in user who already has TOTP. | no | no | server/internal/auth/passkeys.go:271-322 |
| completed | A ceremony finished: session issued (login) or credential added (enrolment). The token is not invalidated by the server. | no | yes | server/internal/auth/passkeys.go:259-268,371-399 |

Initial: `idle`.

## Events

| Event | Trigger (who/what raises it) | Cite |
| --- | --- | --- |
| BeginLogin | `POST /auth/passkeys/login/options` for an active user with TOTP and at least one passkey, on a passkey-capable origin | server/internal/auth/passkeys.go:178-212,491-517; server/internal/api/auth/passkeys.go:79-102 |
| VerifyLoginOk | `POST /auth/passkeys/login/verify` with a valid challenge token and a valid assertion | server/internal/auth/passkeys.go:215-269 |
| VerifyLoginBad | Same, invalid/expired token, wrong user state, bad assertion, a regressing non-zero sign count (E167) | server/internal/auth/passkeys.go:215-257 |
| BeginEnroll | `POST /auth/mfa/passkeys/options` (signed-in, TOTP enabled) | server/internal/auth/passkeys.go:271-322 |
| VerifyEnrollOk | `POST /auth/mfa/passkeys/verify` with token, attestation and a `passkey_mutation` security proof | server/internal/auth/passkeys.go:324-401 |
| VerifyEnrollBad | Invalid/expired token, user mismatch, TOTP missing, bad attestation, or missing/invalid proof | server/internal/auth/passkeys.go:324-370 |
| ChallengeExpires | 10 minutes after issue; checked only when the token is presented | server/internal/auth/passkeys.go:674-696 |
| AuthVersionBump | The user's `auth_version` changes while the token is outstanding | server/internal/auth/passkeys.go:225-227,336-339 |
| ServerRestart | Restart/crash. Tokens stay verifiable (key file persists); no handling | server/internal/auth/service.go:158-168 |

## Table

Cell grammar: DESIGN.md section 5. Every cell is one or more outcomes (`-> state`, `refused(...)`) and a note after ` — `.

| State | BeginLogin | VerifyLoginOk | VerifyLoginBad | BeginEnroll | VerifyEnrollOk |
| --- | --- | --- | --- | --- | --- |
| idle | -> login_challenge ; refused(ErrPasskeyNotConfigured: no active user has the username, or the user has no TOTP or no passkey, or passkeys are off or the origin cannot hold one, or the library refuses; auth/invalid-credentials 401; no token issued) — (passkeys.go:198-212); server/internal/auth/passkeys.go:184-195,491-517,698-716; server/internal/api/auth/passkeys.go:93-98; amendment 508 | refused(`ErrInvalidPasskeyChallenge`: no token, passkeys.go:674-696; HTTP `auth/invalid-credentials` 401, api/auth/passkeys.go:135-142) | refused(`ErrInvalidPasskeyChallenge`, passkeys.go:674-696) | -> enroll_challenge ; refused(ErrUserNotFound: the user is not active) ; refused(ErrTOTPRequiredForPasskey: no TOTP, 400) ; refused(ErrPasskeyNotConfigured: passkeys are off or the origin cannot hold one) — (passkeys.go:306-322); refusals in this order; server/internal/auth/passkeys.go:272-293; server/internal/api/auth/passkeys.go:195-197; amendment 508 | refused(`ErrInvalidPasskeyChallenge`, HTTP 400, passkeys.go:674-696; api/auth/passkeys.go:231-235) |
| login_challenge | -> login_challenge ; refused(ErrPasskeyNotConfigured: no active user has the username, or the user has no TOTP or no passkey, or passkeys are off or the origin cannot hold one, or the library refuses; auth/invalid-credentials 401; no token issued) — (new independent token; older one stays valid until its TTL, passkeys.go:198-212); server/internal/auth/passkeys.go:184-195,491-517,698-716; server/internal/api/auth/passkeys.go:93-98; amendment 508 | -> completed ; refused(challenge already used: another verification of the token holds its reservation) ; refused(auth/rate-limited: the spent-token ledger is full of unexpired entries) — (passkeys.go:259-268; the token's id is reserved in ops.Challenges before the transaction and released when no session is issued; DESIGN 6.4, amendments 426, 508) | -> login_challenge — (attempt refused 401; rate limits apply, api/auth/passkeys.go:123-132) | -> enroll_challenge ; refused(ErrUserNotFound: the user is not active) ; refused(ErrTOTPRequiredForPasskey: no TOTP, 400) ; refused(ErrPasskeyNotConfigured: passkeys are off or the origin cannot hold one) — (separate purpose, passkeys.go:306-322); refusals in this order; server/internal/auth/passkeys.go:272-293; server/internal/api/auth/passkeys.go:195-197; amendment 508 | refused(`ErrInvalidPasskeyChallenge`: `claims.Purpose != expectedPurpose`, passkeys.go:692-694) |
| enroll_challenge | -> login_challenge ; refused(ErrPasskeyNotConfigured: no active user has the username, or the user has no TOTP or no passkey, or passkeys are off or the origin cannot hold one, or the library refuses; auth/invalid-credentials 401; no token issued) — (passkeys.go:198-212); server/internal/auth/passkeys.go:184-195,491-517,698-716; server/internal/api/auth/passkeys.go:93-98; amendment 508 | refused(`ErrInvalidPasskeyChallenge`: purpose mismatch, passkeys.go:692-694) | refused(purpose mismatch, passkeys.go:692-694) | -> enroll_challenge ; refused(ErrUserNotFound: the user is not active) ; refused(ErrTOTPRequiredForPasskey: no TOTP, 400) ; refused(ErrPasskeyNotConfigured: passkeys are off or the origin cannot hold one) — (new token; older stays valid, passkeys.go:306-322); refusals in this order; server/internal/auth/passkeys.go:272-293; server/internal/api/auth/passkeys.go:195-197; amendment 508 | -> completed — (passkeys.go:371-399; proof consumed, `auth_version + 1`) |
| completed | -> login_challenge ; refused(ErrPasskeyNotConfigured: no active user has the username, or the user has no TOTP or no passkey, or passkeys are off or the origin cannot hold one, or the library refuses; auth/invalid-credentials 401; no token issued) — (passkeys.go:198-212); server/internal/auth/passkeys.go:184-195,491-517,698-716; server/internal/api/auth/passkeys.go:93-98; amendment 508 | refused(challenge already used) — accepted open item (questions.md E): the token id is recorded after a success and its reuse is refused. Old cell: -> completed (login token not consumed: a second valid assertion mints another session, passkeys.go:215-269) | -> completed — (no state change; refused 401) | -> enroll_challenge ; refused(ErrUserNotFound: the user is not active) ; refused(ErrTOTPRequiredForPasskey: no TOTP, 400) ; refused(ErrPasskeyNotConfigured: passkeys are off or the origin cannot hold one) — (passkeys.go:306-322); refusals in this order; server/internal/auth/passkeys.go:272-293; server/internal/api/auth/passkeys.go:195-197; amendment 508 | refused(`ErrInvalidPasskeyChallenge`: `AuthVersion` moved by the first enrolment, passkeys.go:337-339) |

| State | VerifyEnrollBad | ChallengeExpires | AuthVersionBump | ServerRestart |
| --- | --- | --- | --- | --- |
| idle | refused(`ErrInvalidPasskeyChallenge`, passkeys.go:674-696) | -> idle — (no change) | -> idle — (no change) | -> idle — (no code) |
| login_challenge | refused(purpose mismatch, passkeys.go:692-694) | -> idle — (`ErrExpiredPasskeyChallenge` when presented; HTTP `auth/invalid-credentials`, passkeys.go:679-681; api/auth/passkeys.go:135-141) | -> idle — (`ErrInvalidPasskeyChallenge`, passkeys.go:225-227) | -> login_challenge — (no code) |
| enroll_challenge | -> enroll_challenge — (400 `ErrInvalidPasskeyChallenge`/`ErrExpiredPasskeyChallenge`/`ErrTOTPRequiredForPasskey`, or 401 `ErrInvalidSecurityProof` with the transaction rolled back so the token still works, passkeys.go:324-376; api/auth/passkeys.go:231-238) | -> idle — (`ErrExpiredPasskeyChallenge` -> 400, passkeys.go:679-681) | -> idle — (`ErrInvalidPasskeyChallenge`, passkeys.go:337-339) | -> enroll_challenge — (no code) |
| completed | -> completed — (no change) | -> completed — (no change) | -> completed — (no change) | -> completed — (no code) |

## Unreachable states

None.

## Resolved cells

| State | Event | Outcome | Decided by |
|---|---|---|---|
| completed | VerifyLoginOk | `refused(challenge already used)` | accepted open item (questions.md E, migration/QUESTIONS.md): the token id is recorded after a success and its reuse is refused |
