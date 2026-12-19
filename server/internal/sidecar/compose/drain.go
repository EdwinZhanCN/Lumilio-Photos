// Package compose is the sidecar service unit's reads and transactions over
// sidecar/store and the stores of other units: the drain's deriver read and
// acknowledgement, and the Studio record's located read (DESIGN 6.3 rule B,
// amendment 445).
package compose

import (
	"fmt"
	"time"

	"lumilio.dev/server/internal/kernel/db"
	"lumilio.dev/server/internal/kernel/id"
	"lumilio.dev/server/internal/sidecar"
	"lumilio.dev/server/internal/sidecar/store"
	"lumilio.dev/server/internal/work/states"
)

const (
	// Kind and Group are the route of the drain's deliveries (DESIGN 7.4
	// "Routing"): one rebuild_projection_batch delivery of the group
	// asset_sidecar publishes every due Asset and removal.
	Kind  = "rebuild_projection_batch"
	Group = "asset_sidecar"
	// DrainKey is the arguments of that delivery. The old arguments were
	// scope "all", source revision 1, projection version 1; the per-Asset
	// outbox revisions are the fences (legacy: ingest/queue/scheduler.go:382-390).
	// The leading name keeps the key from any other group's "all:..." key,
	// because a delivery's identity is its kind and key.
	DrainKey = "asset_sidecar:all:1:1"
)

// Drain is the derivation and the acknowledgement of the drain's deliveries:
// the one place where the records of a pass and the decision of its Assets
// are written in one transaction (legacy: AcknowledgeTx, drain.go:326-358).
type Drain struct{}

// Plan is the deriver's read (DESIGN 7.3): one delivery while an Asset or a
// removal is due, and the earliest future instant at which a deferred Asset
// or removal becomes due (legacy: assetsidecar.Due, GetEarliestDeferredWorkDue).
//
// The delivery is due exactly when a pass would find work: Outbox.Due and
// Removals.Due are the passes' own selections, so a delivery that finds
// nothing (it ends stale) happens only after a commit changed one of them
// (amendment 440).
//
// now is the deriver's instant of the pass (DESIGN 7.3): a read has no clock.
func (Drain) Plan(now time.Time) db.Read[states.Plan] {
	return func(q db.Query) (states.Plan, error) {
		var plan states.Plan
		assets, err := outbox.Due(now, 1)(q)
		if err != nil {
			return states.Plan{}, err
		}
		removals, err := removalsOf.Due(now, 1)(q)
		if err != nil {
			return states.Plan{}, err
		}
		if len(assets.Assets) > 0 || len(removals.Rows) > 0 {
			plan.Due = []states.Insert{{Kind: Kind, Key: DrainKey, Group: Group, Priority: states.Background}}
		}
		next, err := earliestDeferred(q, earliestDeferredParams{Now: db.TimeOf(now)})
		if err != nil {
			return states.Plan{}, fmt.Errorf("read the earliest deferred sidecar work: %w", err)
		}
		if next.NextDue.Valid {
			plan.Next = next.NextDue.Time
		}
		return plan, nil
	}
}

var (
	outbox     = store.Outbox{}
	removalsOf = store.Removals{}
	entriesOf  = store.Entries{}
)

// EntryDone is one entry a pass reached: its sidecar written or removed, or
// the typed skip that left it alone.
type EntryDone struct {
	Entry id.ID
	Path  string
	Skip  sidecar.Skip
}

// AssetDone is what a pass did for one Asset at one outbox revision. Retry is
// the wait before the Asset's next try when its Repository was busy or failed;
// zero when the pass finished it (an Asset whose other entries wait in a
// Repository that is not active carries no retry: it waits until that
// Repository is).
type AssetDone struct {
	Asset    id.ID
	Revision int64
	Entries  []EntryDone
	Retry    time.Duration
}

// RemovalDone is what a pass did with one queued removal: the file is gone or
// another entry owns it, unless Retry defers it. UpdatedAt fences it: a
// removal queued again for the path during the pass stays.
type RemovalDone struct {
	Repository id.ID
	Path       string
	UpdatedAt  time.Time
	Retry      time.Duration
}

// Pass is one drain pass to acknowledge.
type Pass struct {
	Removals []RemovalDone
	Assets   []AssetDone
}

// Empty reports a pass that did nothing to acknowledge.
func (p Pass) Empty() bool { return len(p.Removals) == 0 && len(p.Assets) == 0 }

// Acknowledged counts what an acknowledgement changed.
type Acknowledged struct {
	Recorded  int
	Published int
	Deferred  int
	Completed int
	Waiting   int
}

// Acknowledge records a pass in one transaction (E1, E2, E3, E4 of the three
// machines; legacy: AcknowledgeTx): it does no file I/O. The removals first:
// finished ones are forgotten, deferred ones wait. Then each Asset: every entry
// the pass reached is recorded at the pass's revision, and then the Asset is
// deferred when its Repository was busy or failed, else acknowledged. The
// acknowledgement is decided by Outbox.Ack from the state the records left, so
// a row whose entries are all up to date after them is published here
// (cell due (c) x E3), a fact changed during the pass stays queued (its revision
// moved), and a row waiting on a Repository that is not active stays waiting.
func (Drain) Acknowledge(p Pass) db.Write[Acknowledged] {
	return func(tx db.Tx) (Acknowledged, error) {
		var n Acknowledged
		for _, r := range p.Removals {
			if r.Retry > 0 {
				if _, err := removalsOf.Defer(tx, r.Repository, r.Path, r.UpdatedAt, tx.Now().Add(r.Retry)); err != nil {
					return Acknowledged{}, fmt.Errorf("defer the sidecar removal at %s: %w", r.Path, err)
				}
				n.Deferred++
				continue
			}
			done, err := removalsOf.Complete(tx, r.Repository, r.Path, r.UpdatedAt)
			if err != nil {
				return Acknowledged{}, fmt.Errorf("complete the sidecar removal at %s: %w", r.Path, err)
			}
			if done {
				n.Completed++
			}
		}
		for _, a := range p.Assets {
			for _, e := range a.Entries {
				wrote, err := entriesOf.Record(tx, store.Recording{Entry: e.Entry, Asset: a.Asset, Path: e.Path, Revision: a.Revision, Skip: e.Skip})
				if err != nil {
					return Acknowledged{}, fmt.Errorf("record asset sidecar of entry %s: %w", e.Entry, err)
				}
				if wrote {
					n.Recorded++
				}
			}
			if a.Retry > 0 {
				deferred, err := outbox.Defer(tx, a.Asset, a.Revision, tx.Now().Add(a.Retry))
				if err != nil {
					return Acknowledged{}, fmt.Errorf("defer asset sidecars of %s: %w", a.Asset, err)
				}
				if deferred {
					n.Deferred++
				}
				continue
			}
			published, err := outbox.Ack(tx, a.Asset, a.Revision)
			if err != nil {
				return Acknowledged{}, fmt.Errorf("acknowledge asset sidecars of %s@%d: %w", a.Asset, a.Revision, err)
			}
			if published {
				n.Published++
			} else {
				n.Waiting++
			}
		}
		return n, nil
	}
}
