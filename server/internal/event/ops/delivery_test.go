package ops_test

import (
	"testing"

	assetstore "lumilio.dev/server/internal/asset/store"
	authstore "lumilio.dev/server/internal/auth/store"
	"lumilio.dev/server/internal/catalog/catalogtest"
	"lumilio.dev/server/internal/event"
	"lumilio.dev/server/internal/event/compose"
	"lumilio.dev/server/internal/event/ops"
	"lumilio.dev/server/internal/event/projection"
	"lumilio.dev/server/internal/event/store"
	"lumilio.dev/server/internal/kernel/clock"
	"lumilio.dev/server/internal/kernel/id"
	"lumilio.dev/server/internal/kernel/owner"
	"lumilio.dev/server/internal/kernel/wait"
	stackstore "lumilio.dev/server/internal/stack/store"
	storagestore "lumilio.dev/server/internal/storage/store"
	"lumilio.dev/server/internal/work"
)

// The delivery over a real catalog: the shipped handler, ops.Projection, runs
// with a Catalog whose two transactions are those of ops.OnCatalog (compose.Facts
// in one snapshot, Pipeline.CommitPublication in one write) on the test kit's
// catalog. The admission, the plan and the commit are the handler's own; this
// file reimplements none of them. The owner has no media (ops names no
// transaction, so it cannot seed Assets): what is checked is the handler's
// decisions against the real rows of the pipeline, the pause and the owner's
// revision. The plans of real media are the storage tests of compose.

// realCatalog is ops.Catalog on the test kit. beforeCommit runs between the
// facts read and the commit: a fact moving while the projection is computed.
type realCatalog struct {
	t            *testing.T
	d            *catalogtest.DB
	beforeCommit func()
	commits      int
}

func (c *realCatalog) Facts(_ wait.Deadline, scope owner.Scope, user owner.UserID) (projection.Input, error) {
	return catalogtest.Read(c.t, c.d, compose.Facts(scope, user))
}

func (c *realCatalog) Commit(_ wait.Deadline, scope owner.Scope, user owner.UserID, source, version uint64, pub store.Publication) (event.CommitOutcome, error) {
	c.commits++
	if f := c.beforeCommit; f != nil {
		c.beforeCommit = nil
		f()
	}
	return catalogtest.Write(c.t, c.d, store.Pipeline{}.CommitPublication(scope, user, source, version, pub))
}

var _ ops.Catalog = (*realCatalog)(nil)

type realOwner struct {
	t    *testing.T
	d    *catalogtest.DB
	user owner.UserID
	cat  *realCatalog
	h    work.Handler
}

func newRealOwner(t *testing.T) *realOwner {
	t.Helper()
	d := catalogtest.Open(t, authstore.Schema, storagestore.Schema, assetstore.Schema, store.Schema, stackstore.Schema)
	r, err := catalogtest.Write(t, d, authstore.Users{}.Register(authstore.Registration{Username: "alice", PasswordHash: "h", UserHandle: []byte("handle-alice")}))
	if err != nil {
		t.Fatalf("register: %v", err)
	}
	cat := &realCatalog{t: t, d: d}
	o := &realOwner{t: t, d: d, user: r.User.ID, cat: cat, h: ops.Projection(ops.Deps{Catalog: cat, IDs: &id.Sequence{}})}
	o.changed()
	return o
}

func (o *realOwner) changed() {
	o.t.Helper()
	if _, err := catalogtest.Write(o.t, o.d, store.MarkFactsChanged(owner.Of(o.user), o.user, "test")); err != nil {
		o.t.Fatal(err)
	}
}

func (o *realOwner) row() event.Pipeline {
	o.t.Helper()
	row, err := catalogtest.Read(o.t, o.d, store.Pipeline{}.Get(owner.Of(o.user), o.user))
	if err != nil || row == nil {
		o.t.Fatalf("pipeline row: %v, %v", row, err)
	}
	return *row
}

// deliver runs the handler on the delivery the deriver would have made for the row.
func (o *realOwner) deliver(row event.Pipeline) work.Outcome {
	key := projection.ProjectionKey{Owner: o.user, Source: row.Source, Version: row.Version}.Encode()
	return o.h(wait.DeliveryProjection.Start(clock.NewFake(day)), work.Delivery{Kind: projection.DeliveryKind, Key: key, Group: projection.DeliveryGroup, Attempt: 1})
}

func TestProjectionOverARealCatalog(t *testing.T) {
	t.Run("a pending row is published and applied, and the same delivery again is a duplicate", func(t *testing.T) {
		o := newRealOwner(t)
		row := o.row()
		if event.PipelineOf(&row) != event.PipePending {
			t.Fatalf("before: %v", event.PipelineOf(&row))
		}
		if out := o.deliver(row); out != work.Done() || o.cat.commits != 1 {
			t.Fatalf("delivery = %v, commits %d", kind(out), o.cat.commits)
		}
		applied := o.row()
		st, err := catalogtest.Read(t, o.d, store.OwnerState{}.Get(owner.Of(o.user), o.user))
		if err != nil || st == nil {
			t.Fatalf("owner state: %v, %v", st, err)
		}
		if event.PipelineOf(&applied) != event.PipeApplied || st.PublishedRevision != st.SourceRevision {
			t.Fatalf("pipeline %v, owner state %+v", event.PipelineOf(&applied), st)
		}
		if out := o.deliver(row); out != work.Done() || o.cat.commits != 1 {
			t.Fatalf("duplicate = %v, commits %d", kind(out), o.cat.commits)
		}
	})
	t.Run("a delivery derived before the facts moved on is stale and commits nothing", func(t *testing.T) {
		o := newRealOwner(t)
		old := o.row()
		o.changed()
		if out := o.deliver(old); out != work.Stale() || o.cat.commits != 0 {
			t.Fatalf("outcome = %v, commits %d", kind(out), o.cat.commits)
		}
		if row := o.row(); event.PipelineOf(&row) != event.PipePending {
			t.Fatal("a stale delivery moved the row")
		}
	})
	t.Run("a fact that moves between the read and the commit is stale (INV-22)", func(t *testing.T) {
		o := newRealOwner(t)
		o.cat.beforeCommit = o.changed
		if out := o.deliver(o.row()); out != work.Stale() || o.cat.commits != 1 {
			t.Fatalf("outcome = %v, commits %d", kind(out), o.cat.commits)
		}
		if row := o.row(); event.PipelineOf(&row) != event.PipePending {
			t.Fatal("the row moved")
		}
		if out := o.deliver(o.row()); out != work.Done() {
			t.Fatalf("the next delivery = %v", kind(out))
		}
	})
	t.Run("a paused owner is refused at the admission and nothing is committed", func(t *testing.T) {
		o := newRealOwner(t)
		if _, err := catalogtest.Write(t, o.d, store.OwnerState{}.SetPaused(owner.Of(o.user), o.user, true)); err != nil {
			t.Fatal(err)
		}
		if out := o.deliver(o.row()); out != work.Stale() || o.cat.commits != 0 {
			t.Fatalf("outcome = %v, commits %d", kind(out), o.cat.commits)
		}
		if row := o.row(); event.PipelineOf(&row) != event.PipePending {
			t.Fatal("the pause moved the row")
		}
	})
}
