package app

import (
	"lumilio.dev/server/internal/httpapi"
	processinghttp "lumilio.dev/server/internal/processing/http"
	"lumilio.dev/server/internal/processing/ops"
)

// The processing unit (manifest batch 21) registers the four routes of the
// administrator's monitor, through huma (amendment 483). It owns no table, so it registers no schema; it
// owns no delivery, loop or startup step: the cards are read from the tables
// of the units built before it on the request's own reader and from the
// generation's ledger (DESIGN 7.2, 9.3), and the retry is one transaction on
// the foreground lane.
func init() {
	Register(Wiring{Unit: "processing", Batch: 21, Wire: wireProcessing})
}

func wireProcessing(g *Gen) error {
	reads := ops.NewReads(ops.ReadsConfig{Catalog: ops.NewReadCatalog(), Ledger: g.Ledger.Snapshot, Clock: g.Clock})
	svc := ops.New(ops.Config{Catalog: ops.NewCatalog(g.Foreground)})
	g.Register(func(api *httpapi.API) { processinghttp.Register(api, reads, svc) })
	return nil
}
