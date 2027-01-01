package app

import (
	duplicateops "lumilio.dev/server/internal/duplicate/ops"
	"lumilio.dev/server/internal/httpapi"
	"lumilio.dev/server/internal/kernel/id"
	"lumilio.dev/server/internal/kernel/wait"
	scanops "lumilio.dev/server/internal/scan/ops"
	storageops "lumilio.dev/server/internal/storage/ops"
	trashhttp "lumilio.dev/server/internal/trash/http"
	"lumilio.dev/server/internal/trash/ops"
)

// The trash service unit (manifest batch 26) wires the Repository trash: the
// Delete and Restore of a selection of Assets, the purges, the rebuild of an
// inherited Trash and the maintenance pass. Its schema is registered by
// trash-core (schema_trash.go). It adds, by slot (slots run in ascending value,
// never by batch; amendment 453):
//
//	5.1  trash-recover      the trash journals, then the restore journals, left
//	                        running by a dead process are settled from the disk
//	8    loops              trash-maintenance (hourly; recovery, the trash
//	                        rebuild and the Studio records, expiry)
//
// and the fence of DESIGN 8.3: `Quiesce` refuses every later trash claim and
// waits until no trash action of the generation runs.
//
// Two earlier units hold a seam this wiring fills, once, before any route, loop
// or step (8.2): the Delete of a duplicate merge (`RegisterDeleter`, INV-36,
// amendment 473) and the trash adoption of the early recovery pass of a complete
// scan (`RegisterAdoption`, amendment 476). Either error ends the generation
// before step 2.
func init() {
	Register(Wiring{Unit: "trash-svc", Batch: 26, Wire: wireTrash})
}

func wireTrash(g *Gen) error {
	storage, err := Provided[*storageops.Service](g)
	if err != nil {
		return err
	}
	dup, err := Provided[*duplicateops.Service](g)
	if err != nil {
		return err
	}
	scan, err := Provided[*scanops.Service](g)
	if err != nil {
		return err
	}
	days := g.Config.RepositoryTrash.RetentionDays
	svc := ops.New(ops.Config{
		Catalog: ops.NewCatalog(g.Catalog.Reader, g.Foreground, g.Background), Reader: g.Catalog.Reader,
		Trash: g.FS.Trash, Scan: g.ScanFS, Reads: g.Reads, Stamper: g.Coordinator.Stamper(),
		Clock: g.Clock, IDs: g.IDs, RetentionDays: days,
		Studio: func(dl wait.Deadline, rid id.ID) error { _, err := storage.ReassociateStudio(dl, rid); return err },
		Log:    g.Logs.Named("trash"),
	})
	if err := dup.RegisterDeleter(svc.Deleter()); err != nil {
		return err
	}
	if err := scan.RegisterAdoption(svc.Adoption); err != nil {
		return err
	}
	if err := g.Step(StepTrash, "trash-recover", svc.Recover); err != nil {
		return err
	}
	if err := g.Loop("trash-maintenance", svc.RunMaintenance); err != nil {
		return err
	}
	g.Quiescer("trash", svc.Quiesce)
	reads := ops.NewReads(ops.ReadsConfig{Catalog: ops.NewReadCatalog(), RetentionDays: days})
	g.Register(func(api *httpapi.API) { trashhttp.Register(api, reads, svc) })
	return nil
}
