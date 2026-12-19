# agent-ref

| | |
|---|---|
| Behaviour source | `migration/inputs/machines/agent-ref.md` (old server at `44d47d07`): its Guards, Writers and Open sections stay the reference for what each transition checks and writes |
| Owner | `internal/agent` (the table is declared there with `table.New("agent-ref", ...)`) |
| Kind | persisted |
| State lives in | agent_refs |
| Only writer | `agent/store.Refs` |
| Serialized by | the catalog writer: every transition is one write transaction (DESIGN 6.1). The thread's counter, the number a seeded create takes its sequence from, is process memory: the cell `ops.RefCounters` of `agent-svc`, one per generation (DESIGN 6.4, "Agent ref counters"; the old `scopeRefs.counter`, `store.go:38-41`; amendment 553). Every C, the chat's included, is numbered inside the one bracket `ops.numbered`, which reserves before the transaction and settles or releases after it; every G and every L is read inside the one bracket `ops.readRefs`, which begins the read only while no seeded reservation of the thread is in flight and ends it with its raise, and a reservation made while a read is in flight is floor `0` (amendment 559). Within one counter epoch no create takes the sequence of a live row another create of the epoch committed, and every create takes a sequence above every live row a create of the epoch committed before its reservation or a G or L of the epoch answered from a snapshot taken before its commit; a row a delete removed (D, T, P, S, U) is out of it, and a create of a later epoch may replace (upsert) only a row of an earlier epoch that no create of the later epoch committed and no G or L of it answered (DESIGN 6.4, the numbering invariant; amendments 557, 558, 559) |

## States

| State | Meaning | Initial? | Terminal? | Cite |
| --- | --- | --- | --- | --- |
| absent | no row and no hot copy | yes | yes | `store.go:199-205` (Get on no row -> NotFound) |
| hot | row exists and visible, hot copy in memory | no | no | `store.go:154`, `:329-340` |
| cold | row exists and visible, no hot copy (evicted, idle-expired, or after restart) | no | no | `store.go:342-347`, `:196-222` |
| expired | row exists but invisible: `expires_at <= now` and the thread is not `active`/`awaiting_confirmation`; kept until the janitor deletes it | no | no | `server/internal/catalog/repo/queries/agent.sql:132-141`, `:183-192` |

Initial: `absent`.

## Events

| Event | Trigger (who/what raises it) | Cite |
| --- | --- | --- |
| C create | a producer tool or transformer calls `Create` (upsert of the row on its ref id, `expires_at = now + ttl`); P purge-expired runs first in its transaction. The new ref's sequence is `floor + 1` when the thread's counter is seeded (`Refs.Create`'s `floor`, the floor of a reservation of `ops.RefCounters` that the bracket `ops.numbered` took for every create: one number for a tool's or a transformer's, one per ref for the chat's, DESIGN 6.4; amendment 557, before which the chat read the counter without reserving and a cancelled run's abandoned tool could take its number), else one more than the largest sequence of the thread's rows after P (the old lazy reload of an unseeded counter from the visible rows, `store.go:112-114`, `:296-314`; amendments 518, 553). A seeded sequence may equal an existing row's, and with the same hint name its id: the upsert then replaces plan, asset_ids, summary, truncated, last_accessed_at and expires_at and keeps created_at and sequence (`agent.sql:113-125`; amendment 553). A seeded floor is reserved only while no floor-`0` create of the thread is in flight, so a seeded create never takes the sequence of an unseeded one beside it (the old mutex held through the reload, `counter++` and the upsert, `store.go:104-136`; amendment 555). A committed create raises the counter to its sequence; a refused one leaves it (a reservation is given back, and a chat's numbers past its last created ref go back too, amendment 557; never below a G or L raise since the reservation, amendment 558) (the old counter moved only after the authorization, `store.go:93-98`, `:116`). A seeded floor is reserved only while no G or L of the thread is in flight, and a G or L waits for the seeded creates in flight, so no create takes the sequence of a row a G or L of its epoch answered, whenever the read ran (the old mutex held by `Get` from its row read through its raise, `store.go:164-165`, `:219`; amendment 559) | `store.go:91-157`; `agent.sql:113-125` |
| P purge-expired | in the transaction of every create (C), before its sequence is read: the thread's rows that are invisible at that moment (`expired`: `expires_at <= now` and the thread neither `active` nor `awaiting_confirmation`; the predicate of `DeleteExpiredAgentRefs` for one thread) are deleted (questions.md E20, taken; a create after the first finds only rows that expired since, which S would delete; amendment 518) | `agent.sql:183-192`; `store.go:112-114`, `:296-314` |
| G get | `Get` by a tool, an effect tool's prepare, a pin create from a ref, or HTTP hydration (never writes the catalog); a Get that answers the ref raises the thread's counter to the ref's sequence, a refused one leaves it, and no give-back of a reservation undoes the raise (`store.go:219`; amendments 553, 558). The read and its raise are one bracket, `ops.readRefs`: it begins only while no seeded create of the thread is in flight, waiting for those in flight within `ReadSnapshot`, so it answers the row a create in flight leaves, never one the create then replaces (`store.go:164-165`, the mutex held from the row read through the raise; amendment 559) | `store.go:163-223` |
| L list | `List` (ledger for the instruction) loads the scope's visible rows; it raises the thread's counter to the largest sequence of the rows it read, before any membership filter, and leaves it when it read none; no give-back undoes it (`store.go:235`, `:308`; amendments 553, 558); it is read inside `ops.readRefs`, as G (`store.go:226-235`, the mutex held through the load and the raise; amendment 559) | `store.go:225-253`, `:296-314` |
| V evict | per-scope cap (>64 hot) or user/global hot budget exceeded: oldest `LastAccess` removed from memory only | `store.go:337-339`, `:354-370`, `:384-394` |
| Y idle-ttl | hot copy with `now - LastAccess > ttl` dropped lazily in `Get`/`List` and actively in `sweep` | `store.go:171-172`, `:240-242`, `:414-416` |
| M membership-revoked | `AuthorizeAssetIDs` fails for the ref's assets (assets deleted/unshared) | `store.go:174-178`, `:210-214`, `:243-248` |
| R release | thread run ends `completed` or `failed`: `expires_at = now + ttl` and `last_accessed_at = now` for all rows of the thread, inside the finish transaction (`agent-run` header, DESIGN 6.3) and only when `FinishAgentThread` changed the thread row, i.e. the thread is still bound to the run being finished; a finish of an earlier run changes nothing here (amendment 055) | `store.go:257-275`; `agent.sql:176-181`; `agent_service.go:510-516` |
| D delete-scope | thread run ends `cancelled`: all rows of the thread deleted, inside the finish transaction (`agent-run` header, DESIGN 6.3) and only when `FinishAgentThread` changed the thread row, i.e. the thread is still bound to the run being finished; a finish of an earlier run changes nothing here (amendment 055). Every finish answered `cancelled` forgets the thread's counter after its commit, bound or not, as the old `DeleteScope` dropped the scope on every cancelled finish (`store.go:277-283`, `agent_service.go:504-506`, `:531`; amendment 553); a counter with a create in flight (a cancelled run's tool between its reservation and its commit) or a G or L in flight is forgotten when the last of them ends, as the old delete waited on the create's and the get's mutex (`store.go:104-136`, `:164-165`; amendments 556, 559) | `store.go:277-294`; `agent.sql:172-174`; `agent_service.go:531` |
| T trim | a later `Create` in the thread leaves more than 64 rows: rows past the cap by `last_accessed_at DESC, sequence DESC` are deleted | `agent.sql:159-170`; `store.go:139-149` |
| X expiry | wall time passes `expires_at` while the thread is completed/cancelled/failed | `agent.sql:132-141` |
| S sweep | janitor: `DeleteExpiredAgentRefs` (expired rows of non-live threads); the same pass forgets every thread counter with nothing in flight that no C, G or L touched for more than `RefTTL` (the old sweep dropped a scope once its hot copies were idle past the TTL, `store.go:411-420`; amendment 553) | `agent.sql:183-192`; `store.go:396-426` |
| U cascade | thread or user deleted | `000001_storage_baseline.up.sql:135`, `:154` |
| H restart | process restart: hot map is lost; counter reloaded lazily: the cell `ops.RefCounters` is a generation's and starts empty, so every thread is unseeded until a C, G or L of the new generation (amendment 553, which restores this line over 518's stored maximum) | no explicit handling; `store.go:112-114`, `:296-314` |

## Table

Cell grammar: DESIGN.md section 5. Every cell is one or more outcomes (`-> state`, `refused(...)`) and a note after ` — `.

Events C-R:

| State | C create | G get | L list | V evict | Y idle-ttl | M membership-revoked | R release |
| --- | --- | --- | --- | --- | --- | --- | --- |
| absent | -> hot — `store.go:129-136`, `:154` | refused(no row -> `NotFound`) — `store.go:199-205` | -> absent — (nothing to load) `store.go:296-314` | refused(nothing hot; loops over `sc.refs`) — `store.go:384-394` | refused(nothing hot) — `store.go:414-416` | refused(no ref) — `store.go:199-205` | refused(UPDATE matches no row) — `agent.sql:180-181` |
| hot | -> hot — (same-id collision: a seeded counter's sequence with the same hint names this ref; the upsert overwrites plan, assets, summary, truncated, last access and expiry and keeps created_at and sequence; any other create inserts a new row, absent x C) `store.go:129-136`, `:329-332`, `agent.sql:119-125` (amendment 553, the old cell; amendment 518's was "not changed") | -> hot — (`LastAccess` updated, row checked) `store.go:181-192` | -> hot — `store.go:249-251` | -> cold — `store.go:342-347`, `:354-370` | -> cold — `store.go:171-172`, `:414-416` | -> cold — (hot removed, caller gets `NotFound`, row stays) `store.go:175-178` | -> hot — (`LastAccess=now`, `expires_at=now+ttl`) `store.go:257-274` |
| cold | -> hot — (same-id collision, as hot x C; any other create inserts a new row, absent x C) `store.go:129-136`, `agent.sql:119-125` (amendment 553, the old cell; amendment 518's was -> cold, not changed) | -> hot — (loaded from row, authorization re-checked) `store.go:199-222` | -> hot — `store.go:296-314` | refused(not hot) — `store.go:384-394` | refused(not hot) — `store.go:414-416` | -> cold — (`NotFound`, row stays) `store.go:210-214` | -> cold — (row `expires_at` extended) `agent.sql:176-181` |
| expired | -> expired — C meets no expired row: P, first in C's transaction, has deleted every expired row of the thread (expired x P), so a seeded or unseeded sequence collides only with a visible one; C inserts or upserts another row (questions.md E20; amendments 518, 553; old: same-id collision, the upsert overwrote plan, assets and summary, `store.go:129-136`, `agent.sql:119-125`) | refused(`GetAgentRef` predicate hides it -> `NotFound`) — `agent.sql:132-141`, `store.go:199-205` | refused(`ListAgentRefs` same predicate) — `agent.sql:145-157` | refused(not hot) — `store.go:384-394` | refused(not hot) — `store.go:414-416` | refused(unreachable: `Get` fails first) — `agent.sql:132-141` | -> cold — (UPDATE rewrites `expires_at` of every row of the thread, expired ones included) `agent.sql:176-181` |

Events D-H:

| State | D delete-scope | T trim | X expiry | S sweep | U cascade | H restart |
| --- | --- | --- | --- | --- | --- | --- |
| absent | -> absent — (no rows) `agent.sql:172-174` | refused(no row) — `agent.sql:159-170` | refused(no row) — `agent.sql:132-141` | refused(no row) — `agent.sql:183-192` | -> absent — `000001_storage_baseline.up.sql:135` | -> absent — (the thread's counter is gone with the generation, amendment 553) |
| hot | -> absent — (hot map entry and row removed) `store.go:277-293` | -> absent — (row deleted, hot copy removed) `agent.sql:159-170`, `store.go:145-149` | -> expired — the row is invisible (`agent.sql:132-141`); every read checks the row, Get and List alike, so the hot copy is not served (questions.md E19; amendment 518; old: -> hot, List served it until a Get dropped it, `store.go:181-190`, `:249-251`) | -> hot — (visible rows are not matched) `agent.sql:184-192` | -> absent — `000001_storage_baseline.up.sql:135` | -> cold — (memory lost, row kept; the counter too, so the next create is unseeded unless a G or L of the new generation seeded it first, amendment 553) `store.go:47-59` |
| cold | -> absent — `agent.sql:172-174` | -> absent — `agent.sql:159-170` | -> expired — (when the thread is not live) `agent.sql:132-141` | -> cold — `agent.sql:184-192` | -> absent — `000001_storage_baseline.up.sql:135` | -> cold — (the counter is gone with the generation, amendment 553) |
| expired | -> absent — `agent.sql:172-174` | -> absent — `agent.sql:159-170` | -> expired — (no change) `agent.sql:132-141` | -> absent — `agent.sql:183-192` | -> absent — `000001_storage_baseline.up.sql:135` | -> expired — (the counter is gone with the generation, amendment 553) |

Added column: P purge-expired, the delete of a thread's expired rows in a create's transaction (questions.md E20, amendment 518).

| State | P purge-expired |
| --- | --- |
| absent | -> absent — no row (amendment 518) |
| hot | -> hot — a visible row is not matched (amendment 518) |
| cold | -> cold — a visible row is not matched (amendment 518) |
| expired | -> absent — the row is deleted (`agent.sql:183-192`, for one thread; questions.md E20) (amendment 518) |

## Unreachable states

None.

## Resolved cells

None: the input matrix had no undecided cell.
