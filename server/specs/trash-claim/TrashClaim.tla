----------------------------- MODULE TrashClaim -----------------------------
\* The machine `trash-claim` (migration/design/machines/trash-claim.md):
\* `ops.Claims` of `internal/trash`, a key set in memory behind one cell
\* (DESIGN 6.4, 6.6 #4), with the trash actions that take, ask and release
\* its keys (the input's "Which action claims what").
\*
\* One action of this module is one `cell.Do` (one lock acquisition) or one
\* crash point.  A trash action is a program: a list of K1 claim calls, K3
\* holds queries and batch releases; what it does to files and to the
\* catalog between two calls is the business of the neighbouring models and
\* is not here.
\*
\* Cites: T: = legacy server/internal/storage/trash/ ; K1..K5 = the events
\* of the table.
EXTENDS Naturals, Sequences, FiniteSets, TLC

CONSTANTS
    Prog,        \* [actor -> program]: the trash actions of one configuration
    MaxRuns,     \* how often one actor may run its program
    MaxCancel,   \* K5: requests whose context is cancelled
    MaxAgain,    \* K2 on a closure that has run already (second calls)
    MaxCrash,    \* K4: the process ends
    MaxRestart,  \* the generation ends and the next one runs in the same process (DESIGN 8.1)
    Scope,       \* "generation": DESIGN 2 as written, a new ops.Claims per generation; "process": one for the process
    Join         \* TRUE: a generation ends only when no trash action runs; FALSE: DESIGN 8.3 as written

VARIABLES
    held,   \* [generation -> set of keys]: the `held` set of each ops.Claims that was made
    gen,    \* the generation that serves now
    pc,     \* [actor -> "idle" | "run" | "unwind"]
    ix,     \* [actor -> index of the next call of its program]
    own,    \* [actor -> sequence of release closures: the keys the call took, and whether it has not run yet]
    ag,     \* [actor -> the generation whose ops.Claims its closures are bound to]
    adopt,  \* [actor -> keys a K3 query answered "free" and the action then acts on]
    runs,   \* [actor -> programs started]
    n       \* counters of the bounded events

vars == <<held, gen, pc, ix, own, ag, adopt, runs, n>>

\* ---------------------------------------------------------------- programs
C(ks, mode) == [op |-> "claim", keys |-> ks, mode |-> mode]   \* K1; mode: the caller's answer to a refusal
H(k)        == [op |-> "holds", keys |-> <<k>>, mode |-> "-"]  \* K3
R           == [op |-> "release", keys |-> <<>>, mode |-> "-"] \* K2 on every closure taken so far (a batch ends)

\* Delete: the Assets, then entry and trash record of every move (T:delete.go:71-75, :124-128).
Delete1 == <<C(<<"asset:1">>, "refuse"), C(<<"entry:1", "trash:1">>, "refuse")>>
\* Restore: the Assets, entry and trash record, then one target per chosen name;
\* a name another Restore reserved is passed over (T:restore.go:69-110).
Restore(i) == <<C(<<"asset:" \o i>>, "refuse"), C(<<"entry:" \o i, "trash:" \o i>>, "refuse"),
                C(<<"target:p">>, "skip"), C(<<"target:q">>, "skip")>>
\* Delete permanently: the Assets, then claimEntries one entry at a time, refusing (T:purge.go:107-131).
Purge12 == <<C(<<"asset:1">>, "refuse"), C(<<"entry:1", "trash:1">>, "refuse"),
             C(<<"entry:2", "trash:2">>, "refuse")>>
\* Expiry: claimEntries with skipHeld, a release per batch (T:purge.go:74-84, T:service.go:190-218).
Expiry12 == <<C(<<"entry:1", "trash:1">>, "skip"), R, C(<<"entry:2", "trash:2">>, "skip"), R>>
\* Empty trash: claimEntries refusing, one batch, listed in the other order (T:purge.go:316-321).
Empty21 == <<C(<<"entry:2", "trash:2">>, "refuse"), C(<<"entry:1", "trash:1">>, "refuse"), R>>
Empty12 == <<C(<<"entry:1", "trash:1">>, "refuse"), C(<<"entry:2", "trash:2">>, "refuse"), R>>
\* Recovery of a journal: a conflict is errInFlight and the journal is skipped (T:recover.go:77-94).
Recover1 == <<C(<<"asset:1">>, "refuse"), C(<<"entry:1", "trash:1">>, "refuse")>>
\* Rebuild as written: claims the Repository's rebuild, asks for each record's trash id (T:rebuild.go:52, :121).
RebuildAsks == <<C(<<"rebuild:R">>, "refuse"), H("trash:1"), H("trash:2")>>
\* Rebuild with amendment 018's remedy: it takes the trash id instead of asking.
RebuildTakes == <<C(<<"rebuild:R">>, "refuse"), C(<<"trash:1">>, "skip"), C(<<"trash:2">>, "skip")>>
\* A call that names one key twice ("keys duplicated inside one call are taken once").
Twice1 == <<C(<<"asset:1", "asset:1">>, "refuse"), C(<<"entry:1", "trash:1", "entry:1">>, "refuse")>>

P_user     == "delete" :> Delete1 @@ "restore" :> Restore("1") @@ "expiry" :> Expiry12
P_purges   == "purge" :> Purge12 @@ "empty" :> Empty21 @@ "expiry" :> Expiry12
P_restores == "restoreA" :> Restore("1") @@ "restoreB" :> Restore("2")
P_recover  == "delete" :> Delete1 @@ "recovery" :> Recover1
P_rebuild  == "rebuild" :> RebuildTakes @@ "restore" :> Restore("1") @@ "rebuild2" :> RebuildTakes
P_asks     == "rebuild" :> RebuildAsks @@ "restore" :> Restore("1")
P_twice    == "twice" :> Twice1 @@ "delete" :> Delete1 @@ "expiry" :> Expiry12
P_cross    == "emptyA" :> Empty12 @@ "emptyB" :> Empty21

\* ------------------------------------------------------------ definitions
Actors == DOMAIN Prog
Range(s) == {s[i] : i \in DOMAIN s}
Keys == UNION {UNION {Range(Prog[a][i].keys) : i \in DOMAIN Prog[a]} : a \in Actors}
Gens == 0..MaxRestart

Map(a) == IF Scope = "process" THEN 0 ELSE ag[a]        \* the ops.Claims the actor was given
Op(a)  == Prog[a][ix[a]]
AtOp(a, op) == pc[a] = "run" /\ ix[a] \in DOMAIN Prog[a] /\ Op(a).op = op
Live(a) == {i \in DOMAIN own[a] : own[a][i].live}       \* closures that have not run
Owners(m, k) == {<<a, i>> \in Actors \X (1..8) :
                    i \in Live(a) /\ Map(a) = m /\ k \in own[a][i].keys}

\* The actor's next call, or its return (the deferred releases) after the last one.
Go(a, i) == /\ ix' = [ix EXCEPT ![a] = i]
            /\ pc' = [pc EXCEPT ![a] = IF i \in DOMAIN Prog[a] THEN "run" ELSE "unwind"]

Init ==
    /\ held = [g \in Gens |-> {}]
    /\ gen = 0
    /\ pc = [a \in Actors |-> "idle"]
    /\ ix = [a \in Actors |-> 1]
    /\ own = [a \in Actors |-> <<>>]
    /\ ag = [a \in Actors |-> 0]
    /\ adopt = [a \in Actors |-> {}]
    /\ runs = [a \in Actors |-> 0]
    /\ n = [cancel |-> 0, again |-> 0, crash |-> 0]

\* A request, a pass of the hourly loop or the startup recovery begins.
Start(a) ==
    /\ pc[a] = "idle"
    /\ runs[a] < MaxRuns
    /\ runs' = [runs EXCEPT ![a] = @ + 1]
    /\ ag' = [ag EXCEPT ![a] = gen]
    /\ own' = [own EXCEPT ![a] = <<>>]
    /\ adopt' = [adopt EXCEPT ![a] = {}]
    /\ Go(a, 1)
    /\ UNCHANGED <<held, gen, n>>

\* K1 claim: one cell.Do.  free x K1 -> held; held x K1 refused, at once.
Claim(a) ==
    /\ AtOp(a, "claim")
    /\ TRUE                                                               \* G3 a claim never waits (INV-32, DESIGN 6.6 #4)
    /\ LET m == Map(a)
           ks == Range(Op(a).keys)       \* a key named twice is taken once (T:claims.go:43-47)
       IN IF ks \cap held[m] = {}                                         \* G1 every key free (T:claims.go:34-37)
          THEN /\ held' = [held EXCEPT ![m] = @ \cup ks]
               /\ own' = [own EXCEPT ![a] = Append(@, [keys |-> ks, live |-> TRUE])]
               /\ Go(a, ix[a] + 1)
          ELSE /\ held' = held                                            \* G2 a refused call takes nothing
               /\ own' = own
               /\ IF Op(a).mode = "skip"
                  THEN Go(a, ix[a] + 1)              \* expiry, a Restore's next name: passed over
                  ELSE /\ pc' = [pc EXCEPT ![a] = "unwind"]   \* busy: the action returns
                       /\ ix' = ix
    /\ UNCHANGED <<gen, ag, adopt, runs, n>>

\* K3 holds_query: one cell.Do.  The answer is the map at that instant.
Ask(a) ==
    /\ AtOp(a, "holds")
    /\ LET k == Op(a).keys[1]
       IN adopt' = [adopt EXCEPT ![a] = IF k \in held[Map(a)] THEN @ ELSE @ \cup {k}]
    /\ Go(a, ix[a] + 1)
    /\ UNCHANGED <<held, gen, own, ag, runs, n>>

\* K2 release: the closure `i` of actor `a` is called; one cell.Do.
Call(a, i) ==
    /\ held' = IF own[a][i].live                                          \* G4 once: a second call is a no-op
               THEN [held EXCEPT ![Map(a)] = @ \ own[a][i].keys]          \* G7 only the keys this claim took
               ELSE held
    /\ own' = [own EXCEPT ![a][i].live = FALSE]

\* A batch ends: every closure taken so far is called, one at a time.
RelStep(a) ==
    /\ AtOp(a, "release")
    /\ IF Live(a) = {}
       THEN /\ Go(a, ix[a] + 1)
            /\ UNCHANGED <<held, own>>
       ELSE \E i \in Live(a) :
               /\ Call(a, i)
               /\ IF Live(a) = {i} THEN Go(a, ix[a] + 1) ELSE UNCHANGED <<pc, ix>>
    /\ UNCHANGED <<gen, ag, adopt, runs, n>>

\* The action returns: its deferred releases run, in any order.
Unwind(a) ==
    /\ pc[a] = "unwind"
    /\ \E i \in Live(a) : Call(a, i)
    /\ UNCHANGED <<gen, pc, ix, ag, adopt, runs, n>>

Return(a) ==
    /\ pc[a] = "unwind"
    /\ Live(a) = {}
    /\ pc' = [pc EXCEPT ![a] = "idle"]
    /\ own' = [own EXCEPT ![a] = <<>>]
    /\ adopt' = [adopt EXCEPT ![a] = {}]
    /\ UNCHANGED <<held, gen, ix, ag, runs, n>>

\* K2 on a closure that has run: free x K2 -> free.
Again(a) ==
    /\ pc[a] # "idle"
    /\ n.again < MaxAgain
    /\ \E i \in DOMAIN own[a] : ~own[a][i].live /\ Call(a, i)
    /\ n' = [n EXCEPT !.again = @ + 1]
    /\ UNCHANGED <<gen, pc, ix, ag, adopt, runs>>

\* K5 context_cancel: the action stops where it is and returns.
Cancel(a) ==
    /\ pc[a] = "run"
    /\ n.cancel < MaxCancel
    /\ pc' = [pc EXCEPT ![a] = "unwind"]                                  \* G5 the deferred releases run
    /\ n' = [n EXCEPT !.cancel = @ + 1]
    /\ UNCHANGED <<held, gen, ix, own, ag, adopt, runs>>

\* K4 restart_or_crash: the process ends, with every goroutine in it.
Crash ==
    /\ n.crash < MaxCrash
    /\ held' = [g \in Gens |-> {}]                                        \* G6 the map is memory: nothing is kept
    /\ pc' = [a \in Actors |-> "idle"]
    /\ own' = [a \in Actors |-> <<>>]
    /\ adopt' = [a \in Actors |-> {}]
    /\ n' = [n EXCEPT !.crash = @ + 1]
    /\ UNCHANGED <<gen, ix, ag, runs>>

\* The generation ends and the next one starts in the same process (DESIGN 8.1,
\* 8.3).  "Nothing survives a generation in memory" (DESIGN 2): the next
\* generation has an ops.Claims of its own.  A trash action that has not
\* returned within `Shutdown` is abandoned and runs on.
Restart ==
    /\ gen < MaxRestart
    /\ Join => \A a \in Actors : pc[a] = "idle"
    /\ gen' = gen + 1
    /\ UNCHANGED <<held, pc, ix, own, ag, adopt, runs, n>>

Step(a) == Claim(a) \/ Ask(a) \/ RelStep(a) \/ Unwind(a) \/ Return(a)

Next ==
    \/ \E a \in Actors : Start(a) \/ Step(a) \/ Again(a) \/ Cancel(a)
    \/ Crash
    \/ Restart

Spec == Init /\ [][Next]_vars
LiveSpec == Spec /\ \A a \in Actors : WF_vars(Step(a))

\* -------------------------------------------------------------- properties
TypeOK ==
    /\ held \in [Gens -> SUBSET Keys]
    /\ gen \in Gens
    /\ pc \in [Actors -> {"idle", "run", "unwind"}]
    /\ \A a \in Actors :
        /\ ix[a] \in 1..(Len(Prog[a]) + 1)
        /\ ag[a] \in Gens
        /\ adopt[a] \subseteq Keys
        /\ runs[a] \in 0..MaxRuns
        /\ Len(own[a]) <= 8
        /\ \A i \in DOMAIN own[a] : own[a][i].keys \subseteq Keys /\ own[a][i].live \in BOOLEAN

\* The exclusion the claim is for (INV-32; DESIGN 6.7 "one trash action"):
\* no key is owned by two calls that have not released it.
Exclusion ==
    \A a, b \in Actors : \A i \in Live(a), j \in Live(b) :
        <<a, i>> # <<b, j>> => own[a][i].keys \cap own[b][j].keys = {}

\* The map is exactly what the unreleased calls took: no key without an
\* owner (it would be refused for ever) and no owner without its key.
HeldIsOwned ==
    \A m \in Gens : held[m] = UNION {own[a][i].keys : <<a, i>> \in
                        {p \in Actors \X (1..8) : p[2] \in Live(p[1]) /\ Map(p[1]) = m}}

\* held x K2, held x K5: an action that has returned holds nothing.
IdleOwnsNothing == \A a \in Actors : pc[a] = "idle" => own[a] = <<>>

\* INV-32: nothing waits on a claim.  A claim call always answers.
NeverWaits == \A a \in Actors : AtOp(a, "claim") => ENABLED Claim(a)

\* What a K3 answer is used for (trash-record-on-disk F12: "whose trash_id no
\* running action claims"): the key the rebuild acts on is nobody's.
AdoptExclusive ==
    \A a \in Actors : \A k \in adopt[a] :
        \A b \in Actors \ {a} : \A j \in Live(b) : k \notin own[b][j].keys

\* The table, cell by cell, per key and map: free -> held is one call's take;
\* a held key keeps its owner until it is free again (held x K1 refused).
Conformance ==
    [][\A m \in Gens : \A k \in Keys :
          /\ (k \notin held[m] /\ k \in held'[m]) => Cardinality(Owners(m, k)') = 1
          /\ (k \in held[m] /\ k \in held'[m]) => Owners(m, k)' = Owners(m, k)
          /\ (k \in held[m] /\ k \notin held'[m]) => Owners(m, k)' = {}]_vars

\* Liveness: every action returns, and every key is free again.
Ends == \A a \in Actors : (pc[a] # "idle") ~> (pc[a] = "idle")
Frees == \A m \in Gens : \A k \in Keys : (k \in held[m]) ~> (k \notin held[m])
=============================================================================
