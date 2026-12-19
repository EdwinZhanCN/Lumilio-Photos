package store

import (
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"strings"
	"time"

	"lumilio.dev/server/internal/auth"
	"lumilio.dev/server/internal/kernel/db"
)

// SecurityVerifications is the only writer of auth_security_verifications:
// machine security-verification (DESIGN 5.4).
type SecurityVerifications struct{}

// TokenHash is the stored form of a proof token: the hex SHA-256 of the
// trimmed token.
func TokenHash(token string) string {
	sum := sha256.Sum256([]byte(strings.TrimSpace(token)))
	return hex.EncodeToString(sum[:])
}

// consumeProof is `ConsumeMatching`: the proof of this hash, for this user, is
// looked up and decided (auth.DecideConsumeProof) against the user's current
// auth_version, `(none)` when no row of the user has it, and consumed with a
// guard that matches one row. Every refusal is auth.ErrInvalidSecurityProof
// joined with its cell's and changes nothing; the caller's transaction rolls
// back on it. An empty token is refused from the request alone, before the
// lookup, with the miss's own sentinel (amendment 509: no outcome).
func consumeProof(tx db.Tx, user auth.User, token string, purpose auth.SecurityPurpose) error {
	if strings.TrimSpace(token) == "" || !purpose.Valid() {
		return auth.ErrInvalidSecurityProof
	}
	r, err := proofByTokenHash(tx, proofByTokenHashParams{TokenHash: TokenHash(token), UserID: int64(user.ID)})
	found := err == nil
	if err != nil && !errors.Is(err, db.ErrNoRows) {
		return err
	}
	row := auth.SecurityRow{
		UserID: auth.UserID(r.UserID), AuthVersion: r.AuthVersion, Purpose: auth.SecurityPurpose(r.Purpose),
		ExpiresAt: r.ExpiresAt.Time, Consumed: r.ConsumedAt.Valid,
	}
	to, err := auth.DecideConsumeProof(found, row, user.AuthVersion, purpose, tx.Now())
	if err != nil {
		return err
	}
	consumed, err := auth.ProofConsumed(to)
	if err != nil {
		return err
	}
	if !consumed {
		return fmt.Errorf("auth: security-verification: a consume leads to %s", to)
	}
	res, err := markProofConsumed(tx, markProofConsumedParams{VerificationID: r.VerificationID, ConsumedAt: db.TimeOf(tx.Now())})
	if err != nil {
		return err
	}
	if n, _ := res.RowsAffected(); n != 1 {
		return auth.ErrInvalidSecurityProof
	}
	return nil
}

// ProofRequest is a request for a security proof. VerifiedHash is the stored
// password hash the caller compared the current password with; the proof is
// refused when the stored hash is no longer that one.
type ProofRequest struct {
	User         auth.UserID
	VerifiedHash string
	TokenHash    string // TokenHash of the token handed to the client
	Purpose      auth.SecurityPurpose
	// Method, TOTPStep and RecoveryHash are the factor the user presents when
	// TOTP is enabled: Method is "totp" with the step the code matched
	// (TOTPMatched false for a code that matches no step of the window), or
	// "recovery_code" with the code's hash.
	Method       string
	TOTPStep     int64
	TOTPMatched  bool
	RecoveryHash string
}

// Proof is an issued security proof.
type Proof struct {
	ExpiresAt time.Time
}

// Issue creates a purpose-bound proof, `(none)` x Issue of
// security-verification (amendments 507, 509): the user, the password
// (fenced on the hash the caller compared with), the purpose and, while TOTP
// is on, the method are the cell's refusals in its order; then, when TOTP is
// enabled, the factor is consumed in the same transaction (its own machine's
// cell, answered auth.ErrInvalidSecurityProof), so a storage failure must not
// burn a valid TOTP step or recovery code while leaving the caller without a
// proof; then the proof is inserted in the state the cell names, and its state
// is derived again from the values bound to the insert (not read back).
func (SecurityVerifications) Issue(p ProofRequest) db.Write[Proof] {
	return func(tx db.Tx) (Proof, error) {
		u, found, err := userByID(tx, p.User)
		if err != nil {
			return Proof{}, err
		}
		f := auth.IssueProofFacts{
			UserFound: found, User: u, PasswordOK: found && u.PasswordHash == p.VerifiedHash,
			Purpose: p.Purpose, Method: auth.NormalizeMFAMethod(p.Method),
		}
		if found && u.IsActive && f.PasswordOK && p.Purpose.Valid() {
			// The factor state is read after the purpose, as the old code did.
			f.Factors, _, f.FactorsErr = assess(tx, p.User)
		}
		to, err := auth.DecideIssueProof(f)
		if err != nil {
			return Proof{}, err
		}
		if f.Factors != auth.FacNone {
			switch f.Method {
			case auth.MethodTOTP:
				err = useTOTP(tx, p.User, p.TOTPMatched, p.TOTPStep)
			case auth.MethodRecoveryCode:
				err = useRecoveryCode(tx, p.User, p.RecoveryHash)
			}
			if errors.Is(err, auth.ErrInvalidMFACode) || errors.Is(err, auth.ErrMFANotEnabled) {
				return Proof{}, fmt.Errorf("%w: %w", auth.ErrInvalidSecurityProof, err) // the factor's cell, answered as the proof's refusal; both stay matchable
			}
			if err != nil {
				return Proof{}, err
			}
		}
		consumed, err := auth.ProofConsumed(to)
		if err != nil {
			return Proof{}, err
		}
		now := tx.Now()
		expires := now.Add(auth.SecurityVerificationTTL)
		var consumedAt db.Time
		if consumed {
			consumedAt = db.TimeOf(now)
		}
		if err := insertProof(tx, insertProofParams{
			VerificationID: tx.NewID().String(), TokenHash: p.TokenHash, UserID: int64(p.User), AuthVersion: u.AuthVersion,
			Purpose: string(p.Purpose), CreatedAt: db.TimeOf(now), ExpiresAt: db.TimeOf(expires), ConsumedAt: consumedAt,
		}); err != nil {
			return Proof{}, err
		}
		written := auth.SecurityRow{UserID: p.User, AuthVersion: u.AuthVersion, Purpose: p.Purpose, ExpiresAt: db.TimeOf(expires).Time, Consumed: consumed}
		if got := auth.SecurityStateOf(written, u.AuthVersion, now); got != to {
			return Proof{}, fmt.Errorf("auth: security-verification: (none) x Issue wrote a proof that is %s, not %s", got, to)
		}
		return Proof{ExpiresAt: db.TimeOf(expires).Time}, nil
	}
}
