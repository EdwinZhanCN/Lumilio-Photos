---------------------------- MODULE LifecycleOperation ----------------------------
\* The journal row of a storage command (machine lifecycle-operation, table
\* migration/design/machines/lifecycle-operation.md): the pair (status, phase),
\* the request id it is unique under, the lifecycle lease of its target, startup
\* recovery, the process dying at any step, and a generation ending under a
\* command.  Behaviour source: legacy server/internal/storage/
\* lifecycle_operation.go (L), repo_open.go (O), repo_manager.go (M).
\* DESIGN 6.7, 6.8, 8.1 to 8.3.
\*
\* One action is one statement, one lock acquisition, or one crash point.
\* README.md says what is folded and what is not modelled.
EXTENDS Naturals, FiniteSets

CONSTANTS
    Reqs,          \* the scenario: request -> [key, pay, kind, tgt] (one of the definitions below)
    InitReg,       \* the targets registered in the catalog at the start
    MaxCrash,      \* the process dies, at any step
    MaxTxFault,    \* a write transaction that fails (an error, or its deadline passes in the writer's queue: DESIGN 6.1)
    MaxUndoFault,  \* the undo of a filesystem effect fails
    MaxCancel,     \* the deadline of a request passes, or its client goes away
    MaxTamper,     \* the evidence of a target is changed from outside: recovery cannot decide
    MaxRestart,    \* a generation ends and the next starts in the same process (DESIGN 8.1, 8.3)
    Fence,         \* TRUE: a generation ends only when no storage command is in flight (amendment 048)
    CancelLate,    \* TRUE: a request can also end between its catalog effect and its completion write
    Amend045,      \* TRUE: a failed / rollback_required row is taken again (the undo is retried)
    Amend046       \* TRUE: a row no command owns is settled in the running process, under the lease

VARIABLES
    rows,          \* storage_operations: one row per operation; the operation is named by the request that inserted it
    tree, reg,     \* per target: the filesystem effect is on disk (marker, directory, private state); the catalog row exists
    odd,           \* per target: disk and catalog no longer decide (marker replaced from outside, path changed)
    did,           \* ghost, per operation: what it has applied and not undone: "none", "fs", "cat"
    pc, cancelled, \* per request: where its command is; its deadline has passed
    ans,           \* per request: the answer its caller gets
    lease,         \* per target: the lifecycle lease (memory): "free", a request, or "rec"
    boot,          \* "recover" (DESIGN 8.2 step 4) or "serving" (after step 9)
    rec, seen,     \* recovery: the row in hand and its step; the rows this start has looked at
    zombie,        \* the commands a generation left behind at its end (DESIGN 8.3: "abandoned behind the generation fence")
    cnt            \* the budgets used

dvars == <<rows, tree, reg, odd, did>>
mvars == <<pc, cancelled, ans, lease, boot, rec, seen, zombie>>
vars  == <<dvars, mvars, cnt>>

-----------------------------------------------------------------------------
\* Scenarios.  A request has an Idempotency-Key, a payload (its hash), a kind
\* and the target its journal names.  "create" stands for create_repository,
\* create_storage_location, open_repository, register_repository_copy and
\* adopt_primary_repository: a filesystem effect, then the catalog effect, then
\* completion, rolled back before the catalog effect.  "detach" is
\* detach_repository: the catalog effect and the completion are one transaction.
Rq(k, p, kd, t) == [key |-> k, pay |-> p, kind |-> kd, tgt |-> t]

One      == [a |-> Rq("k1", "p1", "create", "t1")]
Retry    == [a |-> Rq("k1", "p1", "create", "t1"), b |-> Rq("k1", "p1", "create", "t1")]
Rivals   == [a |-> Rq("k1", "p1", "create", "t1"), b |-> Rq("k2", "p1", "create", "t1")]
Three    == [a |-> Rq("k1", "p1", "create", "t1"), b |-> Rq("k1", "p1", "create", "t1"),
             c |-> Rq("k2", "p1", "create", "t1")]
Conflict == [a |-> Rq("k1", "p1", "create", "t1"), b |-> Rq("k1", "p2", "create", "t2")]
Detach   == [a |-> Rq("k1", "p1", "detach", "t1"), b |-> Rq("k1", "p1", "detach", "t1"),
             c |-> Rq("k2", "p1", "detach", "t1")]
Mixed    == [a |-> Rq("k1", "p1", "create", "t1"), b |-> Rq("k2", "p2", "detach", "t1"),
             c |-> Rq("k1", "p2", "detach", "t1")]

R == DOMAIN Reqs
T == {Reqs[r].tgt : r \in R}
Key(r)  == Reqs[r].key
Tgt(r)  == Reqs[r].tgt
Kind(r) == Reqs[r].kind

Phases   == {"prepared", "filesystem_applied", "catalog_committed"}
Rank(p)  == CASE p = "prepared" -> 1 [] p = "filesystem_applied" -> 2 [] p = "catalog_committed" -> 3 [] OTHER -> 0
NoRow    == [status |-> "none", phase |-> "none", scanq |-> FALSE, seq |-> 0]
Pairs    == {<<"none", "none">>, <<"completed", "completed">>, <<"rolled_back", "failed">>,
             <<"failed", "rollback_required">>} \cup {<<"running", p>> : p \in Phases}
Idle     == [o |-> "-", pc |-> "idle", live |-> FALSE]

\* Where a command can be.  "new": the request has not arrived.  "done": it has returned, or died with the process.
BeforeLease == {"lookup", "lease"}
Holding     == {"admit", "begin", "prep", "fs", "phase_fs", "cat", "phase_cat", "complete", "dtx",
                "undo", "fail_rb", "fail_rr", "release"}
Pcs         == {"new", "done"} \cup BeforeLease \cup Holding
RowWrites   == {"prep", "phase_fs", "phase_cat", "complete", "fail_rb", "fail_rr"}
Answers     == {"none", "ok", "replay_ok", "running", "failed", "conflict",   \* the columns begin (same request) and request-conflict
                "busy", "blocked", "refused", "error", "unknown"}

TypeOK ==
    /\ rows \in [R -> [status : {"none", "running", "completed", "rolled_back", "failed"},
                       phase : {"none", "completed", "failed", "rollback_required"} \cup Phases,
                       scanq : BOOLEAN, seq : 0..Cardinality(R)]]
    /\ \A o \in R : <<rows[o].status, rows[o].phase>> \in Pairs
    /\ tree \in [T -> BOOLEAN] /\ reg \in [T -> BOOLEAN] /\ odd \in [T -> BOOLEAN]
    /\ did \in [R -> {"none", "fs", "cat"}]
    /\ pc \in [R -> Pcs] /\ cancelled \in [R -> BOOLEAN] /\ ans \in [R -> Answers]
    /\ lease \in [T -> R \cup {"free", "rec"}]
    /\ boot \in {"recover", "serving"}
    /\ rec \in [o : R \cup {"-"}, pc : {"idle", "read", "undo", "complete", "write_rb", "write_rr", "end"}, live : BOOLEAN]
    /\ seen \subseteq R /\ zombie \subseteq R
    /\ cnt \in [crash : 0..MaxCrash, txf : 0..MaxTxFault, undof : 0..MaxUndoFault,
                cancel : 0..MaxCancel, tamper : 0..MaxTamper, restart : 0..MaxRestart]

Init ==
    /\ rows = [o \in R |-> NoRow]
    /\ reg = [t \in T |-> t \in InitReg]
    /\ tree = [t \in T |-> t \in InitReg]
    /\ odd = [t \in T |-> FALSE]
    /\ did = [o \in R |-> "none"]
    /\ pc = [r \in R |-> "new"]
    /\ cancelled = [r \in R |-> FALSE]
    /\ ans = [r \in R |-> "none"]
    /\ lease = [t \in T |-> "free"]
    /\ boot = "serving"
    /\ rec = Idle
    /\ seen = {} /\ zombie = {}
    /\ cnt = [crash |-> 0, txf |-> 0, undof |-> 0, cancel |-> 0, tamper |-> 0, restart |-> 0]

-----------------------------------------------------------------------------
Has(o)   == rows[o].status # "none"
OfKey(k) == {o \in R : Has(o) /\ Key(o) = k}
On(t)    == {o \in R : Has(o) /\ Tgt(o) = t}
Serving  == boot = "serving"
Same(r, o) == Kind(o) = Kind(r) /\ Reqs[o].pay = Reqs[r].pay

\* What a request is told when a row has its request id (L:284-288, 1015-1026).
Replay(r, o) ==
    IF ~Same(r, o)                                                         \* G2 same kind and payload hash, else request-conflict
    THEN "conflict"
    ELSE CASE rows[o].status = "running" -> "running"
           [] rows[o].status = "completed" -> "replay_ok"
           [] OTHER -> "failed"

\* The precondition of a command, read from catalog and disk.
Pre(r) == IF Kind(r) = "create" THEN ~reg[Tgt(r)] /\ ~tree[Tgt(r)] ELSE reg[Tgt(r)]

Go(r, to)       == pc' = [pc EXCEPT ![r] = to]
Tell(r, a)      == ans' = [ans EXCEPT ![r] = a]
SetRow(o, s, p) == rows' = [rows EXCEPT ![o] = [@ EXCEPT !.status = s, !.phase = p]]
Undone(t)       == [o \in R |-> IF Tgt(o) = t /\ did[o] = "fs" THEN "none" ELSE did[o]]
Spend(f)        == cnt' = [cnt EXCEPT ![f] = @ + 1]

\* The failure write runs on a deadline of its own (Cleanup), not on the one
\* that has just passed (DESIGN 6.8; the class of I-1; M:998-1005).
CleanupOK(r) == TRUE                                                       \* G14 the failure write has its own deadline

-----------------------------------------------------------------------------
\* A storage command.

Arrive(r) ==
    /\ Serving                                                             \* G16 nothing is served before recovery has ended (8.2)
    /\ pc[r] = "new"
    /\ Go(r, "lookup")
    /\ UNCHANGED <<dvars, cancelled, ans, lease, boot, rec, seen, zombie, cnt>>

\* A View by request id, holding nothing: a retry of a known request is answered here.
CLookup(r) ==
    /\ pc[r] = "lookup" /\ ~cancelled[r]
    /\ IF OfKey(Key(r)) # {}
       THEN \E o \in OfKey(Key(r)) : Tell(r, Replay(r, o)) /\ Go(r, "done")
       ELSE Go(r, "lease") /\ UNCHANGED ans
    /\ UNCHANGED <<dvars, cancelled, lease, boot, rec, seen, zombie, cnt>>

\* The lifecycle lease of the target (DESIGN 6.6 resource 2, 6.7), or busy within the budget Lease.
CLease(r) ==
    /\ pc[r] = "lease" /\ ~cancelled[r]
    /\ lease[Tgt(r)] = "free"                                              \* G3 one lifecycle operation per target
    /\ lease' = [lease EXCEPT ![Tgt(r)] = r]
    /\ Go(r, "admit")
    /\ UNCHANGED <<dvars, cancelled, ans, boot, rec, seen, zombie, cnt>>

CBusy(r) ==
    /\ pc[r] = "lease" /\ lease[Tgt(r)] # "free"
    /\ Tell(r, "busy") /\ Go(r, "done")
    /\ UNCHANGED <<dvars, cancelled, lease, boot, rec, seen, zombie, cnt>>

\* Admission, a View under the lease: the request id again, the journals of the target, the precondition.
CAdmit(r) ==
    /\ pc[r] = "admit" /\ ~cancelled[r] /\ r \notin zombie
    /\ IF OfKey(Key(r)) # {}                                               \* G6 the request id is looked up before any precondition
       THEN \E o \in OfKey(Key(r)) : Tell(r, Replay(r, o)) /\ Go(r, "release")
       ELSE IF \E o \in On(Tgt(r)) : rows[o].status = "running"            \* G4 a target with a running journal admits no command
       THEN Tell(r, "blocked") /\ Go(r, "release")
       ELSE IF \E o \in On(Tgt(r)) : rows[o].status = "failed"             \* G5 nor one with a failed / rollback_required journal (E124)
       THEN Tell(r, "blocked") /\ Go(r, "release")
       ELSE IF ~Pre(r)                                                     \* G9 the precondition, before the first effect
       THEN Tell(r, "refused") /\ Go(r, "release")
       ELSE Go(r, "begin") /\ UNCHANGED ans
    /\ UNCHANGED <<dvars, cancelled, lease, boot, rec, seen, zombie, cnt>>

\* begin: one transaction; UNIQUE(request_id) decides between two requests that both saw no row.
CBegin(r) ==
    /\ pc[r] = "begin" /\ ~cancelled[r] /\ r \notin zombie
    /\ IF OfKey(Key(r)) # {}                                               \* G1 UNIQUE(request_id), read in the transaction
       THEN /\ \E o \in OfKey(Key(r)) : Tell(r, Replay(r, o))
            /\ Go(r, "release") /\ UNCHANGED rows
       ELSE /\ rows' = [rows EXCEPT ![r] = [status |-> "running", phase |-> "prepared", scanq |-> FALSE,
                                             seq |-> Cardinality({o \in R : Has(o)}) + 1]]
            /\ Go(r, IF Kind(r) = "create" THEN "prep" ELSE "dtx")
            /\ UNCHANGED ans
    /\ UNCHANGED <<tree, reg, odd, did, cancelled, lease, boot, rec, seen, zombie, cnt>>

\* advance-phase: WHERE status = 'running', and only forward (E123); the same phase may be written again.
Advance(r, ph, to) ==
    /\ ~cancelled[r] /\ r \notin zombie
    /\ rows[r].status = "running"                                          \* the guard of every row write (no mutant: see README)
    /\ Rank(ph) >= Rank(rows[r].phase)                                     \* phases only move forward (no mutant: see README)
    /\ SetRow(r, "running", ph)
    /\ Go(r, to)
    /\ UNCHANGED <<tree, reg, odd, did, cancelled, ans, lease, boot, rec, seen, zombie, cnt>>

CPrep(r)     == pc[r] = "prep" /\ Advance(r, "prepared", "fs")             \* `prepared` again, with the rollback data (O:127)
CPhaseFs(r)  == pc[r] = "phase_fs" /\ Advance(r, "filesystem_applied", "cat")
CPhaseCat(r) == pc[r] = "phase_cat" /\ Advance(r, "catalog_committed", "complete")

\* The filesystem effect.
CFs(r) ==
    /\ pc[r] = "fs" /\ ~cancelled[r]                                       \* G7 the journal row is written before the first effect
    /\ tree' = [tree EXCEPT ![Tgt(r)] = TRUE]
    /\ did' = [did EXCEPT ![r] = "fs"]
    /\ Go(r, "phase_fs")
    /\ UNCHANGED <<rows, reg, odd, cancelled, ans, lease, boot, rec, seen, zombie, cnt>>

\* The catalog effect, one transaction.  A row that is already there fails it (UNIQUE): the command rolls back.
CCat(r) ==
    /\ pc[r] = "cat" /\ ~cancelled[r] /\ r \notin zombie
    /\ IF reg[Tgt(r)]
       THEN Go(r, "undo") /\ UNCHANGED <<reg, did>>
       ELSE /\ reg' = [reg EXCEPT ![Tgt(r)] = TRUE]
            /\ did' = [did EXCEPT ![r] = "cat"]
            /\ Go(r, "phase_cat")
    /\ UNCHANGED <<rows, tree, odd, cancelled, ans, lease, boot, rec, seen, zombie, cnt>>

\* complete: WHERE status = 'running'.
CComplete(r) ==
    /\ pc[r] = "complete" /\ ~cancelled[r] /\ r \notin zombie
    /\ rows[r].status = "running"
    /\ SetRow(r, "completed", "completed")
    /\ Tell(r, "ok") /\ Go(r, "release")
    /\ UNCHANGED <<tree, reg, odd, did, cancelled, lease, boot, rec, seen, zombie, cnt>>

\* detach: the removal and the completion of its journal are one transaction (M:1136).
CDtx(r) ==
    /\ pc[r] = "dtx" /\ ~cancelled[r] /\ r \notin zombie
    /\ IF reg[Tgt(r)] /\ rows[r].status = "running"
       THEN /\ reg' = [reg EXCEPT ![Tgt(r)] = FALSE]
            /\ did' = [did EXCEPT ![r] = "cat"]
            /\ SetRow(r, "completed", "completed")
            /\ Tell(r, "ok") /\ Go(r, "release")
       ELSE Go(r, "fail_rb") /\ UNCHANGED <<rows, reg, did, ans>>
    /\ UNCHANGED <<tree, odd, cancelled, lease, boot, rec, seen, zombie, cnt>>

\* The undo of the filesystem effect, or its failure.
CUndo(r) ==
    /\ pc[r] = "undo"
    /\ tree' = [tree EXCEPT ![Tgt(r)] = FALSE]
    /\ did' = Undone(Tgt(r))
    /\ Go(r, "fail_rb")
    /\ UNCHANGED <<rows, reg, odd, cancelled, ans, lease, boot, rec, seen, zombie, cnt>>

CUndoFault(r) ==
    /\ pc[r] = "undo" /\ cnt.undof < MaxUndoFault
    /\ Go(r, "fail_rr")                                                    \* G8 rolled_back only when the undo is done
    /\ Spend("undof")
    /\ UNCHANGED <<dvars, cancelled, ans, lease, boot, rec, seen, zombie>>

\* fail-rolled-back / fail-rollback-required: WHERE status = 'running'.
CFail(r) ==
    /\ pc[r] \in {"fail_rb", "fail_rr"} /\ CleanupOK(r) /\ r \notin zombie
    /\ rows[r].status = "running"
    /\ IF pc[r] = "fail_rb" THEN SetRow(r, "rolled_back", "failed") ELSE SetRow(r, "failed", "rollback_required")
    /\ Tell(r, "error") /\ Go(r, "release")
    /\ UNCHANGED <<tree, reg, odd, did, cancelled, lease, boot, rec, seen, zombie, cnt>>

CFailLost(r) ==
    /\ pc[r] \in {"fail_rb", "fail_rr"} /\ ~CleanupOK(r) /\ r \notin zombie
    /\ Tell(r, "error") /\ Go(r, "release")
    /\ UNCHANGED <<dvars, cancelled, lease, boot, rec, seen, zombie, cnt>>

\* A row write that finds its row no longer running is refused (no row matches); the command ends.
CRefused(r) ==
    /\ pc[r] \in RowWrites /\ rows[r].status # "running" /\ r \notin zombie
    /\ Tell(r, IF ans[r] = "none" THEN "unknown" ELSE ans[r]) /\ Go(r, "release")
    /\ UNCHANGED <<dvars, cancelled, lease, boot, rec, seen, zombie, cnt>>

\* The deadline of the request has passed: what the command does where it stands.
CAbort(r) ==
    /\ cancelled[r] /\ r \notin zombie
    /\ \/ /\ pc[r] \in BeforeLease
          /\ Tell(r, "error") /\ Go(r, "done")
       \/ /\ pc[r] \in {"admit", "begin"}
          /\ Tell(r, "error") /\ Go(r, "release")
       \/ /\ pc[r] \in {"prep", "fs", "dtx"}                              \* nothing applied
          /\ Go(r, "fail_rb") /\ UNCHANGED ans
       \/ /\ pc[r] \in {"phase_fs", "cat"}
          /\ Go(r, "undo") /\ UNCHANGED ans
       \/ /\ pc[r] \in {"phase_cat", "complete"}                          \* the catalog effect is committed: nothing to undo,
          /\ Tell(r, "unknown") /\ Go(r, "release")                       \* G13 and no failure write: the row stays running
    /\ UNCHANGED <<dvars, cancelled, lease, boot, rec, seen, zombie, cnt>>

\* A write transaction of the command fails.
CTxFault(r) ==
    /\ cnt.txf < MaxTxFault /\ r \notin zombie
    /\ \/ /\ pc[r] = "begin"
          /\ Tell(r, "error") /\ Go(r, "release")
       \/ /\ pc[r] \in {"prep", "dtx"}
          /\ Go(r, "fail_rb") /\ UNCHANGED ans
       \/ /\ pc[r] \in {"phase_fs", "cat"}
          /\ Go(r, "undo") /\ UNCHANGED ans
       \/ /\ pc[r] \in {"phase_cat", "complete"}                          \* O:152-157: "opened but journal completion failed"
          /\ Tell(r, "unknown") /\ Go(r, "release")
       \/ /\ pc[r] \in {"fail_rb", "fail_rr"}                             \* the failure write is lost
          /\ Tell(r, "error") /\ Go(r, "release")
    /\ Spend("txf")
    /\ UNCHANGED <<dvars, cancelled, lease, boot, rec, seen, zombie>>

\* A command its generation left behind: the writer and the readers it holds are
\* stopped (the generation fence, DESIGN 6.1), so every View and every
\* transaction fails; its filesystem steps (CFs, CUndo) are not fenced.
CZombie(r) ==
    /\ r \in zombie
    /\ \/ /\ pc[r] \in {"admit", "begin"}
          /\ Tell(r, "error") /\ Go(r, "release")
       \/ /\ pc[r] \in {"prep", "dtx"}
          /\ Go(r, "fail_rb") /\ UNCHANGED ans
       \/ /\ pc[r] \in {"phase_fs", "cat"}
          /\ Go(r, "undo") /\ UNCHANGED ans
       \/ /\ pc[r] \in {"phase_cat", "complete"}
          /\ Tell(r, "unknown") /\ Go(r, "release")
       \/ /\ pc[r] \in {"fail_rb", "fail_rr"}
          /\ Tell(r, "error") /\ Go(r, "release")
    /\ UNCHANGED <<dvars, cancelled, lease, boot, rec, seen, zombie, cnt>>

CRelease(r) ==
    /\ pc[r] = "release"
    /\ lease' = [lease EXCEPT ![Tgt(r)] = IF @ = r THEN "free" ELSE @]
    /\ Go(r, "done")
    /\ UNCHANGED <<dvars, cancelled, ans, boot, rec, seen, zombie, cnt>>

Cancel(r) ==
    /\ pc[r] \in (BeforeLease \cup Holding) \ {"undo", "fail_rb", "fail_rr", "release"}
    /\ ~cancelled[r] /\ cnt.cancel < MaxCancel /\ r \notin zombie
    /\ CancelLate \/ did[r] # "cat"
    /\ cancelled' = [cancelled EXCEPT ![r] = TRUE]
    /\ Spend("cancel")
    /\ UNCHANGED <<dvars, pc, ans, lease, boot, rec, seen, zombie>>

-----------------------------------------------------------------------------
\* Recovery of a row: at startup (crash-restart, DESIGN 8.2 step 4; oldest
\* first, L:531-593), and, with amendment 046, in the running process under the
\* lease of the target.  It decides from evidence, by the decision table.

Cand(o) == rows[o].status = "running" \/ (Amend045 /\ rows[o].status = "failed")

RecStart(o) ==
    /\ boot = "recover" /\ rec.pc = "idle"
    /\ Cand(o) /\ o \notin seen
    /\ \A x \in R : Cand(x) /\ x \notin seen => rows[o].seq <= rows[x].seq
    /\ rec' = [o |-> o, pc |-> "read", live |-> FALSE]
    /\ seen' = seen \cup {o}
    /\ UNCHANGED <<dvars, pc, cancelled, ans, lease, boot, zombie, cnt>>

SwStart(o) ==
    /\ Amend046 /\ Serving /\ rec.pc = "idle"
    /\ Cand(o)
    /\ lease[Tgt(o)] = "free"                                              \* G12 no command is at work on the target
    /\ lease' = [lease EXCEPT ![Tgt(o)] = "rec"]
    /\ rec' = [o |-> o, pc |-> "read", live |-> TRUE]
    /\ UNCHANGED <<dvars, pc, cancelled, ans, boot, seen, zombie, cnt>>

\* Read catalog and disk.  recovery-cannot-decide leaves the row as it is.
RecRead ==
    /\ rec.pc = "read"
    /\ LET o == rec.o
           t == Tgt(o)
           to == IF odd[t] THEN "end"
                 ELSE IF rows[o].status = "failed"
                 THEN IF reg[t] THEN "end" ELSE IF tree[t] THEN "undo" ELSE "write_rb"
                 ELSE IF Kind(o) = "create"
                 THEN IF reg[t]                                            \* G10 the catalog decides, not the phase
                      THEN "complete"
                      ELSE IF tree[t]                                      \* G11 what is on disk is undone first
                      THEN "undo"
                      ELSE "write_rb"
                 ELSE IF reg[t] THEN "write_rb" ELSE "complete"            \* detach: row present = nothing happened
       IN rec' = [rec EXCEPT !.pc = to]
    /\ UNCHANGED <<dvars, pc, cancelled, ans, lease, boot, seen, zombie, cnt>>

RecUndo ==
    /\ rec.pc = "undo"
    /\ tree' = [tree EXCEPT ![Tgt(rec.o)] = FALSE]
    /\ did' = Undone(Tgt(rec.o))
    /\ rec' = [rec EXCEPT !.pc = "write_rb"]
    /\ UNCHANGED <<rows, reg, odd, pc, cancelled, ans, lease, boot, seen, zombie, cnt>>

RecUndoFault ==
    /\ rec.pc = "undo" /\ cnt.undof < MaxUndoFault
    /\ rec' = [rec EXCEPT !.pc = "write_rr"]
    /\ Spend("undof")
    /\ UNCHANGED <<dvars, pc, cancelled, ans, lease, boot, seen, zombie>>

\* The terminal write of recovery, each WHERE status = 'running' (amendment 045: or failed, for the rollback).
RecWrite ==
    /\ rec.pc \in {"complete", "write_rb", "write_rr"}
    /\ LET o == rec.o
       IN CASE rec.pc = "complete" /\ rows[o].status = "running" -> SetRow(o, "completed", "completed")
            [] rec.pc = "write_rb" /\ (rows[o].status = "running" \/ (Amend045 /\ rows[o].status = "failed"))
                   -> SetRow(o, "rolled_back", "failed")
            [] rec.pc = "write_rr" /\ rows[o].status = "running" -> SetRow(o, "failed", "rollback_required")
            [] OTHER -> UNCHANGED rows
    /\ rec' = [rec EXCEPT !.pc = "end"]
    /\ UNCHANGED <<tree, reg, odd, did, pc, cancelled, ans, lease, boot, seen, zombie, cnt>>

RecTxFault ==
    /\ rec.pc \in {"complete", "write_rb", "write_rr"} /\ cnt.txf < MaxTxFault
    /\ rec' = [rec EXCEPT !.pc = "end"]
    /\ Spend("txf")
    /\ UNCHANGED <<dvars, pc, cancelled, ans, lease, boot, seen, zombie>>

RecEnd ==
    /\ rec.pc = "end"
    /\ lease' = IF rec.live THEN [lease EXCEPT ![Tgt(rec.o)] = IF @ = "rec" THEN "free" ELSE @] ELSE lease
    /\ rec' = Idle
    /\ UNCHANGED <<dvars, pc, cancelled, ans, boot, seen, zombie, cnt>>

\* Startup goes on; a row recovery could not decide stays running (degraded mode, E125).
BootDone ==
    /\ boot = "recover" /\ rec.pc = "idle"
    /\ \A o \in R : Cand(o) => o \in seen
    /\ boot' = "serving" /\ seen' = {}
    /\ UNCHANGED <<dvars, pc, cancelled, ans, lease, rec, zombie, cnt>>

\* initial-scan-handoff / retry: the loop of DESIGN 8.2 step 8; WHERE status = 'completed' (L:188-192, 214-221).
ScanHandoff(o) ==
    /\ Serving
    /\ rows[o].status = "completed"                                        \* G15 only a completed row is patched
    /\ Kind(o) = "create" /\ reg[Tgt(o)] /\ ~rows[o].scanq
    /\ rows' = [rows EXCEPT ![o] = [@ EXCEPT !.scanq = TRUE]]
    /\ UNCHANGED <<tree, reg, odd, did, mvars, cnt>>

-----------------------------------------------------------------------------
\* The environment.

Crash ==
    /\ cnt.crash < MaxCrash
    /\ pc' = [r \in R |-> IF pc[r] = "new" THEN "new" ELSE "done"]
    /\ cancelled' = [r \in R |-> FALSE]
    /\ lease' = [t \in T |-> "free"]
    /\ boot' = "recover" /\ rec' = Idle /\ seen' = {} /\ zombie' = {}
    /\ Spend("crash")
    /\ UNCHANGED <<dvars, ans>>

\* The generation ends for a catalog restore and the next one starts in the same
\* process (DESIGN 8.1).  Requests get `Shutdown` to finish; one that has not
\* returned is abandoned (8.3).  Nothing in memory survives (DESIGN 2): the
\* next generation has a lease coordinator of its own.
Restart ==
    /\ cnt.restart < MaxRestart
    /\ Serving /\ rec.pc = "idle"
    /\ Fence => \A r \in R : pc[r] \notin Holding                         \* amendment 048
    /\ zombie' = zombie \cup {r \in R : pc[r] \in Holding}
    /\ pc' = [r \in R |-> IF pc[r] \in BeforeLease THEN "done" ELSE pc[r]]
    /\ lease' = [t \in T |-> "free"]
    /\ boot' = "recover" /\ seen' = {}
    /\ Spend("restart")
    /\ UNCHANGED <<dvars, cancelled, ans, rec>>

Tamper(t) ==
    /\ ~odd[t] /\ cnt.tamper < MaxTamper
    /\ odd' = [odd EXCEPT ![t] = TRUE]
    /\ Spend("tamper")
    /\ UNCHANGED <<rows, tree, reg, did, mvars>>

Mend(t) ==
    /\ odd[t]
    /\ odd' = [odd EXCEPT ![t] = FALSE]
    /\ UNCHANGED <<rows, tree, reg, did, mvars, cnt>>

-----------------------------------------------------------------------------
CmdStep(r) ==
    \/ CLookup(r) \/ CLease(r) \/ CBusy(r) \/ CAdmit(r) \/ CBegin(r)
    \/ CPrep(r) \/ CFs(r) \/ CPhaseFs(r) \/ CCat(r) \/ CPhaseCat(r) \/ CComplete(r) \/ CDtx(r)
    \/ CUndo(r) \/ CFail(r) \/ CFailLost(r) \/ CRefused(r) \/ CAbort(r) \/ CZombie(r) \/ CRelease(r)

RecStep ==
    \/ \E o \in R : RecStart(o) \/ SwStart(o)
    \/ RecRead \/ RecUndo \/ RecWrite \/ RecEnd \/ BootDone

Next ==
    \/ \E r \in R : Arrive(r) \/ CmdStep(r) \/ CUndoFault(r) \/ CTxFault(r) \/ Cancel(r)
    \/ RecStep \/ RecUndoFault \/ RecTxFault
    \/ \E o \in R : ScanHandoff(o)
    \/ Crash \/ Restart
    \/ \E t \in T : Tamper(t) \/ Mend(t)

Spec == Init /\ [][Next]_vars

\* Fair: the steps of a command once it has arrived, startup and recovery, the
\* scan loop.  Not fair: a request's arrival, a fault, a passed deadline, a
\* crash, a change from outside.
LiveSpec ==
    /\ Spec
    /\ \A r \in R : WF_vars(CmdStep(r))
    /\ WF_vars(RecStep)
    /\ \A o \in R : WF_vars(ScanHandoff(o))

-----------------------------------------------------------------------------
\* Checks.

\* INV-47: one journal per request id.
OneRowPerKey == \A o1, o2 \in R : Has(o1) /\ Has(o2) /\ Key(o1) = Key(o2) => o1 = o2

\* INV-53, and the pending_operation / recovery_required refusal: one running journal per target.
OneRunningPerTarget == \A t \in T : Cardinality({o \in On(t) : rows[o].status = "running"}) <= 1

\* A registered target has its tree: no command and no recovery removes what the catalog names.
RegisteredHasTree == \A t \in T : reg[t] => tree[t]

\* INV-47 "an interrupted one is settled by startup recovery": an effect on disk
\* that is not in the catalog has a journal that says so.
NoOrphanEffect == \A o \in R : did[o] = "fs" => rows[o].status \in {"running", "failed"}

\* The row says what happened.
Truthful ==
    \A o \in R : /\ rows[o].status = "completed" => did[o] = "cat"
                 /\ rows[o].status = "rolled_back" => did[o] = "none"
                 /\ rows[o].phase = "catalog_committed" => did[o] = "cat"

\* What a request was told is what its journal says.
AnswersHonest ==
    \A r \in R :
        /\ ans[r] = "ok" => rows[r].status = "completed"
        /\ ans[r] = "replay_ok" => \E o \in OfKey(Key(r)) : Same(r, o) /\ rows[o].status = "completed"
        /\ ans[r] = "failed" => \E o \in OfKey(Key(r)) : Same(r, o) /\ rows[o].status \in {"rolled_back", "failed"}
        /\ ans[r] = "running" => \E o \in OfKey(Key(r)) : Same(r, o)
        /\ ans[r] = "conflict" => \E o \in OfKey(Key(r)) : ~Same(r, o)
        /\ ans[r] = "error" => rows[r].status # "completed"

ScanOnlyCompleted == \A o \in R : rows[o].scanq => rows[o].status = "completed"

LeaseOwned ==
    \A t \in T : /\ lease[t] \in R => Tgt(lease[t]) = t /\ pc[lease[t]] \in Holding /\ lease[t] \notin zombie
                 /\ lease[t] = "rec" => rec.live /\ rec.pc # "idle" /\ Tgt(rec.o) = t

\* The table: every change of a row is a cell, in the table in force.
RowStep(o) ==
    LET a == rows[o]
        b == rows'[o]
    IN \/ a = b
       \/ a.status = "none" /\ b = [status |-> "running", phase |-> "prepared", scanq |-> FALSE, seq |-> b.seq]
       \/ /\ a.status = "running" /\ b.seq = a.seq /\ b.scanq = a.scanq
          /\ \/ b.status = "running" /\ Rank(b.phase) >= Rank(a.phase)
             \/ <<b.status, b.phase>> \in {<<"completed", "completed">>, <<"rolled_back", "failed">>,
                                            <<"failed", "rollback_required">>}
       \/ a.status = "completed" /\ b = [a EXCEPT !.scanq = TRUE]
       \/ Amend045 /\ a.status = "failed" /\ b = [a EXCEPT !.status = "rolled_back", !.phase = "failed"]
Conformance == [][\A o \in R : RowStep(o)]_vars

\* The Terminal column as written: completed, rolled_back / failed and failed / rollback_required never change.
TerminalFinalAsWritten ==
    [][\A o \in R : rows[o].status \in {"completed", "rolled_back", "failed"}
                       => rows'[o].status = rows[o].status /\ rows'[o].phase = rows[o].phase]_vars

\* INV-47 "a retry replays the same receipt": a request whose id has a journal
\* is never answered from the state of its target.
RetryHonest ==
    [][\A r \in R : ans[r] = "none" /\ ans'[r] \in {"blocked", "refused"} => OfKey(Key(r)) = {}]_vars

\* A target does not stay refused: every journal on it settles, without a restart.
Blocked(t) == \E o \in On(t) : rows[o].status \in {"running", "failed"}
TargetFrees == \A t \in T : []<>(~Blocked(t))

\* A completed open or copy gets its initial scan.
ScanQueued ==
    \A o \in R : []<>(~(rows[o].status = "completed" /\ Kind(o) = "create" /\ reg[Tgt(o)] /\ ~rows[o].scanq))

CommandEnds == \A r \in R : (pc[r] \notin {"new", "done"}) ~> (pc[r] = "done")
=============================================================================
