package store

import (
	"errors"
	"fmt"

	"lumilio.dev/server/internal/cloud"
	"lumilio.dev/server/internal/kernel/db"
	"lumilio.dev/server/internal/kernel/id"
	"lumilio.dev/server/internal/kernel/owner"
)

// Credentials is the only writer of cloud_credentials: machine
// cloud-credential. A status is written only along a cell of the table: each
// function reads the row, asks the model's decision (cloud.Decide...), and
// writes the state it returns. A missing row is cloud.ErrNotFound. An event
// of a request reads the row unscoped and gives the decision whether the
// scope sees the row's owner: a scope that does not is the cell's owner
// refusal, cloud.ErrAccessDenied, stepped first (legacy:
// getAuthorizedCredential, sync_service.go:1009-1030; amendment 525). A read
// that is no event (Get) refuses it itself.
type Credentials struct{}

// AuthResult is what a provider's authentication returned and the row keeps
// (legacy: CredentialAuthResult, sync_service.go:1044-1075). Status is
// connected or pending_challenge. A nil PublicConfig, a nil Secret and an
// empty ArtifactDir leave the stored value as it is.
type AuthResult struct {
	Status       cloud.CredentialState
	PublicConfig map[string]string
	Secret       []byte
	ArtifactDir  string
}

// NewCredential is the identity of a credential and the result of its first
// authentication. ID is used only when no row of (Provider, IdentityHash)
// exists; otherwise the existing row is updated and keeps its id, its display
// name and its identity (sync_service.go:967-1007).
type NewCredential struct {
	ID             id.ID
	Provider       string
	DisplayName    string
	IdentityHash   string
	MaskedIdentity string
	Auth           AuthResult
}

// credentialRow is a row of cloud_credentials as every read of the table
// returns it (the generated row types of the four reads are this struct).
type credentialRow = credentialByIDRow

func credentialOf(r credentialRow) (cloud.Credential, error) {
	c := cloud.Credential{Provider: r.Provider, DisplayName: r.DisplayName, IdentityHash: r.IdentityHash, MaskedIdentity: r.MaskedIdentity}
	var err error
	if c.ID, err = parseID(r.CredentialID); err != nil {
		return cloud.Credential{}, err
	}
	st, ok := cloud.StatusOf(r.Status)
	if !ok {
		return cloud.Credential{}, fmt.Errorf("cloud store: credential %s has status %q", r.CredentialID, r.Status)
	}
	c.Status, c.Owner = st, owner.UserID(r.OwnerID)
	if r.ArtifactDir != nil {
		c.ArtifactDir = *r.ArtifactDir
	}
	c.CreatedAt, c.UpdatedAt = timeOf(r.CreatedAt), timeOf(r.UpdatedAt)
	c.PublicConfig = decodeMap(r.PublicConfig)
	if len(r.SecretCiphertext) > 0 {
		c.Secret = r.SecretCiphertext
	}
	return c, nil
}

func loadCredential(q db.Query, cid id.ID) (cloud.Credential, error) {
	r, err := credentialByID(q, credentialByIDParams{CredentialID: idParam(cid)})
	if noRows(err) {
		return cloud.Credential{}, cloud.ErrNotFound
	}
	if err != nil {
		return cloud.Credential{}, err
	}
	return credentialOf(r)
}

// forEvent reads a credential for an event of a request: the row and whether
// the scope sees its owner, which the decision steps as the cell's owner
// refusal.
func forEvent(q db.Query, scope owner.Scope, cid id.ID) (c cloud.Credential, owns bool, err error) {
	c, err = loadCredential(q, cid)
	if err != nil {
		return cloud.Credential{}, false, err
	}
	return c, scope.Sees(c.Owner), nil
}

// authorized reads a credential the scope sees, for a read that is no event
// of the machine and for the import's own event (import-forceauth-fail), whose
// cells name no owner refusal: the system's scope sees every owner.
func authorized(q db.Query, scope owner.Scope, cid id.ID) (cloud.Credential, error) {
	c, err := loadCredential(q, cid)
	if err != nil {
		return cloud.Credential{}, err
	}
	if err := seenBy(scope, c.Owner); err != nil {
		return cloud.Credential{}, err
	}
	return c, nil
}

// GetCredential reads a credential of the scope.
func GetCredential(q db.Query, scope owner.Scope, cid id.ID) (cloud.Credential, error) {
	return authorized(q, scope, cid)
}

// CredentialByIdentity reads the row of an identity for event create, before
// the provider authenticates (sync_service.go:263-270), whatever its state (a
// removed credential keeps its identity hash and is found: revival,
// sync_service.go:977-985). found is false when there is none. A row whose
// owner the scope does not see is the create cell's owner refusal,
// cloud.ErrAccessDenied (cloud.CheckCreate; amendment 525).
func CredentialByIdentity(q db.Query, scope owner.Scope, provider, identityHash string) (c cloud.Credential, found bool, err error) {
	c, found, err = byIdentity(q, provider, identityHash)
	if err != nil || !found {
		return cloud.Credential{}, false, err
	}
	if err := cloud.CheckCreate(c.Status, scope.Sees(c.Owner)); err != nil {
		return cloud.Credential{}, false, err
	}
	return c, true, nil
}

func byIdentity(q db.Query, provider, identityHash string) (cloud.Credential, bool, error) {
	r, err := credentialByIdentity(q, credentialByIdentityParams{Provider: provider, IdentityHash: identityHash})
	if noRows(err) {
		return cloud.Credential{}, false, nil
	}
	if err != nil {
		return cloud.Credential{}, false, err
	}
	c, err := credentialOf(credentialRow(r))
	if err != nil {
		return cloud.Credential{}, false, err
	}
	return c, true, nil
}

// ListCredentials lists the credentials of the scope that are not removed,
// newest first.
func ListCredentials(q db.Query, scope owner.Scope) ([]cloud.Credential, error) {
	var rows []credentialRow
	switch user, one := scope.User(); {
	case one:
		rs, err := credentialsOfOwner(q, credentialsOfOwnerParams{OwnerID: int64(user)})
		if err != nil {
			return nil, err
		}
		for _, r := range rs {
			rows = append(rows, credentialRow(r))
		}
	case scope.IsEveryone() || scope.IsSystem():
		rs, err := allCredentials(q)
		if err != nil {
			return nil, err
		}
		for _, r := range rs {
			rows = append(rows, credentialRow(r))
		}
	default:
		return nil, nil
	}
	var out []cloud.Credential
	for _, r := range rows {
		c, err := credentialOf(r)
		if err != nil {
			return nil, err
		}
		out = append(out, c)
	}
	return out, nil
}

// writeAuth stores an authentication result over a row, keeping what the
// result leaves out (sync_service.go:1033-1060).
func writeAuth(tx db.Tx, cur cloud.Credential, a AuthResult) error {
	pc := a.PublicConfig
	if pc == nil {
		pc = cur.PublicConfig
	}
	enc, err := encodeMap(pc)
	if err != nil {
		return err
	}
	secret := a.Secret
	if secret == nil {
		secret = cur.Secret
	}
	dir := a.ArtifactDir
	if dir == "" {
		dir = cur.ArtifactDir
	}
	err = writeCredentialAuth(tx, writeCredentialAuthParams{
		CredentialID: idParam(cur.ID), Status: string(a.Status), PublicConfig: enc, SecretCiphertext: secret,
		ArtifactDir: optString(dir), UpdatedAt: db.TimeOf(tx.Now()),
	})
	if err != nil {
		return fmt.Errorf("update cloud credential: %w", err)
	}
	return nil
}

func setStatus(tx db.Tx, cid id.ID, to cloud.CredentialState) error {
	err := setCredentialStatus(tx, setCredentialStatusParams{CredentialID: idParam(cid), Status: string(to), UpdatedAt: db.TimeOf(tx.Now())})
	if err != nil {
		return fmt.Errorf("update cloud credential status: %w", err)
	}
	return nil
}

// CreateCredential is event create. An identity with no row is inserted owned
// by the actor (a real user, whom the scope must see) with the status of the
// result; an identity that has a row, whatever its state and even a removed
// one, is updated in place if the scope sees its owner (else the cell's owner
// refusal, amendment 525), and keeps its owner.
// The scope authorizes an existing row, the actor owns a new one: an
// administrator's scope is Everyone and the actor is the administrator's own
// user (legacy upsertCredentialForAuth, sync_service.go:981-1005). created says
// which.
func CreateCredential(tx db.Tx, scope owner.Scope, actor owner.UserID, n NewCredential) (c cloud.Credential, created bool, err error) {
	if !scope.Valid() || n.Provider == "" || n.IdentityHash == "" || !cloud.IsAuthState(n.Auth.Status) {
		return cloud.Credential{}, false, cloud.ErrInvalid
	}
	existing, found, err := byIdentity(tx, n.Provider, n.IdentityHash)
	if err != nil {
		return cloud.Credential{}, false, err
	}
	if found {
		to, err := cloud.DecideCreate(existing.Status, scope.Sees(existing.Owner), n.Auth.Status)
		if err != nil {
			return cloud.Credential{}, false, err
		}
		n.Auth.Status = to
		if err := writeAuth(tx, existing, n.Auth); err != nil {
			return cloud.Credential{}, false, err
		}
		// TODO(port): a revived credential keeps masked_identity '' as the old
		// update did (UpdateCloudCredentialAuthState does not restore it).
		c, err = loadCredential(tx, existing.ID)
		return c, false, err
	}
	if actor <= 0 || n.ID.IsZero() {
		return cloud.Credential{}, false, cloud.ErrInvalid
	}
	if !scope.Sees(actor) {
		// The actor owns the new row and acts within the scope; Absent x create
		// names no refusal, so a scope that does not see its own actor is the
		// caller's error, not a 403.
		return cloud.Credential{}, false, fmt.Errorf("%w: the scope does not see its actor", cloud.ErrInvalid)
	}
	to, err := cloud.DecideCreate(cloud.CredAbsent, true, n.Auth.Status)
	if err != nil {
		return cloud.Credential{}, false, err
	}
	enc, err := encodeMap(n.Auth.PublicConfig)
	if err != nil {
		return cloud.Credential{}, false, err
	}
	at := db.TimeOf(tx.Now())
	if err := insertCredential(tx, insertCredentialParams{
		CredentialID: idParam(n.ID), Provider: n.Provider, DisplayName: n.DisplayName, IdentityHash: n.IdentityHash,
		MaskedIdentity: n.MaskedIdentity, Status: string(to), PublicConfig: enc, SecretCiphertext: n.Auth.Secret,
		ArtifactDir: optString(n.Auth.ArtifactDir), OwnerID: int64(actor), CreatedAt: at,
	}); err != nil {
		return cloud.Credential{}, false, fmt.Errorf("insert cloud credential: %w", err)
	}
	c, err = loadCredential(tx, n.ID)
	return c, true, err
}

// VerifyCredential is event verify-ok (res holds the result of the accepted
// challenge) or verify-fail (res is nil). pending says the process holds the
// pending authentication entry; without one the answer is the verify-ok
// cell's refusal, wrapped in cloud.ErrNoPendingChallenge, and nothing is
// written (amendment 494). A refused challenge puts the credential in error,
// a removed one stays removed and nothing is written.
func VerifyCredential(tx db.Tx, scope owner.Scope, cid id.ID, pending bool, res *AuthResult) (cloud.Credential, error) {
	cur, owns, err := forEvent(tx, scope, cid)
	if err != nil {
		return cloud.Credential{}, err
	}
	var auth cloud.CredentialState
	if res != nil {
		auth = res.Status
	}
	to, err := cloud.DecideVerify(cur.Status, owns, pending, res != nil, auth)
	if err != nil {
		return cloud.Credential{}, err
	}
	switch {
	case res != nil:
		r := *res
		r.Status = to
		err = writeAuth(tx, cur, r)
	case to != cur.Status || cur.Status == cloud.CredError:
		// error to error still writes updated_at (UpdateCloudCredentialStatus
		// sets it on every call, cloud_credentials.sql:39-43); a removed
		// credential's refused challenge writes nothing.
		err = setStatus(tx, cid, to)
	}
	if err != nil {
		return cloud.Credential{}, err
	}
	return loadCredential(tx, cid)
}

// DisconnectCredential is event disconnect: disabled.
func DisconnectCredential(tx db.Tx, scope owner.Scope, cid id.ID) (cloud.Credential, error) {
	cur, owns, err := forEvent(tx, scope, cid)
	if err != nil {
		return cloud.Credential{}, err
	}
	to, err := cloud.DecideDisconnect(cur.Status, owns)
	if err != nil {
		return cloud.Credential{}, err
	}
	if err := setStatus(tx, cid, to); err != nil {
		return cloud.Credential{}, err
	}
	return loadCredential(tx, cid)
}

// CheckReconnect reads a credential for a reconnect and returns the table's
// refusal of reconnect-no-password or reconnect-password (another owner's
// row first, then Absent and removed) before any provider call is made.
func CheckReconnect(q db.Query, scope owner.Scope, cid id.ID, withPassword bool) (cloud.Credential, error) {
	cur, owns, err := forEvent(q, scope, cid)
	if err != nil {
		return cloud.Credential{}, err
	}
	if err := cloud.CheckReconnect(cur.Status, owns, withPassword); err != nil {
		return cloud.Credential{}, err
	}
	return cur, nil
}

// ReconnectSession is event reconnect-no-password with a valid stored
// session: the credential is connected (a connected one is a no-op that still
// writes its update time, as the old status update did).
func ReconnectSession(tx db.Tx, scope owner.Scope, cid id.ID) (cloud.Credential, error) {
	cur, owns, err := forEvent(tx, scope, cid)
	if err != nil {
		return cloud.Credential{}, err
	}
	to, err := cloud.DecideReconnectSession(cur.Status, owns)
	if err != nil {
		return cloud.Credential{}, err
	}
	if err := setStatus(tx, cid, to); err != nil {
		return cloud.Credential{}, err
	}
	return loadCredential(tx, cid)
}

// ReconnectPassword is event reconnect-password: the result of a full
// authentication of an existing credential.
func ReconnectPassword(tx db.Tx, scope owner.Scope, cid id.ID, res AuthResult) (cloud.Credential, error) {
	cur, owns, err := forEvent(tx, scope, cid)
	if err != nil {
		return cloud.Credential{}, err
	}
	to, err := cloud.DecideReconnectPassword(cur.Status, owns, res.Status)
	if err != nil {
		return cloud.Credential{}, err
	}
	res.Status = to
	if err := writeAuth(tx, cur, res); err != nil {
		return cloud.Credential{}, err
	}
	return loadCredential(tx, cid)
}

// RemoveCredential is event remove: the credential's bindings are disabled
// and the credential is retired in the same transaction, its secret, public
// config, artifact directory and masked identity cleared and its identity hash
// kept (cloud_credentials.sql:55-63; the old code did the two as separate
// statements). A second remove is idempotent. The caller removes the artifact
// directory named by the returned row's predecessor: it is read here first and
// returned as Previous.
func RemoveCredential(tx db.Tx, scope owner.Scope, cid id.ID) (Removed, error) {
	cur, owns, err := forEvent(tx, scope, cid)
	if err != nil {
		return Removed{}, err
	}
	to, err := cloud.DecideRemove(cur.Status, owns)
	if err != nil {
		return Removed{}, err
	}
	if err := disableBindings(tx, disableBindingsParams{CredentialID: idParam(cid), UpdatedAt: db.TimeOf(tx.Now())}); err != nil {
		return Removed{}, fmt.Errorf("disable cloud bindings: %w", err)
	}
	if err := retireCredential(tx, retireCredentialParams{CredentialID: idParam(cid), Status: string(to), UpdatedAt: db.TimeOf(tx.Now())}); err != nil {
		return Removed{}, fmt.Errorf("retire cloud credential: %w", err)
	}
	now, err := loadCredential(tx, cid)
	return Removed{Credential: now, Previous: cur}, err
}

// Removed is the result of RemoveCredential: the retired row and the row as
// it was, whose ArtifactDir the caller deletes from disk.
type Removed struct {
	Credential cloud.Credential
	Previous   cloud.Credential
}

// ForceAuthFailed is event import-forceauth-fail: the import found the
// stored session invalid. The credential becomes error, except a disabled or
// removed one, which stays and is not written (changed false). An error
// credential stays error but is written, for its update time
// (UpdateCloudCredentialStatus, cloud_credentials.sql:39-43; sync_service.go:333-336,
// 841-845). A credential that does not exist is cloud.ErrNotFound; the old
// code ignored that. The import is the system's: it passes owner.System().
func ForceAuthFailed(tx db.Tx, scope owner.Scope, cid id.ID) (changed bool, err error) {
	cur, err := authorized(tx, scope, cid)
	if err != nil {
		if errors.Is(err, cloud.ErrNotFound) {
			// The cell refuses with "no row"; report it as the model does.
			_, _, refusal := cloud.DecideForceAuthFailed(cloud.CredAbsent)
			return false, errors.Join(cloud.ErrNotFound, refusal)
		}
		return false, err
	}
	to, changed, err := cloud.DecideForceAuthFailed(cur.Status)
	if err != nil || (!changed && cur.Status != cloud.CredError) {
		return false, err
	}
	return true, setStatus(tx, cid, to)
}

// Write and read values of the operations above.

// Create is CreateCredential as a write.
func (Credentials) Create(scope owner.Scope, actor owner.UserID, n NewCredential) db.Write[CreatedCredential] {
	return func(tx db.Tx) (CreatedCredential, error) {
		c, created, err := CreateCredential(tx, scope, actor, n)
		return CreatedCredential{Credential: c, Created: created}, err
	}
}

// CreatedCredential is the result of Create.
type CreatedCredential struct {
	Credential cloud.Credential
	// Created is false when an existing identity was updated in place.
	Created bool
}

// Verify is VerifyCredential as a write.
func (Credentials) Verify(scope owner.Scope, cid id.ID, pending bool, res *AuthResult) db.Write[cloud.Credential] {
	return func(tx db.Tx) (cloud.Credential, error) { return VerifyCredential(tx, scope, cid, pending, res) }
}

// Disconnect is DisconnectCredential as a write.
func (Credentials) Disconnect(scope owner.Scope, cid id.ID) db.Write[cloud.Credential] {
	return func(tx db.Tx) (cloud.Credential, error) { return DisconnectCredential(tx, scope, cid) }
}

// ReconnectSession is ReconnectSession as a write.
func (Credentials) ReconnectSession(scope owner.Scope, cid id.ID) db.Write[cloud.Credential] {
	return func(tx db.Tx) (cloud.Credential, error) { return ReconnectSession(tx, scope, cid) }
}

// ReconnectPassword is ReconnectPassword as a write.
func (Credentials) ReconnectPassword(scope owner.Scope, cid id.ID, res AuthResult) db.Write[cloud.Credential] {
	return func(tx db.Tx) (cloud.Credential, error) { return ReconnectPassword(tx, scope, cid, res) }
}

// Remove is RemoveCredential as a write.
func (Credentials) Remove(scope owner.Scope, cid id.ID) db.Write[Removed] {
	return func(tx db.Tx) (Removed, error) { return RemoveCredential(tx, scope, cid) }
}

// ForceAuthFailed is ForceAuthFailed as a write.
func (Credentials) ForceAuthFailed(scope owner.Scope, cid id.ID) db.Write[bool] {
	return func(tx db.Tx) (bool, error) { return ForceAuthFailed(tx, scope, cid) }
}

// Get is GetCredential as a read.
func (Credentials) Get(scope owner.Scope, cid id.ID) db.Read[cloud.Credential] {
	return func(q db.Query) (cloud.Credential, error) { return GetCredential(q, scope, cid) }
}

// CheckReconnect is CheckReconnect as a read.
func (Credentials) CheckReconnect(scope owner.Scope, cid id.ID, withPassword bool) db.Read[cloud.Credential] {
	return func(q db.Query) (cloud.Credential, error) { return CheckReconnect(q, scope, cid, withPassword) }
}

// ByIdentity is CredentialByIdentity as a read; nil when there is no row.
func (Credentials) ByIdentity(scope owner.Scope, provider, identityHash string) db.Read[*cloud.Credential] {
	return func(q db.Query) (*cloud.Credential, error) {
		c, found, err := CredentialByIdentity(q, scope, provider, identityHash)
		if err != nil || !found {
			return nil, err
		}
		return &c, nil
	}
}

// List is ListCredentials as a read.
func (Credentials) List(scope owner.Scope) db.Read[[]cloud.Credential] {
	return func(q db.Query) ([]cloud.Credential, error) { return ListCredentials(q, scope) }
}
