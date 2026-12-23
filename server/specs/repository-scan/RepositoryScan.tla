--------------------------- MODULE RepositoryScan ---------------------------
(***************************************************************************)
(* Machine `repository-scan` of migration/DESIGN.md, from the state table   *)
(* migration/design/machines/repository-scan.md.                            *)
(*                                                                         *)
(* One action is one atomic step of the implementation:                     *)
(*   - one catalog write transaction (DESIGN 6.1: every transition of the   *)
(*     machine is one transaction of the single writer; the signal of 7.3   *)
(*     is raised after the commit, so a woken reader sees it),              *)
(*   - one snapshot read (catalog.View),                                    *)
(*   - one acquisition that can wait (the governor claim).  A Repository    *)
(*     handle never waits and is not held across two steps (6.6), so its    *)
(*     admission is the outcome of the step that needs it: admitted, busy,  *)
(*     or the marker says offline,                                          *)
(*   - one step of the deriver loop or of the dispatcher (DESIGN 7.3, 7.4), *)
(*   - one environment event (time passes, deadline, fault, crash).         *)
(* `Crash` is enabled between any two of them, so every boundary is a       *)
(* crash point.  A decision a handler takes on values it already holds is   *)
(* part of the step that read them.                                         *)
(*                                                                         *)
(* The definitions named G_... are the guards.  Each mutant under mutants/  *)
(* replaces the right-hand side of exactly one of them.                     *)
(*                                                                         *)
(* Deliberately absent, so that no property can rest on it: the idle pass   *)
(* of the deriver (I-5), and the separate deadline of the terminal write    *)
(* (I-1; see TimeoutFinal).                                                 *)
(*                                                                         *)
(* Receipts, mutants and what the design leaves open: README.md.            *)
(***************************************************************************)
EXTENDS Naturals, FiniteSets

CONSTANTS
    Repos,       \* repositories
    MaxScans,    \* scan rows that can ever be inserted (bounds the model)
    Dirs,        \* directories of one walk; the cursor runs 0..Dirs
    Pages,       \* pages of live entries under the one vanished directory
    SweepAt,     \* the vanished directory is met when SweepAt - 1 directories are
                 \* committed; Dirs + 1: after the last one, so that the walk ends
                 \* in `sweeping`
    MaxTime,     \* instants 0..MaxTime; not_before = 0 is NULL ("now")
    NSlots,      \* ledger capacity
    MaxFaults,   \* deadlines, turn errors and busy answers the environment may inject
    MaxCrashes,  \* process restarts
    Env          \* the environment events switched on, a subset of EnvKinds

ASSUME /\ MaxScans \in Nat \ {0} /\ Dirs \in Nat \ {0} /\ Pages \in Nat
       /\ SweepAt \in 1..(Dirs + 1)
       /\ MaxTime \in Nat \ {0} /\ NSlots \in Nat \ {0}
       /\ MaxFaults \in Nat /\ MaxCrashes \in Nat

\* The model's own configuration switches all of them on.  The Incident.cfg
\* of an incident mutant leaves on only what that incident needs, so that the
\* counterexample is the incident's interleaving and nothing else.
EnvKinds == {"cancel", "delete", "offline", "timeout", "timeout-final", "error", "busy"}
ASSUME Env \subseteq EnvKinds

Ids      == 1..MaxScans
Slots    == 1..NSlots
DefRepo  == CHOOSE r \in Repos : TRUE

Running  == {"walking", "sweeping"}
Active   == {"queued"} \cup Running
Terminal == {"completed", "offline", "failed", "cancelled"}
\* "absent": the id is not used yet.  "deleted": the row went with its repository.
Status   == Active \cup Terminal \cup {"absent", "deleted"}

HandlerPc == {"idle", "claim", "read", "start", "walk", "finish",
              "done", "error", "timeout", "busy"}
InTurn    == {"claim", "read", "start", "walk"}
Outcome   == {"done", "error", "timeout", "busy"}

VARIABLES
    \* ---- catalog: survives a crash; changed only by write transactions ----
    status,   \* repository_scans.status per scan id
    srepo,    \* repository_scans.repository_id
    nb,       \* not_before (0 = NULL); kept only while the row is queued
    flag,     \* cancellation_requested
    cursor,   \* resume_after_path, as the number of committed directories
    seen,     \* counter: directory diffs committed for this scan
    nextId,   \* next scan id
    live,     \* the repository row exists
    stale,    \* pages of live entries left under the vanished directory
    \* ---- time ----
    now,
    \* ---- memory of one run generation: lost by a crash ----
    signal,   \* the one coalescing wait.Signal of the deriver (7.3)
    dpc,      \* deriver: "waiting" (in Signal.Wait), "deriving" (woken, snapshot
              \* not read yet), "inserting" (snapshot read, wait not entered yet)
    dset,     \* repositories the pass still has to insert a delivery for
    dtimer,   \* earliest due instant of the last pass (0 = none): the deadline of the wait
    dl,       \* the ledger: per slot [st, repo]
    h,        \* the handler of the delivery in a slot
    owe,      \* a worker recorded an outcome and has not raised the signal yet
    \* ---- budgets of the environment ----
    faults, crashes

catVars == <<status, srepo, nb, flag, cursor, seen, nextId, live, stale>>
derVars == <<dpc, dset, dtimer>>
vars    == <<status, srepo, nb, flag, cursor, seen, nextId, live, stale, now,
             signal, dpc, dset, dtimer, dl, h, owe, faults, crashes>>

H0    == [pc |-> "idle", scan |-> 0, cur |-> 0, fin |-> "-", told |-> FALSE]
Free  == [st |-> "free", repo |-> DefRepo]

Min(a, b) == IF a <= b THEN a ELSE b
Exists(s) == status[s] \notin {"absent", "deleted"}
Rows(r, S)   == {s \in Ids : srepo[s] = r /\ status[s] \in S}
QueuedOf(r)  == Rows(r, {"queued"})
RunningOf(r) == Rows(r, Running)

-----------------------------------------------------------------------------
(* Guards.  Each cites the table cell, the design section or the old source *)
(* line it models.  A mutant replaces the right-hand side of exactly one.   *)

\* request x queued: a request joins the queued scan instead of inserting a
\* second one (scanner.go:239-250; index repository_scans_one_queued).
G_Coalesce(r) == QueuedOf(r) # {}

\* start-due x {completed,offline,failed,cancelled}: refused(`status = 'queued'`)
\* (repository_scan_index.sql:256).
G_StartQueued(s) == status[s] = "queued"

\* start-not-due x queued: a queued scan whose not_before is in the future is
\* not started (walk.go:76-80).
G_Due(s) == nb[s] <= now

\* progress, sweep x {queued, completed, offline, failed, cancelled}:
\* refused(`status IN ('walking','sweeping')` no match)
\* (repository_scan_index.sql:273); the same for a row that went with its
\* repository.
G_AdvanceRunning(s) == status[s] \in Running

\* walk-done, offline-detected, cancel-honoured, turn-error x terminal rows:
\* refused(guard) (repository_scan_index.sql:281).  The table refuses the
\* queued row too (resolved cell queued x walk-done), so the guard of the
\* model is the narrower one.
G_FinishRunning(s) == status[s] \in Running

\* cancel-request x {walking,sweeping}: only the flag is written; the handler
\* finishes the scan only `if scan.Status == StatusQueued` (commands.go:163-170).
G_CancelFinishes(s) == status[s] = "queued"

\* start-due x {walking,sweeping}: "running scan found; no start" and the turn
\* goes on with that row, whoever started it (walk.go:69-70; DESIGN 6.9, I-1:
\* "a scan is persisted turns").  Mutant: only the scan this call started.
G_Resumes(k, s) == TRUE

\* scheduler-derive: a repository with a walking/sweeping scan has work
\* (scheduler.go:264-266; DESIGN 7.1, 6.9: "re-derives a delivery for every
\* walking/sweeping scan").
G_DeriveActive(r) == RunningOf(r) # {}

\* DESIGN 7.2: inserting a delivery whose kind and arguments equal an active
\* one is a no-op, so one repository has at most one scan turn at a time.
G_LedgerUnique(r) == \E k \in Slots : dl[k].st # "free" /\ dl[k].repo = r

\* DESIGN 7.3 (a) and catalog-scheduler `deriving x E2 wake`: the writer raises
\* the signal after EVERY commit, and a Notify during a pass stays pending.
\* I-5 A.  Mutant: a commit during a pass raises nothing (the cooldown).
G_CommitWake == TRUE

\* DESIGN 7.3 (b): the dispatcher raises the signal when a delivery settles
\* or is snoozed.  I-5 B.
G_SettleWake == TRUE

\* The same wake, its order: the signal is raised only after the ledger holds
\* the outcome (incidents.md I-5: "a hook that runs after a finished job's
\* state is committed").  DESIGN 7.3 (b) says "when"; see amendment 003.
G_NotifyAfterRecord == TRUE

\* DESIGN 7.3: the deriver's wait has the earliest due instant as its
\* deadline.  I-5 C.  Mutant: the wait has no deadline but the idle one.
G_DueWake == TRUE

CommitWake == signal' = (signal \/ G_CommitWake)
SettleWake == signal' = (signal \/ G_SettleWake)

-----------------------------------------------------------------------------
Init ==
    /\ status = [s \in Ids |-> "absent"]
    /\ srepo  = [s \in Ids |-> DefRepo]
    /\ nb     = [s \in Ids |-> 0]
    /\ flag   = [s \in Ids |-> FALSE]
    /\ cursor = [s \in Ids |-> 0]
    /\ seen   = [s \in Ids |-> 0]
    /\ nextId = 1
    /\ live   = [r \in Repos |-> TRUE]
    /\ stale  = [r \in Repos |-> Pages]
    /\ now    = 0
    /\ signal = FALSE
    /\ dpc    = "deriving"         \* 7.2: a generation starts with one pass, at once
    /\ dset   = {}
    /\ dtimer = 0
    /\ dl     = [k \in Slots |-> Free]
    /\ h      = [k \in Slots |-> H0]
    /\ owe    = FALSE
    /\ faults = 0
    /\ crashes = 0

-----------------------------------------------------------------------------
(* Foreground transactions: each is one submission to the catalog writer.   *)

\* scanner.go:232-235: a not_before that is not in the future is stored NULL.
StartAt(n) == IF n > now THEN n ELSE 0

\* Event `request` (aliases periodic-tick, watcher-hint): one transaction that
\* loads the queued scan, then coalesces or inserts (scanner.go:222-268).
Request(r, n) ==
    /\ live[r]                                    \* else refused: ErrRepositoryGone
    /\ IF G_Coalesce(r)
         THEN /\ nb' = [q \in Ids |-> IF q \in QueuedOf(r)
                                        THEN Min(nb[q], StartAt(n)) ELSE nb[q]]
              /\ UNCHANGED <<status, srepo, nextId>>
         ELSE /\ nextId <= MaxScans               \* bound of the model
              /\ status' = [status EXCEPT ![nextId] = "queued"]
              /\ srepo'  = [srepo EXCEPT ![nextId] = r]
              /\ nb'     = [nb EXCEPT ![nextId] = StartAt(n)]
              /\ nextId' = nextId + 1
    /\ CommitWake
    /\ UNCHANGED <<flag, cursor, seen, live, stale, now, derVars, dl, h, faults, crashes, owe>>

\* Event `cancel-request`: the flag of an active scan is written, and a queued
\* one is finished in the same transaction; an ended scan keeps its row.
CancelRequest(s) ==
    /\ "cancel" \in Env
    /\ Exists(s)
    /\ flag' = [flag EXCEPT ![s] = @ \/ status[s] \in Active]
    /\ IF G_CancelFinishes(s) /\ status[s] \in Active
         THEN /\ status' = [status EXCEPT ![s] = "cancelled"]
              /\ nb' = [nb EXCEPT ![s] = 0]
         ELSE UNCHANGED <<status, nb>>
    /\ CommitWake
    /\ UNCHANGED <<srepo, cursor, seen, nextId, live, stale, now, derVars, dl, h,
                   faults, crashes, owe>>

\* Event `repository-deleted`: the rows go by cascade.
RepoDelete(r) ==
    /\ "delete" \in Env
    /\ live[r]
    /\ live' = [live EXCEPT ![r] = FALSE]
    /\ LET gone == {s \in Ids : srepo[s] = r /\ Exists(s)} IN
        /\ status' = [s \in Ids |-> IF s \in gone THEN "deleted" ELSE status[s]]
        /\ nb'     = [s \in Ids |-> IF s \in gone THEN 0 ELSE nb[s]]
        /\ flag'   = [s \in Ids |-> IF s \in gone THEN FALSE ELSE flag[s]]
        /\ cursor' = [s \in Ids |-> IF s \in gone THEN 0 ELSE cursor[s]]
        /\ seen'   = [s \in Ids |-> IF s \in gone THEN 0 ELSE seen[s]]
    /\ CommitWake
    /\ UNCHANGED <<srepo, nextId, stale, now, derVars, dl, h, faults, crashes, owe>>

\* Time passes.  Nothing commits and nothing is notified (I-5 C).
Tick ==
    /\ now < MaxTime
    /\ now' = now + 1
    /\ UNCHANGED <<catVars, signal, derVars, dl, h, faults, crashes, owe>>

-----------------------------------------------------------------------------
(* The deriver: one loop (DESIGN 7.3, machine catalog-scheduler).  Its idle *)
(* bound (DeriverIdle) is deliberately not an action: I-5 asks that every   *)
(* property hold with the periodic pass removed.                            *)

Derivable(r) == G_DeriveActive(r) \/ \E q \in QueuedOf(r) : nb[q] <= now

Deferred == {nb[q] : q \in {x \in Ids : status[x] = "queued" /\ nb[x] > now}}
EarliestDue == IF Deferred = {} THEN 0
               ELSE CHOOSE t \in Deferred : \A u \in Deferred : t <= u

\* Signal.Wait returns because the signal is pending; the wait consumes it.
Wake ==
    /\ dpc = "waiting" /\ signal
    /\ signal' = FALSE /\ dpc' = "deriving" /\ dtimer' = 0
    /\ UNCHANGED <<catVars, now, dset, dl, h, faults, crashes, owe>>

\* Signal.Wait returns because its deadline, the earliest due instant, passed.
TimerFire ==
    /\ dpc = "waiting" /\ ~signal /\ dtimer # 0 /\ now >= dtimer
    /\ dpc' = "deriving" /\ dtimer' = 0
    /\ UNCHANGED <<catVars, now, signal, dset, dl, h, faults, crashes, owe>>

\* One snapshot: the due repositories and the earliest instant at which
\* something not yet due becomes due.
DeriveRead ==
    /\ dpc = "deriving"
    /\ dset' = {r \in Repos : Derivable(r)}
    /\ dtimer' = IF G_DueWake THEN EarliestDue ELSE 0
    /\ dpc' = "inserting"
    /\ UNCHANGED <<catVars, now, signal, dl, h, faults, crashes, owe>>

FreeSlots == {k \in Slots : dl[k].st = "free"}

\* One ledger insert (the ledger is a cell: one leaf critical section).
DeriveInsert(r) ==
    /\ dpc = "inserting" /\ r \in dset
    /\ dset' = dset \ {r}
    /\ IF G_LedgerUnique(r) \/ FreeSlots = {}
         THEN UNCHANGED dl
         ELSE LET k == CHOOSE x \in FreeSlots : \A y \in FreeSlots : x <= y
              IN  dl' = [dl EXCEPT ![k] = [st |-> "available", repo |-> r]]
    /\ UNCHANGED <<catVars, now, signal, dpc, dtimer, h, faults, crashes, owe>>

\* The pass is over and the loop calls Signal.Wait.  This is a step of its
\* own: between the snapshot and the wait a commit can land, and it is the
\* pending signal that keeps it from being lost.
DeriveWait ==
    /\ dpc = "inserting" /\ dset = {}
    /\ dpc' = "waiting"
    /\ UNCHANGED <<catVars, now, signal, dset, dtimer, dl, h, faults, crashes, owe>>

-----------------------------------------------------------------------------
(* One delivery `scan_repository_batch`: a worker takes it, runs turns, and *)
(* the dispatcher records the outcome (DESIGN 7.4).                         *)

\* A worker takes the delivery.  What wakes an idle worker is not said by
\* the design (amendment 002, found on queue-job); here a delivery that is
\* available is taken, weakly fair, and that is all this model asks of it.
Fetch(k) ==
    /\ dl[k].st = "available"
    /\ dl' = [dl EXCEPT ![k].st = "running"]
    /\ h'  = [h EXCEPT ![k] = [H0 EXCEPT !.pc = "claim"]]
    /\ UNCHANGED <<catVars, now, signal, derVars, faults, crashes, owe>>

At(k, pc) == dl[k].st = "running" /\ h[k].pc = pc

\* Governor claim for one turn (DESIGN 6.6, resource 5).
TurnClaim(k) ==
    /\ At(k, "claim")
    /\ h' = [h EXCEPT ![k].pc = "read"]
    /\ UNCHANGED <<catVars, now, signal, derVars, dl, faults, crashes, owe>>

\* Snapshot at turn start (walk.go:68-97): the running scan, else the queued
\* one.  Decides resume, cancel-honoured, start-due, start-not-due.
TurnRead(k) ==
    /\ At(k, "read")
    /\ LET r == dl[k].repo IN
       IF RunningOf(r) # {}
         THEN \E s \in RunningOf(r) :
                IF G_Resumes(k, s)
                  THEN h' = [h EXCEPT ![k].scan = s, ![k].cur = cursor[s],
                                      ![k].pc  = IF flag[s] THEN "finish" ELSE "walk",
                                      ![k].fin = IF flag[s] THEN "cancelled" ELSE "-"]
                  ELSE h' = [h EXCEPT ![k].pc = "done"]   \* "a scan is already running"
         ELSE IF QueuedOf(r) # {}
           THEN \E q \in QueuedOf(r) :
                  IF G_Due(q)
                    THEN h' = [h EXCEPT ![k].scan = q, ![k].pc = "start"]
                    \* start-not-due: not work; the deriver delivers when it is due
                    \* (legacy: server/app/pipeline_runtime.go:75-79)
                    ELSE h' = [h EXCEPT ![k].pc = "done"]
           ELSE h' = [h EXCEPT ![k].pc = "done"]
    /\ UNCHANGED <<catVars, now, signal, derVars, dl, faults, crashes, owe>>

\* Event `start-due`: one transaction, guarded by the status and by the
\* index repository_scans_one_running (`RunningOf(r) = {}`); it returns the
\* row.
TurnStart(k) ==
    /\ At(k, "start")
    /\ LET s == h[k].scan
           r == dl[k].repo
       IN IF Exists(s) /\ G_StartQueued(s) /\ RunningOf(r) = {}
            THEN /\ status' = [status EXCEPT ![s] = "walking"]
                 /\ nb' = [nb EXCEPT ![s] = 0]       \* not read again
                 /\ h' = [h EXCEPT ![k].cur = cursor[s],
                                   ![k].pc  = IF flag[s] THEN "finish" ELSE "walk",
                                   ![k].fin = IF flag[s] THEN "cancelled" ELSE "-"]
                 /\ CommitWake
            ELSE /\ h' = [h EXCEPT ![k].pc = "done"]     \* refused: nothing committed
                 /\ UNCHANGED <<status, nb, signal>>
    /\ UNCHANGED <<srepo, flag, cursor, seen, nextId, live, stale, now, derVars, dl,
                   faults, crashes, owe>>

\* Event `offline-detected`: the marker check fails at turn start or at the
\* re-check before a commit (walk.go:108-112,120-124).  A Repository handle
\* is admitted and released inside each file operation (DESIGN 6.6, resource
\* 6), so it is never held across two actions.
TurnOffline(k) ==
    /\ "offline" \in Env
    /\ At(k, "walk")
    /\ h' = [h EXCEPT ![k].pc = "finish", ![k].fin = "offline"]
    /\ UNCHANGED <<catVars, now, signal, derVars, dl, faults, crashes, owe>>

\* After a commit the turn budget may be spent (walk.go:127): the next turn
\* claims and reads the row again.  A "more" continuation is the same
\* delivery (DESIGN 7.2) and reads the row again in the same way.
AfterCommit(k, hk) == \E more \in BOOLEAN :
    h' = [h EXCEPT ![k] = [hk EXCEPT !.pc = IF more THEN "claim" ELSE "walk"]]

\* The next thing in path order is the vanished directory, and live entries
\* are left under it.
SweepNext(k) == h[k].cur + 1 = SweepAt /\ stale[dl[k].repo] > 0

\* Event `sweep`: one page of the vanished directory, one transaction,
\* guarded by `status IN ('walking','sweeping')` (walk.go:744-772).
TurnSweepPage(k) ==
    /\ At(k, "walk")
    /\ LET s == h[k].scan
           r == dl[k].repo
       IN /\ SweepNext(k)
          /\ IF G_AdvanceRunning(s)
               THEN /\ status' = [status EXCEPT ![s] = "sweeping"]
                    /\ stale'  = [stale EXCEPT ![r] = @ - 1]
                    /\ AfterCommit(k, h[k])
                    /\ CommitWake
               ELSE /\ h' = [h EXCEPT ![k].pc = "done"]
                    /\ UNCHANGED <<status, stale, signal>>
    /\ UNCHANGED <<srepo, nb, flag, cursor, seen, nextId, live, now, derVars, dl,
                   faults, crashes, owe>>

\* Event `progress`: one directory's diff with the cursor and the counters,
\* one transaction, same guard (walk.go:707,712,734).  The cursor written is
\* the turn's own.
TurnDirCommit(k) ==
    /\ At(k, "walk")
    /\ LET s == h[k].scan
           r == dl[k].repo
       IN /\ h[k].cur < Dirs /\ ~SweepNext(k)
          /\ IF G_AdvanceRunning(s)
               THEN /\ status' = [status EXCEPT ![s] = "walking"]
                    /\ cursor' = [cursor EXCEPT ![s] = h[k].cur + 1]
                    /\ seen'   = [seen EXCEPT ![s] = @ + 1]
                    /\ AfterCommit(k, [h[k] EXCEPT !.cur = @ + 1])
                    /\ CommitWake
               ELSE /\ h' = [h EXCEPT ![k].pc = "done"]
                    /\ UNCHANGED <<status, cursor, seen, signal>>
    /\ UNCHANGED <<srepo, nb, flag, nextId, live, stale, now, derVars, dl, faults, crashes, owe>>

\* Event `walk-done`: `turn.next()` returns no directory (walk.go:116-118):
\* every directory is committed and the vanished one is swept.
TurnWalkDone(k) ==
    /\ At(k, "walk") /\ h[k].cur = Dirs /\ ~SweepNext(k)
    /\ h' = [h EXCEPT ![k].pc = "finish", ![k].fin = "completed"]
    /\ UNCHANGED <<catVars, now, signal, derVars, dl, faults, crashes, owe>>

\* Events walk-done, offline-detected, cancel-honoured, turn-error(failed):
\* the terminal write, one transaction.  A completed walk may queue a
\* `settle` follow-up in the same transaction (walk.go:175).
TurnFinish(k) ==
    /\ At(k, "finish")
    /\ LET s == h[k].scan
           r == dl[k].repo
       IN IF G_FinishRunning(s)
            THEN \E fu \in BOOLEAN :
                   LET ins == fu /\ ~G_Coalesce(r)
                       coa == fu /\ G_Coalesce(r)
                   IN /\ fu => (h[k].fin = "completed" /\ now < MaxTime)
                      /\ ins => nextId <= MaxScans
                      /\ status' = IF ins
                                     THEN [status EXCEPT ![s] = h[k].fin, ![nextId] = "queued"]
                                     ELSE [status EXCEPT ![s] = h[k].fin]
                      /\ srepo'  = IF ins THEN [srepo EXCEPT ![nextId] = r] ELSE srepo
                      /\ nb' = IF ins THEN [nb EXCEPT ![nextId] = now + 1]
                               ELSE IF coa
                                 THEN [q \in Ids |-> IF q \in QueuedOf(r)
                                                       THEN Min(nb[q], now + 1) ELSE nb[q]]
                                 ELSE nb
                      /\ nextId' = IF ins THEN nextId + 1 ELSE nextId
                      /\ CommitWake
            ELSE UNCHANGED <<status, srepo, nb, nextId, signal>>   \* refused(guard)
    /\ h' = [h EXCEPT ![k].pc = "done"]
    /\ UNCHANGED <<flag, cursor, seen, live, stale, now, derVars, dl, faults, crashes, owe>>

HandlerStep(k) ==
    \/ TurnClaim(k) \/ TurnRead(k) \/ TurnStart(k) \/ TurnOffline(k)
    \/ TurnSweepPage(k) \/ TurnDirCommit(k) \/ TurnWalkDone(k) \/ TurnFinish(k)

\* The dispatcher records the outcome in the ledger (one cell operation).  An
\* errored or timed-out delivery is retried or, its attempts spent, discarded;
\* a busy one is snoozed, which is the same delivery.  The worker then owes
\* the signal.  The ledger's own states behind "available" (`retryable`,
\* `scheduled`, a not-before instant) are the machine queue-job; a scan
\* delivery is snoozed for `BusySnooze` or `Continuation` only, which stay
\* `available` (amendment 001 is about the longer ones).
Settle(k) ==
    /\ dl[k].st = "running" /\ h[k].pc \in Outcome
    /\ \/ h[k].pc = "done" /\ dl' = [dl EXCEPT ![k] = Free]
       \/ h[k].pc \in {"error", "timeout"} /\ dl' = [dl EXCEPT ![k] = Free]
       \/ h[k].pc \in {"error", "timeout", "busy"} /\ dl' = [dl EXCEPT ![k].st = "available"]
    /\ h' = [h EXCEPT ![k] = H0]
    /\ owe' = (owe \/ ~h[k].told)
    /\ UNCHANGED <<catVars, now, signal, derVars, faults, crashes>>

\* ... and raises it (DESIGN 7.3 (b)): a second step, after the first.
SettleNotify ==
    /\ owe
    /\ owe' = FALSE
    /\ SettleWake
    /\ UNCHANGED <<catVars, now, derVars, dl, h, faults, crashes>>

\* The other order, possible only without G_NotifyAfterRecord: the worker
\* raises the signal while the ledger still shows its delivery as running.
SettleNotifyEarly(k) ==
    /\ ~G_NotifyAfterRecord
    /\ dl[k].st = "running" /\ h[k].pc \in Outcome /\ ~h[k].told
    /\ h' = [h EXCEPT ![k].told = TRUE]
    /\ SettleWake
    /\ UNCHANGED <<catVars, now, derVars, dl, owe, faults, crashes>>

-----------------------------------------------------------------------------
(* Environment faults, bounded.                                             *)

\* Column `timeout / TTL`: the deadline of the delivery (DeliveryScan) passes
\* and the handler's wait answers ErrTimeout.  The turn ends; no terminal
\* state is written; the scan stays as committed.
Timeout(k) ==
    /\ "timeout" \in Env
    /\ dl[k].st = "running" /\ h[k].pc \in InTurn
    /\ faults < MaxFaults
    /\ faults' = faults + 1
    /\ h' = [h EXCEPT ![k].pc = "timeout"]
    /\ UNCHANGED <<catVars, now, signal, derVars, dl, crashes, owe>>

\* I-1, steps 2 to 4: the deadline fires before the final transaction and the
\* terminal write is lost.  DESIGN 6.8 gives that write a deadline of its own
\* (`Cleanup`); the model does not rely on it, so that the liveness of an
\* active scan is shown to rest on resumption alone.
TimeoutFinal(k) ==
    /\ "timeout-final" \in Env
    /\ At(k, "finish")
    /\ faults < MaxFaults
    /\ faults' = faults + 1
    /\ h' = [h EXCEPT ![k].pc = "timeout"]
    /\ UNCHANGED <<catVars, now, signal, derVars, dl, crashes, owe>>

\* Column `turn-error`: a read or a submission fails (withdrawn, `Cleanup`
\* spent, a catalog or filesystem error).  Retryable: the scan stays.  Not
\* retryable, with a running scan in hand: the turn writes `failed`
\* (QUESTIONS E223).
TurnError(k) ==
    /\ "error" \in Env
    /\ dl[k].st = "running" /\ h[k].pc \in InTurn \cup {"finish"}
    /\ faults < MaxFaults
    /\ faults' = faults + 1
    /\ \/ h' = [h EXCEPT ![k].pc = "error"]
       \/ /\ h[k].pc = "walk"
          /\ h' = [h EXCEPT ![k].pc = "finish", ![k].fin = "failed"]
    /\ UNCHANGED <<catVars, now, signal, derVars, dl, crashes, owe>>

\* Column `repository-busy`: admission answers busy at once; the delivery is
\* snoozed and the scan is unchanged.
TurnBusy(k) ==
    /\ "busy" \in Env
    /\ At(k, "walk")
    /\ faults < MaxFaults
    /\ faults' = faults + 1
    /\ h' = [h EXCEPT ![k].pc = "busy"]
    /\ UNCHANGED <<catVars, now, signal, derVars, dl, crashes, owe>>

\* Column `crash-restart`: the process dies and starts again.  The catalog is
\* what was committed; the ledger is empty; the deriver runs a pass at once.
Crash ==
    /\ crashes < MaxCrashes
    /\ crashes' = crashes + 1
    /\ signal' = FALSE /\ dpc' = "deriving" /\ dset' = {} /\ dtimer' = 0
    /\ dl' = [k \in Slots |-> Free]
    /\ h'  = [k \in Slots |-> H0]
    /\ owe' = FALSE
    /\ UNCHANGED <<catVars, now, faults>>

-----------------------------------------------------------------------------
Next ==
    \/ \E r \in Repos, n \in 0..MaxTime : Request(r, n)
    \/ \E s \in Ids : CancelRequest(s)
    \/ \E r \in Repos : RepoDelete(r)
    \/ Tick
    \/ Wake \/ TimerFire \/ DeriveRead \/ DeriveWait
    \/ \E r \in Repos : DeriveInsert(r)
    \/ \E k \in Slots : Fetch(k) \/ HandlerStep(k) \/ Settle(k) \/ SettleNotifyEarly(k)
    \/ SettleNotify
    \/ \E k \in Slots : Timeout(k) \/ TimeoutFinal(k) \/ TurnError(k) \/ TurnBusy(k)
    \/ Crash

\* Weak fairness of the wakes, the deriver, the workers and the clock.  None
\* for requests, cancellations, faults or crashes.
Fairness ==
    /\ WF_vars(Wake) /\ WF_vars(TimerFire) /\ WF_vars(DeriveRead) /\ WF_vars(DeriveWait)
    /\ \A r \in Repos : WF_vars(DeriveInsert(r))
    /\ \A k \in Slots : WF_vars(Fetch(k)) /\ WF_vars(HandlerStep(k)) /\ WF_vars(Settle(k))
    /\ WF_vars(SettleNotify)
    /\ WF_vars(Tick)

Spec == Init /\ [][Next]_vars /\ Fairness

-----------------------------------------------------------------------------
(* Properties.                                                              *)

TypeOK ==
    /\ status \in [Ids -> Status]
    /\ srepo  \in [Ids -> Repos]
    /\ nb     \in [Ids -> 0..MaxTime]
    /\ flag   \in [Ids -> BOOLEAN]
    /\ cursor \in [Ids -> 0..Dirs]
    /\ seen   \in [Ids -> Nat]
    /\ nextId \in 1..(MaxScans + 1)
    /\ live   \in [Repos -> BOOLEAN]
    /\ stale  \in [Repos -> 0..Pages]
    /\ now    \in 0..MaxTime
    /\ signal \in BOOLEAN
    /\ dpc    \in {"waiting", "deriving", "inserting"}
    /\ dset   \subseteq Repos
    /\ dtimer \in 0..MaxTime
    /\ dl     \in [Slots -> [st : {"free", "available", "running"}, repo : Repos]]
    /\ h      \in [Slots -> [pc : HandlerPc, scan : 0..MaxScans, cur : 0..Dirs,
                             fin : Terminal \cup {"-"}, told : BOOLEAN]]
    /\ owe    \in BOOLEAN
    /\ faults \in 0..MaxFaults
    /\ crashes \in 0..MaxCrashes

\* Index repository_scans_one_queued.
OneQueued == \A r \in Repos : Cardinality(QueuedOf(r)) <= 1

\* Index repository_scans_one_running; the safety half of I-1.
OneRunning == \A r \in Repos : Cardinality(RunningOf(r)) <= 1

\* Every directory diff is committed once per scan: the counters equal the cursor.
Linearity == \A s \in Ids : seen[s] = cursor[s]

\* `completed` means the walk finished and the vanished directory is swept.
CompletedMeansWalked ==
    \A s \in Ids : status[s] = "completed" => cursor[s] = Dirs /\ stale[srepo[s]] = 0

\* One step against the table: which status may follow which, and what the
\* step must have read or written for the cell to be the one taken.
TableStep ==
    /\ \A s \in Ids :
        \* (no row) -> queued is the only creation
        /\ status[s] = "absent"  => status'[s] \in {"absent", "queued"}
        /\ status[s] = "deleted" => status'[s] = "deleted"
        \* row queued: request, start-due, cancel-request, repository-deleted
        /\ status[s] = "queued"  => status'[s] \in {"queued", "walking", "cancelled", "deleted"}
        \* rows walking, sweeping
        /\ status[s] \in Running => status'[s] \in Running \cup Terminal \cup {"deleted"}
        \* rows completed, offline, failed, cancelled: every column but
        \* repository-deleted leaves the status; the counters are final
        /\ status[s] \in Terminal =>
              /\ status'[s] \in {status[s], "deleted"}
              /\ status'[s] # "deleted" => /\ cursor'[s] = cursor[s] /\ seen'[s] = seen[s]
                                           /\ flag'[s] = flag[s]
        \* repository-deleted is the only way out of the table
        /\ (status[s] # "deleted" /\ status'[s] = "deleted") => ~live'[srepo[s]]
        \* start-due, not start-not-due
        /\ (status[s] = "queued" /\ status'[s] = "walking") => nb[s] <= now
        \* queued x cancel-request: flag and status in one transaction
        /\ (status[s] = "queued" /\ status'[s] = "cancelled") => flag'[s]
        \* cancel-honoured: a turn read a flag committed earlier;
        \* walking/sweeping x cancel-request does not change the status
        /\ (status[s] \in Running /\ status'[s] = "cancelled") => flag[s]
        \* walk-done
        /\ (status[s] # "completed" /\ status'[s] = "completed") => cursor[s] = Dirs
        \* resume_after_path moves only forward; the flag is never cleared
        /\ status'[s] # "deleted" => cursor'[s] >= cursor[s] /\ (flag[s] => flag'[s])
    \* entries are removed only by a sweep page of a walking/sweeping scan: a
    \* cancelled, offline or finished scan marks nothing further
    /\ \A r \in Repos :
        stale'[r] # stale[r] =>
            \E s \in Ids : srepo[s] = r /\ status[s] \in Running /\ status'[s] = "sweeping"

Conformance == [][TableStep]_vars

\* I-5 as a state: never is a scan's turn runnable (a walking/sweeping scan,
\* or a queued one that is due) with no delivery in the ledger for its
\* repository and nothing on the way that will make the deriver look: no
\* pending signal, no worker that owes one, no pass that still has the
\* repository to insert, no deadline of the wait that has passed.  The idle
\* pass is not on the list.
HasDelivery(r) == \E k \in Slots : dl[k].st # "free" /\ dl[k].repo = r
OnTheWay(r) ==
    \/ signal \/ owe
    \/ dpc = "deriving"
    \/ dpc = "inserting" /\ r \in dset
    \/ dpc \in {"inserting", "waiting"} /\ dtimer # 0 /\ dtimer <= now
NoLostDerive == \A r \in Repos : (Derivable(r) /\ ~HasDelivery(r)) => OnTheWay(r)

\* I-1, liveness: an active scan leaves the active state, whatever stopped
\* its worker (deadline, error, crash), without help from the idle pass.
ActiveLeaves == \A s \in Ids : (status[s] \in Running) ~> (status[s] \notin Running)

\* I-5, liveness: a queued scan is started (or cancelled, or deleted) by a
\* wake that is not the idle pass: a commit, a settled delivery, a due time.
QueuedStarts == \A s \in Ids : (status[s] = "queued") ~> (status[s] # "queued")

=============================================================================
