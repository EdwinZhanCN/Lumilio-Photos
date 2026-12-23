package ops

import (
	"time"

	"lumilio.dev/server/internal/auth"
	"lumilio.dev/server/internal/auth/compose"
	"lumilio.dev/server/internal/auth/store"
	"lumilio.dev/server/internal/catalog"
	"lumilio.dev/server/internal/kernel/wait"
)

// Catalog is what the operations ask of the catalog: one method for each read
// and each write. Its production form (NewCatalog) puts each read on a
// snapshot of the reader and each write on the foreground writer under its
// budget; a test gives the operations a Catalog of its own, so what is tested
// is the operations' decisions, and the transaction bodies are tested in
// auth/store and auth/compose. Every request of the unit submits on the
// foreground handle (DESIGN 6.1, amendment 413).
type Catalog interface {
	UserByID(dl wait.Deadline, id auth.UserID) (store.Found, error)
	UserByName(dl wait.Deadline, name string) (store.Found, error)
	// UserOn is the one read that takes the caller's reader: a media request's
	// own (DESIGN 9.3, amendment 474), not the one the Catalog was built on.
	UserOn(r *catalog.Reader, dl wait.Deadline, id auth.UserID) (store.Found, error)
	View(dl wait.Deadline, id auth.UserID) (compose.Found, error)
	ViewOf(dl wait.Deadline, u auth.User) (compose.View, error)
	MFAFacts(dl wait.Deadline, id auth.UserID) (auth.MFAFacts, error)
	TOTP(dl wait.Deadline, id auth.UserID) (store.TOTPCredential, error)
	Passkeys(dl wait.Deadline, id auth.UserID) ([]store.Passkey, error)
	PendingTOTP(dl wait.Deadline, user auth.UserID, token string, now time.Time) ([]byte, error)

	RegistrationOpen(dl wait.Deadline) (bool, error)
	Register(dl wait.Deadline, p store.Registration) (store.Registered, error)
	RecordLogin(dl wait.Deadline, id auth.UserID) (auth.User, error)
	IssueToken(dl wait.Deadline, p store.Issue) (auth.TokenRow, error)
	RevokeToken(dl wait.Deadline, token string) (bool, error)
	Refresh(dl wait.Deadline, p store.Rotation) (store.Rotated, error)
	Logout(dl wait.Deadline, token string) (store.Ended, error)
	ChangePassword(dl wait.Deadline, p store.PasswordChange) (auth.User, error)
	CompletePasswordChange(dl wait.Deadline, id auth.UserID, tokenAuthVersion int64, newHash string) (auth.User, error)
	ResetAccess(dl wait.Deadline, actor, target auth.UserID, newHash string) (store.ResetResult, error)
	VerifyLogin(dl wait.Deadline, p store.LoginFactor) (auth.User, error)
	IssueProof(dl wait.Deadline, p store.ProofRequest) (store.Proof, error)
	BeginTOTP(dl wait.Deadline, p store.NewSetup) (store.Started, error)
	EnableTOTP(dl wait.Deadline, p store.Enabling) (store.Enabled, error)
	DisableTOTP(dl wait.Deadline, user auth.UserID, securityToken string) (store.Changed, error)
	RegenerateRecovery(dl wait.Deadline, user auth.UserID, securityToken string, hashes []string) (store.Changed, error)
	AddPasskey(dl wait.Deadline, p store.NewPasskey) (store.Added, error)
	DeletePasskey(dl wait.Deadline, user auth.UserID, passkeyID int64, securityToken string) (store.Changed, error)
	PasskeyLogin(dl wait.Deadline, p store.PasskeyUse) (auth.User, error)
	UpdateOwn(dl wait.Deadline, user auth.UserID, displayName *string, avatar compose.AvatarEdit) (compose.View, error)
	AdminUpdate(dl wait.Deadline, actor, target auth.UserID, edit auth.UserEdit, avatar compose.AvatarEdit) (compose.View, error)
}

// NewCatalog is the Catalog over the generation's catalog.
func NewCatalog(reader *catalog.Reader, foreground *catalog.Writer) Catalog {
	return liveCatalog{reader: reader, fg: foreground}
}

type liveCatalog struct {
	reader *catalog.Reader
	fg     *catalog.Writer
}

var (
	users         = store.Users{}
	tokens        = store.RefreshTokens{}
	factors       = store.Factors{}
	passkeys      = store.Passkeys{}
	enrolments    = store.TOTPEnrollments{}
	proofs        = store.SecurityVerifications{}
	recovery      = store.RecoveryCodes{}
	mfa           = store.MFA{}
	profiles      = compose.Profiles{}
	registrations = compose.Registrations{}
)

func (c liveCatalog) view(dl wait.Deadline) wait.Deadline  { return dl.Within(wait.ReadSnapshot) }
func (c liveCatalog) write(dl wait.Deadline) wait.Deadline { return dl.Within(wait.WriteForeground) }

func (c liveCatalog) UserByID(dl wait.Deadline, id auth.UserID) (store.Found, error) {
	return catalog.View(c.reader, c.view(dl), users.Lookup(id))
}
func (c liveCatalog) UserOn(r *catalog.Reader, dl wait.Deadline, id auth.UserID) (store.Found, error) {
	return catalog.View(r, c.view(dl), users.Lookup(id))
}
func (c liveCatalog) UserByName(dl wait.Deadline, name string) (store.Found, error) {
	return catalog.View(c.reader, c.view(dl), users.ByUsername(name))
}
func (c liveCatalog) View(dl wait.Deadline, id auth.UserID) (compose.Found, error) {
	return catalog.View(c.reader, c.view(dl), profiles.View(id))
}
func (c liveCatalog) ViewOf(dl wait.Deadline, u auth.User) (compose.View, error) {
	return catalog.View(c.reader, c.view(dl), profiles.ViewOf(u))
}
func (c liveCatalog) MFAFacts(dl wait.Deadline, id auth.UserID) (auth.MFAFacts, error) {
	return catalog.View(c.reader, c.view(dl), factors.Facts(id))
}
func (c liveCatalog) TOTP(dl wait.Deadline, id auth.UserID) (store.TOTPCredential, error) {
	return catalog.View(c.reader, c.view(dl), factors.TOTP(id))
}
func (c liveCatalog) Passkeys(dl wait.Deadline, id auth.UserID) ([]store.Passkey, error) {
	return catalog.View(c.reader, c.view(dl), passkeys.List(id))
}
func (c liveCatalog) PendingTOTP(dl wait.Deadline, user auth.UserID, token string, now time.Time) ([]byte, error) {
	return catalog.View(c.reader, c.view(dl), enrolments.Pending(user, token, now))
}

func (c liveCatalog) RegistrationOpen(dl wait.Deadline) (bool, error) {
	return catalog.View(c.reader, c.view(dl), registrations.Open())
}
func (c liveCatalog) Register(dl wait.Deadline, p store.Registration) (store.Registered, error) {
	return catalog.Transact(c.fg, c.write(dl), registrations.Register(p))
}
func (c liveCatalog) RecordLogin(dl wait.Deadline, id auth.UserID) (auth.User, error) {
	return catalog.Transact(c.fg, c.write(dl), users.RecordLogin(id))
}
func (c liveCatalog) IssueToken(dl wait.Deadline, p store.Issue) (auth.TokenRow, error) {
	return catalog.Transact(c.fg, c.write(dl), tokens.Issue(p))
}
func (c liveCatalog) RevokeToken(dl wait.Deadline, token string) (bool, error) {
	return catalog.Transact(c.fg, c.write(dl), tokens.Revoke(token))
}
func (c liveCatalog) Refresh(dl wait.Deadline, p store.Rotation) (store.Rotated, error) {
	return catalog.Transact(c.fg, c.write(dl), tokens.Refresh(p))
}
func (c liveCatalog) Logout(dl wait.Deadline, token string) (store.Ended, error) {
	return catalog.Transact(c.fg, c.write(dl), tokens.Logout(token))
}
func (c liveCatalog) ChangePassword(dl wait.Deadline, p store.PasswordChange) (auth.User, error) {
	return catalog.Transact(c.fg, c.write(dl), users.ChangePassword(p))
}
func (c liveCatalog) CompletePasswordChange(dl wait.Deadline, id auth.UserID, v int64, newHash string) (auth.User, error) {
	return catalog.Transact(c.fg, c.write(dl), users.CompleteRequiredPasswordChange(id, v, newHash))
}
func (c liveCatalog) ResetAccess(dl wait.Deadline, actor, target auth.UserID, newHash string) (store.ResetResult, error) {
	return catalog.Transact(c.fg, c.write(dl), users.ResetAccess(actor, target, newHash))
}
func (c liveCatalog) VerifyLogin(dl wait.Deadline, p store.LoginFactor) (auth.User, error) {
	return catalog.Transact(c.fg, c.write(dl), mfa.VerifyLogin(p))
}
func (c liveCatalog) IssueProof(dl wait.Deadline, p store.ProofRequest) (store.Proof, error) {
	return catalog.Transact(c.fg, c.write(dl), proofs.Issue(p))
}
func (c liveCatalog) BeginTOTP(dl wait.Deadline, p store.NewSetup) (store.Started, error) {
	return catalog.Transact(c.fg, c.write(dl), enrolments.Begin(p))
}
func (c liveCatalog) EnableTOTP(dl wait.Deadline, p store.Enabling) (store.Enabled, error) {
	return catalog.Transact(c.fg, c.write(dl), enrolments.Enable(p))
}
func (c liveCatalog) DisableTOTP(dl wait.Deadline, user auth.UserID, token string) (store.Changed, error) {
	return catalog.Transact(c.fg, c.write(dl), mfa.DisableTOTP(user, token))
}
func (c liveCatalog) RegenerateRecovery(dl wait.Deadline, user auth.UserID, token string, hashes []string) (store.Changed, error) {
	return catalog.Transact(c.fg, c.write(dl), recovery.Regenerate(user, token, hashes))
}
func (c liveCatalog) AddPasskey(dl wait.Deadline, p store.NewPasskey) (store.Added, error) {
	return catalog.Transact(c.fg, c.write(dl), mfa.AddPasskey(p))
}
func (c liveCatalog) DeletePasskey(dl wait.Deadline, user auth.UserID, id int64, token string) (store.Changed, error) {
	return catalog.Transact(c.fg, c.write(dl), mfa.DeletePasskey(user, id, token))
}
func (c liveCatalog) PasskeyLogin(dl wait.Deadline, p store.PasskeyUse) (auth.User, error) {
	return catalog.Transact(c.fg, c.write(dl), mfa.PasskeyLogin(p))
}
func (c liveCatalog) UpdateOwn(dl wait.Deadline, user auth.UserID, name *string, avatar compose.AvatarEdit) (compose.View, error) {
	return catalog.Transact(c.fg, c.write(dl), profiles.UpdateOwn(user, name, avatar))
}
func (c liveCatalog) AdminUpdate(dl wait.Deadline, actor, target auth.UserID, edit auth.UserEdit, avatar compose.AvatarEdit) (compose.View, error) {
	return catalog.Transact(c.fg, c.write(dl), profiles.AdminUpdate(actor, target, edit, avatar))
}
