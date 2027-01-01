package app

import (
	"lumilio.dev/server/internal/httpapi"
	lumenops "lumilio.dev/server/internal/lumen/ops"
	meaninghttp "lumilio.dev/server/internal/meaning/http"
	"lumilio.dev/server/internal/meaning/ops"
	meaningstore "lumilio.dev/server/internal/meaning/store"
)

// The meaning unit registers its schema, the loop that keeps the map of meaning
// of each owner, and the map's routes. Its reads join the tables of search,
// people, place, album and species, so it comes after them.
func init() {
	RegisterSchema(31, "meaning", meaningstore.Schema)
	Register(Wiring{Unit: "meaning", Batch: 31, Wire: wireMeaning})
}

func wireMeaning(g *Gen) error {
	nodes, err := Provided[lumenops.Client](g)
	if err != nil {
		return err
	}
	svc := ops.New(ops.Config{
		Lumen:   nodes,
		Catalog: ops.NewCatalog(g.Catalog.Reader, g.Foreground, g.Background),
		Clock:   g.Clock,
		IDs:     g.IDs,
		Log:     g.Logs.Named("meaning"),
	})
	if err := g.Loop("meaning-maps", svc.Run); err != nil {
		return err
	}
	g.Register(func(api *httpapi.API) { meaninghttp.Register(api, ops.Reads{}, svc) })
	return nil
}
