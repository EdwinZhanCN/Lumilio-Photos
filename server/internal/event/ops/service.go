package ops

import (
	"time"

	"lumilio.dev/server/internal/event/compose"
	"lumilio.dev/server/internal/event/projection"
	"lumilio.dev/server/internal/kernel/db"
	"lumilio.dev/server/internal/kernel/wait"
	"lumilio.dev/server/internal/work"
	"lumilio.dev/server/internal/work/states"
)

// Service is the event unit's operations that event-projection owns: the
// delivery of the projection and the deriver's source of it.
type Service struct{ cfg Deps }

// New returns the service.
func New(cfg Deps) *Service { return &Service{cfg: cfg} }

// Registrations is the one route the unit serves: the group event of
// rebuild_projection_batch, with the budget of a projection (DESIGN 7.4).
func (s *Service) Registrations() []work.Registration {
	return []work.Registration{{
		Kind: projection.DeliveryKind, Group: projection.DeliveryGroup,
		Budget: wait.DeliveryProjection, Handler: Projection(s.cfg),
	}}
}

// Sources is the deriver's read of the event projection (DESIGN 7.3): the
// owners whose pipeline row is pending and whose delivery would be admitted.
// The read takes no instant: no predicate of it reads a clock.
func (s *Service) Sources() []work.Source {
	return []work.Source{{
		Name: "event-projection",
		Read: func(time.Time) db.Read[states.Plan] { return compose.Due() },
	}}
}
