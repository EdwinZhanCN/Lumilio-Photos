package store

import (
	"time"

	"lumilio.dev/server/internal/auth"
	"lumilio.dev/server/internal/kernel/db"
)

// MFA is the compositions of the account's second factors that change
// several of its tables in one transaction (DESIGN 6.3 rule B inside one
// unit). The tables themselves are written here, by this package alone.
type MFA struct{}

// Changed is an account after a security mutation: the user with the
// advanced auth_version a replacement session is issued for, and the status.
type Changed struct {
	User   auth.User
	Status auth.MFAStatus
	// GeneratedAt is when the recovery codes of the user were generated,
	// the transaction's instant for a regeneration.
	GeneratedAt time.Time
}

// securityMutation is the shared tail of every mutation that moves
// auth_version: a proof is consumed first, and afterwards the version
// advances and every refresh token of the user is revoked, so every
// outstanding proof, challenge and session of the old version ends.
func securityMutation(tx db.Tx, id auth.UserID, token string, purpose auth.SecurityPurpose, guard func(auth.FacState) error) error {
	u, found, err := userByID(tx, id)
	if err != nil {
		return err
	}
	if err := auth.DecideActiveUser(found, u); err != nil {
		return err
	}
	state, _, err := assess(tx, id)
	if err != nil {
		return err
	}
	if err := guard(state); err != nil {
		return err
	}
	return consumeProof(tx, u, token, purpose)
}

// DisableTOTP is `DisableTOTP`: TOTP must be on and a `totp_disable` proof
// is consumed; the recovery codes, the credential and every passkey are
// deleted (a passkey never exists without TOTP), auth_version advances and
// every refresh token is revoked. The answer is the account without MFA.
func (MFA) DisableTOTP(user auth.UserID, securityToken string) db.Write[Changed] {
	return func(tx db.Tx) (Changed, error) {
		if err := securityMutation(tx, user, securityToken, auth.PurposeTOTPDisable, auth.DecideDisableTOTP); err != nil {
			return Changed{}, err
		}
		if err := dropFactors(tx, user); err != nil {
			return Changed{}, err
		}
		return finishMutation(tx, user)
	}
}

func finishMutation(tx db.Tx, user auth.UserID) (Changed, error) {
	after, err := bump(tx, user)
	if err != nil {
		return Changed{}, err
	}
	if err := revokeAll(tx, user); err != nil {
		return Changed{}, err
	}
	_, status, err := assess(tx, user)
	if err != nil {
		return Changed{}, err
	}
	return Changed{User: after, Status: status, GeneratedAt: status.RecoveryCodesGeneratedAt}, nil
}

// LoginFactor is a user presenting the second factor of an MFA challenge.
type LoginFactor struct {
	User auth.UserID
	// ClaimVersion is the auth_version the challenge token was issued for.
	ClaimVersion int64
	// Method is "totp" with the step the code matched (TOTPMatched false for
	// a code that matches no step of the window), or "recovery_code" with
	// the code's hash.
	Method       string
	TOTPStep     int64
	TOTPMatched  bool
	RecoveryHash string
}

// VerifyLogin is `MFAVerifyOk`, in one transaction: the account must still be
// the challenge's (active, same auth_version, TOTP still on), the factor is
// consumed (the TOTP step must be newer than the last, or the recovery code
// unused), and last_login is written. Any change since the challenge was
// issued is auth.ErrInvalidMFAToken and leaves the factor unspent.
func (MFA) VerifyLogin(p LoginFactor) db.Write[auth.User] {
	return func(tx db.Tx) (auth.User, error) {
		u, found, err := userByID(tx, p.User)
		if err != nil {
			return auth.User{}, err
		}
		state, _, aerr := assess(tx, p.User)
		if aerr != nil {
			return auth.User{}, auth.ErrInvalidMFAToken
		}
		if err := auth.DecideMFALogin(found, u, p.ClaimVersion, state != auth.FacNone); err != nil {
			return auth.User{}, err
		}
		switch auth.NormalizeMFAMethod(p.Method) {
		case auth.MethodTOTP:
			err = useTOTP(tx, p.User, p.TOTPMatched, p.TOTPStep)
		case auth.MethodRecoveryCode:
			err = useRecoveryCode(tx, p.User, p.RecoveryHash)
		default:
			err = auth.ErrInvalidMFACode
		}
		if err != nil {
			return auth.User{}, err
		}
		if err := recordLogin(tx, recordLoginParams{UserID: int64(p.User), LastLogin: db.TimeOf(tx.Now())}); err != nil {
			return auth.User{}, err
		}
		u, _, err = userByID(tx, p.User)
		return u, err
	}
}

// Passkey is a stored WebAuthn credential.
type Passkey struct {
	ID              int64
	CredentialID    []byte
	PublicKey       []byte
	SignCount       int64
	Transports      []string
	AttestationType string
	AAGUID          []byte
	UserPresent     bool
	UserVerified    bool
	BackupEligible  bool
	BackupState     bool
	CreatedAt       time.Time
	LastUsedAt      time.Time // the zero time: never
}

// Passkeys reads the passkeys of a user; its writes are MFA.AddPasskey,
// MFA.DeletePasskey, MFA.PasskeyLogin and the deletes of a reset.
type Passkeys struct{}

// passkeyRow is the user_webauthn_credentials row the passkey reads of
// queries.sql return: the row type of ListPasskeys has its fields, in its
// order, and converts to it.
type passkeyRow = passkeyByRowIDRow

func toPasskey(r passkeyRow) Passkey {
	p := Passkey{
		ID: r.UserWebauthnCredentialID, CredentialID: r.CredentialID, PublicKey: r.PublicKey, SignCount: r.SignCount,
		Transports: r.Transports, AttestationType: r.AttestationType, AAGUID: r.Aaguid,
		UserPresent: r.UserPresent == 1, UserVerified: r.UserVerified == 1,
		BackupEligible: r.BackupEligible == 1, BackupState: r.BackupState == 1,
		CreatedAt: r.CreatedAt.Time,
	}
	if r.LastUsedAt.Valid {
		p.LastUsedAt = r.LastUsedAt.Time
	}
	return p
}

// List is the passkeys of a user, oldest first.
func (Passkeys) List(user auth.UserID) db.Read[[]Passkey] {
	return func(q db.Query) ([]Passkey, error) {
		rows, err := listPasskeys(q, listPasskeysParams{UserID: int64(user)})
		if err != nil {
			return nil, err
		}
		var out []Passkey
		for _, r := range rows {
			out = append(out, toPasskey(passkeyRow(r)))
		}
		return out, nil
	}
}

// NewPasskey is a credential a ceremony produced.
type NewPasskey struct {
	User          auth.UserID
	ClaimUser     auth.UserID // the user the enrolment challenge was issued to
	ClaimVersion  int64       // the auth_version it was issued for
	SecurityToken string
	Credential    Passkey
}

// Added is a passkey after its enrolment and the account it changed.
type Added struct {
	Passkey Passkey
	Count   int // passkeys of the user after
	Changed Changed
}

// AddPasskey is `AddPasskey`: the challenge must be the user's and current,
// TOTP must be on, a `passkey_mutation` proof is consumed, the credential is
// stored, auth_version advances and every refresh token is revoked, in one
// transaction.
func (MFA) AddPasskey(p NewPasskey) db.Write[Added] {
	return func(tx db.Tx) (Added, error) {
		u, found, err := userByID(tx, p.User)
		if err != nil {
			return Added{}, err
		}
		state, _, err := assess(tx, p.User)
		if err != nil {
			return Added{}, err
		}
		if err := auth.DecidePasskeyEnroll(found, u, p.ClaimUser, p.ClaimVersion, state != auth.FacNone); err != nil {
			return Added{}, err
		}
		if _, err := auth.DecideAddPasskey(state); err != nil {
			return Added{}, err
		}
		if err := consumeProof(tx, u, p.SecurityToken, auth.PurposePasskeyMutation); err != nil {
			return Added{}, err
		}
		c := p.Credential
		rid, err := insertPasskey(tx, insertPasskeyParams{
			CredentialID: c.CredentialID, UserID: int64(p.User), PublicKey: c.PublicKey, SignCount: c.SignCount,
			Transports: db.Strings(orEmpty(c.Transports)), AttestationType: c.AttestationType, Aaguid: c.AAGUID,
			UserPresent: b2i(c.UserPresent), UserVerified: b2i(c.UserVerified),
			BackupEligible: b2i(c.BackupEligible), BackupState: b2i(c.BackupState), CreatedAt: db.TimeOf(tx.Now()),
		})
		if err != nil {
			return Added{}, err
		}
		changed, err := finishMutation(tx, p.User)
		if err != nil {
			return Added{}, err
		}
		r, err := passkeyByRowID(tx, passkeyByRowIDParams{UserWebauthnCredentialID: rid})
		return Added{Passkey: toPasskey(r), Count: changed.Status.PasskeyCount, Changed: changed}, err
	}
}

func orEmpty(s []string) []string {
	if s == nil {
		return []string{}
	}
	return s
}

// DeletePasskey is `DeleteNonLastPasskey` and `DeleteLastPasskey`: TOTP and a
// passkey must exist, a `passkey_mutation` proof is consumed, the id must name
// a passkey of this user (read before the statement, so the delete cannot
// miss: auth.ErrPasskeyCredentialNotFound, the cell's refusal, rolls the
// proof back; amendment 486), the row is deleted, auth_version advances and
// every refresh token is revoked.
func (MFA) DeletePasskey(user auth.UserID, passkeyID int64, securityToken string) db.Write[Changed] {
	return func(tx db.Tx) (Changed, error) {
		var (
			state auth.FacState
			count int
		)
		if err := securityMutation(tx, user, securityToken, auth.PurposePasskeyMutation, func(s auth.FacState) error {
			f, err := factorFacts(tx, user)
			if err != nil {
				return err
			}
			state, count = s, f.PasskeyCount
			return auth.DecidePasskeyDeletable(state, count)
		}); err != nil {
			return Changed{}, err
		}
		owned, err := countUserPasskey(tx, countUserPasskeyParams{UserID: int64(user), UserWebauthnCredentialID: passkeyID})
		if err != nil {
			return Changed{}, err
		}
		if _, err := auth.DecideDeletePasskey(state, count, owned.Count > 0); err != nil {
			return Changed{}, err
		}
		if err := deletePasskey(tx, deletePasskeyParams{UserID: int64(user), UserWebauthnCredentialID: passkeyID}); err != nil {
			return Changed{}, err
		}
		return finishMutation(tx, user)
	}
}

// PasskeyUse is a verified assertion of a passkey.
type PasskeyUse struct {
	User         auth.UserID
	ClaimVersion int64 // the auth_version the login challenge was issued for
	Credential   Passkey
}

// PasskeyLogin is `PasskeyLoginAccepted`, in one transaction: the account must
// be active, on the challenge's auth_version, with TOTP and a passkey; the
// credential's sign count and flags are updated and last_login written.
func (MFA) PasskeyLogin(p PasskeyUse) db.Write[auth.User] {
	return func(tx db.Tx) (auth.User, error) {
		u, found, err := userByID(tx, p.User)
		if err != nil {
			return auth.User{}, err
		}
		state, f, aerr := assess(tx, p.User)
		if aerr != nil {
			return auth.User{}, aerr
		}
		if err := auth.DecidePasskeyVerify(found, u, p.ClaimVersion, state != auth.FacNone, f.PasskeyCount); err != nil {
			return auth.User{}, err
		}
		c := p.Credential
		now := db.TimeOf(tx.Now())
		res, err := updatePasskeyUse(tx, updatePasskeyUseParams{
			UserID: int64(p.User), CredentialID: c.CredentialID, SignCount: c.SignCount, Transports: db.Strings(orEmpty(c.Transports)),
			UserPresent: b2i(c.UserPresent), UserVerified: b2i(c.UserVerified),
			BackupEligible: b2i(c.BackupEligible), BackupState: b2i(c.BackupState), LastUsedAt: now,
		})
		if err != nil {
			return auth.User{}, err
		}
		if n, _ := res.RowsAffected(); n != 1 {
			return auth.User{}, auth.ErrPasskeyCredentialNotFound
		}
		if err := recordLogin(tx, recordLoginParams{UserID: int64(p.User), LastLogin: now}); err != nil {
			return auth.User{}, err
		}
		u, _, err = userByID(tx, p.User)
		return u, err
	}
}
