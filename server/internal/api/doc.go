// Package api is the HTTP transport root. [NewRouter] builds the gin engine
// with the origin, CORS, logging, and recovery middleware, mounts the Huma
// operations of the transport packages ([RegisterOperations]: one package
// per capability, such as server/internal/api/system, over the shared layer
// [server/internal/api/httpx]) with their authentication, setup, and Agent
// guards, and maps the routes not yet migrated to gin controller
// interfaces; [RegisterSPA] serves the built Web application.
//
// Responses are JSON or RFC 9457 Problems ([WriteProblem] for gin handlers,
// [server/internal/api/httpx.Fail] for Huma operations); the Problem
// catalog lives in [server/internal/api/problem]. The gin handlers live in
// [server/internal/api/handler] and their wire types in
// [server/internal/api/dto]. OpenAPI is generated from the transport
// packages' Go types and, until swag is deleted, the remaining handler
// annotations; it is the contract the Web client is typed against.
package api
