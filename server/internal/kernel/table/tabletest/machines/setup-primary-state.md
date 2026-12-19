# setup-primary-state

| | |
|---|---|
| Behaviour source | `migration/inputs/machines/setup-primary-state.md` (old server at `44d47d07`): its Guards, Writers and Open sections stay the reference for what each transition checks and writes |
| Owner | `internal/setup` (the table is declared there with `table.New("setup-primary-state", ...)`) |
| Kind | derived |
| State lives in | setup.AssessPrimary(facts) |
| Only writer | `none (pure function)` |
| Serialized by | nothing: a pure function of facts read in one snapshot |

## States

| State | Meaning | Initial? | Terminal? | Cite |
| --- | --- | --- | --- | --- |
| creatable | Target absent or empty on supported storage; action `create` offered | yes | no | server/internal/storage/setup_primary.go:35,152-153 |
| adoptable | Compatible unregistered marker and complete layout; action `adopt` | no | no | server/internal/storage/setup_primary.go:39,193-195 |
| layout_repairable | Compatible unregistered marker, private workspace or inbox missing; `adopt` only adds directories | no | no | server/internal/storage/setup_primary.go:43,191-192 |
| registered | Marker id already registered in this catalog; cannot adopt | no | no | server/internal/storage/setup_primary.go:46,174-179 |
| nonempty_unmarked | Files without a marker; setup never initializes over them | no | no | server/internal/storage/setup_primary.go:49,154-156 |
| marker_invalid | Unparsable marker, bytes preserved | no | no | server/internal/storage/setup_primary.go:52,158-160 |
| marker_unsupported | Marker from a newer build | no | no | server/internal/storage/setup_primary.go:54,161-164 |
| unavailable | Unobservable, denied, unsupported storage, or a layout directory unreadable | no | no | server/internal/storage/setup_primary.go:57,140-148,166-168,184-188 |

Initial: `creatable`.

## Events

| Event | Trigger | Cite |
| --- | --- | --- |
| marker-written | A valid `.lumiliorepo` appears at the target (restore, copy) | server/internal/storage/setup_primary.go:165,170 |
| marker-corrupted | Marker bytes unparsable | server/internal/storage/setup_primary.go:158-160 |
| marker-newer | Marker from a newer version | server/internal/storage/setup_primary.go:161-164 |
| files-added | Non-marker files appear | server/internal/storage/setup_primary.go:154-156 |
| layout-removed | `.lumilio` private root or inbox removed | server/internal/storage/setup_primary.go:181-195 |
| layout-restored | Missing directories recreated by adoption | server/internal/storage/setup_primary.go:193 |
| registered | Repository row inserted for the marker id (create or adopt) | server/internal/storage/setup_primary.go:174-178; server/internal/storage/repo_manager.go:407-419 |
| access-lost | Target becomes unobservable or storage unsupported | server/internal/storage/setup_primary.go:140-148 |

## Table

Cell grammar: DESIGN.md section 5. Every cell is one or more outcomes (`-> state`, `refused(...)`) and a note after ` — `.

| State | marker-written | marker-corrupted | marker-newer | files-added | layout-removed | layout-restored | registered | access-lost |
| --- | --- | --- | --- | --- | --- | --- | --- | --- |
| creatable | -> adoptable ; -> layout_repairable ; -> registered — -> adoptable or layout_repairable (or registered) server/internal/storage/setup_primary.go:170-195 | -> marker_invalid — server/internal/storage/setup_primary.go:158-160 | -> marker_unsupported — server/internal/storage/setup_primary.go:161-164 | -> nonempty_unmarked — server/internal/storage/setup_primary.go:154-156 | -> creatable — resolved (undecided in the input): environment event with no caller to refuse: no effect. Default: refuse. | refused(not-applicable) — resolved (undecided in the input): default: refuse. | -> registered — server/internal/storage/setup_primary.go:174-178 | -> unavailable — server/internal/storage/setup_primary.go:140-148 |
| adoptable | -> adoptable — server/internal/storage/setup_primary.go:195 | -> marker_invalid — server/internal/storage/setup_primary.go:158-160 | -> marker_unsupported — server/internal/storage/setup_primary.go:161-164 | -> adoptable — (files beside a marker are not inspected) server/internal/storage/setup_primary.go:170-195 | -> layout_repairable — server/internal/storage/setup_primary.go:181-192 | refused(not-applicable) — resolved (undecided in the input): default: refuse. | -> registered — server/internal/storage/setup_primary.go:174-178 | -> unavailable — server/internal/storage/setup_primary.go:140-148 |
| layout_repairable | -> layout_repairable — server/internal/storage/setup_primary.go:191-192 | -> marker_invalid — server/internal/storage/setup_primary.go:158-160 | -> marker_unsupported — server/internal/storage/setup_primary.go:161-164 | -> layout_repairable — server/internal/storage/setup_primary.go:191-192 | -> layout_repairable — server/internal/storage/setup_primary.go:191-192 | -> adoptable — server/internal/storage/setup_primary.go:193-195 | -> registered — server/internal/storage/setup_primary.go:174-178 | -> unavailable — server/internal/storage/setup_primary.go:140-148 |
| registered | -> registered — server/internal/storage/setup_primary.go:174-178 | -> marker_invalid — server/internal/storage/setup_primary.go:158-160 | -> marker_unsupported — server/internal/storage/setup_primary.go:161-164 | -> registered — server/internal/storage/setup_primary.go:174-178 | -> registered — server/internal/storage/setup_primary.go:174-178 | -> registered — server/internal/storage/setup_primary.go:174-178 | refused(not-applicable) — resolved (undecided in the input): default: refuse. | -> unavailable — server/internal/storage/setup_primary.go:140-148 |
| nonempty_unmarked | -> adoptable ; -> layout_repairable ; -> registered — -> adoptable, layout_repairable or registered server/internal/storage/setup_primary.go:170-195 | -> marker_invalid — server/internal/storage/setup_primary.go:158-160 | -> marker_unsupported — server/internal/storage/setup_primary.go:161-164 | -> nonempty_unmarked — server/internal/storage/setup_primary.go:154-156 | -> nonempty_unmarked — resolved (undecided in the input): environment event with no caller to refuse: no effect. Default: refuse. | refused(not-applicable) — resolved (undecided in the input): default: refuse. | refused(not-applicable) — resolved (undecided in the input): default: refuse. | -> unavailable — server/internal/storage/setup_primary.go:140-148 |
| marker_invalid | -> adoptable ; -> layout_repairable ; -> registered — -> adoptable, layout_repairable or registered server/internal/storage/setup_primary.go:170-195 | -> marker_invalid — server/internal/storage/setup_primary.go:158-160 | -> marker_unsupported — server/internal/storage/setup_primary.go:161-164 | -> marker_invalid — server/internal/storage/setup_primary.go:158-160 | -> marker_invalid — resolved (undecided in the input): environment event with no caller to refuse: no effect. Default: refuse. | refused(not-applicable) — resolved (undecided in the input): default: refuse. | refused(not-applicable) — resolved (undecided in the input): default: refuse. | -> unavailable — server/internal/storage/setup_primary.go:140-148 |
| marker_unsupported | -> adoptable ; -> layout_repairable — -> adoptable or layout_repairable (after upgrade) server/internal/storage/setup_primary.go:170-195 | -> marker_invalid — server/internal/storage/setup_primary.go:158-160 | -> marker_unsupported — server/internal/storage/setup_primary.go:161-164 | -> marker_unsupported — server/internal/storage/setup_primary.go:161-164 | -> marker_unsupported — resolved (undecided in the input): environment event with no caller to refuse: no effect. Default: refuse. | refused(not-applicable) — resolved (undecided in the input): default: refuse. | refused(not-applicable) — resolved (undecided in the input): default: refuse. | -> unavailable — server/internal/storage/setup_primary.go:140-148 |
| unavailable | -> (recomputed) — -> re-assessed server/internal/storage/setup_primary.go:131-201 | -> (recomputed) — -> re-assessed server/internal/storage/setup_primary.go:131-201 | -> (recomputed) — -> re-assessed server/internal/storage/setup_primary.go:131-201 | -> (recomputed) — -> re-assessed server/internal/storage/setup_primary.go:131-201 | -> unavailable — resolved (undecided in the input): environment event with no caller to refuse: no effect. Default: refuse. | refused(not-applicable) — resolved (undecided in the input): default: refuse. | refused(not-applicable) — resolved (undecided in the input): default: refuse. | -> unavailable — server/internal/storage/setup_primary.go:140-148 |

## Unreachable states

None.

## Resolved cells

| State | Event | Outcome | Decided by |
|---|---|---|---|
| creatable | layout-removed | `-> creatable` | environment event with no caller to refuse: no effect. Default: refuse. [input Open; questions.md F] |
| creatable | layout-restored | `refused(not-applicable)` | default: refuse. [input Open; questions.md F] |
| adoptable | layout-restored | `refused(not-applicable)` | default: refuse. [input Open; questions.md F] |
| registered | registered | `refused(not-applicable)` | default: refuse. [input Open; questions.md F] |
| nonempty_unmarked | layout-removed | `-> nonempty_unmarked` | environment event with no caller to refuse: no effect. Default: refuse. [input Open; questions.md F] |
| nonempty_unmarked | layout-restored | `refused(not-applicable)` | default: refuse. [input Open; questions.md F] |
| nonempty_unmarked | registered | `refused(not-applicable)` | default: refuse. [input Open; questions.md F] |
| marker_invalid | layout-removed | `-> marker_invalid` | environment event with no caller to refuse: no effect. Default: refuse. [input Open; questions.md F] |
| marker_invalid | layout-restored | `refused(not-applicable)` | default: refuse. [input Open; questions.md F] |
| marker_invalid | registered | `refused(not-applicable)` | default: refuse. [input Open; questions.md F] |
| marker_unsupported | layout-removed | `-> marker_unsupported` | environment event with no caller to refuse: no effect. Default: refuse. [input Open; questions.md F] |
| marker_unsupported | layout-restored | `refused(not-applicable)` | default: refuse. [input Open; questions.md F] |
| marker_unsupported | registered | `refused(not-applicable)` | default: refuse. [input Open; questions.md F] |
| unavailable | layout-removed | `-> unavailable` | environment event with no caller to refuse: no effect. Default: refuse. [input Open; questions.md F] |
| unavailable | layout-restored | `refused(not-applicable)` | default: refuse. [input Open; questions.md F] |
| unavailable | registered | `refused(not-applicable)` | default: refuse. [input Open; questions.md F] |
