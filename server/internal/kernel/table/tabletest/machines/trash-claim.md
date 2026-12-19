# trash-claim

| | |
|---|---|
| Behaviour source | `migration/inputs/machines/trash-claim.md` (old server at `44d47d07`): its Guards, Writers and Open sections stay the reference for what each transition checks and writes |
| Owner | `internal/trash` (the table is declared there with `table.New("trash-claim", ...)`) |
| Kind | memory |
| State lives in | ops.Claims (key set) |
| Only writer | `ops.Claims` |
| Serialized by | one `cell.Cell` (leaf critical section, no wait inside; DESIGN 6.4) |

## States

| State (per key) | Meaning | Initial? | Terminal? | Cite |
| --- | --- | --- | --- | --- |
| free | key not in `held` | yes | no | T:claims.go:39-41 |
| held | key in `held`; some action owns it until its release closure runs (idempotent via `sync.Once`) | no | no | T:claims.go:42-58 |

Initial: `free`.

## Events

| Event | Trigger (who/what raises it) | Cite |
| --- | --- | --- |
| K1 claim | `claim(keys...)`: take every key or none; keys duplicated inside one call are taken once. Callers: Delete, Restore, the purges, and the trash rebuild, which claims the trash id of every record it read and holds it until its adopt transaction has committed (amendment 018; a Restore or purge of such a record answers busy, expiry skips it). The stop of `Quiesce` is no K1 outcome: it refuses a trash action before its first claim, and an action begun before it claims as here (DESIGN 8.3, amendment 536) | T:claims.go:31-58, amendments 018, 536 |
| K2 release | the release closure returned by a successful claim (deferred by every caller) | T:claims.go:49-57 |
| K3 holds_query | `holds(key)`: the old Rebuild asked whether a Delete/Restore holds a trash id. No caller in this design: the rebuild claims instead (K1, amendment 018); the cells stay so that the table is whole | T:claims.go:62-67, T:rebuild.go:121-123 |
| K4 restart_or_crash | process ends, or the generation ends **after every trash action of it has returned** (DESIGN 8.3: `trash/ops.Quiesce` joins the Delete, Restore and purge requests and the `trash-maintenance` loop before the next generation; amendments 065, 070, remedy a): the map is lost | no code; in-memory only |
| K5 context_cancel | request context cancelled while holding claims | callers release via `defer` (T:delete.go:75, :128; T:restore.go:73, :96) |

## Table

Cell grammar: DESIGN.md section 5. Every cell is one or more outcomes (`-> state`, `refused(...)`) and a note after ` — `.

| State | K1 claim | K2 release | K3 holds_query | K4 restart_or_crash | K5 context_cancel |
| --- | --- | --- | --- | --- | --- |
| free | -> held ; refused(another key of the same claim is held: `errClaimed`, no key of the call is taken) — T:claims.go:39-47; refused because `claim` returns at the first held key before it takes any (T:claims.go:34-38; amendment 500) | -> free — (no-op: `delete` of an absent key) T:claims.go:49-57 | -> free — (returns false) T:claims.go:62-67 | -> free | -> free — (nothing to release) T:claims.go:49-57 |
| held | refused(`errClaimed`: "another Trash action holds <key>", wraps `ErrRepositoryBusy`; the caller's whole claim set is not taken) — T:claims.go:34-37, :25-28 | -> free — (only the keys this claim took; a duplicate key taken by the same call is released once) T:claims.go:42-57 | -> held — (returns true) T:claims.go:62-67 | -> free — (all claims vanish; the journal on disk/catalog is what survives; at a generation end no action that held them is still running, so the next generation's recovery runs beside no action of this map: amendment 065) T:claims.go:20-23 | -> free — (the deferred release runs when the action returns) T:delete.go:75, T:restore.go:73 |

## Unreachable states

None.

## Resolved cells

None: the input matrix had no undecided cell.
