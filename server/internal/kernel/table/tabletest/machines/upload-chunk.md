# upload-chunk

| | |
|---|---|
| Behaviour source | `migration/inputs/machines/upload-chunk.md` (old server at `44d47d07`): its Guards, Writers and Open sections stay the reference for what each transition checks and writes |
| Owner | `internal/upload` (the table is declared there with `table.New("upload-chunk", ...)`) |
| Kind | memory |
| State lives in | ops.Sessions (chunk list per session) |
| Only writer | `ops.Sessions` |
| Serialized by | one `cell.Cell` (leaf critical section, no wait inside; DESIGN 6.4) |

## States

| State | Meaning | Initial? | Terminal? | Cite |
| --- | --- | --- | --- | --- |
| absent | Index not received; it may be claimed by one receive in flight (amendment 116) | yes | no | server/internal/ingest/upload/service.go:538-548 |
| staged-recorded | Bytes staged on disk and index in the session manifest | no | no | server/internal/ingest/upload/service.go:557-565; server/internal/ingest/upload/session_manager.go:156-171 |
| registered-for-merge | Also in `ChunkMerger.chunks` (added when the batch request ends or the session is created or resumed) | no | no | server/internal/ingest/upload/service.go:432,600; server/internal/ingest/upload/chunk_merger.go:54-69 |
| merged | Copied into the merged staging file | no | no | server/internal/ingest/upload/chunk_merger.go:94-157 |
| removed | Chunk staging files deleted and map entry dropped | no | yes | server/internal/ingest/upload/chunk_merger.go:159-169 |

Initial: `absent`.

## Events

| Event | Trigger | Cite |
| --- | --- | --- |
| receive | Chunk part arrives in a batch request | server/internal/ingest/upload/service.go:538-566 |
| receive-duplicate | Same index again | server/internal/ingest/upload/service.go:538-548 |
| register | `AddChunks` (batch end, session create or resume). The batch end is one `cell.Do` of `ops.Sessions`: it registers every recorded chunk of the session and, in the same step, takes `upload-session` all-chunks-merge only when every chunk is registered (amendment 117) | server/internal/ingest/upload/service.go:432,600 |
| merge | `MergeChunks` after the session is complete | server/internal/ingest/upload/service.go:617; server/internal/ingest/upload/chunk_merger.go:94 |
| merge-ok-cleanup | `CleanupChunks` after completeUpload | server/internal/ingest/upload/service.go:625; server/internal/ingest/upload/chunk_merger.go:159-169 |
| merge-failed | `SettleFailedMerge` quarantines the session and `ClearSession` | server/internal/ingest/upload/session_manager.go:229-233 |
| merge-busy | Repository busy; chunks stay for the retry | server/internal/ingest/upload/session_manager.go:225-228 |
| session-expiry (or sweep) | Directory removed; the map entry is not cleared | server/internal/ingest/upload/session_manager.go:259-278 |
| crash-restart | Map lost; resume re-registers from the manifest | server/internal/ingest/upload/service.go:432 |

## Event aliases

A declared event, or an input column, that a column of the table decides under another name (DESIGN 5.1).

| Event | Decided by column |
| --- | --- |
| session-expiry / sweep | session-expiry |

## Table

Cell grammar: DESIGN.md section 5. Every cell is one or more outcomes (`-> state`, `refused(...)`) and a note after ` — `.

| State | receive | receive-duplicate | register | merge | merge-ok-cleanup | merge-failed | merge-busy | session-expiry (or sweep) | crash-restart |
| --- | --- | --- | --- | --- | --- | --- | --- | --- | --- |
| absent | -> staged-recorded ; refused(repository/busy) ; refused(staging failed) — the receive's first cell step claims the index in `ops.Sessions`; a second receive of a claimed index is refused, retryable like busy. Its answer is the per-part result of a busy Repository in the batch response (amendment 143; `legacy: server/internal/ingest/upload/service.go:592,643-645`, `server/internal/api/uploads/uploads.go:262-276`): the batch is `200`, and that part's result is `success: false` with `session_id`, `file_name` and `content_hash: ""`, no `receipt_id`, `status`, `size` or `message`, and `problem` the `upload/processing-failed` reference with `retryable: true`; the session and the other receive's claim are left as they are. The staging of a claimed, unrecorded index replaces `chunk-<n>` (opened truncating at 0600, not exclusively), so a file a refused drop or a crash left behind does not refuse the next receive. The claim goes with the record or with the failure, which leaves the index `absent` (amendment 116) server/internal/ingest/upload/service.go:557-565 | refused(not-applicable) — resolved (undecided in the input): default: refuse. | refused(not-applicable) — resolved (undecided in the input): default: refuse. | refused(incomplete chunk sequence) — unreachable under the batch end, which merges only when every chunk is registered (amendment 117); kept as a defence server/internal/ingest/upload/chunk_merger.go:96-98 | refused(not-applicable) — resolved (undecided in the input): default: refuse. | refused(not-applicable) — resolved (undecided in the input): default: refuse. | refused(not-applicable) — resolved (undecided in the input): default: refuse. | refused(not-applicable) — resolved (undecided in the input): default: refuse. | -> absent — resolved (undecided in the input): environment event with no caller to refuse: no effect. Default: refuse. A claim is memory and goes with it; an unrecorded `chunk-<n>` stays on disk and the next receive replaces it (amendment 116) |
| staged-recorded | -> staged-recorded — (index already in ReceivedChunks: skipped) server/internal/ingest/upload/service.go:538-548 | -> staged-recorded — (drained, ignored) server/internal/ingest/upload/service.go:545-548 | -> registered-for-merge — server/internal/ingest/upload/chunk_merger.go:54-69 | refused(incomplete chunk sequence until registered) — unreachable under the batch end, which merges only when every chunk is registered (amendment 117); kept as a defence server/internal/ingest/upload/chunk_merger.go:96-98 | refused(not-applicable) — resolved (undecided in the input): default: refuse. | -> removed — (ClearSession drops the map entry; files go with the quarantine) unreachable under the batch end, which merges only when every chunk is registered (amendment 117); kept as a defence server/internal/ingest/upload/session_manager.go:229-233 | -> staged-recorded — server/internal/ingest/upload/session_manager.go:225-228 | -> removed — (files and manifest) server/internal/ingest/upload/session_manager.go:259-278 | -> staged-recorded ; -> absent — (manifest persists) server/internal/ingest/upload/session_manager.go:406-420; `absent` when the manifest write of the record had not landed or failed (`mutate` writes the manifest after it releases the map, server/internal/ingest/upload/session_manager.go:173-184; a failed write answers an error, service.go:563-565), or the chunk file is missing or of another size (the restore drops that index, session_manager.go:433-450; amendment 501) |
| registered-for-merge | refused(not-applicable) — resolved (undecided in the input): default: refuse. | -> registered-for-merge — server/internal/ingest/upload/service.go:545-548 | -> registered-for-merge — (deduplicated by index) server/internal/ingest/upload/chunk_merger.go:54-69 | -> merged — server/internal/ingest/upload/chunk_merger.go:94-157 | -> removed — server/internal/ingest/upload/chunk_merger.go:159-169 | -> removed — server/internal/ingest/upload/session_manager.go:229-233 | -> registered-for-merge — server/internal/ingest/upload/session_manager.go:225-228 | -> removed — on disk, but the in-memory map entry remains (UNKNOWN leak) server/internal/ingest/upload/session_manager.go:259-278 | -> staged-recorded ; -> absent — (map lost until resume re-registers) server/internal/ingest/upload/service.go:432; `absent` when the manifest write of the record had not landed or failed (`mutate` writes the manifest after it releases the map, server/internal/ingest/upload/session_manager.go:173-184; a failed write answers an error, service.go:563-565), or the chunk file is missing or of another size (the restore drops that index, session_manager.go:433-450; amendment 501) |
| merged | refused(not-applicable) — resolved (undecided in the input): default: refuse. | refused(not-applicable) — resolved (undecided in the input): default: refuse. | refused(not-applicable) — resolved (undecided in the input): default: refuse. | refused(not-applicable) — resolved (undecided in the input): default: refuse. | -> removed — server/internal/ingest/upload/chunk_merger.go:159-169 | -> removed — server/internal/ingest/upload/session_manager.go:229-233 | -> registered-for-merge — accepted open item (questions.md E): a busy-refused merge returns the chunk to registered-for-merge. Old cell: -> merged server/internal/ingest/upload/session_manager.go:225-228 | -> removed — on disk server/internal/ingest/upload/session_manager.go:259-278 | -> staged-recorded ; -> absent — server/internal/ingest/upload/session_manager.go:406-420; `absent` when the manifest write of the record had not landed or failed (`mutate` writes the manifest after it releases the map, server/internal/ingest/upload/session_manager.go:173-184; a failed write answers an error, service.go:563-565), or the chunk file is missing or of another size (the restore drops that index, session_manager.go:433-450; amendment 501) |
| removed | refused(not-applicable) — resolved (undecided in the input): default: refuse. | refused(not-applicable) — resolved (undecided in the input): default: refuse. | refused(not-applicable) — resolved (undecided in the input): default: refuse. | refused(not-applicable) — resolved (undecided in the input): default: refuse. | refused(not-applicable) — resolved (undecided in the input): default: refuse. | refused(not-applicable) — resolved (undecided in the input): default: refuse. | refused(not-applicable) — resolved (undecided in the input): default: refuse. | refused(not-applicable) — resolved (undecided in the input): default: refuse. | -> removed — resolved (undecided in the input): environment event with no caller to refuse: no effect. Default: refuse. |

## Unreachable states

None.

## Resolved cells

| State | Event | Outcome | Decided by |
|---|---|---|---|
| absent | receive-duplicate | `refused(not-applicable)` | default: refuse. [input Open; questions.md F] |
| absent | register | `refused(not-applicable)` | default: refuse. [input Open; questions.md F] |
| absent | merge-ok-cleanup | `refused(not-applicable)` | default: refuse. [input Open; questions.md F] |
| absent | merge-failed | `refused(not-applicable)` | default: refuse. [input Open; questions.md F] |
| absent | merge-busy | `refused(not-applicable)` | default: refuse. [input Open; questions.md F] |
| absent | session-expiry | `refused(not-applicable)` | default: refuse. [input Open; questions.md F] |
| absent | crash-restart | `-> absent` | environment event with no caller to refuse: no effect. Default: refuse. [input Open; questions.md F] |
| staged-recorded | merge-ok-cleanup | `refused(not-applicable)` | default: refuse. [input Open; questions.md F] |
| registered-for-merge | receive | `refused(not-applicable)` | default: refuse. [input Open; questions.md F] |
| merged | receive | `refused(not-applicable)` | default: refuse. [input Open; questions.md F] |
| merged | receive-duplicate | `refused(not-applicable)` | default: refuse. [input Open; questions.md F] |
| merged | register | `refused(not-applicable)` | default: refuse. [input Open; questions.md F] |
| merged | merge | `refused(not-applicable)` | default: refuse. [input Open; questions.md F] |
| merged | merge-busy | `-> registered-for-merge` | accepted open item (questions.md E, migration/QUESTIONS.md): a busy-refused merge returns the chunk to registered-for-merge |
| removed | receive | `refused(not-applicable)` | default: refuse. [input Open; questions.md F] |
| removed | receive-duplicate | `refused(not-applicable)` | default: refuse. [input Open; questions.md F] |
| removed | register | `refused(not-applicable)` | default: refuse. [input Open; questions.md F] |
| removed | merge | `refused(not-applicable)` | default: refuse. [input Open; questions.md F] |
| removed | merge-ok-cleanup | `refused(not-applicable)` | default: refuse. [input Open; questions.md F] |
| removed | merge-failed | `refused(not-applicable)` | default: refuse. [input Open; questions.md F] |
| removed | merge-busy | `refused(not-applicable)` | default: refuse. [input Open; questions.md F] |
| removed | session-expiry | `refused(not-applicable)` | default: refuse. [input Open; questions.md F] |
| removed | crash-restart | `-> removed` | environment event with no caller to refuse: no effect. Default: refuse. [input Open; questions.md F] |
