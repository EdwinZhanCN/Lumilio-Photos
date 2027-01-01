// Package http is the HTTP edge of the tailnet unit: GET
// /api/v1/settings/tailscale, where the server's Tailscale node stands. The
// switch itself is in the system settings.
package http

import (
	nethttp "net/http"

	"lumilio.dev/server/internal/httpapi"
	"lumilio.dev/server/internal/tailnet"
	"lumilio.dev/server/internal/tailnet/ops"
)

// Reads is what the operation asks: *ops.Service in production.
type Reads interface{ Status() tailnet.Status }

var _ Reads = (*ops.Service)(nil)

// TailscaleStatusDTO is the contract's TailscaleStatusDTO.
type TailscaleStatusDTO struct {
	State     string `json:"state" enum:"off,starting,needs_sign_in,needs_approval,needs_https,on,failed" example:"on" doc:"What is left before the server answers at its tailnet address."`
	SignInURL string `json:"sign_in_url,omitempty" doc:"Where to add the server to a tailnet, with needs_sign_in."`
	URL       string `json:"url,omitempty" example:"https://lumilio.example.ts.net" doc:"The server's tailnet address, with on."`
}

// TailscaleStatusOutput is the status.
type TailscaleStatusOutput struct{ Body TailscaleStatusDTO }

// Register adds the operation to api.
func Register(api *httpapi.API, reads Reads) {
	httpapi.Register(api, httpapi.Operation{
		Method:      nethttp.MethodGet,
		Path:        "/api/v1/settings/tailscale",
		Summary:     "Get Tailscale status",
		Description: "Return where the server's own Tailscale node stands. PATCH /api/v1/settings/system turns it on and off.",
		Tags:        []string{"settings"},
		Access:      httpapi.Read,
		Success:     "Tailscale status retrieved successfully",
		Problems:    []httpapi.Problem{{Status: nethttp.StatusUnauthorized, Description: "Unauthorized"}},
	}, func(*httpapi.Call, *struct{}) (*TailscaleStatusOutput, error) {
		return &TailscaleStatusOutput{Body: statusDTO(reads.Status())}, nil
	})
}

func statusDTO(s tailnet.Status) TailscaleStatusDTO {
	return TailscaleStatusDTO{State: string(s.State), SignInURL: s.SignInURL, URL: s.URL}
}
