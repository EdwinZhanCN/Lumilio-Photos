package ops

import (
	"errors"

	"lumilio.dev/server/internal/catalog"
	"lumilio.dev/server/internal/kernel/db"
	"lumilio.dev/server/internal/kernel/id"
	"lumilio.dev/server/internal/kernel/owner"
	"lumilio.dev/server/internal/kernel/wait"
	"lumilio.dev/server/internal/people"
	"lumilio.dev/server/internal/people/compose"
	peoplestore "lumilio.dev/server/internal/people/store"
)

// Catalog is what the commands ask of the catalog: one method for each read
// and each write of people/store that a command makes. Its production form
// (NewCatalog) puts each on its lane and under its budget: a read on the
// generation's own reader (a Write route carries no request reader, DESIGN
// 9.3) under ReadSnapshot, a write on the foreground writer (DESIGN 6.1) under
// WriteForeground (DESIGN 6.5). A test gives the commands a catalog of its
// own, so a write can be made to fail; the transaction bodies are tested in
// people/store.
type Catalog interface {
	// The fence (DESIGN 6.6).
	SetFence(dl wait.Deadline, f people.Fence) error
	ClearFence(dl wait.Deadline, f people.Fence) error
	ClearAllFences(dl wait.Deadline) error

	// The rebuild's reads.
	Candidates(dl wait.Deadline, sc owner.Scope, f peoplestore.ScopeFilter) ([]peoplestore.Candidate, error)
	Assignments(dl wait.Deadline, sc owner.Scope, repo id.ID) ([]peoplestore.Assignment, error)
	Unclustered(dl wait.Deadline, sc owner.Scope, user owner.UserID, space string, f peoplestore.ScopeFilter) ([]people.FaceVector, error)
	HighWater(dl wait.Deadline, sc owner.Scope) (people.FaceID, error)
	Vectors(dl wait.Deadline, sc owner.Scope, f peoplestore.VectorFilter) ([]people.FaceVector, error)
	List(dl wait.Deadline, sc owner.Scope, q peoplestore.ListQuery) (peoplestore.Page, error)
	Get(dl wait.Deadline, sc owner.Scope, cluster people.ClusterID, repo id.ID) (people.Person, error)

	// The rebuild's writes. Publish is one face of recognizing and Finish
	// the last transaction of refreshing (people/compose, DESIGN 6.6).
	ResetAutomatic(dl wait.Deadline, sc owner.Scope, repo id.ID) error
	Publish(dl wait.Deadline, sc owner.Scope, user owner.UserID, space string, plan people.Plan, mode people.RecognitionMode) (compose.Published, error)
	Refresh(dl wait.Deadline, sc owner.Scope, clusters []people.ClusterID) error
	Finish(dl wait.Deadline, sc owner.Scope, f people.Fence, last []people.ClusterID) error
	SweepEmpty(dl wait.Deadline, sc owner.Scope, spareConfirmed bool) error

	// The corrections.
	Rename(dl wait.Deadline, sc owner.Scope, cluster people.ClusterID, name string) error
	SetHidden(dl wait.Deadline, sc owner.Scope, cluster people.ClusterID, hidden bool) error
	SetCover(dl wait.Deadline, sc owner.Scope, cluster people.ClusterID, face people.FaceID) error
	Merge(dl wait.Deadline, sc owner.Scope, target people.ClusterID, sources []people.ClusterID) error
	Move(dl wait.Deadline, sc owner.Scope, face people.FaceID, target people.ClusterID) error
	Remove(dl wait.Deadline, sc owner.Scope, cluster people.ClusterID, face people.FaceID) error
}

// NewCatalog is the Catalog over the generation's reader and foreground
// writer.
func NewCatalog(r *catalog.Reader, foreground *catalog.Writer) Catalog {
	return liveCatalog{r: r, fg: foreground}
}

var errNoCatalog = errors.New("people: the catalog is not wired")

var (
	clusters = peoplestore.Clusters{}
	members  = peoplestore.Members{}
	faces    = peoplestore.Faces{}
	fence    = peoplestore.RebuildFence{}
)

type liveCatalog struct {
	r  *catalog.Reader
	fg *catalog.Writer
}

// read runs one read of people/store on the reader under ReadSnapshot.
func read[T any](c liveCatalog, dl wait.Deadline, x db.Read[T]) (T, error) {
	if c.r == nil {
		var zero T
		return zero, errNoCatalog
	}
	return catalog.View(c.r, dl.Within(wait.ReadSnapshot), x)
}

// transact runs one write of people/store on the foreground writer under
// WriteForeground.
func transact[T any](c liveCatalog, dl wait.Deadline, x db.Write[T]) (T, error) {
	if c.fg == nil {
		var zero T
		return zero, errNoCatalog
	}
	return catalog.Transact(c.fg, dl.Within(wait.WriteForeground), x)
}

func exec[T any](c liveCatalog, dl wait.Deadline, x db.Write[T]) error {
	_, err := transact(c, dl, x)
	return err
}

func (c liveCatalog) SetFence(dl wait.Deadline, f people.Fence) error {
	return exec(c, dl, fence.Set(owner.System(), f))
}

func (c liveCatalog) ClearFence(dl wait.Deadline, f people.Fence) error {
	return exec(c, dl, fence.Clear(owner.System(), f))
}

func (c liveCatalog) ClearAllFences(dl wait.Deadline) error {
	return exec(c, dl, fence.ClearAll(owner.System()))
}

func (c liveCatalog) Candidates(dl wait.Deadline, sc owner.Scope, f peoplestore.ScopeFilter) ([]peoplestore.Candidate, error) {
	return read(c, dl, faces.Candidates(sc, f))
}

func (c liveCatalog) Assignments(dl wait.Deadline, sc owner.Scope, repo id.ID) ([]peoplestore.Assignment, error) {
	return read(c, dl, members.Assignments(sc, repo))
}

func (c liveCatalog) Unclustered(dl wait.Deadline, sc owner.Scope, user owner.UserID, space string, f peoplestore.ScopeFilter) ([]people.FaceVector, error) {
	return read(c, dl, faces.Unclustered(sc, user, space, f))
}

func (c liveCatalog) HighWater(dl wait.Deadline, sc owner.Scope) (people.FaceID, error) {
	return read(c, dl, faces.HighWater(sc))
}

func (c liveCatalog) Vectors(dl wait.Deadline, sc owner.Scope, f peoplestore.VectorFilter) ([]people.FaceVector, error) {
	return read(c, dl, faces.Vectors(sc, f))
}

func (c liveCatalog) List(dl wait.Deadline, sc owner.Scope, q peoplestore.ListQuery) (peoplestore.Page, error) {
	return read(c, dl, clusters.List(sc, q))
}

func (c liveCatalog) Get(dl wait.Deadline, sc owner.Scope, cluster people.ClusterID, repo id.ID) (people.Person, error) {
	return read(c, dl, clusters.Get(sc, cluster, repo))
}

func (c liveCatalog) ResetAutomatic(dl wait.Deadline, sc owner.Scope, repo id.ID) error {
	return exec(c, dl, members.ResetAutomatic(sc, repo))
}

func (c liveCatalog) Publish(dl wait.Deadline, sc owner.Scope, user owner.UserID, space string, plan people.Plan, mode people.RecognitionMode) (compose.Published, error) {
	return transact(c, dl, compose.Publish(sc, user, space, plan, mode))
}

func (c liveCatalog) Refresh(dl wait.Deadline, sc owner.Scope, ids []people.ClusterID) error {
	return exec(c, dl, clusters.Refresh(sc, ids))
}

func (c liveCatalog) Finish(dl wait.Deadline, sc owner.Scope, f people.Fence, last []people.ClusterID) error {
	return exec(c, dl, compose.Finish(sc, f, last))
}

func (c liveCatalog) SweepEmpty(dl wait.Deadline, sc owner.Scope, spareConfirmed bool) error {
	return exec(c, dl, clusters.SweepEmpty(sc, spareConfirmed))
}

func (c liveCatalog) Rename(dl wait.Deadline, sc owner.Scope, cluster people.ClusterID, name string) error {
	return exec(c, dl, clusters.Rename(sc, cluster, name))
}

func (c liveCatalog) SetHidden(dl wait.Deadline, sc owner.Scope, cluster people.ClusterID, hidden bool) error {
	return exec(c, dl, clusters.SetHidden(sc, cluster, hidden))
}

func (c liveCatalog) SetCover(dl wait.Deadline, sc owner.Scope, cluster people.ClusterID, face people.FaceID) error {
	return exec(c, dl, clusters.SetCover(sc, cluster, face))
}

func (c liveCatalog) Merge(dl wait.Deadline, sc owner.Scope, target people.ClusterID, sources []people.ClusterID) error {
	return exec(c, dl, clusters.Merge(sc, target, sources))
}

func (c liveCatalog) Move(dl wait.Deadline, sc owner.Scope, face people.FaceID, target people.ClusterID) error {
	return exec(c, dl, members.Move(sc, face, target))
}

func (c liveCatalog) Remove(dl wait.Deadline, sc owner.Scope, cluster people.ClusterID, face people.FaceID) error {
	return exec(c, dl, members.Remove(sc, cluster, face))
}
