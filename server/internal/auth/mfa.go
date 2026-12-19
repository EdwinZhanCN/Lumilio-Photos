package auth

import "time"

// MFAFacts are the rows the factor machine is a function of, read in one
// snapshot.
type MFAFacts struct {
	TOTPEnabled              bool
	PasskeyCount             int
	RecoveryCodesRemaining   int
	RecoveryCodesGeneratedAt time.Time // the zero time: no code was ever generated
}

// MFAStatus is the status the contract serves (`MFAStatusDTO`).
type MFAStatus struct {
	TOTPEnabled              bool
	PasskeyCount             int
	RecoveryCodesRemaining   int
	RecoveryCodesGeneratedAt time.Time
	AvailableMethods         []string
}

// AssessMFA is user-mfa-factors (derived): the state of the factors, or
// ErrInvalidMFAState when the rows contradict the machine (a passkey or a
// recovery code without TOTP, or a negative count).
func AssessMFA(f MFAFacts) (FacState, MFAStatus, error) {
	if f.PasskeyCount < 0 || f.RecoveryCodesRemaining < 0 {
		return "", MFAStatus{}, ErrInvalidMFAState
	}
	if !f.TOTPEnabled && (f.PasskeyCount > 0 || f.RecoveryCodesRemaining > 0) {
		return "", MFAStatus{}, ErrInvalidMFAState
	}
	st := MFAStatus{
		TOTPEnabled:              f.TOTPEnabled,
		PasskeyCount:             f.PasskeyCount,
		RecoveryCodesRemaining:   f.RecoveryCodesRemaining,
		RecoveryCodesGeneratedAt: f.RecoveryCodesGeneratedAt,
		AvailableMethods:         availableMethods(f),
	}
	switch {
	case !f.TOTPEnabled:
		return FacNone, st, nil
	case f.PasskeyCount == 0:
		return FacTotp, st, nil
	default:
		return FacTotpPasskeys, st, nil
	}
}

func availableMethods(f MFAFacts) []string {
	methods := make([]string, 0, 3)
	if f.TOTPEnabled {
		if f.PasskeyCount > 0 {
			methods = append(methods, MethodPasskey)
		}
		methods = append(methods, MethodTOTP)
		if f.RecoveryCodesRemaining > 0 {
			methods = append(methods, MethodRecoveryCode)
		}
	}
	return methods
}

// FactorsAfter is the state of the factors after event, taken from the
// factor state `from`: the cell's one next state, or its refusal.
func FactorsAfter(from FacState, event FacEvent) (FacState, error) {
	return next(FacTable, from, event)
}

// DecideDisableTOTP is the guard of `DisableTOTP`: only an account with TOTP
// can disable it.
func DecideDisableTOTP(from FacState) error {
	_, err := guard(FacTable, from, FacDisableTOTP, ErrMFANotEnabled)
	return err
}

// DecideRegenerateRecovery is the guard of `RegenerateRecovery`.
func DecideRegenerateRecovery(from FacState) error {
	_, err := guard(FacTable, from, FacRegenerateRecovery, ErrMFANotEnabled)
	return err
}

// DecideAddPasskey is the guard of `AddPasskey`: a passkey is added only to
// an account with TOTP.
func DecideAddPasskey(from FacState) (FacState, error) {
	return guard(FacTable, from, FacAddPasskey, ErrTOTPRequiredForPasskey)
}

// deleteEvent is the event of a passkey delete: `DeleteLastPasskey` when the
// delete leaves no passkey, `DeleteNonLastPasskey` otherwise.
func deleteEvent(passkeyCount int) FacEvent {
	if passkeyCount <= 1 {
		return FacDeleteLastPasskey
	}
	return FacDeleteNonLastPasskey
}

// DecidePasskeyDeletable is the guard of a passkey delete before its proof is
// consumed: the account must have TOTP and a passkey (the cells of none and
// totp only refuse), else ErrPasskeyNotConfigured (legacy:
// passkeys.go:436-442, read before the transaction that consumes the proof).
func DecidePasskeyDeletable(from FacState, passkeyCount int) error {
	_, err := guard(FacTable, from, deleteEvent(passkeyCount), ErrPasskeyNotConfigured)
	return err
}

// DecideDeletePasskey is the guard of the delete itself, after the proof:
// owned says whether the id names one of the user's passkeys, read in the
// transaction before the statement. When it does not, the delete is the
// cell's refusal, ErrPasskeyCredentialNotFound (totp_passkeys x
// DeleteNonLastPasskey and x DeleteLastPasskey: `-> s ; refused`, amendment
// 486), and the transaction, proof included, rolls back. Otherwise the state
// after is the cell's `-> totp_passkeys` or `-> totp`.
func DecideDeletePasskey(from FacState, passkeyCount int, owned bool) (FacState, error) {
	if err := DecidePasskeyDeletable(from, passkeyCount); err != nil {
		return "", err
	}
	event := deleteEvent(passkeyCount)
	if !owned {
		return "", refuse(FacTable, from, event, ErrPasskeyCredentialNotFound)
	}
	return FactorsAfter(from, event)
}

// DecideTOTPUse is the guard of a TOTP code at login or security
// verification, after the credential lookup and before the step is recorded:
// the account must have TOTP, the code must match a step of the window
// (matched false is `TotpCodeWrong`, which writes nothing; amendment 511),
// and that step must be newer than the last one used (`TotpCodeAccepted`,
// `TotpCodeReplayed`).
func DecideTOTPUse(from FacState, matched bool, lastUsedStep, step int64) error {
	event := FacTotpCodeAccepted
	switch {
	case !matched:
		event = FacTotpCodeWrong
	case !TOTPCounterAccepted(lastUsedStep, step):
		event = FacTotpCodeReplayed
	}
	as := ErrInvalidMFACode
	if from == FacNone {
		as = ErrMFANotEnabled // none x TotpCode*: no credential row
	}
	_, err := guard(FacTable, from, event, as)
	return err
}

// ChooseMFAMethod reads the method of a verify request against the methods
// the challenge offered: a method the challenge did not list is an invalid
// code, as is an unknown one.
func ChooseMFAMethod(offered []string, requested string) (string, error) {
	method := NormalizeMFAMethod(requested)
	for _, m := range offered {
		if m == method && method != "" {
			return method, nil
		}
	}
	return "", ErrInvalidMFACode
}

// LoginOptions is the public probe of identifier-first login.
type LoginOptions struct {
	Password bool
	Passkey  bool
}

// DecideLoginOptions answers the probe. Password is always true, and an
// unknown or inactive account looks like a password-only one, so existence is
// not leaked beyond the passkey bit.
func DecideLoginOptions(found, active bool, passkeyCount int) LoginOptions {
	if !found || !active {
		return LoginOptions{Password: true}
	}
	return LoginOptions{Password: true, Passkey: passkeyCount > 0}
}

// TOTPSecretBytes is the length of a new TOTP secret before base32.
const TOTPSecretBytes = 20

// UserHandleBytes is the length of a WebAuthn user handle.
const UserHandleBytes = 32
