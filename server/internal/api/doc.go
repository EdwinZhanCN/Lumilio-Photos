// Package api is the HTTP transport root. [NewRouter] builds the gin engine
// with the origin, CORS, logging, and recovery middleware, mounts the Huma
// operations of the transport packages ([RegisterOperations]: one package
// per capability, such as server/internal/api/system, over the shared layer
// [server/internal/api/httpx]) with their authentication, setup, and Agent
// guards ([RequireAppInitialized], [RequireLLMAgentEnabled], and
// [AuthGuards]); [RegisterSPA] serves the built Web application. Every API
// operation is a Huma operation, and Huma serves the live OpenAPI document
// and Swagger UI ([server/internal/api/httpx.OpenAPIPath],
// [server/internal/api/httpx.DocsPath]); only the SPA fallback remains a
// plain gin route.
//
// Responses are JSON or RFC 9457 Problems ([server/internal/api/httpx.Fail]
// for Huma operations, [WriteProblem] for the gin guards and recovery); the
// Problem catalog lives in [server/internal/api/problem]. Each transport
// package owns its request and response types. OpenAPI is generated from
// those Go types; [RegisterOperations] finishes it with the exact Problem
// schema of every error response, so the live document and the exported
// server/docs/swagger.yaml are one contract, the one the Web client is
// typed against.
package api
