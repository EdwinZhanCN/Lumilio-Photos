------------------------------ MODULE QueueJob ------------------------------
(***************************************************************************)
(* Machine `queue-job`: the deliveries of `work.Ledger`.                   *)
(*                                                                         *)
(* Design: migration/design/machines/queue-job.md (state table),           *)
(* migration/DESIGN.md 6.4 (cell), 7.2 (ledger), 7.3 (deriver and wakes),  *)
(* 7.4 (dispatcher), 8.1-8.3 (run generation).                             *)
(*                                                                         *)
(* One action is one atomic step of the implementation:                    *)
(*   - one `cell.Do` on the ledger (Take, Settle, DInsert, CancelQueued),  *)
(*   - one `Signal.Notify` or the return of one `Signal.Wait`,             *)
(*   - one catalog `View` (DRead, Check) or one writer transaction with    *)
(*     its commit signal (Request, Withdraw, WorkCommit),                  *)
(*   - one crash or generation end (Restart).                              *)
(*                                                                         *)
(* A slot <<k, 1>> is the delivery with unique arguments k.  Slot <<k, 2>> *)
(* exists only so that a broken uniqueness guard is visible: no reachable  *)
(* state of this model uses it.                                            *)
(*                                                                         *)
(* State `pending` of the table is not modelled: the table lists it under  *)
(* "Unreachable states", and every cell of its row leaves it unchanged or, *)
(* at a restart, removes it.                                               *)
(*                                                                         *)
(* Two things here are not in the design (README.md, "What the design does *)
(* not say"):                                                              *)
(*   - FetchScheduledWhenDue = TRUE takes a due `scheduled` delivery, as   *)
(*     the table does for `retryable`.  The table as written (FALSE) has   *)
(*     no way out of `scheduled`: migration/amendments/001.md.             *)
(*   - How an idle worker is woken, rules W1 to W3 below, with             *)
(*     `wait.Signal` taken as one latch: migration/amendments/002.md.      *)
(***************************************************************************)
EXTENDS Naturals, FiniteSets

CONSTANTS
    Keys,                   \* unique arguments of a delivery (kind + args)
    Workers,                \* dispatcher workers of one generation (macro_workers >= 2)
    MaxAttempts,            \* 8 in the design; small here
    MaxReq,                 \* how often the catalog may ask for work, over all keys
    MaxFaults,              \* total errors, timeouts, snoozes and cancels
    MaxRestarts,            \* crashes or generation ends
    FetchScheduledWhenDue   \* TRUE: amendment 001 applied.  FALSE: the table as written

ASSUME /\ MaxAttempts \in Nat \ {0}
       /\ MaxReq \in Nat /\ MaxFaults \in Nat /\ MaxRestarts \in Nat
       /\ FetchScheduledWhenDue \in BOOLEAN

VARIABLES
    desired, applied,       \* catalog truth per key: work is wanted while applied < desired
    st, att, due,           \* the ledger of the current generation, per slot
    pc, holds, target, out, armed,              \* dispatcher workers
    dpc, snap, inserted,    \* the deriver loop
    derSig, workSig,        \* the two coalescing signals (one latch each)
    zombies, gen, faults    \* abandoned workers of older generations; generation; fault budget

catalog == <<desired, applied>>
ledger  == <<st, att, due>>
workers == <<pc, holds, target, out, armed>>
deriver == <<dpc, snap, inserted>>
signals == <<derSig, workSig>>
env     == <<zombies, gen, faults>>
vars    == <<catalog, ledger, workers, deriver, signals, env>>

Slots  == Keys \X {1, 2}
NoSlot == <<>>

States   == {"none", "available", "scheduled", "running", "retryable",
             "completed", "discarded", "cancelled"}
Active   == {"available", "scheduled", "running", "retryable"}   \* DESIGN 7.2: the unique states
\* The states a worker may take a delivery from, once it is due (column E2 fetch).
FetchStates == IF FetchScheduledWhenDue THEN {"available", "retryable", "scheduled"}
                                        ELSE {"available", "retryable"}

Wanted(k)     == applied[k] < desired[k]
ActiveKey(k)  == \E c \in {1, 2} : st[<<k, c>>] \in Active
Fetchable(s)  == st[s] \in FetchStates /\ due[s]
Busy(w)       == pc[w] \in {"chain", "check", "work", "settle"}
Max(a, b)     == IF a > b THEN a ELSE b

RECURSIVE Sum(_, _)
Sum(f, S) == IF S = {} THEN 0 ELSE LET x == CHOOSE y \in S : TRUE IN f[x] + Sum(f, S \ {x})

TypeOK ==
    /\ desired \in [Keys -> 0..MaxReq] /\ applied \in [Keys -> 0..MaxReq]
    \* MaxAttempts + 1 so that a mutant breaks AttemptBound, not the type.
    /\ st \in [Slots -> States] /\ att \in [Slots -> 0..(MaxAttempts + 1)] /\ due \in [Slots -> BOOLEAN]
    /\ pc \in [Workers -> {"seek", "park", "chain", "check", "work", "settle", "notify"}]
    /\ holds \in [Workers -> Slots \cup {NoSlot}]
    /\ target \in [Workers -> 0..MaxReq]
    /\ out \in [Workers -> {"none", "ok", "err", "timeout", "snooze", "cancel"}]
    /\ armed \in [Workers -> SUBSET Slots]
    /\ dpc \in {"dwait", "dread", "dins", "dnotify"}
    /\ snap \in SUBSET Keys /\ inserted \in BOOLEAN
    /\ derSig \in BOOLEAN /\ workSig \in BOOLEAN
    /\ zombies \in SUBSET ((0..MaxRestarts) \X Slots)
    /\ gen \in 0..MaxRestarts /\ faults \in 0..MaxFaults

(***************************************************************************)
(* A generation starts with an empty ledger, every worker looking for      *)
(* work, and the deriver in its first pass (DESIGN 7.2, 8.2 step 8).       *)
(***************************************************************************)
Init ==
    /\ desired = [k \in Keys |-> 0] /\ applied = [k \in Keys |-> 0]
    /\ st = [s \in Slots |-> "none"] /\ att = [s \in Slots |-> 0] /\ due = [s \in Slots |-> TRUE]
    /\ pc = [w \in Workers |-> "seek"] /\ holds = [w \in Workers |-> NoSlot]
    /\ target = [w \in Workers |-> 0]
    /\ out = [w \in Workers |-> "none"] /\ armed = [w \in Workers |-> {}]
    /\ dpc = "dread" /\ snap = {} /\ inserted = FALSE
    /\ derSig = FALSE /\ workSig = FALSE
    /\ zombies = {} /\ gen = 0 /\ faults = 0

----------------------------------------------------------------------------
(* The catalog, as far as the ledger sees it.  Every commit raises          *)
(* `catalog.Changed` (DESIGN 6.1); the commit and its signal are one step   *)
(* here because the writer is another machine (`commit-coordinator`).       *)

\* Some request commits a fact that makes work on k wanted (again).
Request(k) ==
    /\ Sum(desired, Keys) < MaxReq
    /\ desired' = [desired EXCEPT ![k] = @ + 1]
    /\ derSig' = TRUE
    /\ UNCHANGED <<applied, ledger, workers, deriver, workSig, env>>

\* Some other transaction makes the work on k unwanted (the asset is gone,
\* the desired generation moved): what makes a delivery stale (E12).
Withdraw(k) ==
    /\ Wanted(k)
    /\ applied' = [applied EXCEPT ![k] = desired[k]]
    /\ derSig' = TRUE
    /\ UNCHANGED <<desired, ledger, workers, deriver, workSig, env>>

----------------------------------------------------------------------------
(* The deriver: one loop (DESIGN 7.3, machine `catalog-scheduler`).         *)

\* `Signal.Wait` returns because the signal was raised.
DWake ==
    /\ dpc = "dwait" /\ derSig
    /\ derSig' = FALSE /\ dpc' = "dread"
    /\ UNCHANGED <<catalog, ledger, workers, snap, inserted, workSig, env>>

\* `Signal.Wait` returns on the budget `DeriverIdle`.  Recovery for a lost
\* wake only (I-5): the action has no fairness, so no property may need it.
DIdle ==
    /\ dpc = "dwait"
    /\ dpc' = "dread"
    /\ UNCHANGED <<catalog, ledger, workers, snap, inserted, signals, env>>

\* One `View`: the due deliveries as one snapshot.
DRead ==
    /\ dpc = "dread"
    /\ snap' = {k \in Keys : Wanted(k)}
    /\ dpc' = "dins"
    /\ UNCHANGED <<catalog, ledger, workers, inserted, signals, env>>

\* One `cell.Do`: insert one derived delivery.  Row E1: a key that has an
\* active delivery is refused(unique duplicate); every other state (none,
\* completed, discarded, cancelled) -> available.
DInsert(k) ==
    /\ dpc = "dins" /\ k \in snap
    /\ snap' = snap \ {k}
    /\ IF /\ ~ActiveKey(k)                                           \* G1 unique
       THEN LET s == IF st[<<k, 1>>] \in Active THEN <<k, 2>> ELSE <<k, 1>> IN
            /\ st[s] \notin Active
            /\ st' = [st EXCEPT ![s] = "available"]
            /\ att' = [att EXCEPT ![s] = 0]
            /\ due' = [due EXCEPT ![s] = TRUE]
            /\ inserted' = TRUE
       ELSE UNCHANGED <<st, att, due, inserted>>
    /\ UNCHANGED <<catalog, workers, dpc, signals, env>>

\* End of the pass.
DDone ==
    /\ dpc = "dins" /\ snap = {}
    /\ dpc' = IF inserted THEN "dnotify" ELSE "dwait"
    /\ UNCHANGED <<catalog, ledger, workers, snap, inserted, signals, env>>

\* `Signal.Notify` to the dispatcher after a pass that inserted (rule W1).
DNotify ==
    /\ dpc = "dnotify"
    /\ workSig' = TRUE                                               \* G8 insert wake
    /\ inserted' = FALSE /\ dpc' = "dwait"
    /\ UNCHANGED <<catalog, ledger, workers, snap, derSig, env>>

----------------------------------------------------------------------------
(* A dispatcher worker (DESIGN 7.4).                                        *)

\* One `cell.Do`: take a due delivery (E2: available, retryable and, with
\* amendment 001, scheduled -> running, attempt + 1), or find none and
\* compute the earliest instant at which a delivery that is not yet due
\* becomes due (rule W3).  A worker that takes one delivery while a second
\* one waits for a worker, due or not yet due, hands the wake on (rule W2):
\* the work signal has one latch and this worker has consumed it, and this
\* worker's deadline no longer covers the delivery that is not yet due.
Take(w) ==
    /\ pc[w] = "seek"
    /\ \/ \E s \in Slots :
            /\ st[s] \in FetchStates                                 \* G2 not running, not terminal
            /\ due[s]                                                \* G3 due
            /\ st' = [st EXCEPT ![s] = "running"]
            /\ att' = [att EXCEPT ![s] = @ + 1]
            /\ holds' = [holds EXCEPT ![w] = s]
            /\ pc' = [pc EXCEPT ![w] =
                        IF \E t \in Slots \ {s} : st[t] \in FetchStates             \* G9 chain
                        THEN "chain" ELSE "check"]
            /\ UNCHANGED <<due, armed>>
       \/ /\ ~ \E s \in Slots : Fetchable(s)
          /\ pc' = [pc EXCEPT ![w] = "park"]
          /\ armed' = [armed EXCEPT ![w] = {s \in Slots : st[s] \in FetchStates /\ ~due[s]}]   \* G10 deadline
          /\ UNCHANGED <<st, att, due, holds>>
    /\ UNCHANGED <<catalog, target, out, deriver, signals, env>>

\* `Signal.Notify`: the hand-over of rule W2.
Chain(w) ==
    /\ pc[w] = "chain"
    /\ workSig' = TRUE
    /\ pc' = [pc EXCEPT ![w] = "check"]
    /\ UNCHANGED <<catalog, ledger, holds, target, out, armed, deriver, derSig, env>>

\* `Signal.Wait` returns because the work signal was raised.
ParkSignal(w) ==
    /\ pc[w] = "park" /\ workSig
    /\ workSig' = FALSE
    /\ pc' = [pc EXCEPT ![w] = "seek"] /\ armed' = [armed EXCEPT ![w] = {}]
    /\ UNCHANGED <<catalog, ledger, holds, target, out, deriver, derSig, env>>

\* `Signal.Wait` returns on its deadline: a delivery this worker saw as not
\* yet due is due.
ParkTimer(w) ==
    /\ pc[w] = "park" /\ \E s \in armed[w] : due[s]
    /\ pc' = [pc EXCEPT ![w] = "seek"] /\ armed' = [armed EXCEPT ![w] = {}]
    /\ UNCHANGED <<catalog, ledger, holds, target, out, deriver, signals, env>>

\* A wake nothing in this model explains (a broadcast signal, a governor
\* release).  No fairness: allowed, never needed.
ParkSpurious(w) ==
    /\ pc[w] = "park"
    /\ pc' = [pc EXCEPT ![w] = "seek"] /\ armed' = [armed EXCEPT ![w] = {}]
    /\ UNCHANGED <<catalog, ledger, holds, target, out, deriver, signals, env>>

\* The handler's first step, one `View`: compare the arguments with the
\* catalog.  Work that is no longer wanted is the event E12 stale_delivery:
\* return nil at once (-> completed, without work).
Check(w) ==
    /\ pc[w] = "check"
    /\ LET k == holds[w][1] IN
       IF Wanted(k)
       THEN /\ target' = [target EXCEPT ![w] = desired[k]]
            /\ pc' = [pc EXCEPT ![w] = "work"]
            /\ UNCHANGED out
       ELSE /\ out' = [out EXCEPT ![w] = "ok"]
            /\ pc' = [pc EXCEPT ![w] = "settle"]
            /\ UNCHANGED target
    /\ UNCHANGED <<catalog, ledger, holds, armed, deriver, signals, env>>

\* The work, ending in one writer transaction that applies what Check read.
WorkCommit(w) ==
    /\ pc[w] = "work"
    /\ LET k == holds[w][1] IN applied' = [applied EXCEPT ![k] = Max(@, target[w])]
    /\ derSig' = TRUE
    /\ out' = [out EXCEPT ![w] = "ok"]
    /\ pc' = [pc EXCEPT ![w] = "settle"]
    /\ UNCHANGED <<desired, ledger, holds, target, armed, deriver, workSig, env>>

\* The handler returns without having applied: an error or a panic ("err":
\* E4, E5), the expiry of the delivery's own deadline ("timeout": E8, taken
\* as an error), a snooze (E6), a cancel (E7).
WorkFault(w, o) ==
    /\ pc[w] = "work" /\ faults < MaxFaults
    /\ faults' = faults + 1
    /\ out' = [out EXCEPT ![w] = o]
    /\ pc' = [pc EXCEPT ![w] = "settle"]
    /\ UNCHANGED <<catalog, ledger, holds, target, armed, deriver, signals, zombies, gen>>

\* I-1.  The outcome write is one `cell.Do`.  It takes no deadline, so the
\* expiry of the delivery's own deadline cannot lose it (DESIGN 6.4, 6.8).
OutcomeWriteLost(w) == FALSE                                         \* G5 own bound

Finish(s, t)   == /\ st' = [st EXCEPT ![s] = t]
                  /\ att' = [att EXCEPT ![s] = 0]
                  /\ due' = [due EXCEPT ![s] = TRUE]
Defer(s, t, a) == /\ st' = [st EXCEPT ![s] = t]
                  /\ att' = [att EXCEPT ![s] = a]
                  /\ due' = [due EXCEPT ![s] = FALSE]

\* One `cell.Do`: record the outcome (row `running`, columns E3 to E8, E12).
Settle(w) ==
    /\ pc[w] = "settle"
    /\ LET s == holds[w] IN
       IF OutcomeWriteLost(w) \/ st[s] # "running"
       THEN UNCHANGED <<st, att, due>>
       ELSE \/ /\ out[w] = "ok" /\ Finish(s, "completed")                 \* E3, E12
            \/ /\ out[w] = "cancel" /\ Finish(s, "cancelled")             \* E7
            \/ /\ out[w] \in {"err", "timeout"}
               /\ att[s] >= MaxAttempts                                    \* E5, E8
               /\ Finish(s, "discarded")
            \/ /\ out[w] \in {"err", "timeout"}
               /\ att[s] < MaxAttempts                               \* G6 last attempt
               /\ \E t \in {"retryable", "available"} :       \* E4, E8 (amendment 490)
                      Defer(s, t, att[s])
            \/ /\ out[w] = "snooze"                                         \* E6: no attempt spent
               /\ \E t \in {"available", "scheduled"} : Defer(s, t, att[s] - 1)
    /\ pc' = [pc EXCEPT ![w] = "notify"]
    /\ holds' = [holds EXCEPT ![w] = NoSlot]
    /\ out' = [out EXCEPT ![w] = "none"]
    /\ target' = [target EXCEPT ![w] = 0]
    /\ UNCHANGED <<catalog, armed, deriver, signals, env>>

\* `Signal.Notify` to the deriver after the outcome is recorded (7.3 (b)).
Notify(w) ==
    /\ pc[w] = "notify"
    /\ derSig' = TRUE                                                \* G7 settle wake
    /\ pc' = [pc EXCEPT ![w] = "seek"]
    /\ UNCHANGED <<catalog, ledger, holds, target, out, armed, deriver, workSig, env>>

----------------------------------------------------------------------------
(* Environment.                                                             *)

\* The instant at which a deferred delivery is due arrives.
Due(s) ==
    /\ st[s] \in {"available", "retryable", "scheduled"} /\ ~due[s]
    /\ due' = [due EXCEPT ![s] = TRUE]
    /\ UNCHANGED <<catalog, st, att, workers, deriver, signals, env>>

\* Column E7 for a delivery no worker holds.  The server has no caller for
\* it (the old one had none either); the cells stay in the table, so the
\* step is here, with the wake every ledger write that ends a delivery owes
\* the deriver.
CancelQueued(s) ==
    /\ st[s] \in {"available", "retryable", "scheduled"} /\ faults < MaxFaults
    /\ faults' = faults + 1
    /\ Finish(s, "cancelled")
    /\ armed' = [w \in Workers |-> armed[w] \ {s}]
    /\ derSig' = TRUE
    /\ UNCHANGED <<catalog, pc, holds, target, out, deriver, workSig, zombies, gen>>

\* A crash, or the end of a generation (8.1, 8.3): columns E9 and E10,
\* every state -> (none).  The next generation has an empty ledger, new
\* signals, idle workers, and a deriver that starts with a pass.  A worker
\* that did not return is either dead (crash, or joined in time) or
\* abandoned: it lives on as a zombie holding the ledger of its generation.
Restart ==
    /\ gen < MaxRestarts
    /\ gen' = gen + 1
    /\ \E Z \in SUBSET {holds[w] : w \in {x \in Workers : Busy(x)}} :
           zombies' = zombies \cup {<<gen, s>> : s \in Z}
    /\ st' = [s \in Slots |-> "none"]                                \* G4 empty ledger
    /\ att' = [s \in Slots |-> 0] /\ due' = [s \in Slots |-> TRUE]
    /\ pc' = [w \in Workers |-> "seek"] /\ holds' = [w \in Workers |-> NoSlot]
    /\ target' = [w \in Workers |-> 0]
    /\ out' = [w \in Workers |-> "none"] /\ armed' = [w \in Workers |-> {}]
    /\ dpc' = "dread"                                                \* G11 first pass
    /\ snap' = {} /\ inserted' = FALSE
    /\ derSig' = FALSE /\ workSig' = FALSE
    /\ UNCHANGED <<catalog, faults>>

\* An abandoned worker records its outcome.  It writes the ledger of its
\* own generation, which nobody reads; its catalog writes meet a stopped
\* writer (6.1, the generation fence, machine `commit-coordinator`).
ZombieSettle(z) ==
    /\ z \in zombies
    /\ zombies' = zombies \ {z}
    /\ IF /\ z[1] = gen                                              \* G12 ledger of its generation
          /\ st[z[2]] = "running"
       THEN Finish(z[2], "completed")
       ELSE UNCHANGED <<st, att, due>>
    /\ UNCHANGED <<catalog, workers, deriver, signals, gen, faults>>

----------------------------------------------------------------------------
WorkerFair(w) ==
    \/ Take(w) \/ Chain(w) \/ ParkSignal(w) \/ ParkTimer(w)
    \/ Check(w) \/ WorkCommit(w) \/ Settle(w) \/ Notify(w)

DeriverFair == DWake \/ DRead \/ (\E k \in Keys : DInsert(k)) \/ DDone \/ DNotify

Next ==
    \/ \E k \in Keys : Request(k) \/ Withdraw(k)
    \/ DeriverFair \/ DIdle
    \/ \E w \in Workers :
          \/ WorkerFair(w) \/ ParkSpurious(w)
          \/ \E o \in {"err", "timeout", "snooze", "cancel"} : WorkFault(w, o)
    \/ \E s \in Slots : Due(s) \/ CancelQueued(s)
    \/ Restart
    \/ \E z \in zombies : ZombieSettle(z)

(***************************************************************************)
(* Fairness: every step of the two loops that the implementation takes     *)
(* without an outside cause, and the passage of time.  Not fair: requests, *)
(* faults, restarts, the idle pass, spurious wakes, zombies.               *)
(***************************************************************************)
Fairness ==
    /\ WF_vars(DeriverFair)
    /\ \A w \in Workers : WF_vars(WorkerFair(w))
    /\ \A s \in Slots : WF_vars(Due(s))

Spec == Init /\ [][Next]_vars /\ Fairness

----------------------------------------------------------------------------
(* Safety.                                                                  *)

\* DESIGN 7.2: at most one active delivery per kind and arguments.
UniqueActive == \A k \in Keys : ~(st[<<k, 1>>] \in Active /\ st[<<k, 2>>] \in Active)

\* A delivery is `running` exactly while one worker of this generation
\* holds it: no orphan (I-1, I-4 aftermath), no delivery run twice at once.
RunningOwned ==
    /\ \A s \in Slots : st[s] = "running" <=> \E w \in Workers : Busy(w) /\ holds[w] = s
    /\ \A w1, w2 \in Workers : Busy(w1) /\ Busy(w2) /\ holds[w1] = holds[w2] => w1 = w2
    /\ \A w \in Workers : Busy(w) <=> holds[w] # NoSlot

\* DESIGN 7.2: at most MaxAttempts attempts per delivery.
AttemptBound ==
    \A s \in Slots : att[s] <= MaxAttempts /\ (st[s] = "running" => att[s] >= 1)

\* A delivery never applies more than the catalog asked for.
AppliedBounded == \A k \in Keys : applied[k] <= desired[k]

\* I-5 B and I-4 aftermath, as a state: work is wanted, no delivery of it
\* is active, and the deriver sleeps with nothing on the way to wake it.
NoLostDerive ==
    \A k \in Keys :
        Wanted(k) /\ ~ActiveKey(k) /\ dpc = "dwait"
            => derSig \/ \E w \in Workers : pc[w] = "notify"

\* I-5 A and C, as a state: a delivery waits for a worker, a worker sleeps,
\* and nothing is on the way to wake one.  "On the way": the work signal is
\* raised; a worker is between two deliveries and will look (seek, notify)
\* or is about to raise the signal (chain); the deriver is about to raise
\* it; a sleeping worker's deadline has passed; or, for a delivery that is
\* not yet due, a sleeping worker's deadline covers it.
WakeOnTheWay ==
    \/ workSig
    \/ \E w \in Workers : pc[w] \in {"seek", "chain", "notify"}
    \/ dpc = "dnotify" \/ (dpc = "dins" /\ inserted)
    \/ \E w \in Workers : pc[w] = "park" /\ \E t \in armed[w] : due[t]

NoLostWake ==
    \A s \in Slots :
        st[s] \in FetchStates /\ (\E w \in Workers : pc[w] = "park")
            => \/ WakeOnTheWay
               \/ ~due[s] /\ \E w \in Workers : pc[w] = "park" /\ s \in armed[w]

----------------------------------------------------------------------------
(* The state table, as a property of every step of every slot.              *)

Allowed ==
    {<<"none", "available">>, <<"completed", "available">>,              \* E1
     <<"discarded", "available">>, <<"cancelled", "available">>,
     <<"available", "running">>, <<"retryable", "running">>,             \* E2
     <<"running", "completed">>,                                         \* E3, E12
     <<"running", "retryable">>, <<"running", "available">>,             \* E4, E6, E8
     <<"running", "discarded">>,                                         \* E5, E8
     <<"running", "scheduled">>,                                         \* E6
     <<"running", "cancelled">>, <<"available", "cancelled">>,           \* E7
     <<"scheduled", "cancelled">>, <<"retryable", "cancelled">>}
    \cup {<<x, "none">> : x \in States}                                  \* E9, E10
    \cup (IF FetchScheduledWhenDue THEN {<<"scheduled", "running">>} ELSE {})   \* amendment 001

Conforms ==
    \A s \in Slots :
        /\ st'[s] = st[s] \/ <<st[s], st'[s]>> \in Allowed
        \* E2: only when due; the attempt is counted.
        /\ st[s] # "running" /\ st'[s] = "running" => due[s] /\ att'[s] = att[s] + 1
        \* E5 against E4: discarded on the last attempt and only then.
        /\ st[s] = "running" /\ st'[s] = "discarded" => att[s] = MaxAttempts
        /\ st[s] = "running" /\ st'[s] = "retryable" => att[s] < MaxAttempts
        \* E6: a snooze spends no attempt.
        /\ st[s] = "running" /\ st'[s] = "scheduled" => att'[s] = att[s] - 1
        \* E8: the cell lists available, retryable and discarded (amendment 490).
        /\ \A w \in Workers :
               holds[w] = s /\ pc[w] = "settle" /\ out[w] = "timeout" /\ st'[s] # st[s]
                   => st'[s] \in {"available", "retryable", "discarded", "none"}

TableConformance == [][Conforms]_vars

----------------------------------------------------------------------------
(* Liveness, with the idle pass removed (I-5): no fairness on DIdle.        *)

\* Wanted work is applied (or withdrawn).  Stronger than "started".
EventuallyApplied == \A k \in Keys : Wanted(k) ~> ~Wanted(k)

\* No delivery stays active for ever: I-1 (a `running` that has no exit),
\* I-4 aftermath (an orphan), a state the table gives no way out of.
LedgerDrains == \A s \in Slots : (st[s] \in Active) ~> (st[s] \notin Active)

=============================================================================
