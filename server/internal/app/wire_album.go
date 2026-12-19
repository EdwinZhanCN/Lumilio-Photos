package app

import (
	albumhttp "lumilio.dev/server/internal/album/http"
	"lumilio.dev/server/internal/album/ops"
	albumstore "lumilio.dev/server/internal/album/store"
	"lumilio.dev/server/internal/httpapi"
	lumenops "lumilio.dev/server/internal/lumen/ops"
	settingsops "lumilio.dev/server/internal/settings/ops"
)

// The album unit (manifest batch 19) registers its schema (amendment 437: the
// manifest lists no schema file for it, so the wiring registers it) and the
// thirteen routes of albums, an Asset's albums and the administrator's user list
// that counts albums (amendment 456), registered through huma (amendment 483).
// The service is both the read value and the write value of its http package,
// a counted site of DESIGN 9.3 (U21). It owns no delivery, loop or startup step:
// the BioCLIP requests of a rebuild and of a photo joining a bio album are
// transactions of the request itself. The operations read the ML switches
// through the settings service and ask the inference client only whether a node
// offers BioCLIP; both are what the earlier wirings provided (amendments 454,
// 460).
func init() {
	RegisterSchema(19, "album", albumstore.Schema)
	Register(Wiring{Unit: "album", Batch: 19, Wire: wireAlbum})
}

func wireAlbum(g *Gen) error {
	settings, err := Provided[*settingsops.Service](g)
	if err != nil {
		return err
	}
	nodes, err := Provided[lumenops.Client](g)
	if err != nil {
		return err
	}
	svc := ops.New(ops.Config{
		Catalog:   ops.NewCatalog(g.Catalog.Reader, g.Foreground),
		Reader:    g.Catalog.Reader,
		ML:        settings,
		Inference: nodes,
		Log:       g.Logs.Named("album"),
	})
	g.Register(func(api *httpapi.API) { albumhttp.Register(api, svc, svc) })
	return nil
}
