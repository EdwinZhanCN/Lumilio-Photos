package store

import (
	"errors"
	"fmt"

	"lumilio.dev/server/internal/auth"
	"lumilio.dev/server/internal/kernel/db"
)

// factorFacts reads the rows user-mfa-factors is a function of, in the
// caller's snapshot or transaction.
func factorFacts(q db.Query, id auth.UserID) (auth.MFAFacts, error) {
	var f auth.MFAFacts
	uid := int64(id)
	totp, err := countTOTPCredentials(q, countTOTPCredentialsParams{UserID: uid})
	if err != nil {
		return f, err
	}
	f.TOTPEnabled = totp.Count > 0
	passkeys, err := countPasskeys(q, countPasskeysParams{UserID: uid})
	if err != nil {
		return f, err
	}
	f.PasskeyCount = int(passkeys.Count)
	unused, err := countUnusedRecoveryCodes(q, countUnusedRecoveryCodesParams{UserID: uid})
	if err != nil {
		return f, err
	}
	f.RecoveryCodesRemaining = int(unused.Count)
	at, err := recoveryCodesGeneratedAt(q, recoveryCodesGeneratedAtParams{UserID: uid})
	if err != nil && !errors.Is(err, db.ErrNoRows) {
		return f, err
	}
	if at.CreatedAt.Valid {
		f.RecoveryCodesGeneratedAt = at.CreatedAt.Time
	}
	return f, nil
}

// assess is factorFacts and auth.AssessMFA.
func assess(q db.Query, id auth.UserID) (auth.FacState, auth.MFAStatus, error) {
	f, err := factorFacts(q, id)
	if err != nil {
		return "", auth.MFAStatus{}, err
	}
	return auth.AssessMFA(f)
}

// Factors is user-mfa-factors: derived, written by nobody. It reads the rows
// of the TOTP credential, the passkeys and the recovery codes.
type Factors struct{}

// Status is the MFA status of a user, auth.ErrInvalidMFAState when the rows
// contradict the machine.
func (Factors) Status(id auth.UserID) db.Read[auth.MFAStatus] {
	return func(q db.Query) (auth.MFAStatus, error) {
		_, st, err := assess(q, id)
		return st, err
	}
}

// Facts is the raw facts, for a caller that decides itself (the login).
func (Factors) Facts(id auth.UserID) db.Read[auth.MFAFacts] {
	return func(q db.Query) (auth.MFAFacts, error) { return factorFacts(q, id) }
}

// TOTPCredential is the stored credential of a user.
type TOTPCredential struct {
	SecretCiphertext []byte
	LastUsedStep     int64
	Found            bool
}

// TOTP reads the credential of a user: the sealed secret a code is checked
// against, and the last step used.
func (Factors) TOTP(id auth.UserID) db.Read[TOTPCredential] {
	return func(q db.Query) (TOTPCredential, error) {
		r, err := totpCredential(q, totpCredentialParams{UserID: int64(id)})
		if errors.Is(err, db.ErrNoRows) {
			return TOTPCredential{}, nil
		}
		c := TOTPCredential{SecretCiphertext: r.SecretCiphertext, LastUsedStep: r.LastUsedCounter}
		c.Found = err == nil
		return c, err
	}
}

// useTOTP is the TOTP use of user-mfa-factors after the credential lookup:
// a code that matched no step of the window is `TotpCodeWrong` and a step not
// newer than the last one used `TotpCodeReplayed`, both
// auth.ErrInvalidMFACode with nothing written (amendment 511); otherwise
// `TotpCodeAccepted` records the step.
func useTOTP(tx db.Tx, id auth.UserID, matched bool, step int64) error {
	state, _, err := assess(tx, id)
	if err != nil {
		return err
	}
	last, err := totpLastUsedCounter(tx, totpLastUsedCounterParams{UserID: int64(id)})
	if errors.Is(err, db.ErrNoRows) {
		return auth.ErrMFANotEnabled
	}
	if err != nil {
		return err
	}
	if err := auth.DecideTOTPUse(state, matched, last.LastUsedCounter, step); err != nil {
		return err
	}
	res, err := useTOTPStep(tx, useTOTPStepParams{UserID: int64(id), LastUsedCounter: step, LastUsedAt: db.TimeOf(tx.Now())})
	if err != nil {
		return err
	}
	if n, _ := res.RowsAffected(); n != 1 {
		return auth.ErrInvalidMFACode
	}
	return nil
}

// useRecoveryCode is the cell `Consume` of recovery-code: an unused code of
// the user with this hash becomes used; any other is auth.ErrInvalidMFACode
// joined with its cell's refusal (a code no row has is `deleted`, amendment
// 443). An empty hash is refused from the request alone, before the lookup,
// with the miss's own sentinel (amendment 509: no outcome).
func useRecoveryCode(tx db.Tx, id auth.UserID, hash string) error {
	if hash == "" {
		return auth.ErrInvalidMFACode
	}
	used, err := recoveryCodeUsedAt(tx, recoveryCodeUsedAtParams{UserID: int64(id), CodeHash: hash})
	found := err == nil
	if err != nil && !errors.Is(err, db.ErrNoRows) {
		return err
	}
	to, err := auth.DecideConsumeRecoveryCode(found, used.UsedAt.Valid)
	if err != nil {
		return err
	}
	if to != auth.RecUsed {
		return fmt.Errorf("auth: recovery-code: Consume leads to %s, not used", to)
	}
	res, err := consumeRecoveryCode(tx, consumeRecoveryCodeParams{UserID: int64(id), CodeHash: hash, UsedAt: db.TimeOf(tx.Now())})
	if err != nil {
		return err
	}
	if n, _ := res.RowsAffected(); n != 1 {
		return auth.ErrInvalidMFACode
	}
	return nil
}

// replaceRecoveryCodes is `ReplaceSet` (amendment 507): each stored code of
// the user is its own step, `-> deleted`, and the set is deleted; then each
// new hash is `(none)` x ReplaceSet, inserted in the state the cell names.
func replaceRecoveryCodes(tx db.Tx, id auth.UserID, hashes []string) error {
	old, err := listRecoveryCodes(tx, listRecoveryCodesParams{UserID: int64(id)})
	if err != nil {
		return err
	}
	for _, r := range old {
		to, err := auth.DecideDropRecoveryCode(auth.RecoveryStateOf(r.UsedAt.Valid))
		if err != nil {
			return err
		}
		if to != auth.RecDeleted {
			return fmt.Errorf("auth: recovery-code: ReplaceSet leads code %d to %s, not deleted", r.RecoveryCodeID, to)
		}
	}
	if err := deleteRecoveryCodes(tx, deleteRecoveryCodesParams{UserID: int64(id)}); err != nil {
		return err
	}
	now := db.TimeOf(tx.Now())
	for _, h := range hashes {
		to, err := auth.DecideReplaceSet()
		if err != nil {
			return err
		}
		used, err := auth.RecoveryUsed(to)
		if err != nil {
			return err
		}
		var usedAt db.Time
		if used {
			usedAt = now
		}
		if err := insertRecoveryCode(tx, insertRecoveryCodeParams{UserID: int64(id), CodeHash: h, CreatedAt: now, UsedAt: usedAt}); err != nil {
			return err
		}
	}
	return nil
}

// RecoveryCodes is the only writer of user_mfa_recovery_codes: machine
// recovery-code. Its writes are the steps of the compositions below
// (`ReplaceSet` in EnableTOTP and RegenerateRecoveryCodes, `DropSet` in
// DisableTOTP and a reset, `Consume` in a login and a security proof).
type RecoveryCodes struct{}

// Remaining is the number of unused codes of the user.
func (RecoveryCodes) Remaining(id auth.UserID) db.Read[int] {
	return func(q db.Query) (int, error) {
		f, err := factorFacts(q, id)
		return f.RecoveryCodesRemaining, err
	}
}

// Regenerate is `RegenerateRecovery` (and `ReplaceSet`): TOTP must be on and a
// `recovery_regenerate` proof is consumed; the set is replaced by hashes,
// auth_version advances and every refresh token is revoked.
func (RecoveryCodes) Regenerate(user auth.UserID, securityToken string, hashes []string) db.Write[Changed] {
	return func(tx db.Tx) (Changed, error) {
		if err := securityMutation(tx, user, securityToken, auth.PurposeRecoveryRegenerate, auth.DecideRegenerateRecovery); err != nil {
			return Changed{}, err
		}
		if err := replaceRecoveryCodes(tx, user, hashes); err != nil {
			return Changed{}, err
		}
		return finishMutation(tx, user)
	}
}
