# auth-rate-limit-entry

| | |
|---|---|
| Behaviour source | `migration/inputs/machines/auth-rate-limit-entry.md` (old server at `44d47d07`): its Guards, Writers and Open sections stay the reference for what each transition checks and writes |
| Owner | `internal/auth` (the table is declared there with `table.New("auth-rate-limit-entry", ...)`) |
| Kind | memory |
| State lives in | ops.RateLimiter (bounded map) |
| Only writer | `ops.RateLimiter` |
| Serialized by | one `cell.Cell` (leaf critical section, no wait inside; DESIGN 6.4) |

## States

| State | Meaning | Initial? | Terminal? | Cite |
| --- | --- | --- | --- | --- |
| absent | No entry for the key (never seen, reset, pruned, evicted, or process restarted). | yes | no | server/internal/api/ratelimit/limiter.go:77-84 |
| counting | Entry exists with `attempts` in [1, Attempts] inside the current fixed window; `blockedUntil` zero. | no | no | server/internal/api/ratelimit/limiter.go:25-30,97-110 |
| locked_out | `blockedUntil` is set: from the call that exhausted the budget until a call at or after `blockedUntil` clears it (AllowAfterLockout, AllowAfterWindow) or the entry is reset, pruned or evicted. While `blockedUntil` is in the future every call is denied with the remaining time; once it has passed the entry is a **lapsed lockout**, which prune and eviction treat as unblocked (amendment 423). | no | no | server/internal/api/ratelimit/limiter.go:87-96,102-106,123-154 |

Initial: `absent`.

## Events

| Event | Trigger (who/what raises it) | Cite |
| --- | --- | --- |
| AllowWithinBudget | A call while `attempts < Attempts` in the window | server/internal/api/ratelimit/limiter.go:97-110 |
| AllowBudgetExhausted | The call after the first `Attempts` calls in the window (`attempts >= Attempts`) | server/internal/api/ratelimit/limiter.go:102-106 |
| AllowWhileLocked | A call before `blockedUntil` | server/internal/api/ratelimit/limiter.go:87-90 |
| AllowAfterLockout | A call at or after `blockedUntil` | server/internal/api/ratelimit/limiter.go:92-96 |
| AllowAfterWindow | A call once `Window` elapsed since `windowStarted` | server/internal/api/ratelimit/limiter.go:97-100 |
| AllowWhenFull | A new key arrives with `len(entries) >= MaxEntries` and every entry is locked out | server/internal/api/ratelimit/limiter.go:78-82,156-164 |
| Reset | Subject succeeded: `resetUsername` (login, passkey options) or `resetCredential` (refresh, MFA verify, passkey verify, security verify). The network limiter is never reset | server/internal/api/ratelimit/limiter.go:113-121; server/internal/api/auth/ratelimit.go:113-128 |
| PruneOrEvict | On creating a new key: idle entries (not blocked, last access older than 2 x max(Window, Lockout)) are deleted; if still full the oldest unblocked entry is evicted. "Blocked" is `blockedUntil` in the future: a lapsed lockout is unblocked (amendment 423) | server/internal/api/ratelimit/limiter.go:78-82,123-154 |
| ServerRestart | Process restart: map and HMAC key are lost | server/internal/api/auth/ratelimit.go:66-69 |

## Table

Cell grammar: DESIGN.md section 5. Every cell is one or more outcomes (`-> state`, `refused(...)`) and a note after ` — `.

| State | AllowWithinBudget | AllowBudgetExhausted | AllowWhileLocked | AllowAfterLockout | AllowAfterWindow |
| --- | --- | --- | --- | --- | --- |
| absent | -> counting — (entry created, `attempts = 1`, limiter.go:83,108-110) | refused(cannot occur: a new entry starts at `attempts = 0`, limiter.go:83,102) | refused(cannot occur: no `blockedUntil`, limiter.go:83,87) | refused(cannot occur: `blockedUntil` zero, limiter.go:92) | -> counting — (entry created fresh, limiter.go:83,108-110) |
| counting | -> counting — (`attempts++`, allowed, limiter.go:108-110) | -> locked_out — (`blockedUntil = now + Lockout`, denied, retry-after = Lockout, limiter.go:102-106) | refused(cannot occur: `blockedUntil` zero, limiter.go:87) | refused(cannot occur: `blockedUntil` zero, limiter.go:92) | -> counting — (`attempts = 0` then 1, new window, allowed, limiter.go:97-100,108-110) |
| locked_out | refused(cannot occur while blocked: any call hits the lock branch, limiter.go:87-90) | refused(cannot occur: lock branch first, limiter.go:87-90) | -> locked_out — (denied with `blockedUntil - now`, limiter.go:87-90) | -> counting — (attempts, window and block cleared, then the call is counted and allowed, limiter.go:92-96,108-110) | -> counting — (same statements as AllowAfterLockout when `blockedUntil` passed; if still blocked see AllowWhileLocked, limiter.go:87-96) |

| State | AllowWhenFull | Reset | PruneOrEvict | ServerRestart |
| --- | --- | --- | --- | --- |
| absent | -> absent — (denied with the shortest remaining block, limiter.go:80-82,156-164) | -> absent — (no-op, limiter.go:118-120) | -> absent — (nothing to remove) | -> absent — (no code) |
| counting | -> counting — (cannot occur: AllowWhenFull needs every entry blocked now, and a counting entry is unblocked, so a full map that holds one evicts the oldest unblocked entry instead of denying, limiter.go:80,140-152; the outcome is unchanged, as amendment 423 left `locked_out`'s; amendment 486) | -> absent — (`delete(l.entries, key)`, limiter.go:119) | -> counting ; -> absent — (kept, -> counting, unless idle for `2 x max(Window, Lockout)` (pruned) or evicted as the oldest unblocked entry of a map still full, -> absent; limiter.go:78-82,123-154; amendment 486) | -> absent — (in-memory only; keys are re-hashed with a new random key, ratelimit.go:66-69) |
| locked_out | -> locked_out — (never evicted or pruned while blocked; AllowWhenFull needs every entry blocked now, so no lapsed lockout is held when it occurs: eviction would have taken one, limiter.go:126-128,141-143,78-82; amendment 423) | -> absent — (Reset deletes a locked entry too, limiter.go:119; only reachable via a different successful call on the same key, which a lock prevents) | -> locked_out ; -> absent — (while `blockedUntil` is in the future: skipped by prune and evict, -> locked_out; a lapsed lockout is pruned when idle for `2 x max(Window, Lockout)` or evicted as the oldest unblocked entry, -> absent, as `counting`; limiter.go:123-154; amendment 423) | -> absent — (in-memory only) |

## Unreachable states

None.

## Resolved cells

None: the input matrix had no undecided cell.
