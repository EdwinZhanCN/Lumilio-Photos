package app

import (
	"testing"

	"lumilio.dev/server/internal/event/ops"
	"lumilio.dev/server/internal/event/projection"
	"lumilio.dev/server/internal/work/states"
)

// The event projection is wired at its batch, after event-core's schema (batch
// 10), and its one route is a route of the closed thirteen (DESIGN 7.4).
func TestEventProjectionIsWired(t *testing.T) {
	requireSchema(t, "event", 10, "events", "event_projection_pipeline_state", "event_owner_state")
	found := false
	for _, w := range sortedWirings() {
		if w.Unit == "event-projection" {
			found = w.Batch == 13
		}
	}
	if !found {
		t.Error("event-projection is not wired at batch 13")
	}
	svc := ops.New(ops.Deps{})
	regs := svc.Registrations()
	if len(regs) != 1 || regs[0].Kind != projection.DeliveryKind || regs[0].Group != projection.DeliveryGroup {
		t.Fatalf("registrations = %+v", regs)
	}
	if !states.KnownRoute(regs[0].Kind, regs[0].Group) {
		t.Errorf("(%s, %s) is not a route", regs[0].Kind, regs[0].Group)
	}
	if src := svc.Sources(); len(src) != 1 || src[0].Name == "" || src[0].Read == nil {
		t.Errorf("sources = %+v", src)
	}
}
