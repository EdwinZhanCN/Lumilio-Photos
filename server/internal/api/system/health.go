package system

import (
	"context"
	"net/http"

	"server/internal/api/httpx"
	"server/internal/foundation/version"

	"github.com/danielgtaylor/huma/v2"
)

// HealthResponse reports a serving process and its product version.
type HealthResponse struct {
	Status  string `json:"status" example:"ok"`
	Version string `json:"version" example:"26.1.0"`
}

// ProbeResponse is the answer of a liveness or readiness probe.
type ProbeResponse struct {
	Status string `json:"status" example:"ok"`
}

type healthOutput struct{ Body HealthResponse }

type probeOutput struct{ Body ProbeResponse }

// registerHealth adds the health probes. They run in front of every guard:
// the process answers them before setup and without a session.
func registerHealth(api huma.API) {
	httpx.Register(api, httpx.Operation{
		Method:      http.MethodGet,
		Path:        "/api/v1/health",
		Summary:     "Health check",
		Description: "Report that the server is serving, with its product version.",
		Tags:        []string{"Health"},
		Success:     "Server is healthy",
	}, func(context.Context, *struct{}) (*healthOutput, error) {
		return &healthOutput{Body: HealthResponse{Status: "ok", Version: version.Version}}, nil
	})
	httpx.Register(api, httpx.Operation{
		Method:      http.MethodGet,
		Path:        "/api/v1/health/live",
		Summary:     "Liveness probe",
		Description: "Report that the process is serving HTTP. The origin policy does not apply, so a probe may use any Host.",
		Tags:        []string{"Health"},
		Success:     "Server is live",
	}, func(context.Context, *struct{}) (*probeOutput, error) {
		return &probeOutput{Body: ProbeResponse{Status: "ok"}}, nil
	})
	httpx.Register(api, httpx.Operation{
		Method:      http.MethodGet,
		Path:        "/api/v1/health/ready",
		Summary:     "Readiness probe",
		Description: "Report that the server accepts requests. The origin policy does not apply, so a probe may use any Host.",
		Tags:        []string{"Health"},
		Success:     "Server is ready",
	}, func(context.Context, *struct{}) (*probeOutput, error) {
		return &probeOutput{Body: ProbeResponse{Status: "ok"}}, nil
	})
}
