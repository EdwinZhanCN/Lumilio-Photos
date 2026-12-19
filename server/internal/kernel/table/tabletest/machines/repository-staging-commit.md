# repository-staging-commit

| | |
|---|---|
| Behaviour source | `migration/inputs/machines/repository-staging-commit.md` (old server at `44d47d07`): its Guards, Writers and Open sections stay the reference for what each transition checks and writes |
| Owner | `internal/upload` (the table is declared there with `table.New("repository-staging-commit", ...)`) |
| Kind | persisted |
| State lives in | repository_staging_commits |
| Only writer | `upload/store.StagingCommits` |
| Serialized by | the catalog writer: every transition is one write transaction (DESIGN 6.1) |

## States

| State | Meaning | Initial? | Terminal? | Cite |
| --- | --- | --- | --- | --- |
| (no row) | no instance exists (pseudo-state: the row or key is absent) | yes |  |  |
| prepared | Row created, staging bytes durable, nothing claimed | yes | no | server/internal/catalog/repo/queries/repository_staging_commits.sql:1-18 |
| committing | Claimed by a materialize attempt; target path may be set | no | no | server/internal/catalog/repo/queries/repository_staging_commits.sql:23-28 |
| committed | Bytes are at the inbox target on disk; catalog not yet written | no | no | server/internal/catalog/repo/queries/repository_staging_commits.sql:37-42 |
| quarantined | Failed with a durable code; bytes moved to `failed/` | no | yes (no UPDATE leaves it) | server/internal/catalog/repo/queries/repository_staging_commits.sql:53-59; server/internal/ingest/sourcing/materializer.go:404-424 |
| completed | Entry and asset recorded | no | yes | server/internal/catalog/repo/queries/repository_staging_commits.sql:44-51 |

Initial: `(no row)`, `prepared`.

## Events

| Event | Trigger | Cite |
| --- | --- | --- |
| create | Upload or cloud source prepared | server/internal/ingest/sourcing/materializer.go:125; server/internal/catalog/repo/queries/repository_staging_commits.sql:1-18 |
| claim | `MaterializeCommit` start (River ingest task, also retry and recovery) | server/internal/ingest/sourcing/materializer.go:160; server/internal/catalog/repo/queries/repository_staging_commits.sql:23-28 |
| set-target | Inbox target path chosen (also after a target collision re-pick) | server/internal/ingest/sourcing/materializer.go:189,250; server/internal/catalog/repo/queries/repository_staging_commits.sql:30-35 |
| mark-on-disk | Move of staging bytes to the target succeeded | server/internal/ingest/sourcing/materializer.go:286; server/internal/catalog/repo/queries/repository_staging_commits.sql:37-42 |
| complete | Asset and entry created | server/internal/ingest/sourcing/materializer.go:311; server/internal/catalog/repo/queries/repository_staging_commits.sql:44-51 |
| quarantine | One of the failure codes: unsupported_media, invalid_staging_handle, staging_content_changed, target_conflict, source_missing, staging_commit_failed. Every verdict but `unsupported_media` is preceded by one `View`: an entry recorded in the Repository for the row's content hash (present or trashed, any path) means the commit's bytes were imported, and the attempt takes `complete` instead (amendment 101). `staging_commit_failed` is never the verdict of a move whose source is absent: the attempt inspects the target again, as it does when the target exists: the row's bytes at the target are a finished move (`mark-on-disk`), another file is `target_conflict`, nothing is `source_missing` after the `View` (amendment 102, remedy a) | server/internal/ingest/sourcing/materializer.go:175,179,213,238,245,261,284 |
| crash-restart | Process dies mid-attempt; the pending ingest receipt re-drives claim; startup cleanup keeps pending staging paths | server/internal/storage/recovery/startup.go:86,147; server/internal/catalog/repo/queries/repository_staging_commits.sql:61-64 |
| repository-deleted | Cascade delete of the row | server/migrations/000001_storage_baseline.up.sql:1235-1236 |
| timeout (or external fs change) | None for the row. The staging bytes changing under it is detected at materialize and quarantined (staging_content_changed) | server/internal/ingest/sourcing/materializer.go:213 |

## Table

Cell grammar: DESIGN.md section 5. Every cell is one or more outcomes (`-> state`, `refused(...)`) and a note after ` — `.

| State | create | claim | set-target | mark-on-disk | complete | quarantine | crash-restart |
| --- | --- | --- | --- | --- | --- | --- | --- |
| (no row) | -> prepared — server/internal/catalog/repo/queries/repository_staging_commits.sql:1-18 | refused(row not found: `GetRepositoryStagingCommit` errors "load staging commit"); the caller settles the ingest receipt `failed` with code `commit_missing` in one transaction and returns (`operation-receipt` E8; the row went with its Repository; amendment 103, remedy a) — server/internal/ingest/sourcing/materializer.go:150 | refused(not-applicable) — resolved (undecided in the input): default: refuse (nothing to update). | refused(not-applicable) — resolved (undecided in the input): default: refuse (nothing to update). | refused(not-applicable) — resolved (undecided in the input): default: refuse (nothing to update). | refused(not-applicable) — resolved (undecided in the input): default: refuse (nothing to update). | -> (no row) — resolved (undecided in the input): environment event with no caller to refuse: no effect. Default: refuse (nothing to update). |
| prepared | refused(UNKNOWN: duplicate commit_id fails on the primary key; the caller handling is not read) | -> committing — server/internal/catalog/repo/queries/repository_staging_commits.sql:23-28 | -> prepared — (target_path set) server/internal/catalog/repo/queries/repository_staging_commits.sql:30-35 | -> committed — server/internal/catalog/repo/queries/repository_staging_commits.sql:37-42 | refused(status guard: not in committing/committed/completed; zero rows) — server/internal/catalog/repo/queries/repository_staging_commits.sql:44-51 | -> quarantined — server/internal/catalog/repo/queries/repository_staging_commits.sql:53-59 | -> prepared — (kept; ingest receipt re-claims) server/internal/storage/recovery/startup.go:147 |
| committing | refused(primary key) — server/migrations/000001_storage_baseline.up.sql:1234 | -> committing — (re-claim, same state) server/internal/catalog/repo/queries/repository_staging_commits.sql:23-28 | -> committing — server/internal/catalog/repo/queries/repository_staging_commits.sql:30-35 | -> committed — server/internal/catalog/repo/queries/repository_staging_commits.sql:37-42 | -> completed — server/internal/catalog/repo/queries/repository_staging_commits.sql:44-51 | -> quarantined — server/internal/catalog/repo/queries/repository_staging_commits.sql:53-59. Not when an entry for the row's content hash is recorded in this Repository (present or trashed, at any path): one `View` before every verdict but `unsupported_media` finds it, and the attempt takes `complete` with that entry and Asset instead, leaving `work/` to the sweep (amendment 101, remedy a) | -> committing — (kept; recovered only through the pending ingest receipt) server/internal/storage/recovery/startup.go:147 |
| committed | refused(primary key) — server/migrations/000001_storage_baseline.up.sql:1234 | -> committing — (REGRESSES from committed) server/internal/catalog/repo/queries/repository_staging_commits.sql:23-28 | refused(status guard: only prepared/committing) — server/internal/catalog/repo/queries/repository_staging_commits.sql:30-35 | -> committed — server/internal/catalog/repo/queries/repository_staging_commits.sql:37-42 | -> completed — server/internal/catalog/repo/queries/repository_staging_commits.sql:44-51 | -> quarantined — server/internal/catalog/repo/queries/repository_staging_commits.sql:53-59. Not when an entry for the row's content hash is recorded in this Repository (present or trashed, at any path): one `View` before every verdict but `unsupported_media` finds it, and the attempt takes `complete` with that entry and Asset instead, leaving `work/` to the sweep (amendment 101, remedy a) | -> committed — (kept) server/internal/storage/recovery/startup.go:147 |
| quarantined | refused(primary key) — server/migrations/000001_storage_baseline.up.sql:1234 | refused(materialize returns ErrStagingQuarantined before Claim) — server/internal/ingest/sourcing/materializer.go:155-157 | refused(status guard) — server/internal/catalog/repo/queries/repository_staging_commits.sql:30-35 | refused(status guard) — server/internal/catalog/repo/queries/repository_staging_commits.sql:37-42 | refused(status guard) — server/internal/catalog/repo/queries/repository_staging_commits.sql:44-51 | refused(already quarantined) — accepted open item (questions.md E): a quarantined row keeps its first failure fields. Old cell: -> quarantined (rewrites failure fields; guard is only `<> completed`) server/internal/catalog/repo/queries/repository_staging_commits.sql:53-59 | -> quarantined — (not listed as pending, so the bytes in failed/ are not protected by this query) server/internal/catalog/repo/queries/repository_staging_commits.sql:61-64 |
| completed | refused(primary key) — server/migrations/000001_storage_baseline.up.sql:1234 | refused(materialize returns the existing asset before Claim) — server/internal/ingest/sourcing/materializer.go:152-155 | refused(status guard) — server/internal/catalog/repo/queries/repository_staging_commits.sql:30-35 | refused(status guard) — server/internal/catalog/repo/queries/repository_staging_commits.sql:37-42 | -> completed — (idempotent re-complete) server/internal/catalog/repo/queries/repository_staging_commits.sql:44-51 | refused(status guard `<> completed`) — server/internal/catalog/repo/queries/repository_staging_commits.sql:53-59 | -> completed — server/internal/catalog/repo/queries/repository_staging_commits.sql:61-64 |

Added columns: events the input declares without a matrix column.

| State | repository-deleted | timeout (or external fs change) |
| --- | --- | --- |
| (no row) | -> (deleted) — added column: the row goes with its repository | -> (no row) — added column: none for the row; changed staging bytes are detected at materialize (event quarantine) |
| prepared | -> (deleted) — added column: the row goes with its repository | -> prepared — added column: none for the row; changed staging bytes are detected at materialize (event quarantine) |
| committing | -> (deleted) — added column: the row goes with its repository | -> committing — added column: none for the row; changed staging bytes are detected at materialize (event quarantine) |
| committed | -> (deleted) — added column: the row goes with its repository | -> committed — added column: none for the row; changed staging bytes are detected at materialize (event quarantine) |
| quarantined | -> (deleted) — added column: the row goes with its repository | -> quarantined — added column: none for the row; changed staging bytes are detected at materialize (event quarantine) |
| completed | -> (deleted) — added column: the row goes with its repository | -> completed — added column: none for the row; changed staging bytes are detected at materialize (event quarantine) |

## Unreachable states

None.

## Resolved cells

| State | Event | Outcome | Decided by |
|---|---|---|---|
| (no row) | set-target | `refused(not-applicable)` | default: refuse (nothing to update). [input Open; questions.md F] |
| (no row) | mark-on-disk | `refused(not-applicable)` | default: refuse (nothing to update). [input Open; questions.md F] |
| (no row) | complete | `refused(not-applicable)` | default: refuse (nothing to update). [input Open; questions.md F] |
| (no row) | quarantine | `refused(not-applicable)` | default: refuse (nothing to update). [input Open; questions.md F] |
| (no row) | crash-restart | `-> (no row)` | environment event with no caller to refuse: no effect. Default: refuse (nothing to update). [input Open; questions.md F] |
| quarantined | quarantine | `refused(already quarantined)` | accepted open item (questions.md E, migration/QUESTIONS.md): a quarantined row keeps its first failure fields |
| (no row) | repository-deleted | `-> (deleted)` | column added (the input declares the event and has no column for it): the row goes with its repository |
| (no row) | timeout | `-> (no row)` | column added (the input declares the event and has no column for it): none for the row; changed staging bytes are detected at materialize (event quarantine) |
| prepared | repository-deleted | `-> (deleted)` | column added (the input declares the event and has no column for it): the row goes with its repository |
| prepared | timeout | `-> prepared` | column added (the input declares the event and has no column for it): none for the row; changed staging bytes are detected at materialize (event quarantine) |
| committing | repository-deleted | `-> (deleted)` | column added (the input declares the event and has no column for it): the row goes with its repository |
| committing | timeout | `-> committing` | column added (the input declares the event and has no column for it): none for the row; changed staging bytes are detected at materialize (event quarantine) |
| committed | repository-deleted | `-> (deleted)` | column added (the input declares the event and has no column for it): the row goes with its repository |
| committed | timeout | `-> committed` | column added (the input declares the event and has no column for it): none for the row; changed staging bytes are detected at materialize (event quarantine) |
| quarantined | repository-deleted | `-> (deleted)` | column added (the input declares the event and has no column for it): the row goes with its repository |
| quarantined | timeout | `-> quarantined` | column added (the input declares the event and has no column for it): none for the row; changed staging bytes are detected at materialize (event quarantine) |
| completed | repository-deleted | `-> (deleted)` | column added (the input declares the event and has no column for it): the row goes with its repository |
| completed | timeout | `-> completed` | column added (the input declares the event and has no column for it): none for the row; changed staging bytes are detected at materialize (event quarantine) |
