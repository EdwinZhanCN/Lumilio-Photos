# agent-pin-mode

| | |
|---|---|
| Behaviour source | `migration/inputs/machines/agent-pin-mode.md` (old server at `44d47d07`): its Guards, Writers and Open sections stay the reference for what each transition checks and writes |
| Owner | `internal/agent` (the table is declared there with `table.New("agent-pin-mode", ...)`) |
| Kind | persisted |
| State lives in | agent_pins |
| Only writer | `agent/store.Pins` |
| Serialized by | the catalog writer: every transition is one write transaction (DESIGN 6.1) |

## States

| State | Meaning | Initial? | Terminal? | Cite |
| --- | --- | --- | --- | --- |
| absent | no row | yes | yes (until a create makes a different pin) | `server/internal/catalog/repo/queries/agent_pins.sql:1-12` |
| frozen | durable snapshot of a ref's asset ids; hydration serves the stored `asset_ids` re-checked for authorization | no (initial for a created row) | no | `server/internal/agent/pins/pins.go:259-265` |
| live | stored snapshot plus a replayable producer plan; hydration replays the plan, falling back to the snapshot | no (initial for a created row) | no | `server/internal/agent/pins/pins.go:230-257` |

Initial: `absent`.

## Events

| Event | Trigger (who/what raises it) | Cite |
| --- | --- | --- |
| CL create-live-replayable | `POST /agent/pins` with `mode=live`, plan op in `filter_assets, search_semantic, search_text, search_people`, no parents, plan versions current, same user | `pins.go:105-108`, `:286-299` |
| CN create-live-nonreplayable | `POST /agent/pins` with `mode=live` but plan not replayable: silently stored `frozen` | `pins.go:105-108` |
| CF create-frozen | `POST /agent/pins` with `mode=frozen`, empty or any other string mode | `pins.go:106-108` |
| HO hydrate-ok | any pin hydration (`AssetIDsWithMeta`) where the live replay succeeds: the pin routes, a chat's pin mention, and the share-link create's pin resolver (`sharing/service.go:232`; DESIGN 6.3, amendment 554) | `pins.go:239-247` |
| HF hydrate-fail | hydration where the live plan is invalid / version-mismatched / replay errors: frozen snapshot used | `pins.go:230-256` |
| UP update | `PATCH /agent/pins/{id}` (title, widget) or `PATCH /agent/pins/layout`; none writes `mode` | `pins.go:170-205`; `agent_pins.sql:29-43` |
| DL delete | `DELETE /agent/pins/{id}` | `pins.go:162-167`, `server/internal/api/agent/pins.go:404-409` |
| PG purge | asset purge removes every pin whose `asset_ids` contains a purged asset | `server/internal/lifecycle/purge.go:175-181` |
| U user-delete | user row deleted -> FK cascade | `server/migrations/000001_storage_baseline.up.sql:105` |
| RS restart | process restart | no handling (nothing in memory) |

## Table

Cell grammar: DESIGN.md section 5. Every cell is one or more outcomes (`-> state`, `refused(...)`) and a note after ` — `.

| State | CL create-live-replayable | CN create-live-nonreplayable | CF create-frozen | HO hydrate-ok | HF hydrate-fail |
| --- | --- | --- | --- | --- | --- |
| absent | -> live — `pins.go:105-108`, `:127-141`, `agent_pins.sql:1-12` | -> frozen — `pins.go:106-108`, `:127-141` | -> frozen — `pins.go:106-108`, `:127-141` | refused(`GetAgentPin` no row -> `ErrNotFound` -> 404) — `pins.go:222-226` | refused — `pins.go:222-226` |
| frozen | refused(each create inserts a fresh `pin_id = uuid.New()`) — `pins.go:140` | refused — `pins.go:140` | refused — `pins.go:140` | -> frozen — (snapshot served, no replay; `hydration_source=frozen_snapshot`) `pins.go:259-265` | -> frozen — (same path; replay is only attempted for `live`) `pins.go:259-265` |
| live | refused — `pins.go:140` | refused — `pins.go:140` | refused — `pins.go:140` | -> live — (`last_successful_refresh_at` set via `TouchAgentPinLiveRefresh`; result of the touch ignored) `pins.go:240-246`, `agent_pins.sql:23-27` | -> live — (mode unchanged; `hydration_source=frozen_fallback`) `pins.go:249-256` |

| State | UP update | DL delete | PG purge | U user-delete | RS restart |
| --- | --- | --- | --- | --- | --- |
| absent | -> absent — (UPDATE matches no row; no error; API still answers "Pin updated") `agent_pins.sql:29-43`, `pins.go:170-205`, `server/internal/api/agent/pins.go:371-385` | -> absent — (DELETE matches none; no error; API answers "Pin deleted", NOT 404) `agent_pins.sql:45-47`, `pins.go:162-167`, `server/internal/api/agent/pins.go:404-409` | -> absent — (matches none) `purge.go:175-181` | -> absent — `000001_storage_baseline.up.sql:105` | -> absent — resolved (undecided in the input): default: unchanged. |
| frozen | -> frozen — (title/widget/layout/updated_at only) `agent_pins.sql:29-43` | -> absent — `agent_pins.sql:45-47` | -> absent — `purge.go:175-181` | -> absent — `000001_storage_baseline.up.sql:105` | -> frozen — resolved (undecided in the input): default: unchanged. |
| live | -> live — `agent_pins.sql:29-43` | -> absent — `agent_pins.sql:45-47` | -> absent — `purge.go:175-181` | -> absent — `000001_storage_baseline.up.sql:105` | -> live — resolved (undecided in the input): default: unchanged. |

## Unreachable states

None.

## Resolved cells

| State | Event | Outcome | Decided by |
|---|---|---|---|
| absent | RS restart | `-> absent` | default: unchanged. [input Open; questions.md F] |
| frozen | RS restart | `-> frozen` | default: unchanged. [input Open; questions.md F] |
| live | RS restart | `-> live` | default: unchanged. [input Open; questions.md F] |
