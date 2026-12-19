package ops

import (
	"errors"
	"fmt"
	"net/netip"
	"net/url"
	"strings"
	"time"

	"github.com/go-webauthn/webauthn/protocol"
	"github.com/go-webauthn/webauthn/webauthn"

	"lumilio.dev/server/internal/auth"
	"lumilio.dev/server/internal/auth/store"
	"lumilio.dev/server/internal/config"
	"lumilio.dev/server/internal/kernel/wait"
)

// PasskeyOptions is the options of a WebAuthn ceremony and the challenge token
// that carries its session data.
type PasskeyOptions struct {
	Options        any
	ChallengeToken string
}

// PasskeySummary is a credential as the account page lists it. The label is
// its position in the list (legacy: server/internal/auth/passkeys.go:566-580).
type PasskeySummary struct {
	ID         int64
	Label      string
	Transports []string
	CreatedAt  time.Time
	LastUsedAt time.Time // zero: never
}

// PasskeyEnrolled is a new credential and the session that replaces the
// revoked ones.
type PasskeyEnrolled struct {
	Credential PasskeySummary
	Session    *Session
}

const passkeyLabel = "Passkey"

func summaryOf(p store.Passkey, ordinal int) PasskeySummary {
	var transports []string
	if len(p.Transports) > 0 {
		transports = append([]string(nil), p.Transports...)
	}
	return PasskeySummary{
		ID: p.ID, Label: fmt.Sprintf("%s %d", passkeyLabel, ordinal), Transports: transports,
		CreatedAt: p.CreatedAt, LastUsedAt: p.LastUsedAt,
	}
}

// waUser is the WebAuthn view of an account.
type waUser struct {
	id          []byte
	name        string
	displayName string
	credentials []webauthn.Credential
}

func (u waUser) WebAuthnID() []byte   { return u.id }
func (u waUser) WebAuthnName() string { return u.name }
func (u waUser) WebAuthnCredentials() []webauthn.Credential {
	return append([]webauthn.Credential(nil), u.credentials...)
}
func (u waUser) WebAuthnDisplayName() string {
	if strings.TrimSpace(u.displayName) == "" {
		return u.name
	}
	return u.displayName
}

func waUserOf(u auth.User, rows []store.Passkey) waUser {
	creds := make([]webauthn.Credential, 0, len(rows))
	for _, r := range rows {
		creds = append(creds, credentialOf(r))
	}
	display := strings.TrimSpace(u.DisplayName)
	if display == "" {
		display = u.Username
	}
	return waUser{id: append([]byte(nil), u.WebAuthnHandle...), name: u.Username, displayName: display, credentials: creds}
}

func credentialOf(p store.Passkey) webauthn.Credential {
	transports := make([]protocol.AuthenticatorTransport, 0, len(p.Transports))
	for _, t := range p.Transports {
		transports = append(transports, protocol.AuthenticatorTransport(t))
	}
	if len(transports) == 0 {
		transports = nil
	}
	return webauthn.Credential{
		ID: append([]byte(nil), p.CredentialID...), PublicKey: append([]byte(nil), p.PublicKey...),
		AttestationType: p.AttestationType, Transport: transports,
		Flags: webauthn.CredentialFlags{
			UserPresent: p.UserPresent, UserVerified: p.UserVerified, BackupEligible: p.BackupEligible, BackupState: p.BackupState,
		},
		Authenticator: webauthn.Authenticator{AAGUID: append([]byte(nil), p.AAGUID...), SignCount: uint32(p.SignCount)},
	}
}

func passkeyOf(c webauthn.Credential) store.Passkey {
	transports := make([]string, 0, len(c.Transport))
	for _, t := range c.Transport {
		transports = append(transports, string(t))
	}
	return store.Passkey{
		CredentialID: append([]byte(nil), c.ID...), PublicKey: append([]byte(nil), c.PublicKey...),
		SignCount: int64(c.Authenticator.SignCount), Transports: transports, AttestationType: c.AttestationType,
		AAGUID: append([]byte(nil), c.Authenticator.AAGUID...), UserPresent: c.Flags.UserPresent,
		UserVerified: c.Flags.UserVerified, BackupEligible: c.Flags.BackupEligible, BackupState: c.Flags.BackupState,
	}
}

// relyingParty makes the WebAuthn relying party of a browser origin: passkeys
// are on, and the origin is https on a domain name or http on localhost
// (legacy: server/internal/auth/passkeys.go:698-741).
func (s *Service) relyingParty(origin string) (*webauthn.WebAuthn, string, error) {
	if !s.cfg.Auth.Passkey.Enabled {
		return nil, "", auth.ErrPasskeyNotConfigured
	}
	normalized, _, err := config.NormalizeOrigin(origin)
	if err != nil {
		return nil, "", auth.ErrPasskeyNotConfigured
	}
	parsed, err := url.Parse(normalized)
	if err != nil {
		return nil, "", auth.ErrPasskeyNotConfigured
	}
	host := parsed.Hostname()
	if parsed.Scheme == "http" && !strings.EqualFold(host, "localhost") {
		return nil, "", auth.ErrPasskeyNotConfigured
	}
	if _, err := netip.ParseAddr(host); parsed.Scheme == "https" && err == nil {
		return nil, "", auth.ErrPasskeyNotConfigured
	}
	wa, err := webauthn.New(&webauthn.Config{
		RPID: host, RPDisplayName: strings.TrimSpace(s.cfg.Auth.Passkey.Name), RPOrigins: []string{normalized},
		AuthenticatorSelection: protocol.AuthenticatorSelection{
			ResidentKey: protocol.ResidentKeyRequirementRequired, UserVerification: protocol.VerificationRequired,
		},
	})
	if err != nil {
		return nil, "", auth.ErrPasskeyNotConfigured
	}
	return wa, normalized, nil
}

// relyingPartyFor is the relying party of the origin a challenge was issued
// for: a challenge presented from another origin is not valid.
func (s *Service) relyingPartyFor(c *passkeyClaims, origin string) (*webauthn.WebAuthn, error) {
	wa, normalized, err := s.relyingParty(origin)
	if err != nil {
		return nil, auth.ErrInvalidPasskeyChallenge
	}
	parsed, err := url.Parse(normalized)
	if err != nil || c.Origin != normalized || c.SessionData.RelyingPartyID != parsed.Hostname() {
		return nil, auth.ErrInvalidPasskeyChallenge
	}
	return wa, nil
}

// ListPasskeys is the signed-in user's credentials, oldest first.
func (s *Service) ListPasskeys(dl wait.Deadline, id auth.UserID) ([]PasskeySummary, error) {
	if _, err := s.activeUser(dl, id); err != nil {
		return nil, err
	}
	if _, err := s.status(dl, id); err != nil {
		return nil, err
	}
	rows, err := s.cfg.Catalog.Passkeys(dl, id)
	if err != nil {
		return nil, fmt.Errorf("list passkeys: %w", err)
	}
	out := make([]PasskeySummary, 0, len(rows))
	for i, r := range rows {
		out = append(out, summaryOf(r, i+1))
	}
	return out, nil
}

// errSignCountRegressed is the cause of a login whose authenticator reported
// a signature counter that did not move past the stored one (E167, E305).
var errSignCountRegressed = errors.New("the passkey's signature counter regressed")

// signCountRegressed is E167: a regressing non-zero sign count refuses the
// login, `passkey-ceremony` VerifyLoginBad decided from the library's
// validation before any write (amendment 508). The library keeps the stored
// count and raises CloneWarning when the reported counter did not move past
// it; the login is refused when the stored count is non-zero and the reported
// one is lower.
//
// TODO(port): E167 leaves what the library reports as the regression to the
// port; a reported counter equal to the stored one (CloneWarning without a
// regression) is accepted, as the old server accepted every count.
func signCountRegressed(c *webauthn.Credential, reported uint32) bool {
	stored := c.Authenticator.SignCount
	return c.Authenticator.CloneWarning && stored != 0 && reported < stored
}

// BeginPasskeyLogin starts a username-first passkey sign-in: BeginLogin of
// `passkey-ceremony`, whose one refusal, auth.ErrPasskeyNotConfigured, covers
// an unknown or inactive user, one without TOTP or without a passkey, passkeys
// off or an origin that cannot hold one, and the library's refusal (amendment
// 508). The facts are read in the old code's order (legacy:
// server/internal/auth/passkeys.go:178-212, :491-517).
func (s *Service) BeginPasskeyLogin(dl wait.Deadline, username, origin string) (PasskeyOptions, error) {
	found, err := s.cfg.Catalog.UserByName(dl, username)
	if err != nil {
		return PasskeyOptions{}, fmt.Errorf("get user by username: %w", err)
	}
	facts := auth.PasskeyBeginFacts{Found: found.Found, User: found.User}
	var rows []store.Passkey
	if found.Found && found.User.IsActive {
		st, err := s.status(dl, found.User.ID)
		if err != nil {
			return PasskeyOptions{}, err
		}
		facts.TOTPEnabled = st.TOTPEnabled
		if st.TOTPEnabled {
			if rows, err = s.cfg.Catalog.Passkeys(dl, found.User.ID); err != nil {
				return PasskeyOptions{}, fmt.Errorf("list user passkeys: %w", err)
			}
			facts.PasskeyCount = len(rows)
		}
	}
	var (
		assertion  *protocol.CredentialAssertion
		session    *webauthn.SessionData
		normalized string
	)
	if facts.Found && facts.User.IsActive && facts.TOTPEnabled && facts.PasskeyCount > 0 {
		var wa *webauthn.WebAuthn
		wa, normalized, facts.Unavailable = s.relyingParty(origin)
		if facts.Unavailable == nil {
			assertion, session, facts.Unavailable = wa.BeginLogin(waUserOf(found.User, rows), webauthn.WithUserVerification(protocol.VerificationRequired))
		}
	}
	if err := s.ceremonies.BeginLogin(facts); err != nil {
		return PasskeyOptions{}, err
	}
	token, err := s.passkeyChallenge(passkeyClaims{
		Purpose: passkeyPurposeLogin, Origin: normalized, UserID: int64(found.User.ID), Username: found.User.Username,
		AuthVersion: found.User.AuthVersion, SessionData: *session,
	})
	if err != nil {
		return PasskeyOptions{}, fmt.Errorf("issue passkey challenge: %w", err)
	}
	return PasskeyOptions{Options: assertion, ChallengeToken: token}, nil
}

// VerifyPasskeyLogin answers a passkey challenge with an assertion. Like an
// MFA challenge it is single-use per success (DESIGN 6.4).
//
// A token that is no login challenge is idle x VerifyLoginBad (refused); an
// expired one login_challenge x ChallengeExpires (-> idle, answered
// ErrExpiredPasskeyChallenge); every refusal under the reservation is
// login_challenge x VerifyLoginBad, which releases it.
func (s *Service) VerifyPasskeyLogin(dl wait.Deadline, challengeToken string, credential []byte, origin string) (*Session, error) {
	claims, err := s.parsePasskeyChallenge(challengeToken, passkeyPurposeLogin)
	switch {
	case errors.Is(err, auth.ErrExpiredPasskeyChallenge):
		return nil, answered(takes(auth.PkTable, auth.PkLoginChallenge, auth.PkChallengeExpires, auth.PkIdle), err)
	case err != nil:
		return nil, refusedAs(auth.PkTable, auth.PkIdle, auth.PkVerifyLoginBad, err)
	}
	jti := challengeID(claims.ID, challengeToken)
	reserved := s.ceremonies.Reserve(jti, claims.ExpiresAt.Time, s.Now())
	if errors.Is(reserved, ErrChallengeSpent) {
		return nil, fmt.Errorf("%w: %w", auth.ErrInvalidPasskeyChallenge, reserved)
	}
	return verified(reserved,
		func() error { return s.ceremonies.Release(jti) },
		func() { s.ceremonies.Commit(jti) },
		func() (*Session, error) { return s.verifyPasskeyLogin(dl, claims, credential, origin) })
}

func (s *Service) verifyPasskeyLogin(dl wait.Deadline, claims *passkeyClaims, credential []byte, origin string) (*Session, error) {
	id := auth.UserID(claims.UserID)
	u, err := s.activeUser(dl, id)
	if err != nil {
		return nil, auth.ErrPasskeyNotConfigured
	}
	if u.AuthVersion != claims.AuthVersion {
		return nil, auth.ErrInvalidPasskeyChallenge
	}
	st, err := s.status(dl, id)
	if err != nil {
		return nil, err
	}
	if !st.TOTPEnabled || st.PasskeyCount == 0 {
		return nil, auth.ErrPasskeyNotConfigured
	}
	rows, err := s.cfg.Catalog.Passkeys(dl, id)
	if err != nil {
		return nil, fmt.Errorf("load passkeys: %w", err)
	}
	if len(rows) == 0 {
		return nil, auth.ErrPasskeyNotConfigured
	}
	wa, err := s.relyingPartyFor(claims, origin)
	if err != nil {
		return nil, err
	}
	parsed, err := protocol.ParseCredentialRequestResponseBytes(credential)
	if err != nil {
		return nil, auth.ErrInvalidPasskeyChallenge
	}
	validated, err := wa.ValidateLogin(waUserOf(u, rows), claims.SessionData, parsed)
	if err != nil {
		return nil, auth.ErrInvalidPasskeyChallenge
	}
	if signCountRegressed(validated, parsed.Response.AuthenticatorData.Counter) {
		return nil, fmt.Errorf("%w: %w", auth.ErrInvalidPasskeyChallenge, errSignCountRegressed)
	}
	used, err := s.cfg.Catalog.PasskeyLogin(dl, store.PasskeyUse{User: id, ClaimVersion: claims.AuthVersion, Credential: passkeyOf(*validated)})
	if err != nil {
		return nil, err
	}
	return s.issue(dl, used, auth.AssurancePasskey)
}

// BeginPasskeyEnrollment starts adding a passkey to the signed-in account:
// BeginEnroll of `passkey-ceremony`, whose refusals in the cell's order are
// an inactive user, no TOTP (auth.ErrTOTPRequiredForPasskey) and passkeys off
// or an origin that cannot hold one (amendment 508; legacy:
// server/internal/auth/passkeys.go:271-322).
func (s *Service) BeginPasskeyEnrollment(dl wait.Deadline, id auth.UserID, origin string) (PasskeyOptions, error) {
	found, err := s.cfg.Catalog.UserByID(dl, id)
	if err != nil {
		return PasskeyOptions{}, err
	}
	u := found.User
	facts := auth.PasskeyEnrollBeginFacts{Found: found.Found, User: u}
	var (
		rows       []store.Passkey
		wa         *webauthn.WebAuthn
		normalized string
	)
	if found.Found && u.IsActive {
		st, err := s.status(dl, id)
		if err != nil {
			return PasskeyOptions{}, err
		}
		facts.TOTPEnabled = st.TOTPEnabled
		if st.TOTPEnabled {
			if rows, err = s.cfg.Catalog.Passkeys(dl, id); err != nil {
				return PasskeyOptions{}, fmt.Errorf("load passkeys: %w", err)
			}
			wa, normalized, facts.Unavailable = s.relyingParty(origin)
		}
	}
	if err := s.ceremonies.BeginEnroll(facts); err != nil {
		return PasskeyOptions{}, err
	}
	user := waUserOf(u, rows)
	creation, session, err := wa.BeginRegistration(user,
		webauthn.WithResidentKeyRequirement(protocol.ResidentKeyRequirementRequired),
		webauthn.WithExclusions(webauthn.Credentials(user.WebAuthnCredentials()).CredentialDescriptors()),
		webauthn.WithExtensions(map[string]any{"credProps": true}),
	)
	if err != nil {
		return PasskeyOptions{}, fmt.Errorf("begin passkey enrollment: %w", err)
	}
	token, err := s.passkeyChallenge(passkeyClaims{
		Purpose: passkeyPurposeEnroll, Origin: normalized, UserID: int64(id), Username: u.Username,
		AuthVersion: u.AuthVersion, SessionData: *session,
	})
	if err != nil {
		return PasskeyOptions{}, fmt.Errorf("issue passkey enrollment challenge: %w", err)
	}
	return PasskeyOptions{Options: creation, ChallengeToken: token}, nil
}

// VerifyPasskeyEnrollment attaches a credential to the signed-in account with
// a `passkey_mutation` proof; the account's sessions are replaced.
func (s *Service) VerifyPasskeyEnrollment(dl wait.Deadline, id auth.UserID, challengeToken string, credential []byte, securityToken, origin string) (PasskeyEnrolled, error) {
	claims, err := s.parsePasskeyChallenge(challengeToken, passkeyPurposeEnroll)
	if err != nil {
		return PasskeyEnrolled{}, err
	}
	if claims.UserID != int64(id) {
		return PasskeyEnrolled{}, auth.ErrInvalidPasskeyChallenge
	}
	u, err := s.activeUser(dl, id)
	if err != nil {
		return PasskeyEnrolled{}, err
	}
	if u.AuthVersion != claims.AuthVersion {
		return PasskeyEnrolled{}, auth.ErrInvalidPasskeyChallenge
	}
	st, err := s.status(dl, id)
	if err != nil {
		return PasskeyEnrolled{}, err
	}
	if !st.TOTPEnabled {
		return PasskeyEnrolled{}, auth.ErrTOTPRequiredForPasskey
	}
	rows, err := s.cfg.Catalog.Passkeys(dl, id)
	if err != nil {
		return PasskeyEnrolled{}, fmt.Errorf("load passkeys: %w", err)
	}
	wa, err := s.relyingPartyFor(claims, origin)
	if err != nil {
		return PasskeyEnrolled{}, err
	}
	parsed, err := protocol.ParseCredentialCreationResponseBytes(credential)
	if err != nil {
		return PasskeyEnrolled{}, auth.ErrInvalidPasskeyChallenge
	}
	created, err := wa.CreateCredential(waUserOf(u, rows), claims.SessionData, parsed)
	if err != nil {
		return PasskeyEnrolled{}, auth.ErrInvalidPasskeyChallenge
	}
	added, err := s.cfg.Catalog.AddPasskey(dl, store.NewPasskey{
		User: id, ClaimUser: auth.UserID(claims.UserID), ClaimVersion: claims.AuthVersion,
		SecurityToken: securityToken, Credential: passkeyOf(*created),
	})
	if err != nil {
		return PasskeyEnrolled{}, err
	}
	sess, err := s.issue(dl, added.Changed.User, auth.AssuranceMFA)
	if err != nil {
		return PasskeyEnrolled{}, fmt.Errorf("issue replacement session: %w", err)
	}
	return PasskeyEnrolled{Credential: summaryOf(added.Passkey, added.Count), Session: sess}, nil
}

// DeletePasskey removes one credential with a `passkey_mutation` proof; the
// account's sessions are replaced.
func (s *Service) DeletePasskey(dl wait.Deadline, id auth.UserID, passkeyID int64, securityToken string) (StatusResult, error) {
	changed, err := s.cfg.Catalog.DeletePasskey(dl, id, passkeyID, securityToken)
	if err != nil {
		return StatusResult{}, err
	}
	sess, err := s.issue(dl, changed.User, auth.AssuranceMFA)
	if err != nil {
		return StatusResult{}, fmt.Errorf("issue replacement session: %w", err)
	}
	return StatusResult{Status: changed.Status, Session: sess}, nil
}
