package app

import (
	"lumilio.dev/server/internal/httpapi"
	storageops "lumilio.dev/server/internal/storage/ops"
	uploadhttp "lumilio.dev/server/internal/upload/http"
	"lumilio.dev/server/internal/upload/ops"
)

// The upload service unit (manifest batch 22) registers the eight operations of the
// upload, the chunked sessions and the receipts of accepted uploads, the
// `ingest_asset` delivery that materializes a staging commit and the deriver
// source that asks for it (DESIGN 7.2, 7.3). Its schema is registered by
// upload-core (schema_upload.go). It registers no startup step (8.2 step 5: the
// pending ingest receipt re-drives a staging commit after step 8), and two of
// the loops of step 8: `upload-manifest-writer`, the one goroutine that writes
// the manifests of the sessions (amendment 111), and `upload-staging-sweep`,
// which ends idle sessions and sweeps orphaned staging (amendment 114).
//
// The read value of the Read routes is built here, from read-only sources only
// (DESIGN 9.3, amendment 468): the request's reader through the store seam and
// the sessions through their `ProgressOf` method value.
func init() {
	Register(Wiring{Unit: "upload-svc", Batch: 22, Wire: wireUpload})
}

func wireUpload(g *Gen) error {
	storage, err := Provided[*storageops.Service](g)
	if err != nil {
		return err
	}
	sessions := ops.NewSessions()
	svc := ops.New(uploadConfig(g, storage, sessions))
	reads := ops.NewReads(ops.ReadsConfig{Catalog: ops.NewReadCatalog(), Progress: sessions.ProgressOf, Clock: g.Clock})
	if err := g.Deliver(svc.IngestRegistration()); err != nil {
		return err
	}
	g.Source(svc.IngestSource())
	if err := g.Loop("upload-manifest-writer", svc.RunManifestWriter); err != nil {
		return err
	}
	if err := g.Loop("upload-staging-sweep", svc.RunStagingSweep); err != nil {
		return err
	}
	g.Register(func(api *httpapi.API) { uploadhttp.Register(api, reads, svc) })
	g.RegisterHost(hostActivity(g.Ledger.Snapshot, g.Coordinator.ActivityRunning, sessions.UsedSince, g.Clock))
	return nil
}

// uploadConfig is the operations' configuration of one generation: the
// generation's own parts, the Stamper of its Coordinator included, so a handle
// carries the sequence its row's read was stamped with (DESIGN 11, amendment
// 530).
func uploadConfig(g *Gen, storage *storageops.Service, sessions *ops.Sessions) ops.Config {
	return ops.Config{
		Reader: g.Catalog.Reader, Catalog: ops.NewCatalog(g.Catalog.Reader, g.Foreground, g.Background),
		Admit: storage.Admit, Stamper: g.Coordinator.Stamper(),
		Upload: g.FS.Upload, Scan: g.ScanFS, Reads: g.Reads, Sidecars: g.FS.Sidecars,
		Clock: g.Clock, IDs: g.IDs, Sessions: sessions, Admission: g.Governor,
		Log: g.Logs.Named("upload"),
	}
}
