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

// DeleteRequest is the Delete a merge asks of the trash: the Assets to move to
// their Repositories' trash, all or nothing, and who asked.
type DeleteRequest struct {
	Scope  owner.Scope
	Assets []id.ID
	// RequestID is the Idempotency-Key of the merge, "" for none: a retried
	// merge is one trash request.
	RequestID string
	// Actor is the audit name ("web:user:1"; "web:user" for none) and User the
	// signed-in user, 0 for none.
	Actor string
	User  owner.UserID
}

// Deleter is Delete of the trash (trash-svc, DESIGN 6.8): it refuses the whole
// request, with a *trash.Rejection, when anything blocks a move, and returns nil
// when every file is in the trash and the catalog says so.
type Deleter interface {
	Delete(dl wait.Deadline, req DeleteRequest) error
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

// Config is what New needs.
type Config struct {
	Catalog Catalog
	// Reader is the generation's own reader, used by the commands' reads: a
	// Write route carries no request reader (DESIGN 9.3).
	Reader *catalog.Reader
	// Clock stamps a detection's answer.
	Clock clock.Clock
}

// ErrDeleter is a registration of the trash's Delete that is refused: nil, or a
// second one (amendment 473).
var ErrDeleter = errors.New("duplicate: the trash registration is refused")

// Service is the unit's commands. Its Deleter is registered after construction
// (RegisterDeleter): the trash is built after this unit, and trash-svc's
// wire_trash.go hands its Delete over, once (amendment 473).
type Service struct {
	cfg     Config
	deleter *cell.Cell[Deleter]
}

// New returns the service, with no Delete of the trash yet.
func New(cfg Config) *Service { return &Service{cfg: cfg, deleter: cell.New[Deleter](nil)} }

// RegisterDeleter registers the Delete of the trash that merges use. Its one
// caller outside tests is trash-svc's wire_trash.go, once, before the
// generation serves (amendment 473). nil and a second registration are refused
// with ErrDeleter, and the first registration is kept; there is no other way to
// bind or replace it.
func (s *Service) RegisterDeleter(d Deleter) error {
	if d == nil {
		return fmt.Errorf("%w: nil", ErrDeleter)
	}
	return cell.Do(s.deleter, func(v *Deleter) error {
		if *v != nil {
			return fmt.Errorf("%w: already registered", ErrDeleter)
		}
		*v = d
		return nil
	})
}

func (s *Service) trash() Deleter {
	return cell.Do(s.deleter, func(v *Deleter) Deleter { return *v })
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
	if err := duplicate.RefuseDelete(del.Delete(dl, DeleteRequest{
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
