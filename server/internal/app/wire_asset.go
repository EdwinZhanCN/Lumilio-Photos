package app

import (
	assethttp "lumilio.dev/server/internal/asset/http"
	"lumilio.dev/server/internal/asset/ops"
	"lumilio.dev/server/internal/httpapi"
)

// The asset service unit (manifest batch 23) registers the twelve per-Asset
// operations of the detail, the raw metadata, the user's facts, the type-specific
// document, the tags and the reprocess request, through huma (amendment 483). It owns no table (asset-core
// registers the schema), no delivery, loop or startup step: the reads run on
// the request's own reader and each change is one transaction on the
// foreground lane; the reprocess holds the Repository's processing activity
// under the generation's registry for as long as it runs (DESIGN 6.6).
func init() {
	Register(Wiring{Unit: "asset-svc", Batch: 23, Wire: wireAsset})
}

func wireAsset(g *Gen) error {
	reads := ops.NewReads(ops.ReadsConfig{Catalog: ops.NewReadCatalog()})
	svc := ops.New(assetConfig(g))
	g.Register(func(api *httpapi.API) { assethttp.Register(api, reads, svc) })
	return nil
}

// assetConfig is the write operations' configuration of one generation: the
// generation's own parts, the Stamper of its Coordinator included, so the
// reprocess's handle carries the sequence its places' read was stamped with
// (DESIGN 11, amendment 530).
func assetConfig(g *Gen) ops.Config {
	return ops.Config{
		Catalog:    ops.NewCatalog(g.Foreground),
		Reader:     g.Catalog.Reader,
		Clock:      g.Clock,
		IDs:        g.IDs,
		Reads:      g.Reads,
		Stamper:    g.Coordinator.Stamper(),
		Activities: g.Coordinator,
		Log:        g.Logs.Named("asset"),
	}
}
