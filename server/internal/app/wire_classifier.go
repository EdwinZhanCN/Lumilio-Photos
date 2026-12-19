package app

import (
	classifierhttp "lumilio.dev/server/internal/classifier/http"
	"lumilio.dev/server/internal/classifier/ops"
	classifierstore "lumilio.dev/server/internal/classifier/store"
	"lumilio.dev/server/internal/httpapi"
	lumenops "lumilio.dev/server/internal/lumen/ops"
	pipelineops "lumilio.dev/server/internal/pipeline/ops"
)

// The classifier unit (manifest batch 30) registers its schema (the manifest
// lists no schema file for it, so the wiring registers it, as species does;
// amendment 565 decision 1), the zero-shot classifier of the enrichment,
// registered once on the provided pipeline service before any step or
// delivery runs (RegisterClassifier, DESIGN 8.2, 12, amendment 462), the
// step 8 loop classifier-prototypes in every generation (it returns at once
// with lumen.discovery_enabled off, so the loops a generation starts do not
// depend on configuration; DESIGN 8.2 "The prototype build", amendment 565),
// and the one operation of the classifiers tag, through huma. The inference
// client is the one the lumen wiring provided (amendment 460). The service
// reads on the generation's reader and saves prototypes on the background
// writer; its one cell (the scored definitions and the background prototype)
// dies with the generation.
func init() {
	RegisterSchema(30, "classifier", classifierstore.Schema)
	Register(Wiring{Unit: "classifier", Batch: 30, Wire: wireClassifier})
}

func wireClassifier(g *Gen) error {
	nodes, err := Provided[lumenops.Client](g)
	if err != nil {
		return err
	}
	pipeline, err := Provided[*pipelineops.Service](g)
	if err != nil {
		return err
	}
	svc := ops.New(ops.Config{
		Enabled: g.Config.Lumen.DiscoveryEnabled,
		Catalog: ops.NewCatalog(g.Catalog.Reader, g.Background),
		Lumen:   nodes,
		Clock:   g.Clock,
		Log:     g.Logs.Named("classifier"),
	})
	if err := pipeline.RegisterClassifier(svc); err != nil {
		return err
	}
	if err := g.Loop("classifier-prototypes", svc.RunPrototypes); err != nil {
		return err
	}
	g.Register(func(api *httpapi.API) { classifierhttp.Register(api, svc) })
	return nil
}
