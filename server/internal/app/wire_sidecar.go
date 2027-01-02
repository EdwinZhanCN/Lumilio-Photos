package app

import (
	"errors"

	"lumilio.dev/server/internal/httpapi"
	"lumilio.dev/server/internal/kernel/id"
	"lumilio.dev/server/internal/kernel/wait"
	sidecarhttp "lumilio.dev/server/internal/sidecar/http"
	"lumilio.dev/server/internal/sidecar/ops"
	storageops "lumilio.dev/server/internal/storage/ops"
)

// The sidecar service unit (manifest batch 11) registers the one delivery route
// it owns (the group asset_sidecar of rebuild_projection_batch, DESIGN 7.4
// "Routing"), its deriver source, and the operations of the Studio edit
// records, registered through huma (DESIGN 9.1, amendment 483). Its
// schema is registered by sidecar-core (schema_sidecar.go).
// The drain runs as a delivery of the dispatcher, so the unit adds no loop and
// no startup step: what a restart leaves is in the catalog, and the deriver
// asks the store again (asset-sidecar-outbox E10, asset-sidecar-removal E8).
func init() {
	Register(Wiring{Unit: "sidecar-svc", Batch: 11, Wire: wireSidecar})
}

func wireSidecar(g *Gen) error {
	svc := ops.New(sidecarConfig(g))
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
	g.Register(func(api *httpapi.API) { sidecarhttp.Register(api, svc, svc) })
	return Provide(g, svc)
}

// studioRecovery is the Studio half of a Repository's private recovery: records
// that lost their Asset are moved to it again, and the list of edited Assets
// follows the records. The scan reads the list again every time (always), as
// another server may have saved edits; the maintenance only when records moved.
func studioRecovery(storage *storageops.Service, records *ops.Service, always bool) func(wait.Deadline, id.ID) error {
	return func(dl wait.Deadline, rid id.ID) error {
		moved, err := storage.ReassociateStudio(dl, rid)
		if always || moved.Reassociated > 0 {
			err = errors.Join(err, records.MirrorStudio(dl, rid))
		}
		return err
	}
}

// sidecarConfig is the operations' configuration of one generation: the
// generation's own parts, the Stamper of its Coordinator included (DESIGN 11,
// amendment 530).
func sidecarConfig(g *Gen) ops.Config {
	return ops.Config{
		Catalog:    ops.NewCatalog(g.Catalog.Reader, g.Foreground, g.Background),
		Reader:     g.Catalog.Reader,
		Clock:      g.Clock,
		IDs:        g.IDs,
		Sidecars:   g.FS.Sidecars,
		Reads:      g.Reads,
		Scan:       g.ScanFS,
		Records:    g.Reads,
		Stamper:    g.Coordinator.Stamper(),
		Activities: g.Coordinator,
		Log:        g.Logs.Named("sidecar"),
	}
}
