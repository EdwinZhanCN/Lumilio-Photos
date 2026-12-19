# repository-admission

| | |
|---|---|
| Behaviour source | `migration/inputs/machines/repository-admission.md` (old server at `44d47d07`): its Guards, Writers and Open sections stay the reference for what each transition checks and writes |
| Owner | `internal/storage` (the table is declared there with `table.New("repository-admission", ...)`) |
| Kind | derived |
| State lives in | storage.Admit(repository, facts) |
| Only writer | `none (pure function)` |
| Serialized by | nothing: a pure function of facts read in one snapshot |

## States

| State | Meaning | Initial? | Terminal? | Cite |
| --- | --- | --- | --- | --- |
| allowed | No reasons | yes | no | server/internal/storage/admission/admission.go:101-106 |
| offline | reachability offline (or any unknown value) | no | no | server/internal/storage/admission/admission.go:87-88,95-96 |
| identity_error | reachability identity_error | no | no | server/internal/storage/admission/admission.go:89-90 |
| recovery_required | reachability recovery_required (never written; see repository-reachability) | no | no | server/internal/storage/admission/admission.go:91-92 |
| busy | reachability maintenance, or activity paused with reason maintenance | no | no | server/internal/storage/admission/admission.go:69-70,93-94 |
| paused | activity paused, reason manual or any unknown reason | no | no | server/internal/storage/admission/admission.go:65-66,71-72 |
| low_space | activity paused with reason low_space, or live facts say capacity is known, writable and below the guard | no | no | server/internal/storage/admission/admission.go:67-68,78-79 |
| read_only | live facts say the directory is known not writable | no | no | server/internal/storage/admission/admission.go:75-77 |

Initial: `allowed`.

## Events

| Event | Trigger | Cite |
| --- | --- | --- |
| reachability-active | Repository reachable | server/internal/storage/admission/admission.go:85-86 |
| reachability-offline | Reconciler or ownership failure | server/internal/storage/admission/admission.go:87-88 |
| reachability-identity-error | Marker identity mismatch | server/internal/storage/admission/admission.go:89-90 |
| reachability-maintenance | Lifecycle operation persisted | server/internal/storage/admission/admission.go:93-94 |
| pause-maintenance | Activity paused with reason maintenance (only while active) | server/internal/storage/admission/admission.go:62-72 |
| pause-low-space | Activity paused with reason low_space (only while active) | server/internal/storage/admission/admission.go:62-72 |
| pause-manual | Activity paused with reason manual or an unknown reason (only while active) | server/internal/storage/admission/admission.go:62-72 |
| write-facts-unwritable | `facts.Known && !facts.Writable` | server/internal/storage/admission/admission.go:75-77 |
| write-facts-low-space | `facts.SpaceKnown && facts.LowSpace` | server/internal/storage/admission/admission.go:78-80,121-130 |
| facts-unknown | Zero facts: never invented as refusal | server/internal/storage/admission/admission.go:41-44,121-124 |

## Event aliases

A declared event, or an input column, that a column of the table decides under another name (DESIGN 5.1).

| Event | Decided by column |
| --- | --- |
| pause-maintenance / pause-low-space / pause-manual | pause-maintenance, pause-low-space, pause-manual |

## Table

Cell grammar: DESIGN.md section 5. Every cell is one or more outcomes (`-> state`, `refused(...)`) and a note after ` — `.

Rows are the current decision; a cell is the decision after the event, computed from the rule (the function holds no state, so the "next state" is the function of the new inputs; reasons are cumulative, so the first reason that applies in `CheckUpload`'s switch order wins as the returned error).

| State | reachability-active | reachability-offline | reachability-identity-error | reachability-maintenance | pause-maintenance | pause-low-space | pause-manual | write-facts-unwritable | write-facts-low-space | facts-unknown |
| --- | --- | --- | --- | --- | --- | --- | --- | --- | --- | --- |
| allowed | -> allowed — server/internal/storage/admission/admission.go:85-86 | -> offline — server/internal/storage/admission/admission.go:87-88 | -> identity_error — server/internal/storage/admission/admission.go:89-90 | -> busy — server/internal/storage/admission/admission.go:93-94 | -> busy — server/internal/storage/admission/admission.go:69-70 | -> low_space — server/internal/storage/admission/admission.go:67-68 | -> paused — server/internal/storage/admission/admission.go:65-66 | -> read_only — server/internal/storage/admission/admission.go:75-77 | -> low_space — server/internal/storage/admission/admission.go:78-80 | -> allowed — server/internal/storage/admission/admission.go:75,78 |
| offline | -> allowed ; -> paused ; -> low_space ; -> busy ; -> read_only — (if no pause) server/internal/storage/admission/admission.go:85-86; with a pause or a write fact, the reason `Upload` returns for it: `paused`, `low_space`, `busy` (pause reason maintenance), `read_only` (server/internal/storage/admission/admission.go:59-80; amendment 157) | -> offline — server/internal/storage/admission/admission.go:87-88 | -> identity_error — server/internal/storage/admission/admission.go:89-90 | -> busy — server/internal/storage/admission/admission.go:93-94 | -> offline — (pause reasons only apply while active) server/internal/storage/admission/admission.go:62-63 | -> offline — server/internal/storage/admission/admission.go:62-63 | -> offline — server/internal/storage/admission/admission.go:62-63 | -> offline — (read_only appended; offline reported first in CheckUpload) server/internal/storage/admission/admission.go:75-77,140-143 | -> offline — server/internal/storage/admission/admission.go:140-143 | -> offline — server/internal/storage/admission/admission.go:84-99 |
| identity_error | -> allowed ; -> paused ; -> low_space ; -> busy ; -> read_only — (if no pause) server/internal/storage/admission/admission.go:85-86; with a pause or a write fact, the reason `Upload` returns for it: `paused`, `low_space`, `busy` (pause reason maintenance), `read_only` (server/internal/storage/admission/admission.go:59-80; amendment 157) | -> offline — server/internal/storage/admission/admission.go:87-88 | -> identity_error — server/internal/storage/admission/admission.go:89-90 | -> busy — server/internal/storage/admission/admission.go:93-94 | -> identity_error — server/internal/storage/admission/admission.go:62-63 | -> identity_error — server/internal/storage/admission/admission.go:62-63 | -> identity_error — server/internal/storage/admission/admission.go:62-63 | -> identity_error — server/internal/storage/admission/admission.go:140-146 | -> identity_error — server/internal/storage/admission/admission.go:140-146 | -> identity_error — server/internal/storage/admission/admission.go:89-90 |
| recovery_required | -> allowed ; -> paused ; -> low_space ; -> busy ; -> read_only — (if no pause) server/internal/storage/admission/admission.go:85-86; with a pause or a write fact, the reason `Upload` returns for it: `paused`, `low_space`, `busy` (pause reason maintenance), `read_only` (server/internal/storage/admission/admission.go:59-80; amendment 157, amendment 487) | -> offline — server/internal/storage/admission/admission.go:87-88 | -> identity_error — server/internal/storage/admission/admission.go:89-90 | -> busy — server/internal/storage/admission/admission.go:93-94 | -> recovery_required — server/internal/storage/admission/admission.go:62-63 | -> recovery_required — server/internal/storage/admission/admission.go:62-63 | -> recovery_required — server/internal/storage/admission/admission.go:62-63 | -> recovery_required — server/internal/storage/admission/admission.go:140-146 | -> recovery_required — server/internal/storage/admission/admission.go:140-146 | -> recovery_required — server/internal/storage/admission/admission.go:91-92 |
| busy | -> allowed ; -> paused ; -> low_space ; -> busy ; -> read_only — (if no pause) server/internal/storage/admission/admission.go:85-86; with a pause or a write fact, the reason `Upload` returns for it: `paused`, `low_space`, `busy` (pause reason maintenance), `read_only` (server/internal/storage/admission/admission.go:59-80; amendment 157) | -> offline — server/internal/storage/admission/admission.go:87-88 | -> identity_error — server/internal/storage/admission/admission.go:89-90 | -> busy — server/internal/storage/admission/admission.go:93-94 | -> busy — server/internal/storage/admission/admission.go:69-70 | -> busy — (maintenance reports first) server/internal/storage/admission/admission.go:140-150 | -> busy — server/internal/storage/admission/admission.go:140-150 | -> busy — server/internal/storage/admission/admission.go:140-150 | -> busy — server/internal/storage/admission/admission.go:140-150 | -> busy — server/internal/storage/admission/admission.go:93-94 |
| paused | -> paused — server/internal/storage/admission/admission.go:65-66 | -> offline — server/internal/storage/admission/admission.go:87-88 | -> identity_error — server/internal/storage/admission/admission.go:89-90 | -> busy — server/internal/storage/admission/admission.go:93-94 | -> busy — server/internal/storage/admission/admission.go:69-70 | -> low_space — server/internal/storage/admission/admission.go:67-68 | -> paused — server/internal/storage/admission/admission.go:65-66 | -> paused — (paused before read_only in the switch order) server/internal/storage/admission/admission.go:140-152 | -> paused — server/internal/storage/admission/admission.go:140-152 | -> paused — server/internal/storage/admission/admission.go:65-66 |
| low_space | -> low_space — server/internal/storage/admission/admission.go:67-68 | -> offline — server/internal/storage/admission/admission.go:87-88 | -> identity_error — server/internal/storage/admission/admission.go:89-90 | -> busy — server/internal/storage/admission/admission.go:93-94 | -> busy — server/internal/storage/admission/admission.go:69-70 | -> low_space — server/internal/storage/admission/admission.go:67-68 | -> paused — server/internal/storage/admission/admission.go:65-66 | -> low_space — (low_space before read_only) server/internal/storage/admission/admission.go:140-152 | -> low_space — server/internal/storage/admission/admission.go:78-80 | -> low_space ; -> allowed — -> low_space when the activity is paused for low space server/internal/storage/admission/admission.go:67-68; -> allowed when the low space came from the write facts alone: zero facts add no reason (admission.go:75,78), as `read_only x facts-unknown` reads (amendment 487) |
| read_only | -> read_only — server/internal/storage/admission/admission.go:75-77 | -> offline — server/internal/storage/admission/admission.go:87-88 | -> identity_error — server/internal/storage/admission/admission.go:89-90 | -> busy — server/internal/storage/admission/admission.go:93-94 | -> busy — server/internal/storage/admission/admission.go:69-70 | -> low_space — server/internal/storage/admission/admission.go:67-68 | -> paused — server/internal/storage/admission/admission.go:65-66 | -> read_only — server/internal/storage/admission/admission.go:75-77 | -> low_space — server/internal/storage/admission/admission.go:78-80 | -> allowed — server/internal/storage/admission/admission.go:75,78 |

## Unreachable states

No cell of this table leads to these states from an initial state. They stay declared because the HTTP contract or the catalog can hold the value (questions.md A7); every event in them is decided above.

- `recovery_required`

## Resolved cells

None: the input matrix had no undecided cell.
