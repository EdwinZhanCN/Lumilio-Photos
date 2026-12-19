# Lumilio Photos Server

The HTTP server behind Lumilio Photos: a single Go process that owns the photo, video and music library on disk, keeps
its catalog in SQLite, and serves the API and the web client.

- **Library on disk.** Originals live in Repositories, plain folders the server marks and manages. Metadata the user
  sets (ratings, likes, tags, trash, Studio edits) is also written next to the files, so a Repository can be adopted
  again by a fresh server.
- **Catalog.** One SQLite file holds everything else (users, albums, people, events, shares, settings, search and
  processing state). Background work runs in-process; there is no separate queue database.
- **Processing.** Thumbnails, web versions of video and audio, metadata, OCR, faces and semantic search run in the
  server, with heavy inference delegated to Lumen nodes found on the network.
- **API.** The HTTP API is described by `internal/httpapi/openapi.json`, which the router is built against and serves
  at `/api/openapi.json` (Swagger UI at `/api/docs`).

## Build

Requires Go 1.25, a C toolchain, and the development packages of libvips, libraw and SQLite.

```sh
CGO_ENABLED=1 go build -tags "sqlite_fts5 release" -o bin/lumilio-server ./cmd/lumilio-server
```

The `release` tag makes startup fail if any API operation has no handler; leave it out only while developing a new
route. At run time the server also needs `exiftool`, `ffmpeg` and `ffprobe` (paths set in the manifest's `[tools]`).

## Run

The server reads one TOML manifest and nothing else: no environment variables, no defaults, no file search.

```sh
# write a manifest from a profile: dev-vite, docker-http or docker-acme
bin/lumilio-server config init --profile dev-vite --state-dir ../state --storage-dir ../storage --output server.toml

bin/lumilio-server config validate --config server.toml
bin/lumilio-server --config server.toml
```

`dev-vite` listens on `127.0.0.1:6680` for the Vite development server, which proxies `/api` to it. On first start the
setup wizard (or `POST /api/v1/setup/...`) creates the administrator and the primary Repository.
`config healthcheck` probes a running server; `config upgrade` rewrites an older manifest.

## Layout

| Path | What it holds |
| --- | --- |
| `cmd/lumilio-server` | the entry point and the `config` subcommands |
| `internal/app` | startup, shutdown and the wiring of every service |
| `internal/httpapi` | the router, the API contract, authentication gates, request limits |
| `internal/<domain>` | one package per domain (asset, upload, scan, storage, trash, album, people, event, search, music, share, agent, ...), each with its `store` (SQLite), `ops` (behaviour) and `http` (handlers) |
| `internal/repofs`, `internal/statefs` | the only code that touches Repositories and the state directory |
| `internal/work` | in-process background work: derivation, scheduling, retries |
| `internal/native` | wrappers for libvips, libraw, exiftool, ffmpeg and the host filesystem |
| `internal/kernel` | shared building blocks: clock, deadlines, state tables, ids |
| `tools/sqlcgen` | the sqlc plugin that generates each store's `queries.sql.go` |

Every state machine in the server is a table of (state, event) to next state, declared next to the code that uses it
and checked cell by cell against `internal/kernel/table/tabletest/machines`.

## Test

```sh
CGO_ENABLED=1 go test -tags sqlite_fts5 ./...
CGO_ENABLED=1 go test -tags "sqlite_fts5 release" -run 'TestBindComplete|TestSpecIsTheContract' ./internal/app/
go vet ./...
```

Tests never sleep: time is a fake clock advanced by the test.

## Regenerate SQL code

Each store's queries live in `queries.sql` beside its `schema.sql`; the Go code is generated:

```sh
go build -o bin/sqlc-gen-lumilio ./tools/sqlcgen
CGO_ENABLED=1 go run github.com/sqlc-dev/sqlc/cmd/sqlc@v1.30.0 generate
```
