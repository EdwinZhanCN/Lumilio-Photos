# processing-stage-status

| | |
|---|---|
| Behaviour source | `migration/inputs/machines/processing-stage-status.md` (old server at `44d47d07`): its Guards, Writers and Open sections stay the reference for what each transition checks and writes |
| Owner | `internal/processing` (the table is declared there with `table.New("processing-stage-status", ...)`) |
| Kind | derived |
| State lives in | processing.Summarize(facts, ledger snapshot) |
| Only writer | `none (pure function)` |
| Serialized by | nothing: a pure function of facts read in one snapshot |

## States

| State | Rule (first match wins) | Initial? | Terminal? | Cite |
| --- | --- | --- | --- | --- |
| attention | `failed > 0` | no | no | SM:152-155 |
| working | else `running > 0` (River jobs in state running for this stage's delivery kind) | no | no | SM:156-157 |
| retrying | else `retrying > 0` | no | no | SM:158-159 |
| waiting | else `queued > 0` | no | no | SM:160-161 |
| idle | otherwise | yes | no | SM:162-163 |

Initial: `idle`.

## Events

| Event | Trigger | Cite |
| --- | --- | --- |
| E1 failure_recorded | A terminal failure (stage terminal row; import/backup/places/events/text_search receipt or state failed). | SM:174-181,261-283 |
| E2 failures_cleared | Retry accepted or new request clears terminal rows; or an import failure ages out of the window (`ImportFailureWindow`). | RT:60-135; SM:15-17,261 |
| E3 delivery_running | A River job for the stage's delivery kind enters running. | SM:337-343 |
| E4 delivery_stops | The running job leaves running. | SM:337-343 |
| E5 cooldown_starts | A domain failure sets `retry_after` in the future (asset stages) or a River job becomes retryable (others). | SM:115-120,180-195 |
| E6 cooldown_ends | `retry_after` passes, a new request of a backing-off asset stage row makes its failure row not current (`asset-pipeline-stage` backing_off x E1, SM:189-191; amendment 520), or the retryable job is fetched. | SM:116-122,183-195 |
| E7 work_requested | Pending rows appear. | SM:174-181 |
| E8 work_drained | Pending rows reach zero. | SM:174-181 |

## Table

Cell grammar: DESIGN.md section 5. Every cell is one or more outcomes (`-> state`, `refused(...)`) and a note after ` — `.

(Each cell gives the status after the event, which moves the facts of one instance, or of one retry's batch for E2, with all other facts unchanged; a higher-priority fact keeps the status unchanged.)

| State | E1 failure_recorded | E2 failures_cleared | E3 delivery_running | E4 delivery_stops | E5 cooldown_starts | E6 cooldown_ends | E7 work_requested | E8 work_drained |
| --- | --- | --- | --- | --- | --- | --- | --- | --- |
| attention | -> attention — SM:152 | -> attention ; -> working ; -> retrying ; -> waiting ; -> idle — attention while failed rows remain (a retry takes at most 500, RT:18, :74-78, :122-129; an import failure ages out while another is in the window, SM:261-263; amendment 520), else working if running>0, else retrying if retrying>0, else waiting if queued>0, else idle SM:152-164; amendment 157 | -> attention — (failed outranks running) SM:152 | -> attention — SM:152 | -> attention — SM:152 | -> attention — SM:152 | -> attention — SM:152 | -> attention — (failed rows stay behind their desired version and keep counting) SM:179-181 |
| working | -> attention — SM:152 | -> working — SM:156 | -> working | -> working ; -> retrying ; -> waiting ; -> idle — working while another delivery of the stage's kinds runs (SM:342-347; `server/internal/ingest/queue/queue_setup.go:96-99`; amendment 520), else retrying if retrying>0, else waiting if queued>0, else idle SM:158-164; amendment 157 | -> working ; -> retrying — working while a delivery runs (running outranks retrying) SM:156; retrying for a stage with no asset stage when the delivery that became retryable was the only one running, since it leaves running in the same step (SM:116-122; amendment 520) | -> working — SM:156 | -> working — SM:156 | -> working — until the job stops SM:156 |
| retrying | -> attention — SM:152 | -> retrying — SM:158 | -> working — SM:156 | -> retrying | -> retrying | -> retrying ; -> waiting ; -> idle ; -> working — retrying while another row is in cooldown or another delivery is retryable (SM:185, :344; amendment 520), else waiting if queued>0 else idle (or working if running>0) SM:156-164; amendment 157 | -> retrying — (queued is added behind it) SM:158 | -> idle ; -> retrying — idle for an asset stage, whose retrying rows are pending rows and drain with them (SM:183-185, :192); retrying for any other stage while a retryable delivery of its kinds remains, its retrying count being the deliveries' (SM:116-122) (amendment 520) |
| waiting | -> attention — SM:152 | -> waiting — SM:160 | -> working — SM:156 | -> waiting | -> retrying — SM:158 | -> waiting | -> waiting | -> idle — SM:162 |
| idle | -> attention — SM:152 | -> idle — SM:162 | -> working — SM:156 (a running job with nothing pending) | -> idle | -> retrying — SM:158 | -> idle | -> waiting — SM:160 | -> idle |

## Unreachable states

None.

## Resolved cells

None: the input matrix had no undecided cell.
