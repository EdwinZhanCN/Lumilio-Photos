# Decision: Atlas is the only architecture gate, and every rule is type-resolved and proven

Status: implemented 2026-12-03. Decided 2026-10-19 (owner) and landed in
rc.1 steps A1–A4 (#270–#273, 2026-11-14) of the Atlas rules plan, which
completed with the server-structure plan at B14. A4's view half is its own
record ([views verify their arrows](2026-11-14-atlas-views-verify-arrows.md)).
Supersedes the `//atlas:group` directive of the
[anchored code map decision](2026-10-01-atlas-anchored-code-map.md):
groups are now `match` paths. The rules that guard the Server's structure
are described in the [capability layers](2026-12-03-server-capability-layers.md),
[catalog database boundary](2026-12-03-catalog-database-boundary.md), and
[HTTP contract](2026-12-03-http-contract-from-go-types.md) records.

## Problem

`server/tools/architecturecheck` (2,103 lines) mixed real invariants with
text snippets of specific lines. Its `BeginTx` check allowed a call when the
receiver was *named* `writer`, `Writer`, or `snapshot`; it required 8
snippets in `db.go` and 13 required and 4 forbidden snippets in `app.go`; it
parsed the River worker set from `river.AddWorker[` text; it guarded
legacy worker names and symbols that no longer existed; and it carried
content lints (terminology, Problem usage, sqlc hazards, ffmpeg flags) that
belonged to the modules owning that content. A renamed variable bypassed a
rule, a reformatted line broke one, and nothing proved any rule could fail.
Atlas already checked group dependencies, so the repository had two
architecture gates with different soundness.

## Decision

- **One gate.** `task atlas:check` (in `task test` and the CI `generated`
  job) is the only architecture gate. `architecturecheck` and
  `task architecture:check` were deleted at A3, in the same PR that landed
  the last replacement.
- **Rules match type-resolved or parsed facts, never text.** Every rule is
  declared under `rules:` in `docs/atlas/atlas.yaml` with an `id`, a
  one-line `why`, and one kind (`group_uses`, `leaf_imports`, `calls`,
  `constructs`, `forbid_types`, `forbid_imports`, `static_sql`, `tables`,
  `tx_purity`, `budgets`, `literals`, `bounded_waits`). Targets are Go
  objects resolved through `go/types` from packages loaded the way the
  compiler builds them (CGo, build tags, the newest toolchain a module
  declares), or SQL parsed from the sqlc query files, string constants, and
  the migrations. A target that does not resolve is a problem, so a rename
  cannot silently disable a rule. Matching a line, a variable name, or a
  name suffix is a lint, and lints live in the owning package's tests.
- **Two fact layers.** Rules use typed facts of the host build (Linux in
  CI). The map facts (symbols, anchor hashes, doc links, imports, line
  counts) stay a syntactic parse of every non-test file, so generated files
  and the lock are identical on every host.
- **Every rule is proven.** `server/tools/atlas/testdata/rules/<id>/` holds
  a `violation` fixture whose findings equal its `want.txt` and a `pass`
  fixture that must be clean; `go test ./tools/atlas` fails for a declared
  rule without both.
- **Baselines and ceilings only shrink.** A new rule's existing violations
  are recorded once by symbol (`task atlas:baseline -- <id>`, owner-approved
  in the PR); `atlas check` fails on a new finding and on a stale entry, and
  `task atlas:lock` drops fixed entries and lowers ceilings but never adds or
  raises one. Keys are symbols and package paths, never lines. A `budgets`
  rule keeps an empty ceiling map once it is at zero, so it can never be
  baselined again. Between A2 and B14 no baseline grew: entries changed only
  by key renames when packages moved, `tx-purity` fell from 16 to 0, and
  `static-sql` holds its 16 run-time-built statements.
- **Runtime facts are behaviour tests, content lints are package tests.**
  The connection policy, "foreground reads never write" (tested by holding
  the writer), and the River kind catalog are tests in the packages that own
  them; product vocabulary and contract copy are `task terminology:check`
  (`server/tools/terminology`).
- **Every cross-cutting invariant names its enforcement.** `invariants:` in
  `atlas.yaml` ties each bold bullet under "Cross-cutting invariants" in
  `docs/architecture.md` to the `rule:`, `go:` test, and `task:` references
  that enforce it; a bullet without an entry or a reference that does not
  resolve fails the check.
- **Refactor tools.** `atlas split-report` (type-resolved file graph,
  crossing symbols, cycles of a proposed cut) and `atlas movecheck --base`
  (moved, renamed, and changed functions) were the evidence of every Phase B
  session.

Where each `architecturecheck` check went (A2–A3): raw transactions →
`catalog-transactions`; `DELETE FROM assets` → `asset-purge`; scan writer
budget → `tx-purity` plus `TestWriterTransactionsStayWithinTheRowBudget`;
producer capabilities → `producer-capabilities`, `catalog-handle-imports`,
`scan-index-query-set`; River snippets → `river-child-jobs`,
`execution-governor`, `execution-resources`, `river-tables`, and
`TestProductionWorkersAreTheMacroCatalog`; `db.go`/`app.go` connection
snippets → the catalog connection-policy tests and the `server/app`
writer-held tests, then compile errors once constructors took typed handles
(B2); scheduling calls in `app.go` → `scheduling-algorithms`; reconcile calls
in handlers → `storage-reconciliation`; YAML in Desktop →
`desktop-marker-parsing`; terminology and contract enum copy →
`terminology:check`; Problem usage → tests in `internal/api` and
`api/problem` (`TestEveryProblemTypeHasItsArtifacts`, the recovery
reachability test) and `web/scripts/check-source-boundaries.ts`; sqlc
hazards → `catalog/sqlc_hazards_test.go`; ffmpeg flags →
`ingest/processors/ffmpeg_flags_test.go`; storage risk literals, action
lists, and candidate risks → tests in `storage` and `internal/api`. Legacy
names, `StackMode`, raw-path method names, and the duplicate Desktop import
check were deleted.

## Alternatives considered

- **Keep `architecturecheck` beside Atlas.** Two gates of different
  soundness; its textual checks were bypassed by renames and broken by
  reformatting.
- **Port the textual checks as they were.** A text rule passes on a comment
  and misses an alias; a check that cannot resolve its target cannot tell
  when it has stopped guarding anything.
- **Per-package `exceptions:` in `atlas.yaml`.** Each one was an
  undocumented hole; rule 5 of the database boundary replaced them with the
  `leaf_imports` kind, and the mechanism is deleted.
- **Baselines that can be edited freely.** A baseline that can grow is a
  rule that can be switched off one entry at a time.
- **Fold `web/scripts/check-source-boundaries.ts` into Atlas.** It resolves
  imports with the TypeScript compiler and is already sound; it only gained
  the Web half of the Problem lint.
- **An observer-based "foreground reads never write" test.** It could not
  tell a request's writes from background work; holding the writer and
  requiring every foreground read to answer within 3 s catches both a read
  bound to the writer pool and a read that persists on the way.
