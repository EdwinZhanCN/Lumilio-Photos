package app

import (
	"net/http"

	"lumilio.dev/server/internal/httpapi"
)

// ProductName is what the identity probe calls this server. A client refuses
// a server that answers another name or none.
const ProductName = "lumilio-photos"

// ServerIdentity says what a server is and which clients it can serve.
type ServerIdentity struct {
	Product                         string `json:"product" enum:"lumilio-photos" doc:"Always lumilio-photos. A server that answers another name or none is not a Lumilio Photos server."`
	ProductVersion                  string `json:"product_version" example:"26.1.0" doc:"Release of the server, for display. Compatibility is decided by the contract versions only."`
	ContractVersion                 string `json:"contract_version" example:"1.0" pattern:"^[0-9]+\\.[0-9]+$" doc:"Version of this API as major.minor, the info.version of the OpenAPI document."`
	OldestCompatibleContractVersion string `json:"oldest_compatible_contract_version" example:"1.0" pattern:"^[0-9]+\\.[0-9]+$" doc:"Oldest contract version whose clients this server still serves."`
}

type identityOutput struct{ Body ServerIdentity }

// registerIdentity registers the probe a native client calls before sign-in,
// on every connect and reconnect. Its path carries no API version, so a client
// of any contract version finds it. Its gate is gates.tsv's, Open: it answers
// before setup and without a session.
func (g *Gen) registerIdentity(api *httpapi.API) {
	httpapi.Register(api, httpapi.Operation{
		Method:      http.MethodGet,
		Path:        "/api/server",
		Summary:     "Identify the server",
		Description: "Report the product, its version and the API contract versions the server can serve. A client calls it before signing in to decide whether it can work with this server. The path is the same in every contract version.",
		Tags:        []string{"Server"},
		Success:     "Server identity",
		Access:      httpapi.Read,
	}, func(*httpapi.Call, *struct{}) (*identityOutput, error) {
		return &identityOutput{Body: ServerIdentity{
			Product:                         ProductName,
			ProductVersion:                  g.Version,
			ContractVersion:                 httpapi.ContractVersion,
			OldestCompatibleContractVersion: httpapi.OldestCompatibleContractVersion,
		}}, nil
	})
}
