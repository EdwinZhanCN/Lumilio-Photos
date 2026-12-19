# repository-role

| | |
|---|---|
| Behaviour source | `migration/inputs/machines/repository-role.md` (old server at `44d47d07`): its Guards, Writers and Open sections stay the reference for what each transition checks and writes |
| Owner | `internal/storage` (the table is declared there with `table.New("repository-role", ...)`) |
| Kind | persisted |
| State lives in | repositories.role |
| Only writer | `storage/store.Repositories` |
| Serialized by | the catalog writer: every transition is one write transaction (DESIGN 6.1) |

## States

| State | Meaning | Initial? | Terminal? | Cite |
| --- | --- | --- | --- | --- |
| (none) | no instance exists (pseudo-state: the row or key is absent) | yes |  |  |
| primary | The setup repository at `<default storage location>/primary`. Protected: detach, rename, reconnect are withheld with blocker `primary_protected`. At most one. | yes (setup create / adopt) | no | server/internal/storage/repo_provisioning.go:211-213; server/internal/storage/repository_actions.go:156-158; server/internal/storage/setup_primary.go:416 |
| regular | An ordinary repository. Detach, rename, reconnect allowed by policy. Can only be created once a primary exists. | yes (column default and `normalizeRepoRole` default branch) | no | server/migrations/000001_storage_baseline.up.sql:1105; server/internal/storage/repo_manager.go:1541-1548; server/internal/storage/repo_provisioning.go:214-216 |

Initial: `(none)`, `primary`, `regular`.

## State aliases

A state of the input matrix written here under the state grammar of DESIGN 5.1.

| Input state | State |
| --- | --- |
| (none, no primary exists) | (none) |

## Events

| Event | Trigger | Cite |
| --- | --- | --- |
| create-primary | `CreateRepository(role=primary)` from setup | server/internal/api/storage/setup.go:68-74; server/internal/storage/repo_provisioning.go:113-119 |
| adopt-primary | `AdoptPrimaryRepository` registers an existing `primary/` tree | server/internal/storage/setup_primary.go:272,416 |
| create-regular | `CreateRepository(role=regular)` | server/internal/api/storage/repositories.go:99-106 |
| open-existing | `OpenRepository` / candidate open with any role | server/internal/storage/repo_open.go:32-34 |
| open-existing-regular | open-existing of a tree registered with role regular | server/internal/storage/repo_open.go:32-34 |
| open-existing-primary | open-existing of a tree registered with role primary | server/internal/storage/repo_open.go:32-34 |
| register-copy | `RegisterRepositoryCopy` | server/internal/storage/repo_reconnect.go:492 |
| detach | `RemoveRepository` | server/internal/storage/repo_manager.go:928-1117 |
| crash-restart | Startup journal recovery of create/adopt operations | server/internal/storage/lifecycle_operation.go:576-578,973-1013; server/internal/storage/setup_primary.go:508 |
| timeout (or external fs change) | None. The role is never read from disk: the `.lumiliorepo` marker carries no role; a repository whose row is lost can only be re-registered as regular (open path refuses primary) | server/internal/storage/repo_open.go:32-34 |

## Event aliases

A declared event, or an input column, that a column of the table decides under another name (DESIGN 5.1).

| Event | Decided by column |
| --- | --- |
| open-existing | open-existing-regular, open-existing-primary |
| open-existing(regular) | open-existing-regular |
| open-existing(primary) | open-existing-primary |

## Table

Cell grammar: DESIGN.md section 5. Every cell is one or more outcomes (`-> state`, `refused(...)`) and a note after ` — `.

Rows are the current role; "create-*" events are shown for the case where a primary already exists (row primary) or not.

| State | create-primary | adopt-primary | create-regular | open-existing-regular | open-existing-primary | register-copy | detach | crash-restart |
| --- | --- | --- | --- | --- | --- | --- | --- | --- |
| (none) | -> primary — server/internal/storage/repo_manager.go:407-419 | -> primary — server/internal/storage/setup_primary.go:416 | refused(ErrPrimaryRepositoryRequired "primary repository must be created first") — server/internal/storage/repo_provisioning.go:214-215 | refused(UNKNOWN: whether OpenRepository without a primary is refused; `OpenRepository` carries no primary-exists check, the candidates API requires a default Storage Location only: server/internal/storage/repository_candidates.go:127-142) | refused(ErrPathNotAllowed "an existing repository cannot become the primary repository") — server/internal/storage/repo_open.go:32-34 | refused(UNKNOWN: no primary-exists check read in `RegisterRepositoryCopy`) | refused(not-applicable) — resolved (undecided in the input): default: refuse | -> (none) — a create or adopt journal whose row is absent is rolled back; one whose row is present is `primary x crash-restart` (the row was committed before the crash). Recovery inserts no row (INV-01; amendment 097) server/internal/storage/lifecycle_operation.go:973-1013, setup_primary.go:526-556 |
| primary | refused(ErrPrimaryRepositoryExists) — server/internal/storage/repo_provisioning.go:211-213; unique index `repositories_one_primary_idx` server/migrations/000001_storage_baseline.up.sql:2002 | refused(ErrPrimaryRepositoryExists) — server/internal/storage/setup_primary.go:355 | -> regular — (row inserted alongside) server/internal/storage/repo_manager.go:407-419 | -> regular — server/internal/storage/repo_manager.go:407-419 | refused(ErrPathNotAllowed) — server/internal/storage/repo_open.go:32-34 | -> regular — server/internal/storage/repo_reconnect.go:590-640 | refused(`primary_protected`) — server/internal/storage/repository_actions.go:156-158 | -> primary — (unchanged; adopt recovery replays) server/internal/storage/setup_primary.go:508 |
| regular | refused(not-applicable) — not applicable to an existing row (create inserts a new row) - (undecided in the input) | refused(not-applicable) — resolved (undecided in the input): default: refuse; adopt always inserts a new row (`ErrPrimaryRepositoryExists` when one exists). | -> regular — (another row) server/internal/storage/repo_manager.go:407-419 | -> regular — server/internal/storage/repo_manager.go:407-419 | refused(ErrPathNotAllowed) — server/internal/storage/repo_open.go:32-34 | -> regular — server/internal/storage/repo_reconnect.go:590-640 | -> (deleted) — -> (row deleted) when the policy admits it server/internal/storage/repo_manager.go:1117 | -> regular — (unchanged) server/internal/storage/lifecycle_operation.go:531-593 |

Added columns: events the input declares without a matrix column.

| State | timeout (or external fs change) |
| --- | --- |
| (none) | -> (none) — added column: the role is never read from disk |
| primary | -> primary — added column: the role is never read from disk |
| regular | -> regular — added column: the role is never read from disk |

## Unreachable states

None.

## Resolved cells

| State | Event | Outcome | Decided by |
|---|---|---|---|
| (none) | detach | `refused(not-applicable)` | default: refuse [questions.md F: no line of the input decides the pair, so refuse] |
| regular | adopt-primary | `refused(not-applicable)` | default: refuse; adopt always inserts a new row (`ErrPrimaryRepositoryExists` when one exists). [input Open; questions.md F] |
| (none) | timeout | `-> (none)` | column added (the input declares the event and has no column for it): the role is never read from disk |
| primary | timeout | `-> primary` | column added (the input declares the event and has no column for it): the role is never read from disk |
| regular | timeout | `-> regular` | column added (the input declares the event and has no column for it): the role is never read from disk |
