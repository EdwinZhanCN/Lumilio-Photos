# repository-candidate-class

| | |
|---|---|
| Behaviour source | `migration/inputs/machines/repository-candidate-class.md` (old server at `44d47d07`): its Guards, Writers and Open sections stay the reference for what each transition checks and writes |
| Owner | `internal/storage` (the table is declared there with `table.New("repository-candidate-class", ...)`) |
| Kind | derived |
| State lives in | storage.ClassifyCandidate(facts) |
| Only writer | `none (pure function)` |
| Serialized by | nothing: a pure function of facts read in one snapshot |

## States

| State | Meaning | Initial? | Terminal? | Cite |
| --- | --- | --- | --- | --- |
| registered_repository | The directory path equals a registered repository's path | no | no | server/internal/storage/repository_candidates.go:20,73-79 |
| existing_repository | Valid `.lumiliorepo` marker whose id is not registered; can be opened | no | no | server/internal/storage/repository_candidates.go:21,89-94 |
| identity_error | Valid marker whose id is registered at a different path; offers conflict actions | no | no | server/internal/storage/repository_candidates.go:25,84-88 |
| marker_invalid | Marker present but unreadable or failing validation | no | no | server/internal/storage/repository_candidates.go:24,81-82 |
| empty_writable | No marker, directory empty and writable; `can_create` only on non-Linux or a mount point | no | no | server/internal/storage/repository_candidates.go:22,108-112 |
| nonempty_unmarked | No marker, not empty or not writable | no | no | server/internal/storage/repository_candidates.go:23,111-113 |
| unavailable | Path cannot be canonicalised, is not a direct child, marker stat fails with another error, or the directory cannot be read | no | no | server/internal/storage/repository_candidates.go:26,58-62,95-100,101-105 |

Initial: `registered_repository`.

## Events

| Event | Trigger | Cite |
| --- | --- | --- |
| marker-appears | A `.lumiliorepo` is written (copy, restore, external) | server/internal/storage/repository_candidates.go:80 |
| marker-removed | Marker deleted | server/internal/storage/repository_candidates.go:80,101-105 |
| directory-fills | Files added to an unmarked empty directory | server/internal/storage/repository_candidates.go:106-113 |
| directory-empties | Files removed | server/internal/storage/repository_candidates.go:106-113 |
| register | Repository row inserted for this path (open, resolve add_separate) | server/internal/storage/repository_candidates.go:78-79,120-147,198-199 |
| update-location | Resolve `update_location` reconnects the registered repository to this path | server/internal/storage/repository_candidates.go:190-196 |
| detach | Repository row deleted | server/internal/storage/repository_candidates.go:73-79 |
| unreadable | Permission or I/O error on the directory or marker | server/internal/storage/repository_candidates.go:101-105 |

## Table

Cell grammar: DESIGN.md section 5. Every cell is one or more outcomes (`-> state`, `refused(...)`) and a note after ` — `.

| State | marker-appears | marker-removed | directory-fills | directory-empties | register | update-location | detach | unreadable |
| --- | --- | --- | --- | --- | --- | --- | --- | --- |
| registered_repository | -> registered_repository — (registration is checked before the marker) server/internal/storage/repository_candidates.go:73-79 | -> registered_repository — server/internal/storage/repository_candidates.go:73-79 | -> registered_repository — server/internal/storage/repository_candidates.go:73-79 | -> registered_repository — server/internal/storage/repository_candidates.go:73-79 | refused(not-applicable) — resolved (undecided in the input): default: refuse (the event is not applicable to the class). | -> registered_repository — (path changes to another directory; this one falls to its marker class) server/internal/storage/repository_candidates.go:190-196 | -> existing_repository — (marker still valid, id now unregistered) server/internal/storage/repository_candidates.go:89-94 | -> registered_repository — (path classification before disk reads) server/internal/storage/repository_candidates.go:73-79 |
| existing_repository | -> existing_repository — server/internal/storage/repository_candidates.go:80-94 | -> empty_writable ; -> nonempty_unmarked — -> empty_writable or nonempty_unmarked server/internal/storage/repository_candidates.go:106-113 | -> existing_repository — server/internal/storage/repository_candidates.go:80-94 | -> existing_repository — server/internal/storage/repository_candidates.go:80-94 | -> registered_repository — server/internal/storage/repository_candidates.go:73-79 | refused(not-applicable) — resolved (undecided in the input): default: refuse (the event is not applicable to the class). | refused(not-applicable) — resolved (undecided in the input): default: refuse (the event is not applicable to the class). | -> unavailable ; -> marker_invalid — (marker stat error) or marker_invalid: a marker that can be stat'ed but not loaded or validated is marker_invalid (server/internal/storage/repository_candidates.go:75-79); only a stat error other than not-exist is unavailable (:93-96) server/internal/storage/repository_candidates.go:81-82,95-100; amendment 487 |
| identity_error | -> identity_error — server/internal/storage/repository_candidates.go:84-88 | -> empty_writable ; -> nonempty_unmarked — -> empty_writable or nonempty_unmarked server/internal/storage/repository_candidates.go:106-113 | -> identity_error — server/internal/storage/repository_candidates.go:84-88 | -> identity_error — server/internal/storage/repository_candidates.go:84-88 | -> registered_repository — (resolve add_separate) server/internal/storage/repository_candidates.go:198-199 | -> registered_repository — (the registered repository moves here) server/internal/storage/repository_candidates.go:190-196 | -> existing_repository — (the other registration disappears) server/internal/storage/repository_candidates.go:89-94 | -> unavailable ; -> marker_invalid — unavailable on a marker stat error other than not-exist (server/internal/storage/repository_candidates.go:93-96); marker_invalid when the marker can be stat'ed but not loaded or validated (:75-79) server/internal/storage/repository_candidates.go:95-100; amendment 487 |
| marker_invalid | -> existing_repository ; -> identity_error ; -> marker_invalid — -> existing_repository, identity_error or marker_invalid after re-validation server/internal/storage/repository_candidates.go:80-94 | -> empty_writable ; -> nonempty_unmarked — -> empty_writable or nonempty_unmarked server/internal/storage/repository_candidates.go:106-113 | -> marker_invalid — server/internal/storage/repository_candidates.go:81-82 | -> marker_invalid — server/internal/storage/repository_candidates.go:81-82 | refused(not-applicable) — resolved (undecided in the input): default: refuse (the event is not applicable to the class). | refused(not-applicable) — resolved (undecided in the input): default: refuse (the event is not applicable to the class). | refused(not-applicable) — resolved (undecided in the input): default: refuse (the event is not applicable to the class). | -> unavailable ; -> marker_invalid — unavailable on a marker stat error other than not-exist (server/internal/storage/repository_candidates.go:93-96); marker_invalid when the marker can be stat'ed but not loaded or validated (:75-79) server/internal/storage/repository_candidates.go:95-100; amendment 487 |
| empty_writable | -> existing_repository ; -> identity_error ; -> marker_invalid — -> existing_repository, identity_error or marker_invalid server/internal/storage/repository_candidates.go:80-94 | -> empty_writable — server/internal/storage/repository_candidates.go:106-112 | -> nonempty_unmarked — server/internal/storage/repository_candidates.go:113 | -> empty_writable — server/internal/storage/repository_candidates.go:108-112 | -> registered_repository — (create at this path) server/internal/storage/repository_candidates.go:73-79 | refused(not-applicable) — resolved (undecided in the input): default: refuse (the event is not applicable to the class). | refused(not-applicable) — resolved (undecided in the input): default: refuse (the event is not applicable to the class). | -> unavailable — server/internal/storage/repository_candidates.go:101-105 |
| nonempty_unmarked | -> existing_repository ; -> identity_error ; -> marker_invalid — -> existing_repository, identity_error or marker_invalid server/internal/storage/repository_candidates.go:80-94 | -> nonempty_unmarked — server/internal/storage/repository_candidates.go:113 | -> nonempty_unmarked — server/internal/storage/repository_candidates.go:113 | -> empty_writable ; -> nonempty_unmarked — (if writable) server/internal/storage/repository_candidates.go:108-112; an empty directory that is not writable stays nonempty_unmarked (server/internal/storage/repository_candidates.go:104-110; amendment 487) | refused(not-applicable) — resolved (undecided in the input): default: refuse (the event is not applicable to the class). | refused(not-applicable) — resolved (undecided in the input): default: refuse (the event is not applicable to the class). | refused(not-applicable) — resolved (undecided in the input): default: refuse (the event is not applicable to the class). | -> unavailable — server/internal/storage/repository_candidates.go:101-105 |
| unavailable | -> existing_repository ; -> identity_error ; -> marker_invalid — -> existing_repository, identity_error or marker_invalid when readable again server/internal/storage/repository_candidates.go:80-94 | -> empty_writable ; -> nonempty_unmarked — -> empty_writable or nonempty_unmarked server/internal/storage/repository_candidates.go:106-113 | refused(not-applicable) — resolved (undecided in the input): default: refuse (the event is not applicable to the class). | refused(not-applicable) — resolved (undecided in the input): default: refuse (the event is not applicable to the class). | refused(not-applicable) — resolved (undecided in the input): default: refuse (the event is not applicable to the class). | refused(not-applicable) — resolved (undecided in the input): default: refuse (the event is not applicable to the class). | refused(not-applicable) — resolved (undecided in the input): default: refuse (the event is not applicable to the class). | -> unavailable — server/internal/storage/repository_candidates.go:95-105 |

## Unreachable states

None.

## Resolved cells

| State | Event | Outcome | Decided by |
|---|---|---|---|
| registered_repository | register | `refused(not-applicable)` | default: refuse (the event is not applicable to the class). [input Open; questions.md F] |
| existing_repository | update-location | `refused(not-applicable)` | default: refuse (the event is not applicable to the class). [input Open; questions.md F] |
| existing_repository | detach | `refused(not-applicable)` | default: refuse (the event is not applicable to the class). [input Open; questions.md F] |
| marker_invalid | register | `refused(not-applicable)` | default: refuse (the event is not applicable to the class). [input Open; questions.md F] |
| marker_invalid | update-location | `refused(not-applicable)` | default: refuse (the event is not applicable to the class). [input Open; questions.md F] |
| marker_invalid | detach | `refused(not-applicable)` | default: refuse (the event is not applicable to the class). [input Open; questions.md F] |
| empty_writable | update-location | `refused(not-applicable)` | default: refuse (the event is not applicable to the class). [input Open; questions.md F] |
| empty_writable | detach | `refused(not-applicable)` | default: refuse (the event is not applicable to the class). [input Open; questions.md F] |
| nonempty_unmarked | register | `refused(not-applicable)` | default: refuse (the event is not applicable to the class). [input Open; questions.md F] |
| nonempty_unmarked | update-location | `refused(not-applicable)` | default: refuse (the event is not applicable to the class). [input Open; questions.md F] |
| nonempty_unmarked | detach | `refused(not-applicable)` | default: refuse (the event is not applicable to the class). [input Open; questions.md F] |
| unavailable | directory-fills | `refused(not-applicable)` | default: refuse (the event is not applicable to the class). [input Open; questions.md F] |
| unavailable | directory-empties | `refused(not-applicable)` | default: refuse (the event is not applicable to the class). [input Open; questions.md F] |
| unavailable | register | `refused(not-applicable)` | default: refuse (the event is not applicable to the class). [input Open; questions.md F] |
| unavailable | update-location | `refused(not-applicable)` | default: refuse (the event is not applicable to the class). [input Open; questions.md F] |
| unavailable | detach | `refused(not-applicable)` | default: refuse (the event is not applicable to the class). [input Open; questions.md F] |
