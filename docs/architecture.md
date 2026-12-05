# Architecture

This is the compact system map: how Lumilio is delivered, which rules hold
across every module, and where to look next. It deliberately does not list
packages or describe their internals — that structure is derived from source
and would drift if it were copied here.

## Start with the Atlas

The [Atlas](atlas/README.md) is the map of the code. Browse it with
`task atlas` (an interactive explorer at <http://localhost:6690/atlas/>), or read the
generated markdown under [`atlas/generated/`](atlas/generated/README.md):

- **Architecture** — [system context](atlas/generated/architecture/system-context.md),
  then the derived [Server](atlas/generated/architecture/server-groups.md),
  [Desktop](atlas/generated/architecture/desktop-groups.md), and
  [Web](atlas/generated/architecture/web-groups.md) group maps and one package
  map per group. The group dependency rules live in
  [`atlas/atlas.yaml`](atlas/atlas.yaml).
- **Sequence, data flow, lifecycle** — authored views whose every element is
  anchored to a real symbol, API operation, or table.
- **Modules** — [module catalog](atlas/generated/modules.md): every Go package
  and Web module with its group and one-line purpose. Each package's own
  `doc.go` (Go) or `doc.ts` (Web features) is the full description.

## Runtime shape

- Docker production on Linux starts with `deploy/compose/compose.yml`, a
  zero-input host-network HTTP deployment at port 6680. Optional
  `caddy.compose.yml` and `acme.compose.yml` add HTTPS. The standalone
  `dev.compose.yml` builds the current checkout in the same host-network runtime
  shape with Docker-managed development volumes. The Go process owns the
  embedded SQLite catalog and serves both the API and built React SPA.
- Linux is the standalone Server/Docker delivery target. macOS and Windows are
  Desktop App delivery targets; the App hosts the same complete `server/app`
  runtime in-process, so both Desktop CI jobs run the full Server and Desktop
  test suites plus a native CGo build.
- Published versions use `YY.TRAIN.PATCH[-beta.N|-rc.N]`. One tag on `main`
  builds every Desktop and Server artifact before creating the GitHub Release;
  its Server bundle pins the multi-architecture image by OCI digest.
- Runtime state has three non-overlapping owners: frontend preferences in
  browser localStorage; runtime-mutable settings in the SQLite catalog through
  the Settings and Setup APIs; and runtime-immutable process configuration in a
  complete schema-versioned TOML manifest.
- First-run bootstrap (`fresh → catalog_ready → admin_created → ready`) is an
  orthogonal state machine. It observes owner and primary-repository gates; it
  is not a fourth configuration source. Atlas:
  [bootstrap](atlas/generated/lifecycle/bootstrap.md).
- `server/config/examples/` holds one complete manifest per deployment scenario
  (`dev/`, `desktop/`, `docker/`), generated from `server/config/profiles.go`.
  Because TOML comments cannot express conditional legality, a valid manifest
  per scenario is what documents the matrix; `task dev` renders `dev-vite`
  into `.local/dev/config/server.toml`. Container images ship complete
  `docker-http` and `docker-caddy` manifests; ACME and custom operator
  manifests are generated into app-state by `server config init`. The Desktop
  keeps a schema-versioned runtime intent and projects it through the same
  strict `server/config` loader before calling `server/app`.
- Standalone requires `--config <path>`. Ordinary environment variables never
  override `AppConfig`; only CLI diagnostics and the explicit break-glass
  whitelist are single-run host controls.

## Cross-cutting invariants

These hold across packages, so no single `doc.go` owns them. The
`invariants:` registry in [atlas.yaml](atlas/atlas.yaml) names the Atlas rules,
tests, and Task targets that enforce each one; `task atlas:check` fails on an
invariant with no enforcement.

- **The catalog is product truth.** One physical SQLite writer applies product
  facts and desired/applied work state; bounded query-only WAL readers serve
  foreground reads. River on QueueDB is disposable delivery state; deleting
  QueueDB only delays work. Atlas:
  [background work](atlas/generated/dataflow/background-work.md).
- **No work inside write transactions.** Filesystem, media, network, hashing,
  and unbounded CPU work happen before a transaction begins. Writer
  transactions are named, bounded, and admitted through
  `internal/catalog/catalogtx` (the Atlas `catalog-transactions` rule rejects raw
  ones; `tx-purity` rejects slow work inside them).
- **Background results have one writer.** Workers compute; the commit
  coordinator alone applies their results and checks each result's fence.
- **Every wait has a deadline.** A wait on a Repository or Storage Location
  lifecycle mutex or maintenance barrier, runtime ownership, governor
  admission, or SQLite's writer ends when its context does; a Repository
  handle open never waits. Requests pass their request context and jobs their job
  context. Cleanup that must land after its caller's context ended bounds a
  detached context with `catalogtx.CleanupContext`. The Atlas
  `bounded-waits` rule rejects a `context.Background`, `context.TODO`, or
  `context.WithoutCancel` context that reaches one of these waits. The
  resources are taken in the order in [Lock order](#lock-order).
- **Foreground reads never write.** Bootstrap, setup, status, and storage read
  models derive their answer through query-only readers; an HTTP read never
  triggers reconciliation or expiry merely to render current state.
- **Originals are never rewritten; deletion follows explicit lifecycle policy.**
  A scan, watcher, or cloud sync never unlinks, trashes, or purges. An Asset exists exactly while
  it has a repository entry; `lifecycle.PurgeEntriesTx` is the only Asset
  hard-delete boundary, also used by repository removal (Atlas `asset-purge`).
  User Delete moves files into repository Trash; configured retention authorizes
  expiry. Atlas:
  [Asset lifecycle](atlas/generated/lifecycle/asset-lifecycle.md).
- **Packages follow the layers.** The Server is `foundation`, `media`,
  `catalog`, `work`, the business capabilities, `ingest`, `api`, and
  `server/app`, lowest first; a layer imports only layers below it, and the
  edges between capabilities are a declared, acyclic graph in
  [atlas.yaml](atlas/atlas.yaml). A capability's exported API is its own
  types; it never serves HTTP, and only the transport registers operations
  or knows the HTTP engine. Decision:
  [capability layers](../.agents/decisions/2026-12-03-server-capability-layers.md).
- **SQLite stays inside the catalog.** Only `catalog` imports an engine
  driver or holds `*sql.DB`; everything above it reads and writes through
  `catalogtx.Reader` and `catalogtx.Writer`. Generated rows stay inside the
  capability that maps them: transport and `server/app` run no SQL and
  import no generated type, and hand-written SQL call sites only fall.
  Decision:
  [catalog database boundary](../.agents/decisions/2026-12-03-catalog-database-boundary.md).
- **Owner scope is explicit.** `owner_id` is the only hard partition;
  repositories are unowned shared storage. Owner-scoped topology (Events)
  always carries its resolved owner into downstream queries.
- **Events contain photos and videos only.** Audio belongs in Music and never
  influences Event segmentation, membership, counts, covers, or shares. See
  [Event semantics](../server/internal/event/doc.go).
- **ML and LLM are optional.** Media management, browsing, and non-semantic
  search keep working when Lumen or an LLM provider is absent or failing.
- **The Desktop App supervises, it does not reimplement.** It runs
  `server/app.Run` in-process, learns readiness through typed handoffs rather
  than probing its own HTTP listener, and keeps the product UI in the system
  browser. Atlas: [Desktop runtime phase](atlas/generated/lifecycle/desktop-runtime.md).
- **Web dependency direction.** `web/ARCHITECTURE.md` is the authoritative
  frontend ownership and import-direction contract, enforced by
  `web/scripts/check-source-boundaries.ts`; the Atlas Web group map is its
  derived picture.

## Lock order

The blocking resources, outermost first. Take them in this order. **Never
wait while holding something another waiter needs.** Holding a resource,
never wait for one above it in this list.

1. **Runtime ownership.** The OS lock on a Repository or Storage Location
   tree, claimed under the manager's ownership mutex, and the Server's lock
   on its QueueDB, which proves that the jobs a forced stop left running are
   orphans and lets startup requeue them before River starts. A claim whose
   context has no deadline waits at most 5 s.
2. **Lifecycle mutex.** Lifecycle operations exclude one another through
   it (`storage/access`); handles never touch it. A lifecycle operation
   takes the Storage Location's mutex shared (exclusive for an operation on
   the Location itself), then its Repositories' mutexes in UUID order. Rename,
   add, initialize, open, adopt-primary, and the reconciler take only this
   mutex.
3. **Maintenance barrier.** Remove, Repository reconnect, register-copy,
   Storage Location reconnect, and Storage Location delete enter it under
   their lifecycle mutex: in memory, and in the catalog row where one
   records it. From then on a handle (`RepositoryFSFactory.OpenContext`) is
   refused at once with `ErrRepositoryBusy`; the operation waits, with a
   deadline, for the handles already open to close, does its work, commits,
   and leaves. A Storage Location's barrier covers its child Repositories. A
   lifecycle wait whose context has no deadline ends after
   `access.RepositoryLeaseWait`. A busy refusal is a retry: River jobs
   snooze, and HTTP answers the `repository/busy` Problem.
4. **Governor admission.** `execution.Governor` admits background work.
5. **Upload session mutex.** It guards `SessionManager`'s session maps and
   nothing else: a session's manifest is written after the mutex is
   released, ordered by that session's own manifest writer.
6. **SQLite's writer.** Every write runs through `catalogtx.Writer`.
   Background results apply through the commit coordinator, which gives
   each batch its own deadline. A catalog transaction does no file I/O and
   takes no application lock. Work that needs an ordering with other writers, such as
   face recognition against a cluster rebuild, reads its plan before the
   transaction and re-checks it inside, so the writer itself orders it.

A Repository handle is closed before its holder waits for governor
admission, the network, inference, or SQLite's writer: a path reads or writes
the disk inside a short handle window and waits outside it. A slow source (an
upload body, a cloud download) streams into memory one segment at a time and
opens its staging file only to append each segment
(`sourcing.StagingWriter`). The only handle that outlives a wait is one that
streams its own file's bytes to an HTTP client (media, downloads, recovery
export): there the handle is the read, and the barrier's drain deadline
bounds it.

Trash actions exclude one another through claims on the Assets, entries,
trash records, and restore targets they touch, not through a lock: an action
that needs a claimed key is refused busy at once, and maintenance skips it,
so nothing waits for a claim.

## Contracts

- OpenAPI is the HTTP contract source of truth. Huma generates it from the
  Go request and response types of each transport operation; the Server
  serves it at `/api/openapi.json` and the checked-in copy is
  `server/docs/swagger.yaml`. Regeneration:
  [lumilio-api-contract-change](../.agents/skills/lumilio-api-contract-change/SKILL.md).
  Do not hand-edit generated OpenAPI artifacts. Decision:
  [HTTP contract from Go types](../.agents/decisions/2026-12-03-http-contract-from-go-types.md).
- `storage.path` is registered at startup as the non-removable default Storage
  Location, identified by `.lumilioroot`; startup does not create repositories.
  Authenticated setup creates the primary through
  `POST /api/v1/setup/primary-repository`. Ordinary users choose upload targets
  from `GET /api/v1/storage/targets` on `/manage`; administrators manage storage
  from `/storage` via `GET /api/v1/storage/view` and admin-only
  `/api/v1/storage/*` commands (create/open, verify, detach, native tasks,
  diagnostics). Repository cloud bindings and stack detection remain on
  `/api/v1/repositories/{id}/cloud*` and `/api/v1/repositories/{id}/stacks/detect`.
  Admin creation selects a registered Storage Location by
  `storage_location_id`; the Desktop control plane authorizes host paths, while
  standalone/Docker attach existing `.lumiliorepo` directories through
  `/api/v1/storage/candidates`.
- The SQLite catalog, cloud sessions, secrets, logs, and database backups are
  app-private state and must be configured outside `storage.path`. Repository
  staging remains inside its repository under `.lumilio/work/uploads/`.
- Registered repository I/O is rooted by `internal/storage.RepositoryFS` and
  serialized against repository relocation and removal. Assets own logical
  owner/content identity, not paths; `repository_entries` binds files to
  Assets. Durable jobs carry stable IDs and expected revisions. Native codecs
  receive absolute filenames only through the explicit local-path adapter
  after resolving a present entry.
- The scan index walks every repository including `inbox/` and excluding
  `.lumilio/`. Watcher events are hints; a full scan is the authority, and a
  catalog row becomes missing only after a positive absence probe with the
  repository marker re-checked. Atlas:
  [repository scan](atlas/generated/sequence/repository-scan.md).
- Full BLAKE3 plus size is immutable exact content identity. SQL uniqueness
  enforces one Asset per owner/content pair, which may have any number of
  present entries. Revisioned outbox consumers are leased, bounded,
  at-least-once, and idempotent.
- Entry triggers derive Asset lifecycle: present or bound pending-hash wins as
  active, then missing, then trashed. Offline is availability only; Missing and
  Trash retain readable metadata. See [lifecycle](../server/internal/lifecycle/doc.go).
- Delete preflights the whole selection before journaled, non-overwriting moves
  into repository Trash. Restore keeps identity and metadata and chooses a free
  sibling name. Startup recovery and hourly recovery, sidecar rebuild, and
  expiry use required `repository_trash.retention_days` (generated configs: 30).
  See [Trash](../server/internal/storage/trash/doc.go).
- Permanent delete unlinks trashed files before purging entries; Remove missing
  items touches no files. An Asset and its metadata disappear only after its
  last entry is gone. Explicit irreversible API actions require `confirm: true`;
  Repository-wide actions require an administrator. See
  [HTTP lifecycle boundaries](../server/internal/api/assets/doc.go).
