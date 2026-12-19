package store

import (
	"errors"
	"fmt"
	"strings"
	"time"

	"lumilio.dev/server/internal/auth"
	"lumilio.dev/server/internal/kernel/db"
	"lumilio.dev/server/internal/kernel/id"
)

// TOTPEnrollments is the only writer of pending_totp_enrollments: machine
// pending-totp-enrollment (DESIGN 5.4).
type TOTPEnrollments struct{}

// enrollmentID reads the setup token a client presents: a UUID.
func enrollmentID(token string) (string, error) {
	parsed, err := id.Parse(strings.TrimSpace(token))
	if err != nil {
		return "", auth.ErrInvalidMFAToken
	}
	return parsed.String(), nil
}

func loadEnrollment(q db.Query, eid string) (auth.EnrollmentRow, []byte, bool, error) {
	r, err := enrollmentByID(q, enrollmentByIDParams{EnrollmentID: eid})
	if errors.Is(err, db.ErrNoRows) {
		return auth.EnrollmentRow{}, nil, false, nil
	}
	if err != nil {
		return auth.EnrollmentRow{}, nil, false, err
	}
	row := auth.EnrollmentRow{UserID: auth.UserID(r.UserID), AuthVersion: r.AuthVersion, ExpiresAt: r.ExpiresAt.Time, Consumed: r.ConsumedAt.Valid}
	return row, r.SecretCiphertext, true, nil
}

// Pending reads the sealed secret of the pending setup a user presents at
// instant now, to check the code against it. The refusals are
// auth.ErrInvalidMFAToken for a token that is no identifier,
// auth.ErrUserNotFound, and auth.ErrExpiredMFAToken for a setup that is
// consumed, expired, deleted, another user's or of an older auth_version.
// Enable decides again in its own transaction, so a change between this read
// and that write is refused there.
func (TOTPEnrollments) Pending(user auth.UserID, token string, now time.Time) db.Read[[]byte] {
	return func(q db.Query) ([]byte, error) {
		eid, err := enrollmentID(token)
		if err != nil {
			return nil, err
		}
		u, found, err := userByID(q, user)
		if err != nil {
			return nil, err
		}
		if err := auth.DecideActiveUser(found, u); err != nil {
			return nil, err
		}
		row, secret, ok, err := loadEnrollment(q, eid)
		if err != nil {
			return nil, err
		}
		if _, err := auth.DecideEnableTOTP(ok, row, user, u.AuthVersion, now, true); err != nil {
			return nil, err
		}
		return secret, nil
	}
}

// NewSetup is a user beginning a TOTP setup with a `totp_setup` proof.
type NewSetup struct {
	User             auth.UserID
	SecurityToken    string
	SecretCiphertext []byte
}

// Started is a pending setup.
type Started struct {
	// Token is the setup token the client enables with: the enrollment id.
	Token     string
	ExpiresAt time.Time
	User      auth.User
}

// Begin is `BeginSetupAgain` and the first setup alike (amendments 507,
// 509), in one transaction: the user must be active (`(none)` x
// BeginSetupAgain's refusal, decided first), the proof is consumed (its own
// machine's cell), every enrollment row of the user is its own step to
// `deleted` and is deleted, and the new setup is `(none)` x BeginSetupAgain,
// inserted for the user's current auth_version in the state the cell names
// and derived again from the values bound to the insert (not read back).
func (TOTPEnrollments) Begin(p NewSetup) db.Write[Started] {
	return func(tx db.Tx) (Started, error) {
		u, found, err := userByID(tx, p.User)
		if err != nil {
			return Started{}, err
		}
		to, err := auth.DecideBeginTOTP(found && u.IsActive)
		if err != nil {
			return Started{}, err
		}
		if err := consumeProof(tx, u, p.SecurityToken, auth.PurposeTOTPSetup); err != nil {
			return Started{}, err
		}
		now := tx.Now()
		old, err := listEnrollments(tx, listEnrollmentsParams{UserID: int64(p.User)})
		if err != nil {
			return Started{}, err
		}
		for _, r := range old {
			from := auth.EnrollmentStateOf(auth.EnrollmentRow{UserID: p.User, AuthVersion: r.AuthVersion, ExpiresAt: r.ExpiresAt.Time, Consumed: r.ConsumedAt.Valid}, u.AuthVersion, now)
			gone, err := auth.DecideDropEnrollment(from)
			if err != nil {
				return Started{}, err
			}
			if gone != auth.EnrollDeleted {
				return Started{}, fmt.Errorf("auth: pending-totp-enrollment: BeginSetupAgain leads setup %s to %s, not deleted", r.EnrollmentID, gone)
			}
		}
		if err := deleteEnrollments(tx, deleteEnrollmentsParams{UserID: int64(p.User)}); err != nil {
			return Started{}, err
		}
		consumed, err := auth.EnrollmentConsumed(to)
		if err != nil {
			return Started{}, err
		}
		var consumedAt db.Time
		if consumed {
			consumedAt = db.TimeOf(now)
		}
		expires := now.Add(auth.TOTPSetupTTL)
		eid := tx.NewID().String()
		if err := insertEnrollment(tx, insertEnrollmentParams{
			EnrollmentID: eid, UserID: int64(p.User), SecretCiphertext: p.SecretCiphertext, AuthVersion: u.AuthVersion,
			CreatedAt: db.TimeOf(now), ExpiresAt: db.TimeOf(expires), ConsumedAt: consumedAt,
		}); err != nil {
			return Started{}, err
		}
		written := auth.EnrollmentRow{UserID: p.User, AuthVersion: u.AuthVersion, ExpiresAt: db.TimeOf(expires).Time, Consumed: consumed}
		if got := auth.EnrollmentStateOf(written, u.AuthVersion, now); got != to {
			return Started{}, fmt.Errorf("auth: pending-totp-enrollment: (none) x BeginSetupAgain wrote a setup that is %s, not %s", got, to)
		}
		return Started{Token: eid, ExpiresAt: db.TimeOf(expires).Time, User: u}, nil
	}
}

// Enabling is a user turning TOTP on with a setup and a correct code.
type Enabling struct {
	User  auth.UserID
	Token string
	// Step is the time step of the code the caller accepted against the
	// setup's secret; it becomes the credential's last used step.
	Step int64
	// RecoveryHashes are the hashes of the new set of recovery codes.
	RecoveryHashes []string
}

// Enabled is the account after an enable.
type Enabled struct {
	// User has the advanced auth_version a replacement session is issued for.
	User   auth.User
	Status auth.MFAStatus
}

// Enable is `EnableOk`, in one transaction: the setup is checked again and
// consumed (one row, or auth.ErrInvalidMFAToken), the credential is inserted
// or its secret replaced (credential_version + 1, last used step = Step),
// the recovery codes are replaced by the new set, auth_version advances and
// every refresh token of the user is revoked. Passkeys are kept.
func (TOTPEnrollments) Enable(p Enabling) db.Write[Enabled] {
	return func(tx db.Tx) (Enabled, error) {
		u, found, err := userByID(tx, p.User)
		if err != nil {
			return Enabled{}, err
		}
		if err := auth.DecideActiveUser(found, u); err != nil {
			return Enabled{}, err
		}
		eid, err := enrollmentID(p.Token)
		if err != nil {
			return Enabled{}, err
		}
		row, secret, ok, err := loadEnrollment(tx, eid)
		if err != nil {
			return Enabled{}, err
		}
		to, err := auth.DecideEnableTOTP(ok, row, p.User, u.AuthVersion, tx.Now(), true)
		if err != nil {
			return Enabled{}, err
		}
		if to != auth.EnrollConsumed {
			return Enabled{}, fmt.Errorf("auth: pending-totp-enrollment: EnableOk leads to %s, not consumed", to)
		}
		state, _, err := assess(tx, p.User)
		if err != nil {
			return Enabled{}, err
		}
		if _, err := auth.FactorsAfter(state, auth.FacEnableTOTP); err != nil {
			return Enabled{}, err
		}
		now := db.TimeOf(tx.Now())
		res, err := consumeEnrollment(tx, consumeEnrollmentParams{EnrollmentID: eid, ConsumedAt: now})
		if err != nil {
			return Enabled{}, err
		}
		if n, _ := res.RowsAffected(); n != 1 {
			return Enabled{}, auth.ErrInvalidMFAToken
		}
		if err := upsertTOTPCredential(tx, upsertTOTPCredentialParams{UserID: int64(p.User), SecretCiphertext: secret, EnabledAt: now, LastUsedCounter: p.Step}); err != nil {
			return Enabled{}, err
		}
		if err := replaceRecoveryCodes(tx, p.User, p.RecoveryHashes); err != nil {
			return Enabled{}, err
		}
		after, err := bump(tx, p.User)
		if err != nil {
			return Enabled{}, err
		}
		if err := revokeAll(tx, p.User); err != nil {
			return Enabled{}, err
		}
		_, status, err := assess(tx, p.User)
		return Enabled{User: after, Status: status}, err
	}
}
