package app

import (
	cloudhttp "lumilio.dev/server/internal/cloud/http"
	"lumilio.dev/server/internal/cloud/ops"
	"lumilio.dev/server/internal/httpapi"
	"lumilio.dev/server/internal/kernel/wait"
	storageops "lumilio.dev/server/internal/storage/ops"
)

// The cloud service unit (manifest batch 23) registers the fourteen operations
// of the provider list, the credentials, the import runs and the
// administrator's cloud sources of a Repository, through huma (amendment 483),
// and the unit's part of startup (DESIGN 8.2). Its
// schema is registered by cloud-core (schema_cloud.go). It adds, by slot:
//
//	6    cloud-import-runs   what a dead process left active is settled: a
//	                         cancelling run is cancelled, a queued or running run
//	                         interrupted (`cloud-import-run` x startup-recovery)
//
// It registers no loop and no delivery: an import is a goroutine of the
// generation's group that a request starts (`cloud-import`), which holds the
// Repository's importing activity under a registered holder and materializes
// each file itself, as the old import did.
//
// The read value of the Read operations is built here, from read-only sources only
// (DESIGN 9.3, amendment 468): the request's reader through the store seam and
// the descriptors of the providers.
func init() {
	Register(Wiring{Unit: "cloud-svc", Batch: 23, Wire: wireCloud})
}

func wireCloud(g *Gen) error {
	storage, err := Provided[*storageops.Service](g)
	if err != nil {
		return err
	}
	providers := ops.NewRegistry(ops.ICloud{StateDir: g.Config.Storage.CloudStatePath, Clock: g.Clock})
	svc := ops.New(cloudConfig(g, storage, providers))
	reads := ops.NewReads(ops.ReadsConfig{Catalog: ops.NewReadCatalog(), Providers: providers.Descriptors(), Clock: g.Clock})
	if err := g.Step(StepSettle, "cloud-import-runs", svc.Recover); err != nil {
		return err
	}
	g.Register(func(api *httpapi.API) { cloudhttp.Register(api, reads, svc) })
	return nil
}

// cloudConfig is the operations' configuration of one generation: the
// generation's own parts, the Stamper of its Coordinator included, so a handle
// carries the sequence its row's read was stamped with (DESIGN 11, amendment
// 530).
func cloudConfig(g *Gen, storage *storageops.Service, providers *ops.Registry) ops.Config {
	return ops.Config{
		Reader: g.Catalog.Reader, Catalog: ops.NewCatalog(g.Catalog.Reader, g.Foreground, g.Background), Providers: providers,
		Admit: storage.Admit, Stamper: g.Coordinator.Stamper(),
		Upload: g.FS.Upload, Scan: g.ScanFS, Sidecars: g.FS.Sidecars,
		Go:         func(name string, f func(stop wait.Deadline)) { g.Group.Go(name, f) },
		Activities: g.Coordinator, Clock: g.Clock, IDs: g.IDs, Log: g.Logs.Named("cloud"),
	}
}
