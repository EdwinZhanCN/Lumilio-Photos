package app

import (
	"lumilio.dev/server/internal/httpapi"
	lumenhttp "lumilio.dev/server/internal/lumen/http"
	lumenops "lumilio.dev/server/internal/lumen/ops"
	settingsops "lumilio.dev/server/internal/settings/ops"
)

// The lumen unit (manifest batch 18) is the inference node integration. It has
// no table: the machine lumen-discovery-backend is memory, the SDK owns the
// per-source states, and ops.Discovery reads them. The wiring makes the
// client without waiting for a node (INV-74), hands it to the later wirings as
// a lumenops.Client (amendment 454), registers the `lumen-discovery` loop, which
// starts discovery and closes it at shutdown, and registers the two operations
// of the capabilities tag. The routes read the settings through the service the
// settings wiring provided.
func init() {
	Register(Wiring{Unit: "lumen", Batch: 18, Wire: wireLumen})
}

func wireLumen(g *Gen) error {
	settings, err := Provided[*settingsops.Service](g)
	if err != nil {
		return err
	}
	d, err := lumenops.New(lumenops.Config{Lumen: g.Config.Lumen, Clock: g.Clock, Log: g.Logs.Named("lumen")})
	if err != nil {
		return err
	}
	if err := Provide[lumenops.Client](g, d); err != nil {
		return err
	}
	if err := g.Loop("lumen-discovery", d.Run); err != nil {
		return err
	}
	g.Register(func(api *httpapi.API) { lumenhttp.Register(api, lumenhttp.Reads{Settings: settings, Runtime: d}) })
	return nil
}
