package app

import (
	"lumilio.dev/server/internal/httpapi"
	"lumilio.dev/server/internal/kernel/wait"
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
	external, err := serveExternalNodes(g)
	if err != nil {
		return err
	}
	d, err := lumenops.New(lumenops.Config{Lumen: g.Config.Lumen, ExternalURL: external, Clock: g.Clock, Log: g.Logs.Named("lumen")})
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

// serveExternalNodes prepares for the Lumi nodes of a host that does the mDNS:
// its route on the host interface, and the listener the SDK reads them from,
// whose URL it returns. It is empty when the server does its own, or the
// manifest wants none.
func serveExternalNodes(g *Gen) (string, error) {
	l := g.Config.Lumen
	if !g.externalMDNS || !l.DiscoveryEnabled || !l.DiscoveryMDNSEnabled {
		return "", nil
	}
	if l.DiscoveryHubURL != "" {
		// The SDK takes changing nodes from one place.
		g.Logs.Named("lumen").Warn("lumen.discovery_hub_url is not used: the host does the mDNS")
	}
	nodes := lumenops.NewExternal(l.DeploymentID, g.Clock, g.Logs.Named("lumen"))
	t, err := httpapi.StartTransport(g.Group, "127.0.0.1:0", nodes, g.Clock)
	if err != nil {
		return "", err
	}
	g.Closer("lumi-nodes", func(dl wait.Deadline) error {
		nodes.Close()
		return t.Shutdown(dl)
	})
	g.RegisterHost(lumenhttp.HostRoutes(nodes)...)
	return "http://" + t.Addr().String(), nil
}
