# Decision: SQLite stays inside the catalog, and generated rows stay inside their capability

Status: implemented 2026-12-03. Decided 2026-10-28 (owner review of the
server-structure plan) and landed in rc.1 steps B2 (#276, rules 1 and 4),
B11h (#323, rule 2's SQL clause), B13a (#325, `dbtypes` split, rules 3 and
5), B13b–l (#326–#337, rule 3 per capability), and B13m (#338, rule 2's
import clause); B14 deleted the 108 sqlc queries left without a caller.
Part of the [capability layers](2026-12-03-server-capability-layers.md)
structure.

## Problem

Measured on `781515c7` (2026-10-28): generated sqlc rows reached every
layer. Non-test references to `repo.*` outside `internal/db`: `service` 849,
`storage` 512, `api/handler` 200, `agent` 160, `cloud` 95. Five handlers held
`*repo.Queries` directly, and `api/dto` converted generated rows
(`ToAssetDTO(repo.Asset)`, `ToShareLinkDTO(repo.ShareLink)`), so a query
change was an API change. About 250 hand-written SQL call sites through
`catalogtx` lived outside `internal/db` (`event` 65, `storage` 31, `commit`
30, `service` 28, `api/handler` 18, …), and `internal/queue` built the
`riversqlite` River driver itself. Constructors took `*sql.DB`, so whether a
read used the writer or a query-only reader was a variable name that
`architecturecheck` matched as text.

## Decision

SQLite is the only engine and an implementation detail of `catalog`. The
boundary confines it; it does not abstract it. Five rules, each a
type-resolved Atlas rule:

1. **Engine drivers and `*sql.DB` only under `catalog/`**
   (`catalog-engine-drivers`, `catalog-sql-handles`). `catalog` builds the
   River driver and hands it to `ingest/queue`. Every constructor above the
   catalog takes `catalogtx.Reader` or `catalogtx.Writer`, so the pool a read
   or write uses is a type (`Reader.Statements()` for an unnamed read).
2. **Transport and the composition root run no SQL and name no generated
   type.** Nothing under `api/` or in `server/app` calls a generated query
   or a `catalogtx` statement or transaction method (`transport-sql`), or
   imports `catalog/repo` (`transport-rows`, production files only; tests
   may seed rows). Holding a handle and passing it on is wiring and stays
   allowed. Transport maps capability types only; the SQL it once ran moved
   into its owner (`event.Service`, `processing.Reader`).
3. **A capability's exported API never names a generated row**
   (`capability-rows`). Rows become capability types in unexported mappers
   inside the capability (`records.go` in `storage` and `ingest/cloud`).
   The query handles (`Queries`, `Querier`, `DBTX`) stay nameable, since the
   commit coordinator hands the `…Tx` writers the transaction's query set.
   Scope: every package of the capability groups; `storage/testfixture` is
   excepted. Every ceiling reached zero in its B13 session (165 mentions at
   B13a). `catalog`, `work`, `ingest`, and the transport are not
   capabilities: `catalog` owns the rows, `work` is catalog-owned
   vocabulary, `ingest` writes rows by design, and rule 2 covers `api/` and
   `server/app`.
4. **Hand-written SQL only shrinks** (`catalog-sql-sites`). It is allowed in
   `catalog`, `work`, capabilities, and `ingest`, on tables they own (the
   `tables` rules), and each package's call sites are a ceiling in
   `docs/atlas/atlas.lock.json` that `task atlas:lock` only lowers. New SQL
   is a sqlc query unless it is chosen at run time (`search/filter_sql.go`).
   A move between packages carries its call sites; the total fell from 231
   at B2 to 226 at B14.
5. **`catalog/repo` imports only column codecs and leaves**
   (`catalog-repo-leaves`): every module it imports reaches nothing beyond
   its own group and `foundation`, and needs no `uses` entry. This replaces
   the per-package `exceptions:` that `atlas.yaml` once listed; the
   mechanism is deleted.

- **Query layer: one sqlc package plus table ownership.** `catalog/repo`
  stays one generated package; the Atlas `tables` rules say which package
  may read or write each table. A capability calls its queries directly,
  with no repository interface in front.
- **`dbtypes` is column codecs only.** `catalog/dbtypes` keeps `Timestamp`,
  `JSON`, `UUIDs`, `Strings`, `Vector`, and the `…JSONParam` encoders.
  Product vocabulary moved to its owner without renaming any Go type, so no
  schema name, JSON shape, or stored value changed: `media/assetmeta`
  (`AssetType`, the per-type metadata, `StackKind`), `storage/storagestate`
  (`RepoRole`, reachability, activity, Storage Location kind and status),
  the face payloads to `people`, OCR `BoundingBox` to `search/indexing`,
  `SpeciesPredictionMeta` to `species`, and the stack relation to
  `stacks.Relation`. A type `catalog/repo` names goes to a leaf; a type
  only capabilities use goes to its owner.
- **A query with no caller is deleted.** sqlc generates every query whether
  or not anything calls it, so dead queries hide in plain sight. B14 listed
  every `-- name:` and deleted the 108 with no caller outside `catalog/repo`
  (647 → 539). Queries only tests call stay when the test checks a live
  path (seeding `CreateFaceClusterMember`, `CreateOCRTextItem`,
  `UpdateRepositoryActivity`; reading back `GetSpeciesPredictionsByAsset`).

## Alternatives considered

- **A dialect layer for SQLite and PostgreSQL.** The baseline has 91 STRICT
  tables, FTS5 and vec1 virtual tables; the query files use `unixepoch`,
  `RETURNING`, and `json_extract`/`json_each` hundreds of times; River runs
  on `riversqlite`; backups use the online backup API; `catalogtx` is
  SQLite's single-writer model. Lowest-common-denominator SQL plus a second
  River driver and backup path, for the engine the product left at
  `v1.0.0-beta`.
- **Keep transport bound to generated rows (status quo).** A query change is
  an API change.
- **Repository interfaces per capability in front of sqlc.** One
  implementation each, and the tests already run on real SQLite: a seam with
  no consumer.
- **sqlc per capability.** Duplicates shared types and generated helpers for
  no gain; table ownership is checked per table instead.
- **One domain-type pass over every capability.** Unreviewable; ceilings
  that only fall let it land one capability at a time, consumers before
  producers along the capability graph.
- **Product vocabulary in capability root packages.** `catalog/repo` would
  import them and they import `catalog/repo`: a cycle. Hence leaves.
- **Read "imports no other `server` package" literally for rule 5.** It
  would exclude `storage/repocfg` (→ `storage/marker` → `storage/layout` →
  `foundation/fsprivacy`), `storage/pathsemantics`, and `media/file`, none
  of which can reach a capability. The group-local reading keeps the
  guarantee without moving storage marker I/O.
- **Snippet checks on `app.go` wiring for read/write separation.** Bypassed
  by a renamed variable; typed handles make it a compile error.
