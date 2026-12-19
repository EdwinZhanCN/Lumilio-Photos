package app

import (
	"lumilio.dev/server/internal/httpapi"
	setuphttp "lumilio.dev/server/internal/setup/http"
	setupops "lumilio.dev/server/internal/setup/ops"
	setupstore "lumilio.dev/server/internal/setup/store"
	"lumilio.dev/server/internal/storage"
	storageops "lumilio.dev/server/internal/storage/ops"
)

// The setup unit (manifest batch 15) owns the bootstrap phase of the catalog,
// the first-run routes and the Primary Repository commands. Its schema is the
// one table `system_state` (a wiring registers its own schema, DESIGN 4.2). It
// adds, by slot (slots run in ascending value; amendment 453):
//
//	6    setup-phase    the bootstrap phase is reconciled and persisted (a
//	                    failure is a warning only), after every storage command
//	                    is settled; the adoption journals are recovered by
//	                    storage's step 4 through the recoverer registered here
//
// and sets the bootstrap-phase read of the `Initialized` guard. The operations
// are registered through huma (DESIGN 9.1, amendment 483).
func init() {
	RegisterSchema(15, "setup", setupstore.Schema)
	Register(Wiring{Unit: "setup", Batch: 15, Wire: wireSetup})
}

func wireSetup(g *Gen) error {
	st, err := Provided[*storageops.Service](g)
	if err != nil {
		return err
	}
	svc := setupops.New(setupops.Config{
		Catalog:     setupops.NewCatalog(g.Catalog.Reader, g.Foreground, g.Background),
		Storage:     st,
		Clock:       g.Clock,
		IDs:         g.IDs,
		Coordinator: g.Coordinator,
		Lifecycle:   g.FS.Lifecycle,
		DefaultPath: g.Config.Storage.Path,
		Log:         g.Logs.Named("setup"),
	})
	st.RegisterRecoverer(storage.KindAdoptPrimaryRepository, svc.AdoptRecoverer())
	if err := g.Step(StepSettle, "setup-phase", svc.Reconcile); err != nil {
		return err
	}
	g.SetReady(svc.Ready)
	g.Register(func(api *httpapi.API) { setuphttp.Register(api, svc, svc) })
	return nil
}
