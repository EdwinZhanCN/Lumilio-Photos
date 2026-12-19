------------------------------ MODULE RestoreOperation ------------------------------
\* The catalog restore of internal/backup: the receipt (machine restore-operation)
\* and the marker with its four files (machine restore-journal), both written by
\* backup/ops.Journal.  Tables: migration/design/machines/restore-operation.md and
\* restore-journal.md.  Behaviour source: legacy server/internal/catalog/backup/
\* restore.go (RS), restore_operation.go (RO), server/internal/system/backup.go
\* (SB), server/app/app.go (AP).
\*
\* One action is one statement on disk, one lock acquisition, or one crash point.
\* README.md says what is folded and what is not modelled.
EXTENDS Naturals, FiniteSets

CONSTANTS
    Reqs,            \* restore requests (HTTP)
    NoReq,
    MaxCrashes,      \* the process dies, at any step
    MaxFaults,       \* an I/O error: a write that does not happen, or an apply / rollback step that fails
    MaxHealthFails,  \* the restored generation fails its health check
    Amend025,        \* TRUE: the receipt follows the marker (E5) and settles from every non-terminal state (E7, E8, E9)
    Amend026,        \* TRUE: a `failed` receipt whose marker survives follows the marker again
    Amend027,        \* TRUE: process start settles a non-terminal receipt that has no marker
    Fence            \* TRUE: a generation ends only when no Restore command is in flight (amendment 028)

VARIABLES
    mst, mid, mrp,                    \* the marker: state, operation id, restore point recorded
    rid, rst,                         \* the receipt: operation id (0 = no file), status
    active, stagedF, prevF, failedF,  \* <db>, .restore-staged, .restore-previous, .failed-restore
    base, nextId,                     \* ghost: the catalog each operation was staged over; the next id
    pc, rbFrom, restartReq, layoutErr,\* app.Run: where it is; who called the rollback; restart asked; ghost
    lock, rq, rop, told,              \* requests: the command in flight, step, operation id, HTTP answer
    crashes, faults, hfails

jvars == <<mst, mid, mrp>>
rvars == <<rid, rst>>
fvars == <<active, stagedF, prevF, failedF>>
gvars == <<base, nextId>>
pvars == <<pc, rbFrom, restartReq, layoutErr>>
qvars == <<lock, rq, rop, told>>
cvars == <<crashes, faults, hfails>>
vars  == <<jvars, rvars, fvars, gvars, pvars, qvars, cvars>>

Ops      == 1..Cardinality(Reqs)
Absent   == 0
Orig     == 1
Snap(k)  == 1 + k                     \* the content of the snapshot operation k restores
Partial  == 100                       \* a copy the process died in
Contents == {Orig} \cup {Snap(k) : k \in Ops}

NonTerminal == {"staged", "restart_requested", "installing", "verifying", "rolling_back"}
Terminal    == {"completed", "rolled_back", "failed"}
RStates     == {"none"} \cup NonTerminal \cup Terminal
RollbackStates == {"rollback_started", "failed_preserved", "previous_restored"}
MStates     == {"none", "staged", "previous_preserved", "active_installed", "verified", "completed"}
                   \cup RollbackStates
Events      == {"E1", "E2", "E3", "E4", "E5", "E6", "E7", "E8", "E9", "E10", "E11", "E12", "E13"}

-----------------------------------------------------------------------------
\* The table of restore-operation.md, cell by cell: the set of next states;
\* the empty set is a refusal.  E12 new_restore has the cells of E1.
Written(s, e) ==
    CASE e \in {"E1", "E12"} -> IF s \in {"installing", "verifying", "rolling_back"} THEN {} ELSE {"staged"}
      [] e = "E2"  -> IF s \in {"staged", "restart_requested"} THEN {"restart_requested"} ELSE {}
      [] e = "E3"  -> IF s = "staged" THEN {"failed"} ELSE {}
      [] e = "E4"  -> IF s = "none" THEN {"none"} ELSE IF s \in NonTerminal THEN {"failed"} ELSE {}
      [] e = "E5"  -> IF s \in {"staged", "restart_requested"} THEN {"installing"} ELSE {s}
      [] e = "E6"  -> IF s \in {"staged", "restart_requested", "installing", "verifying"} THEN {"verifying"} ELSE {}
      [] e = "E7"  -> IF s \in {"verifying", "completed"} THEN {"completed"} ELSE {}
      [] e = "E8"  -> IF s \in {"verifying", "rolling_back"} THEN {"rolling_back"} ELSE {}
      [] e = "E9"  -> IF s \in {"rolling_back", "rolled_back"} THEN {"rolled_back"} ELSE {}
      [] e = "E10" -> IF s \in {"staged", "restart_requested", "installing", "verifying"} THEN {"failed"} ELSE {}
      [] e = "E11" -> IF s = "rolling_back" THEN {"failed"} ELSE {}
      [] OTHER     -> {}

Follow == {"installing", "verifying", "rolling_back"}

\* Amendment 025: "status follows marker state" (E5) and the settling writes
\* from every state a crash or a skipped best-effort write leaves.
Extra025(s, e) ==
    IF Amend025 /\ s \in NonTerminal
    THEN CASE e = "E5" -> Follow
           [] e = "E7" -> {"completed"}
           [] e = "E8" -> {"rolling_back"}
           [] e = "E9" -> {"rolled_back"}
           [] OTHER    -> {}
    ELSE {}

\* Amendment 026, remedy (a): `failed` is final only once the marker is gone.
Extra026(s, e) ==
    IF Amend026 /\ s = "failed"
    THEN CASE e = "E5" -> Follow
           [] e = "E6" -> {"verifying"}
           [] e = "E7" -> {"completed"}
           [] e = "E8" -> {"rolling_back"}
           [] e = "E9" -> {"rolled_back"}
           [] OTHER    -> {}
    ELSE {}

\* Amendment 027: a new event, E13 orphan_at_start.
Extra027(s, e) == IF Amend027 /\ s \in NonTerminal /\ e = "E13" THEN {"failed"} ELSE {}

Cell(s, e) == Written(s, e) \cup Extra025(s, e) \cup Extra026(s, e) \cup Extra027(s, e)

\* updateRestoreOperation(marker, status) through the table: the write is
\* taken when the receipt is the marker's operation and the cell has the
\* outcome; otherwise nothing changes ((none) x E5: no effect).
After(e, t) == IF rid # 0 /\ rid = mid /\ t \in Cell(rst, e) THEN t ELSE rst

\* E5: the status the marker's state names (RS:183-203).
Target(m) == IF m \in RollbackStates THEN "rolling_back"
             ELSE IF m \in {"active_installed", "verified"} THEN "verifying"
             ELSE "installing"

-----------------------------------------------------------------------------
Init ==
    /\ mst = "none" /\ mid = 0 /\ mrp = FALSE
    /\ rid = 0 /\ rst = "none"
    /\ active = Orig /\ stagedF = Absent /\ prevF = Absent /\ failedF = Absent
    /\ base = [k \in Ops |-> Absent] /\ nextId = 1
    /\ pc = "serving" /\ rbFrom = "run" /\ restartReq = FALSE /\ layoutErr = FALSE
    /\ lock = NoReq /\ rq = [r \in Reqs |-> "idle"] /\ rop = [r \in Reqs |-> 0]
    /\ told = [r \in Reqs |-> "none"]
    /\ crashes = 0 /\ faults = 0 /\ hfails = 0

Up == pc # "down"
Fault == faults < MaxFaults /\ faults' = faults + 1 /\ UNCHANGED <<crashes, hfails>>
To(r, s) == rq' = [rq EXCEPT ![r] = s]
Answer(r, a) == /\ rq' = [rq EXCEPT ![r] = "done"] /\ told' = [told EXCEPT ![r] = a] /\ lock' = NoReq

-----------------------------------------------------------------------------
\* The HTTP request: POST /api/v1/settings/backups/{name}/restore (SB:148-210).

Begin(r) ==                              \* the Restore command gets its turn (SB:156, TryLock)
    /\ rq[r] = "idle" /\ pc = "serving"
    /\ lock = NoReq                                                  \* G1 one Restore command at a time
    /\ lock' = r /\ To(r, "s_check")
    /\ UNCHANGED <<jvars, rvars, fvars, gvars, pvars, rop, told, cvars>>

Busy(r) ==                               \* 409 ErrRestoreInProgress from the TryLock
    /\ rq[r] = "idle" /\ pc = "serving" /\ lock # NoReq
    /\ rq' = [rq EXCEPT ![r] = "done"] /\ told' = [told EXCEPT ![r] = "409"]
    /\ UNCHANGED <<jvars, rvars, fvars, gvars, pvars, lock, rop, cvars>>

StageClear ==
    /\ mst = "none"                                                  \* G2 no marker (RS:115-117)
    /\ stagedF = Absent /\ prevF = Absent /\ failedF = Absent

SCheck(r) ==                             \* stat the marker and the three artifacts (RS:115-125)
    /\ rq[r] = "s_check" /\ Up
    /\ IF StageClear THEN To(r, "s_receipt") /\ UNCHANGED <<lock, told>>
                     ELSE Answer(r, "409")
    /\ UNCHANGED <<jvars, rvars, fvars, gvars, pvars, rop, cvars>>

SReceipt(r) ==                           \* E1 / E12: the new receipt replaces the file (RS:128-131)
    /\ rq[r] = "s_receipt" /\ Up
    /\ rid' = nextId /\ rst' = "staged"
    /\ rop' = [rop EXCEPT ![r] = nextId] /\ nextId' = nextId + 1
    /\ base' = [base EXCEPT ![nextId] = active]
    /\ To(r, "s_marker")
    /\ UNCHANGED <<jvars, fvars, pvars, lock, told, cvars>>

SMarker(r) ==                            \* journal E1: exclusive create of the marker (RS:138-150)
    /\ rq[r] = "s_marker" /\ Up
    /\ IF mst = "none"
       THEN mst' = "staged" /\ mid' = rop[r] /\ mrp' = FALSE /\ To(r, "s_accept")
       ELSE UNCHANGED jvars /\ To(r, "s_markfail")
    /\ UNCHANGED <<rvars, fvars, gvars, pvars, lock, rop, told, cvars>>

SMarkerFault(r) ==                       \* the marker write fails
    /\ rq[r] = "s_marker" /\ Up /\ Fault /\ To(r, "s_markfail")
    /\ UNCHANGED <<jvars, rvars, fvars, gvars, pvars, lock, rop, told>>

SMarkFail(r) ==                          \* "a marker write failure marks failed" (RS:146-155); the cell is staged -> failed
    /\ rq[r] = "s_markfail" /\ Up
    /\ rst' = IF rid = rop[r] /\ "failed" \in Cell(rst, "E3") THEN "failed" ELSE rst
    /\ Answer(r, "500")
    /\ UNCHANGED <<jvars, rid, fvars, gvars, pvars, rop, cvars>>

SAccept(r) ==                            \* E2 accept: MarkPendingRestoreRestartRequested (RO:192-205)
    /\ rq[r] = "s_accept" /\ Up
    /\ rst' = After("E2", "restart_requested") /\ To(r, "s_respond")
    /\ UNCHANGED <<jvars, rid, fvars, gvars, pvars, lock, rop, told, cvars>>

SAcceptFault(r) ==                       \* the mark fails: CancelStagedRestore follows (SB:176-183)
    /\ rq[r] = "s_accept" /\ Up /\ Fault /\ To(r, "x_receipt")
    /\ UNCHANGED <<jvars, rvars, fvars, gvars, pvars, lock, rop, told>>

XReceipt(r) ==                           \* E3 acceptance_failed: only a staged marker is cancelled (RO:259-267)
    /\ rq[r] = "x_receipt" /\ Up
    /\ IF mst = "staged"
       THEN rst' = After("E3", "failed") /\ To(r, "x_rm") /\ UNCHANGED <<lock, told>>
       ELSE UNCHANGED rst /\ Answer(r, "500")
    /\ UNCHANGED <<jvars, rid, fvars, gvars, pvars, rop, cvars>>

XRm(r) ==                                \* journal E5 cancel_staged: the marker is removed (RO:267)
    /\ rq[r] = "x_rm" /\ Up
    /\ mst' = "none" /\ mid' = 0 /\ mrp' = FALSE
    /\ Answer(r, "500")
    /\ UNCHANGED <<rvars, fvars, gvars, pvars, rop, cvars>>

SRespond(r) ==                           \* 202 with the operation is flushed; the command ends
    /\ rq[r] = "s_respond" /\ Up
    /\ told' = [told EXCEPT ![r] = "202"] /\ lock' = NoReq /\ To(r, "k_validate")
    /\ UNCHANGED <<jvars, rvars, fvars, gvars, pvars, rop, cvars>>

KValidate(r) ==                          \* the callback: ValidatePendingRestoreOperation (SB:188-189)
    /\ rq[r] = "k_validate" /\ Up
    /\ IF mst # "none" /\ mid = rop[r] THEN To(r, "k_restart") ELSE To(r, "k_fail")
    /\ UNCHANGED <<jvars, rvars, fvars, gvars, pvars, lock, rop, told, cvars>>

KRestart(r) ==                           \* RequestRestart (SB:207-208)
    /\ rq[r] = "k_restart" /\ Up
    /\ restartReq' = TRUE /\ To(r, "done")
    /\ UNCHANGED <<jvars, rvars, fvars, gvars, pc, rbFrom, layoutErr, lock, rop, told, cvars>>

KFail(r) ==                              \* E4 restart_rejected: FailRestoreOperationIfCurrent (RO:221-238)
    /\ rq[r] = "k_fail" /\ Up
    /\ rst' = IF rid = rop[r] /\ "failed" \in Cell(rst, "E4") THEN "failed" ELSE rst
    /\ To(r, "done")
    /\ UNCHANGED <<jvars, rid, fvars, gvars, pvars, lock, rop, told, cvars>>

ReqStep(r) == \/ SCheck(r) \/ SReceipt(r) \/ SMarker(r) \/ SMarkFail(r) \/ SAccept(r) \/ XReceipt(r)
              \/ XRm(r) \/ SRespond(r) \/ KValidate(r) \/ KRestart(r) \/ KFail(r)
ReqFault(r) == SMarkerFault(r) \/ SAcceptFault(r)

-----------------------------------------------------------------------------
\* app.Run (DESIGN 8.1; AP:163-222): apply, run a generation, loop.

Go(p) == pc' = p /\ UNCHANGED <<rbFrom, restartReq, layoutErr>>
MainOnly == UNCHANGED <<gvars, qvars, cvars>>

Restart ==                               \* the generation ends because a restore asked for it
    /\ pc = "serving" /\ restartReq
    /\ Fence => lock = NoReq
    /\ pc' = "a_read" /\ restartReq' = FALSE
    /\ UNCHANGED <<jvars, rvars, fvars, rbFrom, layoutErr>> /\ MainOnly

Boot ==                                  \* the process starts
    /\ pc = "down"
    /\ pc' = IF Amend027 /\ mst = "none" /\ rst \in NonTerminal THEN "a_sweep" ELSE "a_read"
    /\ UNCHANGED <<jvars, rvars, fvars, rbFrom, restartReq, layoutErr>> /\ MainOnly

ASweep ==                                \* E13 (amendment 027): no marker, the receipt is not settled
    /\ pc = "a_sweep"
    /\ rst' = IF "failed" \in Cell(rst, "E13") THEN "failed" ELSE rst
    /\ Go("a_read") /\ UNCHANGED <<jvars, rid, fvars>> /\ MainOnly

ARead ==                                 \* journal E2 startup_apply: read the marker (RS:170-173)
    /\ pc = "a_read"
    /\ Go(IF mst = "none" THEN "serving" ELSE "a_e5")
    /\ UNCHANGED <<jvars, rvars, fvars>> /\ MainOnly

AfterE5 ==
    /\ pc' = (IF mst \in RollbackStates THEN "r_e8" ELSE IF mst = "completed" THEN "c_receipt" ELSE "a_loop")
    /\ rbFrom' = (IF mst \in RollbackStates THEN "apply" ELSE rbFrom)
    /\ UNCHANGED <<restartReq, layoutErr>>

AE5 ==                                   \* E5 startup_apply: best effort (RS:183-203)
    /\ pc = "a_e5"
    /\ rst' = IF mst = "completed" THEN rst ELSE After("E5", Target(mst))
    /\ AfterE5 /\ UNCHANGED <<jvars, rid, fvars>> /\ MainOnly

AE5Skip ==                               \* the write fails and is logged
    /\ pc = "a_e5" /\ Fault /\ AfterE5
    /\ UNCHANGED <<jvars, rvars, fvars, gvars, qvars>>

Loop == pc = "a_loop"
SetM(s) == mst' = s /\ UNCHANGED <<mid, mrp>>
JStep == Go("a_loop") /\ UNCHANGED <<rvars, fvars>> /\ MainOnly
FStep == Go("a_loop") /\ UNCHANGED <<jvars, rvars>> /\ MainOnly
LayoutError ==
    /\ pc' = "a_fail" /\ layoutErr' = TRUE
    /\ UNCHANGED <<jvars, rvars, fvars, rbFrom, restartReq>> /\ MainOnly

\* marker `staged` (RS:220-305)
StSwapSeen == prevF # Absent /\ active = Absent /\ stagedF # Absent  \* G4 the swap's first rename is recognised
StInstalledSeen == prevF # Absent /\ active # Absent /\ stagedF = Absent
StFresh == prevF = Absent /\ active # Absent
StagedGood == stagedF \notin {Absent, Partial}                       \* G3 a partial staged copy is not installed

AStPrevious  == Loop /\ mst = "staged" /\ StSwapSeen /\ SetM("previous_preserved") /\ JStep
AStInstalled == Loop /\ mst = "staged" /\ ~StSwapSeen /\ StInstalledSeen /\ SetM("active_installed") /\ JStep
AStError     == Loop /\ mst = "staged" /\ ~StSwapSeen /\ ~StInstalledSeen /\ ~StFresh /\ LayoutError
AStPoint     == Loop /\ mst = "staged" /\ StFresh /\ ~mrp                \* restore point, then the marker names it
                /\ mrp' = TRUE /\ UNCHANGED <<mst, mid>> /\ JStep
AStDiscard   == Loop /\ mst = "staged" /\ StFresh /\ mrp /\ stagedF = Partial
                /\ stagedF' = Absent /\ UNCHANGED <<active, prevF, failedF>> /\ FStep
AStCopy      == Loop /\ mst = "staged" /\ StFresh /\ mrp /\ stagedF = Absent
                /\ stagedF' = Partial /\ UNCHANGED <<active, prevF, failedF>>
                /\ Go("a_copy") /\ UNCHANGED <<jvars, rvars>> /\ MainOnly
ACopyEnd     == pc = "a_copy"
                /\ stagedF' = Snap(mid) /\ UNCHANGED <<active, prevF, failedF>> /\ FStep
AStRename    == Loop /\ mst = "staged" /\ StFresh /\ mrp /\ StagedGood  \* active -> .restore-previous
                /\ prevF' = active /\ active' = Absent /\ UNCHANGED <<stagedF, failedF>>
                /\ Go("a_pp") /\ UNCHANGED <<jvars, rvars>> /\ MainOnly
AStMark      == pc = "a_pp" /\ SetM("previous_preserved") /\ JStep     \* the marker follows the rename

\* marker `previous_preserved` (RS:306-336)
APpInstalled == Loop /\ mst = "previous_preserved" /\ active # Absent /\ prevF # Absent /\ stagedF = Absent
                /\ SetM("active_installed") /\ JStep
APpRename    == Loop /\ mst = "previous_preserved" /\ active = Absent /\ prevF # Absent /\ stagedF # Absent
                /\ active' = stagedF /\ stagedF' = Absent /\ UNCHANGED <<prevF, failedF>>
                /\ Go("a_ai") /\ UNCHANGED <<jvars, rvars>> /\ MainOnly
APpMark      == pc = "a_ai" /\ SetM("active_installed") /\ JStep
APpError     == Loop /\ mst = "previous_preserved"
                /\ ~(active # Absent /\ prevF # Absent /\ stagedF = Absent)
                /\ ~(active = Absent /\ prevF # Absent /\ stagedF # Absent)
                /\ LayoutError

\* marker `active_installed`, `verified` (RS:337-366)
AAiVerify    == Loop /\ mst = "active_installed" /\ active # Absent /\ prevF # Absent /\ stagedF = Absent
                /\ SetM("verified") /\ Go("a_e6") /\ UNCHANGED <<rvars, fvars>> /\ MainOnly
AAiError     == Loop /\ mst = "active_installed" /\ ~(active # Absent /\ prevF # Absent /\ stagedF = Absent)
                /\ LayoutError
AE6          == pc = "a_e6"               \* E6 installed: best effort (RS:349-361)
                /\ rst' = After("E6", "verifying")
                /\ Go("g_health") /\ UNCHANGED <<jvars, rid, fvars>> /\ MainOnly
AE6Skip      == pc = "a_e6" /\ Fault /\ Go("g_health") /\ UNCHANGED <<jvars, rvars, fvars, gvars, qvars>>
AVerified    == Loop /\ mst = "verified"  \* applied = true again (RS:365-366)
                /\ Go("g_health") /\ UNCHANGED <<jvars, rvars, fvars>> /\ MainOnly

AFault ==                                \* journal E7 apply_error: any step of the apply fails
    /\ pc \in {"a_loop", "a_copy", "a_pp", "a_ai"} /\ Fault
    /\ Go("a_fail") /\ UNCHANGED <<jvars, rvars, fvars, gvars, qvars>>

AFail ==                                 \* E10 install_error: FailPendingRestoreOperation, then the process ends (AP:165-171)
    /\ pc = "a_fail"
    /\ rst' = After("E10", "failed")
    /\ Go("down") /\ UNCHANGED <<jvars, rid, fvars>> /\ MainOnly

\* The restored generation: health, then completion or rollback.
HealthOk ==                              \* journal E3 health_ok
    /\ pc = "g_health" /\ Go("c_mark") /\ UNCHANGED <<jvars, rvars, fvars>> /\ MainOnly
HealthFail ==                            \* journal E4 health_failed: the run returned an error (AP:193-205)
    /\ pc = "g_health" /\ hfails < MaxHealthFails /\ hfails' = hfails + 1
    /\ pc' = "r_e8" /\ rbFrom' = "run"
    /\ UNCHANGED <<jvars, rvars, fvars, gvars, qvars, restartReq, layoutErr, crashes, faults>>

CMark ==                                 \* marker verified -> completed (RS:399-404)
    /\ pc = "c_mark" /\ SetM("completed")
    /\ Go("c_receipt") /\ UNCHANGED <<rvars, fvars>> /\ MainOnly
CReceipt ==                              \* E7 health_ok (RS:405-413)
    /\ pc = "c_receipt"
    /\ rst' = After("E7", "completed")
    /\ Go("c_cleanup") /\ UNCHANGED <<jvars, rid, fvars>> /\ MainOnly
CReceiptFault ==                         \* the write fails: completion returns the error before any cleanup
    /\ pc = "c_receipt" /\ Fault
    /\ Go("down")                                                    \* G6 no cleanup without the completed receipt
    /\ UNCHANGED <<jvars, rvars, fvars, gvars, qvars>>
CCleanup ==                              \* remove .restore-previous and .restore-staged (RS:414-428)
    /\ pc = "c_cleanup"
    /\ prevF' = Absent /\ stagedF' = Absent /\ UNCHANGED <<active, failedF>>
    /\ Go("c_rmmarker") /\ UNCHANGED <<jvars, rvars>> /\ MainOnly
CRmMarker ==                             \* marker completed -> (none) (RS:429-433)
    /\ pc = "c_rmmarker"
    /\ mst' = "none" /\ mid' = 0 /\ mrp' = FALSE
    /\ Go("serving") /\ UNCHANGED <<rvars, fvars>> /\ MainOnly

RE8 ==                                   \* E8 health_failed: best effort (RS:503-512)
    /\ pc = "r_e8"
    /\ rst' = After("E8", "rolling_back")
    /\ Go("rb_loop") /\ UNCHANGED <<jvars, rid, fvars>> /\ MainOnly
RE8Skip == pc = "r_e8" /\ Fault /\ Go("rb_loop") /\ UNCHANGED <<jvars, rvars, fvars, gvars, qvars>>

RLoop == pc = "rb_loop"
RJ == Go("rb_loop") /\ UNCHANGED <<rvars, fvars>> /\ MainOnly
RLayoutError ==
    /\ pc' = "rb_fail" /\ layoutErr' = TRUE
    /\ UNCHANGED <<jvars, rvars, fvars, rbFrom, restartReq>> /\ MainOnly

RbMovedSeen == active = Absent /\ prevF # Absent /\ failedF # Absent  \* G5 the rollback's first rename is recognised

RStart       == RLoop /\ mst \in {"active_installed", "verified"} /\ SetM("rollback_started") /\ RJ
RRsPreserved == RLoop /\ mst = "rollback_started" /\ RbMovedSeen /\ SetM("failed_preserved") /\ RJ
RRsRename    == RLoop /\ mst = "rollback_started" /\ active # Absent /\ prevF # Absent /\ failedF = Absent
                /\ failedF' = active /\ active' = Absent /\ UNCHANGED <<stagedF, prevF>>
                /\ Go("rb_fp") /\ UNCHANGED <<jvars, rvars>> /\ MainOnly
RRsMark      == pc = "rb_fp" /\ SetM("failed_preserved") /\ RJ
RRsError     == RLoop /\ mst = "rollback_started" /\ ~RbMovedSeen
                /\ ~(active # Absent /\ prevF # Absent /\ failedF = Absent) /\ RLayoutError
RFpRestored  == RLoop /\ mst = "failed_preserved" /\ active # Absent /\ prevF = Absent /\ failedF # Absent
                /\ SetM("previous_restored") /\ RJ
RFpRename    == RLoop /\ mst = "failed_preserved" /\ active = Absent /\ prevF # Absent /\ failedF # Absent
                /\ active' = prevF /\ prevF' = Absent /\ UNCHANGED <<stagedF, failedF>>
                /\ Go("rb_pr") /\ UNCHANGED <<jvars, rvars>> /\ MainOnly
RFpMark      == pc = "rb_pr" /\ SetM("previous_restored") /\ RJ
RFpError     == RLoop /\ mst = "failed_preserved"
                /\ ~(active # Absent /\ prevF = Absent /\ failedF # Absent)
                /\ ~(active = Absent /\ prevF # Absent /\ failedF # Absent) /\ RLayoutError
RPrDone      == RLoop /\ mst = "previous_restored"
                /\ Go("rb_receipt") /\ UNCHANGED <<jvars, rvars, fvars>> /\ MainOnly
RFault       == pc \in {"rb_loop", "rb_fp", "rb_pr", "rb_receipt"} /\ Fault     \* a rollback step, or the rolled_back write, fails
                /\ Go("rb_fail") /\ UNCHANGED <<jvars, rvars, fvars, gvars, qvars>>
RbFail ==                                \* E11 rollback_error (AP:206-215), or E10 when the apply called the rollback
    /\ pc = "rb_fail"
    /\ rst' = After(IF rbFrom = "run" THEN "E11" ELSE "E10", "failed")
    /\ Go("down") /\ UNCHANGED <<jvars, rid, fvars>> /\ MainOnly
RbReceipt ==                             \* E9 rollback_done (RS:579-590)
    /\ pc = "rb_receipt"
    /\ rst' = After("E9", "rolled_back")
    /\ Go("rb_rmfailed") /\ UNCHANGED <<jvars, rid, fvars>> /\ MainOnly
RbRmFailed ==
    /\ pc = "rb_rmfailed"
    /\ failedF' = Absent /\ UNCHANGED <<active, stagedF, prevF>>
    /\ Go("rb_rmmarker") /\ UNCHANGED <<jvars, rvars>> /\ MainOnly
RbRmMarker ==                            \* marker previous_restored -> (none); app.Run loops
    /\ pc = "rb_rmmarker"
    /\ mst' = "none" /\ mid' = 0 /\ mrp' = FALSE
    /\ Go("a_read") /\ UNCHANGED <<rvars, fvars>> /\ MainOnly

Crash ==                                 \* journal E6 crash: the process dies; disk stays
    /\ Up /\ crashes < MaxCrashes /\ crashes' = crashes + 1
    /\ pc' = "down" /\ restartReq' = FALSE /\ lock' = NoReq
    /\ rq' = [r \in Reqs |-> IF rq[r] \in {"idle", "done"} THEN rq[r] ELSE "dead"]
    /\ UNCHANGED <<jvars, rvars, fvars, gvars, rbFrom, layoutErr, rop, told, faults, hfails>>

Main == \/ Restart \/ Boot \/ ASweep \/ ARead \/ AE5
        \/ AStPrevious \/ AStInstalled \/ AStError \/ AStPoint \/ AStDiscard \/ AStCopy \/ ACopyEnd \/ AStRename
        \/ AStMark \/ APpInstalled \/ APpRename \/ APpMark \/ APpError \/ AAiVerify \/ AAiError \/ AE6 \/ AVerified \/ AFail
        \/ HealthOk \/ HealthFail \/ CMark \/ CReceipt \/ CCleanup \/ CRmMarker
        \/ RE8 \/ RStart \/ RRsPreserved \/ RRsRename \/ RRsMark \/ RRsError \/ RFpRestored \/ RFpRename \/ RFpMark \/ RFpError
        \/ RPrDone \/ RbFail \/ RbReceipt \/ RbRmFailed \/ RbRmMarker
MainFault == AE5Skip \/ AE6Skip \/ AFault \/ CReceiptFault \/ RE8Skip \/ RFault

Next == \/ Main \/ MainFault \/ Crash
        \/ \E r \in Reqs : Begin(r) \/ Busy(r) \/ ReqStep(r) \/ ReqFault(r)

\* Fair: the steps app.Run and a started request take by themselves.  Not
\* fair: a request arriving, a fault, a crash.
Spec == Init /\ [][Next]_vars /\ WF_vars(Main) /\ \A r \in Reqs : WF_vars(ReqStep(r))

-----------------------------------------------------------------------------
TypeOK ==
    /\ mst \in MStates /\ mid \in {0} \cup Ops /\ mrp \in BOOLEAN
    /\ rid \in {0} \cup Ops /\ rst \in RStates /\ (rid = 0 <=> rst = "none")
    /\ active \in Contents \cup {Absent, Partial} /\ stagedF \in Contents \cup {Absent, Partial}
    /\ prevF \in Contents \cup {Absent, Partial} /\ failedF \in Contents \cup {Absent, Partial}
    /\ base \in [Ops -> Contents \cup {Absent}] /\ nextId \in 1..(Cardinality(Reqs) + 1)
    /\ pc \in {"down", "serving", "a_sweep", "a_read", "a_e5", "a_loop", "a_copy", "a_pp", "a_ai", "a_e6", "a_fail",
               "g_health", "c_mark", "c_receipt", "c_cleanup", "c_rmmarker",
               "r_e8", "rb_loop", "rb_fp", "rb_pr", "rb_receipt", "rb_fail", "rb_rmfailed", "rb_rmmarker"}
    /\ rbFrom \in {"run", "apply"} /\ restartReq \in BOOLEAN /\ layoutErr \in BOOLEAN
    /\ lock \in Reqs \cup {NoReq}
    /\ rq \in [Reqs -> {"idle", "s_check", "s_receipt", "s_marker", "s_markfail", "s_accept", "x_receipt",
                        "x_rm", "s_respond", "k_validate", "k_restart", "k_fail", "done", "dead"}]
    /\ rop \in [Reqs -> {0} \cup Ops] /\ told \in [Reqs -> {"none", "202", "409", "500"}]
    /\ crashes \in 0..MaxCrashes /\ faults \in 0..MaxFaults /\ hfails \in 0..MaxHealthFails

\* The receipt on disk is the receipt of the restore the marker journals.
MarkerNamesReceipt == mst # "none" => rid = mid

\* With no restore in flight the receipt is settled: a client that polls it stops.
AtRestSettled == (pc = "serving" /\ mst = "none" /\ lock = NoReq) => rst \in Terminal \cup {"none"}

\* A settled receipt says what happened to the catalog.
TerminalTruthful ==
    /\ rst = "completed" => active = Snap(rid)
    /\ rst = "rolled_back" => active = base[rid]
    /\ (rst = "failed" /\ mst = "none") => active = base[rid]

\* restore-journal: the layout each marker state names, and no catalog is lost.
LayoutOK ==
    /\ active # Partial
    /\ active # Absent \/ prevF # Absent
    /\ mst \in {"active_installed", "verified", "completed"} => active = Snap(mid)
    /\ mst \notin {"none", "completed"} => (active = base[mid] \/ prevF = base[mid])
    /\ mst = "none" => (active # Absent /\ stagedF = Absent /\ prevF = Absent /\ failedF = Absent)

\* Recovery decides every layout a crash leaves (the E6 crash column).
RecoveryDecides == ~layoutErr

\* Every move of the receipt is a cell of the table in force.
ReceiptMoves ==
    [][ /\ (rid' = rid /\ rst' # rst) => \E e \in Events : rst' \in Cell(rst, e)
        /\ rid' # rid => (rst' = "staged" /\ "staged" \in Cell(rst, "E1")) ]_vars

\* The Terminal column: completed and rolled_back never change; failed never
\* changes once the marker is gone (amendment 026).
TerminalFinal ==
    [][ (rid' = rid /\ rst \in Terminal /\ ~(rst = "failed" /\ mst # "none")) => rst' = rst ]_vars
\* The Terminal column as written.
TerminalFinalAsWritten ==
    [][ (rid' = rid /\ rst \in Terminal) => rst' = rst ]_vars

\* Every restore ends: the marker goes and the receipt is settled.
EventuallyAtRest == <>[](mst = "none" /\ rst \in Terminal \cup {"none"})
=============================================================================
