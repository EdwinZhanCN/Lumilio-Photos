package ops

import (
	"encoding/base64"
	"errors"
	"fmt"
	"strings"
	"time"

	"lumilio.dev/server/internal/auth"
	"lumilio.dev/server/internal/auth/store"
	"lumilio.dev/server/internal/kernel/wait"
)

// StatusResult is the MFA status after a security mutation, with the session
// that replaces the ones the mutation revoked.
type StatusResult struct {
	Status  auth.MFAStatus
	Session *Session
}

// RecoveryCodes is a new set of recovery codes, shown once.
type RecoveryCodes struct {
	Codes       []string
	GeneratedAt time.Time
	Status      auth.MFAStatus
	Session     *Session
}

// TOTPSetup is a pending TOTP enrollment.
type TOTPSetup struct {
	SetupToken  string
	Secret      string
	Issuer      string
	AccountName string
	OTPAuthURI  string
	ExpiresAt   time.Time
}

// SecurityInput is a request for a security proof.
type SecurityInput struct {
	CurrentPassword string
	Code            string
	Method          string
	Purpose         string
}

// Proof is a one-time security proof for a TOTP, recovery-code or passkey
// mutation.
type Proof struct {
	Token     string
	ExpiresAt time.Time
}

// activeUser reads a user that exists and is active (auth.DecideActiveUser).
func (s *Service) activeUser(dl wait.Deadline, id auth.UserID) (auth.User, error) {
	found, err := s.cfg.Catalog.UserByID(dl, id)
	if err != nil {
		return auth.User{}, err
	}
	if err := auth.DecideActiveUser(found.Found, found.User); err != nil {
		return auth.User{}, err
	}
	return found.User, nil
}

// status is the MFA status of a user, auth.ErrInvalidMFAState when the rows
// contradict the factor machine.
func (s *Service) status(dl wait.Deadline, id auth.UserID) (auth.MFAStatus, error) {
	facts, err := s.cfg.Catalog.MFAFacts(dl, id)
	if err != nil {
		return auth.MFAStatus{}, fmt.Errorf("get mfa status: %w", err)
	}
	_, st, err := auth.AssessMFA(facts)
	return st, err
}

// MFAStatus is the status of the signed-in user's second factors.
func (s *Service) MFAStatus(dl wait.Deadline, id auth.UserID) (auth.MFAStatus, error) {
	if _, err := s.activeUser(dl, id); err != nil {
		return auth.MFAStatus{}, err
	}
	return s.status(dl, id)
}

// totpStepOf opens the sealed secret of a user's credential and reads the step
// of the code against it. ok is false for a code that matches no step of the
// window.
func (s *Service) totpStepOf(dl wait.Deadline, id auth.UserID, code string) (step int64, ok bool, err error) {
	cred, err := s.cfg.Catalog.TOTP(dl, id)
	if err != nil {
		return 0, false, fmt.Errorf("get totp credential: %w", err)
	}
	if !cred.Found {
		return 0, false, auth.ErrMFANotEnabled
	}
	secret, err := s.box.Decrypt(cred.SecretCiphertext)
	if err != nil {
		return 0, false, fmt.Errorf("decrypt totp secret: %w", err)
	}
	step, ok = totpStep(secret, code, s.Now())
	return step, ok, nil
}

// VerifySecurity issues a purpose-bound, one-time proof after the current
// password and, when TOTP is on, one factor (legacy:
// server/internal/auth/mfa.go:415-493): `(none)` x Issue of
// security-verification. The password is compared outside any transaction,
// so the cell's refusals (an inactive user, a password that does not match, a
// purpose that is none of the four, a method that is neither factor while
// TOTP is on) are decided on the snapshot first, in the cell's order
// (auth.DecideIssueProof, amendment 509); the store decides them again in its
// transaction, fenced on the hash compared here.
func (s *Service) VerifySecurity(dl wait.Deadline, id auth.UserID, in SecurityInput) (Proof, error) {
	found, err := s.cfg.Catalog.UserByID(dl, id)
	if err != nil {
		return Proof{}, err
	}
	u := found.User
	method := auth.NormalizeMFAMethod(in.Method)
	facts := auth.IssueProofFacts{UserFound: found.Found, User: u, Purpose: auth.SecurityPurpose(in.Purpose), Method: method}
	verifiedHash := ""
	if found.Found && u.IsActive && passwordMatches(u.PasswordHash, in.CurrentPassword) {
		facts.PasswordOK, verifiedHash = true, u.PasswordHash
	}
	if facts.PasswordOK && facts.Purpose.Valid() {
		mf, err := s.cfg.Catalog.MFAFacts(dl, id)
		if err != nil {
			return Proof{}, fmt.Errorf("get mfa status: %w", err)
		}
		facts.Factors, _, facts.FactorsErr = auth.AssessMFA(mf)
	}
	if _, err := auth.DecideIssueProof(facts); err != nil {
		return Proof{}, err
	}
	raw, err := randomBytes(32)
	if err != nil {
		return Proof{}, fmt.Errorf("generate security verification token: %w", err)
	}
	token := base64.RawURLEncoding.EncodeToString(raw)
	req := store.ProofRequest{User: id, VerifiedHash: verifiedHash, TokenHash: store.TokenHash(token), Purpose: facts.Purpose, Method: method}
	if facts.Factors != auth.FacNone {
		switch method {
		case auth.MethodTOTP:
			step, ok, err := s.totpStepOf(dl, id, in.Code)
			if errors.Is(err, auth.ErrMFANotEnabled) {
				return Proof{}, fmt.Errorf("%w: %w", auth.ErrInvalidSecurityProof, err)
			}
			if err != nil {
				return Proof{}, err
			}
			// A code that matches no step is user-mfa-factors x
			// TotpCodeWrong, stepped by the store in the Issue transaction
			// after the credential lookup, as the old code decided it
			// inside its transaction (mfa.go:443-452, :688-704; amendment
			// 511).
			req.TOTPStep, req.TOTPMatched = step, ok
		case auth.MethodRecoveryCode:
			// An empty hash is refused by the store's Consume (amendment 509).
			req.RecoveryHash = auth.HashRecoveryCode(in.Code)
		}
	}
	issued, err := s.cfg.Catalog.IssueProof(dl, req)
	if err != nil {
		if errors.Is(err, auth.ErrInvalidSecurityProof) || errors.Is(err, auth.ErrInvalidCurrentSecret) || errors.Is(err, auth.ErrUserNotFound) {
			return Proof{}, err
		}
		return Proof{}, fmt.Errorf("store security verification: %w", err)
	}
	return Proof{Token: token, ExpiresAt: issued.ExpiresAt}, nil
}

// VerifyLoginMFA answers an MFA challenge with a TOTP or recovery code. The
// challenge is single-use per success: it is reserved before the transaction
// and given back when no session is issued, so a wrong code may be retried
// under the rate limits (DESIGN 6.4, amendment 426).
//
// Each answer before the reservation is a cell of `login-challenge`: a token
// that is no MFA challenge is anonymous x MFAVerifyBad (refused), an expired
// one mfa_pending x ChallengeExpires and a moved auth_version mfa_pending x
// SecurityMutation (-> anonymous), an inactive user or a method the token did
// not offer mfa_pending x MFAVerifyBad (-> mfa_pending); each is answered with
// the old code's error (legacy: server/internal/auth/mfa.go:527-572).
func (s *Service) VerifyLoginMFA(dl wait.Deadline, token, code, method string) (*Session, error) {
	claims, err := s.parseMFAChallenge(token)
	switch {
	case errors.Is(err, auth.ErrExpiredMFAToken):
		return nil, answered(takes(auth.ChalTable, auth.ChalMfaPending, auth.ChalChallengeExpires, auth.ChalAnonymous), err)
	case err != nil:
		return nil, refusedAs(auth.ChalTable, auth.ChalAnonymous, auth.ChalMFAVerifyBad, err)
	}
	u, err := s.activeUser(dl, auth.UserID(claims.UserID))
	switch {
	case errors.Is(err, auth.ErrUserNotFound):
		return nil, answered(takes(auth.ChalTable, auth.ChalMfaPending, auth.ChalMFAVerifyBad, auth.ChalMfaPending), err)
	case err != nil:
		return nil, err
	case !auth.ChallengeCurrent(claims.AuthVersion, u.AuthVersion):
		return nil, answered(takes(auth.ChalTable, auth.ChalMfaPending, auth.ChalSecurityMutation, auth.ChalAnonymous), auth.ErrInvalidMFAToken)
	}
	chosen, err := auth.ChooseMFAMethod(claims.Methods, method)
	if err != nil {
		return nil, answered(takes(auth.ChalTable, auth.ChalMfaPending, auth.ChalMFAVerifyBad, auth.ChalMfaPending), err)
	}
	jti := challengeID(claims.ID, token)
	reserved := s.challenges.Reserve(jti, claims.ExpiresAt.Time, s.Now())
	if errors.Is(reserved, ErrChallengeSpent) {
		return nil, fmt.Errorf("%w: %w", auth.ErrInvalidMFAToken, reserved)
	}
	return verified(reserved,
		func() error { return s.challenges.Release(jti) },
		func() { s.challenges.Commit(jti) },
		func() (*Session, error) { return s.verifyLoginFactor(dl, claims, chosen, code) })
}

func (s *Service) verifyLoginFactor(dl wait.Deadline, claims *mfaClaims, method, code string) (*Session, error) {
	factor := store.LoginFactor{User: auth.UserID(claims.UserID), ClaimVersion: claims.AuthVersion, Method: method}
	switch method {
	case auth.MethodTOTP:
		step, ok, err := s.totpStepOf(dl, factor.User, code)
		if err != nil {
			return nil, err
		}
		// A code that matches no step is user-mfa-factors x TotpCodeWrong,
		// stepped by the store in the verify transaction (amendment 511).
		factor.TOTPStep, factor.TOTPMatched = step, ok
	case auth.MethodRecoveryCode:
		if factor.RecoveryHash = auth.HashRecoveryCode(code); factor.RecoveryHash == "" {
			return nil, auth.ErrInvalidMFACode
		}
	default:
		return nil, auth.ErrInvalidMFACode
	}
	u, err := s.cfg.Catalog.VerifyLogin(dl, factor)
	if err != nil {
		return nil, err
	}
	return s.issue(dl, u, auth.AssuranceMFA)
}

// challengeID is the id a spent challenge is kept under: the token's `jti`, or
// a digest of a token that has none (one the old server signed).
func challengeID(jti, token string) string {
	if jti != "" {
		return jti
	}
	return "token:" + store.TokenHash(token)
}

// BeginTOTPSetup starts a TOTP enrollment with a `totp_setup` proof, replacing
// any pending one.
//
// The store decides the user (`(none)` x BeginSetupAgain refuses one who is
// not active, amendment 509) before the proof, in the old code's order.
func (s *Service) BeginTOTPSetup(dl wait.Deadline, id auth.UserID, securityToken string) (TOTPSetup, error) {
	secret, err := newTOTPSecret()
	if err != nil {
		return TOTPSetup{}, err
	}
	sealed, err := s.box.Encrypt(secret)
	if err != nil {
		return TOTPSetup{}, fmt.Errorf("encrypt totp secret: %w", err)
	}
	started, err := s.cfg.Catalog.BeginTOTP(dl, store.NewSetup{User: id, SecurityToken: securityToken, SecretCiphertext: sealed})
	if err != nil {
		return TOTPSetup{}, err
	}
	account := strings.TrimSpace(started.User.Username)
	return TOTPSetup{
		SetupToken: started.Token, Secret: secret, Issuer: auth.TOTPIssuer, AccountName: account,
		OTPAuthURI: auth.OTPAuthURI(auth.TOTPIssuer, account, secret), ExpiresAt: started.ExpiresAt,
	}, nil
}

// EnableTOTP turns TOTP on with the setup's token and a code of its secret. The
// recovery codes, shown once, and the session that replaces the revoked ones
// come with it.
func (s *Service) EnableTOTP(dl wait.Deadline, id auth.UserID, setupToken, code string) (RecoveryCodes, error) {
	sealed, err := s.cfg.Catalog.PendingTOTP(dl, id, setupToken, s.Now())
	if err != nil {
		return RecoveryCodes{}, err
	}
	secret, err := s.box.Decrypt(sealed)
	if err != nil {
		return RecoveryCodes{}, fmt.Errorf("decrypt pending totp secret: %w", err)
	}
	step, ok := totpStep(secret, code, s.Now())
	if !ok {
		return RecoveryCodes{}, auth.ErrInvalidMFACode
	}
	set, err := newRecoverySet()
	if err != nil {
		return RecoveryCodes{}, err
	}
	enabled, err := s.cfg.Catalog.EnableTOTP(dl, store.Enabling{User: id, Token: setupToken, Step: step, RecoveryHashes: set.Hashes})
	if err != nil {
		return RecoveryCodes{}, err
	}
	sess, err := s.issue(dl, enabled.User, auth.AssuranceMFA)
	if err != nil {
		return RecoveryCodes{}, fmt.Errorf("issue replacement session: %w", err)
	}
	return RecoveryCodes{Codes: set.Codes, GeneratedAt: s.generatedAt(enabled.Status), Status: enabled.Status, Session: sess}, nil
}

func (s *Service) generatedAt(st auth.MFAStatus) time.Time {
	if st.RecoveryCodesGeneratedAt.IsZero() {
		return s.Now()
	}
	return st.RecoveryCodesGeneratedAt
}

// DisableTOTP turns TOTP off with a `totp_disable` proof; the recovery codes
// and every passkey go with it.
func (s *Service) DisableTOTP(dl wait.Deadline, id auth.UserID, securityToken string) (StatusResult, error) {
	changed, err := s.cfg.Catalog.DisableTOTP(dl, id, securityToken)
	if err != nil {
		return StatusResult{}, err
	}
	sess, err := s.issue(dl, changed.User, auth.AssurancePassword)
	if err != nil {
		return StatusResult{}, fmt.Errorf("issue replacement session: %w", err)
	}
	return StatusResult{Status: changed.Status, Session: sess}, nil
}

// RegenerateRecoveryCodes replaces the set with a `recovery_regenerate` proof.
func (s *Service) RegenerateRecoveryCodes(dl wait.Deadline, id auth.UserID, securityToken string) (RecoveryCodes, error) {
	set, err := newRecoverySet()
	if err != nil {
		return RecoveryCodes{}, err
	}
	changed, err := s.cfg.Catalog.RegenerateRecovery(dl, id, securityToken, set.Hashes)
	if err != nil {
		return RecoveryCodes{}, err
	}
	sess, err := s.issue(dl, changed.User, auth.AssuranceMFA)
	if err != nil {
		return RecoveryCodes{}, fmt.Errorf("issue replacement session: %w", err)
	}
	return RecoveryCodes{Codes: set.Codes, GeneratedAt: s.generatedAt(changed.Status), Status: changed.Status, Session: sess}, nil
}
