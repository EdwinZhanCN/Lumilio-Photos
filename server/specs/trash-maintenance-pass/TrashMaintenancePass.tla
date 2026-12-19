-------------------------- MODULE TrashMaintenancePass --------------------------
(* The hourly trash maintenance loop: machine `trash-maintenance-pass`        *)
(* (migration/design/machines/trash-maintenance-pass.md), with what it needs  *)
(* of DESIGN 6.1 (generation fence), 6.5 (run.Group, wait.Signal), 8.1 to 8.3 *)
(* (run generation, startup order, shutdown) and of the three steps of a      *)
(* pass: journal recovery, the trash rebuild, expiry.                         *)
(*                                                                            *)
(* One action is one atomic step of the implementation: one View, one writer  *)
(* transaction, one claim (cell.Do), one handle-window file step, one         *)
(* Signal.Wait that returns.  What is folded is listed in README.md.          *)
EXTENDS Naturals, FiniteSets

CONSTANTS
    Items,          \* trash records / entries of one Repository
    NoItem,
    Journaled,      \* at start: the entry of a Delete journal a dead process left `running`
    Inherited,      \* at start: a record in the trash the catalog does not know
    Expired,        \* at start: a trashed entry, unheld, past the cutoff
    HeldRows,       \* at start: a trashed entry with a hold
    StartOnline,    \* reachability of the Repository at the first start (a set of BOOLEAN)
    MaxFlips,       \* the Repository goes away or comes back
    MaxFaults,      \* catalog steps of the loop that fail for no reason of the model (deadline, I/O)
    MaxRestores,    \* HTTP Restores
    MaxCrashes,     \* process deaths (M6)
    MaxRestarts,    \* generations that follow a shutdown in the same process (8.1)
    AllowStop,      \* the server context is cancelled (M5)
    TicksBounded, MaxTicks,   \* FALSE: the ticker fires without bound
    Fence           \* FALSE: DESIGN 8.3 as written (a loop that has not returned is abandoned);
                    \* TRUE: a generation ends only when its maintenance loop has returned (amendment 070)

ASSUME /\ Journaled \cup Inherited \cup Expired \cup HeldRows = Items
       /\ Fence \in BOOLEAN /\ AllowStop \in BOOLEAN /\ TicksBounded \in BOOLEAN

VARIABLES
    row,      \* catalog: "present", "trashed" (unheld, past the cutoff), "held", "none" (no row), "purged"
    jr,       \* catalog: the Delete journal that names the entry: "none", "running", "done"
    dup,      \* catalog: records that have a second row (INV-31)
    names,    \* disk: where the file is: a subset of {"tree", "trash"}
    online,   \* the Repository is reachable
    claim,    \* trash claims of this generation: "free", "pass", "restore"
    pc,       \* the loop of this generation
    cur,      \* the item the loop holds
    mv,       \* recovery's evidence: the move happened
    todo,     \* what the step listed and has not tried
    seen,     \* the records the rebuild read
    sig,      \* the tick: one wait.Signal (a latch; QUESTIONS E277)
    owed,     \* ghost: a tick has fired since the last pass began
    stop,     \* the generation's stop is raised
    booted,   \* startup step 5 is done; loops and HTTP may run
    z,        \* the loop a generation abandoned (8.3): [pc, cur, todo]
    rs, rsi,  \* an HTTP Restore: "idle", "claimed", "linked", "moved"
    flips, faults, restores, crashes, restarts, ticks

catVars  == <<row, jr, dup>>
loopVars == <<pc, cur, mv, todo, seen>>
cnt      == <<flips, faults, restores, crashes, restarts>>
vars == <<row, jr, dup, names, online, claim, pc, cur, mv, todo, seen, sig, owed, stop, booted,
          z, rs, rsi, flips, faults, restores, crashes, restarts, ticks>>

NoZ == [pc |-> "none", cur |-> NoItem, todo |-> {}]

RecPcs == {"rec_list", "rec_claim", "rec_file", "rec_commit"}
AdPcs  == {"ad_check", "ad_read", "ad_commit"}
ExPcs  == {"ex_list", "ex_claim", "ex_reread", "ex_unlink", "ex_commit"}
Pcs    == {"not_started", "idle", "stopped"} \cup RecPcs \cup AdPcs \cup ExPcs

\* The state of the table.
State(p) == CASE p = "not_started" -> "not_started"
              [] p \in RecPcs -> "pass_recover"
              [] p \in AdPcs  -> "pass_reconcile"
              [] p \in ExPcs  -> "pass_expire"
              [] p = "idle"   -> "idle"
              [] OTHER        -> "stopped"

\* Where a step that ends (M2 step_ok, M3 step_error) leaves the loop.
After(p) == CASE p \in RecPcs -> "ad_check"
              [] p \in AdPcs  -> "ex_list"
              [] OTHER        -> "idle"

\* What a handle window sees of an item: nothing when the Repository is away.
Vis(i) == IF online THEN names[i] ELSE {}
\* Recovery of a Delete (legacy: trash/recover.go:110-131, `locate`): a file at
\* its destination was moved; found under both names it keeps the destination.
Moved(n)   == "trash" \in n
Located(n) == IF "trash" \in n THEN {"trash"} ELSE n

Free(i)    == claim[i] = "free"
Release(i) == claim' = [claim EXCEPT ![i] = "free"]

Init ==
    /\ row = [i \in Items |-> IF i \in Journaled THEN "present" ELSE IF i \in Inherited THEN "none"
                              ELSE IF i \in Expired THEN "trashed" ELSE "held"]
    /\ jr = [i \in Items |-> IF i \in Journaled THEN "running" ELSE "none"]
    /\ dup = {}
    /\ names \in [Items -> {{"tree"}, {"trash"}, {"tree", "trash"}}]
    /\ \A i \in Items : i \notin Journaled => names[i] = {"trash"}
    /\ online \in StartOnline
    /\ claim = [i \in Items |-> "free"]
    /\ pc = "not_started" /\ cur = NoItem /\ mv = FALSE /\ todo = {} /\ seen = {}
    /\ sig = FALSE /\ owed = FALSE /\ stop = FALSE /\ booted = FALSE
    /\ z = NoZ /\ rs = "idle" /\ rsi = NoItem
    /\ flips = 0 /\ faults = 0 /\ restores = 0 /\ crashes = 0 /\ restarts = 0 /\ ticks = 0

-----------------------------------------------------------------------------
(* Startup of a generation (8.2).                                             *)

\* Step 5: the startup Recover, before loops and HTTP (legacy: app.go:689).  A
\* journal whose Repository is away waits (for the hourly pass).
Boot ==
    /\ ~booted
    /\ names' = [i \in Items |-> IF jr[i] = "running" /\ online THEN Located(names[i]) ELSE names[i]]
    /\ row' = [i \in Items |-> IF jr[i] = "running" /\ online /\ Moved(names[i]) THEN "trashed" ELSE row[i]]
    /\ jr' = [i \in Items |-> IF jr[i] = "running" /\ online THEN "done" ELSE jr[i]]
    /\ booted' = TRUE
    /\ UNCHANGED <<dup, online, claim, loopVars, sig, owed, stop, z, rs, rsi, cnt, ticks>>

-----------------------------------------------------------------------------
(* The loop: run.Group.Go("trash-maintenance", f).                            *)

\* M1 start: step 8.  The loop checks its stop before the first pass (E276).
LStart ==
    /\ booted /\ pc = "not_started"
    /\ ~stop                                                               \* G3 stop checked before the first pass
    /\ pc' = "rec_list"
    /\ UNCHANGED <<catVars, names, online, claim, cur, mv, todo, seen, sig, owed, stop, booted, z, rs, rsi, cnt, ticks>>

\* not_started x M5 -> stopped.
LStartStopped ==
    /\ booted /\ pc = "not_started" /\ stop
    /\ pc' = "stopped"
    /\ UNCHANGED <<catVars, names, online, claim, cur, mv, todo, seen, sig, owed, stop, booted, z, rs, rsi, cnt, ticks>>

\* idle x M4 -> pass_recover: Signal.Wait returns for the tick.
LWaitTick ==
    /\ pc = "idle" /\ sig
    /\ sig' = FALSE /\ owed' = FALSE
    /\ pc' = "rec_list"                                                    \* G4 a pass begins with recovery
    /\ UNCHANGED <<catVars, names, online, claim, cur, mv, todo, seen, stop, booted, z, rs, rsi, cnt, ticks>>

\* idle x M5 -> stopped: Signal.Wait returns for the stop.
LWaitStop ==
    /\ pc = "idle" /\ stop
    /\ pc' = "stopped"
    /\ UNCHANGED <<catVars, names, online, claim, cur, mv, todo, seen, sig, owed, stop, booted, z, rs, rsi, cnt, ticks>>

\* M4 tick: the hourly ticker.  Notify latches whether or not the loop waits
\* (pass_* x M4: "tick buffered"); a second tick changes nothing (E277).
Tick ==
    /\ booted /\ pc \notin {"not_started", "stopped"}
    /\ ~TicksBounded \/ ticks < MaxTicks
    /\ sig' = TRUE                                                         \* G1 the tick is a latch
    /\ owed' = TRUE
    /\ ticks' = IF TicksBounded THEN ticks + 1 ELSE ticks
    /\ UNCHANGED <<catVars, names, online, claim, loopVars, stop, booted, z, rs, rsi, cnt>>

\* A catalog step of the pass is refused: its deadline is the stop (6.5), or a
\* fault.  The step ends (M3 step_error); the pass goes on with the next step.
StepFail ==
    /\ pc \in {"rec_list", "ad_check", "ad_commit", "ex_list", "ex_reread", "ex_commit"}
    /\ stop \/ faults < MaxFaults
    /\ faults' = IF stop THEN faults ELSE faults + 1
    /\ claim' = IF cur # NoItem THEN [claim EXCEPT ![cur] = "free"] ELSE claim
    /\ pc' = After(pc)                                                     \* G2 an error never ends the loop
    /\ cur' = NoItem /\ todo' = {} /\ seen' = {} /\ mv' = FALSE
    /\ UNCHANGED <<catVars, names, online, sig, owed, stop, booted, z, rs, rsi, flips, restores, crashes, restarts, ticks>>

\* --- step 1: Recover (legacy: trash/recover.go:33-59) ---
RecList ==
    /\ pc = "rec_list" /\ ~stop
    /\ todo' = {i \in Items : jr[i] = "running"}
    /\ pc' = "rec_claim"
    /\ UNCHANGED <<catVars, names, online, claim, cur, mv, seen, sig, owed, stop, booted, z, rs, rsi, cnt, ticks>>

\* The journal's claims, or errInFlight (skipped); the list ends: M2 or M3.
RecClaim ==
    /\ pc = "rec_claim"
    /\ IF todo = {}
       THEN pc' = "ad_check" /\ UNCHANGED <<claim, cur, todo>>
       ELSE \E i \in todo :
              /\ todo' = todo \ {i}
              /\ IF Free(i)
                 THEN claim' = [claim EXCEPT ![i] = "pass"] /\ cur' = i /\ pc' = "rec_file"
                 ELSE UNCHANGED <<claim, cur, pc>>
    /\ UNCHANGED <<catVars, names, online, mv, seen, sig, owed, stop, booted, z, rs, rsi, cnt, ticks>>

\* The handle window: the evidence and the duplicate link.  A Repository that
\* is away makes the operation wait for the next pass.
RecFile ==
    /\ pc = "rec_file"
    /\ IF ~online                                                          \* G9 an offline Repository's journal waits
       THEN /\ Release(cur) /\ cur' = NoItem /\ pc' = "rec_claim"
            /\ UNCHANGED <<names, mv>>
       ELSE /\ mv' = Moved(Vis(cur))
            /\ names' = [names EXCEPT ![cur] = Located(Vis(cur)) \cup (names[cur] \ Vis(cur))]
            /\ pc' = "rec_commit"
            /\ UNCHANGED <<claim, cur>>
    /\ UNCHANGED <<catVars, online, todo, seen, sig, owed, stop, booted, z, rs, rsi, cnt, ticks>>

\* One transaction: the entry is trashed when the file was moved; the journal ends.
RecCommit ==
    /\ pc = "rec_commit" /\ ~stop
    /\ row' = [row EXCEPT ![cur] = IF mv THEN "trashed" ELSE @]
    /\ jr' = [jr EXCEPT ![cur] = "done"]
    /\ Release(cur) /\ cur' = NoItem /\ mv' = FALSE /\ pc' = "rec_claim"
    /\ UNCHANGED <<dup, names, online, todo, seen, sig, owed, stop, booted, z, rs, rsi, cnt, ticks>>

\* The transaction is refused: the operation is left for the next recovery and
\* the list goes on (legacy: trash/recover.go:50-55).
RecCommitFail ==
    /\ pc = "rec_commit"
    /\ stop \/ faults < MaxFaults
    /\ faults' = IF stop THEN faults ELSE faults + 1
    /\ Release(cur) /\ cur' = NoItem /\ mv' = FALSE /\ pc' = "rec_claim"
    /\ UNCHANGED <<catVars, names, online, todo, seen, sig, owed, stop, booted, z, rs, rsi, flips, restores, crashes, restarts, ticks>>

\* --- step 2: ReconcileAll, of which the trash rebuild (legacy: trash/rebuild.go:51-91) ---
\* The View of the journals: an open journal makes the rebuild a no-op.
AdCheck ==
    /\ pc = "ad_check" /\ ~stop
    /\ pc' = IF /\ online
                /\ \A i \in Items : jr[i] # "running"                      \* G5 no rebuild beside an open journal
             THEN "ad_read" ELSE "ex_list"
    /\ UNCHANGED <<catVars, names, online, claim, cur, mv, todo, seen, sig, owed, stop, booted, z, rs, rsi, cnt, ticks>>

\* The sidecars whose file exists and whose id no action holds.
AdRead ==
    /\ pc = "ad_read"
    /\ IF online
       THEN seen' = {i \in Items : "trash" \in names[i] /\ Free(i)} /\ pc' = "ad_commit"
       ELSE seen' = {} /\ pc' = "ex_list"
    /\ UNCHANGED <<catVars, names, online, claim, cur, mv, todo, sig, owed, stop, booted, z, rs, rsi, cnt, ticks>>

\* The adopt transaction: a trash id the catalog does not know is inserted,
\* held.  A row that is still `present` does not know its record's id: its
\* record would get a second row.  (A record whose file is gone by now is
\* skipped: the remedy of amendment 018.)
AdCommit ==
    /\ pc = "ad_commit" /\ ~stop
    /\ row' = [i \in Items |-> IF i \in seen /\ row[i] = "none" /\ "trash" \in names[i]
                               THEN "held"                                 \* G10 inherited Trash is held
                               ELSE row[i]]
    /\ dup' = dup \cup {i \in seen : row[i] = "present" /\ "trash" \in names[i]}
    /\ seen' = {} /\ pc' = "ex_list"
    /\ UNCHANGED <<jr, names, online, claim, cur, mv, todo, sig, owed, stop, booted, z, rs, rsi, cnt, ticks>>

\* --- step 3: Expire (legacy: trash/purge.go:46-96) ---
ExList ==
    /\ pc = "ex_list" /\ ~stop
    /\ IF online
       THEN /\ todo' = {i \in Items : /\ row[i] \in {"trashed", "held"}
                                      /\ row[i] # "held"}                  \* G7 a held entry is not listed
            /\ pc' = "ex_claim"
       ELSE todo' = {} /\ pc' = "idle"
    /\ UNCHANGED <<catVars, names, online, claim, cur, mv, seen, sig, owed, stop, booted, z, rs, rsi, cnt, ticks>>

\* The entry's claims, or the entry is left for the next pass (trash-purge P10).
ExClaim ==
    /\ pc = "ex_claim"
    /\ IF todo = {}
       THEN pc' = "idle" /\ UNCHANGED <<claim, cur, todo>>
       ELSE \E i \in todo :
              /\ todo' = todo \ {i}
              /\ IF Free(i)                                                \* G6 a held key is not taken
                 THEN claim' = [claim EXCEPT ![i] = "pass"] /\ cur' = i /\ pc' = "ex_reread"
                 ELSE UNCHANGED <<claim, cur, pc>>
    /\ UNCHANGED <<catVars, names, online, mv, seen, sig, owed, stop, booted, z, rs, rsi, cnt, ticks>>

\* The row read again under the claim (trash-purge P12): still a trashed entry
\* at the listed revision.  The hold is not read again.
ExReread ==
    /\ pc = "ex_reread" /\ ~stop
    /\ IF row[cur] \in {"trashed", "held"}                                 \* G8 the row is still what was listed
       THEN pc' = "ex_unlink" /\ UNCHANGED <<claim, cur>>
       ELSE Release(cur) /\ cur' = NoItem /\ pc' = "ex_claim"
    /\ UNCHANGED <<catVars, names, online, mv, todo, seen, sig, owed, stop, booted, z, rs, rsi, cnt, ticks>>

\* The file leaves the trash; a Repository that went away ends this entry.
ExUnlink ==
    /\ pc = "ex_unlink"
    /\ IF online
       THEN names' = [names EXCEPT ![cur] = @ \ {"trash"}] /\ pc' = "ex_commit" /\ UNCHANGED <<claim, cur>>
       ELSE Release(cur) /\ cur' = NoItem /\ pc' = "ex_claim" /\ UNCHANGED names
    /\ UNCHANGED <<catVars, online, mv, todo, seen, sig, owed, stop, booted, z, rs, rsi, cnt, ticks>>

\* The purge transaction (INV-34: after the unlink).
ExCommit ==
    /\ pc = "ex_commit" /\ ~stop
    /\ row' = [row EXCEPT ![cur] = "purged"]
    /\ Release(cur) /\ cur' = NoItem /\ pc' = "ex_claim"
    /\ UNCHANGED <<jr, dup, names, online, mv, todo, seen, sig, owed, stop, booted, z, rs, rsi, cnt, ticks>>

LoopStep == \/ LStart \/ LStartStopped \/ LWaitTick \/ LWaitStop
            \/ RecList \/ RecClaim \/ RecFile \/ RecCommit
            \/ AdCheck \/ AdRead \/ AdCommit
            \/ ExList \/ ExClaim \/ ExReread \/ ExUnlink \/ ExCommit
LoopAny == LoopStep \/ StepFail \/ RecCommitFail

-----------------------------------------------------------------------------
(* Beside the loop.                                                           *)

\* An HTTP Restore of a trashed entry: claims (and journal), the two halves
\* of MoveNoReplace, the commit.
RsBegin(i) ==
    /\ booted /\ ~stop /\ online /\ rs = "idle" /\ restores < MaxRestores
    /\ row[i] \in {"trashed", "held"} /\ "trash" \in names[i] /\ Free(i)
    /\ claim' = [claim EXCEPT ![i] = "restore"]
    /\ rs' = "claimed" /\ rsi' = i /\ restores' = restores + 1
    /\ UNCHANGED <<catVars, names, online, loopVars, sig, owed, stop, booted, z, flips, faults, crashes, restarts, ticks>>

RsLink ==
    /\ rs = "claimed"
    /\ IF "trash" \in names[rsi] /\ "tree" \notin names[rsi]
       THEN names' = [names EXCEPT ![rsi] = @ \cup {"tree"}] /\ rs' = "linked" /\ UNCHANGED <<claim, rsi>>
       ELSE Release(rsi) /\ rs' = "idle" /\ rsi' = NoItem /\ UNCHANGED names
    /\ UNCHANGED <<catVars, online, loopVars, sig, owed, stop, booted, z, cnt, ticks>>

RsUnlink ==
    /\ rs = "linked"
    /\ names' = [names EXCEPT ![rsi] = @ \ {"trash"}]
    /\ rs' = "moved"
    /\ UNCHANGED <<catVars, online, claim, loopVars, sig, owed, stop, booted, z, rsi, cnt, ticks>>

RsCommit ==
    /\ rs = "moved"
    /\ row' = [row EXCEPT ![rsi] = "present"]
    /\ Release(rsi) /\ rs' = "idle" /\ rsi' = NoItem
    /\ UNCHANGED <<jr, dup, names, online, loopVars, sig, owed, stop, booted, z, cnt, ticks>>

RestoreStep == RsLink \/ RsUnlink \/ RsCommit

\* The Repository goes away or comes back (not inside a Restore's move).
Reach ==
    /\ flips < MaxFlips /\ rs = "idle"
    /\ online' = ~online /\ flips' = flips + 1
    /\ UNCHANGED <<catVars, names, claim, loopVars, sig, owed, stop, booted, z, rs, rsi, faults, restores, crashes, restarts, ticks>>

\* M5 ctx_done: shutdown of the generation begins (8.3).
StopReq ==
    /\ AllowStop /\ booted /\ ~stop
    /\ stop' = TRUE
    /\ UNCHANGED <<catVars, names, online, claim, loopVars, sig, owed, booted, z, rs, rsi, cnt, ticks>>

\* M6 process_crash: memory is lost, the abandoned loop with it.
Crash ==
    /\ crashes < MaxCrashes /\ rs = "idle"
    /\ crashes' = crashes + 1
    /\ claim' = [i \in Items |-> "free"]
    /\ pc' = "not_started" /\ cur' = NoItem /\ mv' = FALSE /\ todo' = {} /\ seen' = {}
    /\ sig' = FALSE /\ owed' = FALSE /\ stop' = FALSE /\ booted' = FALSE /\ z' = NoZ
    /\ UNCHANGED <<catVars, names, online, rs, rsi, flips, faults, restores, restarts, ticks>>

\* The generation ends and the next begins in the same process (8.1): a new
\* loop, a new signal, new claims.  8.3 as written abandons a loop that has
\* not returned; what it can still do is in the Z actions.
Restart ==
    /\ stop /\ rs = "idle" /\ restarts < MaxRestarts /\ z = NoZ
    /\ Fence => pc = "stopped"                                             \* amendment 070
    /\ restarts' = restarts + 1
    /\ z' = IF pc \in {"rec_claim", "rec_file", "ex_unlink"}
            THEN [pc |-> pc, cur |-> cur, todo |-> todo] ELSE NoZ
    /\ claim' = [i \in Items |-> "free"]
    /\ pc' = "not_started" /\ cur' = NoItem /\ mv' = FALSE /\ todo' = {} /\ seen' = {}
    /\ sig' = FALSE /\ owed' = FALSE /\ stop' = FALSE /\ booted' = FALSE
    /\ UNCHANGED <<catVars, names, online, rs, rsi, flips, faults, restores, crashes, ticks>>

\* The abandoned loop.  Its writer is stopped and its catalog is closed (the
\* fence, 6.1): every View and transaction is refused.  Its claims are in the
\* claim set of its own generation, which nobody else reads.  Its file steps
\* are not fenced.
ZRecClaim ==
    /\ z.pc = "rec_claim" /\ z.todo # {}
    /\ \E i \in z.todo : z' = [pc |-> "rec_file", cur |-> i, todo |-> z.todo \ {i}]
    /\ UNCHANGED <<catVars, names, online, claim, loopVars, sig, owed, stop, booted, rs, rsi, cnt, ticks>>

ZRecFile ==
    /\ z.pc = "rec_file" /\ online
    /\ names' = [names EXCEPT ![z.cur] = Located(@)]
    /\ z' = NoZ
    /\ UNCHANGED <<catVars, online, claim, loopVars, sig, owed, stop, booted, rs, rsi, cnt, ticks>>

ZUnlink ==
    /\ z.pc = "ex_unlink" /\ online
    /\ names' = [names EXCEPT ![z.cur] = @ \ {"trash"}]
    /\ z' = NoZ
    /\ UNCHANGED <<catVars, online, claim, loopVars, sig, owed, stop, booted, rs, rsi, cnt, ticks>>

ZEnd ==
    /\ z # NoZ
    /\ z' = NoZ
    /\ UNCHANGED <<catVars, names, online, claim, loopVars, sig, owed, stop, booted, rs, rsi, cnt, ticks>>

Next == \/ Boot \/ LoopAny \/ Tick
        \/ \E i \in Items : RsBegin(i)
        \/ RestoreStep \/ Reach \/ StopReq \/ Crash \/ Restart
        \/ ZRecClaim \/ ZRecFile \/ ZUnlink \/ ZEnd

Spec == Init /\ [][Next]_vars
LiveSpec == Spec /\ WF_vars(LoopAny) /\ WF_vars(Tick) /\ WF_vars(Boot) /\ WF_vars(RestoreStep)

-----------------------------------------------------------------------------
(* Checks.                                                                    *)

TypeOK ==
    /\ row \in [Items -> {"present", "trashed", "held", "none", "purged"}]
    /\ jr \in [Items -> {"none", "running", "done"}]
    /\ dup \subseteq Items
    /\ names \in [Items -> SUBSET {"tree", "trash"}]
    /\ online \in BOOLEAN
    /\ claim \in [Items -> {"free", "pass", "restore"}]
    /\ pc \in Pcs /\ cur \in Items \cup {NoItem} /\ mv \in BOOLEAN
    /\ todo \subseteq Items /\ seen \subseteq Items
    /\ sig \in BOOLEAN /\ owed \in BOOLEAN /\ stop \in BOOLEAN /\ booted \in BOOLEAN
    /\ z \in [pc : {"none", "rec_claim", "rec_file", "ex_unlink"}, cur : Items \cup {NoItem}, todo : SUBSET Items]
    /\ rs \in {"idle", "claimed", "linked", "moved"} /\ rsi \in Items \cup {NoItem}

\* INV-32: a key has one owner in the process, and each action holds what it works on.
ZHolds == IF z.pc \in {"rec_file", "ex_unlink"} THEN {z.cur} ELSE {}
ClaimsOwned ==
    /\ \A i \in ZHolds : Free(i)
    /\ cur # NoItem => claim[cur] = "pass"
    /\ rs # "idle" => claim[rsi] = "restore"
    /\ \A i \in Items : claim[i] = "pass" => cur = i
    /\ \A i \in Items : claim[i] = "restore" => rsi = i

\* A file that is not due is somewhere: only an unheld trashed entry past its
\* retention may have none (INV-27, INV-29, INV-30, INV-35).
FileKept == \A i \in Items : row[i] \in {"present", "held", "none"} => names[i] # {}

\* "Never left under two names" (legacy: trash/recover.go:25-27): only inside a move.
TwoNamesOnlyMidMove ==
    \A i \in Items : names[i] = {"tree", "trash"} => jr[i] = "running" \/ (rs = "linked" /\ rsi = i)

\* A `present` row whose file is in the trash is the entry of a running journal.
TrashedFileKnown ==
    \A i \in Items : row[i] = "present" /\ "trash" \in names[i] => jr[i] = "running"

\* INV-31: one row per trash record.
OneRowPerRecord == dup = {}

\* INV-34: purged after the unlink.
PurgedFileGone == \A i \in Items : row[i] = "purged" => "trash" \notin names[i]

\* idle x M4, pass_* x M4: a tick that fired is a pass that will begin.
NoLostTick == owed /\ pc # "stopped" => sig

NewGeneration == booted /\ ~booted'

\* The state moves only along the cells of the table.
TableConformance ==
    [][LET s == State(pc) t == State(pc') IN
        \/ s = t
        \/ NewGeneration /\ t = "not_started"                               \* M6; a new instance (8.1)
        \/ s = "not_started" /\ t = "pass_recover" /\ ~stop                  \* M1 (and the resolved cell: not after M5)
        \/ s = "not_started" /\ t = "stopped" /\ stop                        \* M5
        \/ s = "pass_recover" /\ t = "pass_reconcile"                        \* M2, M3
        \/ s = "pass_reconcile" /\ t = "pass_expire"
        \/ s = "pass_expire" /\ t = "idle"
        \/ s = "idle" /\ t = "pass_recover" /\ sig                           \* M4
        \/ s = "idle" /\ t = "stopped" /\ stop                               \* M5
      ]_vars

\* The latch goes down only by the wait that begins a pass, or with its generation.
SignalKept == [][sig /\ ~sig' => (pc = "idle" /\ pc' = "rec_list") \/ NewGeneration]_vars

FileLeaves ==
    \A i \in Items :
        /\ ("trash" \in names[i] /\ "trash" \notin names'[i]) =>
              \/ rs = "linked" /\ rsi = i /\ rs' = "moved"                  \* a Restore's move, under its claim
              \/ /\ pc = "ex_unlink" /\ cur = i /\ pc' = "ex_commit"        \* expiry, under its claim,
                 /\ claim[i] = "pass" /\ row[i] = "trashed"                 \* of an unheld entry past the cutoff
        /\ ("tree" \in names[i] /\ "tree" \notin names'[i]) =>
              /\ jr[i] = "running"                                          \* recovery's duplicate link only
              /\ (pc = "rec_file" /\ cur = i /\ claim[i] = "pass") \/ (~booted /\ booted')

RowMoves ==
    \A i \in Items :
        row'[i] # row[i] => <<row[i], row'[i]>> \in
            {<<"none", "held">>, <<"present", "trashed">>, <<"trashed", "present">>,
             <<"held", "present">>, <<"trashed", "purged">>}

\* No step of the pass touches a Repository that is away.
OfflineUntouched == ~online => names' = names

Conformance == [][FileLeaves /\ RowMoves /\ OfflineUntouched]_vars

\* Liveness.  Once the Repository is back for good: no journal stays running,
\* no record stays unknown, no expired entry stays.
JournalSettles   == <>[](online => \A i \in Items : jr[i] # "running")
InheritedAdopted == <>[](online => \A i \in Items : row[i] # "none")
ExpiredGoes      == <>[](online => \A i \in Items : row[i] # "trashed")
\* M5: a stop that is raised ends the loop.
StopStops == stop ~> (pc = "stopped" \/ ~stop)
=============================================================================
