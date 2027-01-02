package ops

import (
	"errors"
	"fmt"
	"strconv"
	"time"

	"lumilio.dev/server/internal/catalog"
	"lumilio.dev/server/internal/duplicate"
	"lumilio.dev/server/internal/duplicate/store"
	"lumilio.dev/server/internal/kernel/cell"
	"lumilio.dev/server/internal/kernel/clock"
	"lumilio.dev/server/internal/kernel/id"
	"lumilio.dev/server/internal/kernel/owner"
	"lumilio.dev/server/internal/kernel/wait"
)

// ErrNoTrash is a merge asked while no Delete of the trash is registered:
// pending x merge's refusal duplicate.ErrNoTrash (legacy: service.go:869-871).
var ErrNoTrash = duplicate.ErrNoTrash

// TrashRequest is the Delete a merge asks of the trash, or the Restore its undo
// does: the Assets to move, all or nothing, and who asked.
type TrashRequest struct {
	Scope  owner.Scope
	Assets []id.ID
	// RequestID is the Idempotency-Key of the merge, "" for none: a retried
	// merge is one trash request. An undo has none.
	RequestID string
	// Actor is the audit name ("web:user:1"; "web:user" for none) and User the
	// signed-in user, 0 for none.
	Actor string
	User  owner.UserID
}

// Trash is the trash as a merge and its undo use it (trash-svc, DESIGN 6.8).
// Both refuse the whole request, with a *trash.Rejection, when anything blocks a
// move, and return nil when every file was moved and the catalog says so.
type Trash interface {
	// Delete moves the files of the Assets into the trash.
	Delete(dl wait.Deadline, req TrashRequest) error
	// Restore moves them back and makes the Assets active again.
	Restore(dl wait.Deadline, req TrashRequest) error
}

// Catalog is what the commands ask of the catalog: one method for each read and
// each write of duplicate/store that a request makes. Its production form
// (NewCatalog) puts each on its lane and under its budget; a test gives the
// operations a fake, so what is tested is the operations' own decisions and the
// transaction bodies are tested in duplicate/store.
type Catalog interface {
	// Candidates reads the photos of a Repository with their hashes (reader).
	Candidates(r *catalog.Reader, dl wait.Deadline, sc owner.Scope, repository id.ID) (store.Scan, error)
	// Replace swaps the pending groups of a Repository (foreground writer).
	Replace(dl wait.Deadline, sc owner.Scope, repository id.ID, drafts []duplicate.Draft) error
	// MergeFacts reads what a merge decides on before the Delete (reader).
	MergeFacts(r *catalog.Reader, dl wait.Deadline, sc owner.Scope, req duplicate.MergeRequest) (duplicate.MergeFacts, error)
	// Merge is the catalog write of a merge, which decides again (foreground
	// writer).
	Merge(dl wait.Deadline, sc owner.Scope, plan duplicate.MergePlan) (store.Merged, error)
	// Dismiss resolves a group as dismissed (foreground writer).
	Dismiss(dl wait.Deadline, sc owner.Scope, gid id.ID) error
	// UndoFacts reads what an undo decides on before the Restore (reader).
	UndoFacts(r *catalog.Reader, dl wait.Deadline, sc owner.Scope, gid id.ID) (duplicate.UndoFacts, error)
	// Undo is the catalog write of an undo, which decides again (foreground
	// writer).
	Undo(dl wait.Deadline, sc owner.Scope, gid id.ID) error
}

// NewCatalog is the Catalog over the generation's catalog: reads on the reader,
// a request's write on the foreground writer (DESIGN 6.1).
func NewCatalog(foreground *catalog.Writer) Catalog { return liveCatalog{fg: foreground} }

type liveCatalog struct{ fg *catalog.Writer }

func (liveCatalog) Candidates(r *catalog.Reader, dl wait.Deadline, sc owner.Scope, repository id.ID) (store.Scan, error) {
	if r == nil {
		return store.Scan{}, errNoReader
	}
	return catalog.View(r, dl.Within(wait.ReadSnapshot), groups.Candidates(sc, repository))
}

func (c liveCatalog) Replace(dl wait.Deadline, sc owner.Scope, repository id.ID, drafts []duplicate.Draft) error {
	_, err := catalog.Transact(c.fg, dl.Within(wait.WriteForeground), groups.Replace(sc, repository, drafts))
	return err
}

func (liveCatalog) MergeFacts(r *catalog.Reader, dl wait.Deadline, sc owner.Scope, req duplicate.MergeRequest) (duplicate.MergeFacts, error) {
	if r == nil {
		return duplicate.MergeFacts{}, errNoReader
	}
	return catalog.View(r, dl.Within(wait.ReadSnapshot), groups.MergeFacts(sc, req))
}

func (c liveCatalog) Merge(dl wait.Deadline, sc owner.Scope, plan duplicate.MergePlan) (store.Merged, error) {
	return catalog.Transact(c.fg, dl.Within(wait.WriteForeground), groups.Merge(sc, plan))
}

func (c liveCatalog) Dismiss(dl wait.Deadline, sc owner.Scope, gid id.ID) error {
	_, err := catalog.Transact(c.fg, dl.Within(wait.WriteForeground), groups.Dismiss(sc, gid))
	return err
}

func (liveCatalog) UndoFacts(r *catalog.Reader, dl wait.Deadline, sc owner.Scope, gid id.ID) (duplicate.UndoFacts, error) {
	if r == nil {
		return duplicate.UndoFacts{}, errNoReader
	}
	return catalog.View(r, dl.Within(wait.ReadSnapshot), groups.UndoFacts(sc, gid))
}

func (c liveCatalog) Undo(dl wait.Deadline, sc owner.Scope, gid id.ID) error {
	_, err := catalog.Transact(c.fg, dl.Within(wait.WriteForeground), groups.Undo(sc, gid))
	return err
}

// Config is what New needs.
type Config struct {
	Catalog Catalog
	// Reader is the generation's own reader, used by the commands' reads: a
	// Write route carries no request reader (DESIGN 9.3).
	Reader *catalog.Reader
	// Clock stamps a detection's answer.
	Clock clock.Clock
}

// ErrTrash is a registration of the trash that is refused: nil, or a
// second one (amendment 473).
var ErrTrash = errors.New("duplicate: the trash registration is refused")

// Service is the unit's commands. Its Trash is registered after construction
// (RegisterTrash): the trash is built after this unit, and trash-svc's
// wire_trash.go hands it over, once (amendment 473).
type Service struct {
	cfg        Config
	registered *cell.Cell[Trash]
}

// New returns the service, with no trash yet.
func New(cfg Config) *Service { return &Service{cfg: cfg, registered: cell.New[Trash](nil)} }

// RegisterTrash registers the trash that merges and undos use. Its one
// caller outside tests is trash-svc's wire_trash.go, once, before the
// generation serves (amendment 473). nil and a second registration are refused
// with ErrTrash, and the first registration is kept; there is no other way to
// bind or replace it.
func (s *Service) RegisterTrash(d Trash) error {
	if d == nil {
		return fmt.Errorf("%w: nil", ErrTrash)
	}
	return cell.Do(s.registered, func(v *Trash) error {
		if *v != nil {
			return fmt.Errorf("%w: already registered", ErrTrash)
		}
		*v = d
		return nil
	})
}

func (s *Service) trash() Trash {
	return cell.Do(s.registered, func(v *Trash) Trash { return *v })
}

// Detect answers POST /api/v1/duplicates/detect: the photos of the Repository
// are grouped (pure) and the pending groups of the Repository are replaced by
// the result in one transaction (legacy: DetectForRepository). sc is the
// administrator's scope; a Repository that does not exist has no photos and
// answers zero groups.
func (s *Service) Detect(dl wait.Deadline, sc owner.Scope, repository id.ID) (Detection, error) {
	scan, err := s.cfg.Catalog.Candidates(s.cfg.Reader, dl, sc, repository)
	if err != nil {
		return Detection{}, err
	}
	drafts := duplicate.Detect(scan.Candidates, scan.StackOf)
	if err := s.cfg.Catalog.Replace(dl, sc, repository, drafts); err != nil {
		return Detection{}, err
	}
	return Detection{Result: duplicate.Count(drafts), GeneratedAt: s.cfg.Clock.Now()}, nil
}

// Detection is the answer of a detection run: what it found and when it ended.
type Detection struct {
	duplicate.Result
	GeneratedAt time.Time
}

// MergeIn is a merge a caller asks for.
type MergeIn struct {
	Request duplicate.MergeRequest
	// RequestID is the Idempotency-Key, "" for none.
	RequestID string
	// User is the signed-in user, 0 for none.
	User owner.UserID
}

// Merge answers POST /api/v1/duplicates/groups/{id}/merge, in the steps of
// INV-36 and the order of the old MergeGroup (amendment 524): a request
// without a group or a keeper is refused before the read; the first read's
// facts and whether a Delete is registered are decided (every refusal is its
// cell's and moves nothing); the duplicates are Deleted (the trash refuses the
// whole set when anything blocks a move, and then the group stays pending and
// nothing is merged: pending x merge's Delete refusal); then the metadata is
// merged and the group marked in one transaction that decides again (E89). A
// failure of that last stage leaves the group pending with the duplicates
// already trashed (questions E90).
func (s *Service) Merge(dl wait.Deadline, sc owner.Scope, in MergeIn) (store.Merged, error) {
	if err := duplicate.CheckRequest(in.Request); err != nil {
		return store.Merged{}, err
	}
	facts, err := s.cfg.Catalog.MergeFacts(s.cfg.Reader, dl, sc, in.Request)
	if err != nil {
		return store.Merged{}, err
	}
	del := s.trash()
	facts.Trash = del != nil
	plan, err := duplicate.DecideMerge(facts, in.Request)
	if err != nil {
		return store.Merged{}, err
	}
	if err := duplicate.RefuseDelete(del.Delete(dl, TrashRequest{
		Scope: sc, Assets: plan.Duplicates, RequestID: in.RequestID, Actor: actorOf(in.User), User: in.User,
	})); err != nil {
		return store.Merged{}, err
	}
	return s.cfg.Catalog.Merge(dl, sc, plan)
}

// actorOf names who moves the duplicates into the trash: the signed-in user
// (legacy: trashRequest).
func actorOf(user owner.UserID) string {
	if user <= 0 {
		return "web:user"
	}
	return "web:user:" + strconv.FormatInt(int64(user), 10)
}

// Dismiss answers POST /api/v1/duplicates/groups/{id}/dismiss.
func (s *Service) Dismiss(dl wait.Deadline, sc owner.Scope, gid id.ID) error {
	return s.cfg.Catalog.Dismiss(dl, sc, gid)
}

// Undo answers POST /api/v1/duplicates/groups/{id}/undo: the members in the
// trash are restored, then the keeper loses what the merge gave it and the group
// is pending again, in one transaction that decides again. A refusal of the
// Restore changes nothing. A failure of the transaction leaves the group merged
// with its members restored, and the undo can be asked again.
func (s *Service) Undo(dl wait.Deadline, sc owner.Scope, gid id.ID, user owner.UserID) error {
	facts, err := s.cfg.Catalog.UndoFacts(s.cfg.Reader, dl, sc, gid)
	if err != nil {
		return err
	}
	trash := s.trash()
	facts.Trash = trash != nil
	restore, err := duplicate.DecideUndo(facts)
	if err != nil {
		return err
	}
	if len(restore) > 0 {
		if err := duplicate.RefuseRestore(trash.Restore(dl, TrashRequest{Scope: sc, Assets: restore, Actor: actorOf(user), User: user})); err != nil {
			return err
		}
	}
	return s.cfg.Catalog.Undo(dl, sc, gid)
}
