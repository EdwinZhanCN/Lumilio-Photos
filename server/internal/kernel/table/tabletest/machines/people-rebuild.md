# people-rebuild

| | |
|---|---|
| Behaviour source | `migration/inputs/machines/people-rebuild.md` (old server at `44d47d07`): its Guards, Writers and Open sections stay the reference for what each transition checks and writes |
| Owner | `internal/people` (the table is declared there with `table.New("people-rebuild", ...)`) |
| Kind | memory |
| State lives in | ops.Rebuild (progress, one per process); its fence is a catalog row written by people/store.RebuildFence (DESIGN 6.6) |
| Only writer | `ops.Rebuild` |
| Serialized by | one `cell.Cell` (leaf critical section, no wait inside; DESIGN 6.4) |

## States

| State | Meaning | Initial? | Terminal? | Cite |
| --- | --- | --- | --- | --- |
| idle | no call in progress (no persisted marker) | yes | no | n/a |
| loading | first one writer tx of its own sets the fence naming this rebuild (replacing any fence row), then reading candidates and prior assignments (query-only pool) | no | no | clustering.go:213-235; DESIGN 6.6 (amendment 012) |
| resetting | one writer tx deleting automatic memberships in scope and all empty clusters | no | no | clustering.go:63-86, 241 |
| recognizing | per sub-scope, per face one writer tx (`people/compose.Publish`: the face re-read in any state, decided, founded, assigned and refreshed together); core pass then join pass; then delete empty unconfirmed clusters | no | no | clustering.go:91-134, 136-162, 245-255; DESIGN 6.6 (amendment 564) |
| refreshing | per affected cluster one writer tx (representative, `member_count`, delete if empty); the last one also clears the fence (keyed; `people/compose.Finish`) | no | no | clustering.go:195-205, 261-266; DESIGN 6.6 (amendment 564) |
| done | result returned; the fence was cleared by the last transaction | no | yes | clustering.go:268-290 |
| failed | any error returned to the caller after partial effects; the fence's keyed clearing write was submitted under `Cleanup` (if it was withdrawn the fence is stale, DESIGN 6.6) | no | yes | clustering.go:216, 223, 242, 251, 263; amendments 004, 013 |

Initial: `idle`.

## Events

| Event | Trigger | Cite |
| --- | --- | --- |
| start | POST /api/v1/people/rebuild | api/people/people.go:243 |
| load-ok | candidates and prior assignments read | clustering.go:213-235 |
| reset-ok | reset transaction committed | clustering.go:80-85, 241-244 |
| scope-recognized | one sub-scope finished | clustering.go:246-254 |
| refresh-ok | all affected clusters refreshed | clustering.go:261-267 |
| error | any step returns an error, or request ctx is cancelled | clustering.go:216,223,242,251,263,273,284 |
| concurrent-apply | face-result commit (analysis pipeline) or a user correction runs during the call | clustering.go:86-90 (comment), recognition.go:281 |
| restart (or crash) | the call dies with the process; nothing resumes it | UNKNOWN: none found |
| timeout | none besides request/ctx cancellation | UNKNOWN: none found |

## Event aliases

A declared event, or an input column, that a column of the table decides under another name (DESIGN 5.1).

| Event | Decided by column |
| --- | --- |
| restart / crash | restart |

## Table

Cell grammar: DESIGN.md section 5. Every cell is one or more outcomes (`-> state`, `refused(...)`) and a note after ` — `.

| State | start | load-ok | reset-ok | scope-recognized | refresh-ok |
| --- | --- | --- | --- | --- | --- |
| idle | -> loading — (clustering.go:207-213); the old server let a second concurrent call enter too; here a start while the process's rebuild is active meets that state's cell and is refused (amendment 563) | refused(no call) | refused | refused | refused |
| loading | refused(not-applicable) — resolved (undecided in the input): refuse every start while the process's rebuild is active, whatever the scope of either call (one cell and one fence row per process, DESIGN 6.6): 409 `about/conflict`, nothing written (amendment 563) | -> resetting — (clustering.go:241) | refused | refused | refused |
| resetting | refused(not-applicable) — resolved (undecided in the input): refuse every start while the process's rebuild is active, whatever the scope of either call (one cell and one fence row per process, DESIGN 6.6): 409 `about/conflict`, nothing written (amendment 563) | refused | -> recognizing — (clustering.go:245) | refused | refused |
| recognizing | refused(not-applicable) — resolved (undecided in the input): refuse every start while the process's rebuild is active, whatever the scope of either call (one cell and one fence row per process, DESIGN 6.6): 409 `about/conflict`, nothing written (amendment 563) | refused | refused | -> recognizing ; -> refreshing — -> recognizing (next sub-scope) or -> refreshing (clustering.go:246-266) | -> done — no candidate face in scope: no sub-scope, so no scope-recognized; the refresh loop runs over the prior assignments' clusters (clustering.go:224-225, 247, 262-266); the last refresh transaction clears the fence, keyed; with no affected cluster there is no refresh transaction: the fence is cleared by a keyed write of its own (DESIGN 6.6; amendment 497) |
| refreshing | refused(not-applicable) — resolved (undecided in the input): refuse every start while the process's rebuild is active, whatever the scope of either call (one cell and one fence row per process, DESIGN 6.6): 409 `about/conflict`, nothing written (amendment 563) | refused | refused | refused | -> done — (clustering.go:268-290); the last refresh transaction clears the fence, keyed (DESIGN 6.6); with no affected cluster there is no refresh transaction: the fence is cleared by a keyed write of its own (amendment 497) |
| done | -> loading — (a new call); its first transaction replaces whatever fence row there is (amendment 013) | refused | refused | refused | refused |
| failed | -> loading — (a new call), also over a set fence: the stale fence of the failed rebuild is replaced by the new one in its first transaction (amendments 004, 013) | refused | refused | refused | refused |

| State | error | concurrent-apply | restart |
| --- | --- | --- | --- |
| idle | refused(no call) | -> idle | -> idle |
| loading | -> failed — (clustering.go:216, 223); nothing written but the fence (nothing at all when the fence transaction itself failed); the fence is cleared by a keyed write under `Cleanup` (DESIGN 6.6, amendment 004) | -> loading — a face-result apply that commits after the fence transaction is refused and snoozed (amendment 012); a user correction is not fenced | -> idle — (call lost; no effects but the fence, which startup step 6 clears) |
| resetting | -> failed — ; tx rolled back (clustering.go:70 defer Rollback); the fence is cleared by a keyed write under `Cleanup` (DESIGN 6.6, amendment 004) | -> resetting — (serialized by the writer connection); a face-result apply is refused by the fence | -> idle — (tx rolled back by SQLite); the fence stays for startup step 6 |
| recognizing | -> failed — ; memberships already reset remain unclustered, faces already published remain (clustering.go:251); the fence is cleared by a keyed write under `Cleanup` (DESIGN 6.6, amendment 004) | -> recognizing — (a face already clustered meanwhile is skipped, recognition.go:281; a face inserted after the plan counts as a neighbour); a face-result apply is refused by the fence | -> idle — -> idle; reset committed, partial recognition kept, remaining faces unclustered; nothing resumes ( (undecided in the input) recovery); the fence stays for startup step 6 |
| refreshing | -> failed — (clustering.go:263); recognition effects kept; the fence is cleared by a keyed write under `Cleanup` (DESIGN 6.6, amendment 004) | -> refreshing — a face-result apply is refused by the fence | -> idle — the fence stays for startup step 6 |
| done | -> failed — the result reads after the last refresh fail (clustering.go:268-286, a cancelled request); the fence was already cleared by the last refresh (amendment 497) | -> done — no fence, or the stale fence of this ended rebuild: an apply that saw it ended removes it and proceeds; an apply that submitted before the end is refused once more (DESIGN 6.6, amendment 013) | -> done |
| failed | refused | -> failed — no fence, or the stale fence of this ended rebuild: an apply that saw it ended removes it and proceeds; an apply that submitted before the end is refused once more (DESIGN 6.6, amendment 013) | -> failed — a stale fence is cleared by startup step 6 |

Added columns: events the input declares without a matrix column.

| State | timeout |
| --- | --- |
| idle | -> idle — added column: none beyond the caller's bound; a rebuild whose caller gives up ends through its own events |
| loading | -> loading — added column: none beyond the caller's bound; a rebuild whose caller gives up ends through its own events |
| resetting | -> resetting — added column: none beyond the caller's bound; a rebuild whose caller gives up ends through its own events |
| recognizing | -> recognizing — added column: none beyond the caller's bound; a rebuild whose caller gives up ends through its own events |
| refreshing | -> refreshing — added column: none beyond the caller's bound; a rebuild whose caller gives up ends through its own events |
| done | -> done — added column: none beyond the caller's bound; a rebuild whose caller gives up ends through its own events |
| failed | -> failed — added column: none beyond the caller's bound; a rebuild whose caller gives up ends through its own events |

## Unreachable states

None.

## Resolved cells

| State | Event | Outcome | Decided by |
|---|---|---|---|
| loading | start | `refused(not-applicable)` | default: refuse a second rebuild with 409, whatever its scope (the input's "overlapping scope": the cell and the fence are one per process, amendment 563). [input Open; questions.md F] |
| resetting | start | `refused(not-applicable)` | default: refuse a second rebuild with 409, whatever its scope (the input's "overlapping scope": the cell and the fence are one per process, amendment 563). [input Open; questions.md F] |
| recognizing | start | `refused(not-applicable)` | default: refuse a second rebuild with 409, whatever its scope (the input's "overlapping scope": the cell and the fence are one per process, amendment 563). [input Open; questions.md F] |
| refreshing | start | `refused(not-applicable)` | default: refuse a second rebuild with 409, whatever its scope (the input's "overlapping scope": the cell and the fence are one per process, amendment 563). [input Open; questions.md F] |
| idle | timeout | `-> idle` | column added (the input declares the event and has no column for it): none beyond the caller's bound; a rebuild whose caller gives up ends through its own events |
| loading | timeout | `-> loading` | column added (the input declares the event and has no column for it): none beyond the caller's bound; a rebuild whose caller gives up ends through its own events |
| resetting | timeout | `-> resetting` | column added (the input declares the event and has no column for it): none beyond the caller's bound; a rebuild whose caller gives up ends through its own events |
| recognizing | timeout | `-> recognizing` | column added (the input declares the event and has no column for it): none beyond the caller's bound; a rebuild whose caller gives up ends through its own events |
| refreshing | timeout | `-> refreshing` | column added (the input declares the event and has no column for it): none beyond the caller's bound; a rebuild whose caller gives up ends through its own events |
| done | timeout | `-> done` | column added (the input declares the event and has no column for it): none beyond the caller's bound; a rebuild whose caller gives up ends through its own events |
| failed | timeout | `-> failed` | column added (the input declares the event and has no column for it): none beyond the caller's bound; a rebuild whose caller gives up ends through its own events |
| loading | error | `-> failed` | amendments 004, 012: the fence set by the first transaction of `loading` is cleared by a keyed write under `Cleanup` |
| resetting, recognizing, refreshing | error | `-> failed` | amendment 004: the fence is cleared by a keyed write under `Cleanup`; a withdrawn clear leaves a stale fence (DESIGN 6.6) |
| loading | concurrent-apply | `-> loading` | amendment 012: the fence is set before anything is read, so a face-result apply is refused from the first step of the call |
| done, failed | concurrent-apply | `-> done`, `-> failed` | amendment 013: a fence naming a rebuild the apply saw ended is stale and removed by the apply |
| done, failed | start | `-> loading` | amendments 004, 013: the new rebuild's first transaction replaces a stale fence |
