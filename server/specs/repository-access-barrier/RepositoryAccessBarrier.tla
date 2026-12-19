----------------------- MODULE RepositoryAccessBarrier -----------------------
(***************************************************************************)
(* Machine `repository-access-barrier`: the gates of `repofs/access`, with *)
(* the lock acquisitions of the other machines of incident I-4.            *)
(*                                                                         *)
(* Design: migration/design/machines/repository-access-barrier.md (the     *)
(* state table), repository-lifecycle-lease.md, commit-coordinator.md,     *)
(* people-rebuild.md; migration/DESIGN.md 6.1 (writer), 6.2 (a transaction *)
(* body is SQL only), 6.4 (cells), 6.5 (bounded waits), 6.6 (the           *)
(* resources and their order), 6.7 (operation shapes).                     *)
(*                                                                         *)
(* One action is one atomic step of the implementation:                    *)
(*   - one `cell.Do` on the coordinator: an admission, a release, the      *)
(*     Location check, entering or leaving a barrier, one lease lock       *)
(*     taken, queued for, or given back;                                   *)
(*   - the return of one wait: lease granted, drain done, a submission     *)
(*     taken by the writer; or its deadline (the *Timeout actions);        *)
(*   - one writer transaction's commit;                                    *)
(*   - one crash (Crash) and the one startup step this model needs (Boot). *)
(*                                                                         *)
(* Resources of DESIGN 6.6 in the model: 2 lifecycle lease (lx, ls, lq),   *)
(* 3 barrier (maint, bar), 6 handle (inflight, held), 7 writer (wq, wrun). *)
(* Not modelled: 1 runtime ownership, 4 trash claim, 5 governor claim,     *)
(* 8 cells other than the coordinator (README.md, "Bounds").               *)
(*                                                                         *)
(* Lines marked G<n> are the guards the mutants drop, one each             *)
(* (mutants/generate.py).  `hwait`, `want`, `mtx`, TxnMayOpen and          *)
(* HoldAcrossWriter are the old server's behaviour; no reachable state of  *)
(* this model uses them.                                                   *)
(***************************************************************************)
EXTENDS Naturals, Sequences, FiniteSets

CONSTANTS
    Repos,      \* Repositories, positive numbers in UUID order; all children of the one Storage Location
    Cmds,       \* storage commands that change a path or identity (rename, reconnect, detach, ...)
    Locs,       \* Storage Location commands (switch, reconnect of a Location)
    Recs,       \* reconciler passes
    Merges,     \* upload chunk merges
    Streams,    \* HTTP media streams (`WithStream`)
    Applies,    \* deliveries that apply face results
    Rebuilds,   \* people rebuilds
    Timeouts,   \* TRUE: every wait may end at its deadline.  FALSE: no wait ever times out
    MaxCrashes,
    NoProc

VARIABLES
    pc,         \* where each operation stands
    todo,       \* lease: the locks still to take, in the order of the one call
    lx, ls, lq, \* lease per lock: exclusive holder, shared holds per process, FIFO of waiters
    maint,      \* gate: barriers covering it (per Repository, and for the Location)
    bar,        \* the gates the barrier of a command covers; {} once left
    inflight,   \* gate: open handles per Repository
    held,       \* the handles an operation holds, last opened last
    want,       \* old server only: the Repository a queued handle open waits for
    wq, wrun,   \* writer: submissions waiting, the one whose transaction runs
    fence,      \* catalog row `peoplestore.RebuildFence`
    step,       \* rebuild: 0 before its first transaction committed, 1 after
    mtx,        \* old server only: the face-cluster rebuild mutex M
    dirty,      \* history: face results were applied while a rebuild was running
    booted,     \* startup has run in this process
    crashes

vars == <<pc, todo, lx, ls, lq, maint, bar, inflight, held, want, wq, wrun,
          fence, step, mtx, dirty, booted, crashes>>

Loc == 0
Locks == {Loc} \cup Repos                 \* lease locks; also the gates
Procs == Cmds \cup Locs \cup Recs \cup Merges \cup Streams \cup Applies \cup Rebuilds
Handlers == Merges \cup Streams \cup Applies
BarrierTakers == Cmds \cup Locs
LeaseTakers == BarrierTakers \cup Recs

ASSUME /\ Repos \subseteq Nat \ {0} /\ Repos # {}
       /\ Timeouts \in BOOLEAN /\ MaxCrashes \in Nat

Pcs == {"idle", "decide", "lease", "lwait", "enter", "drain", "leave", "release",
        "loccheck", "open", "closing", "hwait", "submit", "wwait", "wrun"}

(***************************************************************************)
(* The lease call: `access.AcquireLifecycle(dl, location, repositories...)`*)
(***************************************************************************)
RECURSIVE Asc(_)
Asc(S) == IF S = {} THEN <<>>
          ELSE LET m == CHOOSE x \in S : \A y \in S : x <= y IN <<m>> \o Asc(S \ {m})
Perms == {s \in [1..Cardinality(Repos) -> Repos] :
             \A i, j \in 1..Cardinality(Repos) : s[i] = s[j] => i = j}
RepoOrders == {Asc(Repos)}                                           \* G9 sorted inside the call
SecondCall(p) == <<>>                                                \* G8 one lease call per operation

Plan(p, ord) ==
    IF p \in Locs THEN << <<Loc, "X">> >>
    ELSE << <<Loc, "S">> >> \o [i \in 1..Len(ord) |-> <<ord[i], "X">>] \o SecondCall(p)

Covers(p) == IF p \in Locs THEN Locks ELSE Repos

CanAcq(l, m) ==
    /\ lx[l] = NoProc
    /\ m = "X" => \A q \in Procs : ls[l][q] = 0                      \* G11 exclusive needs shared = 0

InQ(l, p) == \E i \in 1..Len(lq[l]) : lq[l][i][1] = p
Without(q, p) == SelectSeq(q, LAMBDA e : e[1] # p)

\* The waiters at the head of the queue that can now hold the lock, FIFO.
RECURSIVE GrantLoop(_, _, _)
GrantLoop(x, s, q) ==
    IF q = <<>> \/ x # NoProc THEN <<x, s, q>>
    ELSE LET h == Head(q) IN
         IF h[2] = "S" THEN GrantLoop(x, [s EXCEPT ![h[1]] = @ + 1], Tail(q))
         ELSE IF \A p \in Procs : s[p] = 0 THEN <<h[1], s, Tail(q)>>
         ELSE <<x, s, q>>

Rel(p, l) == GrantLoop(IF lx[l] = p THEN NoProc ELSE lx[l],
                       [ls[l] EXCEPT ![p] = 0], Without(lq[l], p))

\* The release of the one Lease value: every lock p holds or waits for.
ReleaseAll(p) ==
    /\ lx' = [l \in Locks |-> Rel(p, l)[1]]
    /\ ls' = [l \in Locks |-> Rel(p, l)[2]]
    /\ lq' = [l \in Locks |-> Rel(p, l)[3]]

AfterLease(p) == IF p \in BarrierTakers THEN "enter" ELSE "submit"

(***************************************************************************)
(* Old-server switches: FALSE in the design.                               *)
(***************************************************************************)
TxnMayOpen(p) == FALSE                                               \* G7 a transaction body is SQL only
HoldAcrossWriter(p) == FALSE                                         \* G6 nothing waits under a handle
FenceIsMutex == FALSE                                                \* G12 the fence is a row, not a mutex

(***************************************************************************)
(* Start of an operation.                                                  *)
(***************************************************************************)
StartLease(p) ==
    /\ booted /\ pc[p] = "idle" /\ p \in BarrierTakers
    /\ \E ord \in RepoOrders : todo' = [todo EXCEPT ![p] = Plan(p, ord)]
    /\ pc' = [pc EXCEPT ![p] = "lease"]
    /\ UNCHANGED <<lx, ls, lq, maint, bar, inflight, held, want, wq, wrun, fence, step, mtx, dirty, booted, crashes>>

\* The reconciler reads the row and the disk (one View): nothing to change,
\* or a change that needs the lease.  The steady pass takes nothing.
RecStart(p) ==
    /\ booted /\ pc[p] = "idle" /\ p \in Recs
    /\ pc' = [pc EXCEPT ![p] = "decide"]
    /\ UNCHANGED <<todo, lx, ls, lq, maint, bar, inflight, held, want, wq, wrun, fence, step, mtx, dirty, booted, crashes>>

RecDecide(p) ==
    /\ pc[p] = "decide"
    /\ \/ pc' = [pc EXCEPT ![p] = "idle"] /\ UNCHANGED todo
       \/ /\ todo' = [todo EXCEPT ![p] = Plan(p, Asc(Repos))]
          /\ pc' = [pc EXCEPT ![p] = "lease"]
    /\ UNCHANGED <<lx, ls, lq, maint, bar, inflight, held, want, wq, wrun, fence, step, mtx, dirty, booted, crashes>>

RebuildStart(p) ==
    /\ booted /\ pc[p] = "idle" /\ p \in Rebuilds /\ ~fence
    /\ pc' = [pc EXCEPT ![p] = "submit"]
    /\ mtx' = IF FenceIsMutex THEN p ELSE mtx
    /\ UNCHANGED <<todo, lx, ls, lq, maint, bar, inflight, held, want, wq, wrun, fence, step, dirty, booted, crashes>>

(***************************************************************************)
(* Lifecycle lease (resource 2).                                           *)
(***************************************************************************)
LeaseStep(p) ==
    /\ pc[p] = "lease"
    /\ LET l == Head(todo[p])[1]
           m == Head(todo[p])[2]
           rest == Tail(todo[p])
       IN IF lq[l] = <<>> /\ CanAcq(l, m)
          THEN /\ lx' = IF m = "X" THEN [lx EXCEPT ![l] = p] ELSE lx
               /\ ls' = IF m = "S" THEN [ls EXCEPT ![l][p] = @ + 1] ELSE ls
               /\ todo' = [todo EXCEPT ![p] = rest]
               /\ pc' = [pc EXCEPT ![p] = IF rest = <<>> THEN AfterLease(p) ELSE "lease"]
               /\ UNCHANGED lq
          ELSE IF p \in Recs                                         \* G10 the reconciler never queues
               THEN /\ ReleaseAll(p)
                    /\ todo' = [todo EXCEPT ![p] = <<>>]
                    /\ pc' = [pc EXCEPT ![p] = "idle"]
               ELSE /\ lq' = [lq EXCEPT ![l] = Append(@, <<p, m>>)]
                    /\ pc' = [pc EXCEPT ![p] = "lwait"]
                    /\ UNCHANGED <<lx, ls, todo>>
    /\ UNCHANGED <<maint, bar, inflight, held, want, wq, wrun, fence, step, mtx, dirty, booted, crashes>>

LeaseGranted(p) ==
    /\ pc[p] = "lwait" /\ ~InQ(Head(todo[p])[1], p)
    /\ todo' = [todo EXCEPT ![p] = Tail(@)]
    /\ pc' = [pc EXCEPT ![p] = IF Tail(todo[p]) = <<>> THEN AfterLease(p) ELSE "lease"]
    /\ UNCHANGED <<lx, ls, lq, maint, bar, inflight, held, want, wq, wrun, fence, step, mtx, dirty, booted, crashes>>

\* Budget `Lease`: the waiter is removed (or a granted lock is returned),
\* everything taken so far is released, the caller gets `repository/busy`.
LeaseTimeout(p) ==
    /\ Timeouts /\ pc[p] = "lwait"
    /\ ReleaseAll(p)
    /\ todo' = [todo EXCEPT ![p] = <<>>]
    /\ pc' = [pc EXCEPT ![p] = "idle"]
    /\ UNCHANGED <<maint, bar, inflight, held, want, wq, wrun, fence, step, mtx, dirty, booted, crashes>>

LeaseRelease(p) ==
    /\ pc[p] = "release"
    /\ ReleaseAll(p)
    /\ pc' = [pc EXCEPT ![p] = "idle"]
    /\ UNCHANGED <<todo, maint, bar, inflight, held, want, wq, wrun, fence, step, mtx, dirty, booted, crashes>>

(***************************************************************************)
(* Barrier (resource 3): the columns enter-barrier, drain, drain-timeout,  *)
(* leave-barrier of the table.                                             *)
(***************************************************************************)
EnterBarrier(p) ==
    /\ pc[p] = "enter"
    /\ maint' = [g \in Locks |-> IF g \in Covers(p) THEN maint[g] + 1 ELSE maint[g]]
    /\ bar' = [bar EXCEPT ![p] = Covers(p)]
    /\ pc' = [pc EXCEPT ![p] = "drain"]
    /\ UNCHANGED <<todo, lx, ls, lq, inflight, held, want, wq, wrun, fence, step, mtx, dirty, booted, crashes>>

DrainDone(p) ==
    /\ pc[p] = "drain"
    /\ \A r \in bar[p] \cap Repos : inflight[r] = 0                  \* G2 drain waits for the last handle
    /\ pc' = [pc EXCEPT ![p] = "submit"]
    /\ UNCHANGED <<todo, lx, ls, lq, maint, bar, inflight, held, want, wq, wrun, fence, step, mtx, dirty, booted, crashes>>

\* Budget `BarrierDrain`: ErrRepositoryBusy; the barrier stays entered and
\* the command leaves it on its way out.
DrainTimeout(p) ==
    /\ Timeouts /\ pc[p] = "drain"
    /\ \E r \in bar[p] \cap Repos : inflight[r] > 0
    /\ pc' = [pc EXCEPT ![p] = "leave"]                              \* G3 leave whatever happens
    /\ UNCHANGED <<todo, lx, ls, lq, maint, bar, inflight, held, want, wq, wrun, fence, step, mtx, dirty, booted, crashes>>

Leave(p) ==
    /\ pc[p] = "leave"
    /\ maint' = [g \in Locks |-> IF g \in bar[p] THEN maint[g] - 1 ELSE maint[g]]
    /\ bar' = [bar EXCEPT ![p] = {}]
    /\ pc' = [pc EXCEPT ![p] = "release"]
    /\ UNCHANGED <<todo, lx, ls, lq, inflight, held, want, wq, wrun, fence, step, mtx, dirty, booted, crashes>>

(***************************************************************************)
(* Handles (resource 6): the columns admit-handle, location-check,         *)
(* release-handle.                                                         *)
(***************************************************************************)
AdmitNow(p, r) ==
    /\ inflight' = [inflight EXCEPT ![r] = @ + 1]
    /\ held' = [held EXCEPT ![p] = Append(@, r)]
    /\ pc' = [pc EXCEPT ![p] = IF wrun = p THEN "wrun" ELSE "loccheck"]

\* A first open; a second open under the first (a merge reads a chunk while
\* the destination is open: allowed, admission does not wait); the old
\* server's open inside a transaction.
CanOpen(p) ==
    \/ booted /\ pc[p] = "idle" /\ p \in Handlers
    \/ pc[p] = "open" /\ p \in Merges /\ Len(held[p]) = 1
    \/ pc[p] = "wrun" /\ TxnMayOpen(p) /\ held[p] = <<>>

Admit(p, r) ==
    /\ CanOpen(p)
    /\ IF maint[r] = 0                                               \* G1 no handle under a barrier
       THEN AdmitNow(p, r) /\ UNCHANGED want
       ELSE UNCHANGED <<pc, inflight, held, want>>                   \* G5 refused at once
    /\ UNCHANGED <<todo, lx, ls, lq, maint, bar, wq, wrun, fence, step, mtx, dirty, booted, crashes>>

\* Old server only: a queued open is served when the barrier has left.
HandleWake(p) ==
    /\ pc[p] = "hwait" /\ maint[want[p]] = 0
    /\ AdmitNow(p, want[p])
    /\ want' = [want EXCEPT ![p] = 0]
    /\ UNCHANGED <<todo, lx, ls, lq, maint, bar, wq, wrun, fence, step, mtx, dirty, booted, crashes>>

Pop(p, next) ==
    LET n == Len(held[p]) IN
    /\ inflight' = [inflight EXCEPT ![held[p][n]] = @ - 1]
    /\ held' = [held EXCEPT ![p] = SubSeq(@, 1, n - 1)]
    /\ pc' = [pc EXCEPT ![p] = next]

LocCheck(p) ==
    /\ pc[p] = "loccheck"
    /\ IF maint[Loc] = 0                                             \* G4 location-check
       THEN /\ pc' = [pc EXCEPT ![p] = IF Len(held[p]) = 1 THEN "open" ELSE "closing"]
            /\ UNCHANGED <<inflight, held>>
       ELSE Pop(p, IF Len(held[p]) = 1 THEN "idle" ELSE "closing")
    /\ UNCHANGED <<todo, lx, ls, lq, maint, bar, want, wq, wrun, fence, step, mtx, dirty, booted, crashes>>

AfterHandle(p) == IF p \in Streams THEN "idle" ELSE "submit"

ReleaseHandle(p) ==
    /\ \/ pc[p] \in {"open", "closing"}
       \/ pc[p] = "wrun" /\ held[p] # <<>>
    /\ Pop(p, IF pc[p] = "wrun" THEN "wrun"
              ELSE IF Len(held[p]) = 1 THEN AfterHandle(p) ELSE "closing")
    /\ UNCHANGED <<todo, lx, ls, lq, maint, bar, want, wq, wrun, fence, step, mtx, dirty, booted, crashes>>

(***************************************************************************)
(* Writer (resource 7).                                                    *)
(***************************************************************************)
Submit(p) ==
    /\ \/ pc[p] = "submit"
       \/ HoldAcrossWriter(p) /\ pc[p] = "open"
    /\ wq' = wq \cup {p}
    /\ pc' = [pc EXCEPT ![p] = "wwait"]
    /\ UNCHANGED <<todo, lx, ls, lq, maint, bar, inflight, held, want, wrun, fence, step, mtx, dirty, booted, crashes>>

\* BEGIN IMMEDIATE of p's submission.  Which one is next is left open: the
\* two lanes of DESIGN 6.1 are one of the orders.
WTake(p) ==
    /\ pc[p] = "wwait" /\ p \in wq /\ wrun = NoProc
    /\ wq' = wq \ {p}
    /\ wrun' = p
    /\ pc' = [pc EXCEPT ![p] = "wrun"]
    /\ UNCHANGED <<todo, lx, ls, lq, maint, bar, inflight, held, want, fence, step, mtx, dirty, booted, crashes>>

\* Where an operation goes when its transaction is over, or was withdrawn.
\* A rebuild whose clearing transaction was withdrawn submits it again
\* (README.md, "What the design does not say").
AfterWriter(p, committed) ==
    IF p \in BarrierTakers THEN "leave"
    ELSE IF p \in Recs THEN "release"
    ELSE IF p \in Rebuilds THEN (IF committed THEN (IF step[p] = 0 THEN "submit" ELSE "idle")
                                 ELSE IF step[p] = 0 THEN "idle"
                                 ELSE "submit")                      \* G15 the clearing write is retried
    ELSE IF held[p] = <<>> THEN "idle" ELSE "closing"

\* Budgets `WriteForeground`, `WriteBackground`: a queued submission is
\* withdrawn and never runs.
WTimeout(p) ==
    /\ Timeouts /\ pc[p] = "wwait" /\ p \in wq
    /\ wq' = wq \ {p}
    /\ pc' = [pc EXCEPT ![p] = AfterWriter(p, FALSE)]
    /\ mtx' = IF p \in Rebuilds /\ step[p] = 0 THEN NoProc ELSE mtx
    /\ UNCHANGED <<todo, lx, ls, lq, maint, bar, inflight, held, want, wrun, fence, step, dirty, booted, crashes>>

RebuildRunning == \E b \in Rebuilds : step[b] = 1 /\ pc[b] # "idle"
ApplyDecides == ~fence                                               \* G13 the apply reads the fence

\* The body and COMMIT of p's transaction.  The old server's apply took
\* the read side of M here.
WCommit(p) ==
    /\ pc[p] = "wrun" /\ wrun = p
    /\ (FenceIsMutex /\ p \in Applies) => mtx = NoProc
    /\ wrun' = NoProc
    /\ pc' = [pc EXCEPT ![p] = AfterWriter(p, TRUE)]
    /\ IF p \in Rebuilds
       THEN /\ fence' = (step[p] = 0)
            /\ step' = [step EXCEPT ![p] = 1 - @]
            /\ mtx' = IF step[p] = 1 THEN NoProc ELSE mtx
            /\ UNCHANGED dirty
       ELSE /\ dirty' = (dirty \/ (p \in Applies /\ ApplyDecides /\ RebuildRunning))
            /\ UNCHANGED <<fence, step, mtx>>
    /\ UNCHANGED <<todo, lx, ls, lq, maint, bar, inflight, held, want, wq, booted, crashes>>

(***************************************************************************)
(* Crash and startup: every gate, lease and queue is lost (crash-restart   *)
(* column: every state -> open-idle); the fence row survives and startup   *)
(* step 6 clears it.                                                       *)
(***************************************************************************)
Crash ==
    /\ crashes < MaxCrashes
    /\ crashes' = crashes + 1
    /\ booted' = FALSE
    /\ pc' = [p \in Procs |-> "idle"]
    /\ todo' = [p \in Procs |-> <<>>]
    /\ lx' = [l \in Locks |-> NoProc]
    /\ ls' = [l \in Locks |-> [p \in Procs |-> 0]]
    /\ lq' = [l \in Locks |-> <<>>]
    /\ maint' = [g \in Locks |-> 0]
    /\ bar' = [p \in Procs |-> {}]
    /\ inflight' = [r \in Repos |-> 0]
    /\ held' = [p \in Procs |-> <<>>]
    /\ want' = [p \in Procs |-> 0]
    /\ wq' = {} /\ wrun' = NoProc
    /\ step' = [p \in Procs |-> 0]
    /\ mtx' = NoProc
    /\ UNCHANGED <<fence, dirty>>

Boot ==
    /\ ~booted
    /\ booted' = TRUE
    /\ fence' = FALSE                                                \* G14 startup clears the fence
    /\ UNCHANGED <<pc, todo, lx, ls, lq, maint, bar, inflight, held, want, wq, wrun, step, mtx, dirty, crashes>>

Init ==
    /\ pc = [p \in Procs |-> "idle"]
    /\ todo = [p \in Procs |-> <<>>]
    /\ lx = [l \in Locks |-> NoProc]
    /\ ls = [l \in Locks |-> [p \in Procs |-> 0]]
    /\ lq = [l \in Locks |-> <<>>]
    /\ maint = [g \in Locks |-> 0]
    /\ bar = [p \in Procs |-> {}]
    /\ inflight = [r \in Repos |-> 0]
    /\ held = [p \in Procs |-> <<>>]
    /\ want = [p \in Procs |-> 0]
    /\ wq = {} /\ wrun = NoProc
    /\ fence = FALSE
    /\ step = [p \in Procs |-> 0]
    /\ mtx = NoProc
    /\ dirty = FALSE
    /\ booted = TRUE
    /\ crashes = 0

\* The steps an operation takes by itself once started (no deadline).
Progress(p) ==
    \/ RecDecide(p) \/ LeaseStep(p) \/ LeaseGranted(p) \/ LeaseRelease(p)
    \/ EnterBarrier(p) \/ DrainDone(p) \/ Leave(p)
    \/ LocCheck(p) \/ ReleaseHandle(p) \/ HandleWake(p)
    \/ Submit(p) \/ WCommit(p)

Next ==
    \/ \E p \in Procs :
          \/ StartLease(p) \/ RecStart(p) \/ RebuildStart(p)
          \/ Progress(p) \/ WTake(p)
          \/ \E r \in Repos : Admit(p, r)
          \/ LeaseTimeout(p) \/ DrainTimeout(p) \/ WTimeout(p)
    \/ Crash \/ Boot

\* Fairness: an operation keeps going, and the writer serves every queued
\* submission (strong: the writer is busy in between).  No fairness of a
\* start, a deadline, a second open or a crash.
Fairness ==
    /\ \A p \in Procs : WF_vars(Progress(p)) /\ SF_vars(WTake(p))
    /\ WF_vars(Boot)

Spec == Init /\ [][Next]_vars /\ Fairness

(***************************************************************************)
(* Invariants.                                                             *)
(***************************************************************************)
TypeOK ==
    /\ pc \in [Procs -> Pcs]
    /\ todo \in [Procs -> Seq(Locks \X {"S", "X"})]
    /\ lx \in [Locks -> Procs \cup {NoProc}]
    /\ ls \in [Locks -> [Procs -> 0..2]]
    /\ \A l \in Locks : \A i \in 1..Len(lq[l]) : lq[l][i] \in Procs \X {"S", "X"}
    /\ maint \in [Locks -> 0..Cardinality(BarrierTakers)]
    /\ bar \in [Procs -> SUBSET Locks]
    /\ inflight \in [Repos -> 0..(2 * Cardinality(Procs))]
    /\ \A p \in Procs : Len(held[p]) <= 2 /\ \A i \in 1..Len(held[p]) : held[p][i] \in Repos
    /\ want \in [Procs -> Repos \cup {0}]
    /\ wq \subseteq Procs /\ wrun \in Procs \cup {NoProc}
    /\ fence \in BOOLEAN /\ dirty \in BOOLEAN /\ booted \in BOOLEAN
    /\ step \in [Procs -> 0..1]
    /\ mtx \in Procs \cup {NoProc}
    /\ crashes \in 0..MaxCrashes

\* The two counters of a gate are what their holders say.
GateCounts ==
    /\ \A g \in Locks : maint[g] = Cardinality({p \in Procs : g \in bar[p]})
    /\ \A r \in Repos :
          inflight[r] = Cardinality({x \in Procs \X (1..2) : x[2] <= Len(held[x[1]]) /\ held[x[1]][x[2]] = r})

\* INV-52: once a drain has returned without an error, no handle is open on
\* a Repository the barrier covers, until the barrier is left.
DrainedIsExclusive ==
    \A p \in Procs : (pc[p] \in {"submit", "wwait", "wrun"} /\ bar[p] # {})
                        => \A r \in bar[p] \cap Repos : inflight[r] = 0

\* A barrier is entered only by a command that is still running: it is
\* left on every way out.
BarrierOwned ==
    \A p \in Procs : bar[p] # {} => pc[p] \in {"drain", "submit", "wwait", "wrun", "leave"}

\* INV-53: lifecycle operations exclude one another.
LeaseExclusion ==
    \A l \in Locks : /\ lx[l] # NoProc => \A q \in Procs : ls[l][q] = 0
                     /\ \A q \in Procs : ls[l][q] <= 1
OneBarrierPerGate == \A r \in Repos : maint[r] <= 1

\* I-4: no operation waits for anything while it holds a handle.  A stream
\* never reaches one of these waits.
WaitPcs == {"lwait", "drain", "wwait", "hwait"}
NoWaitHoldingHandle == \A p \in Procs : pc[p] \in WaitPcs => held[p] = <<>>

\* DESIGN 6.2, 6.7: nothing is acquired inside a transaction, and no
\* operation reaches the writer with a handle.
WriterIsLeaf ==
    \A p \in Procs : pc[p] \in {"submit", "wwait", "wrun"} => held[p] = <<>> /\ want[p] = 0

\* I-4: a reconcile pass that finds the Repository busy gives up.
ReconcilerNeverQueues == \A p \in Recs : pc[p] # "lwait"

\* I-4: applying face results during a rebuild is refused.
NoApplyDuringRebuild == ~dirty

\* The fence is set only while a rebuild is between its first and its last
\* transaction, or the process has not finished startup.
FenceOwned == fence => (RebuildRunning \/ ~booted)

(***************************************************************************)
(* I-4, deadlock freedom: "no reachable state in which a set of processes  *)
(* each waits for a resource held by another of the set".  Stated on the   *)
(* wait-for graph, so it does not depend on the deadlines.                 *)
(***************************************************************************)
Holders(l) == {q \in Procs : lx[l] = q \/ ls[l][q] > 0}
Ahead(l, p) == {lq[l][i][1] : i \in {j \in 1..Len(lq[l]) : \A k \in 1..j : lq[l][k][1] # p}}

WaitsFor(p) ==
    CASE pc[p] = "lwait" ->
            LET l == Head(todo[p])[1] m == Head(todo[p])[2] IN
            IF ~InQ(l, p) THEN {}
            ELSE ((IF m = "X" THEN Holders(l) ELSE {lx[l]} \ {NoProc}) \cup Ahead(l, p)) \ {p}
      [] pc[p] = "drain" ->
            {q \in Procs : \E i \in 1..Len(held[q]) : held[q][i] \in bar[p]}
      [] pc[p] = "wwait" -> {wrun} \ {NoProc}
      [] pc[p] = "hwait" -> {q \in Procs : want[p] \in bar[q]}
      [] pc[p] = "wrun" /\ FenceIsMutex /\ p \in Applies -> {mtx} \ {NoProc}
      [] OTHER -> {}

RECURSIVE Reach(_, _)
Reach(S, n) == IF n = 0 THEN S ELSE Reach(S \cup UNION {WaitsFor(q) : q \in S}, n - 1)
NoWaitCycle == \A p \in Procs : p \notin Reach(WaitsFor(p), Cardinality(Procs))

(***************************************************************************)
(* The state table, held against every step.                               *)
(***************************************************************************)
GateState(m, i) == IF m = 0 THEN (IF i = 0 THEN "open-idle" ELSE "open-busy")
                   ELSE (IF i = 0 THEN "barrier-drained" ELSE "barrier-draining")

GateStep(r) ==
    LET m == maint[r] m2 == maint'[r] i == inflight[r] i2 == inflight'[r] IN
    IF crashes' # crashes THEN GateState(m2, i2) = "open-idle"       \* crash-restart
    ELSE /\ i2 > i => m = 0 /\ i2 = i + 1 /\ m2 = m                  \* admit-handle: open-* only
         /\ i2 < i => i2 = i - 1 /\ m2 = m                           \* release-handle, refused location-check
         /\ m2 > m => m2 = m + 1 /\ i2 = i                           \* enter-barrier
         /\ m2 < m => m2 = m - 1 /\ i2 = i                           \* leave-barrier

ProcStep(p) ==
    crashes' = crashes =>
    \* drain returns nil only when every covered gate is barrier-drained
    /\ (pc[p] = "drain" /\ pc'[p] = "submit") => \A r \in bar[p] \cap Repos : inflight[r] = 0
    \* drain-timeout: barrier-draining stays barrier-draining
    /\ (pc[p] = "drain" /\ pc'[p] \notin {"drain", "submit"}) =>
            /\ pc'[p] = "leave" /\ bar'[p] = bar[p] /\ maint' = maint
            /\ \E r \in bar[p] \cap Repos : inflight[r] > 0
    \* location-check: a handle passes only while the Location is not barriered
    /\ (pc[p] = "loccheck" /\ pc'[p] # "loccheck" /\ held'[p] = held[p]) => maint[Loc] = 0
    \* leave-barrier is the only way a barrier ends
    /\ (bar[p] # {} /\ bar'[p] = {}) => pc[p] = "leave"

TableConformance == [][(\A r \in Repos : GateStep(r)) /\ (\A p \in Procs : ProcStep(p))]_vars

(***************************************************************************)
(* Liveness: every operation ends, without any deadline firing.            *)
(***************************************************************************)
EveryOperationEnds == \A p \in Procs : (pc[p] # "idle") ~> (pc[p] = "idle")
=============================================================================
