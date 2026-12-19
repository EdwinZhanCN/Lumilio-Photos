package compose

import (
	"lumilio.dev/server/internal/event/projection"
	eventstore "lumilio.dev/server/internal/event/store"
	"lumilio.dev/server/internal/kernel/id"
)

// Publication is the plan as the store publishes it: the events in the order
// of their segments, the members in segment order, the generated cover of each
// segment and the cover override the event kept.
func Publication(plan projection.Plan, run id.ID) eventstore.Publication {
	pub := eventstore.Publication{DerivationRun: run, Evidence: projection.Evidence(run), Redirects: plan.Redirects}
	for _, e := range plan.Events {
		pub.Events = append(pub.Events, eventstore.PublishedEvent{
			ID: e.ID, Start: e.Segment.Start, End: e.Segment.End, Timezone: e.Segment.Timezone,
			TitleOverride: e.TitleOverride, Hidden: e.Hidden,
			Members: e.Segment.Media, GeneratedCover: e.Segment.Cover, CoverOverride: e.CoverOverride,
		})
	}
	return pub
}
