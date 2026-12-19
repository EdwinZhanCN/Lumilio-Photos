// Package ops is the delivery of event-projection: the handler of one owner's
// event projection (DESIGN 7.4). The routes of the unit are event-svc's.
package ops

import (
	"errors"
	"fmt"

	"lumilio.dev/server/internal/catalog"
	"lumilio.dev/server/internal/event"
	"lumilio.dev/server/internal/event/compose"
	"lumilio.dev/server/internal/event/projection"
	eventstore "lumilio.dev/server/internal/event/store"
	"lumilio.dev/server/internal/kernel/id"
	"lumilio.dev/server/internal/kernel/owner"
	"lumilio.dev/server/internal/kernel/wait"
	"lumilio.dev/server/internal/work"
)

// Catalog is the two transactions of one delivery: the read of the owner's
// facts and the one write that publishes and marks the pipeline row applied.
type Catalog interface {
	Facts(dl wait.Deadline, scope owner.Scope, user owner.UserID) (projection.Input, error)
	Commit(dl wait.Deadline, scope owner.Scope, user owner.UserID, source, version uint64, pub eventstore.Publication) (event.CommitOutcome, error)
}

// OnCatalog is the Catalog of a generation: reads on its reader, the commit
// on the background lane of its writer.
func OnCatalog(r *catalog.Reader, background *catalog.Writer) Catalog {
	return onCatalog{r, background}
}

type onCatalog struct {
	reader *catalog.Reader
	writer *catalog.Writer
}

func (c onCatalog) Facts(dl wait.Deadline, scope owner.Scope, user owner.UserID) (projection.Input, error) {
	return catalog.View(c.reader, dl, compose.Facts(scope, user))
}

func (c onCatalog) Commit(dl wait.Deadline, scope owner.Scope, user owner.UserID, source, version uint64, pub eventstore.Publication) (event.CommitOutcome, error) {
	return catalog.Transact(c.writer, dl.Within(wait.WriteBackground), eventstore.Pipeline{}.CommitPublication(scope, user, source, version, pub))
}

// Deps is what the projection handler needs.
type Deps struct {
	Catalog Catalog
	IDs     id.Source
}

// Projection is the handler of the event projection delivery (legacy:
// pipelineRuntime.prepareProjection "event", then Coordinator.ApplyEventProjection).
// It reads the owner's facts in one snapshot, admits the delivery against the
// pipeline row, the pause and the source revision of that snapshot
// (projection.Admit), plans the replacement without holding the
// writer, and commits the publish and the pipeline row in one transaction.
//
// A projection that cannot be computed (a set of corrections that cannot all
// hold, B13) is an error of the delivery: it is retried and the pipeline row
// stays pending, with no terminal error (E91 is not taken).
func Projection(d Deps) work.Handler {
	return func(dl wait.Deadline, del work.Delivery) work.Outcome {
		key, err := projection.ParseProjectionKey(del.Key)
		if err != nil {
			return work.Cancel(err)
		}
		scope := owner.Of(key.Owner)
		in, err := d.Catalog.Facts(dl, scope, key.Owner)
		if err != nil {
			return work.Retry(fmt.Errorf("read event facts: %w", err))
		}
		// The comparison with the catalog first (queue-job E12): a delivery
		// that is not the row's current one, or whose owner is paused or has
		// moved on, writes nothing and plans nothing.
		adm, err := projection.Admit(in.Pipeline, in.Owner, key)
		if err != nil {
			return work.Retry(fmt.Errorf("admit event projection: %w", err))
		}
		switch adm {
		case projection.AlreadyApplied:
			return work.Done()
		case projection.Superseded:
			return work.Stale()
		case projection.Compute:
		}
		plan, err := projection.PlanProjection(in, projection.V1, d.IDs.New)
		if err != nil {
			return work.Retry(err)
		}
		run := d.IDs.New()
		pub := compose.Publication(plan, run)
		out, err := d.Catalog.Commit(dl, scope, key.Owner, key.Source, key.Version, pub)
		switch {
		case err != nil && errors.Is(err, event.ErrStaleRevision):
			return work.Stale()
		case err != nil:
			return work.Retry(fmt.Errorf("publish events: %w", err))
		}
		switch out {
		case event.CommitApplied, event.CommitDuplicate:
			return work.Done()
		case event.CommitStale:
			return work.Stale()
		}
		return work.Retry(fmt.Errorf("event projection commit answered %v", out))
	}
}
