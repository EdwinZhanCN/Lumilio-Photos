package app

import (
	"context"
	"net"
	"net/http"
	"path/filepath"

	"lumilio.dev/server/internal/httpapi"
	"lumilio.dev/server/internal/native/tailscale"
	settingsops "lumilio.dev/server/internal/settings/ops"
	"lumilio.dev/server/internal/statefs"
	"lumilio.dev/server/internal/tailnet"
	tailnethttp "lumilio.dev/server/internal/tailnet/http"
	tailnetops "lumilio.dev/server/internal/tailnet/ops"
)

// tailnetHostname is the name the server asks for in a tailnet; Tailscale adds
// a number when it is taken, and its admin console can change it.
const tailnetHostname = "lumilio"

// The tailnet unit serves the generation's handler on the administrator's
// tailnet while the switch in the system settings is on. Its node keeps its
// identity beside the catalog, so switching it off and on needs no new
// sign-in, and a backup does not carry it to another computer.
func init() {
	Register(Wiring{Unit: "tailnet", Batch: 32, Wire: wireTailnet})
}

func wireTailnet(g *Gen) error {
	settings, err := Provided[*settingsops.Service](g)
	if err != nil {
		return err
	}
	dir := filepath.Join(filepath.Dir(g.Config.Database.Path), "tailscale")
	svc := tailnetops.New(tailnetops.Config{
		Clock: g.Clock, Group: g.Group, Settings: settings,
		NewNode: func() (tailnetops.Node, error) {
			if err := statefs.PrivateDir(dir); err != nil {
				return nil, err
			}
			return tailnetNode{tailscale.New(dir, tailnetHostname)}, nil
		},
		Serve: func(l net.Listener, h http.Handler) tailnetops.Web {
			return httpapi.ServeListener(g.Group, l, httpapi.WithoutProxy(h), g.Clock)
		},
		Log: g.Logs.Named("tailscale"),
	})
	g.Front("tailnet", svc.Run)
	g.Register(func(api *httpapi.API) { tailnethttp.Register(api, svc) })
	return nil
}

// tailnetNode is the native node as the unit knows it.
type tailnetNode struct{ *tailscale.Node }

func (n tailnetNode) Status(ctx context.Context) (tailnet.Node, error) {
	s, err := n.Node.Status(ctx)
	return tailnet.Node(s), err
}
