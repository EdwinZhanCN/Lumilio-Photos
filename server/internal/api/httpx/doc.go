// Package httpx is the shared Huma layer of the HTTP transport. Every
// operation under /api/v1 that a transport package (server/internal/api/<capability>)
// serves is registered through [Register] on the Huma API that [NewAPI]
// builds over the gin engine, so its request and response Go types are the
// OpenAPI contract.
//
// It owns what every operation shares:
//
//   - The Huma configuration ([Config]): no `$schema` field or `Link` header,
//     package-free schema names, closed object schemas, arrays that are
//     never `null` in the contract, and the live spec and Swagger UI served
//     at [OpenAPIPath] and [DocsPath].
//   - Guards ([Guard]): the ordered gin middleware (setup gate, optional or
//     required authentication, administrator, trusted session origin, Agent
//     availability) that runs in front of an operation. The `api` root
//     package supplies their gin implementations ([Middleware]); a transport
//     package names them and never imports gin.
//   - Problems ([Problem], [Fail]): an operation's error responses are
//     declared from status codes and documented as RFC 9457 Problems, and a
//     handler's error, or one Huma raises itself (a validation failure is the
//     about:blank 400, never Huma's 422), is answered through the closed
//     registry of [server/internal/api/problem] with the same occurrence
//     instance, request-log fields, and repository/busy mapping as
//     [server/internal/api.WriteProblem].
//   - The principal ([WithPrincipal], [Principal]): the authentication
//     middleware stores the signed-in user in the request context, and
//     handlers read it here instead of from gin.
//   - Body limits: an operation has no body size or read-time limit unless it
//     declares one, as before Huma.
//
// Only this package, the `api` root package, and server/app import gin or
// humagin (an Atlas rule), so moving to Huma's standard-library adapter later
// changes these three places.
package httpx
