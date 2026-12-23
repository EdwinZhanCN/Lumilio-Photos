package ops

import (
	"encoding/json"

	authcompose "lumilio.dev/server/internal/auth/compose"
	"lumilio.dev/server/internal/catalog"
	"lumilio.dev/server/internal/kernel/id"
	"lumilio.dev/server/internal/kernel/owner"
	"lumilio.dev/server/internal/kernel/wait"
	"lumilio.dev/server/internal/setup"
	setupstore "lumilio.dev/server/internal/setup/store"
	"lumilio.dev/server/internal/storage"
	storageops "lumilio.dev/server/internal/storage/ops"
	"lumilio.dev/server/internal/storage/store"
)

// Catalog is what the operations ask of the catalog: one method for each read
// and each write a command or a read makes. Its production form (NewCatalog)
// puts each read on a snapshot of the reader and each write on its lane under
// its budget; a test gives the operations a Catalog of its own, so what is
// tested is the operations' decisions and the transaction bodies are tested in
// setup/store and storage/store. A read takes the request's reader, or the
// generation's own when it is nil.
type Catalog interface {
	Phase(r *catalog.Reader, dl wait.Deadline) (setup.Phase, error)
	Admit(r *catalog.Reader, dl wait.Deadline) error
	RegistrationOpen(r *catalog.Reader, dl wait.Deadline) (bool, error)
	RuntimeFacts(r *catalog.Reader, dl wait.Deadline) (storage.RuntimeFacts, error)
	Repository(r *catalog.Reader, dl wait.Deadline, rid id.ID) (store.Found, error)
	RepositoryByPath(r *catalog.Reader, dl wait.Deadline, path string) (store.Found, error)
	PrimaryRepository(r *catalog.Reader, dl wait.Deadline) (store.Found, error)
	DefaultLocation(r *catalog.Reader, dl wait.Deadline) (store.LocationFound, error)
	HostOwner(r *catalog.Reader, dl wait.Deadline) (owner.UserID, error)
	OperationByID(r *catalog.Reader, dl wait.Deadline, opID string) (store.OperationFound, error)
	IncompleteOperations(r *catalog.Reader, dl wait.Deadline) ([]storage.OperationRow, error)

	Reconcile(l storageops.Lane, dl wait.Deadline) (setup.Phase, error)
	CreatePrimary(l storageops.Lane, dl wait.Deadline, p store.NewRepository) (store.Repo, error)
	AdoptPrimary(l storageops.Lane, dl wait.Deadline, p store.NewRepository) (store.Repo, error)

	BeginOperation(l storageops.Lane, dl wait.Deadline, req store.BeginRequest) (store.Began, error)
	SaveOperation(l storageops.Lane, dl wait.Deadline, opID string, state json.RawMessage) error
	AdvanceOperation(l storageops.Lane, dl wait.Deadline, opID, phase string, state json.RawMessage) error
	CompleteOperation(l storageops.Lane, dl wait.Deadline, opID string, result json.RawMessage, recovered bool) error
	FailOperation(l storageops.Lane, dl wait.Deadline, opID string, state json.RawMessage, cause error, recovered bool) error
	UndoFailedOperation(l storageops.Lane, dl wait.Deadline, opID, step string, state json.RawMessage, cause error, recovered bool) error
}

// NewCatalog is the Catalog over the generation's catalog.
func NewCatalog(reader *catalog.Reader, foreground, background *catalog.Writer) Catalog {
	return liveCatalog{reader: reader, fg: foreground, bg: background}
}

type liveCatalog struct {
	reader *catalog.Reader
	fg, bg *catalog.Writer
}

func (c liveCatalog) rd(r *catalog.Reader) *catalog.Reader {
	if r == nil {
		return c.reader
	}
	return r
}

func (c liveCatalog) tx(l storageops.Lane, dl wait.Deadline) (*catalog.Writer, wait.Deadline) {
	if l == storageops.Background {
		return c.bg, dl.Within(wait.WriteBackground)
	}
	return c.fg, dl.Within(wait.WriteForeground)
}

var (
	state        = setupstore.SystemState{}
	repositories = store.Repositories{}
	locations    = store.Locations{}
	operations   = store.Operations{}
)

func (c liveCatalog) RegistrationOpen(r *catalog.Reader, dl wait.Deadline) (bool, error) {
	return catalog.View(c.rd(r), dl.Within(wait.ReadSnapshot), authcompose.Registrations{}.Open())
}
func (c liveCatalog) Phase(r *catalog.Reader, dl wait.Deadline) (setup.Phase, error) {
	return catalog.View(c.rd(r), dl.Within(wait.ReadSnapshot), state.Phase())
}
func (c liveCatalog) Admit(r *catalog.Reader, dl wait.Deadline) error {
	_, err := catalog.View(c.rd(r), dl.Within(wait.ReadSnapshot), state.Admit())
	return err
}
func (c liveCatalog) RuntimeFacts(r *catalog.Reader, dl wait.Deadline) (storage.RuntimeFacts, error) {
	return catalog.View(c.rd(r), dl.Within(wait.ReadSnapshot), repositories.RuntimeFacts())
}
func (c liveCatalog) Repository(r *catalog.Reader, dl wait.Deadline, rid id.ID) (store.Found, error) {
	return catalog.View(c.rd(r), dl.Within(wait.ReadSnapshot), repositories.ByID(rid))
}
func (c liveCatalog) RepositoryByPath(r *catalog.Reader, dl wait.Deadline, path string) (store.Found, error) {
	return catalog.View(c.rd(r), dl.Within(wait.ReadSnapshot), repositories.ByPath(path))
}
func (c liveCatalog) PrimaryRepository(r *catalog.Reader, dl wait.Deadline) (store.Found, error) {
	return catalog.View(c.rd(r), dl.Within(wait.ReadSnapshot), repositories.Primary())
}
func (c liveCatalog) DefaultLocation(r *catalog.Reader, dl wait.Deadline) (store.LocationFound, error) {
	return catalog.View(c.rd(r), dl.Within(wait.ReadSnapshot), locations.Default())
}
func (c liveCatalog) HostOwner(r *catalog.Reader, dl wait.Deadline) (owner.UserID, error) {
	return catalog.View(c.rd(r), dl.Within(wait.ReadSnapshot), repositories.HostOwner())
}
func (c liveCatalog) OperationByID(r *catalog.Reader, dl wait.Deadline, opID string) (store.OperationFound, error) {
	return catalog.View(c.rd(r), dl.Within(wait.ReadSnapshot), operations.ByID(opID))
}

func (c liveCatalog) IncompleteOperations(r *catalog.Reader, dl wait.Deadline) ([]storage.OperationRow, error) {
	return catalog.View(c.rd(r), dl.Within(wait.ReadSnapshot), operations.Incomplete())
}

func (c liveCatalog) Reconcile(l storageops.Lane, dl wait.Deadline) (setup.Phase, error) {
	w, d := c.tx(l, dl)
	return catalog.Transact(w, d, state.Reconcile())
}
func (c liveCatalog) CreatePrimary(l storageops.Lane, dl wait.Deadline, p store.NewRepository) (store.Repo, error) {
	w, d := c.tx(l, dl)
	return catalog.Transact(w, d, state.CreatePrimary(p))
}
func (c liveCatalog) AdoptPrimary(l storageops.Lane, dl wait.Deadline, p store.NewRepository) (store.Repo, error) {
	w, d := c.tx(l, dl)
	return catalog.Transact(w, d, state.AdoptPrimary(p))
}

func (c liveCatalog) BeginOperation(l storageops.Lane, dl wait.Deadline, req store.BeginRequest) (store.Began, error) {
	w, d := c.tx(l, dl)
	return catalog.Transact(w, d, operations.Begin(req))
}
func (c liveCatalog) SaveOperation(l storageops.Lane, dl wait.Deadline, opID string, st json.RawMessage) error {
	w, d := c.tx(l, dl)
	_, err := catalog.Transact(w, d, operations.Save(opID, st))
	return err
}
func (c liveCatalog) AdvanceOperation(l storageops.Lane, dl wait.Deadline, opID, phase string, st json.RawMessage) error {
	w, d := c.tx(l, dl)
	_, err := catalog.Transact(w, d, operations.Advance(opID, phase, st))
	return err
}
func (c liveCatalog) CompleteOperation(l storageops.Lane, dl wait.Deadline, opID string, result json.RawMessage, recovered bool) error {
	w, d := c.tx(l, dl)
	_, err := catalog.Transact(w, d, operations.Complete(opID, result, recovered))
	return err
}
func (c liveCatalog) FailOperation(l storageops.Lane, dl wait.Deadline, opID string, st json.RawMessage, cause error, recovered bool) error {
	w, d := c.tx(l, dl)
	_, err := catalog.Transact(w, d, operations.Fail(opID, st, cause, recovered))
	return err
}
func (c liveCatalog) UndoFailedOperation(l storageops.Lane, dl wait.Deadline, opID, step string, st json.RawMessage, cause error, recovered bool) error {
	w, d := c.tx(l, dl)
	_, err := catalog.Transact(w, d, operations.UndoFailed(opID, step, st, cause, recovered))
	return err
}
