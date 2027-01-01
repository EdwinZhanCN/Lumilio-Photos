package ops

import (
	"errors"
	"fmt"
	"strings"
	"time"

	"golang.org/x/crypto/bcrypt"

	"lumilio.dev/server/internal/auth"
	"lumilio.dev/server/internal/auth/compose"
	"lumilio.dev/server/internal/auth/store"
	"lumilio.dev/server/internal/catalog"
	"lumilio.dev/server/internal/kernel/owner"
	"lumilio.dev/server/internal/kernel/wait"
)

// Session is what an operation that may issue a browser session answers: the
// user, the access token and the refresh credential of the session, or the
// next challenge (legacy: server/internal/auth/service.go:84-95).
type Session struct {
	User *compose.View
	// AccessToken and ExpiresAt are the signed access token and its expiry.
	AccessToken string
	ExpiresAt   time.Time
	// RefreshToken is the refresh credential: the cookie, never the body.
	RefreshToken string

	RequiresMFA bool
	MFAToken    string
	MFAMethods  []string

	BootstrapAdmin         bool
	RequiresPasswordChange bool
	PasswordChangeToken    string
}

// Issued reports whether the answer carries a refresh credential, which the
// http package installs as the cookie.
func (s *Session) Issued() bool { return s != nil && s.RefreshToken != "" }

// hashPassword is the policy and the bcrypt hash of a new password.
func hashPassword(password string) (string, error) {
	if err := auth.ValidatePassword(password); err != nil {
		return "", err
	}
	h, err := bcrypt.GenerateFromPassword([]byte(password), bcrypt.DefaultCost)
	if err != nil {
		return "", fmt.Errorf("hash password: %w", err)
	}
	return string(h), nil
}

func passwordMatches(hash, password string) bool {
	return bcrypt.CompareHashAndPassword([]byte(hash), []byte(password)) == nil
}

// issue is the session of a user: an access token and a refresh row of a new
// browser session.
func (s *Service) issue(dl wait.Deadline, u auth.User, assurance auth.Assurance) (*Session, error) {
	access, expires, err := s.accessToken(u)
	if err != nil {
		return nil, fmt.Errorf("error generating access token: %w", err)
	}
	refresh, err := randomHex(32)
	if err != nil {
		return nil, fmt.Errorf("error generating random token: %w", err)
	}
	if _, err := s.cfg.Catalog.IssueToken(dl, store.Issue{
		User: u.ID, Token: refresh, TTL: s.cfg.Auth.RefreshTokenTTL, AuthVersion: u.AuthVersion, Assurance: assurance,
	}); err != nil {
		return nil, fmt.Errorf("error generating refresh token: %w", err)
	}
	v, err := s.cfg.Catalog.ViewOf(dl, u)
	if err != nil {
		return nil, err
	}
	return &Session{User: &v, AccessToken: access, ExpiresAt: expires, RefreshToken: refresh}, nil
}

func (s *Service) viewOnly(dl wait.Deadline, u auth.User) (*compose.View, error) {
	v, err := s.cfg.Catalog.ViewOf(dl, u)
	if err != nil {
		return nil, err
	}
	return &v, nil
}

// Register creates an account and signs it in; the catalog's first account is
// the administrator. While registration is closed it is refused with
// auth.ErrRegistrationClosed, before the request is judged or its password
// hashed; the transaction that inserts decides again.
func (s *Service) Register(dl wait.Deadline, username, password string) (*Session, error) {
	open, err := s.cfg.Catalog.RegistrationOpen(dl)
	if err != nil {
		return nil, err
	}
	if !open {
		return nil, auth.RefuseClosedRegister()
	}
	name, err := auth.NormalizeUsername(username)
	if err != nil {
		return nil, err
	}
	hash, err := hashPassword(password)
	if err != nil {
		return nil, err
	}
	handle, err := randomBytes(auth.UserHandleBytes)
	if err != nil {
		return nil, fmt.Errorf("generate webauthn user handle: %w", err)
	}
	reg, err := s.cfg.Catalog.Register(dl, store.Registration{Username: name, PasswordHash: hash, UserHandle: handle})
	if err != nil {
		return nil, err
	}
	sess, err := s.issue(dl, reg.User, auth.AssurancePassword)
	if err != nil {
		return nil, err
	}
	sess.BootstrapAdmin = reg.BootstrapAdmin
	return sess, nil
}

// Login answers a password sign-in: a session, an MFA challenge or a
// password-change token (auth.DecideLogin). An unknown user, an inactive one
// and a wrong password are refused alike.
func (s *Service) Login(dl wait.Deadline, username, password string) (*Session, error) {
	found, err := s.cfg.Catalog.UserByName(dl, username)
	if err != nil {
		return nil, err
	}
	facts := auth.LoginFacts{Found: found.Found, User: found.User}
	if found.Found && found.User.IsActive {
		facts.PasswordOK = passwordMatches(found.User.PasswordHash, password)
		if facts.PasswordOK && !found.User.PasswordChangeRequired {
			if facts.MFA, err = s.cfg.Catalog.MFAFacts(dl, found.User.ID); err != nil {
				return nil, fmt.Errorf("error loading mfa status: %w", err)
			}
		}
	}
	plan := auth.DecideLogin(facts)
	u := found.User
	switch plan.Kind {
	case auth.LoginRefused:
		return nil, plan.Err
	case auth.LoginFailed:
		return nil, fmt.Errorf("error loading mfa status: %w", plan.Err)
	case auth.LoginPasswordChange:
		token, err := s.passwordChangeToken(u)
		if err != nil {
			return nil, err
		}
		v, err := s.viewOnly(dl, u)
		if err != nil {
			return nil, err
		}
		return &Session{User: v, RequiresPasswordChange: true, PasswordChangeToken: token}, nil
	case auth.LoginMFA:
		token, err := s.mfaChallenge(u, plan.Methods)
		if err != nil {
			return nil, fmt.Errorf("error creating mfa challenge: %w", err)
		}
		v, err := s.viewOnly(dl, u)
		if err != nil {
			return nil, err
		}
		return &Session{User: v, RequiresMFA: true, MFAToken: token, MFAMethods: append([]string(nil), plan.Methods...)}, nil
	case auth.LoginSession:
		// A failed last_login write is logged and does not fail the login.
		if updated, err := s.cfg.Catalog.RecordLogin(dl, u.ID); err != nil {
			s.log.Warn("failed to update last login", "user_id", int64(u.ID), "error", err)
		} else {
			u = updated
		}
		return s.issue(dl, u, auth.AssurancePassword)
	}
	return nil, fmt.Errorf("auth: login plan %d is not known", plan.Kind)
}

// LoginOptions is the public probe of identifier-first login.
func (s *Service) LoginOptions(dl wait.Deadline, username string) (auth.LoginOptions, error) {
	name, err := auth.NormalizeUsername(username)
	if err != nil {
		return auth.LoginOptions{}, err
	}
	found, err := s.cfg.Catalog.UserByName(dl, name)
	if err != nil {
		return auth.LoginOptions{}, fmt.Errorf("get user by username: %w", err)
	}
	if !found.Found || !found.User.IsActive {
		return auth.DecideLoginOptions(found.Found, false, 0), nil
	}
	facts, err := s.cfg.Catalog.MFAFacts(dl, found.User.ID)
	if err != nil {
		return auth.LoginOptions{}, fmt.Errorf("load mfa status: %w", err)
	}
	if _, _, err := auth.AssessMFA(facts); err != nil {
		return auth.LoginOptions{}, fmt.Errorf("load mfa status: %w", err)
	}
	return auth.DecideLoginOptions(true, true, facts.PasskeyCount), nil
}

// Refresh rotates a refresh credential: the presented row is revoked and a
// successor of the same session is issued in one transaction, and a revoked
// credential presented again revokes every session of its user. Whatever is
// not a rotation answers the plan's refusal (auth.DecideRefresh).
//
// wait.ErrTimeout means the rotation never ran, so the credential can be
// presented again. Past the rotation it cannot, so reading the answer does not
// end with the request's deadline and its failure is never that error.
func (s *Service) Refresh(dl wait.Deadline, token string) (*Session, error) {
	next, err := randomHex(32)
	if err != nil {
		return nil, fmt.Errorf("error generating random token: %w", err)
	}
	rot, err := s.cfg.Catalog.Refresh(dl, store.Rotation{Presented: token, Next: next, TTL: s.cfg.Auth.RefreshTokenTTL})
	if err != nil {
		return nil, err
	}
	if rot.Plan.Outcome == auth.RefreshReuse {
		s.log.Warn("refresh token reuse detected; revoked all sessions", "operation", "auth.refresh_token_reuse", "outcome", "sessions_revoked")
	}
	if rot.Plan.Outcome != auth.RefreshRotate {
		return nil, rot.Plan.Err
	}
	access, expires, err := s.accessToken(rot.User)
	if err != nil {
		return nil, fmt.Errorf("error generating access token: %w", err)
	}
	v, err := s.viewOnly(s.Cleanup(), rot.User)
	if err != nil {
		return nil, fmt.Errorf("the refresh credential was rotated, but its user could not be read: %v", err) //nolint:errorlint // the cause is %v on purpose: an ErrTimeout in it would say that the credential is still good
	}
	return &Session{User: v, AccessToken: access, ExpiresAt: expires, RefreshToken: next}, nil
}

// Logout ends the browser session of a refresh credential: every row of the
// session is revoked, whatever state the presented one is in. It runs on a
// deadline the end of the request does not withdraw (amendment 132); a
// credential no row has is not an error.
func (s *Service) Logout(token string) error {
	ended, err := s.cfg.Catalog.Logout(s.Cleanup(), token)
	if err != nil {
		return err
	}
	if ended.Plan.Err != nil && !errors.Is(ended.Plan.Err, auth.ErrTokenNotFound) {
		return ended.Plan.Err
	}
	return nil
}

// Replace revokes the refresh credential a request carried when it obtains a
// new session (auth.DecideReplaced): the old row alone, since the row just
// issued is of the same session. When the old row cannot be revoked the new
// session is discarded, so two sessions never stand where one was.
func (s *Service) Replace(previous, issued string) error {
	previous = strings.TrimSpace(previous)
	if previous == "" || previous == issued {
		return nil
	}
	if _, err := s.cfg.Catalog.RevokeToken(s.Cleanup(), previous); err != nil {
		_ = s.Discard(issued)
		return err
	}
	return nil
}

// Discard revokes a refresh credential that was issued and cannot be handed
// out (the cookie policy refused it).
func (s *Service) Discard(issued string) error {
	_, err := s.cfg.Catalog.RevokeToken(s.Cleanup(), issued)
	return err
}

// Authenticate verifies a Bearer access token: a signature, a user that is
// active with no password change pending, and the auth_version the token was
// issued for (legacy: server/internal/auth/service.go:379-410).
func (s *Service) Authenticate(dl wait.Deadline, token string) (auth.User, error) {
	claims, err := s.parseAccess(token)
	if err != nil {
		return auth.User{}, err
	}
	found, err := s.cfg.Catalog.UserByID(dl, auth.UserID(claims.UserID))
	if err != nil {
		return auth.User{}, err
	}
	if !found.Found || !found.User.Usable() || found.User.AuthVersion != claims.AuthVersion {
		return auth.User{}, auth.ErrInvalidToken
	}
	return found.User, nil
}

// MediaToken is a short-lived token for a media URL.
func (s *Service) MediaToken(dl wait.Deadline, id auth.UserID) (string, time.Time, error) {
	found, err := s.cfg.Catalog.UserByID(dl, id)
	if err != nil {
		return "", time.Time{}, err
	}
	if !found.Found || !found.User.Usable() {
		return "", time.Time{}, auth.ErrInvalidToken
	}
	return s.mediaToken(found.User)
}

// MediaClaims is what a verified media token admits: the token's user and the
// user row's role at the check, not the role signed into the token. A role
// change does not advance auth_version, so the old server answered the signed
// role until the token expired; amendment 567 departs from it, so a demotion
// or a promotion takes effect on a live token at once, as on a session.
type MediaClaims struct {
	User auth.UserID
	Role auth.Role // the user row's role at the check, not normalized (amendment 567)
}

// Admin reports whether the role is the admin role.
func (c MediaClaims) Admin() bool { return auth.IsAdminRole(string(c.Role)) }

// Scope is owner.Everyone() for an admin claim, owner.Of(User) otherwise.
func (c MediaClaims) Scope() owner.Scope {
	if c.Admin() {
		return owner.Everyone()
	}
	return owner.Of(c.User)
}

// CheckMediaToken verifies a media token with the media key and its scope,
// then reads the user on r (the caller's reader, DESIGN 9.3): an unknown
// user, an inactive one, a required password change or another auth_version
// refuses. It answers the token's user and the role of the row it read (the
// one read it makes; the token's signed role is not read). Every error matches
// auth.ErrInvalidToken (a parse failure is wrapped with it, a read error is
// replaced by it). It writes nothing.
//
// legacy: server/internal/auth/service.go:447-472; amendments 474, 567.
func (s *Service) CheckMediaToken(r *catalog.Reader, dl wait.Deadline, token string) (MediaClaims, error) {
	c := &mediaClaims{}
	t, err := s.parse(token, c, s.mediaKey)
	if err != nil {
		return MediaClaims{}, fmt.Errorf("error parsing media token: %w", errors.Join(auth.ErrInvalidToken, err))
	}
	if !t.Valid || c.Scope != mediaTokenScope {
		return MediaClaims{}, auth.ErrInvalidToken
	}
	found, err := s.cfg.Catalog.UserOn(r, dl, auth.UserID(c.UserID))
	if err != nil {
		return MediaClaims{}, auth.ErrInvalidToken
	}
	if !found.Found || !found.User.Usable() || found.User.AuthVersion != c.AuthVersion {
		return MediaClaims{}, auth.ErrInvalidToken
	}
	return MediaClaims{User: auth.UserID(c.UserID), Role: found.User.Role}, nil
}

// CompletePasswordChange takes a password-change token and a permanent
// password: the password is replaced, every session revoked, and a new one
// issued.
func (s *Service) CompletePasswordChange(dl wait.Deadline, token, newPassword string) (*Session, error) {
	claims, err := s.parsePasswordChange(token)
	if err != nil {
		return nil, err
	}
	hash, err := hashPassword(newPassword)
	if err != nil {
		return nil, err
	}
	u, err := s.cfg.Catalog.CompletePasswordChange(dl, auth.UserID(claims.UserID), claims.AuthVersion, hash)
	if err != nil {
		return nil, err
	}
	return s.issue(dl, u, auth.AssurancePassword)
}
