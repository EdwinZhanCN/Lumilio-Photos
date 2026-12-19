------------------------- MODULE RepositoryLifecycleLease -------------------------
(* The machine `repository-lifecycle-lease` (migration/design/machines/
   repository-lifecycle-lease.md): the lifecycle lease of `repofs/access`, one
   FIFO shared/exclusive lock per Storage Location and per Repository, all in
   one `cell.Cell` (DESIGN 6.4), taken by `access.AcquireLifecycle(dl,
   location, repositories...)` (DESIGN 6.6, resource 2) and given back by the
   one `Lease` value the call returns.
   One action is one `cell.Do` of the coordinator, the return of one wait
   (`wait.Gate`), or the death of the process.
   legacy: = /opt/legacy/server/internal/storage/access/coordinator.go, the
   behaviour source of every guard (the lines after "legacy:").
   The lock order is the one `specs/repository-access-barrier/` assumed:
   lock 0 is the Storage Location, the Repositories follow in UUID order.    *)
EXTENDS Integers, Sequences, FiniteSets

CONSTANTS
    Repos,       \* the child Repositories of the one Storage Location: numbers > 0, in UUID order
    Cmds,        \* storage commands on Repositories: Location shared, then each Repository exclusive
    LocCmds,     \* commands on the Location itself: Location exclusive, then none or all of its Repositories
    Recs,        \* reconcile passes that found something to change: the same locks as a command, budget TryOnly
    Deadlines,   \* TRUE: the budget `Lease` of a wait may pass (wait-timeout / ctx-cancel)
    MaxCrash,    \* crashes of the process
    Amend106,    \* TRUE: amendment 106 (a): a granted waiter whose deadline has passed takes the release cell
    KeepGrant    \* TRUE: amendment 106 (b): a waiter found granted at its deadline keeps the lock

VARIABLES
    pc,          \* per process: idle, acq (in the call, before a lock), wait (queued), hold, after (released once)
    todo,        \* per process: the locks of the call still to take, <<lock, mode>>, in the order of the call
    mine,        \* per process: what its Lease value lists as taken
    live,        \* per process: the Lease value has not been released
    x, s, q,     \* per lock: exclusive; shared count; FIFO of waiters <<process, mode>>
    ev,          \* ghost, per lock: the cells of the table the last step took, <<event, from, to>>
    crashes

vars == <<pc, todo, mine, live, x, s, q, ev, crashes>>

Loc == 0
Locks == {Loc} \cup Repos
Procs == Cmds \cup LocCmds \cup Recs

ASSUME /\ Repos \subseteq Nat \ {0} /\ Repos # {}
       /\ Deadlines \in BOOLEAN /\ Amend106 \in BOOLEAN /\ KeepGrant \in BOOLEAN /\ MaxCrash \in Nat

(***************************************************************************)
(* The table, as written.  A refused cell is the empty set.                *)
(***************************************************************************)
States == {"free", "shared-held", "exclusive-held"}
Cell(st, e) ==
    CASE e = "acquire-exclusive" ->
            (CASE st = "free" -> {"exclusive-held"}
               [] st = "shared-held" -> {"shared-held", "exclusive-held"}
               [] st = "exclusive-held" -> {"exclusive-held"})
      [] e = "acquire-shared" ->
            (CASE st = "free" -> {"shared-held"}
               [] st = "shared-held" -> {"shared-held"}
               [] st = "exclusive-held" -> {"exclusive-held", "shared-held"})
      [] e = "release-exclusive" -> IF st = "exclusive-held" THEN {"free"} ELSE {}
      [] e = "release-shared" -> IF st = "shared-held" THEN {"shared-held", "free"} ELSE {}
      [] e = "wait-timeout" -> {st}
      [] e = "crash-restart" -> {"free"}

State(xv, sv) == IF xv THEN "exclusive-held" ELSE IF sv > 0 THEN "shared-held" ELSE "free"
St(l) == State(x[l], s[l])
Acq(m) == IF m = "X" THEN "acquire-exclusive" ELSE "acquire-shared"
Rel(m) == IF m = "X" THEN "release-exclusive" ELSE "release-shared"

(***************************************************************************)
(* The call: its locks and their order.                                    *)
(***************************************************************************)
RECURSIVE Asc(_)
Asc(S) == IF S = {} THEN <<>>
          ELSE LET m == CHOOSE e \in S : \A y \in S : e <= y IN <<m>> \o Asc(S \ {m})
Perms(S) == {f \in [1..Cardinality(S) -> S] : \A i, j \in 1..Cardinality(S) : f[i] = f[j] => i = j}
Orders(T) == {Asc(T)}                                                          \* O1

\* A command on the Location takes the Location exclusive, alone (DESIGN 6.6:
\* every call for a Repository holds the Location shared) or followed by its
\* children (legacy: storage_locations.go:693,755).  A reconcile pass is
\* for one Repository; a storage command for one or several.
Targets(p) == IF p \in LocCmds THEN {{}, Repos}
              ELSE IF p \in Recs THEN {{r} : r \in Repos}
              ELSE (SUBSET Repos) \ {{}}

Plan(p, ord) ==
    (IF p \in LocCmds THEN << <<Loc, "X">> >>
     ELSE << <<Loc, "S">> >>)                                                  \* L1
    \o [i \in 1..Len(ord) |-> <<ord[i], "X">>]

(***************************************************************************)
(* One lock inside the cell: a value <<x, s, q>> and the cells taken.      *)
(***************************************************************************)
InQ(l, p) == \E i \in 1..Len(q[l]) : q[l][i][1] = p
Without(sq, p) == SelectSeq(sq, LAMBDA e : e[1] # p)
Held(p, l, m) == Cardinality({i \in 1..Len(mine[p]) : mine[p][i] = <<l, m>>})
Cur(l) == [x |-> x[l], s |-> s[l], q |-> q[l], c |-> <<>>]

\* legacy:444-464 `grantLocked`: the waiters at the head that can now hold the lock, FIFO.
RECURSIVE Grant(_, _, _)
Grant(xv, sv, qv) ==
    IF xv \/ qv = <<>> THEN [x |-> xv, s |-> sv, q |-> qv, c |-> <<>>]
    ELSE IF Head(qv)[2] = "X"
         THEN IF sv # 0                                                        \* G2
              THEN [x |-> xv, s |-> sv, q |-> qv, c |-> <<>>]
              ELSE [x |-> TRUE, s |-> sv, q |-> Tail(qv),
                    c |-> << <<"acquire-exclusive", State(xv, sv), "exclusive-held">> >>]
         ELSE LET g == Grant(xv, sv + 1, Tail(qv))
              IN [g EXCEPT !.c = << <<"acquire-shared", State(xv, sv), "shared-held">> >> \o @]

\* legacy:418-430 the release of what the Lease value lists for lock l, then the grants.
Put(v, p, l) ==
    LET nx == Held(p, l, "X")
        ns == Held(p, l, "S")
    IN IF nx + ns = 0 THEN v
       ELSE LET st == State(v.x, v.s)
                x1 == IF nx > 0 THEN FALSE ELSE v.x
                st1 == State(x1, v.s)
                s1 == v.s - ns
                g == Grant(x1, s1, v.q)                                        \* R2
            IN [g EXCEPT !.c = v.c \o (IF nx > 0 THEN << <<"release-exclusive", st, st1>> >> ELSE <<>>)
                                    \o (IF ns > 0 THEN << <<"release-shared", st1, State(x1, s1)>> >> ELSE <<>>)
                                    \o @]

\* legacy:382-391 the wait of p for lock l (mode m) ends with its deadline.
Leave(v, p, m) ==
    LET st == State(v.x, v.s) IN
    IF \E i \in 1..Len(v.q) : v.q[i][1] = p
    THEN LET g == Grant(v.x, v.s, Without(v.q, p))                             \* W1
         IN [g EXCEPT !.c = v.c \o << <<"wait-timeout", st, st>> >> \o @]
    ELSE LET back == 1                                                         \* W2
             x1 == IF m = "X" /\ back = 1 THEN FALSE ELSE v.x
             s1 == IF m = "S" THEN v.s - back ELSE v.s
             st1 == State(x1, s1)
             g == Grant(x1, s1, v.q)
         IN [g EXCEPT !.c = v.c \o (IF Amend106 THEN << <<"wait-timeout", st, st>>, <<Rel(m), st, st1>> >>
                                                ELSE << <<"wait-timeout", st, st1>> >>)
                                 \o @]

Apply(f) ==
    /\ x' = [l \in Locks |-> f[l].x]
    /\ s' = [l \in Locks |-> f[l].s]
    /\ q' = [l \in Locks |-> f[l].q]
    /\ ev' = [l \in Locks |-> f[l].c]

NoEv == [l \in Locks |-> <<>>]

\* The call answers busy: nothing is left of it.
Fail(p) ==
    /\ pc' = [pc EXCEPT ![p] = "idle"]
    /\ todo' = [todo EXCEPT ![p] = <<>>]
    /\ mine' = [mine EXCEPT ![p] = <<>>]
    /\ live' = [live EXCEPT ![p] = FALSE]

(***************************************************************************)
(* Actions.                                                                *)
(***************************************************************************)
\* `AcquireLifecycle` is called: the set is sorted, nothing is taken yet.
Start(p) ==
    /\ pc[p] = "idle"
    /\ \E T \in Targets(p) : \E ord \in Orders(T) : todo' = [todo EXCEPT ![p] = Plan(p, ord)]
    /\ pc' = [pc EXCEPT ![p] = "acq"]
    /\ live' = [live EXCEPT ![p] = TRUE]
    /\ ev' = NoEv
    /\ UNCHANGED <<mine, x, s, q, crashes>>

\* One `cell.Do`: the next lock of the call is taken (legacy:364-368), or the
\* caller is queued for it (legacy:370), or, on the budget TryOnly, the call
\* gives back what it took and answers busy (DESIGN 6.6).
Take(p) ==
    /\ pc[p] = "acq"
    /\ LET l == Head(todo[p])[1]
           m == Head(todo[p])[2]
           rest == Tail(todo[p])
           st == St(l)
       IN IF /\ q[l] = <<>>                                                    \* A1
             /\ ~x[l]                                                          \* A2
             /\ (m = "X" => s[l] = 0)                                          \* A3
          THEN /\ x' = [x EXCEPT ![l] = @ \/ m = "X"]
               /\ s' = [s EXCEPT ![l] = IF m = "S" THEN @ + 1 ELSE @]
               /\ mine' = [mine EXCEPT ![p] = Append(@, <<l, m>>)]
               /\ todo' = [todo EXCEPT ![p] = rest]
               /\ pc' = [pc EXCEPT ![p] = IF rest = <<>> THEN "hold" ELSE "acq"]
               /\ ev' = [NoEv EXCEPT ![l] = << <<Acq(m), st, State(x'[l], s'[l])>> >>]
               /\ UNCHANGED <<q, live>>
          ELSE IF p \in Recs                                                   \* T1
               THEN /\ Apply([k \in Locks |->
                               LET v == IF k = l
                                        THEN [Cur(k) EXCEPT !.c = << <<Acq(m), st, st>>, <<"wait-timeout", st, st>> >>]
                                        ELSE Cur(k)
                               IN Put(v, p, k)])
                    /\ Fail(p)
               ELSE /\ q' = [q EXCEPT ![l] = Append(@, <<p, m>>)]
                    /\ pc' = [pc EXCEPT ![p] = "wait"]
                    /\ ev' = [NoEv EXCEPT ![l] = << <<Acq(m), st, st>> >>]
                    /\ UNCHANGED <<x, s, todo, mine, live>>
    /\ UNCHANGED crashes

\* The wait returns: the waiter was granted the lock by a release (legacy:380-381).
Resume(p) ==
    /\ pc[p] = "wait" /\ ~InQ(Head(todo[p])[1], p)
    /\ mine' = [mine EXCEPT ![p] = Append(@, Head(todo[p]))]
    /\ todo' = [todo EXCEPT ![p] = Tail(@)]
    /\ pc' = [pc EXCEPT ![p] = IF Tail(todo[p]) = <<>> THEN "hold" ELSE "acq"]
    /\ ev' = NoEv
    /\ UNCHANGED <<live, x, s, q, crashes>>

\* The wait returns with its deadline (budget `Lease`) or its cancellation.
\* One `cell.Do`: the waiter is removed, or a granted lock is returned; what
\* the call took before is released (legacy:165-167); the caller gets busy.
Timeout(p) ==
    /\ Deadlines /\ pc[p] = "wait"
    /\ LET l == Head(todo[p])[1]
           m == Head(todo[p])[2]
       IN /\ (KeepGrant => InQ(l, p))
          /\ Apply([k \in Locks |->
                     LET v == IF k = l THEN Leave(Cur(k), p, m) ELSE Cur(k)
                     IN Put(v, p, k)])                                         \* U1
    /\ Fail(p)
    /\ UNCHANGED crashes

\* The release of the Lease value: one `cell.Do` for all its locks.  It is
\* idempotent (legacy:419-426): the second call, a deferred one after an
\* explicit one, changes nothing.
Release(p) ==
    /\ pc[p] \in {"hold", "after"}
    /\ IF live[p]                                                              \* R1
       THEN Apply([k \in Locks |-> Put(Cur(k), p, k)])
       ELSE /\ ev' = NoEv
            /\ UNCHANGED <<x, s, q>>
    /\ live' = [live EXCEPT ![p] = FALSE]
    /\ pc' = [pc EXCEPT ![p] = IF pc[p] = "hold" THEN "after" ELSE "idle"]
    /\ mine' = [mine EXCEPT ![p] = IF pc[p] = "hold" THEN @ ELSE <<>>]
    /\ UNCHANGED <<todo, crashes>>

\* Old server only (I-4, cycle C): the holder of a lease calls a function
\* that takes the Location shared again.  DESIGN 6.6: one lease call per
\* operation, "there is no function that adds to a lease".
Again(p) ==
    /\ FALSE                                                                   \* G8
    /\ pc[p] = "hold" /\ p \in Cmds /\ Held(p, Loc, "S") < 2
    /\ todo' = [todo EXCEPT ![p] = << <<Loc, "S">> >>]
    /\ pc' = [pc EXCEPT ![p] = "acq"]
    /\ ev' = NoEv
    /\ UNCHANGED <<mine, live, x, s, q, crashes>>

\* The process dies and is started again: the coordinator is new (legacy:71-76).
Crash ==
    /\ crashes < MaxCrash
    /\ crashes' = crashes + 1
    /\ pc' = [p \in Procs |-> "idle"]
    /\ todo' = [p \in Procs |-> <<>>]
    /\ mine' = [p \in Procs |-> <<>>]
    /\ live' = [p \in Procs |-> FALSE]
    /\ x' = [l \in Locks |-> FALSE]
    /\ s' = [l \in Locks |-> 0]
    /\ q' = [l \in Locks |-> <<>>]
    /\ ev' = [l \in Locks |-> << <<"crash-restart", St(l), "free">> >>]

Init ==
    /\ pc = [p \in Procs |-> "idle"]
    /\ todo = [p \in Procs |-> <<>>]
    /\ mine = [p \in Procs |-> <<>>]
    /\ live = [p \in Procs |-> FALSE]
    /\ x = [l \in Locks |-> FALSE]
    /\ s = [l \in Locks |-> 0]
    /\ q = [l \in Locks |-> <<>>]
    /\ ev = NoEv
    /\ crashes = 0

Next ==
    \/ \E p \in Procs : Start(p) \/ Take(p) \/ Resume(p) \/ Timeout(p) \/ Release(p) \/ Again(p)
    \/ Crash

\* Weak fairness for the steps a call takes by itself and for the release of
\* a holder.  None for a start, a deadline, a crash.
Spec == /\ Init /\ [][Next]_vars
        /\ \A p \in Procs : WF_vars(Take(p)) /\ WF_vars(Resume(p)) /\ WF_vars(Release(p))

(***************************************************************************)
(* Invariants.                                                             *)
(***************************************************************************)
Modes == {"S", "X"}

\* What a process holds: what its live Lease value lists, and a lock it was
\* granted while it waited and has not yet resumed with.
Count(p, l, m) ==
    (IF live[p] THEN Held(p, l, m) ELSE 0)
    + (IF pc[p] = "wait" /\ Head(todo[p]) = <<l, m>> /\ ~InQ(l, p) THEN 1 ELSE 0)

RECURSIVE Sum(_, _)
Sum(f, S) == IF S = {} THEN 0 ELSE LET e == CHOOSE e \in S : TRUE IN f[e] + Sum(f, S \ {e})
Owned(l, m) == Sum([p \in Procs |-> Count(p, l, m)], Procs)

TypeOK ==
    /\ pc \in [Procs -> {"idle", "acq", "wait", "hold", "after"}]
    /\ \A p \in Procs : /\ \A i \in 1..Len(todo[p]) : todo[p][i] \in Locks \X Modes
                        /\ \A i \in 1..Len(mine[p]) : mine[p][i] \in Locks \X Modes
                        /\ Len(todo[p]) <= Cardinality(Locks) /\ Len(mine[p]) <= Cardinality(Locks) + 1
    /\ live \in [Procs -> BOOLEAN]
    /\ x \in [Locks -> BOOLEAN]
    /\ \A l \in Locks : s[l] \in Int
    /\ \A l \in Locks : \A i \in 1..Len(q[l]) : q[l][i] \in Procs \X Modes
    /\ \A l \in Locks : \A i \in 1..Len(ev[l]) :
           ev[l][i] \in {"acquire-exclusive", "acquire-shared", "release-exclusive", "release-shared",
                         "wait-timeout", "crash-restart"} \X States \X States
    /\ crashes \in 0..MaxCrash

\* The lock's own fields say what is held: no hold without a holder (a
\* leaked lock), no holder without a hold.
Counts == \A l \in Locks : /\ x[l] = (Owned(l, "X") > 0)
                           /\ s[l] = Owned(l, "S")

\* INV-53: an exclusive lease excludes every other; nobody holds a lock twice.
Exclusion ==
    \A l \in Locks : /\ Owned(l, "X") <= 1
                     /\ Owned(l, "X") = 1 => Owned(l, "S") = 0
                     /\ \A p \in Procs : Count(p, l, "X") + Count(p, l, "S") <= 1

\* INV-53: a command on the Location runs alone among the lifecycle
\* operations of the Location and its children.
LocationCoversChildren ==
    \A p \in Procs : Count(p, Loc, "X") > 0 =>
        \A o \in Procs \ {p} : \A l \in Locks : Count(o, l, "X") + Count(o, l, "S") = 0

\* "free: no holder, no waiter", and more: the head of a queue is never a
\* waiter the lock could take (no lost wake).
QueueWaits ==
    \A l \in Locks : q[l] # <<>> => (x[l] \/ (Head(q[l])[2] = "X" /\ s[l] > 0))

\* A waiter is a call at that lock, once; a call that has ended waits nowhere.
WaitersAreCalls ==
    \A l \in Locks : \A i \in 1..Len(q[l]) :
        /\ pc[q[l][i][1]] = "wait" /\ Head(todo[q[l][i][1]]) = <<l, q[l][i][2]>>
        /\ \A j \in 1..Len(q[l]) : q[l][j][1] = q[l][i][1] => j = i

\* DESIGN 6.6: Location first, then Repositories in UUID order.
OrderedHold ==
    \A p \in Procs : pc[p] \in {"acq", "wait"} =>
        \A i \in 1..Len(mine[p]) : mine[p][i][1] < Head(todo[p])[1]

\* I-4, properties: a reconcile pass that finds the Repository busy gives up.
TryNeverQueues == \A p \in Recs : pc[p] # "wait" /\ \A l \in Locks : ~InQ(l, p)

\* I-4, deadlock freedom, on the wait-for graph (the definition of
\* specs/repository-access-barrier): it does not depend on the deadlines.
Holders(l) == {o \in Procs : Count(o, l, "X") + Count(o, l, "S") > 0}
XHolders(l) == {o \in Procs : Count(o, l, "X") > 0}
Ahead(l, p) == {q[l][i][1] : i \in {j \in 1..Len(q[l]) : \A k \in 1..j : q[l][k][1] # p}}
WaitsFor(p) ==
    IF pc[p] = "wait" /\ InQ(Head(todo[p])[1], p)
    THEN LET l == Head(todo[p])[1] IN
         ((IF Head(todo[p])[2] = "X" THEN Holders(l) ELSE XHolders(l)) \cup Ahead(l, p)) \ {p}
    ELSE {}
RECURSIVE Reach(_, _)
Reach(S, n) == IF n = 0 THEN S ELSE Reach(S \cup UNION {WaitsFor(o) : o \in S}, n - 1)
NoWaitCycle == \A p \in Procs : p \notin Reach(WaitsFor(p), Cardinality(Procs))

(***************************************************************************)
(* Action properties.                                                      *)
(***************************************************************************)
\* Every step of every lock is a chain of cells of the table, from the state
\* before the step to the state after it; a step that takes no cell leaves
\* the state.  A refused cell is never taken.
ChainOK(l) ==
    LET c == ev'[l] IN
    IF c = <<>> THEN State(x'[l], s'[l]) = St(l)
    ELSE /\ c[1][2] = St(l)
         /\ c[Len(c)][3] = State(x'[l], s'[l])
         /\ \A i \in 1..Len(c) : c[i][3] \in Cell(c[i][2], c[i][1])
         /\ \A i \in 1..Len(c) - 1 : c[i][3] = c[i + 1][2]
Conformance == [][\A l \in Locks : ChainOK(l)]_vars

\* FIFO (legacy:346-352,366): whoever comes to hold a lock in a step was
\* ahead of every waiter the step leaves queued.
Has(pcv, todov, minev, livev, qv, p, l) ==
    \/ livev[p] /\ \E i \in 1..Len(minev[p]) : minev[p][i][1] = l
    \/ pcv[p] = "wait" /\ Head(todov[p])[1] = l /\ ~\E i \in 1..Len(qv[l]) : qv[l][i][1] = p
Fifo ==
    [][\A l \in Locks : \A p \in Procs :
          (Has(pc', todo', mine', live', q', p, l) /\ ~Has(pc, todo, mine, live, q, p, l)) =>
              \A i \in 1..Len(q[l]) :
                  (q[l][i][1] # p /\ \E k \in 1..Len(q'[l]) : q'[l][k] = q[l][i]) =>
                      \E j \in 1..(i - 1) : q[l][j][1] = p]_vars

(***************************************************************************)
(* Liveness, where no deadline passes: the order alone.                    *)
(***************************************************************************)
EveryCallEnds == \A p \in Procs : (pc[p] \in {"acq", "wait"}) ~> (pc[p] \in {"hold", "idle"})
EveryHoldEnds == \A p \in Procs : (pc[p] = "hold") ~> (pc[p] = "idle")
=============================================================================
