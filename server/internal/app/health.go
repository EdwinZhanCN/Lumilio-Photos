package app

import (
	"errors"
	"net/http"

	"lumilio.dev/server/internal/httpapi"
	"lumilio.dev/server/internal/kernel/problem"
)

// HealthResponse reports a serving process and its product version (legacy:
// server/internal/api/system/health.go:13-17).
type HealthResponse struct {
	Status  string `json:"status" example:"ok"`
	Version string `json:"version" example:"26.1.0"`
}

// ProbeResponse is the answer of a liveness or readiness probe (legacy:
// server/internal/api/system/health.go:19-22).
type ProbeResponse struct {
	Status string `json:"status" example:"ok"`
}

// healthOutput and probeOutput are the old outputs (legacy:
// server/internal/api/system/health.go:24-26).
type healthOutput struct{ Body HealthResponse }

type probeOutput struct{ Body ProbeResponse }

// registerHealth registers the three health operations, the operations of
// internal/app itself: only the generation knows readiness (DESIGN 9.1,
// amendments 173 and 483). Their gate is gates.tsv's, Open, so they answer
// before setup and without a session (legacy:
// server/internal/api/system/health.go:28-61).
func (g *Gen) registerHealth(api *httpapi.API) {
	httpapi.Register(api, httpapi.Operation{
		Method:      http.MethodGet,
		Path:        "/api/v1/health",
		Summary:     "Health check",
		Description: "Report that the server is serving, with its product version.",
		Tags:        []string{"Health"},
		Success:     "Server is healthy",
		Access:      httpapi.Read,
	}, func(*httpapi.Call, *struct{}) (*healthOutput, error) {
		return &healthOutput{Body: HealthResponse{Status: "ok", Version: g.Version}}, nil
	})
	httpapi.Register(api, httpapi.Operation{
		Method:      http.MethodGet,
		Path:        "/api/v1/health/live",
		Summary:     "Liveness probe",
		Description: "Report that the process is serving HTTP. The origin policy does not apply, so a probe may use any Host.",
		Tags:        []string{"Health"},
		Success:     "Server is live",
		Access:      httpapi.Read,
	}, func(*httpapi.Call, *struct{}) (*probeOutput, error) {
		return &probeOutput{Body: ProbeResponse{Status: "ok"}}, nil
	})
	httpapi.Register(api, httpapi.Operation{
		Method:      http.MethodGet,
		Path:        "/api/v1/health/ready",
		Summary:     "Readiness probe",
		Description: "Report that the server accepts requests. The origin policy does not apply, so a probe may use any Host.",
		Tags:        []string{"Health"},
		Success:     "Server is ready",
		Access:      httpapi.Read,
	}, func(*httpapi.Call, *struct{}) (*probeOutput, error) {
		// Ready only after step 9 and until shutdown begins.
		// TODO(port): the old probe always answered ok; the 503 answer
		// before readiness is this design's (8.2) and unrecorded.
		if !g.ready.Load() {
			return nil, problem.Refuse(problem.AboutServiceUnavailable, errors.New("the server is not ready"))
		}
		return &probeOutput{Body: ProbeResponse{Status: "ok"}}, nil
	})
}
