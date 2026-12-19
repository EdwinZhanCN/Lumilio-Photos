package app

import (
	"lumilio.dev/server/internal/httpapi"
	speciesroutes "lumilio.dev/server/internal/species/http"
	speciesops "lumilio.dev/server/internal/species/ops"
	speciesstore "lumilio.dev/server/internal/species/store"
)

// The species unit (manifest batch 18) registers its schema (amendment 437:
// the manifest lists no schema file for it, so the wiring registers it) and
// the one route of the tag species, the reference lookup. The predictions
// table is written by the later units that compose its store functions
// (pipeline-svc, album); the lookup holds no state, so the wiring adds no slot
// and provides no service.
func init() {
	RegisterSchema(18, "species", speciesstore.Schema)
	Register(Wiring{Unit: "species", Batch: 18, Wire: wireSpecies})
}

func wireSpecies(g *Gen) error {
	svc := speciesops.New("", nil)
	g.Register(func(api *httpapi.API) { speciesroutes.Register(api, svc) })
	return nil
}
