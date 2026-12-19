package app

import (
	"lumilio.dev/server/internal/httpapi"
	stackhttp "lumilio.dev/server/internal/stack/http"
	"lumilio.dev/server/internal/stack/ops"
	stackstore "lumilio.dev/server/internal/stack/store"
)

// The stack unit (manifest batch 12) registers its schema (amendment 437: the
// manifest lists no schema file for it, so the wiring registers it) and the
// five routes of presentation stacks and logical media items. It owns no
// delivery, loop or startup step: the stack stage of the asset pipeline calls
// stack/store from pipeline/compose (pipeline-svc), and the follower that
// dissolves a stack whose member was purged is a trigger of its schema. The
// operations are registered through huma (DESIGN 9.1, amendment 483).
func init() {
	RegisterSchema(12, "stack", stackstore.Schema)
	Register(Wiring{Unit: "stack", Batch: 12, Wire: wireStack})
}

func wireStack(g *Gen) error {
	svc := ops.New(ops.Config{
		Catalog: ops.NewCatalog(g.Catalog.Reader, g.Foreground),
		Reader:  g.Catalog.Reader,
	})
	// The read value is *ops.Service, a counted site of DESIGN 9.3 (U21): its
	// read methods move to an ops.Reads when that check converts the rows.
	g.Register(func(api *httpapi.API) { stackhttp.Register(api, svc, svc) })
	return nil
}
