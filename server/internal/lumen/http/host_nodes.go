package http

import (
	"errors"
	nethttp "net/http"

	"lumilio.dev/server/internal/httpapi"
	"lumilio.dev/server/internal/lumen"
	"lumilio.dev/server/internal/lumen/ops"
)

// HostNodes takes the Lumi nodes the host found; the production value is
// *ops.External.
type HostNodes interface {
	Replace(nodes []lumen.FoundNode)
}

var _ HostNodes = (*ops.External)(nil)

// hostNode is a service instance as the host's mDNS resolved it.
type hostNode struct {
	Name    string            `json:"name"`
	Address string            `json:"address"`
	Txt     map[string]string `json:"txt"`
}

type hostNodes struct {
	Nodes *[]hostNode `json:"nodes"`
}

// HostRoutes are the Lumi nodes on the host interface.
//
//	PUT /lumi/nodes   the nodes the host's mDNS finds now, all of them
//
// The set replaces the one before it. A host sends it again when it changes
// and now and then besides: a server that restarts itself after a restore
// begins with none.
func HostRoutes(nodes HostNodes) []httpapi.HostRoute {
	return []httpapi.HostRoute{{
		Method: nethttp.MethodPut, Path: "/lumi/nodes",
		Handle: func(c *httpapi.Call) (any, error) {
			var in hostNodes
			if err := httpapi.DecodeHost(c, &in); err != nil {
				return nil, err
			}
			if in.Nodes == nil {
				return nil, httpapi.BadRequest(errors.New("nodes is missing"))
			}
			found := make([]lumen.FoundNode, 0, len(*in.Nodes))
			for _, n := range *in.Nodes {
				found = append(found, lumen.FoundNode(n))
			}
			nodes.Replace(found)
			return nil, nil
		},
	}}
}
