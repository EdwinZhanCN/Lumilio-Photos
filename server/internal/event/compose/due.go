package compose

import (
	"lumilio.dev/server/internal/event"
	"lumilio.dev/server/internal/event/projection"
	eventstore "lumilio.dev/server/internal/event/store"
	"lumilio.dev/server/internal/kernel/db"
	"lumilio.dev/server/internal/kernel/owner"
	"lumilio.dev/server/internal/work/states"
)

// Due is the deriver's read of the event projection (scheduler-pass, legacy:
// scheduler.go:306-326): one delivery for every owner whose pipeline row is
// pending, most urgent first, except an owner whose automatic rebuilds are
// paused (E92: the old scheduler delivered it and the delivery failed at the
// publish, again and again; the deriving query skips it instead, DESIGN 7.3).
//
// The read is of no one owner: the deriver is the system's (owner.System).
func Due() db.Read[states.Plan] {
	scope := owner.System()
	return func(q db.Query) (states.Plan, error) {
		pending, err := eventstore.Pipeline{}.Pending(scope)(q)
		if err != nil {
			return states.Plan{}, err
		}
		var plan states.Plan
		for _, p := range pending {
			row := event.Pipeline{Source: p.Source, Version: p.Version, Priority: p.Priority}
			if pass, err := event.DecideSchedulerPass(&row); err != nil {
				return states.Plan{}, err
			} else if !pass {
				continue
			}
			st, err := eventstore.OwnerState{}.Get(scope, p.Owner)(q)
			if err != nil {
				return states.Plan{}, err
			}
			// The predicate reads every fact the handler compares the key
			// with before it answers Stale (DESIGN 7.3, amendment 440; the
			// same function as the handler's, projection.Admit): the row at the
			// key's revision and version, the pause and the owner's source
			// revision.
			if adm, err := projection.Admit(&row, st, projection.ProjectionKey{Owner: p.Owner, Source: p.Source, Version: p.Version}); err != nil {
				return states.Plan{}, err
			} else if adm != projection.Compute {
				continue
			}
			plan.Due = append(plan.Due, states.Insert{
				Kind:     projection.DeliveryKind,
				Key:      projection.ProjectionKey{Owner: p.Owner, Source: p.Source, Version: p.Version}.Encode(),
				Group:    projection.DeliveryGroup,
				Priority: states.Class(p.Priority),
			})
		}
		return plan, nil
	}
}
