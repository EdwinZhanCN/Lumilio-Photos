// Package compose is the reads of event-projection that join several units'
// tables (DESIGN 6.3 rule B, amendment 301): the facts of a projection, which
// read media items and assets of asset-core and stack membership beside the
// event rows, and the deriver's read of the due projections.
package compose

import (
	"errors"
	"fmt"

	"lumilio.dev/server/internal/asset"
	"lumilio.dev/server/internal/event"
	"lumilio.dev/server/internal/event/projection"
	eventstore "lumilio.dev/server/internal/event/store"
	"lumilio.dev/server/internal/kernel/db"
	"lumilio.dev/server/internal/kernel/id"
	"lumilio.dev/server/internal/kernel/owner"
)

func check(scope owner.Scope, user owner.UserID) error {
	if user <= 0 || !scope.Sees(user) {
		return eventstore.ErrAccessDenied
	}
	return nil
}

// Facts reads the owner's projection input in one snapshot: the eligible
// candidates with their stacks, the corrections the projection keeps, the
// active events as the last publish left them, and the owner's source revision
// (0 when the owner has no revision row yet). It is the snapshot of legacy
// prepareOwner. The parts are also reads of their own, below.
func Facts(scope owner.Scope, user owner.UserID) db.Read[projection.Input] {
	return func(q db.Query) (projection.Input, error) {
		if err := check(scope, user); err != nil {
			return projection.Input{}, err
		}
		var in projection.Input
		var err error
		if in.Candidates, err = candidates(q, user); err != nil {
			return projection.Input{}, err
		}
		stacks, err := stacks(q, user)
		if err != nil {
			return projection.Input{}, err
		}
		for i := range in.Candidates {
			in.Candidates[i].Stack = stacks[in.Candidates[i].Media]
		}
		if in.Constraints, err = constraints(q, user); err != nil {
			return projection.Input{}, err
		}
		if in.Prior, err = prior(q, user); err != nil {
			return projection.Input{}, err
		}
		if in.Owner, err = (eventstore.OwnerState{}).Get(scope, user)(q); err != nil {
			return projection.Input{}, err
		}
		if in.Owner != nil {
			in.Source = in.Owner.SourceRevision
		}
		in.Pipeline, err = (eventstore.Pipeline{}).Get(scope, user)(q)
		return in, err
	}
}

// Candidates is the eligible media items of the owner in capture order, with
// no stack (Stacks reads those).
func Candidates(scope owner.Scope, user owner.UserID) db.Read[[]projection.Candidate] {
	return func(q db.Query) ([]projection.Candidate, error) {
		if err := check(scope, user); err != nil {
			return nil, err
		}
		return candidates(q, user)
	}
}

// Stacks maps each media item of the owner that is in a stack to the stack.
func Stacks(scope owner.Scope, user owner.UserID) db.Read[map[id.ID]id.ID] {
	return func(q db.Query) (map[id.ID]id.ID, error) {
		if err := check(scope, user); err != nil {
			return nil, err
		}
		return stacks(q, user)
	}
}

// Constraints is the owner's corrections whose media items are eligible.
func Constraints(scope owner.Scope, user owner.UserID) db.Read[[]event.Constraint] {
	return func(q db.Query) ([]event.Constraint, error) {
		if err := check(scope, user); err != nil {
			return nil, err
		}
		return constraints(q, user)
	}
}

// Prior is the owner's active events with their eligible members.
func Prior(scope owner.Scope, user owner.UserID) db.Read[[]projection.Prior] {
	return func(q db.Query) ([]projection.Prior, error) {
		if err := check(scope, user); err != nil {
			return nil, err
		}
		return prior(q, user)
	}
}

// Source is the owner's source revision, 0 for an owner with no row.
func Source(scope owner.Scope, user owner.UserID) db.Read[uint64] {
	return func(q db.Query) (uint64, error) {
		if err := check(scope, user); err != nil {
			return 0, err
		}
		return source(q, user)
	}
}

func source(q db.Query, user owner.UserID) (uint64, error) {
	r, err := ownerSourceRevision(q, ownerSourceRevisionParams{OwnerID: int64(user)})
	if errors.Is(err, db.ErrNoRows) {
		return 0, nil
	}
	if err != nil {
		return 0, fmt.Errorf("read event source revision: %w", err)
	}
	return uint64(r.SourceRevision), nil
}

// stacks reads asset_stack_members, a table of the stack unit (built before
// this unit; units.tsv lists it, so this read's storage tests open its schema).
func stacks(q db.Query, user owner.UserID) (map[id.ID]id.ID, error) {
	rows, err := ownerStacks(q, ownerStacksParams{OwnerID: int64(user)})
	if err != nil {
		return nil, err
	}
	out := map[id.ID]id.ID{}
	for _, r := range rows {
		mi, err := id.Parse(r.MediaItemID)
		if err != nil {
			return nil, fmt.Errorf("event facts: media item %q: %w", r.MediaItemID, err)
		}
		if out[mi], err = id.Parse(r.StackID); err != nil {
			return nil, fmt.Errorf("event facts: stack %q: %w", r.StackID, err)
		}
	}
	return out, nil
}

func candidates(q db.Query, user owner.UserID) ([]projection.Candidate, error) {
	rows, err := ownerCandidates(q, ownerCandidatesParams{OwnerID: int64(user)})
	if err != nil {
		return nil, err
	}
	var out []projection.Candidate
	for _, r := range rows {
		c := projection.Candidate{CapturedAt: r.CapturedAt.Time, Kind: asset.MediaKind(r.MediaKind)}
		var err error
		if c.Media, err = id.Parse(r.MediaItemID); err != nil {
			return nil, fmt.Errorf("event facts: media item %q: %w", r.MediaItemID, err)
		}
		if r.OffsetMinutes != nil {
			c.Timezone = Offset(*r.OffsetMinutes)
		}
		if r.Latitude != nil && r.Longitude != nil {
			c.Coordinate = &projection.Coordinate{Latitude: *r.Latitude, Longitude: *r.Longitude}
		}
		out = append(out, c)
	}
	return out, nil
}

// Offset is "+HH:MM" of a UTC offset in minutes (legacy: service.go:306-313).
func Offset(minutes int64) string {
	sign := "+"
	if minutes < 0 {
		sign, minutes = "-", -minutes
	}
	return fmt.Sprintf("%s%02d:%02d", sign, minutes/60, minutes%60)
}

func constraints(q db.Query, user owner.UserID) ([]event.Constraint, error) {
	rows, err := ownerConstraints(q, ownerConstraintsParams{OwnerID: int64(user)})
	if err != nil {
		return nil, err
	}
	var out []event.Constraint
	for _, r := range rows {
		c := event.Constraint{Kind: event.ConstraintKind(r.Kind)}
		var err error
		if c.ID, err = id.Parse(r.ConstraintID); err != nil {
			return nil, err
		}
		if c.Left, err = id.Parse(r.LeftMediaItemID); err != nil {
			return nil, err
		}
		if r.EventID != nil {
			if c.Event, err = id.Parse(*r.EventID); err != nil {
				return nil, err
			}
		}
		if r.RightMediaItemID != nil {
			if c.Right, err = id.Parse(*r.RightMediaItemID); err != nil {
				return nil, err
			}
		}
		out = append(out, c)
	}
	return out, nil
}

func prior(q db.Query, user owner.UserID) ([]projection.Prior, error) {
	rows, err := ownerPrior(q, ownerPriorParams{OwnerID: int64(user)})
	if err != nil {
		return nil, err
	}
	var out []projection.Prior
	index := map[string]int{}
	for _, r := range rows {
		i, ok := index[r.EventID]
		if !ok {
			ev, err := id.Parse(r.EventID)
			if err != nil {
				return nil, err
			}
			hidden := r.IsHidden != 0
			p := projection.Prior{ID: ev, Start: r.StartAt.Time, End: r.EndAt.Time, Hidden: hidden, CreatedAt: r.CreatedAt.Time,
				HasUserState: r.CoverOverrideMediaItemID != nil || r.TitleOverride != nil || hidden}
			if r.CoverOverrideMediaItemID != nil {
				if p.CoverOverride, err = id.Parse(*r.CoverOverrideMediaItemID); err != nil {
					return nil, err
				}
			}
			if r.TitleOverride != nil {
				t := *r.TitleOverride
				p.TitleOverride = &t
			}
			i = len(out)
			index[r.EventID] = i
			out = append(out, p)
		}
		if r.MediaItemID != nil {
			m, err := id.Parse(*r.MediaItemID)
			if err != nil {
				return nil, err
			}
			out[i].Media = append(out[i].Media, m)
		}
	}
	return out, nil
}
