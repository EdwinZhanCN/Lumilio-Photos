# lumen-discovery-backend

| | |
|---|---|
| Behaviour source | `migration/inputs/machines/lumen-discovery-backend.md` (old server at `44d47d07`): its Guards, Writers and Open sections stay the reference for what each transition checks and writes |
| Owner | `internal/lumen` (the table is declared there with `table.New("lumen-discovery-backend", ...)`) |
| Kind | memory |
| State lives in | the pinned Lumen SDK (`homenative.Client`, `go.mod` v1.6.0): one resolver status per discovery source. The server keeps no copy (amendment 460) |
| Only writer | the SDK's resolvers, each of its own source (input: Writers and concurrency, LU:220-226). The server only reads: `ops.Discovery` calls `DiscoveryStatuses()` and `Nodes()` and folds the per-source states with `lumen.Fold`; no server code steps this table |
| Serialized by | the SDK: each resolver under its own `statusMu` (input: CP:215-228); kind `external` in DESIGN 5.4 |
| What the table is for | the record of the old observable, the four aggregate states and which source event leads where, held cell by cell against `lumen.DiscoveryTable` by `tabletest.Conform` (DESIGN 5.3). The SDK pinned in `go.mod` (DESIGN 3.4) is what keeps this behaviour; the table is what a change of the SDK version, or a replacement of it, is checked against (input: Open). It is not a runtime guard: production code never calls `Step` or `Apply` on it |

## States

| State | Meaning | Initial? | Terminal? | Cite |
| --- | --- | --- | --- | --- |
| (none) | No discovery source exists: before the server's start chose the disabled service or the client. The source of E1 and E11 (amendments 443, 504, 507, 512) | yes (pseudo) | no | LU:130-139 |
| disabled | ML switched off (or no source configured); fixed | no (E11 takes (none) to it) | yes | LU:201-208; RS:41 |
| starting | Source created or first scan running; no completed scan yet | no (E1 takes (none) to it) | no | MD:104,191; BR:36; ST:39; CP:64,239 |
| healthy | Last scan or snapshot succeeded | no | no | MD:295; BR:165; ST:77; CP:250 |
| degraded | Last scan or supervisor run failed; prior node observations are kept | no | no | MD:320; BR:154; CP:222,263 |

Derivation (amendment 513): the state of a source is what the composite reports for it (CP:208-229), derived from two facts, tried in this order: the supervisor's `degraded` flag set -> `degraded` (CP:221-224); else the child resolver's own `State` (MD, BR, ST). The supervisor's own `State` (CP:64, :239, :250, :263) is read only for a child without `ResolverStatuses` (CP:217-220), and the client builds none (HN:152-160; MD:112, BR:42, ST:45). E10 sets the flag (CP:255-266), E9 clears it (CP:243-253), no other event touches it. So `starting` and `healthy` are a clear flag and that child state; `degraded` is a set flag (any child state) or a clear flag and a child in `degraded`. The disabled service's fixed source has no composite (LU:201-208).

Initial: `(none)`.

## Events

| Event | Trigger | Cite |
| --- | --- | --- |
| E1 source_created | Resolver constructed (Server start with ML enabled); one per source the client builds (HN:152-160), stepped from `(none)` (amendment 512). | MD:104; BR:36; ST:39; CP:62-65 |
| E2 scan_started | mDNS scan begins; sets `starting` only while no scan has ever completed. | MD:186-193 |
| E3 scan_succeeded | mDNS scan completes: nodes replaced, `ConsecutiveFailures=0`. | MD:285-300 |
| E4 scan_failed | mDNS query fails: prior observations kept, failures+1. | MD:316-330 |
| E5 broker_success | Broker snapshot received. | BR:158-170 |
| E6 broker_failure | Broker connection or snapshot error. | BR:148-158 |
| E7 static_resolved | Static nodes resolved. | ST:70-80 |
| E8 supervisor_starting | Composite starts a child: writes only the supervisor's own `State` (`starting` if it never completed a scan), which is not read; the flag and the child are unchanged (CP:232-241; amendment 513). | CP:234-243 |
| E9 supervisor_active | Child supervisor running: clears the supervisor's `degraded` flag and failures (CP:243-253); the source then shows the child's own state (amendment 513). | CP:245-254 |
| E10 supervisor_failure | Child supervisor exited or errored; sets the supervisor's `degraded` flag (CP:255-266). | CP:256-268 |
| E11 ml_disabled | Server configured with ML off: the disabled service's one fixed source `lumen` (LU:201-208); stepped from `(none)` (amendment 512). | LU:130-139, 171-210 |

## Table

Cell grammar: DESIGN.md section 5. Every cell is one or more outcomes (`-> state`, `refused(...)`) and a note after ` — `.

| State | E1 source_created | E2 scan_started | E3 scan_succeeded | E4 scan_failed | E5 broker_success | E6 broker_failure |
| --- | --- | --- | --- | --- | --- | --- |
| (none) | -> starting — MD:104; BR:36; ST:39; CP:64 (amendment 512) | refused(not-applicable) — no source exists; no resolver runs before it is constructed (amendment 512) | refused(not-applicable) — no source exists; no resolver runs before it is constructed (amendment 512) | refused(not-applicable) — no source exists; no resolver runs before it is constructed (amendment 512) | refused(not-applicable) — no source exists; no resolver runs before it is constructed (amendment 512) | refused(not-applicable) — no source exists; no resolver runs before it is constructed (amendment 512) |
| disabled | refused(not-applicable) — the start picks the disabled service or the client once; no resolver is constructed while ML is off (LU:130-139, 171-210) (amendment 512) | refused(not-applicable) — resolved (undecided in the input): default: refuse | refused(not-applicable) — resolved (undecided in the input): default: refuse | refused(not-applicable) — resolved (undecided in the input): default: refuse | refused(not-applicable) — resolved (undecided in the input): default: refuse | refused(not-applicable) — resolved (undecided in the input): default: refuse |
| starting | refused(not-applicable) — resolved (undecided in the input): default: refuse | -> starting — MD:191 | -> healthy — MD:295 | -> degraded — MD:320 | -> healthy — BR:165 | -> degraded — BR:154 |
| healthy | refused(not-applicable) — resolved (undecided in the input): default: refuse | -> healthy — (state kept once a scan has completed) MD:189-192 | -> healthy — MD:295 | -> degraded — MD:320 | -> healthy — BR:165 | -> degraded — BR:154 |
| degraded | refused(not-applicable) — resolved (undecided in the input): default: refuse | -> degraded — (state kept once a scan has completed) MD:189-192 | -> healthy ; -> degraded — the child is healthy (MD:295); the source stays degraded while the flag is set, until E9 (CP:221-224) (amendment 513) | -> degraded — MD:320 | -> healthy ; -> degraded — the child is healthy (BR:165); the source stays degraded while the flag is set, until E9 (CP:221-224) (amendment 513) | -> degraded — BR:154 |

| State | E7 static_resolved | E8 supervisor_starting | E9 supervisor_active | E10 supervisor_failure | E11 ml_disabled |
| --- | --- | --- | --- | --- | --- |
| (none) | refused(not-applicable) — no source exists; no resolver runs before it is constructed (amendment 512) | refused(not-applicable) — no source exists; no resolver runs before it is constructed (amendment 512) | refused(not-applicable) — no source exists; no resolver runs before it is constructed (amendment 512) | refused(not-applicable) — no source exists; no resolver runs before it is constructed (amendment 512) | -> disabled — LU:201-208 (amendment 512) |
| disabled | refused(not-applicable) — resolved (undecided in the input): default: refuse | refused(not-applicable) — resolved (undecided in the input): default: refuse | refused(not-applicable) — resolved (undecided in the input): default: refuse | refused(not-applicable) — resolved (undecided in the input): default: refuse | refused(not-applicable) — the disabled source is made once, (none) x E11 (amendment 512) |
| starting | -> healthy — ST:77 | -> starting — the supervisor's own State only, not read (CP:232-241); flag and child unchanged (amendment 513) | -> starting — the flag was clear and stays clear; the supervisor's own State write is not read (CP:217-224, :243-253); mDNS and broker stay starting until their first scan or snapshot (MD:127-131; BR:58-96) (amendment 513) | -> degraded — CP:263 | refused(not-applicable) — resolved (undecided in the input): default: refuse |
| healthy | -> healthy — ST:77 | -> healthy — the supervisor's own State only, not read (CP:232-241); flag and child unchanged (amendment 513) | -> healthy — the flag was clear; the child's own healthy shows (the static resolver writes it inside Watch, before E9: ST:54-84, CP:148-166) (amendment 513) | -> degraded — CP:263 | refused(not-applicable) — resolved (undecided in the input): default: refuse |
| degraded | -> degraded — the static resolver never writes degraded (ST:39, :77), so a degraded static source has the flag set; E7 runs inside Watch, before E9 clears it (CP:148-166, :221-224) (amendment 513) | -> degraded — the supervisor's own State only, not read (CP:232-241); flag and child unchanged (amendment 513) | -> starting ; -> healthy ; -> degraded — the flag cleared, the child's own state shows: degraded when the child's own last scan or snapshot failed (MD:320; BR:154), else whatever the child holds (CP:217-224, :243-253) (amendment 513) | -> degraded — CP:263 | refused(not-applicable) — resolved (undecided in the input): default: refuse |

## Unreachable states

None.

## Resolved cells

| State | Event | Outcome | Decided by |
|---|---|---|---|
| disabled | E2 scan_started | `refused(not-applicable)` | default: refuse [questions.md F: no line of the input decides the pair, so refuse] |
| disabled | E3 scan_succeeded | `refused(not-applicable)` | default: refuse [questions.md F: no line of the input decides the pair, so refuse] |
| disabled | E4 scan_failed | `refused(not-applicable)` | default: refuse [questions.md F: no line of the input decides the pair, so refuse] |
| disabled | E5 broker_success | `refused(not-applicable)` | default: refuse [questions.md F: no line of the input decides the pair, so refuse] |
| disabled | E6 broker_failure | `refused(not-applicable)` | default: refuse [questions.md F: no line of the input decides the pair, so refuse] |
| starting | E1 source_created | `refused(not-applicable)` | default: refuse [questions.md F: no line of the input decides the pair, so refuse] |
| healthy | E1 source_created | `refused(not-applicable)` | default: refuse [questions.md F: no line of the input decides the pair, so refuse] |
| degraded | E1 source_created | `refused(not-applicable)` | default: refuse [questions.md F: no line of the input decides the pair, so refuse] |
| disabled | E7 static_resolved | `refused(not-applicable)` | default: refuse [questions.md F: no line of the input decides the pair, so refuse] |
| disabled | E8 supervisor_starting | `refused(not-applicable)` | default: refuse [questions.md F: no line of the input decides the pair, so refuse] |
| disabled | E9 supervisor_active | `refused(not-applicable)` | default: refuse [questions.md F: no line of the input decides the pair, so refuse] |
| disabled | E10 supervisor_failure | `refused(not-applicable)` | default: refuse [questions.md F: no line of the input decides the pair, so refuse] |
| starting | E11 ml_disabled | `refused(not-applicable)` | default: refuse [questions.md F: no line of the input decides the pair, so refuse] |
| healthy | E11 ml_disabled | `refused(not-applicable)` | default: refuse [questions.md F: no line of the input decides the pair, so refuse] |
| degraded | E11 ml_disabled | `refused(not-applicable)` | default: refuse [questions.md F: no line of the input decides the pair, so refuse] |
| (none) | E2 scan_started | `refused(not-applicable)` | amendment 512 |
| (none) | E3 scan_succeeded | `refused(not-applicable)` | amendment 512 |
| (none) | E4 scan_failed | `refused(not-applicable)` | amendment 512 |
| (none) | E5 broker_success | `refused(not-applicable)` | amendment 512 |
| (none) | E6 broker_failure | `refused(not-applicable)` | amendment 512 |
| (none) | E7 static_resolved | `refused(not-applicable)` | amendment 512 |
| (none) | E8 supervisor_starting | `refused(not-applicable)` | amendment 512 |
| (none) | E9 supervisor_active | `refused(not-applicable)` | amendment 512 |
| (none) | E10 supervisor_failure | `refused(not-applicable)` | amendment 512 |
| disabled | E1 source_created | `refused(not-applicable)` | amendment 512 |
| disabled | E11 ml_disabled | `refused(not-applicable)` | amendment 512 |
