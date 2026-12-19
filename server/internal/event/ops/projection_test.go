package ops_test

import (
	"errors"
	"fmt"
	"reflect"
	"testing"
	"time"

	"lumilio.dev/server/internal/asset"
	"lumilio.dev/server/internal/event"
	"lumilio.dev/server/internal/event/ops"
	"lumilio.dev/server/internal/event/projection"
	"lumilio.dev/server/internal/event/store"
	"lumilio.dev/server/internal/kernel/clock"
	"lumilio.dev/server/internal/kernel/id"
	"lumilio.dev/server/internal/kernel/owner"
	"lumilio.dev/server/internal/kernel/wait"
	"lumilio.dev/server/internal/work"
)

var day = time.Date(2026, 1, 1, 10, 0, 0, 0, time.UTC)

// fake is a Catalog that answers what it is told and records what it is asked.
type fake struct {
	in        projection.Input
	factsErr  error
	commit    event.CommitOutcome
	commitErr error

	reads   int
	commits []commitCall
}

type commitCall struct {
	scope           owner.Scope
	user            owner.UserID
	source, version uint64
	pub             store.Publication
}

func (f *fake) Facts(_ wait.Deadline, scope owner.Scope, user owner.UserID) (projection.Input, error) {
	f.reads++
	if !scope.Sees(user) {
		return projection.Input{}, store.ErrAccessDenied
	}
	return f.in, f.factsErr
}

func (f *fake) Commit(_ wait.Deadline, scope owner.Scope, user owner.UserID, source, version uint64, pub store.Publication) (event.CommitOutcome, error) {
	f.commits = append(f.commits, commitCall{scope, user, source, version, pub})
	return f.commit, f.commitErr
}

// at is the facts of an owner whose pipeline row is pending at (source,
// version) and whose revision row is at source.
func at(source, version uint64, cands ...projection.Candidate) projection.Input {
	return projection.Input{
		Source: source, Candidates: cands,
		Owner:    &event.OwnerState{SourceRevision: source},
		Pipeline: &event.Pipeline{Source: source, Version: version, Priority: event.PriorityBackground},
	}
}

func cand(n uint64, at time.Duration) projection.Candidate {
	return projection.Candidate{Media: id.Nth(n), CapturedAt: day.Add(at), Kind: asset.KindPhoto}
}

func handler(f *fake) work.Handler {
	ids := &id.Sequence{}
	return ops.Projection(ops.Deps{Catalog: f, IDs: ids})
}

func deliver(h work.Handler, key string) work.Outcome {
	return h(wait.DeliveryProjection.Start(clock.NewFake(day)), work.Delivery{Kind: projection.DeliveryKind, Key: key, Group: projection.DeliveryGroup, Attempt: 1})
}

// kind is the result an outcome carries (work does not export it).
func kind(o work.Outcome) string { return fmt.Sprint(reflect.ValueOf(o).FieldByName("result")) }

var (
	kindDone   = kind(work.Done())
	kindStale  = kind(work.Stale())
	kindRetry  = kind(work.Retry(errors.New("x")))
	kindCancel = kind(work.Cancel(errors.New("x")))
)

func key(u owner.UserID, source, version uint64) string {
	return projection.ProjectionKey{Owner: u, Source: source, Version: version}.Encode()
}

func TestOutcomeKindsAreDistinct(t *testing.T) {
	seen := map[string]bool{}
	for _, k := range []string{kindDone, kindStale, kindRetry, kindCancel} {
		if seen[k] {
			t.Fatalf("kinds collide: %v", []string{kindDone, kindStale, kindRetry, kindCancel})
		}
		seen[k] = true
	}
}

func TestProjectionHandler(t *testing.T) {
	two := at(4, 3, cand(1, 0), cand(2, 48*time.Hour))

	t.Run("a key that is not a projection's is cancelled before any read", func(t *testing.T) {
		f := &fake{}
		for _, k := range []string{``, `{`, `{"projectionKind":"ocr","scope":"1","sourceRevision":1,"projectionVersion":1}`} {
			if got := kind(deliver(handler(f), k)); got != kindCancel {
				t.Fatalf("%q: %v", k, got)
			}
		}
		if f.reads != 0 || len(f.commits) != 0 {
			t.Fatalf("reads %d, commits %d", f.reads, len(f.commits))
		}
	})
	t.Run("a projection is planned from the facts and committed at the delivery's row", func(t *testing.T) {
		f := &fake{in: two, commit: event.CommitApplied}
		if out := deliver(handler(f), key(7, 4, 3)); out != work.Done() {
			t.Fatalf("outcome = %v", kind(out))
		}
		if len(f.commits) != 1 {
			t.Fatalf("commits = %d", len(f.commits))
		}
		c := f.commits[0]
		if c.user != 7 || c.source != 4 || c.version != 3 || !c.scope.Sees(7) || c.scope.Sees(8) {
			t.Fatalf("commit = %+v", c)
		}
		if len(c.pub.Events) != 2 || len(c.pub.Events[0].Members) != 1 || c.pub.Events[0].Members[0] != id.Nth(1) || c.pub.DerivationRun.IsZero() || c.pub.Evidence != projection.Evidence(c.pub.DerivationRun) {
			t.Fatalf("publication = %+v", c.pub)
		}
	})
	t.Run("a duplicate is done", func(t *testing.T) {
		f := &fake{in: two, commit: event.CommitDuplicate}
		if out := deliver(handler(f), key(7, 4, 3)); out != work.Done() {
			t.Fatalf("outcome = %v", kind(out))
		}
	})
	t.Run("a commit that found the row moved on, or the owner paused, is stale", func(t *testing.T) {
		f := &fake{in: two, commit: event.CommitStale}
		if out := deliver(handler(f), key(7, 4, 3)); out != work.Stale() {
			t.Fatalf("outcome = %v", kind(out))
		}
	})
	t.Run("a commit refused as stale is stale", func(t *testing.T) {
		f := &fake{in: two, commitErr: fmt.Errorf("wrapped: %w", event.ErrStaleRevision)}
		if out := deliver(handler(f), key(7, 4, 3)); out != work.Stale() {
			t.Fatalf("outcome = %v", kind(out))
		}
	})
	t.Run("a row at another revision or version than the delivery's is stale and nothing is planned", func(t *testing.T) {
		for _, k := range []string{key(7, 3, 3), key(7, 4, 2), key(7, 5, 3)} {
			f := &fake{in: two, commit: event.CommitApplied}
			if out := deliver(handler(f), k); out != work.Stale() || len(f.commits) != 0 {
				t.Fatalf("%s: outcome = %v, commits %d", k, kind(out), len(f.commits))
			}
		}
	})
	t.Run("an owner with no pipeline row is stale", func(t *testing.T) {
		f := &fake{in: projection.Input{}, commit: event.CommitApplied}
		if out := deliver(handler(f), key(7, 1, 1)); out != work.Stale() || len(f.commits) != 0 {
			t.Fatalf("outcome = %v", kind(out))
		}
	})
	t.Run("an applied row is done and nothing is planned", func(t *testing.T) {
		in := two
		in.Pipeline = &event.Pipeline{Source: 4, Version: 3, Applied: 4}
		f := &fake{in: in, commit: event.CommitApplied}
		if out := deliver(handler(f), key(7, 4, 3)); out != work.Done() || len(f.commits) != 0 {
			t.Fatalf("outcome = %v, commits %d", kind(out), len(f.commits))
		}
	})
	t.Run("a terminal-failed row at the key still commits (commit-matching)", func(t *testing.T) {
		in := two
		in.Pipeline = &event.Pipeline{Source: 4, Version: 3, TerminalError: "x"}
		f := &fake{in: in, commit: event.CommitApplied}
		if out := deliver(handler(f), key(7, 4, 3)); out != work.Done() || len(f.commits) != 1 {
			t.Fatalf("outcome = %v, commits %d", kind(out), len(f.commits))
		}
	})
	t.Run("a paused owner, or one whose revision moved past the key, is stale", func(t *testing.T) {
		paused, moved := two, two
		paused.Owner = &event.OwnerState{SourceRevision: 4, Paused: true}
		moved.Owner = &event.OwnerState{SourceRevision: 5}
		none := two
		none.Owner = nil
		for name, in := range map[string]projection.Input{"paused": paused, "moved": moved, "no revision row": none} {
			f := &fake{in: in, commit: event.CommitApplied}
			if out := deliver(handler(f), key(7, 4, 3)); out != work.Stale() || len(f.commits) != 0 {
				t.Fatalf("%s: outcome = %v, commits %d", name, kind(out), len(f.commits))
			}
		}
	})
	t.Run("an owner with no media is an empty publication, not a failure", func(t *testing.T) {
		f := &fake{in: at(2, 1), commit: event.CommitApplied}
		if out := deliver(handler(f), key(7, 2, 1)); out != work.Done() {
			t.Fatalf("outcome = %v", kind(out))
		}
		if len(f.commits) != 1 || len(f.commits[0].pub.Events) != 0 {
			t.Fatalf("commits = %+v", f.commits)
		}
	})
	// B13: a set of corrections the projection cannot honour is an error of
	// the delivery, retried; it writes nothing, so the row stays pending.
	t.Run("corrections that cannot all hold are retried and nothing is committed", func(t *testing.T) {
		in := two
		in.Constraints = []event.Constraint{
			{Kind: event.ConstraintMustLink, Left: id.Nth(1), Right: id.Nth(2)},
			{Kind: event.ConstraintCannotLink, Left: id.Nth(1), Right: id.Nth(2)},
		}
		f := &fake{in: in, commit: event.CommitApplied}
		if got := kind(deliver(handler(f), key(7, 4, 3))); got != kindRetry {
			t.Fatalf("outcome = %v", got)
		}
		if len(f.commits) != 0 {
			t.Fatal("committed")
		}
	})
	t.Run("a failed read or commit is retried", func(t *testing.T) {
		boom := errors.New("boom")
		if got := kind(deliver(handler(&fake{in: two, factsErr: boom}), key(7, 4, 3))); got != kindRetry {
			t.Fatalf("read: %v", got)
		}
		if got := kind(deliver(handler(&fake{in: two, commitErr: boom}), key(7, 4, 3))); got != kindRetry {
			t.Fatalf("commit: %v", got)
		}
		if got := kind(deliver(handler(&fake{in: two, commit: 0}), key(7, 4, 3))); got != kindRetry {
			t.Fatalf("an answer that is none of the three: %v", got)
		}
	})
}
