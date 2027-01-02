package app

import (
	"time"

	"lumilio.dev/server/internal/httpapi"
	"lumilio.dev/server/internal/kernel/wait"
	scanhttp "lumilio.dev/server/internal/scan/http"
	"lumilio.dev/server/internal/scan/ops"
	sidecarops "lumilio.dev/server/internal/sidecar/ops"
	storageops "lumilio.dev/server/internal/storage/ops"
)

// The scan service unit (manifest batch 24) registers, through huma
// (amendment 483), the five operations of a Repository's verifications, and
// wires the `scan_repository_batch` delivery that walks
// and hashes a Repository and the deriver source that asks for it (DESIGN 7.2,
// 7.3). Its schema is registered by scan-core (schema_scan.go). It registers
// no startup step: a scan is persisted turns (`repository-scan`), and what a
// restart leaves is in the catalog, which the deriver asks again
// (`crash-restart`). It adds three of the loops of step 8: `scan-periodic`
// (`repository_scan.interval_seconds`, jittered), `scan-watcher` and
// `initial-scan-retry` (1 min).
func init() {
	Register(Wiring{Unit: "scan-svc", Batch: 24, Wire: wireScan})
}

func wireScan(g *Gen) error {
	storage, err := Provided[*storageops.Service](g)
	if err != nil {
		return err
	}
	records, err := Provided[*sidecarops.Service](g)
	if err != nil {
		return err
	}
	svc := ops.New(scanConfig(g, storage, records))
	if err := Provide(g, svc); err != nil {
		return err
	}
	// The detach preview counts the Albums that hold an Asset of the Repository;
	// storage-svc is built before album and cannot read them (DESIGN 6.3 rule B).
	storage.SetAlbumCount(svc.AlbumCount)
	if err := g.Deliver(svc.Registration()); err != nil {
		return err
	}
	g.Source(svc.Source())
	for _, l := range []struct {
		name string
		fn   func(stop wait.Deadline)
	}{
		{"scan-periodic", svc.RunPeriodic},
		{"scan-watcher", svc.RunWatcher},
		{"initial-scan-retry", svc.RunInitialRetry},
	} {
		if err := g.Loop(l.name, l.fn); err != nil {
			return err
		}
	}
	reads := ops.NewReads(ops.ReadsConfig{Catalog: ops.NewReadCatalog()})
	g.Register(func(api *httpapi.API) { scanhttp.Register(api, reads, svc) })
	return nil
}

// scanConfig is the operations' configuration of one generation: the
// generation's own parts, the Stamper of its Coordinator included, so the
// walk's and the hash pass's handles carry the sequence their row's read was
// stamped with (DESIGN 11, amendment 530).
func scanConfig(g *Gen, storage *storageops.Service, records *sidecarops.Service) ops.Config {
	return ops.Config{
		Reader: g.Catalog.Reader, Catalog: ops.NewCatalog(g.Catalog.Reader, g.Foreground, g.Background),
		Scan: g.ScanFS, Sidecars: g.FS.Sidecars, Stamper: g.Coordinator.Stamper(), Clock: g.Clock,
		Settle:   time.Duration(g.Config.RepositoryScan.SettleSeconds) * time.Second,
		Interval: time.Duration(g.Config.RepositoryScan.IntervalSeconds) * time.Second,
		Changed:  g.Foreground.Changed(), Admission: g.Governor, Log: g.Logs.Named("scan"),
		Watch:  ops.StartWatch,
		Go:     func(name string, f func(stop wait.Deadline)) { g.Group.Go(name, f) },
		Studio: studioRecovery(storage, records, true),
	}
}
