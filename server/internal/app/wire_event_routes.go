package app

import (
	eventhttp "lumilio.dev/server/internal/event/http"
	"lumilio.dev/server/internal/event/ops"
	"lumilio.dev/server/internal/httpapi"
	shareops "lumilio.dev/server/internal/share/ops"
)

// The event service unit (manifest batch 28) registers, through huma
// (amendment 483), the thirteen Event operations and the two Person relation
// reads. The projection's delivery and source are event-projection's
// (wire_event.go), the schema event-core's (schema_event.go). It owns no
// delivery, loop or startup step: a correction, a pause or a rebuild request
// is one transaction of a request, and the projection it asks for is the
// pipeline row event-projection's source derives.
//
// An Event share mints its token with the share unit's service, which the
// share wiring provides (amendment 478). The read value of the Read routes is
// built from read-only sources only (DESIGN 9.3, amendment 468).
func init() {
	Register(Wiring{Unit: "event-svc", Batch: 28, Wire: wireEventRoutes})
}

func wireEventRoutes(g *Gen) error {
	shares, err := Provided[*shareops.Service](g)
	if err != nil {
		return err
	}
	cmds := ops.NewCommands(ops.CommandsConfig{
		Catalog: ops.NewWriteCatalog(g.Foreground),
		Shares:  shares,
		Log:     g.Logs.Named("event"),
	})
	reads := ops.NewReads(ops.ReadsConfig{
		Catalog: ops.NewReadCatalog(),
		Log:     g.Logs.Named("event"),
	})
	g.Register(func(api *httpapi.API) { eventhttp.Register(api, reads, cmds) })
	return nil
}
