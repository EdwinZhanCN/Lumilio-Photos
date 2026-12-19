# upload-session

| | |
|---|---|
| Behaviour source | `migration/inputs/machines/upload-session.md` (old server at `44d47d07`): its Guards, Writers and Open sections stay the reference for what each transition checks and writes |
| Owner | `internal/upload` (the table is declared there with `table.New("upload-session", ...)`) |
| Kind | memory |
| State lives in | ops.Sessions (+ manifest in .lumilio/work/uploads/<session>/) |
| Only writer | `ops.Sessions` |
| Serialized by | one `cell.Cell` (leaf critical section, no wait inside; DESIGN 6.4) |
| Manifest written by | `upload-manifest-writer`, one goroutine of the generation: it applies the manifest operations the cell steps order, by revision per session id (DESIGN 6.4, amendment 111) |

## States

| State | Meaning | Initial? | Terminal? | Cite |
| --- | --- | --- | --- | --- |
| (no session) | Not in the map, neither live nor ended in this generation; the manifest may still exist on disk | yes | no | server/internal/ingest/upload/session_manager.go:406-420 |
| pending | Created, no chunk yet | yes | no | server/internal/ingest/upload/session_manager.go:139 |
| uploading | At least one chunk received or a chunk being staged; also the retry state after a busy merge | no | no | server/internal/ingest/upload/session_manager.go:167-169; server/internal/ingest/upload/service.go:555 |
| merging | All chunks present, merge started | no | no | server/internal/ingest/upload/service.go:616 |
| (ended) | Removed from the live map and remembered as ended in `ops.Sessions` for the rest of the generation (amendment 113); the removal of its manifest or whole session directory is ordered (it can be refused busy, and is then not done) | no | yes | server/internal/ingest/upload/session_manager.go:207-217 |

Initial: `(no session)`, `pending`.

## Events

| Event | Trigger | Cite |
| --- | --- | --- |
| create-or-resume | `POST /assets/batch/sessions` | server/internal/ingest/upload/service.go:427-433; server/internal/ingest/upload/session_manager.go:122-147 |
| implicit-create | Batch request for an unknown non-chunk session id | server/internal/ingest/upload/service.go:526-532 |
| chunk-staged | Chunk bytes staged and recorded | server/internal/ingest/upload/service.go:555-565; server/internal/ingest/upload/session_manager.go:156-171 |
| all-chunks-merge | Every chunk registered for merge, decided in the batch end's one cell step that first registers every recorded chunk (`upload-chunk` register; amendment 117) | server/internal/ingest/upload/service.go:602-616 |
| merge-ok | Merge, completeUpload and chunk cleanup done | server/internal/ingest/upload/service.go:624-626 |
| merge-busy | Merge refused with `ErrRepositoryBusy` | server/internal/ingest/upload/session_manager.go:225-228 |
| merge-failed | Any other merge error | server/internal/ingest/upload/session_manager.go:229-235 |
| single-complete | Single-file upload processed | server/internal/ingest/upload/service.go:590 |
| expire | Idle longer than 30 minutes, checked every 5 minutes and at the end of every batch request that reaches its results: one cell step after the request's results are decided, as the loop's, its removals queued to the manifest writer and not waited for (the old request started it in a goroutine, service.go:639; amendment 522) | server/internal/ingest/upload/service.go:89,639,703-708,717,726; server/internal/ingest/upload/session_manager.go:259-278 |
| staging-sweep | Idle staging older than 1 hour with no live session and no pending commit, every 30 minutes; the sweep claims in `ops.Sessions` every id it may remove, in the step that reads the live sessions, and returns the claims in one more cell step after the removal (amendment 114) | server/internal/ingest/upload/service.go:719,728,748; server/internal/ingest/upload/session_manager.go:282-303 |
| crash-restart | Memory lost; the manifest lets a later create resume | server/internal/ingest/upload/session_manager.go:126-135,406-420 |
| repository-offline | Sweep skips non-active repositories | server/internal/ingest/upload/service.go:743-746 |
| metadata-mismatch | A file part of a batch request names a live session whose user, Repository, chunk count or portable filename is not the part's (the batch metadata guard). Decided in the cell step that claims the part's index (amendment 116), first, before the index is looked up: a part of an index already received is refused too, and `upload-chunk` receive and receive-duplicate and chunk-staged are not raised for it (amendment 521) | server/internal/ingest/upload/service.go:533-537; server/internal/api/uploads/uploads.go:256-257 |

## Table

Cell grammar: DESIGN.md section 5. Every cell is one or more outcomes (`-> state`, `refused(...)`) and a note after ` — `.

| State | create-or-resume | implicit-create | chunk-staged | all-chunks-merge | merge-ok | merge-busy | merge-failed | single-complete | expire | crash-restart |
| --- | --- | --- | --- | --- | --- | --- | --- | --- | --- | --- |
| (no session) | -> pending ; -> uploading ; refused(repository/busy) — -> pending (fresh) or -> state in manifest (restored, only when filename, size, chunk count and user match; a manifest that reads `merging` is restored as `uploading` with the chunks it lists, because the merge did not complete (amendment 112); the manifest is read with the cell released and the restore decided in one cell step, only for an id that is neither live nor ended in `ops.Sessions`, amendment 113); refused(repository/busy) while the staging sweep claims the id (amendment 114) server/internal/ingest/upload/session_manager.go:126-147 | -> pending ; -> uploading ; refused(repository/busy) — -> pending (fresh, or a matching manifest that reads `pending`); -> uploading when a manifest of the id matches (filename, total size 0, one chunk, user) and reads `uploading`: the implicit create calls the same `CreateSession` (server/internal/ingest/upload/service.go:531), which restores a matching manifest (server/internal/ingest/upload/session_manager.go:126-134), so a request that died after its status write (service.go:555) leaves one the next request of the id restores. The restore is read and decided as in create-or-resume (the manifest read with the cell released, one cell step; amendments 112, 113, 501). The restore keeps only the listed indexes whose `chunk-<n>` is on disk at its size (session_manager.go:433-450); a single part is staged at the session's file, not at `chunk-0`, so its index is dropped and the part is staged again; refused(repository/busy) while the staging sweep claims the id (amendment 114) server/internal/ingest/upload/service.go:531 | refused(chunk type: "upload session must be created first") — server/internal/ingest/upload/service.go:526-529 | refused(not-applicable) — resolved (undecided in the input): default: refuse. | refused(not-applicable) — resolved (undecided in the input): default: refuse. | refused(not-applicable) — resolved (undecided in the input): default: refuse. | refused(not-applicable) — resolved (undecided in the input): default: refuse. | refused(not-applicable) — resolved (undecided in the input): default: refuse. | -> (no session) — resolved (undecided in the input): environment event with no caller to refuse: no effect. Default: refuse. | -> (no session) — server/internal/ingest/upload/session_manager.go:406-420 |
| pending | -> pending — a fresh session replaces the live entry; a manifest is never restored over a live `pending` entry (amendment 113). Old: an existing manifest that matched replaced the map entry, server/internal/ingest/upload/session_manager.go:129-133 | refused(not-applicable) — resolved (undecided in the input): default: refuse. | -> uploading — server/internal/ingest/upload/session_manager.go:167-169 | -> merging — server/internal/ingest/upload/service.go:616 | refused(not-applicable) — resolved (undecided in the input): default: refuse. | refused(not-applicable) — resolved (undecided in the input): default: refuse. | refused(not-applicable) — resolved (undecided in the input): default: refuse. | -> (ended) — server/internal/ingest/upload/service.go:590 | -> (ended) — server/internal/ingest/upload/session_manager.go:259-278 | -> (no session) — server/internal/ingest/upload/session_manager.go:406-420 |
| uploading | -> uploading — accepted open item (questions.md E): the live session is returned, not replaced. Old cell: -> restored from manifest when it matches, else -> pending (overwrites the live entry) server/internal/ingest/upload/session_manager.go:126-147 | refused(not-applicable) — resolved (undecided in the input): default: refuse. | -> uploading — server/internal/ingest/upload/service.go:555 | -> merging — server/internal/ingest/upload/service.go:616 | refused(not-applicable) — resolved (undecided in the input): default: refuse. | refused(not-applicable) — resolved (undecided in the input): default: refuse. | refused(not-applicable) — resolved (undecided in the input): default: refuse. | -> (ended) — server/internal/ingest/upload/service.go:590 | -> (ended) — server/internal/ingest/upload/session_manager.go:259-278 | -> (no session) — server/internal/ingest/upload/session_manager.go:406-420 |
| merging | -> merging — accepted open item (questions.md E): the live session is returned, not replaced. Old cell: restored or pending as above (overwrites the live entry) server/internal/ingest/upload/session_manager.go:126-147 | refused(not-applicable) — resolved (undecided in the input): default: refuse. | refused(UNKNOWN: a chunk for a merging session is staged then recorded; no status guard in the chunk path) | refused(not-applicable) — resolved (undecided in the input): default: refuse. | -> (ended) — server/internal/ingest/upload/service.go:626 | -> uploading — server/internal/ingest/upload/session_manager.go:225-228 | -> (ended) — after quarantining the session server/internal/ingest/upload/session_manager.go:229-235 | refused(not-applicable) — resolved (undecided in the input): default: refuse. | -> merging — accepted open item (questions.md E): expiry skips a session that is merging. Old cell: -> (ended) (merge may still be running; no check) server/internal/ingest/upload/session_manager.go:259-278 | -> (no session) — server/internal/ingest/upload/session_manager.go:406-420 |
| (ended) | -> pending ; refused(repository/busy) — fresh: an id that ended in this generation is never restored, whether or not its manifest is still on disk (amendment 113); refused(repository/busy) while the staging sweep claims the id (amendment 114) server/internal/ingest/upload/session_manager.go:126-147 | -> pending ; refused(repository/busy) — refused(repository/busy) while the staging sweep claims the id (amendment 114) server/internal/ingest/upload/service.go:531 | refused(chunk type: must be created first) — server/internal/ingest/upload/service.go:526-529 | refused(not-applicable) — resolved (undecided in the input): default: refuse. | refused(not-applicable) — resolved (undecided in the input): default: refuse. | refused(not-applicable) — resolved (undecided in the input): default: refuse. | refused(not-applicable) — resolved (undecided in the input): default: refuse. | refused(not-applicable) — resolved (undecided in the input): default: refuse. | -> (ended) — resolved (undecided in the input): environment event with no caller to refuse: no effect. Default: refuse. | -> (ended) ; -> (no session) — the memory of the end goes with the generation: an id whose manifest is still on disk (its removal was refused or had not landed) is `(no session)` after the restart, and the manifest decides (amendment 113); otherwise nothing is left |

Added columns: events the input declares without a matrix column.

| State | staging-sweep | repository-offline |
| --- | --- | --- |
| (no session) | -> (no session) ; -> (ended) — added column: the sweep removes idle staging that no live session and no pending commit names; a live session is not touched. It claims the id in the step that reads the live sessions; after the removal one more cell step returns the claim and, when it removed the directory, records the id as ended for the generation (amendment 114) | -> (no session) — added column: the sweep skips repositories that are not active |
| pending | -> pending — added column: the sweep removes idle staging that no live session and no pending commit names; a live session is not touched | -> pending — added column: the sweep skips repositories that are not active |
| uploading | -> uploading — added column: the sweep removes idle staging that no live session and no pending commit names; a live session is not touched | -> uploading — added column: the sweep skips repositories that are not active |
| merging | -> merging — added column: the sweep removes idle staging that no live session and no pending commit names; a live session is not touched | -> merging — added column: the sweep skips repositories that are not active |
| (ended) | -> (ended) — added column: the sweep removes idle staging that no live session and no pending commit names; a live session is not touched. It claims the id while it removes (amendment 114) | -> (ended) — added column: the sweep skips repositories that are not active |

Added column: a refusal of the old code that no event named (amendment 521).

| State | metadata-mismatch |
| --- | --- |
| (no session) | refused(not-applicable) — unreachable: a chunk part for no live session is refused first (chunk-staged), and a single part's implicit create makes the session from the part's own user, Repository, chunk count and filename, or restores a manifest only when they match (server/internal/ingest/upload/session_manager.go:126-134, :427-429; amendment 521) |
| pending | refused(ErrInvalidUpload: "upload session metadata mismatch"; the whole request is 400; nothing of the part is staged and the session, its chunks and its last activity are left as they are; the parts before it in the request keep what they did and no session of the request takes its batch end) — server/internal/ingest/upload/service.go:533-537, :572; server/internal/api/uploads/uploads.go:256-257 (amendment 521) |
| uploading | refused(ErrInvalidUpload: "upload session metadata mismatch"; the whole request is 400; nothing of the part is staged and the session, its chunks and its last activity are left as they are; the parts before it in the request keep what they did and no session of the request takes its batch end) — server/internal/ingest/upload/service.go:533-537, :572; server/internal/api/uploads/uploads.go:256-257 (amendment 521) |
| merging | refused(ErrInvalidUpload: "upload session metadata mismatch"; the whole request is 400; nothing of the part is staged and the session, its chunks and its last activity are left as they are; the parts before it in the request keep what they did and no session of the request takes its batch end) — (a session is `merging` only inside another request's batch end, service.go:616-626) server/internal/ingest/upload/service.go:533-537, :572; server/internal/api/uploads/uploads.go:256-257 (amendment 521) |
| (ended) | refused(not-applicable) — unreachable as for (no session): an ended id takes implicit-create (a fresh session from the part's facts) or the chunk refusal first (server/internal/ingest/upload/service.go:526-532; amendment 521) |

## Unreachable states

None.

## Resolved cells

| State | Event | Outcome | Decided by |
|---|---|---|---|
| (no session) | all-chunks-merge | `refused(not-applicable)` | default: refuse. [input Open; questions.md F] |
| (no session) | merge-ok | `refused(not-applicable)` | default: refuse. [input Open; questions.md F] |
| (no session) | merge-busy | `refused(not-applicable)` | default: refuse. [input Open; questions.md F] |
| (no session) | merge-failed | `refused(not-applicable)` | default: refuse. [input Open; questions.md F] |
| (no session) | single-complete | `refused(not-applicable)` | default: refuse. [input Open; questions.md F] |
| (no session) | expire | `-> (no session)` | environment event with no caller to refuse: no effect. Default: refuse. [input Open; questions.md F] |
| pending | implicit-create | `refused(not-applicable)` | default: refuse. [input Open; questions.md F] |
| pending | merge-ok | `refused(not-applicable)` | default: refuse. [input Open; questions.md F] |
| pending | merge-busy | `refused(not-applicable)` | default: refuse. [input Open; questions.md F] |
| pending | merge-failed | `refused(not-applicable)` | default: refuse. [input Open; questions.md F] |
| uploading | create-or-resume | `-> uploading` | accepted open item (questions.md E, migration/QUESTIONS.md): the live session is returned, not replaced |
| uploading | implicit-create | `refused(not-applicable)` | default: refuse. [input Open; questions.md F] |
| uploading | merge-ok | `refused(not-applicable)` | default: refuse. [input Open; questions.md F] |
| uploading | merge-busy | `refused(not-applicable)` | default: refuse. [input Open; questions.md F] |
| uploading | merge-failed | `refused(not-applicable)` | default: refuse. [input Open; questions.md F] |
| merging | create-or-resume | `-> merging` | accepted open item (questions.md E, migration/QUESTIONS.md): the live session is returned, not replaced |
| merging | implicit-create | `refused(not-applicable)` | default: refuse. [input Open; questions.md F] |
| merging | all-chunks-merge | `refused(not-applicable)` | default: refuse. [input Open; questions.md F] |
| merging | single-complete | `refused(not-applicable)` | default: refuse. [input Open; questions.md F] |
| merging | expire | `-> merging` | accepted open item (questions.md E, migration/QUESTIONS.md): expiry skips a session that is merging |
| (ended) | all-chunks-merge | `refused(not-applicable)` | default: refuse. [input Open; questions.md F] |
| (ended) | merge-ok | `refused(not-applicable)` | default: refuse. [input Open; questions.md F] |
| (ended) | merge-busy | `refused(not-applicable)` | default: refuse. [input Open; questions.md F] |
| (ended) | merge-failed | `refused(not-applicable)` | default: refuse. [input Open; questions.md F] |
| (ended) | single-complete | `refused(not-applicable)` | default: refuse. [input Open; questions.md F] |
| (ended) | expire | `-> (ended)` | environment event with no caller to refuse: no effect. Default: refuse. [input Open; questions.md F] |
| (ended) | crash-restart | `-> (ended) ; -> (no session)` | environment event with no caller to refuse: no effect. Default: refuse. [input Open; questions.md F]. Amendment 113: the memory of the end goes with the generation; a manifest still on disk makes the id `(no session)` |
| (no session) | staging-sweep | `-> (no session) ; -> (ended)` | amendment 114: a removed directory records the id as ended for the generation; column added (the input declares the event and has no column for it): the sweep removes idle staging that no live session and no pending commit names; a live session is not touched |
| (no session) | repository-offline | `-> (no session)` | column added (the input declares the event and has no column for it): the sweep skips repositories that are not active |
| pending | staging-sweep | `-> pending` | column added (the input declares the event and has no column for it): the sweep removes idle staging that no live session and no pending commit names; a live session is not touched |
| pending | repository-offline | `-> pending` | column added (the input declares the event and has no column for it): the sweep skips repositories that are not active |
| uploading | staging-sweep | `-> uploading` | column added (the input declares the event and has no column for it): the sweep removes idle staging that no live session and no pending commit names; a live session is not touched |
| uploading | repository-offline | `-> uploading` | column added (the input declares the event and has no column for it): the sweep skips repositories that are not active |
| merging | staging-sweep | `-> merging` | column added (the input declares the event and has no column for it): the sweep removes idle staging that no live session and no pending commit names; a live session is not touched |
| merging | repository-offline | `-> merging` | column added (the input declares the event and has no column for it): the sweep skips repositories that are not active |
| (ended) | staging-sweep | `-> (ended)` | column added (the input declares the event and has no column for it): the sweep removes idle staging that no live session and no pending commit names; a live session is not touched |
| (ended) | repository-offline | `-> (ended)` | column added (the input declares the event and has no column for it): the sweep skips repositories that are not active |
