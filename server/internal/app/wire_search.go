package app

import (
	browseops "lumilio.dev/server/internal/browse/ops"
	"lumilio.dev/server/internal/httpapi"
	lumenops "lumilio.dev/server/internal/lumen/ops"
	searchhttp "lumilio.dev/server/internal/search/http"
	"lumilio.dev/server/internal/search/ops"
	settingsops "lumilio.dev/server/internal/settings/ops"
)

// The search service unit (manifest batch 27) wires the two projections it
// owns (the groups ocr and asset_reindex of rebuild_projection_batch, each on
// the projection budget; DESIGN 7.4, sweep 437), their deriver sources and the
// OCR pass's repair; the OCR text index, opened (and rebuilt when it has to be)
// in its step 7.2 entry and closed at shutdown (amendments 006, 453); the
// vector-index loop, which trains and rebuilds the semantic vector index; the
// semantic list of the gallery, registered once on the browse service
// (amendment 465); and the five operations of indexing and search, through
// huma (amendment 483). Its schema is registered by search-core
// (schema_search.go). The inference client and the ML switches are what the
// earlier wirings provided (amendments 454, 460).
//
// The read value of the Read routes is built from read-only sources only
// (DESIGN 9.3, amendment 468); the service holds the writers, the index and
// the inference client, and answers the rebuild and the two searches.
func init() {
	Register(Wiring{Unit: "search-svc", Batch: 27, Wire: wireSearch})
}

func wireSearch(g *Gen) error {
	settings, err := Provided[*settingsops.Service](g)
	if err != nil {
		return err
	}
	nodes, err := Provided[lumenops.Client](g)
	if err != nil {
		return err
	}
	gallery, err := Provided[*browseops.Service](g)
	if err != nil {
		return err
	}
	svc := ops.New(ops.Config{
		Catalog:     ops.NewCatalog(g.Catalog.Reader, g.Foreground, g.Background),
		Reader:      g.Catalog.Reader,
		Settings:    settings,
		Lumen:       nodes,
		Index:       &ops.Index{},
		IndexPath:   ops.IndexPath(g.Config.Database.Path),
		PostRestore: g.PostRestore,
		Clock:       g.Clock,
		Log:         g.Logs.Named("search"),
	})
	// Provided for agent-svc's search seams (amendment 551).
	if err := Provide(g, svc); err != nil {
		return err
	}
	for _, r := range svc.Registrations() {
		if err := g.Deliver(r); err != nil {
			return err
		}
	}
	for _, s := range svc.Sources() {
		g.Source(s)
	}
	for _, r := range svc.Repairs() {
		g.Repair(r)
	}
	if err := g.Step(StepStores, "search-stores", svc.OpenStores); err != nil {
		return err
	}
	g.Closer("ocr-index", svc.CloseStores)
	if err := g.Loop("vector-index", svc.RunVectorIndex); err != nil {
		return err
	}
	if err := gallery.RegisterSemantic(svc); err != nil {
		return err
	}
	reads := ops.NewReads(ops.ReadsConfig{Catalog: ops.NewReadCatalog(), Log: g.Logs.Named("search")})
	g.Register(func(api *httpapi.API) { searchhttp.Register(api, reads, svc) })
	return nil
}
