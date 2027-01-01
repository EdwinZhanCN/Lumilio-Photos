# Lumilio Photos Server

The HTTP server behind Lumilio Photos: a single Go process that owns the photo, video and music library on disk, keeps
its catalog in SQLite, and serves the API and the web client.

- **Library on disk.** Originals live in Repositories, plain folders the server marks and manages. Metadata the user
  sets (ratings, likes, tags, trash, Studio edits) is also written next to the files, so a Repository can be adopted
  again by a fresh server.
- **Catalog.** One SQLite file holds everything else (users, albums, people, events, shares, settings, search and
  processing state). Background work runs in-process; there is no separate queue database. Semantic search runs on
  [SQLite Vec1](https://sqlite.org/vec1), vendored in `internal/catalog/vec1ext` and linked into the binary: an exact
  index below 5 000 vectors, a trained ANN index above.
- **Processing.** Thumbnails, web versions of video and audio, metadata, OCR, faces and semantic search run in the
  server, with heavy inference delegated to Lumi nodes found on the network.
- **API.** The HTTP API is described by `internal/httpapi/openapi.json`, which the router is built against and serves
  at `/api/openapi.json` (Swagger UI at `/api/docs`).

## Build

Requires Go 1.25, a C toolchain, and the development packages of libvips, libraw and SQLite.

The binary embeds the web client (`internal/webui`, `go:embed`). Copy the client's static web bundle into
`internal/webui/dist/` before building; a build without one serves the API only, and every other GET answers 404.

```sh
# from the repository root
(cd client && nsh package --target web)
cp -R "client/.nsh/out/Lumilio Photos/." server/internal/webui/dist/

cd server
CGO_ENABLED=1 go build -tags "sqlite_fts5 release" -o bin/lumilio-server ./cmd/lumilio-server
```

The repository keeps only `internal/webui/dist/.gitkeep`; the copied bundle is ignored. The `release` tag makes startup
fail if any API operation has no handler; leave it out only while developing a new route. At run time the server also
needs `exiftool`, `ffmpeg` and `ffprobe` (paths set in the manifest's `[tools]`).

## Run

The server reads one TOML manifest and nothing else: no environment variables, no defaults, no file search.

```sh
# write a manifest from a profile: dev, desktop-local, desktop-lan-http, docker-http or docker-caddy
bin/lumilio-server config init --profile dev --state-dir ../state --storage-dir ../storage --output server.toml

bin/lumilio-server config validate --config server.toml
bin/lumilio-server --config server.toml
```

`dev` listens on `127.0.0.1:6680`; `task dev` puts the client's development server and this API on one origin
(`tools/devproxy`, `http://localhost:6657`). On first start the
setup wizard (or `POST /api/v1/setup/...`) creates the administrator and the primary Repository.
`config healthcheck` probes a running server. A manifest of another `schema_version` is refused; write a new one with
`config init`.

With `--exit-on-stdin-close` the server also shuts down, as on a termination signal, when its standard input closes. A
process that starts the server holds that pipe open, so the server never outlives it, even when it is killed.

With `--host-token-stdin` the server reads a token from the first line of its standard input, before anything else, and
serves the host interface: routes under `/internal/v1`, outside the API contract, that answer only a request from this
computer with that token (`Authorization: Bearer`). It is how the desktop app, which makes a new token at every start,
runs the storage tasks that need a folder picked on this computer, and asks whether the server works
(`GET /internal/v1/activity`) to keep the computer awake meanwhile. Without the flag those routes do not exist and no
such task can be created.

With `--mdns=external` as well, that process does the mDNS and the server does none: it reports the Lumi nodes it finds
with `PUT /internal/v1/lumi/nodes`, the whole set each time (`{"nodes":[{"name","address","txt"}]}`), and now and then again, because a server that
restarts itself after a restore begins with none. Whether the
server looks for nodes at all is still the manifest's (`lumen.discovery_enabled`, `lumen.discovery_mdns_enabled`).

On Linux, a server that listens beyond loopback announces itself on the local network as `_lumilio._tcp` (mDNS, IPv4), so
an app finds it without an address. It does so on interfaces with hardware behind them, a bridge, bond or VLAN over one
included, and never on a container's bridge or a VPN. In a container this needs the host's network, as `deploy/` sets it.

A written manifest starts with a `#:schema` line naming the manifest's JSON Schema, so a TOML editor (Taplo, Even Better
TOML) completes and checks its keys. The schema is `config.JSONSchema` (`internal/config/schema.go`, which also holds
each key's description); `task server:config:schema` writes it to `site/docs/public/schema/`, from which the site
publishes it, and `task verify:generated` fails when it drifts. It states presence, types, closed value sets and
integer minimums only; `config validate` is the authority on the rest.

The listener serves plain HTTP only. HTTPS comes from a reverse proxy in front of it, or from Tailscale.

**Tailscale.** Settings, Server, Remote access (`tailscale.enabled` of the system settings) makes the server a device of
the administrator's tailnet, which its other devices reach at `https://lumilio.<tailnet>.ts.net`. Off until an
administrator turns it on; `GET /api/v1/settings/tailscale` says what is left to do (a sign-in, an approval, MagicDNS and
HTTPS certificates in Tailscale's settings) and then the address. Nothing else changes: the listener above stays as it is,
and the public internet reaches neither. The node (`internal/native/tailscale`) runs in the server's process, needs no
Tailscale app and no privileges, and keeps its identity in `tailscale/` beside the catalog. It sends Tailscale no logs,
so it stops in a tailnet with network flow logs turned on. Its certificate is from Let's Encrypt, which publishes every
name it certifies: the name of the server, not its address, can be looked up by anyone.

**Reverse proxy.** A proxy in front of the listener terminates TLS and forwards the request-facing host and scheme in
standard headers; `server.proxy.trusted_cidrs` names the proxies whose `Forwarded` and `X-Forwarded-*` headers (host,
scheme and client address) the server believes. From any other peer
those headers are ignored, and the server logs a warning, once per peer, that names the peer and the fix (`config init
--trusted-proxy <cidr>`); a sign-in refused because of it says the same in its log line.

| Profile | Shape |
| --- | --- |
| `dev` | development behind `tools/devproxy`, API on `127.0.0.1:6680` |
| `docker-http` | container, HTTP on `:6680` (`--listen` and `--trusted-proxy` adjust it) |
| `docker-caddy` | container behind a same-host Caddy that terminates HTTPS; the server listens on loopback |
| `desktop-local` | the desktop app's child process, loopback only; needs `--state-dir` and `--storage-dir`, and `--listen` picks another loopback port |
| `desktop-lan-http` | the same, reachable on the local network over HTTP |

`--lumen-node host:port` adds a Lumi node that discovery does not find to any of them, and `--hardware-accel` replaces `transcode.hardware_accel`; `none` encodes video on the CPU.

## Layout

| Path | What it holds |
| --- | --- |
| `cmd/lumilio-server` | the entry point and the `config` subcommands |
| `internal/app` | startup, shutdown and the wiring of every service |
| `internal/httpapi` | the router, the API contract, authentication gates, request limits, the single-page-app fallback |
| `internal/webui` | the embedded web client bundle (`dist/`, filled at build time) |
| `internal/<domain>` | one package per domain (asset, upload, scan, storage, trash, album, people, event, search, music, share, agent, ...), each with its `store` (SQLite), `ops` (behaviour) and `http` (handlers) |
| `internal/repofs`, `internal/statefs` | the only code that touches Repositories and the state directory |
| `internal/work` | in-process background work: derivation, scheduling, retries |
| `internal/native` | wrappers for libvips, libraw, exiftool, ffmpeg and the host filesystem; the mDNS announcer; the Tailscale node |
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
