# location-cluster-geocode

| | |
|---|---|
| Behaviour source | `migration/inputs/machines/location-cluster-geocode.md` (old server at `44d47d07`): its Guards, Writers and Open sections stay the reference for what each transition checks and writes |
| Owner | `internal/place` (the table is declared there with `table.New("location-cluster-geocode", ...)`) |
| Kind | persisted |
| State lives in | location_clusters.geocode_status |
| Only writer | `place/store.Clusters` |
| Serialized by | the catalog writer: every transition is one write transaction (DESIGN 6.1) |

## States

| State | Meaning | Initial? | Terminal? | Cite |
| --- | --- | --- | --- | --- |
| Absent | no cluster row | yes | no | n/a |
| pending | awaiting reverse geocode (geocoding enabled); may carry `geocode_next_attempt_at` backoff | yes (when enabled) | no | server/internal/places/service.go:708-709 |
| disabled | geocoding disabled; `provider='disabled'` | yes (when disabled) | no | service.go:711-712; locations.sql:164-165 |
| cached | label copied from `reverse_geocode_cache` | no | no | service.go:917 |
| resolved | label from the provider, cache row upserted | no | no | service.go:934 |
| failed | provider error non-retryable or `attempt >= maxProviderAttempts (8)` | no | no (reset by settings change) | service.go:842-843, constant :32 |

Initial: `Absent`, `pending`, `disabled`.

## Events

| Event | Trigger | Cite |
| --- | --- | --- |
| cluster-create | location projection commit creates a cluster | service.go:366-381 |
| topology-update | projection commit updates centroid/photo_count; clears label, country, region, city, attempts, next attempt; sets status and provider from the geocoding settings read in the same transaction, as cluster-create does (pending, or disabled with `provider='disabled'`; amendment 440) | service.go:403-415, 699-713; locations.sql:80-95 |
| cache-hit | resolution prepare finds `reverse_geocode_cache` | service.go:814-824, 913-920 |
| provider-ok | provider returns a result | service.go:859-863, 929-936 |
| provider-retryable | provider error, `attempt < 8` and retryable | service.go:838-846 |
| provider-fatal | non-retryable error or attempt >= 8 | service.go:842-843 |
| geocoding-disabled | settings change enabled -> disabled | system/settings.go:460-463; locations.sql:162-169 |
| source-changed | settings change with new source key while enabled | system/settings.go:464-467; locations.sql:171-182 |
| user-agent-changed | settings change of user agent only | system/settings.go:468-471; locations.sql:184-192 |
| cluster-emptied | projection deletes cluster with no remaining photos | service.go:396-402 |
| repository-delete (or owner delete) | the Repository (or owner) row is deleted: the cascade of `location_clusters.repository_id` (and `owner_id`) removes the cluster whatever its geocode state (followers.tsv; amendments 231, 332) | migration:790-791 |
| restart (or timeout) | no startup code; backoff is `geocode_next_attempt_at` compared to now | locations.sql:156-158; UNKNOWN: none other |

## Event aliases

A declared event, or an input column, that a column of the table decides under another name (DESIGN 5.1).

| Event | Decided by column |
| --- | --- |
| restart / timeout | restart |

## Table

Cell grammar: DESIGN.md section 5. Every cell is one or more outcomes (`-> state`, `refused(...)`) and a note after ` — `.

Cell notation: every provider/cache write is guarded by `geocoding_revision` (G1); a mismatched revision updates zero rows silently in the UPDATE (the preceding settings check raises stale, G2).

| State | cluster-create | topology-update | cache-hit | provider-ok | provider-retryable | provider-fatal |
| --- | --- | --- | --- | --- | --- | --- |
| Absent | -> pending ; -> disabled — -> pending if enabled, -> disabled if not (service.go:370-380, 699-713) | refused(no row: `UPDATE ... WHERE cluster_id` matches nothing; service.go:415-420 raises an error if affected != 1) | refused(not-applicable) — resolved (undecided in the input): default: refuse | refused(not-applicable) — resolved (undecided in the input): default: refuse | refused(not-applicable) — resolved (undecided in the input): default: refuse | refused(not-applicable) — resolved (undecided in the input): default: refuse |
| pending | refused(unique geohash conflict; undecided in the old code if CreateLocationCluster errors) | -> pending ; -> disabled — pending when geocoding is enabled, disabled (`provider='disabled'`) when it is not: `locationTopologyGeocodingState` (service.go:403-415, 699-713; amendment 440) | -> cached — (service.go:917) | -> resolved — (service.go:934) | -> pending — , attempts+1, next attempt set (service.go:941-943; locations.sql:276-285) | -> failed — (service.go:842-843) |
| disabled | refused(not-applicable) — resolved (undecided in the input): default: refuse | -> pending ; -> disabled — pending when geocoding is enabled, disabled (`provider='disabled'`) when it is not: `locationTopologyGeocodingState` (service.go:403-415, 699-713; amendment 440) | refused(not-applicable) — resolved (undecided in the input): default: refuse | refused(not-applicable) — resolved (undecided in the input): default: refuse | refused(not-applicable) — resolved (undecided in the input): default: refuse | refused(not-applicable) — resolved (undecided in the input): default: refuse |
| cached | refused(not-applicable) — resolved (undecided in the input): default: refuse | -> pending ; -> disabled — labels cleared; pending when geocoding is enabled, disabled (`provider='disabled'`) when it is not: `locationTopologyGeocodingState` (service.go:403-415, 699-713; amendment 440) | -> cached — (only if returned to pending first; not listed otherwise) | refused(not-applicable) — resolved (undecided in the input): default: refuse | refused(not-applicable) — resolved (undecided in the input): default: refuse | refused(not-applicable) — resolved (undecided in the input): default: refuse |
| resolved | refused(not-applicable) — resolved (undecided in the input): default: refuse | -> pending ; -> disabled — labels cleared; pending when geocoding is enabled, disabled (`provider='disabled'`) when it is not: `locationTopologyGeocodingState` (service.go:403-415, 699-713; amendment 440) | refused(not-applicable) — resolved (undecided in the input): default: refuse | refused(not-applicable) — resolved (undecided in the input): default: refuse | refused(not-applicable) — resolved (undecided in the input): default: refuse | refused(not-applicable) — resolved (undecided in the input): default: refuse |
| failed | refused(not-applicable) — resolved (undecided in the input): default: refuse | -> pending ; -> disabled — pending when geocoding is enabled, disabled (`provider='disabled'`) when it is not: `locationTopologyGeocodingState` (service.go:403-415, 699-713; amendment 440) | refused(not-applicable) — resolved (undecided in the input): default: refuse | refused(not-applicable) — resolved (undecided in the input): default: refuse | refused(not-applicable) — resolved (undecided in the input): default: refuse | refused(not-applicable) — resolved (undecided in the input): default: refuse |

| State | geocoding-disabled | source-changed | user-agent-changed | cluster-emptied | restart |
| --- | --- | --- | --- | --- | --- |
| Absent | -> Absent — (no rows) | -> Absent | -> Absent | refused(no row) | -> Absent — resolved (undecided in the input): default: none. |
| pending | -> disabled — (locations.sql:164-169) | -> pending — (attempts 0, labels cleared, locations.sql:171-182) | -> pending — (attempts 0, backoff cleared, locations.sql:186-192) | -> Absent — (service.go:396) | -> pending — (stays; resumed only while the `location-resolution-pipeline` row is due: `projection_version>applied_revision`, no terminal error, ingest/queue/scheduler.go:363, and, amendment 440, `source_revision` equal to the geocoding revision) |
| disabled | -> disabled — (not matched by `IN ('pending','failed')`) | -> pending — (locations.sql:171-182) | -> pending — (locations.sql:187) | -> Absent | -> disabled |
| cached | -> cached — (unmatched) | -> pending — (locations.sql:178, `WHERE 1=1`) | -> cached — (CASE keeps it, locations.sql:186-189) | -> Absent | -> cached |
| resolved | -> resolved — (unmatched) | -> pending — (locations.sql:178) | -> resolved | -> Absent | -> resolved |
| failed | -> disabled — (locations.sql:164-169) | -> pending — (locations.sql:178) | -> pending — (locations.sql:187) | -> Absent | -> failed |

| State | repository-delete (or owner delete) |
| --- | --- |
| Absent | -> Absent — (no row) |
| pending | -> Absent — (cascade, migration:790-791; amendment 332) |
| disabled | -> Absent — (cascade, migration:790-791; amendment 332) |
| cached | -> Absent — (cascade, migration:790-791; amendment 332) |
| resolved | -> Absent — (cascade, migration:790-791; amendment 332) |
| failed | -> Absent — (cascade, migration:790-791; amendment 332) |

## Unreachable states

None.

## Resolved cells

| State | Event | Outcome | Decided by |
|---|---|---|---|
| Absent | cache-hit | `refused(not-applicable)` | default: refuse [questions.md F: no line of the input decides the pair, so refuse] |
| Absent | provider-ok | `refused(not-applicable)` | default: refuse [questions.md F: no line of the input decides the pair, so refuse] |
| Absent | provider-retryable | `refused(not-applicable)` | default: refuse [questions.md F: no line of the input decides the pair, so refuse] |
| Absent | provider-fatal | `refused(not-applicable)` | default: refuse [questions.md F: no line of the input decides the pair, so refuse] |
| disabled | cluster-create | `refused(not-applicable)` | default: refuse [questions.md F: no line of the input decides the pair, so refuse] |
| disabled | cache-hit | `refused(not-applicable)` | default: refuse [questions.md F: no line of the input decides the pair, so refuse] |
| disabled | provider-ok | `refused(not-applicable)` | default: refuse [questions.md F: no line of the input decides the pair, so refuse] |
| disabled | provider-retryable | `refused(not-applicable)` | default: refuse [questions.md F: no line of the input decides the pair, so refuse] |
| disabled | provider-fatal | `refused(not-applicable)` | default: refuse [questions.md F: no line of the input decides the pair, so refuse] |
| cached | cluster-create | `refused(not-applicable)` | default: refuse [questions.md F: no line of the input decides the pair, so refuse] |
| cached | provider-ok | `refused(not-applicable)` | default: refuse [questions.md F: no line of the input decides the pair, so refuse] |
| cached | provider-retryable | `refused(not-applicable)` | default: refuse [questions.md F: no line of the input decides the pair, so refuse] |
| cached | provider-fatal | `refused(not-applicable)` | default: refuse [questions.md F: no line of the input decides the pair, so refuse] |
| resolved | cluster-create | `refused(not-applicable)` | default: refuse [questions.md F: no line of the input decides the pair, so refuse] |
| resolved | cache-hit | `refused(not-applicable)` | default: refuse [questions.md F: no line of the input decides the pair, so refuse] |
| resolved | provider-ok | `refused(not-applicable)` | default: refuse [questions.md F: no line of the input decides the pair, so refuse] |
| resolved | provider-retryable | `refused(not-applicable)` | default: refuse [questions.md F: no line of the input decides the pair, so refuse] |
| resolved | provider-fatal | `refused(not-applicable)` | default: refuse [questions.md F: no line of the input decides the pair, so refuse] |
| failed | cluster-create | `refused(not-applicable)` | default: refuse [questions.md F: no line of the input decides the pair, so refuse] |
| failed | cache-hit | `refused(not-applicable)` | default: refuse [questions.md F: no line of the input decides the pair, so refuse] |
| failed | provider-ok | `refused(not-applicable)` | default: refuse [questions.md F: no line of the input decides the pair, so refuse] |
| failed | provider-retryable | `refused(not-applicable)` | default: refuse [questions.md F: no line of the input decides the pair, so refuse] |
| failed | provider-fatal | `refused(not-applicable)` | default: refuse [questions.md F: no line of the input decides the pair, so refuse] |
| Absent | restart | `-> Absent` | default: none. [input Open; questions.md F] |
