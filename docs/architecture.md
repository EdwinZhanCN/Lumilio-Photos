# Architecture

The system map: how Lumilio Photos is delivered, how the server and the client
are built, and the rules that hold across packages. A package's own comment
(Go) or `doc.ts` (client feature) describes its internals; this page does not
repeat them.

## Delivery

- **One image.** The nsh client is built for the web (`nsh package --target
  web`) and embedded into `lumilio-server` (`server/internal/webui`, go:embed).
  The root `Dockerfile` builds both and a Debian runtime with FFmpeg, ExifTool,
  libvips and libraw. Releases publish it for linux/amd64 and linux/arm64.
- **Plain HTTP, host network.** The manifest's listener serves HTTP only, on
  `:6680`. `deploy/compose/compose.yml` runs the image on the host network
  (mDNS discovery of Lumi nodes needs it): LAN HTTP by default, a local Lumi
  node with `--profile ml`, and HTTPS at a domain with `--profile caddy`, where
  Caddy owns ports 80 and 443 and the server listens on loopback only.
- **Tailscale.** Any of them can also be reached at `https://….ts.net` from the
  administrator's own tailnet, without a domain, a proxy or a port to open: the
  server runs a Tailscale node in its process once Settings turns it on.
- **Versions.** `YY.TRAIN.PATCH[-beta.N|-rc.N]`; one tag on `main` builds the
  image and publishes a GitHub Release whose server bundle pins it by digest.

## Server

### Process

`lumilio-server --config <file>` runs the server; `lumilio-server config
init|validate|upgrade|healthcheck` write, check, upgrade and probe a manifest.

- **One strict manifest.** The TOML manifest is complete and
  schema-versioned: a missing or unknown key is an error, there are no
  defaults, no environment overrides and no file search. `config init
  --profile` writes one for a deployment: `dev`, `desktop-local`,
  `desktop-lan-http`, `docker-http`, `docker-caddy`. The server never writes
  its manifest. Secret values live in files the manifest names.
- **Three owners of state, no overlap.** Runtime-immutable configuration is
  the manifest; runtime-mutable settings (LLM, ML, backups) are catalog rows
  changed through the Settings API; client preferences stay in the client.
- **One process per catalog.** Startup takes an exclusive lock on
  `<database.path>.lock` (at most 5 s), so two servers never share a catalog.
- **Run generations.** The process runs generations one after another: a
  generation opens the catalog, recovers, starts its loops, serves HTTP, and
  ends on a signal, a fatal error, or a restore that needs a restart. Nothing
  survives a generation in memory.
- **Four kinds of activity.** HTTP requests; a fixed set of named loops, each
  owning its state; the dispatcher's workers, one delivery each; and the one
  catalog writer goroutine. They share state only through the catalog, cells
  (in-memory critical sections that cannot wait) and `wait` values (signals,
  gates and queues that cannot be waited on without a deadline).
- **First run.** The bootstrap phase (`fresh → catalog_ready →
  admin_created → ready`) gates every business API until an administrator
  and the Primary Repository exist; startup itself never creates a
  Repository.

### Packages

```text
cmd/lumilio-server   flags, the config subcommands, signals, exit code; calls app.Run
internal/app         wiring, run generations, startup recovery order, loops, shutdown
internal/kernel      leaf packages: id, table, problem, owner, db, proof (pure values);
                     clock, wait, cell, run (the only packages that block, read the
                     clock or start goroutines); fswatch (filesystem events)
internal/config      the manifest
internal/logging     process logs and per-Repository audit logs
internal/catalog     SQLite: the one Writer, the Reader pool, schema assembly,
                     snapshots, the process lock
internal/statefs     files of the state directory other than catalog and logs
internal/repofs      the Repository on-disk format; repofs/access: ownership,
                     lifecycle leases, access barriers
internal/journal     journaled operations as step lists, and their recovery
internal/native      proc (subprocesses), vips, raw (cgo), exiftool, ffmpeg, hostfs,
                     mdns, tailscale
internal/work        background work: the delivery ledger, deriver, dispatcher, governor
internal/httpapi     the HTTP edge: huma over gin bound to the contract, gates,
                     Problems, streams; httpapi/dto: schemas several units share
internal/webui       the embedded client
internal/<unit>      one directory per domain (setup, auth, settings, storage,
                     scan, asset, upload, pipeline, sidecar, trash, media, browse,
                     search, album, stack, duplicate, event, place, people, music,
                     share, agent, llm, cloud, backup, lumen, meaning,
                     tailnet, species, classifier, processing, receipt)
```

A unit has up to four roles:

| Role | Path | Holds | May not |
| --- | --- | --- | --- |
| model | `internal/<unit>` | types, state tables, every decision as a pure function (`Decide…`, `Plan…`, `Assess…`), refusals | block, read a clock, or reach a file, socket, process or database |
| store | `internal/<unit>/store` (and `compose`, for a transaction across several units' stores) | the unit's `schema.sql` and `queries.sql`; reads and writes: SQL plus calls into the model | anything the model may not; it is the only role that holds a transaction |
| ops | `internal/<unit>/ops` | every effect: the writer and readers, `repofs`, `native`, `work`; the unit's loops and delivery handlers | write SQL, block except through `wait`, start a goroutine except through `run` |
| http | `internal/<unit>/http` | the unit's routes: decode, authorize, call ops or a reader, encode | import another unit's http package |

A decision is written once, in the model. The store loads the facts and
applies the outcome inside one transaction; ops does the I/O before and after.

Imports run one way: pure packages (kernel values, models) import only pure
packages; the sync kernel packages add themselves; a store imports pure
packages and other stores (so one transaction can change two units' tables);
infrastructure (`config`, `logging`, `catalog`, `statefs`, `repofs`,
`journal`, `native`, `work`, `httpapi`) never imports a unit, so units register
their routes, loops and deliveries with it in `internal/app`; ops and http may
import everything below them; `internal/app` imports everything. cgo lives only
under `internal/native`, `database/sql` and the SQLite driver only in
`internal/catalog`, `os/exec` only in `internal/native/proc`.

### State machines

Every state machine is a table of (state, event) to next state, declared next
to the code that steps it. Each is checked cell by cell against its
specification in `internal/kernel/table/tabletest/machines/`, which also says
what each transition guards and writes.

### Catalog and Repositories

- **The catalog** is one SQLite file (`application_id` `0x4c554d4e`,
  `user_version` 1). Each store owns its `schema.sql`; `internal/app` hands
  them to `catalog.Open`, which creates a new catalog in one transaction. A
  file with another `application_id` or a newer `user_version` is refused
  before anything is written. Times are integer microseconds UTC; identifiers
  are lower-case hyphenated UUIDs, parsed only by `id.Parse`.
- **One writer.** Every write transaction runs on the catalog writer, with a
  foreground or background deadline. A transaction body is SQL only: no file
  I/O, no network, no hashing, no lock.
- **Reads never write.** Readers are query-only connections, and a read
  route's handler is given a scope with no writer.
- **Repositories** are plain folders the server marks (`.lumiliorepo`) and
  manages; `internal/repofs` is the only code that touches them, and
  `internal/statefs` the only code that touches the state directory. User
  metadata (rating, like, user tags, trash, Studio edits) is also written in
  sidecars next to the files, so a fresh server can adopt a Repository again.
- **Private state stays out of `storage.path`.** The catalog, cloud
  sessions, secrets, logs and backups are configured outside it; a Repository's
  staging lives inside it under `.lumilio/`.

### Background work

What has to be done is always a query over catalog facts: a pending receipt, a
stage whose desired generation is ahead of its applied one, a queued scan, a
projection behind its source, a pending backup, an outbox row. Retry counts,
terminal errors and cooldowns are catalog columns.

`work` holds deliveries in memory for one generation: the deriver (one loop)
asks every registered deriver for due work and inserts it into the ledger; the
dispatcher runs deliveries on its workers, admitted by the governor
(`[execution]` in the manifest). An equal active delivery is never inserted
twice, a delivery makes at most eight attempts, and a restart starts with an
empty ledger and derives everything again, so nothing is orphaned.

### Waits and their order

Every wait has a deadline. The resources that can be held, outermost first;
a goroutine acquires them in this order and never waits while holding one a
later waiter needs:

| # | Resource | Package | Waits? |
| ---: | --- | --- | --- |
| 1 | runtime ownership of a path (OS lock file) | `repofs/access` | no: tried once, under the lease |
| 2 | lifecycle lease: the Storage Location (shared or exclusive), a create's target path, then Repositories in UUID order, taken in one call | `repofs/access` | yes, FIFO, bounded |
| 3 | access barrier: entering is immediate, draining waits for open handles | `repofs/access` | drain only, bounded |
| 4 | trash claim | `trash/ops` | no: all keys or `busy` at once |
| 5 | governor claim | `work` | yes, until the delivery's deadline |
| 6 | Repository handle | `repofs` | no: admitted or `repository/busy` at once |
| 7 | catalog writer | `catalog` | yes, foreground or background deadline |
| 8 | cell | `kernel/cell` | no |

Nothing is acquired inside 7 or 8, and a handle is held only inside `repofs`'s
own functions and scoped forms, around work (a subprocess, an HTTP body),
never around another acquisition.

### HTTP edge

- **The contract.** `server/internal/httpapi/openapi.json` is the API: the
  router is built against it, every operation is bound to one handler (a
  `release` build refuses to start otherwise), and it is served at
  `/api/openapi.json` with Swagger UI at `/api/docs`. Its `info.version` is
  the contract version, separate from the product version.
- **Identity.** `GET /api/server` answers without a session or setup: the
  product name, the product version, the contract version and the oldest
  contract version the server still serves. A native client asks it before
  signing in; the embedded web client never needs to.
- **The host interface.** A process that starts the server with
  `--host-token-stdin` also gets routes under `/internal/v1`
  (`httpapi/host.go`): loopback callers with its token only, not in the
  contract, absent without a token. The folder picked for a storage task crosses
  HTTP only there. With `--mdns=external` the process also does the server's
  mDNS and reports the Lumi nodes there (`lumen/ops/external.go`).
- **Discovery.** On Linux a server that other computers reach announces
  `_lumilio._tcp` with mDNS (`internal/native/mdns`), on physical interfaces
  only, so never to containers or over a VPN. A client asks `GET /api/server`
  before it believes what it found.
- **Fronts.** The manifest's listener is the way in; a front (`Gen.Front`)
  serves the same handler elsewhere, from readiness until shutdown begins. The
  one front is the tailnet: `tailnet/ops` owns the node and its state, and
  while the switch in the system settings is off there is no node. A request
  over it has TLS and its visitor's own address, and its forwarded headers are
  dropped. The node's identity is in `tailscale/` beside the catalog, outside
  every backup; its sign-in link goes to administrators and never to the
  server's log. The listener opens once there is a certificate, and the
  node is started anew when one runs out and no other is to be had.
- **Gates are route data.** Setup, authentication, administrator and Agent
  gates come from `internal/httpapi/gates.tsv`, not from handlers.
- **Problems.** Every refusal is a row of the registry in
  `internal/kernel/problem`: a typed row has its RFC 9457 type URI
  (`https://lumilio.org/problems/…`), status, extension members and recovery
  entry. The client's recovery table and the site's `/problems` pages are
  generated from it.
- **The client.** A GET or HEAD that no route claims is the embedded client's
  file or its `index.html`; `/api` paths never fall back to it.

### Invariants

These hold across packages; the code names them by number.

- **Setup and configuration.** INV-01 startup creates no Repository. INV-02
  business APIs wait for setup. INV-03 a leftover Primary is adopted only by
  choice. INV-04 the manifest is strict, with no environment. INV-05 private
  state stays outside `storage.path`. INV-06 a newer manifest or catalog is
  refused and nothing is rewritten. INV-67 one server per catalog, nothing
  left running.
- **Ownership and assets.** INV-07 the owner is the hard partition. INV-08
  destructive actions need `confirm` and, Repository-wide, an administrator.
  INV-09 one Asset per owner and content. INV-10 re-uploading trashed content
  reactivates it. INV-14 an Asset is listed once its metadata is read or
  failed. INV-15 lists show active Assets only; Missing and Trash are views.
  INV-38 a moved or renamed file keeps its Asset. INV-39 an in-place edit
  keeps the Asset and its user metadata.
- **Upload.** INV-11 an unwritable Repository refuses writes while reads go on.
  INV-12 complete means listed. INV-13 a busy Repository keeps the session.
- **Originals and trash.** INV-26 Delete is all-or-nothing and never
  overwrites. INV-27 Delete and Restore survive a crash. INV-28 Restore keeps
  identity and never overwrites. INV-29 Trash is kept until retention, through
  one audited path. INV-30 inherited Trash is held. INV-31 Trash is rebuilt
  from sidecars. INV-32 conflicting trash actions are refused at once. INV-33
  one purge boundary. INV-34 unlink before purge; removal touches no user file.
  INV-35 originals are never rewritten. INV-36 duplicates: delete first, merge
  after; an undo restores first. INV-37 inferred signals never destroy. INV-77
  export never modifies the original.
- **Repositories and storage.** INV-40 the full scan is the authority. INV-41
  a Storage Location never gates Repository I/O. INV-42 capacity is a
  Repository fact. INV-43 targets carry no paths; storage is an administrator
  surface; no alias routes. INV-44 risk consent is per operation, bound to the
  assessment. INV-45 network storage is refused. INV-46 reconnect only when the
  original is positively unavailable. INV-47 storage commands are journaled and
  idempotent. INV-48 keys follow the volume's rules. INV-49 the private tree
  has fixed classes. INV-50 `"1.0"` markers are read forever and an unknown
  version is refused. INV-51 open, copy and adopt preserve private state.
  INV-52 opens fail fast, drains are bounded, nothing is written after commit.
  INV-53 lifecycle operations exclude one another and nothing deadlocks.
  INV-54 a Repository needs its own marker; unmounted is not missing.
- **Sidecars and sharing.** INV-55 rating, like and user tags travel in
  sidecars. INV-56 the catalog is the truth for sidecars. INV-57 a sidecar
  follows its entry. INV-58 share links go with the Asset and are never
  exported.
- **Reads, search and media.** INV-16 typed Problems for unavailable
  originals. INV-17 reads never write. INV-18 a semantic query stays in one
  vector space. INV-19 stored OCR stays readable when OCR is off, in
  recognition order.
- **Events, people, music.** INV-20 Events are an owner-wide topology. INV-21
  audio never influences Events. INV-22 a rebuild never reverts an edit.
  INV-23 a rebuild is asynchronous. INV-24 redirects are direct, acyclic and of
  one owner. INV-25 a manual face assignment survives re-detection. INV-59
  music overrides survive reprocessing. INV-60 playback sessions are bounded
  snapshots.
- **Backup.** INV-61 backup and restore never touch originals.
- **Agent and LLM.** INV-62 a disabled Agent is absent. INV-63 Agent mutations
  are confirmed, versioned, idempotent and bounded. INV-64 OCR given to the
  Agent is bounded and sanitized. INV-65 eight LLM providers, from stored
  settings only.
- **Background work and native tools.** INV-66 the catalog is the truth;
  delivery state is disposable. INV-68 failed work does not repeat forever.
  INV-69 artifacts have immutable identities. INV-70 processing is reported
  from catalog facts. INV-71 first metadata reads go first. INV-72 a
  subprocess succeeds only with valid output. INV-73 native failures stop
  startup; an empty list is `[]`, never `null`.
- **Inference.** INV-74 the server works without inference. INV-75 Lumi nodes
  may start in either order, and an asset waits, without failing, until they offer
  every capability turned on for it (species, which
  only some albums ask for, fail instead); diagnostics are for administrators. INV-76 Home
  Native v2, with encoded images only.
- **The edge.** INV-78 every refusal is a registered Problem. INV-79 the
  OpenAPI document is the contract and is served.

## Client

The client is an nsh app in mixed mode: TSX for the UI and Rust `ext/` crates
for heavy or native work, built for the web and served by the server.
[client/ARCHITECTURE.md](../client/ARCHITECTURE.md) is its contract. The parts
that meet the rest of the repository:

- `packages/api` (`lumilio-api`) is the only HTTP client: `openapi-fetch`
  over the generated `schema.d.ts`, the session, Problem recovery and the
  query adapter. The web client calls the API on the origin it was served
  from.
- `packages/ui` (`lumilio-ui`) is the only importer of `nsh/base` controls;
  pages are assembled from the [DESIGN.md](DESIGN.md) grammars.
- Browser-only APIs (file pickers, streaming upload, BLAKE3 hashing in a
  Worker, Web Locks, WebAuthn, downloads) live in the web host
  (`client/host`) and are reached only through `src/platform` ports.
- Copy is `client/locales/*.yml`, `en` and `zh` side by side.

## Contracts between modules

| From | To | Through |
| --- | --- | --- |
| `server/internal/httpapi/openapi.json` | the client's `schema.d.ts`, the site's API reference | `task client:contract`, `task site:openapi-docs` |
| the Problem registry (`internal/kernel/problem`) | the client's `problemRecovery.ts`, the site's `/problems` pages | `task server:problems` |
| `client/locales`, the site, the READMEs, the contract | the product vocabulary | `task terminology:check` |
| the client's web build | the server binary | the `Dockerfile` copies it into `internal/webui/dist` |
| `lumen.lock.json`, `assets.lock.json` | the compose images, the test media | `task lumen:*`, `task assets:*` |
