package app

import (
	duplicatehttp "lumilio.dev/server/internal/duplicate/http"
	"lumilio.dev/server/internal/duplicate/ops"
	duplicatestore "lumilio.dev/server/internal/duplicate/store"
	"lumilio.dev/server/internal/httpapi"
)

// The duplicate unit (manifest batch 23) registers its schema (amendment 437:
// the manifest lists no schema file for it, so the wiring registers it) and the
// seven operations of duplicate groups, through huma (amendment 483): the
// summary, the list, one group, the detection, and the merge, its undo and the
// dismissal of a group. It owns no delivery, loop
// or startup step: a detection is a request, and a group that is left pending
// by a restart stays pending (`duplicate-group` x restart).
//
// The read value of the Read operations is built here from read-only sources only
// (DESIGN 9.3, amendment 468): the store seam over the request's reader.
//
// A merge moves the duplicates' files to the trash first (INV-36), and the
// trash is built after this unit (trash-svc, batch 26). The service is handed to
// the later wirings with Provide, and trash-svc's wiring registers it with
// (*ops.Service).RegisterTrash (8.2, amendment 473); until it does, a merge answers the internal error
// the old server gave when it was built without the repository trash.
func init() {
	RegisterSchema(23, "duplicate", duplicatestore.Schema)
	Register(Wiring{Unit: "duplicate", Batch: 23, Wire: wireDuplicate})
}

func wireDuplicate(g *Gen) error {
	svc := ops.New(ops.Config{Catalog: ops.NewCatalog(g.Foreground), Reader: g.Catalog.Reader, Clock: g.Clock})
	reads := ops.NewReads(ops.ReadsConfig{Catalog: ops.NewReadCatalog()})
	if err := Provide(g, svc); err != nil {
		return err
	}
	g.Register(func(api *httpapi.API) { duplicatehttp.Register(api, reads, svc) })
	return nil
}
