package app

import (
	"lumilio.dev/server/internal/httpapi"
	"lumilio.dev/server/internal/storage"
	storagehttp "lumilio.dev/server/internal/storage/http"
	storageops "lumilio.dev/server/internal/storage/ops"
)

// The storage host actions (manifest batch 25) are more commands of the storage
// service: the native tasks the Web asks the Desktop to run on a folder it
// picks, and the Location reconnect and add they reach (amendments 479 to 481).
// The service is the one storage-svc provided; no schema is registered (the
// tables are storage-core's). It adds:
//
//	step 4  the recoverer of `reconnect_storage_location`, registered with the
//	        storage service so its recovery settles the row (DESIGN 8.2); the
//	        add of a Location is journaled as `create_storage_location`, which
//	        storage's own recovery settles
//	6       host-actions: a task left running goes back to pending, then the
//	        stale ones expire
//
// The Desktop is the process that started the server, when it gave a token
// (Gen.HasHost): then tasks can be created, and the Desktop runs them over the
// host interface. The read value of the Read routes is built from read-only
// sources (DESIGN 9.3, amendment 468).
func init() {
	Register(Wiring{Unit: "storage-host-actions", Batch: 25, Wire: wireStorageHostActions})
}

func wireStorageHostActions(g *Gen) error {
	svc, err := Provided[*storageops.Service](g)
	if err != nil {
		return err
	}
	hosts := storageops.NewHosts(svc, storageops.NewHostCatalog(g.Catalog.Reader, g.Foreground, g.Background), g.HasHost())
	reads := storageops.NewHostReads(storageops.HostReadsConfig{
		Catalog: storageops.NewHostReadCatalog(), Clock: g.Clock, Native: g.HasHost(),
	})
	svc.RegisterRecoverer(storage.KindReconnectStorage, hosts.RecoverLocationReconnect)
	if err := g.Step(StepSettle, "host-actions", hosts.Recover); err != nil {
		return err
	}
	g.RegisterHost(storagehttp.HostRoutes(hosts)...)
	g.Register(func(api *httpapi.API) { storagehttp.RegisterHostActions(api, reads, hosts) })
	return nil
}
