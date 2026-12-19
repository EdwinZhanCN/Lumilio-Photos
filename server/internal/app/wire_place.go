package app

import (
	"lumilio.dev/server/internal/httpapi"
	placehttp "lumilio.dev/server/internal/place/http"
	"lumilio.dev/server/internal/place/ops"
	placestore "lumilio.dev/server/internal/place/store"
)

// The place unit (manifest batch 10) registers its schema (amendment 437:
// the manifest lists no schema file for it, so the wiring registers it), the
// two routes of the projections it owns (rebuild_projection_batch with the
// groups location and location_resolution, DESIGN 7.4 "Routing"), their
// deriver sources, and the three operations of the locations tag.
func init() {
	RegisterSchema(10, "place", placestore.Schema)
	Register(Wiring{Unit: "place", Batch: 10, Wire: wirePlace})
}

func wirePlace(g *Gen) error {
	svc := ops.New(ops.Config{
		Catalog: ops.NewCatalog(g.Catalog.Reader, g.Foreground, g.Background),
		Clock:   g.Clock, IDs: g.IDs, Log: g.Logs.Named("place"),
	})
	for _, r := range svc.Registrations() {
		if err := g.Deliver(r); err != nil {
			return err
		}
	}
	for _, s := range svc.Sources() {
		g.Source(s)
	}
	// The read value is *ops.Service, a counted site of DESIGN 9.3 (U21): its
	// read methods move to an ops.Reads when that check converts the rows.
	g.Register(func(api *httpapi.API) { placehttp.Register(api, svc, svc) })
	return nil
}
