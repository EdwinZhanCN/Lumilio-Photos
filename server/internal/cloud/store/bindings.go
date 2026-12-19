package store

import (
	"fmt"

	"lumilio.dev/server/internal/cloud"
	"lumilio.dev/server/internal/kernel/db"
	"lumilio.dev/server/internal/kernel/id"
	"lumilio.dev/server/internal/kernel/owner"
)

// Bindings is the only writer of repository_cloud_bindings: the credentials
// bound to a Repository and the scope each imports. The table has no machine
// (DESIGN 5.4); the rows are changed by Bind, by the start of a run (its last
// run) and by the removal of a credential (disabled).
type Bindings struct{}

// bindingRow is a row of repository_cloud_bindings as every read of the table
// returns it (the generated row types of the four reads are this struct).
type bindingRow = bindingOfRow

func bindingFrom(r bindingRow) (cloud.Binding, error) {
	b := cloud.Binding{Provider: r.Provider}
	var err error
	if b.Repository, err = parseID(r.RepositoryID); err != nil {
		return cloud.Binding{}, err
	}
	if b.Credential, err = parseID(r.CredentialID); err != nil {
		return cloud.Binding{}, err
	}
	if b.LastRun, err = parseOptID(r.LastImportRunID); err != nil {
		return cloud.Binding{}, err
	}
	b.Owner, b.Enabled = owner.UserID(r.OwnerID), r.Enabled != 0
	b.RemoteScope = decodeMap(r.RemoteScope)
	b.CreatedAt, b.UpdatedAt = timeOf(r.CreatedAt), timeOf(r.UpdatedAt)
	return b, nil
}

// GetBinding reads the binding of a Repository and a credential, whatever its
// state; found is false when there is none. A binding whose owner the scope
// does not see is cloud.ErrAccessDenied.
func GetBinding(q db.Query, scope owner.Scope, repository, credential id.ID) (b cloud.Binding, found bool, err error) {
	r, err := bindingOf(q, bindingOfParams{RepositoryID: idParam(repository), CredentialID: idParam(credential)})
	if noRows(err) {
		return cloud.Binding{}, false, nil
	}
	if err != nil {
		return cloud.Binding{}, false, err
	}
	if b, err = bindingFrom(r); err != nil {
		return cloud.Binding{}, false, err
	}
	if err := seenBy(scope, b.Owner); err != nil {
		return cloud.Binding{}, false, err
	}
	return b, true, nil
}

// ListBindings lists the bindings of a Repository that the scope sees, newest
// first (the sources of GET /repositories/{id}/cloud).
func ListBindings(q db.Query, scope owner.Scope, repository id.ID) ([]cloud.Binding, error) {
	rows, err := bindingsOfRepository(q, bindingsOfRepositoryParams{RepositoryID: idParam(repository)})
	if err != nil {
		return nil, err
	}
	var out []cloud.Binding
	for _, r := range rows {
		b, err := bindingFrom(bindingRow(r))
		if err != nil {
			return nil, err
		}
		if scope.Sees(b.Owner) {
			out = append(out, b)
		}
	}
	return out, nil
}

// loadEnabledBinding reads the enabled binding an import start names: of the
// credential when given, else the newest enabled one of the Repository.
func loadEnabledBinding(q db.Query, repository, credential id.ID) (cloud.Binding, bool, error) {
	var (
		r   bindingRow
		err error
	)
	if credential.IsZero() {
		var n newestEnabledBindingRow
		n, err = newestEnabledBinding(q, newestEnabledBindingParams{RepositoryID: idParam(repository)})
		r = bindingRow(n)
	} else {
		var e enabledBindingRow
		e, err = enabledBinding(q, enabledBindingParams{RepositoryID: idParam(repository), CredentialID: idParam(credential)})
		r = bindingRow(e)
	}
	if noRows(err) {
		return cloud.Binding{}, false, nil
	}
	if err != nil {
		return cloud.Binding{}, false, err
	}
	b, err := bindingFrom(r)
	return b, err == nil, err
}

func setLastRun(tx db.Tx, repository, credential, run id.ID) error {
	runID := idParam(run)
	if err := setBindingLastRun(tx, setBindingLastRunParams{
		RepositoryID: idParam(repository), CredentialID: idParam(credential), LastImportRunID: &runID, UpdatedAt: db.TimeOf(tx.Now()),
	}); err != nil {
		return fmt.Errorf("set cloud binding last run: %w", err)
	}
	return nil
}

// BindRequest binds a credential to a Repository with the remote scope to
// import.
type BindRequest struct {
	Repository  id.ID
	Credential  id.ID
	RemoteScope map[string]string
}

// Bind binds a connected credential of the scope to a Repository: the binding
// is inserted or, if it exists, its owner and scope are replaced and it is
// enabled again, and the cursor of the source is deleted so that a newly
// selected scope cannot inherit a cursor from another album (event
// bind-reset, sync_service.go:488-516). It is refused while a run of the
// Repository is active (cloud.ErrImportRunning, questions.md E80) before
// anything is written. The binding's owner is the credential's.
func Bind(tx db.Tx, scope owner.Scope, r BindRequest) (cloud.Binding, error) {
	cred, err := authorized(tx, scope, r.Credential)
	if err != nil {
		return cloud.Binding{}, err
	}
	if cred.Status != cloud.CredConnected {
		return cloud.Binding{}, cloud.ErrNotConnected
	}
	if _, err := repositoryExists(tx, repositoryExistsParams{RepoID: idParam(r.Repository)}); err != nil {
		if noRows(err) {
			return cloud.Binding{}, cloud.ErrNotFound
		}
		return cloud.Binding{}, err
	}
	src := cloud.Source{Repository: r.Repository, Credential: r.Credential, Provider: cred.Provider}
	if err := ResetCursor(tx, src); err != nil {
		return cloud.Binding{}, err
	}
	enc, err := encodeMap(r.RemoteScope)
	if err != nil {
		return cloud.Binding{}, err
	}
	at := db.TimeOf(tx.Now())
	if err := upsertBinding(tx, upsertBindingParams{
		RepositoryID: idParam(r.Repository), CredentialID: idParam(r.Credential), Provider: cred.Provider,
		OwnerID: int64(cred.Owner), RemoteScope: enc, CreatedAt: at,
	}); err != nil {
		return cloud.Binding{}, fmt.Errorf("upsert cloud binding: %w", err)
	}
	b, _, err := GetBinding(tx, scope, r.Repository, r.Credential)
	return b, err
}

// Bind is Bind as a write.
func (Bindings) Bind(scope owner.Scope, r BindRequest) db.Write[cloud.Binding] {
	return func(tx db.Tx) (cloud.Binding, error) { return Bind(tx, scope, r) }
}

// Get is GetBinding as a read; nil when there is none.
func (Bindings) Get(scope owner.Scope, repository, credential id.ID) db.Read[*cloud.Binding] {
	return func(q db.Query) (*cloud.Binding, error) {
		b, found, err := GetBinding(q, scope, repository, credential)
		if err != nil || !found {
			return nil, err
		}
		return &b, nil
	}
}

// List is ListBindings as a read.
func (Bindings) List(scope owner.Scope, repository id.ID) db.Read[[]cloud.Binding] {
	return func(q db.Query) ([]cloud.Binding, error) { return ListBindings(q, scope, repository) }
}
