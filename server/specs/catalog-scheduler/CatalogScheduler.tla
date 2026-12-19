------------------------------ MODULE CatalogScheduler ------------------------------
(* The deriver's wait/wake loop: machine `catalog-scheduler`                   *)
(* (migration/design/machines/catalog-scheduler.md), with what it needs of    *)
(* DESIGN 6.1 (commit signal), 6.5 (Signal, DeriverIdle), 7.2 (ledger         *)
(* uniqueness), 7.3 (deriver and wakes), 7.4 (dispatcher) and 8.1 to 8.3      *)
(* (run generation).  Aimed at incident I-5.                                  *)
(*                                                                            *)
(* One action is one atomic step of the implementation: one View, one writer  *)
(* transaction, one cell.Do, one Signal.Wait that returns.                    *)
EXTENDS Naturals, FiniteSets

CONSTANTS
    Units,          \* registered derivers, each with one unit of work (a scan, a stage, a receipt)
    MaxReq,         \* requests in all (writer commits that want a unit done)
    MaxErrors,      \* failed passes (E4)
    MaxFaults,      \* handlers that end without a commit (error, deadline)
    MaxRestarts,    \* new generations after a stop or a crash
    MaxOther,       \* wakes nothing here explains (DESIGN 7.3 (c), a commit of another table)
    RepairWake,     \* "never": table, E2 (the repair commit does not wake); "always": DESIGN 6.1 as written
    PassErrorRetry  \* FALSE: table, deriving x E4 as written; TRUE: a failed pass bounds the next wait (amendment)

ASSUME /\ RepairWake \in {"never", "always"}
       /\ PassErrorRetry \in BOOLEAN

VARIABLES
    req,       \* catalog: desired generation of a unit
    app,       \* catalog: applied generation
    late,      \* catalog and clock: the unit's not_before / retry_after is still in the future
    led,       \* ledger (7.2): "none", "available", and "taken", "read", "done" (all three `running`)
    wgen,      \* the handler's read: the generation it works for
    pc,        \* the deriver: "not_started", "ensure", "read", "park" (deriving), "waiting", "stopped"
    sig,       \* the deriver's wait.Signal: one latch
    toread,    \* pass: registered derivers not yet asked
    dins,      \* pass: due deliveries the reads returned
    darm,      \* units whose due instant the reads returned: the deadline of the wait
    dretry,    \* the wait is bounded by the retry of a failed pass (PassErrorRetry)
    nreq, errs, faults, restarts, others

catVars == <<req, app, late>>
dVars   == <<pc, toread, dins, darm, dretry>>
cnt     == <<nreq, errs, faults, restarts, others>>
vars    == <<req, app, late, led, wgen, pc, sig, toread, dins, darm, dretry,
             nreq, errs, faults, restarts, others>>

Wanted(u)   == req[u] > app[u]
Active(u)   == led[u] # "none"
\* Work the deriver owes a delivery: wanted, due, and no active delivery.
Runnable(u) == Wanted(u) /\ ~late[u] /\ ~Active(u)

State == CASE pc = "not_started" -> "not_started"
           [] pc \in {"ensure", "read", "park"} -> "deriving"
           [] pc = "waiting" -> "waiting"
           [] OTHER -> "stopped"

-----------------------------------------------------------------------------
(* The signal.  Notify sets the latch whether or not the deriver waits        *)
(* (not_started x E2, deriving x E2, E6: "signal stays buffered").            *)
Raise == sig' = TRUE                                                 \* G2 the signal is a latch
CommitSignal == Raise                                                \* G1 commit wake (6.1, 7.3 (a))
SettleSignal == Raise                                                \* G4 settle wake (7.3 (b))

Init ==
    /\ req = [u \in Units |-> 0] /\ app = [u \in Units |-> 0] /\ late = [u \in Units |-> FALSE]
    /\ led = [u \in Units |-> "none"] /\ wgen = [u \in Units |-> 0]
    /\ pc = "not_started" /\ sig = FALSE
    /\ toread = {} /\ dins = {} /\ darm = {} /\ dretry = FALSE
    /\ nreq = 0 /\ errs = 0 /\ faults = 0 /\ restarts = 0 /\ others = 0

-----------------------------------------------------------------------------
(* The environment of the deriver.                                            *)

\* A writer transaction wants a unit done (an upload, a scan request, a stage
\* retry), due now or deferred (not_before, retry_after).  E2.
Request(u, deferred) ==
    /\ nreq < MaxReq
    /\ req' = [req EXCEPT ![u] = @ + 1] /\ late' = [late EXCEPT ![u] = deferred]
    /\ nreq' = nreq + 1
    /\ CommitSignal
    /\ UNCHANGED <<app, led, wgen, dVars, errs, faults, restarts, others>>

\* The instant of deferred work arrives.  Nothing commits.  I-5 C.
Due(u) ==
    /\ late[u] /\ late' = [late EXCEPT ![u] = FALSE]
    /\ UNCHANGED <<req, app, led, wgen, sig, dVars, cnt>>

\* DESIGN 7.3 (c) and every commit that changes nothing derivable.  E2.
OtherWake ==
    /\ others < MaxOther /\ others' = others + 1
    /\ Raise
    /\ UNCHANGED <<catVars, led, wgen, dVars, nreq, errs, faults, restarts>>

\* The dispatcher's workers run while the generation does (8.3).
Running == pc # "stopped"

\* A worker takes the delivery: one cell.Do (queue-job E2).  What wakes the
\* worker is amendment 002; here a delivery that is available is taken.
Take(u) ==
    /\ Running /\ led[u] = "available" /\ led' = [led EXCEPT ![u] = "taken"]
    /\ UNCHANGED <<catVars, wgen, sig, dVars, cnt>>

\* The handler's first View: nothing wanted any more, it returns at once (queue-job E12).
HRead(u) ==
    /\ Running /\ led[u] = "taken"
    /\ IF Wanted(u) THEN led' = [led EXCEPT ![u] = "read"] /\ wgen' = [wgen EXCEPT ![u] = req[u]]
                    ELSE led' = [led EXCEPT ![u] = "done"] /\ UNCHANGED wgen
    /\ UNCHANGED <<catVars, sig, dVars, cnt>>

\* The handler's writer transaction, with its commit signal.  E2.
HCommit(u) ==
    /\ Running /\ led[u] = "read"
    /\ app' = [app EXCEPT ![u] = wgen[u]]
    /\ led' = [led EXCEPT ![u] = "done"]
    /\ CommitSignal
    /\ UNCHANGED <<req, late, wgen, dVars, cnt>>

\* The handler returns an error or its deadline passes: no commit.
HFail(u) ==
    /\ Running /\ led[u] \in {"taken", "read"} /\ faults < MaxFaults
    /\ led' = [led EXCEPT ![u] = "done"] /\ faults' = faults + 1
    /\ UNCHANGED <<catVars, wgen, sig, dVars, nreq, errs, restarts, others>>

\* The dispatcher records the outcome (one cell.Do) and raises the deriver's
\* signal: E6.  The order of the two is amendment 003; here they are one step.
Settle(u) ==
    /\ Running /\ led[u] = "done"
    /\ led' = [led EXCEPT ![u] = "none"] /\ wgen' = [wgen EXCEPT ![u] = 0]
    /\ SettleSignal
    /\ UNCHANGED <<catVars, dVars, cnt>>

-----------------------------------------------------------------------------
(* The deriver.                                                               *)

BeginPass == pc' = "ensure" /\ toread' = Units /\ dins' = {} /\ darm' = {} /\ dretry' = FALSE

\* E1: a generation's deriver starts with a pass (7.2: "derives everything again, at once").
Start ==
    /\ pc = "not_started"
    /\ BeginPass                                                     \* G6 a generation starts with a pass
    /\ UNCHANGED <<catVars, led, wgen, sig, cnt>>

\* waiting x E2, E6: Signal.Wait returns because the signal is raised; that consumes it.
DWake ==
    /\ pc = "waiting" /\ sig
    /\ sig' = FALSE /\ BeginPass
    /\ UNCHANGED <<catVars, led, wgen, cnt>>

\* waiting x E3: Signal.Wait returns at its deadline: the earliest due instant
\* a read returned has arrived, or the retry of a failed pass.  A Wait that
\* finds the signal raised returns for the signal (were the deadline to win,
\* the signal would stay and end the next wait at once: one more pass).
DTimer ==
    /\ pc = "waiting" /\ ~sig /\ (dretry \/ \E u \in darm : ~late[u])
    /\ BeginPass
    /\ UNCHANGED <<catVars, led, wgen, sig, cnt>>

\* waiting x E3: the deadline is DeriverIdle.  Not fair: recovery only.
DIdle ==
    /\ pc = "waiting" /\ ~sig
    /\ BeginPass
    /\ UNCHANGED <<catVars, led, wgen, sig, cnt>>

\* The pass's repair: one writer transaction (ocr-projection-pass E1; amendment 005).
DEnsure ==
    /\ pc = "ensure" /\ pc' = "read"
    /\ sig' = (sig \/ RepairWake = "always")
    /\ UNCHANGED <<catVars, led, wgen, toread, dins, darm, dretry, cnt>>

\* One registered deriver: one View.  Due work, or its due instant.
DRead(u) ==
    /\ pc = "read" /\ u \in toread
    /\ toread' = toread \ {u}
    /\ dins' = IF Wanted(u) /\ ~late[u] THEN dins \cup {u} ELSE dins
    /\ darm' = IF Wanted(u) /\ late[u] THEN darm \cup {u} ELSE darm    \* G5 the wait ends at the earliest due instant
    /\ UNCHANGED <<catVars, led, wgen, pc, sig, dretry, cnt>>

\* One cell.Do: insert; a delivery equal to an active one is a no-op (7.2).
DInsert ==
    /\ pc = "read"
    /\ toread = {}                                                   \* G7 a pass asks every registered deriver
    /\ led' = [u \in Units |-> IF u \in dins /\ led[u] = "none" THEN "available" ELSE led[u]]
    /\ dins' = {} /\ toread' = {} /\ pc' = "park"
    /\ UNCHANGED <<catVars, wgen, sig, darm, dretry, cnt>>

\* The pass is over: Signal.Wait begins.  A signal raised during the pass is still there.
DPark ==
    /\ pc = "park" /\ pc' = "waiting"
    /\ UNCHANGED sig                                                 \* G3 only the wake consumes the signal
    /\ UNCHANGED <<catVars, led, wgen, toread, dins, darm, dretry, cnt>>

\* deriving x E4: the repair is withdrawn (WriteBackground) or a View gets no
\* connection (ReadSnapshot).  Nothing is inserted.  What the reads of this
\* pass returned as due instants is kept.
DError ==
    /\ pc \in {"ensure", "read"} /\ errs < MaxErrors
    /\ errs' = errs + 1
    /\ pc' = "waiting" /\ toread' = {} /\ dins' = {}
    /\ dretry' = PassErrorRetry
    /\ UNCHANGED <<catVars, led, wgen, sig, darm, nreq, faults, restarts, others>>

\* E5: the generation ends (shutdown, restore, crash).
Stop ==
    /\ pc # "stopped" /\ pc' = "stopped"
    /\ toread' = {} /\ dins' = {} /\ darm' = {} /\ dretry' = FALSE
    /\ UNCHANGED <<catVars, led, wgen, sig, cnt>>

\* A new generation: a new deriver, a new signal, an empty ledger (7.2, 8.1).
\* A handler that outlived its generation can commit nothing (6.1, fence).
Restart ==
    /\ pc = "stopped" /\ restarts < MaxRestarts
    /\ restarts' = restarts + 1
    /\ pc' = "not_started" /\ sig' = FALSE
    /\ led' = [u \in Units |-> "none"] /\ wgen' = [u \in Units |-> 0]
    /\ toread' = {} /\ dins' = {} /\ darm' = {} /\ dretry' = FALSE
    /\ UNCHANGED <<catVars, nreq, errs, faults, others>>

Next ==
    \/ \E u \in Units : \E d \in BOOLEAN : Request(u, d)
    \/ \E u \in Units : Due(u)
    \/ OtherWake
    \/ \E u \in Units : Take(u) \/ HRead(u) \/ HCommit(u) \/ HFail(u) \/ Settle(u)
    \/ Start \/ DWake \/ DTimer \/ DIdle \/ DEnsure \/ DInsert \/ DPark \/ DError
    \/ \E u \in Units : DRead(u)
    \/ Stop \/ Restart

\* Weak fairness of the deriver's own steps, the workers' steps and the
\* clock.  None for requests, the idle pass, errors, faults, stops, restarts.
Fairness ==
    /\ WF_vars(Start) /\ WF_vars(DWake) /\ WF_vars(DTimer)
    /\ WF_vars(DEnsure) /\ WF_vars(DInsert) /\ WF_vars(DPark)
    /\ \A u \in Units : /\ WF_vars(DRead(u)) /\ WF_vars(Due(u))
                        /\ WF_vars(Take(u)) /\ WF_vars(HRead(u))
                        /\ WF_vars(HCommit(u)) /\ WF_vars(Settle(u))

Spec == Init /\ [][Next]_vars /\ Fairness

-----------------------------------------------------------------------------
(* Checks.                                                                    *)

TypeOK ==
    /\ req \in [Units -> 0..MaxReq] /\ app \in [Units -> 0..MaxReq] /\ late \in [Units -> BOOLEAN]
    /\ led \in [Units -> {"none", "available", "taken", "read", "done"}]
    /\ wgen \in [Units -> 0..MaxReq]
    /\ pc \in {"not_started", "ensure", "read", "park", "waiting", "stopped"}
    /\ sig \in BOOLEAN /\ dretry \in BOOLEAN
    /\ toread \subseteq Units /\ dins \subseteq Units /\ darm \subseteq Units
    /\ nreq \in 0..MaxReq /\ errs \in 0..MaxErrors /\ faults \in 0..MaxFaults
    /\ restarts \in 0..MaxRestarts /\ others \in 0..MaxOther

AppliedBounded == \A u \in Units : app[u] <= req[u]

\* The pass's working sets exist only inside a pass.
PassLocal == /\ pc \notin {"ensure", "read"} => toread = {}
             /\ pc # "read" => dins = {}

\* I-5: never runnable work with the deriver asleep and no wake on the way
\* but the idle pass: no raised signal, no deadline that has arrived.
WakeOnTheWay == sig \/ dretry \/ \E v \in darm : ~late[v]
NoLostWake == pc = "waiting" => \A u \in Units : Runnable(u) => WakeOnTheWay

\* The same in the states of I-5 A: another unit has its delivery (J1 was
\* inserted and served), this one has not.  Implied by NoLostWake; it is the
\* check of the incident configuration, so that the counterexample has both.
NoLostWakeBesideWork ==
    (pc = "waiting" /\ \E v \in Units : Active(v)) => \A u \in Units : Runnable(u) => WakeOnTheWay

\* Every step is a cell.  "stopped -> not_started" is the next generation's machine.
Cells == {<<"not_started", "deriving">>, <<"not_started", "stopped">>,
          <<"deriving", "waiting">>, <<"deriving", "stopped">>,
          <<"waiting", "deriving">>, <<"waiting", "stopped">>,
          <<"stopped", "not_started">>}
TableConformance ==
    [][/\ State' # State => <<State, State'>> \in Cells
       /\ \A u \in Units : req'[u] >= req[u] /\ app'[u] >= app[u]
       /\ \A u \in Units : (led[u] = "none" /\ led'[u] # "none") => (State = "deriving" /\ led'[u] = "available")]_vars

\* not_started x E2, deriving x E2, E3, E6: a signal is consumed only by the
\* wait it ends (or goes with its generation).
SignalKept ==
    [][(sig /\ ~sig') => (pc = "waiting" /\ pc' = "ensure") \/ pc' = "not_started"]_vars

\* I-5, the property of incidents.md: with the periodic pass removed (DIdle
\* has no fairness) every runnable unit gets its delivery.
EventuallyDerived ==
    \A u \in Units : Runnable(u) ~> (~Runnable(u) \/ pc = "stopped")

\* In the end everything requested is applied, or the generation is stopped.
EventuallyApplied == <>[](pc = "stopped" \/ \A u \in Units : ~Wanted(u))

\* Amendment 005: the deriver comes to rest.  After the last outside event it
\* is woken by its signal finitely often.
DeriverRests == <>[][~(pc = "waiting" /\ sig /\ pc' = "ensure")]_vars
=============================================================================
