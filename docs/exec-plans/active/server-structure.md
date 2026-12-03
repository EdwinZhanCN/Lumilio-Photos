# Server structure: capability packages and Atlas as the only architecture gate

Status: active, created 2026-10-19; B1 done 2026-11-14 (#275), B2 done 2026-11-14 (#276); Phase B resumed after
the storage plans: B3 done 2026-11-29 (#298), B4 done 2026-11-30 (#300), B5 done 2026-11-30 (#301), B6 done 2026-11-30 (#302), B7 done 2026-11-30 (#303), B8 done 2026-11-30 (#305; `internal/service` deleted); section-B8 full run done 2026-12-01 (#309, on OrbStack); B9 done 2026-12-01 (#310; schema names without package prefix, `tools/openapi`); B10 done 2026-12-03 (#312; `api/httpx`, Huma pilot of 15 operations); B11a done 2026-12-03 (#314; `api/auth`, 28 operations); B11b done 2026-12-03 (#315; `api/music`, `api/sharing`, 40 operations, `httpx.Stream`, `api/assetfiles`); B11c done 2026-12-03 (#316; `api/people`, `api/stacks`, `api/duplicates`, `api/search`, 28 operations, `api/assetquery`); B11d done 2026-12-03 (#318; `api/assets` JSON, 42 operations, `assets/albums`, `assets/stats`); B11e done 2026-12-03 (#319; `api/assetbrowse`, `api/assetmedia`, `api/uploads`, 31 operations, `ingest/upload.Service`, `httpx.RequestBody`, `httpx.EventStream`); B11f done 2026-12-03 (#320; `api/storage`, backups in `api/system`, 38 operations, `httpx.JSONStream`, `recovery.Service.Counts`); B11g done (#322; `api/cloud`, `api/events`, `api/agent`, queue in `api/system`, 50 operations, `api/dto` and `api/handler` deleted, `httpx.EventStreamOptions`); B11h done (#323; swag deleted, Huma serves `/api/openapi.json` and `/api/docs`, Atlas `transport-sql`); B12 done (#324; host filesystem facts and all storage platform code → `storage/hostfs`); B13a done (#325; `dbtypes` split, Atlas rules `catalog-repo-leaves` and `capability-rows`); B13b done (#326; `sharing.ShareLink`); B13c done (#327); B13d done (#328; `assets.Asset`, `assets.Tag`, `assets.ThumbnailFile`, `stats.Reader`); B13e done (#329; `search.EmbeddingSpace`, `search.Response.AssetIDs`); B13f done (#330); next B13g (`species`). B13g done (#332; the dead `species.Service` deleted); next B13h (`stacks`). B13h done (#333; `stacks.Relation`, `stacks.InitialRelation`); next B13i (`duplicates`). B13j done (#334; the stored-geocoding row mapper moves into `places`, `places → system` edge dropped). B13i done (#335; `duplicates.Group`, `Member`, `Edge`, `Asset`; `assetquery.RowToAssetDTO` deleted); next B13k (`auth`). B13k done (#336; `ConvertUserToResponse` unexported, `BreakGlassReset` answers `UserResponse`); next B13l (`storage`). B13l done (#337; `storage.Repository`, `storage.StorageLocation`, `scan.Run`, `scan.StatTuple`, admission split into `storage/admission`); next B13m (rule 2's import clause). B13m done (#B13M_PR; `cloud.Credential`, `cloud.ImportRun`, `cloud.Binding`, Atlas rule `transport-rows`); next B14. Owner decisions
(2026-10-19): the cleanest structure wins over a move-only refactor, so code,
Go type names, and OpenAPI schema names may change; Atlas replaces
`server/tools/architecturecheck`; Huma replaces swag, so the HTTP contract is
generated from Go types (B9–B11). Revised 2026-10-28 (owner review): a
database boundary keeps the SQLite engine inside `catalog` and generated rows
out of `api/` and capability APIs (Fixed contracts; B2, B11, B13); gin is
confined to the `api` root package, `api/httpx`, and `server/app`;
`server/platform` moves under `internal`. Phase A
([atlas-rules.md](atlas-rules.md)) touches only tools, tests, docs, and
`atlas.yaml` and may run between rc.1 sessions. Owner decision 2026-10-28:
Phase B also lands before the rc.1 tag, under the fix-before-release rule in
[rc-release.md](rc-release.md); its order relative to the open storage plans
is fixed in [rc1-sequence.md](rc1-sequence.md) (2026-10-28): B1–B2 run after
Phase A and before the storage plans, B3–B14 after them. The session
order is the table under "Execution phases".

Goal: the Server tree reads as eight layers — `foundation`, `media`,
`catalog`, `work`, business capabilities, `ingest`, `api`, `app` — where each
business capability is one package (or a small tree) that owns its rules, its
transactional writes, and its read API, and every architecture rule is a
type-resolved Atlas rule or a registered behaviour test that has been seen to
fail, and the OpenAPI contract is generated from the Go types of the
transport packages. SQLite is an implementation detail of `catalog`: no
package above it imports an engine driver, and no generated row type crosses
a capability's public API or reaches the transport. This is not a feature
change: product behaviour, the catalog schema, and persisted formats stay as
they are.

## Why (measured 2026-10-19 on `dev` `551595db`)

- 72 Server packages, about 109k production lines (plus 31k sqlc-generated
  and 46k test lines). Three packages hold 45% of the production code:
  `internal/service` (20,050 lines in 39 files: auth, MFA, passkeys, users,
  settings, setup, assets, albums, stacks, duplicates, faces, places, species,
  music, share links, embeddings, OCR, classification), `internal/api/handler`
  (17,706 lines, 46 files), and the `internal/storage` root (11,825 lines,
  49 files).
- The eleven Atlas groups form an almost linear chain, so one feature crosses
  most of them: face code appears in 10 of 11 groups.
- `ingest → service` exists because the asynchronous result writers live in
  `service` (`ApplyEmbeddingTx`, `ApplyOCRResultsTx`,
  `ApplySpeciesPredictionsTx`, `PreparedReindex`,
  `PreparedLocationResolution`, …), which the commit coordinator calls;
  `queue` and `api/dto` import `service` types as well.
- Work machinery sits at the top level under seven near-synonymous names
  (`pipeline`, `processing`, `processors`, `queue`, `queue/jobs`,
  `execution`, `workqos`).
- `architecturecheck` mixes real invariants with text snippets of specific
  lines; the audit is in [atlas-rules.md](atlas-rules.md).
- The OpenAPI contract for 257 operations is about 2,200 lines of swag
  comments (`@Failure` 516, `@Param` 396, `@Success` 260, `@Router` 257)
  that the compiler never checks. swag v2 is still a release candidate
  (`v2.0.0-rc5`), and `tools/openapinormalize` rewrites its output afterwards,
  choosing each Problem vocabulary from hard-coded path tables.
- Generated rows reach every layer (measured 2026-10-28 on the working tree
  at `781515c7`). Non-test references to `repo.*` outside `internal/db`:
  `service` 849, `storage` 512, `api/handler` 200, `agent` 160, `cloud` 95.
  Five handlers hold `*repo.Queries` directly (`asset`, `asset_lifecycle`,
  `album`, `duplicate`, `share_link`), and `api/dto` converts generated rows
  (`ToAssetDTO(repo.Asset)`, `ToAssetDetailDTO(repo.GetAssetWithRelationsRow)`,
  `ToShareLinkDTO(repo.ShareLink)`), so a query change is an API change.
  About 250 hand-written SQL call sites through `catalogtx` live outside
  `internal/db` (`event` 65, `storage` 31, `commit` 30, `service` 28,
  `pipeline` 18, `api/handler` 18, `processing` 13, `queue` 11, …), and
  `internal/queue` builds the `riversqlite` River driver itself.

## Non-goals

- Product behaviour, the catalog schema and migrations, persisted formats,
  and the TOML manifest. A session that would need to change one of them has
  found a bug or a design question: stop and take it to the owner.
- Splitting the sqlc package. `catalog/repo` stays one generated package;
  the Atlas table-ownership rule replaces per-capability query packages.
- A database engine abstraction. SQLite stays the only engine: the baseline
  has 91 STRICT tables and FTS5 and vec1 virtual tables; the 69 query files
  use `unixepoch` 156 times, `RETURNING` 111, and `json_extract` or
  `json_each` 103; River runs on `riversqlite`; backups use the SQLite online
  backup API; and the `catalogtx` single-writer model is SQLite's.
  `v1.0.0-beta` was the PostgreSQL server and was left on purpose. The
  database boundary confines the engine; it does not abstract it.
- Repository interfaces in front of sqlc. A capability calls its queries
  directly; an interface with one implementation is a seam with no consumer,
  and tests already run on real SQLite.
- Web and Desktop structure. `web/ARCHITECTURE.md` and
  `web/scripts/check-source-boundaries.ts` keep governing the Web.
- Whether Agent tools should read through capability APIs instead of raw
  queries (owner scope). It is a separate design question for the owner.
- The storage lifecycle work (completed 2026-10-26; decisions
  [command boundary](../../../.agents/decisions/2026-10-26-storage-command-boundary.md), [volume semantics](../../../.agents/decisions/2026-10-26-repository-volume-semantics.md), [recovery registry](../../../.agents/decisions/2026-10-26-executable-recovery-registry.md));
  restructuring the storage root was deferred until it completed and now
  waits only for the rc.1 tag.
- Replacing gin. Huma runs on the existing engine through `humagin`; moving
  to the standard library router (`humago`) is a separate later decision.

## Fixed contracts

- **Timing (owner decision 2026-10-28, replacing "Phase B after rc.1" of
  2026-10-19).** Every session of this plan lands before `v26.1.0-rc.1` is
  tagged, under the fix-before-release rule in [rc-release.md](rc-release.md).
  The order of Phase B relative to the open storage plans
  ([repository layout decision](../../../.agents/decisions/2026-10-28-repository-private-layout.md),
  repository access (completed; [decision](../../../.agents/decisions/2026-11-29-repository-access-barrier.md)),
  portable asset sidecars (completed; [decision](../../../.agents/decisions/2026-11-29-portable-asset-sidecars.md))) is fixed in
  [rc1-sequence.md](rc1-sequence.md), because import-path churn conflicts
  with every open storage branch: sessions run strictly one after another,
  B1–B2 before the storage plans and B3–B14 after them.
- **One session, one PR into `dev`**, branched from the latest `dev`, with
  `task test` and `task verify:generated` green and the narrowest extra checks
  from `lumilio-select-checks` (Desktop compiles the Server in-process, so a
  moved `server/app` dependency needs `task desktop:test`).
- **Behaviour evidence.** Every Phase B PR body carries the
  `atlas movecheck --base origin/dev` report (built in A4): each function
  whose normalized body changed is listed with a one-line reason. A move
  session reports zero body changes beyond the fixes this plan names.
  Transport sessions (B10–B11g) rewrite handlers by design; their behaviour
  evidence is the contract diff, the API tests that drive the router
  (`ServeHTTP`), the route contract tests in `internal/api`, and the E2E
  slice of each migrated capability.
- **OpenAPI.** The exported spec stays at `server/docs/swagger.yaml` and
  `swagger.json`, because Atlas `api:` anchors,
  `web/scripts/generate-openapi-types.ts`, and Redoc read it. Until B9 the
  spec and `web/src/lib/http-commons/schema.d.ts` must not change, and
  packages whose name appears in a schema name (`api`, `dto`, `handler`,
  `processing`, `dbtypes`, `event`, `inject`, `core`) keep their package name
  even when their directory moves. B9 changes schema names and nothing else.
  From B10 on, the semantic contract diff against the PR base
  (`tools/openapi diff`, built in B9) is empty except for entries the PR body
  lists under "Contract changes", each with its reason, and each of one of
  three kinds: a field's required flag corrected to what the handler actually
  sends or accepts, a request body closed with `additionalProperties: false`,
  or a parameter constraint the handler already enforced in code. Paths,
  methods, status codes, media types, Problem types, and schema names never
  change.
- **No shims.** No type aliases, forwarding functions, or re-export packages
  are left behind; every caller moves in the same PR.
- **Database boundary (2026-10-28).** Each rule is a type-resolved Atlas rule
  from the session named:
  1. Engine drivers (`github.com/mattn/go-sqlite3`, `riversqlite`) and
     `*sql.DB` appear only under `catalog/`; `catalog` builds the River
     driver and hands it to `ingest/queue` (B2).
  2. Nothing under `api/` and nothing in `server/app` imports `catalog/repo`
     or calls a `catalogtx` SQL method; transport maps capability types only
     (each B11 session for its capability; all of `api/` at B11h).
  3. No exported function, method, field, or type in a capability's root
     package names a `catalog/repo` type; rows become capability types in
     unexported mappers inside the capability (B13). Until a capability's
     B13 session lands, its count of such exported mentions is a ceiling in
     `atlas.yaml` that may only fall.
  4. Hand-written SQL through `catalogtx` is allowed only in `catalog`,
     `work`, capabilities, and `ingest`, on tables they own; its call-site
     count per package is a ceiling recorded at B2 that may only fall. New
     SQL is a sqlc query unless it is dynamic (for example
     `search/filter_sql.go`).
  5. `catalog/repo` imports only `catalog/dbtypes` and leaf packages that
     import no other `server` package; this one rule replaces the
     per-package `exceptions` in `atlas.yaml` (B13). B13a made it the Atlas
     rule `catalog-repo-leaves`, where a leaf reaches nothing beyond its own
     group and `foundation` (see "B13 sessions").
- **Directory is group.** From B1 on, a Server package's Atlas group is
  derived from its path; `//atlas:group` directives are removed in A1. The
  one exception, `catalog/dbtypes` in `foundation`, ended at B13a: the
  vocabulary `media/exif` and `media/file` needed moved to `media/assetmeta`,
  and `catalog` matches `server/internal/catalog/**`.
- **Docs travel with code.** A moved package keeps its `doc.go`; Atlas view
  anchors, `docs/architecture.md`, the `CLAUDE.md` repository map, and skills
  that name moved paths are updated in the same PR. Stale views are re-read
  before `task atlas:lock`.

## Target structure (frozen 2026-10-19, revised 2026-10-28; the owner may rename in review)

```
server/
├─ cmd/ app/ config/ migrations/   unchanged (Desktop imports only app and config)
└─ internal/
   ├─ foundation/  logging version secretbox settings memory sysproc fsprivacy testutil
   ├─ media/       exif raw imaging imagesource hash phash geohash file   ← utils/*
   ├─ catalog/     (root: was db; builds the River driver) catalogtx repo dbtypes backup
   │               vectorindex vec1ext sqliteuri conformance   ← db/*, platform/sqliteuri, sqlitespike
   ├─ work/        pipeline jobs execution processing qos   ← pipeline queue/jobs execution processing workqos
   │
   │  business capabilities (declared DAG; never import ingest, api, net/http, or an engine driver)
   ├─ assets/      assets, browse, albums, folder tags, featured, asset search
   ├─ stacks/      ← service/stack_service
   ├─ duplicates/  ← service/duplicate_service
   ├─ search/      retriever fusion, bleveocr/, classify math, indexing/ (embeddings, OCR, classifier, AI tags)
   ├─ people/      ← service/face_*
   ├─ places/      ← service/location_service
   ├─ species/     ← service/species_*
   ├─ music/       ← service/music_service
   ├─ sharing/     ← service/share_link_service
   ├─ auth/        ← service/auth_* user_* totp credential_policy user_roles
   ├─ system/      settings, setup, bootstrap, backup orchestration
   ├─ lumen/       ← service/lumen_service (ML client)
   ├─ storage/     root + hostfs/ (B12: host filesystem facts, all platform code); artifact/ moved in at B1
   ├─ event/ lifecycle/ agent/ llm/   unchanged
   │
   ├─ ingest/      queue processors commit sourcing upload cloud
   └─ api/         router, middleware chain, and SPA fallback (root); httpx/ (Huma config,
                   Problem mapping, principal, body limits, stream helpers); problem,
                   ratelimit, origin, transport; and one transport package per capability
                   (Huma operations + their request/response types, importing huma, never
                   gin) after B11
```

Layers, lowest first: `foundation` → `media` → `catalog` → `work` →
capabilities → `ingest` → `api` → `app`. A capability's root package is its
public API: a `Service` type without stutter (`people.Service`, not
`people.FaceService`), its domain types and errors, and the `…Tx` writers
the commit coordinator calls. Private parts go under `<capability>/internal/`
so the Go compiler, not a tool, enforces the boundary. Generated rows stay
inside: the capability maps them to its own types in unexported functions
(B13), so its exported API never names a `catalog/repo` type. Expected capability
edges from today's code: `system → auth`; `places → system`;
`search → lumen, system`; `assets → search, music, lumen, system, storage`;
`stacks → duplicates`; `sharing → assets, agent`;
`agent → search, event, llm`; `storage → lifecycle → event`. Atlas derives
the real graph; an edge outside this list is reviewed, not assumed.

## Decisions (frozen 2026-10-19)

| Decision | Chosen | Alternatives and why they lost |
| --- | --- | --- |
| Package axis | By business capability, with a few infrastructure layers | By kind (handler/service/utils, today): every feature crosses most layers and catch-all packages grow without bound |
| HTTP transport | `api/<capability>` packages over a shared `api/httpx` | Handlers inside each capability: pulls `net/http` and the Problem vocabulary into domain code. One handler package (today): 17.7k lines, boundaries invisible |
| HTTP contract | Huma v2 operations on the existing gin engine (`humagin`); the request and response Go types are the contract | swag annotations (today): 2,200 comment lines the compiler never checks, a release-candidate generator, and a post-processor for RFC 9457. Spec-first generators (ogen, oapi-codegen): a hand-maintained spec of 465 schemas, the opposite of Go types as the source. Huma on `net/http` now: replaces the gin middleware in the same change; it can be done separately later |
| OpenAPI schema names | Package-free names equal to the Go type name. B9 drops the prefix in the spec tool (465 schemas, no collision measured); Huma's default namer yields the same names, so B10–B11 rename nothing; Huma panics on two types with one name, so export fails | Package-derived names (today): every package move is an API change; the Web names them 228 times in 80 files besides the generated `schema.d.ts`. swag `//@name` on every type: 465 annotations that B11 deletes again |
| Read/write separation | Typed handles: constructors take `catalogtx.Reader` or `catalogtx.Writer` (both exist today), never `*sql.DB` | Snippet checks on `app.go` wiring (today): bypassed by a renamed variable; behaviour tests alone catch it only at runtime |
| Query layer | One sqlc package plus Atlas table ownership | sqlc per capability: duplicates shared types and generated helpers for no gain |
| Migration style | Incremental sessions with no compatibility shims | Big-bang move: unreviewable diff; shims: dead seams that outlive the move |
| Database engine (2026-10-28) | SQLite only, confined to `catalog` by the database boundary | A dialect layer for SQLite and PostgreSQL: lowest-common-denominator SQL in place of FTS5, vec1, JSON functions, and `RETURNING`, plus a second River driver and backup path, for an engine the product left in `v1.0.0-beta` |
| Generated rows (2026-10-28) | Mapped to capability types inside the owning capability; never in an exported capability API or under `api/` | Status quo: transport binds to generated rows, so a query change is an API change. Repository interfaces per capability: one implementation each, and tests already run on real SQLite. One domain-type pass over every capability: unreviewable; ceilings that only fall let it land one capability at a time |
| Reach of gin (2026-10-28) | The `api` root package, `api/httpx`, and `server/app` | All of `internal/api`: every transport package would bind to gin, so a later move to `humago` would touch each one |
| `dbtypes` (2026-10-28) | Split at B13: column codecs (`Timestamp`, `JSON`, `UUIDs`, `Strings`, `Vector`) stay in `catalog/dbtypes`; product vocabulary (`AssetType`, per-type metadata, `StackKind`, `RepoRole`, storage enums, ML payloads) moves to leaf packages named by the owning capability, as `storage/repocfg` is today | One package mixing SQL codecs with product vocabulary. Vocabulary in capability root packages: `catalog/repo` would import them, and they import `catalog/repo`, a cycle |

## HTTP layer on Huma (frozen 2026-10-19; checked against the Huma v2.39.1 source)

- **Adapter.** `humagin.New` over the existing gin engine. The gin
  middleware (authentication, origin policy, rate limits, the initialization
  and agent gates) keeps running in front of every operation. B10 adds
  `github.com/danielgtaylor/huma/v2` v2.39.1 and moves gin from v1.10.0 to
  v1.12.0, which `humagin` requires; the Desktop module follows. Only the
  `api` root package (engine, middleware chain, SPA fallback), `api/httpx`,
  and `server/app` import gin or `humagin`; `api/<capability>` packages
  import huma only, so moving to `humago` later changes those three places.
- **Config.** `huma.DefaultConfig` without its create hook, which would add
  a `$schema` field and a `Link` header to every response. `OpenAPIPath`,
  `DocsPath`, and `SchemasPath` stay empty until B11h.
- **Schemas.** The default namer (type name, no package) and the default
  strictness: object schemas get `additionalProperties: false`, and a field
  is required unless it has `omitempty`, `omitzero`, or `required:"false"`.
- **Errors.** `problem.Failure` implements `huma.StatusError` and serialises
  as `problem.Details` with `application/problem+json`. `api/httpx` replaces
  `huma.NewError` and `huma.NewErrorWithContext`, so the errors Huma raises
  itself (validation, body too large, unsupported media type) keep today's
  Problem shapes and statuses: a validation failure is the `about:blank` 400,
  not Huma's 422. Operations declare their error responses from
  `problem.Descriptor` values through `httpx`, as `Responses` rather than
  `Errors`, so Huma adds no automatic 422 or 500. This replaces the path
  tables in `tools/openapi`.
- **Principal.** The authentication middleware stores the principal in the
  request `context.Context`; handlers read it through `httpx` instead of
  `c.Get("user_id")` or `CurrentUser(c)`.
- **Body limits.** Huma defaults every operation to `MaxBodyBytes` 1 MiB and
  `BodyReadTimeout` 5 s. `httpx` sets both explicitly from today's effective
  limits: an operation with no limit today gets none (`-1` disables either),
  and operations that receive files read the body as a stream.
- **Streams.** SSE (agent, uploads), multipart uploads, the backup stream, and
  Range responses through `http.ServeContent` are Huma operations with
  hand-written request and response documentation and a `huma.StreamResponse`
  body, so they stay in the spec. Only `httpx` calls `humagin.Unwrap`; its
  stream helpers hand transport packages the request and writer. The
  SPA fallback (`api/spa.go`) stays a plain gin route.
- **Spec export.** `task server:openapi` runs `go run ./tools/openapi`, which
  builds the router in registration-only mode (a transport package's
  `Register` must not touch its dependencies) and writes the spec. Until B11h
  it also runs swag and merges the two documents; an operation or schema name
  defined by both fails the export.
- **Tests.** 25 of the 34 test files under `internal/api` call handlers
  through `gin.CreateTestContext`; each session rewrites its files to drive
  the router or `humatest`. Tests that already go through `ServeHTTP` keep
  running unchanged.

## Measured split of `service` (2026-10-19)

A type-resolved file analysis (`go/packages` + `go/types`; it becomes
`atlas split-report` in A4) of the 39 files found 60 file-to-file edges:

| Capability | Files | Lines |
| --- | --- | --- |
| assets | `asset_service` `asset_browse_service` `asset_activation` `asset_folder_tag_service` `asset_search_fused` `asset_search_visual` `album_service` `featured_selector` | 4,250 |
| stacks | `stack_service` | 1,103 |
| duplicates | `duplicate_service` | 1,168 |
| search/indexing | `embedding_service` `embedding_canonical` `indexing_service` `indexing_runtime` `ocr_service` `classifier_service` `ai_tag_service` | 2,376 |
| people | `face_service` `face_clustering` `face_carryover` | 2,036 |
| places | `location_service` | 1,271 |
| species | `species_service` `species_reference_service` | 438 |
| music | `music_service` | 2,132 |
| sharing | `share_link_service` | 493 |
| auth | `auth_service` `auth_mfa` `auth_passkeys` `auth_password_change` `credential_policy` `totp` `user_roles` `user_service` | 3,227 |
| system | `settings_service` `setup_service` `bootstrap_service` `backup_service` | 1,177 |
| lumen | `lumen_service` | 336 |

- `asset_search_fused.go` and `asset_search_visual.go` are methods on
  `assetService`; they belong to `assets`, not `search`.
- One cycle (`search ↔ assets`), caused only by the sentinel
  `ErrSemanticSearchUnavailable`, declared in `asset_service.go` and used by
  `embedding_service.go` and `classifier_service.go`. It moves to
  `search/indexing`.
- Unexported symbols crossing capabilities: `canonicalizeSemanticVector`
  (assets → indexing; export it), `normalizeStoredGeocoding`
  (places → system; export it), `optionalStringFromSQLiteUUID`
  (people → assets; move to `catalog/dbtypes`), `derefFloat64`
  (indexing → people; local copy), `detectionOwnerKey`
  (stacks → duplicates; export it).
- Four of the 35 test files span capabilities:
  `asset_service_semantic_test`, `face_carryover_test`,
  `location_service_test`, `setup_service_test`. They move with the dependent
  capability.
- Outside importers to update: `server/app`, `api/dto`, `api/handler`,
  `commit`, `queue`.

## Measured shape of the storage root (2026-10-19, input to B12; re-measured 2026-12-03)

2026-10-19: one type, `DefaultRepositoryManager`, spans most of the 49 files
(161 file edges). The operation journal (`lifecycle_operation`,
`lifecycle_audit`, `operation_admission`) is its centre: the rest of the
package uses 43 of its unexported symbols, and it calls back into the
manager. The host filesystem facts (`storage_path_info_*`, `file_identity_*`,
`capacity_*`, `dirmode`, `repository_os_lock*`, `staging_durability_*`) are
the cleanest leaf: they reach back for three unexported helpers
(`decodeMountInfoPath`, `queries`, `uniqueStrings`) and four exported names.

2026-12-03 (`atlas split-report internal/storage`, darwin build, before B12):
44 files, 13,866 lines, 197 file-to-file edges, one 33-file cycle; 21 files
depend on `repo_manager.go` and 75 edges name `DefaultRepositoryManager`
symbols. A host-filesystem cluster (`storage_path_info*`, `capacity_group`,
`file_identity_*`, `dirmode`, `repository_os_lock*`,
`staging_durability_*`; 826 lines on darwin) is reached for 11 unexported
symbols and reaches back only for `cloudSyncProvider`, `decodeMountInfoPath`,
and the two methods of `OSRepositoryLockProvider`; `capacity_guard.go` is a
`DefaultRepositoryManager` method set, not a fact, and stays. The journal
cluster (1,416 lines) would export 47 unexported symbols and import 16 back,
including manager methods (`claimRuntimeStoragePath`, `finishVolumeRekey`,
`recoverAdoptPrimaryOperation`), so it is not a leaf.

B12 cut the host filesystem facts into `storage/hostfs`, taking the two
back-references with them (`CloudSyncProvider`, and the mount-table reader
as `IsLinuxMountPoint`); the lock-file naming and `OSRepositoryLockProvider`
stay in storage; `dirmode.go`, a one-line wrapper, became direct calls to
`fsprivacy.ApplyDirectoryMode`. After B12: storage root 37 files, 13,000
lines (package-size ceiling 14,228 → 13,000), 171 edges, a 26-file cycle,
and no platform-specific production file; `hostfs` 19 files, 1,355 lines
across all platforms (10 files, 970 lines, 9 edges on darwin), importing
only `storage/layout`. The journal and the `DefaultRepositoryManager` centre
are unchanged; splitting them is a design change (journal recovery calls
back into every lifecycle command), not a move.

## Execution phases

| # | Session | Plan |
| --- | --- | --- |
| A1–A4 | Atlas becomes the only architecture gate | [atlas-rules.md](atlas-rules.md) |
| B1 | Infrastructure moves: `utils/*` → `media/` (`memory`, `sysproc` → `foundation/`, `upload` → `ingest/`); `db/*` → `catalog/` (`db` root becomes package `catalog`, `sqlitespike` becomes `conformance`); work packages → `work/` (`workqos` → `work/qos`); `queue` `processors` `commit` `sourcing` `cloud` → `ingest/`; `httporigin` `servertransport` → `api/`; `artifact` → `storage/artifact`; `logging` `version` `secretbox` `settings` `testutil` → `foundation/`; `platform/fsprivacy` → `foundation/`, `platform/sqliteuri` → `catalog/` (only `db` imports it), and `server/platform` is gone. Import paths only, apart from the `catalog`, `conformance`, and `qos` package renames. Groups match paths in `atlas.yaml` | this plan |
| B2 | Typed catalog handles: `catalogtx.Reader` and `catalogtx.Writer` in every constructor that takes `*sql.DB` today; the wiring snippet checks left after A3 become compile errors and are deleted. `catalog` builds the River driver that `queue_setup.go` builds today. Database boundary rule 1 becomes an Atlas rule, and the rule 4 call-site ceilings are recorded | this plan |
| B3 | `music`, `species` out of `service` | this plan |
| B4 | `auth` | this plan |
| B5 | `system`, `lumen` | this plan |
| B6 | `places`, `people` (`optionalStringFromSQLiteUUID` → `catalog/dbtypes`) | this plan |
| B7 | `search/indexing` (moves `ErrSemanticSearchUnavailable`; merges `classify`) | this plan |
| B8 | `duplicates`, `stacks`, `sharing`; the remainder becomes `assets`; `internal/service` is deleted | this plan |
| B9 | OpenAPI schema names and the spec tool: `tools/openapi` replaces `tools/openapinormalize` (same Problem schemas), drops the package prefix from every schema name, fails on a collision, and gains `diff --base <ref>`, a semantic contract diff that proves this PR renames only. One Web codemod over the 228 hand-written `components["schemas"]["pkg.Name"]` references | this plan |
| B10 | Huma foundation ("HTTP layer on Huma"): `api/httpx` (Huma config, Problem mapping, principal, body limits, Problem response declarations, session cookies, pagination parsing); the spec tool merges Huma operations into the swag document; router split by capability; Atlas rules confine Huma imports to `internal/api` and `server/app`, and gin and `humagin` imports to the `api` root package, `api/httpx`, and `server/app`. Pilot, 11 operations: `api/system` (health, setup, settings, capabilities), `api/species`, `api/places`. Health (found at B5): the served `/api/v1/health*` routes are inline closures in `api/router.go` that `atlas.yaml` lists under `undocumentedRoutes`, while `swagger.yaml` documents `/api/v1/health` from the dead `handler.HealthHandler` (never constructed or routed); B10 decides the one documented health contract, deletes `health_handler.go`, and lists the change under "Contract changes" | this plan |
| B11a–g | One transport package per capability on Huma (operations and their request/response types), one PR each: (a) `auth` with users, MFA, passkeys, sessions, 28 operations; (b) `music`, `sharing`, 40; (c) `people`, `stacks`, `duplicates`, `search` (indexing, classifier), 29; (d) `assets` JSON operations (assets, albums, metadata, lifecycle, stats), 40; (e) `assets` streams (query, media Range, upload with SSE), 25; (f) `storage` (repositories, scans, host actions) and backup into `api/system`, 34; (g) `cloud`, `event`, `agent` (SSE, pins), queue into `api/system`, 50 | this plan |
| B11h | swag is deleted: `swaggo/swag`, `gin-swagger`, `swaggo/files`, `server/docs/docs.go`, the general-info annotations in `cmd/main.go`, the `tools:swag` target, and the merge step. `api/handler` and `api/dto` are gone. Huma serves the live spec and docs in place of `/swagger/*any`. Database boundary rule 2 holds for all of `api/` and `server/app`. `CLAUDE.md`, `CONTRIBUTING.md`, `lumilio-api-contract-change`, and the developer OpenAPI page in `site/docs` describe the Huma workflow | this plan |
| B12 | Storage root split, cut chosen from `atlas split-report` (host filesystem facts first) | this plan |
| B13 | Generated rows leave capability APIs (database boundary rule 3), one PR per capability, after B9 and, for `storage`, after B12: domain types and unexported row mappers in the capability, every importer updated, its ceiling set to zero. The first PR splits `dbtypes` (codecs stay in `catalog/dbtypes`, vocabulary moves to capability-named leaf packages) and replaces the `atlas.yaml` exceptions with rule 5 | this plan |
| B14 | Tighten size ceilings to the new reality; extract decisions; complete both plans | this plan |

Recipe for each `service` session (B3–B8):

1. Run `atlas split-report internal/service`; confirm the capability's files
   have no cycle with the remainder. A new cycle is a design question.
2. Move the files to `internal/<capability>/` with `package <capability>`,
   rename stuttering types and constructors (`FaceService` → `Service`,
   `NewFaceService` → `New`), and apply only the fixes this plan lists.
3. Move the tests with their files; a spanning test goes with the dependent
   capability.
4. Update every importer; declare the capability's edges and size ceiling in
   `atlas.yaml`.
5. Attach the movecheck report to the PR.

Recipe for each transport session (B10–B11g):

1. Create `api/<capability>` with `Register(api huma.API, deps)`. Move the
   capability's request and response types out of `api/dto` and
   `api/handler` into it, keeping their Go type names, which are now the
   schema names.
2. Rewrite each handler as `func(ctx, *Input) (*Output, error)`, delete its
   swag annotations, and declare its Problems, body limits, and security
   through `httpx`. The handler calls its capability, never `catalog/repo` or
   a `catalogtx` SQL method; the capability's `api/dto` converters from
   generated rows are deleted, and response types map from capability types
   (database boundary rule 2).
3. Rewrite the capability's `gin.CreateTestContext` tests to drive the
   router or `humatest`.
4. Run `task dto`. Put the `tools/openapi diff --base origin/dev` output in
   the PR body, list every contract change with its reason, and run the
   capability's E2E slice.

What B10 settled for every B11 session (`api/system`, `api/places`, and
`api/species` are the worked examples):

- **Operation.** `httpx.Register(api, httpx.Operation{…}, handler)` with
  the route's full path in `{param}` form, the swag `@Summary`,
  `@Description`, `@Tags`, and `@Success` description, `Problems` from the
  `@Failure` lines (status and description), and `Guards` copied in the
  exact order the gin route ran them (group `Use` first, then the route's
  own middleware). `Auth` in the guards documents `BearerAuth`. Add every
  migrated route with its guards to `internal/api/operations_test.go`.
- **Errors.** Return `httpx.Fail(ctx, problem.…)` for a chosen Problem; a
  plain error is the about:blank 500 with the cause on the request log, as
  `api.Internal(err)` was. The busy mapping and Retry-After are applied for
  both. Huma's own validation failures are the about:blank 400.
- **Principal.** `httpx.Principal`, `httpx.RequirePrincipal`, and
  `httpx.OwnerScope` replace `currentUserFromContext`, `requireCurrentUser`,
  and `ownerScopeID`; the auth middleware puts the user in the request
  context.
- **Types.** Move request and response types from `api/dto` into the
  transport package (`types.go`), keeping their names. A type still named by
  a swag annotation of an unmigrated handler stays in `api/dto`; the spec
  merge accepts a schema both generators emit when it is the same Go type,
  and Huma's rendering wins. Gin `binding` rules do not run under Huma:
  translate each into a schema constraint (`required` on a string →
  `minLength:"1"`, `min`/`max` → `minimum`/`maximum`, `oneof` → `enum`).
  Every swag `enums` tag already carries a matching Huma `enum` tag; drop
  `enums` from a type once only Huma renders it (B11h drops the rest). A request field without `omitempty` is required under
  Huma: add `required:"false"` where the handler accepts its absence. Query
  and path parameters are input-struct fields with `query`/`path`,
  `default`, `minimum`, and `maximum` tags mirroring the old parse helpers.
- **Dependencies.** `Register(api huma.API, deps)` keeps its dependencies in
  closures and touches none of them until a request arrives (the spec
  export registers with zero deps). Add the package to
  `api.RegisterOperations` and its deps to `api.Operations`, delete the
  migrated controller interface methods and gin routes, and rewire
  `server/app`.
- **Tests.** Handler tests use `humatest.New(t, httpx.Config())` plus the
  package's `Register`; principals go in through a Huma middleware calling
  `httpx.WithPrincipal`.
- **Contract diff.** `tools/openapi diff` groups changes: required flags,
  closed objects, formats, documentation, and "other". Explain the groups in
  the PR body and every "other" line individually. Expected "other" lines
  are schema constraints the handler already enforced, `security` on routes
  behind `Auth`, and the removal of the empty `requestBody` swag documented
  for a GET. Required flags that now match what the Server always sends can
  break Web test fixtures that build partial objects; complete the
  fixtures.
- **Deferred to their first consumer.** A shared pagination input (the
  first session that has two operations with the same paging bounds) was not
  built in B10, which had no consumer.
- **What B11a added for later sessions.** The guards' gin middleware lives
  in the `api` root (`AuthGuards`; `CurrentUserKey` and `UserIDKey` stay for
  the gin handlers until B11h). `httpx.SuccessResponse` replaces
  `api.SuccessResponse`, so both generators emit one Go type.
  `httpx.FailWith` answers a Problem with extra headers (a cleared cookie),
  and a rate-limited Problem carries its Retry-After.
  `httpx.RequestOrigin` gives an operation the resolved request origin.
  Cookies and headers are embedded input structs (`cookie:`, `header:`);
  a response sets cookies through a `SetCookie []http.Cookie` field tagged
  `header:"Set-Cookie"`. The session-cookie helpers and the auth rate
  limiter live in `api/auth`, their only consumer. Huma parses the body
  before the operation runs, so a malformed body is a 400 that no longer
  spends a rate-limit attempt.
- **What B11b added for later sessions.** A file response is an ordinary
  operation whose output is `httpx.Stream(func(w, r))`, a
  `*huma.StreamResponse` that runs the gin-era writer (`http.ServeContent`,
  a zip writer, a redirect) on the raw request and writer, behind gin and
  under humatest alike; a Problem returned before the stream is still a
  Problem. `Operation.Stream` documents the success response as binary
  content of the listed media types, and `Operation.Responses` adds
  body-less responses (a 307). `api/assetfiles` holds the asset-media
  helpers the share and asset operations both use (pinned web variants,
  audio Content-Type, zip entries) for B11e. `locations.OpenPrivate` opens
  a Repository-private file (a thumbnail) by Repository ID and tells an
  unresolved Repository (`ErrRepositoryUnresolved`) apart from a missing
  file, so the transport needs no `catalog/repo`. A transport that must
  pass a `repo` row between service calls without naming the type does so
  through small generic helpers (`api/sharing` `resolve`, `resolveAsset`).
  Shared paging bounds stay package-local (`api/music` `Page`): Huma tags
  cannot be parameterized across packages. An optional JSON body is a
  pointer field; a `required:"false"` value body is still required at run
  time.
- **What B11c added for later sessions.** `api/assetquery` holds the
  asset-wall browse helpers (`Build`, `NormalizePagination`, the
  `Validate*` checks, `ScopeToOwner`, `BrowseResponse`, `BrowseItems`)
  that the gin asset handlers, `api/assettimeline`, and `api/people` share;
  it imports neither gin nor Huma, so B11e reuses it as is.
  `Operation.SkipValidateBody` decodes a gin-era request type whose accepted
  JSON is wider than its schema (`AssetQueryRequestDTO`: date-only bounds,
  the legacy filename `mode`, case-insensitive sort and stack mode, clamped
  paging) without schema validation; the operation validates it, as gin
  did. `AssetDTO.TransformSchema` renders `specific_metadata` as the
  photo/video/audio `oneOf` and, while `AssetDetailDTO` (which embeds it)
  is still swag-documented, clears `required` and `nullable` so the two
  agree; B11d deletes that second half when it moves `AssetDetailDTO`, and
  the Web adopts the required fields for both at once.
  `duplicates.Service.MemberAssets` loads a group's member Assets, so the
  transport needs no `catalog/repo` query.
- **What B11d added for later sessions.** humatest routes through
  `humaflow`, which matches in registration order (gin does not), so a
  package registers its static paths (`/assets/tags`,
  `/assets/trash-holds`) before `/assets/{id}`. `api/assets` holds the
  Asset access checks the remaining Asset operations repeat (`accessible`,
  `ownerAccess`, `sameOwner`, `RepositoryScope`); `assets.Service`
  answers `GetAssetDetail`, `Availability`, `DeleteImpact`,
  `CheckRepository`, and `GetContent`, so the transport reads no
  generated row type. Albums and statistics are the `assets/albums` and
  `assets/stats` subpackages, keeping `assets` under its package-size
  ceiling. The Web builds complete contract objects with `@test/assets`
  (`assetFixture`, `albumFixture`) instead of casting partial ones.
- **What B11e added for later sessions.** An operation that reads its own
  body embeds `httpx.RequestBody`: its resolver hands the operation the raw
  `*http.Request` before the body is read, wrapped in
  `http.MaxBytesReader` when the operation sets `MaxBodyBytes` (a multipart
  upload streams; `-1` keeps gin's no-limit). `Operation.Request` documents
  such a body (multipart fields), set after `huma.Register` so Huma does
  not try to read it. `httpx.EventStream` serves server-sent events: it
  sets the event-stream headers, writes `event:`/`data:` frames as JSON,
  and flushes each. `problem.Reference` is a named schema
  (`ProblemReference`) so a DTO can embed it. Backticks in an operation
  description break the generated `docs.go`; write plain prose. Upload
  admission, staging, precheck and receipt reads moved into
  `ingest/upload.Service`; the asset search helpers the Agent pins share
  (`ValidateEnhancementMode`, `RejectSearchStackMode`, `SearchResponse`)
  are in `api/assetquery`. humatest's own request helpers read the whole
  body to log it, so a test of a streamed body serves the handler
  `humatest.New` returns directly.
- **What B11f added for later sessions.** Huma binds no field of an
  embedded struct whose type is unexported: every input struct spells its
  own path and header fields. `httpx.JSONStream` with `Operation.StreamJSON`
  writes and flushes a JSON response before a follow-up runs (the backup
  restore restarts the runtime after its receipt is on the wire). A refusal
  that must carry a header uses `httpx.FailWith`; the storage commands echo
  `Idempotency-Key` that way. An `omitempty,oneof` field has no schema enum
  (an empty value stays valid) and is checked in the handler. Boundary
  tests that scanned `api/dto` for wire types must also scan the transport
  package's `types.go` once the types move.
- **What B11g added for later sessions.** `api/dto` and `api/handler` are
  gone; the only gin routes left are the swag UI (`/swagger/*any`, B11h)
  and the SPA fallback. `httpx.EventStreamOptions` adds response headers to
  an event stream (`X-Accel-Buffering: no`) and an `Unsupported` callback
  that releases work when the writer cannot flush (the Agent run is
  cancelled). `api/agent` wraps it in a `sender` that keeps the gin-era
  frames (`{}` for nil, the marshal-error frame, no write after the client
  leaves). The SQL the transport ran moved into its capability:
  `processing.Reader.Deliveries` with `ClampErrorSamples` (River queue
  activity), and `event.Service` `ListIDs`, `UpdateUserState`,
  `RequestRebuild`, `RebuildStatus`, `SetRebuildPaused`, `PendingRebuild`,
  and `ShareSnapshot`. `api.RequireLLMAgentEnabled` and
  `api.RequireAppInitialized` are gin middleware in the `api` root;
  `CurrentUserKey` and `UserIDKey` are deleted (no reader was left).
  `api/assetquery` owns the shared asset and stack DTOs, the music and
  share DTOs moved to `api/music` and `api/sharing`. With every operation
  on Huma, swag emits no schema, so `tools/openapi` creates
  `components.schemas` before merging. A ref returned as a typed nil
  `*ref.Error` must not be assigned to an `error` variable. Web helpers
  that tolerated sparse objects take `Partial<DTO>` once the fields are
  required.
- **What B11h added.** swag is gone (`swaggo/*` modules, `server/docs/docs.go`,
  the `cmd/main.go` general info, `tools:swag` and the `tools:install` target
  that only ran it, the `/swagger/*any` route). `httpx.Config` carries the
  info block and the `BearerAuth` scheme and sets Huma's `OpenAPIPath`
  (`/api/openapi`, served as `.json`, `.yaml`, `-3.0.json`, `-3.0.yaml`) and
  `DocsPath` (`/api/docs`, Swagger UI loaded from unpkg); `SchemasPath` stays
  empty because only the removed `$schema` link hook points at it. Like the
  swag UI they are public, served in every mode, and run behind the global
  middleware only (no guard, no setup gate); they are under `/api`, so the SPA
  fallback never shadows them. `api.RegisterOperations` finishes the document
  (`documentProblems`, moved from `tools/openapi`: the Problem unions, the
  busy 503, no Huma `default` error), so the live spec and
  `server/docs/swagger.yaml` are one document; `tools/openapi export` only
  writes it with sorted keys. Huma prunes unreferenced component schemas.
  Database boundary rule 2 is the Atlas rule `transport-sql`: nothing under
  `api/` or in `server/app` calls a generated query (`(*repo.Queries).*`, a
  new method-set target form) or a `catalogtx` statement or transaction
  method; holding a handle and passing it on (wiring, `Reader.Statements()`)
  stays allowed. Rule 2 is complete since B13m: its import clause is the
  Atlas rule `transport-rows` (nothing under `api/` or in `server/app`
  imports `catalog/repo`, production files only). Its
  three findings moved: the runtime diagnostic queries to
  `processing.ReadCatalogPipeline`/`ReadMacroQueue`, the post-restore user
  check to `auth.UserService.CountUsers`.
- **Atlas.** `huma-imports` and `gin-imports` confine the libraries; the
  `gin-imports` exception list only shrinks; since B11g it is the `api`
  root, `api/httpx`, and `server/app`.

## B13 sessions (measured 2026-12-03, B13a)

B13a split `dbtypes` and landed rules 3 and 5 as Atlas rules.

- **Split.** `catalog/dbtypes` keeps the column codecs (`Timestamp`,
  `JSON`, `UUIDs`, `Strings`, `Vector`, the `…JSONParam` encoders). The
  vocabulary moved to its owner, keeping every Go type name, so no OpenAPI
  schema name, JSON shape, or stored value changed:
  `media/assetmeta` (new leaf: `AssetType`, `SpecificMetadata`, the
  photo/video/audio metadata, `CommonMetadata`, `MarshalMeta`,
  `StackKind`); `storage/storagestate` (new leaf: `RepoRole`,
  `RepositoryReachability`, `RepositoryActivity`, `StorageLocationKind`,
  `StorageLocationStatus`); the face payloads to `people`, the OCR
  `BoundingBox` to `search/indexing`, `SpeciesPredictionMeta` to
  `species`. A type `catalog/repo` names goes to a leaf (it cannot import a
  capability root); a type only capabilities use goes to the owner's
  package. The asset vocabulary sits under `media`, not `assets`, because
  `media/exif` and `media/file` produce it and `media` is below `catalog`;
  `StackKind` joined it because `assets` and the Agent read it and `stacks`
  writes it, so a `stacks` package would have added two capability edges.
  Dead code went with the split: `FaceDemographics`, `FaceClusterMeta`,
  `SerializeJSON`, `DeserializeJSON`, `OCRTextItemMeta`, `Position`,
  `ClassifyResultMeta`, `ClassificationMeta`, `ClassifyStats`,
  `repo.Asset.SetPhotoMetadata`, and the storage root's `uniqueStrings`.
  New group edges: `music → media` and `stacks → media` (both downward,
  for `assetmeta`); `people`, `species`, `music`, and `duplicates` no
  longer use `foundation`.
- **Rule 5** is `catalog-repo-leaves` (`leaf_imports`): every module
  `catalog/repo` imports must reach nothing beyond its own group and
  `foundation`, and such an import needs no `uses` entry. "Imports no other
  `server` package" read literally would exclude `storage/repocfg`
  (→ `storage/marker` → `storage/layout` → `foundation/fsprivacy`),
  `storage/pathsemantics` (→ `layout`), and `media/file` (→ `assetmeta`),
  none of which can reach a capability; the group-local reading keeps the
  guarantee (no capability, nothing that imports `catalog`) without moving
  storage marker I/O. The Atlas `exceptions:` mechanism is deleted, so
  `atlas.yaml` cannot list one again.
- **Rule 3** is `capability-rows` (`budgets`, measure `exported-types`):
  per package, the exported functions, methods, struct fields, interface
  methods, variables, and type declarations whose types name a
  `catalog/repo` type other than the query handles (`Queries`, `Querier`,
  `DBTX`), which the `…Tx` writers take by design and rule 2 already lets
  wiring name. Scope: every package of the capability groups (`agent`,
  `assets`, `auth`, `duplicates`, `event`, `lifecycle`, `llm`, `lumen`,
  `music`, `people`, `places`, `search`, `sharing`, `species`, `stacks`,
  `storage`, `system`), not only roots: the Agent has no root package, and
  public subpackages (`assets/stats`, `search/indexing`, `storage/scan`)
  hand rows to other groups exactly as a root would. `storage/testfixture`
  is excepted (it builds rows for tests); a capability's future
  `internal/` packages get an `except` entry. `catalog`, `work`, `ingest`,
  and the transport are not capabilities: `catalog` owns the rows, `work`
  is catalog-owned vocabulary, `ingest` writes rows by design, and rule 2
  covers `api/` and `server/app`.

Ceilings at B13a (165 mentions): `storage` 78 (root 65, `scan` 7,
`locations` 4, `artifact` 1, `recovery` 1), `assets` 28 (root 22, `stats`
5, `albums` 1), `agent` 21 (`core` 17, `pins` 4), `sharing` 10, `people`
9, `species` 6, `search` 5 (root 3, `indexing` 2), `duplicates` 4,
`auth` 2, `stacks` 1 (`repo.StackRelation`, hand-written vocabulary in
`catalog/repo`), `system` 1; every other capability package is at zero.

Order of the remaining sessions, consumers before producers along the
capability graph, so that when a capability's PR lands every capability
that reads its rows already speaks its own types and only unexported
mappers and transport code change:

| Session | Capability | Mentions |
| --- | --- | --- |
| B13b (done, #326) | `sharing` | 10 → 0 |
| B13c (done, #327) | `agent` | 21 → 0 |
| B13d (done, #328) | `assets` | 28 → 0 |
| B13e (done, #329) | `search` | 5 → 0 |
| B13f (done, #330) | `people` | 9 → 0 |
| B13g (done, #332) | `species` | 6 → 0 |
| B13h (done, #333) | `stacks` (moves `StackRelation` and `InitialMediaRelation` out of `catalog/repo`) | 1 → 0 |
| B13i (done, #335) | `duplicates` | 4 → 0 |
| B13j (done, #334) | `system` | 1 → 0 |
| B13k (done, #336) | `auth` | 2 → 0 |
| B13l (done, #337) | `storage` (after B12) | 78 → 0 |
| B13m (done, #B13M_PR) | Rule 2's import clause | — |

B13d left one path on rows: `duplicates.Service.MemberAssets` still
answers `repo.Asset`, and `duplicates` may not import `assets`, so
transport maps it with `assetquery.RowToAssetDTO`, which builds an
`assets.Asset` and renders it through `ToAssetDTO`. An exported row mapper
in `assets` would itself count under rule 3. `RowToAssetDTO` goes at B13i.
`core.Asset` (B13c) has exactly the fields of `assets.Asset`, so
`api/agent` converts it (`assets.Asset(row)`) and reuses `ToAssetDTO`; its
duplicate mapper is gone.
`assets.RepositoryWork` became a function type wired in `server/app`,
because storage's `BeginRepositoryWork` still answered `*repo.Repository`;
B13l made it an interface the repository manager satisfies.

B13e: the aggregate search answers a ranked page of Asset IDs
(`search.Response.AssetIDs`) and `assets` loads them with its own
`hydrateAssetsInOrder`, so search's `HydrateAssets` is gone; `search`
cannot import `assets` (`assets → search`). The resolved embedding space is
`search.EmbeddingSpace`, mapped from the row inside `search/indexing`.

B13f: seven of `people`'s nine mentions were `Service` methods with no
caller and were deleted; `RenamePerson` answers only `error`.
`PublishFaceCrops` took the repository ID and a
`people.OpenCropRepository` opener, because storage's `OpenContext` still
took `repo.Repository`; B13l deleted the opener and `PublishFaceCrops`
takes the `RepositoryFSFactory` and a `storage.Repository` again.

B13g: `species.Service` and `New` had no caller (asset detail reads
predictions through the `assets` detail query as `SpeciesPredictionMeta`,
and `api/species` uses only `ReferenceService`), so they were deleted with
their six row-naming methods rather than converted; `species` now exports
only the `…Tx` writers, the prediction payload, and the reference lookup.

B13h: `repo.StackRelation` and `repo.InitialMediaRelation` became
`stacks.Relation` and `stacks.InitialRelation` (same stored strings). No
sqlc column names the type, so it needed no leaf; `ingest/processors` calls
`stacks` over the existing `ingest → stacks` edge, and `catalog/repo` no
longer imports `media/file`.

B13i: duplicate reads answer `duplicates.Group`, `Member`, and `Edge`
(only the fields transport reads; owner and row timestamps stay inside),
and `MemberAssets` answers `duplicates.Asset`, which has exactly the fields
of `assets.Asset`, so `api/duplicates` converts it (`assets.Asset(a)`) and
renders it through `ToAssetDTO`, as `api/agent` does with `core.Asset`;
`duplicates` still does not import `assets`. `RowToAssetDTO` is gone and
`api/assetquery` no longer imports `catalog/repo`.

B13j: `system`'s one mention was `NormalizeStoredGeocoding(repo.Setting)`,
which only `places` called, on a settings row it had already read itself
(it also reads `GeocodingRevision` from the same row). The mapper became
unexported in both packages: `places` maps its own read of the geocoding
columns, so `places` no longer imports `system` and the group edge
`places → system` was removed from `atlas.yaml`.

B13k: `auth` already answered its own account type, `UserResponse`; the
row mapper became the unexported `toUserResponse`, and `BreakGlassReset`
answers the reset account as a `UserResponse` (`server/app` logs only its
username). No new type was needed.

B13l: `storage` speaks `Repository` (identity, root, marker config, state,
role, Storage Location, and name comparison rule; no row timestamps, which
no consumer read) and `StorageLocation`, mapped by unexported functions in
`records.go`. Other capabilities read a Repository through
`storage.ReadRepository`, `ReadPrimaryRepository`, and `ReadRepositories`,
which take unexported one-method reader interfaces, so ingest's and
`locations`' narrow readers and their test fakes keep working and the one
mapper stays in `storage` (the rule does not look inside a named type, as
with `scan.NewWatcher`). `scan` answers `Run` for a scan (times as UTC
`time.Time`, NULL as nil, cancellation as a bool) and `StatTuple` with
`SameTuple` for `trash`; `SemanticsOf` was deleted for
`storage.RepositoryVolumeRule`. `locations.OpenedMedia.Entry` became
unexported. `EnsurePrimaryRepository` (no caller) was deleted and
`GetRepositoryByPath` became unexported. To stay under the root's
`package-size` ceiling, admission moved to `storage/admission`
(`OpenOriginal`, `Upload`, `CheckUpload`, `Decision`, `WriteFacts`, the
reason codes, and the upload sentinels). `storage/testfixture` answers a
`storage.Repository`. The storage wire JSON is pinned in
`api/storage/wire_pin_test.go` with strings produced by the old row
mapping. No group edge changed.

B13j and B13k are small enough to share one PR if the owner prefers. B13m
turns "nothing under `api/` and in `server/app` imports `catalog/repo`" into
an import rule once every ceiling is zero. At B13a `api/` imported `repo` in
ten production files, all for row types the capabilities above still
exported (`repo.Asset`, `Repository`, `RepositoryScan`, `ShareLink`,
`AgentPin`), plus `repo.CloudCredential` and `CloudImportRun` from
`ingest/cloud`, which rule 3 does not cover, so B13m maps those too.
After B13l only `api/cloud` (those two cloud rows) remained, and
`server/app` named `*repo.Queries` in wiring (the `scan.Config.Activate`
closure, `initMLServices`).

B13m: `ingest/cloud` answers `Credential` (no secret, identity hash, or
session directory), `ImportRun` (no resume link or error text), and
`Binding` (no Repository or credential ID, no row timestamps), only the
fields transport reads, mapped by unexported functions in `records.go`
(an empty, invalid, or `{}` config is nil, an unset time zero or nil, a
NULL last run nil, as the transport rendered them). `CloudSyncService`,
`CreateCloudCredentialResult`, `RepositoryCloudSource`, and
`RepositoryCloudStatus` speak them; the provider plumbing inside the
package (`CredentialProvider.NewImporter`, `CredentialChallengeInput`)
stays on rows, since `ingest` writes rows by design. The cloud wire JSON
is pinned in `api/cloud/wire_pin_test.go` with strings produced by the old
row mapping. `server/app` passes `assets.ApplyAssetActivationTx` as the
existing `scan.ActivateFunc` and hands `initMLServices` the `*catalog.DB`,
reading `Queries`, `Writer`, and `Reader` from it, so neither names a
`repo` type. The import clause is the Atlas rule `transport-rows`
(`forbid_imports` from `server/internal/api/**` and `server/app`). Atlas
facts cover production files only, and so does the rule: tests in
`api/agent`, `api/assets`, `api/uploads`, and `server/app` still import
`catalog/repo` to seed rows, stub an `ingest` interface that answers a
row, or read an album type constant; rule 2 is about what transport maps
and wiring names, not how tests build fixtures. No group edge changed.

## Validation boundaries

- `internal/service`, `internal/utils`, `internal/db`, `internal/api/handler`,
  `internal/api/dto`, `server/platform`, `server/tools/architecturecheck`,
  `server/tools/openapinormalize`, and `server/docs/docs.go` no longer exist;
  no swag annotation or `swaggo` module remains.
- The database boundary holds: no package outside `catalog` imports an
  engine driver or holds `*sql.DB`; nothing under `api/` and nothing in
  `server/app` imports `catalog/repo`; every B13 ceiling is zero;
  `catalog/repo` imports only `catalog/dbtypes` and leaf packages, and
  `atlas.yaml` has no `exceptions`; no package's hand-written SQL call sites
  exceed its B2 ceiling.
- Only the `api` root package, `api/httpx`, and `server/app` import gin or
  `humagin`.
- Every Server package's Atlas group is its path. The layer graph is the
  eight layers above plus a declared, acyclic capability graph, with every
  edge used.
- No capability imports `ingest`, `api`, or `net/http`; no constructor
  outside `catalog` takes `*sql.DB`.
- No package exceeds its recorded size ceiling; a new package's ceiling is
  5,000 production lines.
- OpenAPI schema names equal Go type names with no package prefix. Every
  operation, streams included, is registered through Huma. Apart from the B9
  rename and the contract changes listed in B10–B11g PR bodies, the contract
  is identical to the base of each PR.
- `task test`, `task verify:generated`, `task desktop:test`, and the E2E
  slices are green on the final head; every cross-cutting invariant in
  `docs/architecture.md` names a rule or test that Atlas resolves.
