package app

import (
	browsehttp "lumilio.dev/server/internal/browse/http"
	"lumilio.dev/server/internal/browse/ops"
	"lumilio.dev/server/internal/httpapi"
)

// The browse unit (manifest batch 20) registers the sixteen operations of the
// gallery and the library statistics through huma (amendment 483). It owns no
// table, so it registers no schema; it owns no delivery, loop or startup step:
// every operation is Read and reads the generation's catalog through the
// request's own reader (DESIGN 9.3), and its statements read the tables of the
// units built before it. The service holds no writer, so it is the read value
// of its http package; it is provided for search-svc's semantic registration.
func init() {
	Register(Wiring{Unit: "browse", Batch: 20, Wire: wireBrowse})
}

func wireBrowse(g *Gen) error {
	svc := ops.New(ops.Config{Catalog: ops.NewCatalog()})
	if err := Provide(g, svc); err != nil {
		return err
	}
	g.Register(func(api *httpapi.API) { browsehttp.Register(api, svc) })
	return nil
}
