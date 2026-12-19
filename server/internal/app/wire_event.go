package app

import (
	"lumilio.dev/server/internal/event/ops"
)

// The event projection (manifest batch 13): the route of the group event of
// rebuild_projection_batch (DESIGN 7.4 "Routing") and the deriver's source of
// the owners whose projection is pending (7.3). The schema is event-core's
// (schema_event.go) and the routes are event-svc's (wire_event_routes.go).
func init() {
	Register(Wiring{Unit: "event-projection", Batch: 13, Wire: wireEvent})
}

func wireEvent(g *Gen) error {
	svc := ops.New(ops.Deps{Catalog: ops.OnCatalog(g.Catalog.Reader, g.Background), IDs: g.IDs})
	for _, r := range svc.Registrations() {
		if err := g.Deliver(r); err != nil {
			return err
		}
	}
	for _, s := range svc.Sources() {
		g.Source(s)
	}
	return nil
}
