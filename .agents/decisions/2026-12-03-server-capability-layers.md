# Decision: The Server is eight layers, and each business capability is one package

Status: implemented 2026-12-03. Decided 2026-10-19 (owner), revised
2026-10-28, and landed in rc.1 steps B1–B14 (#275–#338 and B14), which
completed and deleted the server-structure plan. The database boundary
inside this structure is its own record
([catalog database boundary](2026-12-03-catalog-database-boundary.md)), so
is the HTTP layer ([HTTP contract from Go types](2026-12-03-http-contract-from-go-types.md)),
and so is the gate that enforces both
([Atlas is the only architecture gate](2026-12-03-atlas-only-architecture-gate.md)).

## Problem

Measured on `dev` `551595db` (2026-10-19): 72 Server packages and about
109k production lines, 45% of them in three packages. `internal/service`
held 20,050 lines in 39 files (auth, MFA, users, settings, assets, albums,
stacks, duplicates, faces, places, species, music, share links, embeddings,
OCR, classification); `internal/api/handler` 17,706 lines in 46 files; the
`internal/storage` root 11,825 lines. The eleven Atlas groups formed an
almost linear chain, so one feature crossed most of them (face code sat in
10 of 11). `ingest → service` existed only because the asynchronous result
writers lived in `service`. Work machinery sat at the top level under seven
near-synonymous names (`pipeline`, `processing`, `processors`, `queue`,
`queue/jobs`, `execution`, `workqos`). Packages were organized by kind
(handler, service, utils), so catch-all packages grew without bound and a
package's boundary told a reader nothing.

## Decision

**Eight layers, lowest first:** `foundation` → `media` → `catalog` →
`work` → business capabilities → `ingest` → `api` → `app`
(`server/app`, with `server/cmd` and `server/config`). A layer imports only
layers below it. Paths:

```
server/internal/
  foundation/  logging version secretbox settings memory sysproc fsprivacy testutil
  media/       exif raw imaging imagesource hash phash geohash file assetmeta
  catalog/     (root: the SQLite catalog) catalogtx repo dbtypes backup vectorindex
               vec1ext sqliteuri conformance
  work/        pipeline jobs execution processing qos
  capabilities: assets stacks duplicates search people places species music
               sharing auth system lumen storage agent, and the domain packages
               event lifecycle llm
  ingest/      queue processors commit sourcing upload cloud
  api/         router and middleware (root), httpx, problem, ratelimit,
               httporigin, servertransport, one transport package per capability
```

Where the old packages went (B1, B3–B8, B11): `utils/*` → `media/`
(`memory`, `sysproc` → `foundation/`; `upload` → `ingest/upload`); `db/*` →
`catalog/` (`db` itself is package `catalog`, `sqlitespike` is
`catalog/conformance`); `pipeline`, `queue/jobs`, `execution`,
`processing`, `workqos` → `work/` (`workqos` is `work/qos`); `queue`,
`processors`, `commit`, `sourcing`, `cloud` → `ingest/`; `httporigin`,
`servertransport` → `api/`; `artifact` → `storage/artifact`; `logging`,
`version`, `secretbox`, `settings`, `testutil`, `platform/fsprivacy` →
`foundation/`; `platform/sqliteuri` → `catalog/`; `internal/service` →
one package per capability (B3–B8); `api/handler` and `api/dto` →
`api/<capability>` (B10–B11g). `server/platform`, `internal/service`,
`internal/utils`, `internal/db`, `api/handler`, and `api/dto` no longer
exist.

- **A capability's root package is its public API**: a `Service` without
  stutter (`people.Service`, not `FaceService`; `New`, not
  `NewFaceService`), its domain types and errors, and the `…Tx` writers the
  commit coordinator calls. Private parts go under `<capability>/internal/`
  so the compiler enforces the boundary. Public subpackages
  (`assets/albums`, `assets/stats`, `search/indexing`, `storage/scan`,
  `storage/hostfs`, `storage/admission`) are part of the capability.
- **The capability graph is declared and acyclic.** Each capability is an
  Atlas group; the edges between them are `uses` in
  `docs/atlas/atlas.yaml`, checked against the real imports in both
  directions. An edge outside the declared graph is reviewed, never
  assumed. No capability group declares `ingest` or `http`.
- **Directory is group.** A Server package's Atlas group is derived from
  its path through `match` globs; there are no `//atlas:group` directives
  and no per-package exceptions. The one group without a shared directory
  is `domain` (`event`, `lifecycle`, `llm`), which lists its three paths.
- **A capability never serves HTTP.** It may call out over HTTP (the
  geocoder in `places`, the iNaturalist reference in `species`), but holds
  no handler, response writer, mux, or server (Atlas
  `capabilities-serve-no-http`, added at B14).
- **Size ceilings only fall.** `package-size` allows 5,000 production lines
  per package; a package over it carries a recorded ceiling in
  `docs/atlas/atlas.lock.json` that `task atlas:lock` lowers and never
  raises. Generated files do not count
  ([decision](2026-12-03-package-size-skips-generated.md)). At B14 the only
  ceiling is the `storage` root at 12,973 lines (14,574 at A2); the
  `api/handler` (18,115) and `service` (19,960) ceilings left with their
  packages.
- **Migration style: incremental sessions, no shims.** Each session was one
  PR into `dev` that moved every caller; no type aliases, forwarding
  functions, or re-export packages were left behind. Move sessions attached
  `atlas movecheck --base origin/dev` as behaviour evidence; a move that
  carried code between packages carried its ceilings with it (the
  `lumilio-atlas` skill, "Moving code between packages").
- **Dead code goes when it is found.** Each session deleted what lost its
  last caller; B14 deleted the six unused `indexing.EmbeddingService`
  methods, three unused `people.Service` methods, the unused AI tag service,
  and 108 sqlc queries with no caller.

## Alternatives considered

- **Organize by kind (handler/service/utils), the 2026-10-19 state.** Every
  feature crossed most layers, catch-all packages grew without bound, and
  boundaries were invisible.
- **A move-only refactor that keeps type and schema names.** Rejected by the
  owner on 2026-10-19: the cleanest structure wins, so Go type names and
  OpenAPI schema names were allowed to change (behaviour, the catalog
  schema, persisted formats, and the TOML manifest were not).
- **Handlers inside each capability.** Pulls `net/http` and the Problem
  vocabulary into domain code; the transport is one layer above instead
  (see the HTTP record).
- **A big-bang move.** An unreviewable diff that conflicts with every open
  branch. Incremental sessions ran strictly one after another, ordered
  against the storage plans in the rc.1 sequence.
- **Compatibility shims during the move.** Dead seams that outlive the move
  and hide which callers still use the old path.
- **Group membership by directive in each `doc.go`.** A file can claim any
  group; a path cannot. Directives were removed at A1.
- **Forbidding the `net/http` import in capabilities.** The geocoder and the
  species reference are legitimate HTTP clients; the rule names the serving
  types instead.
- **Splitting the storage root further at B12.** The operation journal and
  `DefaultRepositoryManager` call back into each other (the journal cluster
  would export 47 unexported symbols and import 16 back); splitting them is
  a design change, not a move. Only the host filesystem facts left, as
  `storage/hostfs`.
