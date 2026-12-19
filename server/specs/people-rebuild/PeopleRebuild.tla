--------------------------- MODULE PeopleRebuild ---------------------------
(* The machine `people-rebuild` (migration/design/machines/people-rebuild.md): one call of
   POST /api/v1/people/rebuild as the steps its table names (load, reset, recognize per sub-scope and per
   face, refresh per affected cluster), its fence (DESIGN 6.6), two calls, the applies of face results and
   the user corrections that run beside it, errors, deadlines, crash and restart.
   `specs/repository-access-barrier/` has the rebuild as its first and last transaction and proves the lock
   order; this model has what it left out.  One action is one atomic step.
   README.md maps the actions to the cells of the table. *)
EXTENDS Naturals, FiniteSets

CONSTANTS
    Rebuilds,      \* calls of POST /api/v1/people/rebuild, all of one scope
    Applies,       \* deliveries that apply face results; each is named by the face it records (a subset of Faces)
    Users,         \* correction requests (move, remove, merge); each does one
    Faces,
    NClusters,     \* cluster ids are 1..NClusters
    Outside,       \* faces outside the scope of the rebuilds (another Repository, or another owner)
    SubB,          \* faces of sub-scope "b" (owner, embedding model); the others are of sub-scope "a"
    Home1, Home2,  \* the members of clusters 1 and 2 at the start
    InitManual,    \* those of them whose membership is a user's correction
    MaxCrash,
    Deadlines,     \* TRUE: a queued submission may be withdrawn (budget WriteForeground / WriteBackground)
    Errors,        \* TRUE: a read may fail and the caller may give up (table, event `error`)
    FenceFirst,    \* TRUE: the fence is set in a transaction of its own before the load (amendment 012);
                   \* FALSE: in the first transaction the table has, the reset
    ResetLoads,    \* TRUE: the reset transaction itself reads the sub-scopes and the prior assignments
                   \* (amendment 012, the other remedy); FALSE: the load reads them, as the table has it
    ClearOnFail,   \* TRUE: a rebuild that ends by `error` clears its fence (amendment 004); FALSE: as written
    KeyedClear,    \* TRUE: the fence names its rebuild and a clear removes only its own (amendment 013);
                   \* FALSE: a clear removes whatever fence there is
    HoldCell,      \* TRUE: the progress value of a call that failed under its fence stays in its state until
                   \* the clearing write has committed (amendment 013, the other remedy; the rebuild of
                   \* amendment 004's model, which counts as running while it resubmits); FALSE in the model
    StaleIsAbsent, \* what the apply treats as a stale fence, absent, and removes (amendment 004, proposal 1,
                   \* second half).  "no": nothing, the model.  "running": a fence of a rebuild other than the
                   \* one it saw running when it submitted, the proposal as worded (amendment 013).  "ended": a
                   \* fence of a rebuild it saw ended when it submitted (amendment 013, the safe wording)
    None

VARIABLES
    up,        \* startup has finished: the process serves
    cell,      \* the state of the table: the one progress value of ops.Rebuild
    holder,    \* the call that value belongs to
    pc,        \* where each call is
    scopes,    \* per call: the sub-scopes still to recognize (read by the load)
    pend,      \* per call: the pending faces of the sub-scope being recognized
    aff,       \* per call: the affected clusters still to refresh
    clean,     \* per call: the clearing write a failed call still owes
    apc,       \* where each apply is
    cap,       \* per apply: what it saw in the cell when it submitted (StaleIsAbsent "running": the rebuild
               \* running, or None; "ended": the rebuilds that have ended)
    upc,       \* where each correction is
    wq,        \* the writer: queued submissions (the order of service is left open)
    wrun,      \* the writer: the submitter of the open transaction
    mem,       \* catalog: per face, its membership
    fence,     \* catalog: the fence row; None or the rebuild that set it
    owesC,     \* ghost, per call: clusters that lost a member to its reset and were not refreshed since
    owesF,     \* ghost, per call: faces that lost their membership to its reset and had no turn since
    crashes

rvars == <<pc, scopes, pend, aff, clean>>
ovars == <<apc, cap, upc>>
vars == <<up, cell, holder, pc, scopes, pend, aff, clean, apc, cap, upc, wq, wrun, mem, fence, owesC, owesF,
          crashes>>

Procs == Rebuilds \cup Applies \cup Users
Clusters == 1..NClusters
InScope == Faces \ Outside
Sub(f) == IF f \in SubB THEN "b" ELSE "a"

Un == [k |-> "un", c |-> 0]
Auto(c) == [k |-> "auto", c |-> c]
Manual(c) == [k |-> "manual", c |-> c]

\* A cluster row exists exactly while it has a member: every transaction that takes the last member away
\* deletes the row (person-cluster, `emptied`; the reset's sweep; refresh "delete if empty").
Exists(m, c) == \E f \in Faces : m[f].c = c
MinFree(m) == CHOOSE c \in Clusters : ~Exists(m, c) /\ \A d \in Clusters : ~Exists(m, d) => c <= d
Pick(S) == CHOOSE x \in S : TRUE
NoCap == IF StaleIsAbsent = "ended" THEN {} ELSE None

Refreshed(o, S) == [x \in Rebuilds |-> o[x] \ S]
Prune(o, m) == [x \in Rebuilds |-> {c \in o[x] : Exists(m, c)}]

\* What the load reads: the sub-scopes of the candidates, the clusters of the prior assignments.
SubScopesNow == {Sub(f) : f \in {g \in InScope : mem[g].k # "absent"}}
PriorNow == {mem[f].c : f \in {g \in InScope : mem[g].c # 0}}         \* G5 the prior assignments are refreshed

ReadyPcs == {"fence", "reset", "face", "sweep", "refresh", "clear"}       \* about to submit a transaction
WaitPcs == {"fenceW", "resetW", "faceW", "sweepW", "refreshW", "clearW"}  \* waiting for the writer
ViewPcs == {"load", "scope", "final"}                                     \* about to read one snapshot
ActivePcs == ReadyPcs \cup WaitPcs \cup ViewPcs
ActiveStates == {"loading", "resetting", "recognizing", "refreshing"}

StateOf(p) ==
    CASE p \in {"fence", "fenceW", "load"} -> "loading"
      [] p \in {"reset", "resetW"} -> "resetting"
      [] p \in {"scope", "face", "faceW", "sweep", "sweepW"} -> "recognizing"
      [] OTHER -> "refreshing"

WaitOf(p) ==
    CASE p = "fence" -> "fenceW" [] p = "reset" -> "resetW" [] p = "face" -> "faceW"
      [] p = "sweep" -> "sweepW" [] p = "refresh" -> "refreshW" [] OTHER -> "clearW"

\* Between the commit of the transaction that sets the fence and the commit of the one that clears it.
FencedPcs ==
    IF FenceFirst THEN ActivePcs \ {"fence", "fenceW", "final"}
                  ELSE ActivePcs \ {"fence", "fenceW", "load", "reset", "resetW", "final"}

Init ==
    /\ up = TRUE /\ cell = "idle" /\ holder = None
    /\ pc = [b \in Rebuilds |-> "new"]
    /\ scopes = [b \in Rebuilds |-> {}] /\ pend = [b \in Rebuilds |-> {}] /\ aff = [b \in Rebuilds |-> {}]
    /\ clean = [b \in Rebuilds |-> "no"]
    /\ apc = [a \in Applies |-> "idle"] /\ cap = [a \in Applies |-> NoCap]
    /\ upc = [u \in Users |-> "idle"]
    /\ wq = {} /\ wrun = None
    /\ mem = [f \in Faces |->
                IF f \in Applies THEN [k |-> "absent", c |-> 0]
                ELSE IF f \in Home1 THEN (IF f \in InitManual THEN Manual(1) ELSE Auto(1))
                ELSE IF f \in Home2 THEN (IF f \in InitManual THEN Manual(2) ELSE Auto(2))
                ELSE Un]
    /\ fence = None
    /\ owesC = [b \in Rebuilds |-> {}] /\ owesF = [b \in Rebuilds |-> {}]
    /\ crashes = 0

----------------------------------------------------------------------------
(* The call: steps outside the writer *)

\* POST /api/v1/people/rebuild: one cell.Do decides and takes the state.
Start(b) ==
    /\ up /\ pc[b] = "new"
    /\ IF cell \in {"idle", "done", "failed"}                          \* G1 a start is refused while a rebuild runs
       THEN /\ cell' = "loading" /\ holder' = b
            /\ pc' = [pc EXCEPT ![b] = IF FenceFirst THEN "fence" ELSE "load"]
       ELSE /\ pc' = [pc EXCEPT ![b] = "refused"]
            /\ UNCHANGED <<cell, holder>>
    /\ UNCHANGED <<up, scopes, pend, aff, clean, ovars, wq, wrun, mem, fence, owesC, owesF, crashes>>

\* The call hands its next transaction to the writer and waits.
Submit(b) ==
    /\ up /\ pc[b] \in ReadyPcs
    /\ pc' = [pc EXCEPT ![b] = WaitOf(pc[b])]
    /\ wq' = wq \cup {b}
    /\ UNCHANGED <<up, cell, holder, scopes, pend, aff, clean, ovars, wrun, mem, fence, owesC, owesF, crashes>>

\* load-ok: one View reads the candidates (their sub-scopes) and the prior assignments (their clusters).
\* (With ResetLoads it reads the candidates for the answer's count only.)
Load(b) ==
    /\ up /\ pc[b] = "load"
    /\ scopes' = [scopes EXCEPT ![b] = IF ResetLoads THEN @ ELSE SubScopesNow]
    /\ aff' = [aff EXCEPT ![b] = IF ResetLoads THEN @ ELSE PriorNow]
    /\ cell' = "resetting"
    /\ pc' = [pc EXCEPT ![b] = "reset"]
    /\ UNCHANGED <<up, holder, pend, clean, ovars, wq, wrun, mem, fence, owesC, owesF, crashes>>

\* The loop over the sub-scopes: one View reads the pending faces of the next one; none left: scope-recognized
\* to refreshing.
ScopeStep(b) ==
    /\ up /\ pc[b] = "scope"
    /\ IF scopes[b] = {}
       THEN /\ cell' = "refreshing"
            /\ pc' = [pc EXCEPT ![b] = IF aff[b] = {} THEN "clear" ELSE "refresh"]
            /\ UNCHANGED <<scopes, pend>>
       ELSE LET s == Pick(scopes[b])
                P == {f \in InScope : Sub(f) = s /\ mem[f].k = "un"}
            IN  /\ scopes' = [scopes EXCEPT ![b] = @ \ {s}]
                /\ pend' = [pend EXCEPT ![b] = P]
                /\ pc' = [pc EXCEPT ![b] = IF P = {} THEN "sweep" ELSE "face"]
                /\ cell' = cell
    /\ UNCHANGED <<up, holder, aff, clean, ovars, wq, wrun, mem, fence, owesC, owesF, crashes>>

\* refresh-ok: the reads of the result, after the last transaction; the answer.
Finish(b) ==
    /\ up /\ pc[b] = "final"
    /\ cell' = "done"
    /\ pc' = [pc EXCEPT ![b] = "done"]
    /\ UNCHANGED <<up, holder, scopes, pend, aff, clean, ovars, wq, wrun, mem, fence, owesC, owesF, crashes>>

\* error: -> failed, from wherever the call is.  A call that holds the fence owes its clearing; the
\* clearing write follows under its own budget (Cleanup), after the progress value says `failed`.
Failed(b) ==
    /\ cell' = IF HoldCell /\ ClearOnFail /\ pc[b] \in FencedPcs THEN cell ELSE "failed"
    /\ pc' = [pc EXCEPT ![b] = "failed"]
    /\ scopes' = [scopes EXCEPT ![b] = {}] /\ pend' = [pend EXCEPT ![b] = {}] /\ aff' = [aff EXCEPT ![b] = {}]
    /\ clean' = [clean EXCEPT ![b] =
                    IF ClearOnFail /\ pc[b] \in FencedPcs               \* G9 every way out of a rebuild clears its fence
                    THEN "owed" ELSE "no"]

\* A read fails, or the caller gives up, between two waits.
Fail(b) ==
    /\ Errors /\ up /\ pc[b] \in ReadyPcs \cup ViewPcs
    /\ Failed(b)
    /\ UNCHANGED <<up, holder, ovars, wq, wrun, mem, fence, owesC, owesF, crashes>>

\* The failed call submits its clearing write (budget Cleanup).
CleanSubmit(b) ==
    /\ up /\ pc[b] = "failed" /\ clean[b] = "owed"
    /\ clean' = [clean EXCEPT ![b] = "queued"]
    /\ wq' = wq \cup {b}
    /\ UNCHANGED <<up, cell, holder, pc, scopes, pend, aff, ovars, wrun, mem, fence, owesC, owesF, crashes>>

----------------------------------------------------------------------------
(* Applies and corrections: steps outside the writer *)

SubmitA(a) ==
    /\ up /\ apc[a] = "idle"
    /\ apc' = [apc EXCEPT ![a] = "queued"]
    /\ cap' = [cap EXCEPT ![a] =
                CASE StaleIsAbsent = "running" /\ cell \in ActiveStates -> holder
                  [] StaleIsAbsent = "ended" -> {b \in Rebuilds : pc[b] \in {"done", "failed"}}
                  [] OTHER -> NoCap]
    /\ wq' = wq \cup {a}
    /\ UNCHANGED <<up, cell, holder, rvars, upc, wrun, mem, fence, owesC, owesF, crashes>>

SubmitU(u) ==
    /\ up /\ upc[u] = "idle"
    /\ upc' = [upc EXCEPT ![u] = "queued"]
    /\ wq' = wq \cup {u}
    /\ UNCHANGED <<up, cell, holder, rvars, apc, cap, wrun, mem, fence, owesC, owesF, crashes>>

----------------------------------------------------------------------------
(* The writer (DESIGN 6.1): one transaction at a time *)

\* BEGIN IMMEDIATE for one queued submission.
WTake(p) ==
    /\ up /\ wrun = None /\ p \in wq
    /\ wrun' = p /\ wq' = wq \ {p}
    /\ UNCHANGED <<up, cell, holder, rvars, ovars, mem, fence, owesC, owesF, crashes>>

\* A submission whose deadline passes while it is queued is withdrawn and never runs.
WTimeout(p) ==
    /\ Deadlines /\ up /\ p \in wq
    /\ wq' = wq \ {p}
    /\ IF p \in Rebuilds /\ pc[p] \in WaitPcs
       THEN Failed(p) /\ UNCHANGED <<holder, ovars>>
       ELSE IF p \in Rebuilds
       THEN /\ clean' = [clean EXCEPT ![p] = "owed"]                   \* G10 a withdrawn clearing write is submitted again
            /\ UNCHANGED <<cell, holder, pc, scopes, pend, aff, ovars>>
       ELSE IF p \in Applies
       THEN /\ apc' = [apc EXCEPT ![p] = "idle"]                      \* the delivery is snoozed and comes again
            /\ cap' = [cap EXCEPT ![p] = NoCap]
            /\ UNCHANGED <<cell, holder, rvars, upc>>
       ELSE /\ upc' = [upc EXCEPT ![p] = "done"]                      \* the request is refused busy
            /\ UNCHANGED <<cell, holder, rvars, apc, cap>>
    /\ UNCHANGED <<up, wrun, mem, fence, owesC, owesF, crashes>>

\* What a clearing transaction leaves of the fence.
ClearBy(b) == IF KeyedClear /\ fence # b                              \* G11 a clear removes only its own fence
              THEN fence ELSE None

\* The first transaction of amendment 012: the fence, before anything is read.
FenceTx(b) ==
    /\ pc[b] = "fenceW"
    /\ fence' = b
    /\ pc' = [pc EXCEPT ![b] = "load"]
    /\ UNCHANGED <<cell, scopes, pend, aff, clean, mem, owesC, owesF>>

\* What the reset deletes.
ResetTakes(f) ==
    /\ mem[f].k \in {"auto", "manual"}
    /\ mem[f].k = "auto"                                              \* G2 the reset keeps a user's corrections
    /\ f \in InScope                                                  \* G3 the reset stays inside the scope of the call

\* reset-ok: one transaction deletes the automatic memberships of the scope and the emptied clusters.
ResetTx(b) ==
    /\ pc[b] = "resetW"
    /\ LET D == {f \in Faces : ResetTakes(f)}
           m2 == [f \in Faces |-> IF f \in D THEN Un ELSE mem[f]]
       IN  /\ mem' = m2
           /\ owesC' = [Prune(owesC, m2) EXCEPT ![b] = {c \in {mem[f].c : f \in D} : Exists(m2, c)}]
           /\ owesF' = [owesF EXCEPT ![b] = D]
    /\ scopes' = [scopes EXCEPT ![b] = IF ResetLoads THEN SubScopesNow ELSE @]
    /\ aff' = [aff EXCEPT ![b] = IF ResetLoads THEN PriorNow ELSE @]
    /\ fence' = IF FenceFirst THEN fence ELSE b
    /\ cell' = "recognizing"
    /\ pc' = [pc EXCEPT ![b] = "scope"]
    /\ UNCHANGED <<pend, clean>>

\* One pending face, one transaction: decided on the memberships as they are now.
PublishTx(b) ==
    /\ pc[b] = "faceW"
    /\ LET f == Pick(pend[b]) IN
        /\ IF mem[f].k # "un"                                         \* G4 a face clustered meanwhile is skipped
           THEN UNCHANGED <<mem, aff, owesC>>
           ELSE \/ UNCHANGED <<mem, aff, owesC>>
                \/ \E c \in Clusters :
                    /\ Exists(mem, c)
                    /\ mem' = [mem EXCEPT ![f] = Auto(c)]
                    /\ aff' = [aff EXCEPT ![b] = @ \cup {c}]
                    /\ owesC' = Prune(Refreshed(owesC, {c}), mem')
                \/ /\ \E c \in Clusters : ~Exists(mem, c)
                   /\ mem' = [mem EXCEPT ![f] = Auto(MinFree(mem))]
                   /\ owesC' = Prune(owesC, mem')
                   /\ aff' = aff
        /\ pend' = [pend EXCEPT ![b] = @ \ {f}]
        /\ owesF' = [owesF EXCEPT ![b] = @ \ {f}]
        /\ pc' = [pc EXCEPT ![b] = IF pend[b] = {f} THEN "sweep" ELSE "face"]
    /\ UNCHANGED <<cell, scopes, clean, fence>>

\* scope-recognized, to the next sub-scope: the sweep of empty unconfirmed clusters (none exists at rest).
SweepTx(b) ==
    /\ pc[b] = "sweepW"
    /\ pc' = [pc EXCEPT ![b] = "scope"]
    /\ UNCHANGED <<cell, scopes, pend, aff, clean, mem, fence, owesC, owesF>>

\* One affected cluster, one transaction: representative and member count; a cluster that is gone: nothing.
RefreshTx(b) ==
    /\ pc[b] = "refreshW"
    /\ LET c == Pick(aff[b]) IN
        /\ owesC' = Refreshed(owesC, {c})
        /\ aff' = [aff EXCEPT ![b] = @ \ {c}]
        /\ pc' = [pc EXCEPT ![b] = IF aff[b] = {c} THEN "clear" ELSE "refresh"]
    /\ UNCHANGED <<cell, scopes, pend, clean, mem, fence, owesF>>

\* The last transaction: the fence is cleared.
ClearTx(b) ==
    /\ pc[b] = "clearW"
    /\ fence' = ClearBy(b)
    /\ pc' = [pc EXCEPT ![b] = "final"]
    /\ UNCHANGED <<cell, scopes, pend, aff, clean, mem, owesC, owesF>>

\* The clearing write of a call that failed.
CleanupTx(b) ==
    /\ pc[b] = "failed" /\ clean[b] = "queued"
    /\ fence' = ClearBy(b)
    /\ clean' = [clean EXCEPT ![b] = "no"]
    /\ cell' = IF HoldCell THEN "failed" ELSE cell
    /\ UNCHANGED <<pc, scopes, pend, aff, mem, owesC, owesF>>

CommitRebuild(b) ==
    /\ FenceTx(b) \/ ResetTx(b) \/ PublishTx(b) \/ SweepTx(b) \/ RefreshTx(b) \/ ClearTx(b) \/ CleanupTx(b)
    /\ UNCHANGED ovars

\* The Decide of the apply reads the fence inside its own transaction.
ApplyRefused(a) ==
    /\ fence # None                                                   \* G6 an apply under a fence is refused
    /\ StaleIsAbsent = "running" => fence = cap[a]
    /\ StaleIsAbsent = "ended" => fence \notin cap[a]

\* The face is recorded and recognized in one transaction; the clusters it touches are refreshed in it.
CommitApply(a) ==
    /\ apc[a] = "queued"
    /\ cap' = [cap EXCEPT ![a] = NoCap]
    /\ IF ApplyRefused(a)
       THEN /\ apc' = [apc EXCEPT ![a] = "idle"]                      \* the delivery is snoozed and comes again
            /\ UNCHANGED <<mem, fence, owesC>>
       ELSE /\ apc' = [apc EXCEPT ![a] = "done"]
            /\ fence' = IF StaleIsAbsent = "no" THEN fence ELSE None
            /\ \/ mem' = [mem EXCEPT ![a] = Un] /\ owesC' = owesC
               \/ \E c \in Clusters :
                    /\ Exists(mem, c)
                    /\ mem' = [mem EXCEPT ![a] = Auto(c)]
                    /\ owesC' = Refreshed(owesC, {c})
               \/ /\ \E c \in Clusters : ~Exists(mem, c)
                  /\ mem' = [mem EXCEPT ![a] = Auto(MinFree(mem))]
                  /\ owesC' = owesC
    /\ UNCHANGED <<cell, rvars, upc, owesF>>

\* A correction: decided on the memberships as they are now; the clusters it touches are refreshed in it.
\* Corrections are not fenced.
CommitUser(u) ==
    /\ upc[u] = "queued"
    /\ upc' = [upc EXCEPT ![u] = "done"]
    /\ \/ UNCHANGED <<mem, owesC, owesF>>                              \* refused: 404, or nothing to do
       \/ \E f \in Faces, c \in Clusters :                            \* move
            /\ mem[f].k # "absent" /\ Exists(mem, c) /\ mem[f].c # c
            /\ mem' = [mem EXCEPT ![f] = Manual(c)]
            /\ owesC' = Prune(Refreshed(owesC, {c, mem[f].c}), mem')
            /\ owesF' = [x \in Rebuilds |-> owesF[x] \ {f}]
       \/ \E f \in Faces :                                            \* remove
            /\ mem[f].c # 0
            /\ mem' = [mem EXCEPT ![f] = Un]
            /\ owesC' = Prune(Refreshed(owesC, {mem[f].c}), mem')
            /\ owesF' = owesF
       \/ \E s \in Clusters, d \in Clusters :                         \* merge s into d
            /\ s # d /\ Exists(mem, s) /\ Exists(mem, d)
            /\ mem' = [f \in Faces |-> IF mem[f].c = s THEN Manual(d) ELSE mem[f]]
            /\ owesC' = Prune(Refreshed(owesC, {d}), mem')
            /\ owesF' = owesF
    /\ UNCHANGED <<cell, rvars, apc, cap, fence>>

\* Would the open transaction wait for something outside the writer?
BodyWaits(p) == FALSE                                                 \* G7 the fence is a row the body reads, not a lock it waits for

\* The body and COMMIT; the submitter has its answer.
WCommit(p) ==
    /\ up /\ wrun = p
    /\ ~BodyWaits(p)
    /\ wrun' = None
    /\ \/ p \in Rebuilds /\ CommitRebuild(p)
       \/ p \in Applies /\ CommitApply(p)
       \/ p \in Users /\ CommitUser(p)
    /\ UNCHANGED <<up, holder, wq, crashes>>

----------------------------------------------------------------------------
(* The process dies and is started again: memory is lost, the catalog file is not. *)

Crash ==
    /\ crashes < MaxCrash
    /\ crashes' = crashes + 1
    /\ up' = FALSE /\ cell' = "idle" /\ holder' = None
    /\ pc' = [b \in Rebuilds |-> IF pc[b] \in ActivePcs THEN "lost" ELSE pc[b]]
    /\ scopes' = [b \in Rebuilds |-> {}] /\ pend' = [b \in Rebuilds |-> {}] /\ aff' = [b \in Rebuilds |-> {}]
    /\ clean' = [b \in Rebuilds |-> "no"]
    /\ apc' = [a \in Applies |-> IF apc[a] = "queued" THEN "idle" ELSE apc[a]]   \* derived again from the catalog
    /\ cap' = [a \in Applies |-> NoCap]
    /\ upc' = [u \in Users |-> IF upc[u] = "queued" THEN "lost" ELSE upc[u]]
    /\ wq' = {} /\ wrun' = None
    /\ UNCHANGED <<mem, fence, owesC, owesF>>

\* Startup, DESIGN 8.2: step 6 before step 8 (loops) and step 9 (HTTP).
Boot ==
    /\ ~up
    /\ fence' = None                                                  \* G8 startup clears a fence a dead process left
    /\ up' = TRUE
    /\ UNCHANGED <<cell, holder, rvars, ovars, wq, wrun, mem, owesC, owesF, crashes>>

Settled ==
    /\ up /\ wq = {} /\ wrun = None
    /\ \A b \in Rebuilds : pc[b] \in {"refused", "done", "lost"} \/ (pc[b] = "failed" /\ clean[b] = "no")
    /\ \A a \in Applies : apc[a] = "done"
    /\ \A u \in Users : upc[u] \in {"done", "lost"}
Rest == Settled /\ UNCHANGED vars

Next ==
    \/ Crash \/ Boot \/ Rest
    \/ \E b \in Rebuilds : Start(b) \/ Submit(b) \/ Load(b) \/ ScopeStep(b) \/ Finish(b) \/ Fail(b) \/ CleanSubmit(b)
    \/ \E a \in Applies : SubmitA(a)
    \/ \E u \in Users : SubmitU(u)
    \/ \E p \in Procs : WTake(p) \/ WTimeout(p) \/ WCommit(p)

Spec ==
    /\ Init /\ [][Next]_vars
    /\ WF_vars(Boot)
    /\ \A b \in Rebuilds :
        WF_vars(Submit(b)) /\ WF_vars(Load(b)) /\ WF_vars(ScopeStep(b)) /\ WF_vars(Finish(b)) /\ WF_vars(CleanSubmit(b))
    /\ \A a \in Applies : WF_vars(SubmitA(a))
    /\ \A p \in Procs : SF_vars(WTake(p)) /\ WF_vars(WCommit(p))

----------------------------------------------------------------------------
(* Checks *)

TypeOK ==
    /\ up \in BOOLEAN
    /\ cell \in {"idle", "done", "failed"} \cup ActiveStates
    /\ holder \in Rebuilds \cup {None}
    /\ pc \in [Rebuilds -> {"new", "refused", "done", "failed", "lost"} \cup ActivePcs]
    /\ scopes \in [Rebuilds -> SUBSET {"a", "b"}]
    /\ pend \in [Rebuilds -> SUBSET Faces]
    /\ aff \in [Rebuilds -> SUBSET (0..NClusters)]
    /\ clean \in [Rebuilds -> {"no", "owed", "queued"}]
    /\ apc \in [Applies -> {"idle", "queued", "done"}]
    /\ StaleIsAbsent \in {"no", "running", "ended"}
    /\ cap \in [Applies -> IF StaleIsAbsent = "ended" THEN SUBSET Rebuilds ELSE Rebuilds \cup {None}]
    /\ upc \in [Users -> {"idle", "queued", "done", "lost"}]
    /\ wq \subseteq Procs
    /\ wrun \in Procs \cup {None}
    /\ \A f \in Faces : mem[f].k \in {"absent", "un", "auto", "manual"} /\ mem[f].c \in 0..NClusters
    /\ \A f \in Faces : (mem[f].c # 0) <=> (mem[f].k \in {"auto", "manual"})
    /\ fence \in Rebuilds \cup {None}
    /\ owesC \in [Rebuilds -> SUBSET Clusters]
    /\ owesF \in [Rebuilds -> SUBSET Faces]
    /\ crashes \in 0..MaxCrash

\* Resolved cells, state x start: one rebuild at a time.
OneRebuild == Cardinality({b \in Rebuilds : pc[b] \in ActivePcs}) <= 1

\* The progress value is the state of the call it belongs to.
CellAgrees ==
    /\ \A b \in Rebuilds : pc[b] \in ActivePcs => holder = b /\ cell = StateOf(pc[b])
    /\ cell \in ActiveStates =>
        /\ holder # None
        /\ pc[holder] \in ActivePcs \/ (HoldCell /\ pc[holder] = "failed" /\ clean[holder] # "no")
    /\ cell \in {"done", "failed"} => holder # None /\ pc[holder] = cell
    /\ cell = "idle" => holder = None

\* A submission is queued or open only for a process that waits for it.
WriterShape ==
    \A p \in Procs : (p \in wq \/ wrun = p) =>
        /\ ~(p \in wq /\ wrun = p)
        /\ p \in Rebuilds => pc[p] \in WaitPcs \/ (pc[p] = "failed" /\ clean[p] = "queued")
        /\ p \in Applies => apc[p] = "queued"
        /\ p \in Users => upc[p] = "queued"

\* DESIGN 6.6: from the transaction that sets the fence to the one that clears it, the fence is this call's.
FenceCovers == \A b \in Rebuilds : pc[b] \in FencedPcs => fence = b

\* The fence is set only for a rebuild that runs, or one that failed and still owes its clearing, or before
\* startup has finished.
FenceOwned ==
    fence # None => \/ ~up
                    \/ pc[fence] \in FencedPcs
                    \/ pc[fence] = "failed" /\ clean[fence] # "no"

\* A call that answered 200 has cleaned up after its own reset: every cluster it took a member from was
\* refreshed or is gone, and every face it took out of a cluster had its turn in the recognition.
DoneOwesNoCluster == \A b \in Rebuilds : pc[b] = "done" => owesC[b] = {}
DoneOwesNoFace == \A b \in Rebuilds : pc[b] = "done" => owesF[b] = {}

\* I-4, DESIGN 6.2: the open transaction waits for nothing.
WriterIsLeaf == wrun # None => ~BodyWaits(wrun)

\* I-4 D: no cycle writer -> rebuild -> writer.
NoWaitCycle == ~(wrun # None /\ BodyWaits(wrun) /\ \E b \in Rebuilds : pc[b] \in WaitPcs /\ b \in wq)

\* DESIGN 6.6, I-4 properties: applying face results while a rebuild is fenced is refused.
NoApplyDuringRebuild ==
    [][\A a \in Applies : apc[a] # "done" /\ apc'[a] = "done" => \A b \in Rebuilds : pc[b] \notin FencedPcs]_vars

\* Input, Guards: "Reset keeps corrections"; recognition.go:281.  Only a correction changes a correction.
ManualKept ==
    [][\A f \in Faces : mem[f].k = "manual" /\ mem'[f] # mem[f] => wrun \in Users]_vars

\* INV-07 and the scope of the call: a rebuild changes no membership outside its scope.
ScopeKept ==
    [][\A f \in Outside : mem'[f] # mem[f] => wrun \notin Rebuilds]_vars

\* Every change of the progress value is a cell of the table.
TableStep ==
    /\ \/ cell' = cell
       \/ cell \in {"idle", "done", "failed"} /\ cell' = "loading"       \* start
       \/ cell = "loading" /\ cell' = "resetting"                        \* load-ok
       \/ cell = "resetting" /\ cell' = "recognizing"                    \* reset-ok
       \/ cell = "recognizing" /\ cell' = "refreshing"                   \* scope-recognized
       \/ cell = "refreshing" /\ cell' = "done"                          \* refresh-ok
       \/ cell \in ActiveStates /\ cell' = "failed"                      \* error
       \/ crashes' = crashes + 1 /\ cell' = "idle"                       \* restart
    /\ \A b \in Rebuilds :
        /\ pc[b] = "new" /\ pc'[b] = "refused" => cell \in ActiveStates /\ cell' = cell
        /\ pc[b] = "new" /\ pc'[b] \in ActivePcs => cell \in {"idle", "done", "failed"}
    \* a rebuild changes memberships in resetting and recognizing only ("loading: nothing written yet")
    /\ wrun \in Rebuilds /\ mem' # mem => cell \in {"resetting", "recognizing"}
    \* concurrent-apply: an apply or a correction leaves the progress value alone
    /\ wrun \in Applies \cup Users /\ wrun' = None /\ crashes' = crashes => cell' = cell
TableConformance == [][TableStep]_vars

\* Without deadlines: every call ends, the fence goes, every apply lands.
EveryRebuildEnds ==
    \A b \in Rebuilds : (pc[b] \in ActivePcs) ~> (pc[b] \in {"done", "failed", "lost"})
FenceClears == (fence # None) ~> (fence = None)
AppliesLand == \A a \in Applies : <>(apc[a] = "done")
=============================================================================
