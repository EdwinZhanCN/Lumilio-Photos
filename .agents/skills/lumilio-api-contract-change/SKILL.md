---
name: lumilio-api-contract-change
description: Use when changing any server DTO, Huma operation, endpoint,
  or SQL schema/query in Lumilio Photos, or when a frontend response type
  looks wrong or forces a cast — regenerates OpenAPI, frontend types, and
  docs together so the contract never drifts.
---

# Change An API Contract

OpenAPI is the source of truth for HTTP contracts. The generated artifacts —
`server/docs` (OpenAPI), `web/src/lib/http-commons/schema.d.ts` (frontend
types), and `site/docs/public/redoc-static.html` — are never hand-edited.
`task verify:generated` regenerates them in CI and fails on drift. Contracts:
the `server/internal/api/problem` and `server/internal/api/httpx` package docs,
and “Server contract” in [web/ARCHITECTURE.md](../../../web/ARCHITECTURE.md).

## Procedure

1. Change the backend first: the request and response types in the owning
   transport package under `server/internal/api` (their Go types are the
   contract), the operation's registration, and behavior together. Do not add
   frontend work against a stale type.
   - An operation is `httpx.Register(api, httpx.Operation{…}, handler)`: the
     route's full path in `{param}` form, `Summary`, `Description`, `Tags`,
     the success `Status`/`Success`, its `Problems` (status and when), and
     its `Guards` in the order they run (`Auth` documents `BearerAuth`). Add
     a new route to `internal/api/operations_test.go`.
   - Validation is schema tags Huma enforces before the handler runs:
     `minLength:"1"` (not `binding:"required"`), `minimum`/`maximum`, `enum`,
     `default`, `format`, `example`. A field without `omitempty` is required;
     add `required:"false"` where its absence is accepted. Gin `binding` tags
     do not run.
2. SQL schema or queries changed? `task server:sqlc` (generated repo layer
   lives under `server/internal/catalog/repo`). Until the `v26.1.0-rc.1` tag the
   catalog baseline `server/migrations/000001_storage_baseline.up.sql` is
   edited in place. From the tag on it and every released step are frozen: a
   schema change is a new forward step in `server/migrations/steps/` plus a
   `SchemaVersion` bump, following `server/migrations/steps/README.md`.
3. From the repository root: `task dto`. It runs `server:openapi`
   (`tools/openapi export`: every operation registered with no dependencies,
   the document Huma serves written to `server/docs/swagger.yaml` and
   `swagger.json`), `web:openapi-types`, and `site:openapi-docs`. A schema
   is named after its Go type without the package (`assetquery.AssetDTO` is
   `AssetDTO`), so moving a type is not an API change; two types of one name
   fail the export, rename one in Go. Huma omits a schema no operation
   references.
   `go -C server run ./tools/openapi diff --base origin/dev` lists every
   contract change against the base field by field (exit 1 when there is
   one); put its output in the PR body. A running Server serves the same
   document at `/api/openapi.json` (`.yaml`) and Swagger UI at `/api/docs`.
4. Inspect `git diff web/src/lib/http-commons/schema.d.ts` and confirm the
   endpoint exposes the expected fields. `data?: Record<string, never>` or
   `data?: unknown` on a payload-returning endpoint means the backend
   operation or DTO is broken — fix it and regenerate before any frontend
   work.
5. Frontend consumes through `$api` from `src/lib/http-commons/queryClient.ts`
   (`useQuery` / `useInfiniteQuery` / `useMutation`) with generated types.
   Do not create ad-hoc request/response types when an endpoint exists in
   OpenAPI. Do not post-edit `schema.d.ts`.
6. Verify per [lumilio-select-checks](../lumilio-select-checks/SKILL.md):
   `task server:test` and `task web:test` at minimum for a contract change.

Config profile or schema comments? `task config:examples`, never hand-edit
`server/config/examples/` or `server/config/schema/lumilio-server.schema.json`.

## The cast triage

An `as` cast on an API response is a red flag, never a fix. When a response
type looks wrong:

1. Check the operation's response type — does it declare the fields?
2. If the DTO is correct but `schema.d.ts` is stale or untyped, the generated
   contract is broken: fix backend DTO/operation/codegen and rerun `task dto`.
3. Only then read the now-typed field.

Never add frontend compatibility shims, endpoint-local casts, or hand-written
response types around stale DTO output. Runtime guards are allowed only as
defensive checks after the generated contract is correct; they are not a
substitute for fixing OpenAPI.

A stale `task dto` once surfaced `camera_models` as untyped; a frontend cast
guessed `cameras` and silently broke the camera mention feature.
