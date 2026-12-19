------------------------- MODULE ExecutionClaim -------------------------
(* The machine `execution-claim` (migration/design/machines/
   execution-claim.md): one claim of `work.Governor` on a vector of host
   resources for one step of a delivery.  The governor's state (the FIFO of
   waiters, the vector in use) is one `cell.Cell` (DESIGN 6.4); a waiter
   leaves the cell and waits on its own `wait.Gate` with the delivery's
   deadline (DESIGN 6.5, 7.4).
   Beside it, the resources of DESIGN 6.6 a delivery meets during a step
   (6.7, row "delivery"): a Repository handle (6, admitted or busy at once),
   the catalog writer (7, a leaf); and a storage command that holds the
   access barrier (3) and drains the handles.
   One action is one `cell.Do` of the governor, one `repofs` call, one step
   of the writer, the return of one wait, or the death of the process.
   legacy: = /opt/legacy/server/internal/work/execution/governor.go, the
   behaviour source of every guard (the lines after "legacy:").
   Lock order (DESIGN 6.6): 2 lease < 3 barrier < 5 claim < 6 handle <
   7 writer < 8 cell, as in specs/repository-access-barrier/.              *)
EXTENDS Integers, Sequences, FiniteSets

CONSTANTS
    Setup,       \* which deliveries, classes, demands and capacity (below)
    MaxWait,     \* the wait bound `maxWait` (legacy:151; BD:108-116)
    Deadlines,   \* TRUE: a delivery's deadline, `WriteBackground` and `BarrierDrain` may pass
    Panics,      \* TRUE: the work of a step may panic (Engine.Run, legacy:321-339)
    MaxCrash     \* crashes of the process

VARIABLES
    pc,          \* per process: where it is
    plan,        \* per delivery: the steps still to run (head = the current step)
    plan0,       \* per delivery: its steps, for the delivery derived again after a restart
    dem,         \* per delivery: the demand vector of its current claim
    cst,         \* per delivery: the state of its current claim (the machine)
    waiters,     \* the governor: FIFO of waiting deliveries
    inUse,       \* the governor: the vector in use
    cellBy,      \* who is inside the governor's cell across a wait (never anyone in the model)
    hd,          \* per process: Repository handles it holds
    bar,         \* the access barrier of the one Repository is entered
    wrun, wq,    \* the catalog writer: the submission it runs; the submissions queued
    ev,          \* ghost, per delivery: the cells of the table the last step took, <<event, from, to>>
    adm,         \* ghost: every admission of the last step, with the queue and the vector it was decided on
    crashes

vars == <<pc, plan, plan0, dem, cst, waiters, inUse, cellBy, hd, bar, wrun, wq, ev, adm, crashes>>

NoProc == "none"

(***************************************************************************)
(* Setups.  Two of the six resource components (1 = CPU, 2 = DiskIO): the  *)
(* other four are the same arithmetic.  Classes: maintenance = 1,          *)
(* background = 2, interactive = 3 (legacy:13-19).  A step is its demand   *)
(* `r` (a fixed vector of the demand catalogue, DM:3-60), whether its work *)
(* opens the Repository (`f`) and whether it calls the writer (`w`).       *)
(***************************************************************************)
Step(c, d, f, w) == [r |-> <<c, d>>, f |-> f, w |-> w]
Load == Step(1, 1, TRUE, FALSE)       \* a load stage: reads the source
Compute == Step(1, 0, FALSE, TRUE)    \* a compute stage that publishes through the writer

Dels == CASE Setup \in {"pair", "incident"} -> {"d1", "d2"}
          [] Setup \in {"trio", "full"} -> {"d1", "d2", "d3"}
Cmds == CASE Setup \in {"pair", "incident"} -> {"s1"}
          [] Setup \in {"trio", "full"} -> {}
Procs == Dels \cup Cmds
Cap == CASE Setup \in {"pair", "incident"} -> <<1, 1>>
         [] Setup \in {"trio", "full"} -> <<2, 1>>
Cls(p) == CASE p = "d1" -> (IF Setup \in {"trio", "full"} THEN 1 ELSE 2)
            [] p = "d2" -> (IF Setup \in {"trio", "full"} THEN 2 ELSE 3)
            [] p = "d3" -> 3
Plans(p) ==
    CASE Setup = "incident" -> (IF p = "d1" THEN {<<Load, Compute>>} ELSE {<<Load>>})
      [] Setup = "pair" -> (IF p = "d1" THEN {<<Load, Compute>>} ELSE {<<Load>>, <<Compute>>})
      [] Setup \in {"trio", "full"} ->
           (CASE p = "d1" -> {<<Step(1, 0, FALSE, FALSE)>>, <<Step(0, 1, FALSE, FALSE)>>}
              [] p = "d2" -> {<<Step(2, 0, FALSE, FALSE)>>, <<Step(1, 1, FALSE, FALSE)>>}
              [] p = "d3" -> {<<Step(1, 0, FALSE, FALSE)>>, <<Step(2, 0, FALSE, FALSE)>>,
                              <<Step(0, 2, FALSE, FALSE)>>})

ASSUME /\ Setup \in {"pair", "incident", "trio", "full"}
       /\ MaxWait \in Nat /\ Deadlines \in BOOLEAN /\ Panics \in BOOLEAN /\ MaxCrash \in Nat

R == 1..2
Zero == <<0, 0>>
Add(a, b) == <<a[1] + b[1], a[2] + b[2]>>
Sub(a, b) == <<a[1] - b[1], a[2] - b[2]>>
Fits(v) == \A k \in R : v[k] <= Cap[k]
Valid(v) == \A k \in R : v[k] >= 0

(***************************************************************************)
(* The table, as written.  A refused cell is the empty set.                *)
(***************************************************************************)
CStates == {"(none)", "waiting", "admitted", "released", "canceled", "rejected", "invalid"}
Terminal == {"released", "canceled", "rejected", "invalid"}
Cell(st, e) ==
    CASE e = "E1" -> IF st = "(none)" THEN {"admitted"} ELSE {}
      [] e = "E2" -> IF st = "(none)" THEN {"waiting"} ELSE {}
      [] e = "E3" -> IF st = "(none)" THEN {"rejected"} ELSE {}
      [] e = "E4" -> IF st = "(none)" THEN {"invalid"} ELSE {}
      [] e = "E5" -> IF st = "(none)" THEN {"canceled"} ELSE {}
      [] e = "E6" -> IF st = "waiting" THEN {"admitted", "waiting"} ELSE {}
      [] e = "E7" -> IF st = "admitted" THEN {"released"} ELSE {}
      [] e = "E8" -> (CASE st = "waiting" -> {"canceled"}
                        [] st = "admitted" -> {"released"}
                        [] OTHER -> {})
      [] e = "E9" -> IF st = "admitted" THEN {"released"} ELSE {st}
      [] e = "E10" -> IF st \in {"waiting", "admitted"} THEN {"(none)"} ELSE {st}

(***************************************************************************)
(* The admission scan, as the old code has it (legacy:196-259).            *)
(***************************************************************************)
Blocked(use, d) == {k \in R : use[k] + d[k] > Cap[k]}
Overlaps(d, B) == \E k \in B : d[k] > 0
Remove(Q, i) == SubSeq(Q, 1, i - 1) \o SubSeq(Q, i + 1, Len(Q))
Without(Q, p) == SelectSeq(Q, LAMBDA e : e # p)

\* legacy:229-246: a candidate fits, and every waiter ahead of it is of a
\* lower class or is blocked only on resources the candidate does not use.
Ok(Q, use, dm, i) ==
    /\ Fits(Add(use, dm[Q[i]]))                                                \* N1
    /\ \A j \in 1..(i - 1) :
          \/ Cls(Q[i]) > Cls(Q[j])                                             \* N2
          \/ ~Overlaps(dm[Q[i]], Blocked(use, dm[Q[j]]))                       \* N3

\* legacy:252-255: the first candidate of the highest class.
Pick(Q, use, dm) ==
    LET C == {i \in 1..Len(Q) : Ok(Q, use, dm, i)} IN
    IF C = {} THEN 0
    ELSE CHOOSE i \in C : \A j \in C : Cls(Q[j]) < Cls(Q[i]) \/ (Cls(Q[j]) = Cls(Q[i]) /\ i <= j)   \* N4

\* legacy:196-213 `admitLocked`: admit until no waiter is admissible.
RECURSIVE Scan(_, _, _, _)
Scan(Q, use, dm, acc) ==
    LET i == Pick(Q, use, dm) IN
    IF i = 0 THEN [q |-> Q, use |-> use, adm |-> acc]
    ELSE Scan(Remove(Q, i), Add(use, dm[Q[i]]), dm,
              Append(acc, [p |-> Q[i], q |-> Q, use |-> use]))

E6 == << <<"E6", "waiting", "admitted">> >>
NoEv == [p \in Dels |-> <<>>]

\* The end of a cell step that may admit: the governor is <<Q, use>> after
\* the step's own change; `run` says whether the scan runs.  `own` is the
\* actor's cells; an admitted waiter takes waiting x E6 -> admitted.
Settle(Q, use, dm, p, own, ownTo, run) ==
    LET r == IF run THEN Scan(Q, use, dm, <<>>) ELSE [q |-> Q, use |-> use, adm |-> <<>>]
        A == {r.adm[i].p : i \in 1..Len(r.adm)}
    IN /\ waiters' = r.q
       /\ inUse' = r.use
       /\ adm' = r.adm
       /\ cst' = [o \in Dels |-> IF o \in A THEN "admitted" ELSE IF o = p THEN ownTo ELSE cst[o]]
       /\ ev' = [o \in Dels |-> (IF o = p THEN own ELSE <<>>) \o (IF o \in A THEN E6 ELSE <<>>)]

\* The release function of a claim (legacy:184-195), one `cell.Do`.  It is
\* a `sync.Once`: a second call changes nothing.
Rel(p, e) ==
    IF cst[p] = "admitted"                                                     \* R1
    THEN Settle(waiters, Sub(inUse, dem[p]), dem, p, << <<e, cst[p], "released">> >>, "released",
                TRUE)                                                          \* R2
    ELSE /\ ev' = NoEv /\ adm' = <<>>
         /\ UNCHANGED <<waiters, inUse, cst>>

CellFor(p) == cellBy \in {NoProc, p}

\* Where a step goes once its claim is admitted.
Work(st) == IF st.f THEN "file" ELSE IF st.w THEN "write" ELSE "rel"

(***************************************************************************)
(* A delivery: per step, Acquire -> (wait) -> work -> Release.             *)
(***************************************************************************)
\* `Acquire(dl, demand)`.  The demand is checked against the capacity, which
\* is immutable, outside the cell (legacy:135-137); then one `cell.Do`
\* (legacy:144-162): the fast path, or the queue bound, or the claim is
\* queued and the scan runs.
Acquire(p) ==
    /\ p \in Dels /\ pc[p] = "idle" /\ CellFor(p)
    /\ LET st == Head(plan[p])
           d == st.r
           dm == [dem EXCEPT ![p] = d]
       IN /\ dem' = dm
          /\ IF ~(Valid(d) /\ Fits(d))                                         \* V1
             THEN /\ cst' = [cst EXCEPT ![p] = "invalid"]
                  /\ ev' = [NoEv EXCEPT ![p] = << <<"E4", "(none)", "invalid">> >>]
                  /\ adm' = <<>>
                  /\ pc' = [pc EXCEPT ![p] = "done"]
                  /\ UNCHANGED <<waiters, inUse, cellBy>>
             ELSE IF /\ waiters = <<>>                                         \* F1
                     /\ Fits(Add(inUse, d))
             THEN /\ inUse' = Add(inUse, d)
                  /\ cst' = [cst EXCEPT ![p] = "admitted"]
                  /\ ev' = [NoEv EXCEPT ![p] = << <<"E1", "(none)", "admitted">> >>]
                  /\ adm' = << [p |-> p, q |-> Append(waiters, p), use |-> inUse] >>
                  /\ pc' = [pc EXCEPT ![p] = Work(st)]
                  /\ UNCHANGED <<waiters, cellBy>>
             ELSE IF Len(waiters) >= MaxWait                                   \* Q1
             THEN /\ cst' = [cst EXCEPT ![p] = "rejected"]
                  /\ ev' = [NoEv EXCEPT ![p] = << <<"E3", "(none)", "rejected">> >>]
                  /\ adm' = <<>>
                  /\ pc' = [pc EXCEPT ![p] = "done"]
                  /\ UNCHANGED <<waiters, inUse, cellBy>>
             ELSE /\ Settle(Append(waiters, p), inUse, dm, p,
                            << <<"E2", "(none)", "waiting">> >>, "waiting", TRUE)
                  /\ pc' = [pc EXCEPT ![p] = "gwait"]
                  /\ cellBy' = NoProc                                          \* C1
    /\ UNCHANGED <<plan, plan0, hd, bar, wrun, wq, crashes>>

\* The deadline has already passed at the call (legacy:138-143): counted,
\* never queued.
AcquireLate(p) ==
    /\ Deadlines /\ p \in Dels /\ pc[p] = "idle" /\ CellFor(p)
    /\ LET d == Head(plan[p]).r IN Valid(d) /\ Fits(d)
    /\ cst' = [cst EXCEPT ![p] = "canceled"]
    /\ ev' = [NoEv EXCEPT ![p] = << <<"E5", "(none)", "canceled">> >>]
    /\ adm' = <<>>
    /\ pc' = [pc EXCEPT ![p] = "done"]
    /\ UNCHANGED <<plan, plan0, dem, waiters, inUse, cellBy, hd, bar, wrun, wq, crashes>>

\* The waiter's gate was opened by an admission (legacy:165-166).
Wake(p) ==
    /\ p \in Dels /\ pc[p] = "gwait" /\ cst[p] = "admitted"
    /\ pc' = [pc EXCEPT ![p] = Work(Head(plan[p]))]
    /\ ev' = NoEv /\ adm' = <<>>
    /\ UNCHANGED <<plan, plan0, dem, cst, waiters, inUse, cellBy, hd, bar, wrun, wq, crashes>>

\* The wait returns with the delivery's deadline (legacy:167-181).  One
\* `cell.Do`: if the claim was admitted meanwhile, it is released at once;
\* else it leaves the queue and the scan runs.  The step answers busy.
Timeout(p) ==
    /\ Deadlines /\ p \in Dels /\ pc[p] = "gwait" /\ CellFor(p)
    /\ IF cst[p] = "admitted"                                                  \* W2
       THEN Rel(p, "E8")
       ELSE Settle(Without(waiters, p), inUse, dem, p, << <<"E8", "waiting", "canceled">> >>, "canceled",
                   TRUE)                                                       \* W1
    /\ pc' = [pc EXCEPT ![p] = "done"]
    /\ hd' = [hd EXCEPT ![p] = 0]
    /\ cellBy' = NoProc
    /\ UNCHANGED <<plan, plan0, dem, bar, wrun, wq, crashes>>

\* The step's work opens the Repository: admitted, or busy at once under a
\* barrier (DESIGN 6.6, resource 6; INV-52).  Busy fails the step.
Open(p) ==
    /\ p \in Dels /\ pc[p] = "file"
    /\ IF ~bar
       THEN /\ hd' = [hd EXCEPT ![p] = @ + 1]
            /\ pc' = [pc EXCEPT ![p] = "open"]
       ELSE /\ pc' = [pc EXCEPT ![p] = "fail"]                                 \* H1
            /\ UNCHANGED hd
    /\ ev' = NoEv /\ adm' = <<>>
    /\ UNCHANGED <<plan, plan0, dem, cst, waiters, inUse, cellBy, bar, wrun, wq, crashes>>

\* Old server only: a queued open is served once the writer of the lease
\* (here: the barrier) is gone.  Never enabled in the model.
HWake(p) ==
    /\ p \in Dels /\ pc[p] = "hwait" /\ ~bar
    /\ hd' = [hd EXCEPT ![p] = @ + 1]
    /\ pc' = [pc EXCEPT ![p] = "open"]
    /\ ev' = NoEv /\ adm' = <<>>
    /\ UNCHANGED <<plan, plan0, dem, cst, waiters, inUse, cellBy, bar, wrun, wq, crashes>>

\* The file operation returns: `repofs` releases the handle inside the call
\* (DESIGN 6.6: handles only inside `repofs` functions).
Close(p) ==
    /\ p \in Dels /\ pc[p] = "open"
    /\ hd' = [hd EXCEPT ![p] = @ - 1]                                          \* H2
    /\ pc' = [pc EXCEPT ![p] = IF Head(plan[p]).w THEN "write" ELSE "rel"]
    /\ ev' = NoEv /\ adm' = <<>>
    /\ UNCHANGED <<plan, plan0, dem, cst, waiters, inUse, cellBy, bar, wrun, wq, crashes>>

\* The writer (resource 7): a submission is queued, taken, committed; a
\* queued one is withdrawn at its deadline.  A transaction body takes
\* nothing (DESIGN 6.2).  Used by deliveries and the storage command.
Submit(p) ==
    /\ pc[p] = "write"
    /\ wq' = wq \cup {p}
    /\ pc' = [pc EXCEPT ![p] = "wwait"]
    /\ ev' = NoEv /\ adm' = <<>>
    /\ UNCHANGED <<plan, plan0, dem, cst, waiters, inUse, cellBy, hd, bar, wrun, crashes>>

WTake(p) ==
    /\ pc[p] = "wwait" /\ wrun = NoProc
    /\ wrun' = p
    /\ wq' = wq \ {p}
    /\ pc' = [pc EXCEPT ![p] = "wrun"]
    /\ ev' = NoEv /\ adm' = <<>>
    /\ UNCHANGED <<plan, plan0, dem, cst, waiters, inUse, cellBy, hd, bar, crashes>>

WCommit(p) ==
    /\ pc[p] = "wrun"
    /\ wrun' = NoProc
    /\ pc' = [pc EXCEPT ![p] = IF p \in Dels THEN "rel" ELSE "leave"]
    /\ ev' = NoEv /\ adm' = <<>>
    /\ UNCHANGED <<plan, plan0, dem, cst, waiters, inUse, cellBy, hd, bar, wq, crashes>>

WTimeout(p) ==
    /\ Deadlines /\ pc[p] = "wwait"
    /\ wq' = wq \ {p}
    /\ pc' = [pc EXCEPT ![p] = IF p \in Dels THEN "fail" ELSE "leave"]
    /\ ev' = NoEv /\ adm' = <<>>
    /\ UNCHANGED <<plan, plan0, dem, cst, waiters, inUse, cellBy, hd, bar, wrun, crashes>>

\* The step's work returns (done or failed): the deferred release
\* (legacy:332); then the next step, or the delivery ends.
Release(p) ==
    /\ p \in Dels /\ pc[p] \in {"rel", "fail"} /\ CellFor(p)
    /\ Rel(p, "E7")
    /\ LET next == IF pc[p] = "fail" \/ Tail(plan[p]) = <<>> THEN "done" ELSE "idle" IN
       /\ pc' = [pc EXCEPT ![p] = next]
       /\ plan' = [plan EXCEPT ![p] = IF next = "done" THEN <<>> ELSE Tail(@)]
       /\ hd' = [hd EXCEPT ![p] = IF next = "done" THEN 0 ELSE @]
    /\ UNCHANGED <<plan0, dem, cellBy, bar, wrun, wq, crashes>>

\* The step's work panics: recovered into an error, the deferred release
\* runs (legacy:321-339); the delivery's attempt ends.
Panic(p) ==
    /\ Panics /\ p \in Dels /\ pc[p] \in {"file", "write"} /\ CellFor(p)
    /\ Rel(p, "E9")                                                            \* P1
    /\ pc' = [pc EXCEPT ![p] = "done"]
    /\ plan' = [plan EXCEPT ![p] = <<>>]
    /\ hd' = [hd EXCEPT ![p] = 0]
    /\ UNCHANGED <<plan0, dem, cellBy, bar, wrun, wq, crashes>>

\* The release function called again (an explicit call, then the deferred
\* one): the `sync.Once` makes it a no-op (legacy:184-186).
Again(p) ==
    /\ p \in Dels /\ cst[p] = "released" /\ pc[p] \in {"idle", "done"} /\ CellFor(p)
    /\ Rel(p, "E7")
    /\ UNCHANGED <<pc, plan, plan0, dem, cellBy, hd, bar, wrun, wq, crashes>>

(***************************************************************************)
(* The storage command: barrier (3), drain, writer (7), leave.  Its lease  *)
(* (2), taken before the barrier, is specs/repository-lifecycle-lease/.    *)
(***************************************************************************)
Enter(p) ==
    /\ p \in Cmds /\ pc[p] = "idle"
    /\ bar' = TRUE
    /\ pc' = [pc EXCEPT ![p] = "drain"]
    /\ ev' = NoEv /\ adm' = <<>>
    /\ UNCHANGED <<plan, plan0, dem, cst, waiters, inUse, cellBy, hd, wrun, wq, crashes>>

HandlesOpen == \E o \in Dels : hd[o] > 0

DrainDone(p) ==
    /\ p \in Cmds /\ pc[p] = "drain" /\ ~HandlesOpen
    /\ pc' = [pc EXCEPT ![p] = "write"]
    /\ ev' = NoEv /\ adm' = <<>>
    /\ UNCHANGED <<plan, plan0, dem, cst, waiters, inUse, cellBy, hd, bar, wrun, wq, crashes>>

DrainTimeout(p) ==
    /\ Deadlines /\ p \in Cmds /\ pc[p] = "drain"
    /\ pc' = [pc EXCEPT ![p] = "leave"]
    /\ ev' = NoEv /\ adm' = <<>>
    /\ UNCHANGED <<plan, plan0, dem, cst, waiters, inUse, cellBy, hd, bar, wrun, wq, crashes>>

Leave(p) ==
    /\ p \in Cmds /\ pc[p] = "leave"
    /\ bar' = FALSE
    /\ pc' = [pc EXCEPT ![p] = "done"]
    /\ ev' = NoEv /\ adm' = <<>>
    /\ UNCHANGED <<plan, plan0, dem, cst, waiters, inUse, cellBy, hd, wrun, wq, crashes>>

(***************************************************************************)
(* Restart (E10): nothing of the governor is persisted; the deliveries are *)
(* derived again from the catalog (DESIGN 7.2).                            *)
(***************************************************************************)
Crash ==
    /\ crashes < MaxCrash
    /\ crashes' = crashes + 1
    /\ ev' = [p \in Dels |-> << <<"E10", cst[p], IF cst[p] \in {"waiting", "admitted"} THEN "(none)" ELSE cst[p]>> >>]
    /\ cst' = [p \in Dels |-> IF cst[p] \in {"waiting", "admitted"} THEN "(none)" ELSE cst[p]]
    /\ inUse' = Zero                                                           \* X1
    /\ waiters' = <<>>
    /\ adm' = <<>>
    /\ pc' = [p \in Procs |-> IF p \in Dels THEN "idle" ELSE "done"]
    /\ plan' = plan0
    /\ hd' = [p \in Procs |-> 0]
    /\ bar' = FALSE
    /\ wrun' = NoProc
    /\ wq' = {}
    /\ cellBy' = NoProc
    /\ UNCHANGED <<plan0, dem>>

\* Nothing left to do: the stutter that keeps TLC's deadlock check for real
\* deadlocks.
Rest ==
    /\ \A p \in Procs : pc[p] = "done"
    /\ UNCHANGED vars

PlanChoices == {f \in [Procs -> (UNION {Plans(d) : d \in Dels}) \cup {<<>>}] :
                   \A p \in Procs : IF p \in Dels THEN f[p] \in Plans(p) ELSE f[p] = <<>>}

Init ==
    /\ plan0 \in PlanChoices
    /\ plan = plan0
    /\ pc = [p \in Procs |-> "idle"]
    /\ dem = [p \in Dels |-> Zero]
    /\ cst = [p \in Dels |-> "(none)"]
    /\ waiters = <<>>
    /\ inUse = Zero
    /\ cellBy = NoProc
    /\ hd = [p \in Procs |-> 0]
    /\ bar = FALSE
    /\ wrun = NoProc
    /\ wq = {}
    /\ ev = NoEv
    /\ adm = <<>>
    /\ crashes = 0

Next ==
    \/ \E p \in Procs :
          \/ Acquire(p) \/ AcquireLate(p) \/ Wake(p) \/ Timeout(p)
          \/ Open(p) \/ HWake(p) \/ Close(p)
          \/ Submit(p) \/ WTake(p) \/ WCommit(p) \/ WTimeout(p)
          \/ Release(p) \/ Panic(p) \/ Again(p)
          \/ Enter(p) \/ DrainDone(p) \/ DrainTimeout(p) \/ Leave(p)
    \/ Crash
    \/ Rest

\* Weak fairness for the steps a process takes by itself.  None for a
\* deadline, a panic, a second release call, a crash.
Spec == /\ Init /\ [][Next]_vars
        /\ \A p \in Procs :
              /\ WF_vars(Acquire(p)) /\ WF_vars(Wake(p)) /\ WF_vars(Open(p)) /\ WF_vars(HWake(p))
              /\ WF_vars(Close(p)) /\ WF_vars(Submit(p)) /\ WF_vars(WTake(p)) /\ WF_vars(WCommit(p))
              /\ WF_vars(Release(p)) /\ WF_vars(Enter(p)) /\ WF_vars(DrainDone(p)) /\ WF_vars(Leave(p))

(***************************************************************************)
(* Invariants.                                                             *)
(***************************************************************************)
Pcs == {"idle", "gwait", "file", "hwait", "open", "write", "wwait", "wrun", "rel", "fail",
        "drain", "leave", "done"}
Events == {"E1", "E2", "E3", "E4", "E5", "E6", "E7", "E8", "E9", "E10"}

TypeOK ==
    /\ pc \in [Procs -> Pcs]
    /\ dem \in [Dels -> (0..2) \X (0..2)]
    /\ cst \in [Dels -> CStates]
    /\ \A i \in 1..Len(waiters) : waiters[i] \in Dels
    /\ inUse \in (-4..4) \X (-4..4)
    /\ cellBy \in Dels \cup {NoProc}
    /\ hd \in [Procs -> 0..2]
    /\ bar \in BOOLEAN
    /\ wrun \in Procs \cup {NoProc} /\ wq \subseteq Procs
    /\ \A p \in Dels : \A i \in 1..Len(ev[p]) : ev[p][i] \in Events \X CStates \X CStates
    /\ crashes \in 0..MaxCrash

RECURSIVE SumV(_)
SumV(S) == IF S = {} THEN Zero ELSE LET e == CHOOSE e \in S : TRUE IN Add(dem[e], SumV(S \ {e}))

\* The vector in use is the sum of the admitted claims: nothing leaked,
\* nothing released twice (legacy:146,189-191,208).
Counts == inUse = SumV({p \in Dels : cst[p] = "admitted"})

\* Atomic across all components: never more than the capacity (GV:52-59).
Capacity == \A k \in R : 0 <= inUse[k] /\ inUse[k] <= Cap[k]

\* The queue is exactly the waiting claims, each once, each a caller that waits.
WaitersAreClaims ==
    /\ \A i \in 1..Len(waiters) : \A j \in 1..Len(waiters) : waiters[i] = waiters[j] => i = j
    /\ {waiters[i] : i \in 1..Len(waiters)} = {p \in Dels : cst[p] = "waiting"}
    /\ \A p \in Dels : cst[p] = "waiting" => pc[p] = "gwait"
    /\ \A p \in Dels : cst[p] = "admitted" => pc[p] \in {"gwait", "file", "hwait", "open", "write", "wwait", "wrun", "rel", "fail"}

\* The wait bound (legacy:151-155).
QueueBound == Len(waiters) <= MaxWait

\* E4: a request that can never fit is refused, never queued (legacy:135-137).
WaitersCanFit == \A i \in 1..Len(waiters) : Fits(dem[waiters[i]])

\* The input's E6, written from its words, not from the scan: a waiter may go
\* when it fits and every waiter ahead of it is of a lower class or is
\* blocked only on resources it does not use.  After every step, none may
\* (every release and every cancel runs admission: no lost wake).
MayGo(Q, use, i) ==
    /\ \A k \in R : use[k] + dem[Q[i]][k] <= Cap[k]
    /\ \A j \in 1..(i - 1) :
          \/ Cls(Q[j]) < Cls(Q[i])
          \/ \A k \in R : dem[Q[i]][k] > 0 => use[k] + dem[Q[j]][k] <= Cap[k]
NoLostWake == \A i \in 1..Len(waiters) : ~MayGo(waiters, inUse, i)

\* DESIGN 6.4: a cell is a leaf; nothing waits inside it.
CellIsLeaf == cellBy = NoProc

\* DESIGN 6.6: "a handle never waits and nothing waits under it".
WaitRank(p) ==
    CASE pc[p] = "gwait" /\ p \in Dels /\ cst[p] = "waiting" -> 5
      [] pc[p] = "hwait" -> 6
      [] pc[p] = "wwait" -> 7
      [] pc[p] = "drain" -> 3
      [] OTHER -> 0
HeldRanks(p) ==
    (IF p \in Dels /\ cst[p] = "admitted" THEN {5} ELSE {})
    \cup (IF hd[p] > 0 THEN {6} ELSE {})
    \cup (IF wrun = p THEN {7} ELSE {})
    \cup (IF p \in Cmds /\ pc[p] \in {"write", "wwait", "wrun", "leave"} THEN {3} ELSE {})
NoWaitHoldingHandle == \A p \in Procs : WaitRank(p) > 0 => hd[p] = 0
HandleNeverWaits == \A p \in Procs : pc[p] # "hwait"

\* DESIGN 6.6: a goroutine acquires in ascending number; a waiter holds only
\* resources below the one it waits for.
OrderedHold == \A p \in Procs : WaitRank(p) > 0 => \A h \in HeldRanks(p) : h < WaitRank(p)

\* I-4, deadlock freedom: the wait-for graph of
\* specs/repository-access-barrier/, with the governor in it: a queued claim
\* waits for every holder of a claim and every waiter ahead of it.
Pos(p) == CHOOSE i \in 1..Len(waiters) : waiters[i] = p
WaitsFor(p) ==
    CASE WaitRank(p) = 5 ->
            ({o \in Dels : cst[o] = "admitted"} \cup {waiters[j] : j \in 1..(Pos(p) - 1)}) \ {p}
      [] pc[p] = "wwait" -> {wrun} \ {NoProc}
      [] pc[p] = "hwait" -> {c \in Cmds : pc[c] \in {"drain", "write", "wwait", "wrun", "leave"}}
      [] pc[p] = "drain" -> {o \in Dels : hd[o] > 0}
      [] OTHER -> {}
RECURSIVE Reach(_, _)
Reach(S, n) == IF n = 0 THEN S ELSE Reach(S \cup UNION {WaitsFor(o) : o \in S}, n - 1)
NoWaitCycle == \A p \in Procs : p \notin Reach(WaitsFor(p), Cardinality(Procs))

(***************************************************************************)
(* Action properties.                                                      *)
(***************************************************************************)
\* Every step of every claim is a chain of cells of the table; a new claim
\* starts from (none) once the last one ended; a step that takes no cell
\* leaves the claim's state.  A refused cell is never taken.
ChainOK(p) ==
    LET c == ev'[p] IN
    IF c = <<>> THEN cst'[p] = cst[p]
    ELSE /\ \/ c[1][2] = cst[p]
            \/ c[1][2] = "(none)" /\ cst[p] \in Terminal \cup {"(none)"} /\ c[1][1] \in {"E1", "E2", "E3", "E4", "E5"}
         /\ c[Len(c)][3] = cst'[p]
         /\ \A i \in 1..Len(c) : c[i][3] \in Cell(c[i][2], c[i][1])
         /\ \A i \in 1..(Len(c) - 1) : c[i][3] = c[i + 1][2]
Conformance == [][\A p \in Dels : ChainOK(p)]_vars

\* FIFO per blocked resource, with the bypass of a higher class (the input,
\* E6): whoever is admitted, by the fast path or a scan, is not of a class
\* at most that of a waiter ahead of it that is blocked on a resource it uses.
Idx(Q, p) == CHOOSE i \in 1..Len(Q) : Q[i] = p
Fifo ==
    [][\A n \in 1..Len(adm') :
          LET a == adm'[n]
              i == Idx(a.q, a.p)
          IN \A j \in 1..(i - 1) :
                \/ Cls(a.q[j]) < Cls(a.p)
                \/ \A k \in R : dem'[a.p][k] > 0 => a.use[k] + dem'[a.q[j]][k] <= Cap[k]]_vars

MayGoAt(Q, use, j) ==
    /\ \A k \in R : use[k] + dem'[Q[j]][k] <= Cap[k]
    /\ \A l \in 1..(j - 1) :
          \/ Cls(Q[l]) < Cls(Q[j])
          \/ \A k \in R : dem'[Q[j]][k] > 0 => use[k] + dem'[Q[l]][k] <= Cap[k]
\* Ties go to the highest class (the input, E6): no waiter that may go and is
\* of a higher class, or of the same class and ahead, is passed over.
Priority ==
    [][\A n \in 1..Len(adm') :
          LET a == adm'[n]
              i == Idx(a.q, a.p)
          IN \A j \in 1..Len(a.q) :
                (j # i /\ a.q[j] # a.p /\ MayGoAt(a.q, a.use, j)) =>
                    \/ Cls(a.q[j]) < Cls(a.p)
                    \/ Cls(a.q[j]) = Cls(a.p) /\ j > i]_vars

(***************************************************************************)
(* Liveness, where no deadline passes: the order alone.                    *)
(***************************************************************************)
EveryClaimEnds == \A p \in Dels : (pc[p] = "gwait") ~> (pc[p] # "gwait")
EveryOperationEnds == \A p \in Procs : <>(pc[p] = "done")
=============================================================================
