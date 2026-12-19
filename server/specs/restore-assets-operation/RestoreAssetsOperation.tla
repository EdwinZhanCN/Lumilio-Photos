----------------------- MODULE RestoreAssetsOperation -----------------------
(* The machine `restore-assets-operation`
   (migration/design/machines/restore-assets-operation.md): one Restore
   request as the statements it will be made of (trash-claim calls, one
   catalog View, file operations of `repofs`, writer transactions), its
   journal row, the recovery pass (startup and hourly) that reconciles a
   journal left `running`, and what runs beside them: the user's file
   manager at the restored paths, a Delete that trashes the file again (one
   step here; specs/trash-assets-operation/ has its statements), a
   Repository that stops admitting file operations, another trash action
   that holds a claim, and the process dying at any step.

   One action is one atomic step: one claim call (trash-claim K1, K2), one
   read (catalog.View), one file operation (the link and the unlink of a
   move are two: a crash falls between them), one writer transaction, or
   the crash.  Citations: T = legacy server/internal/storage/trash/,
   L = legacy server/internal/storage/scan/lifecycle.go,
   Qo = legacy server/internal/catalog/repo/queries/lifecycle_operations.sql. *)
EXTENDS Naturals, FiniteSets

CONSTANTS
    NEnt,         \* files at the start, each `trashed`, each the one file of its Asset
    MaxReq,       \* Restore requests; each may open one journal
    MaxAbandon,   \* requests that end early with their journal running (R7, R9, R14, a failed failure write)
    MaxCrash,     \* crashes (R10)
    MaxDown,      \* times the Repository stops admitting file operations (offline, a barrier; R4, R9, R12)
    MaxPut,       \* files the user puts at a path that is free
    MaxRemove,    \* files the user removes from a path
    MaxRecFault,  \* recovery transactions that fail
    MaxPass,      \* hourly recovery passes; 0 = no bound
    MaxRetrash,   \* Deletes of a restored file (trash-assets-operation, in one step)
    Others,       \* TRUE: another trash action (Delete, delete permanently) may hold an Asset
    Moved,        \* when recovery counts a move as done: "any" = the decision table with the old `locate`
                  \* (any file at the restored path, T:recover.go:111-136), "left" = amendment 016 (and the
                  \* file has left the trash, or the two names are one file)
    Exclusive,    \* TRUE = amendment 051: a Restore or a Delete is refused while a running Restore journal
                  \* names one of its entries; FALSE = as written (the claims are all that excludes)
    Back,         \* the file a rollback puts back into the trash: "any" = as written (whatever is at the restored
                  \* path, T:restore.go:269), "own" = amendment 052 (only the file the move took out)
    FinishMode,   \* the trash records recovery removes: "all" = as written (`catalog_committed`: the record of
                  \* every move, audit `succeeded`; the other phases: of the moves it counted as moved),
                  \* "moved" = amendment 050 (every move, and only a record with no file at its trash path)
    Refusal       \* a rollback or cleanup step the Repository refuses: "cited" = the old code's `continue` and
                  \* `_ =` (T:restore.go:257-275, T:delete.go:295-302; QUESTIONS E234), "defer" = amendment 040
                  \* (the journal stays running)

Entries == 1..NEnt                                \* an entry, its Asset and its original path
Paths == 1..2                                     \* 1 the original path, 2 `name (restored).ext` (INV-28)
Jids == 1..MaxReq
Tids == 1..(NEnt * (1 + MaxRetrash))              \* 1..NEnt at the start; a Delete mints the next (uuid.New)
EntOf(t) == ((t - 1) % NEnt) + 1
Min(S) == CHOOSE x \in S : \A y \in S : x <= y
Max(S) == CHOOSE x \in S : \A y \in S : y <= x

VARIABLES
    ent,      \* repository_entries: the row of each entry (state, trash id, the path it is present at)
    at,       \* the file at each path of each entry: 0 none, 1 the file of the start, 2 a file the user put there
    usr,      \* what the user did at the paths of an entry: a file put, the files removed
    tr,       \* the trash record of each trash id: the file, its directory, its info sidecar
    jr,       \* trash_operations: the journal rows (phase, payload: restored path and trash id per move, audit)
    rq,       \* the Restore request in flight
    rc,       \* the recovery pass in flight
    claims,   \* trash-claim: pairs <<key, owner>>
    up,       \* the Repository admits file operations
    boot,     \* the process is starting: nothing but recovery runs (DESIGN 8.2 step 5)
    cnt       \* bounds of the model

catv == <<ent, jr>>
diskv == <<at, tr>>
vars == <<ent, at, usr, tr, jr, rq, rc, claims, up, boot, cnt>>

None == [e \in Entries |-> 0]
NoRec == [file |-> 0, dir |-> FALSE, info |-> FALSE]
NoJr == [ph |-> "none", tg |-> None, tid |-> None, audit |-> "none"]
Idle == [pc |-> "idle", sel |-> {}, tid |-> None, tg |-> None, j |-> 0, i |-> 0]
RIdle == [pc |-> "idle", todo |-> {}, seen |-> [j \in Jids |-> "none"], j |-> 0, i |-> 0, moved |-> {},
          clean |-> {}, br |-> "a"]

Init ==
    /\ ent = [e \in Entries |-> [st |-> "trashed", tid |-> e, k |-> 0]]
    /\ at = [e \in Entries |-> [k \in Paths |-> 0]]
    /\ usr = [e \in Entries |-> [put |-> FALSE, rm |-> {}]]
    /\ tr = [t \in Tids |-> IF t <= NEnt THEN [file |-> 1, dir |-> TRUE, info |-> TRUE] ELSE NoRec]
    /\ jr = [j \in Jids |-> NoJr]
    /\ rq = Idle
    /\ rc = RIdle
    /\ claims = {}
    /\ up = TRUE
    /\ boot = FALSE
    /\ cnt = [reqs |-> 0, abandons |-> 0, crashes |-> 0, downs |-> 0, puts |-> 0, removes |-> 0,
              rfaults |-> 0, passes |-> 0, retrash |-> 0]

Bump(f) == cnt' = [cnt EXCEPT ![f] = @ + 1]

Running(j) == jr[j].ph \in {"prepared", "applied", "committed"}
Mv(j) == {e \in Entries : jr[j].tg[e] # 0}                    \* the moves of the payload
Plan(r) == {e \in Entries : r.tid[e] # 0}
RowNames(t) == ent[EntOf(t)].st = "trashed" /\ ent[EntOf(t)].tid = t
Named(t) == \E j \in Jids : Running(j) /\ jr[j].tid[EntOf(t)] = t

----------------------------------------------------------------------------
(* trash-claim: every key or none (K1); the release drops what the owner took (K2) *)

AKeys(A) == {<<"asset", a>> : a \in A}
EKeys(f) == UNION {{<<"entry", e>>, <<"trash", f[e]>>} : e \in {x \in Entries : f[x] # 0}}
JKeys(j) == AKeys(Mv(j)) \cup EKeys(jr[j].tid)                \* claimJournal, T:recover.go:79-94, :208-216
Held == {c[1] : c \in claims}
Free(K) == K \cap Held = {}
Taken(K, o) == claims \cup {<<k, o>> : k \in K}
Dropped(o) == {c \in claims : c[2] # o}

----------------------------------------------------------------------------
(* repository-entry C2 for the moves S of journal j, inside the caller's transaction (L:102-160):
   a trashed row becomes present at the restored path, its trash id cleared.  Any other state: refused. *)

DoC2(j, S) ==
    ent' = [e \in Entries |->
              IF e \in S /\ ent[e].st = "trashed"
              THEN [st |-> "present", tid |-> 0, k |-> jr[j].tg[e]]
              ELSE ent[e]]

\* RemovePrivate of a trash directory is not recursive: a directory with its file in it stays.
RmDir(t) == [tr EXCEPT ![t].dir = IF tr[t].file = 0 THEN FALSE ELSE @]
\* A rollback or cleanup step the Repository refuses.  As cited the error is dropped and the action goes on
\* to `otherwise`; with amendment 040 it ends and the journal stays running for recovery.
Refused(r, rel, otherwise) == IF Refusal = "defer" THEN [r EXCEPT !.pc = rel] ELSE otherwise

----------------------------------------------------------------------------
(* The Restore request (T:restore.go:63-195), as the step list of DESIGN 6.8. *)

\* K1 on the selected Assets, before their entries are read.  (none) x R13: busy, nothing changes.
SStart(S) ==
    /\ ~boot /\ rq.pc = "idle" /\ cnt.reqs < MaxReq
    /\ S \in (SUBSET Entries) \ {{}}
    /\ IF Free(AKeys(S))                                                  \* G10 a held Asset is not taken
       THEN /\ claims' = Taken(AKeys(S), "s")
            /\ rq' = [Idle EXCEPT !.pc = "view", !.sel = S]
       ELSE UNCHANGED <<claims, rq>>
    /\ Bump("reqs")
    /\ UNCHANGED <<catv, diskv, usr, rc, up, boot>>

\* One View: the trashed entries of the selection.  An Asset without one is `not_trashed` (T:restore.go:86-91).
SView ==
    /\ rq.pc = "view"
    /\ rq' = IF \A e \in rq.sel : ent[e].st = "trashed"
             THEN [rq EXCEPT !.pc = "claim", !.tid = [e \in Entries |-> IF e \in rq.sel THEN ent[e].tid ELSE 0]]
             ELSE [rq EXCEPT !.pc = "release"]
    /\ UNCHANGED <<catv, diskv, usr, rc, claims, up, boot, cnt>>

\* K1 on every entry and trash id (T:restore.go:92-96).
SClaim ==
    /\ rq.pc = "claim"
    /\ IF Free(EKeys(rq.tid))
       THEN /\ claims' = Taken(EKeys(rq.tid), "s")
            /\ rq' = [rq EXCEPT !.pc = "check"]
       ELSE /\ claims' = claims
            /\ rq' = [rq EXCEPT !.pc = "release"]
    /\ UNCHANGED <<catv, diskv, usr, rc, up, boot, cnt>>

\* The Repository answers, every trash file is there, and each move gets the first free path
\* (T:restore.go:112-139; freePath, INV-28).  Any refusal leaves (none).
SCheck ==
    /\ rq.pc = "check"
    /\ LET ok == up /\ \A e \in Plan(rq) : tr[rq.tid[e]].file # 0 /\ \E k \in Paths : at[e][k] = 0
       IN rq' = IF ok THEN [rq EXCEPT !.pc = "begin",
                                      !.tg = [e \in Entries |-> IF e \in Plan(rq)
                                                                THEN Min({k \in Paths : at[e][k] = 0}) ELSE 0]]
                ELSE [rq EXCEPT !.pc = "release"]
    /\ UNCHANGED <<catv, diskv, usr, rc, claims, up, boot, cnt>>

\* R1 begin_journal: (none) -> prepared; the payload lists every move with its restored path.  With
\* amendment 051 the transaction refuses when a running journal names one of the entries.
JournalOn(E) == \E j \in Jids : Running(j) /\ Mv(j) \cap E # {}
SBegin ==
    /\ rq.pc = "begin"
    /\ IF Exclusive /\ JournalOn(Plan(rq))
       THEN /\ jr' = jr
            /\ rq' = [rq EXCEPT !.pc = "release"]
       ELSE LET j == Min({k \in Jids : jr[k].ph = "none"})
            IN /\ jr' = [jr EXCEPT ![j] = [ph |-> "prepared", tg |-> rq.tg, tid |-> rq.tid, audit |-> "none"]]
               /\ rq' = [rq EXCEPT !.pc = "link", !.j = j, !.i = Min(Plan(rq))]
    /\ UNCHANGED <<ent, diskv, usr, rc, claims, up, boot, cnt>>

T == rq.tid[rq.i]
K == rq.tg[rq.i]
\* The rollback goes over the failed move and the moves before it, newest first (rollbackRestore,
\* T:restore.go:257-275).
NextBack(r) == LET prev == {e \in Plan(r) : e < r.i}
               IN IF prev = {} THEN [r EXCEPT !.pc = "fail", !.i = 0]
                  ELSE [r EXCEPT !.pc = "bstat", !.i = Max(prev)]
NextMove(r, done) == LET rest == {e \in Plan(r) : e > r.i}
                     IN IF rest = {} THEN [r EXCEPT !.pc = done, !.i = 0]
                        ELSE [r EXCEPT !.i = Min(rest)]

\* R2 file_moved_out is three file operations (moveOutOfTrash, T:restore.go:229-255; trash-record-on-disk
\* F6, F7): the link at the restored path, the unlink of the trash name, the inspection of the result.
\* MoveNoReplace, first half: the destination must be free.  A refusal is R3 (R4 at the first move).
SLink ==
    /\ rq.pc = "link"
    /\ IF up /\ tr[T].file # 0 /\ at[rq.i][K] = 0                         \* G6 the restored path is free
       THEN /\ at' = [at EXCEPT ![rq.i][K] = tr[T].file]
            /\ rq' = [rq EXCEPT !.pc = "unlink"]
       ELSE /\ at' = at
            /\ rq' = [rq EXCEPT !.pc = "bstat"]
    /\ UNCHANGED <<catv, tr, usr, rc, claims, up, boot, cnt>>

\* MoveNoReplace, second half (same handle: no admission between the two).
SUnlink ==
    /\ rq.pc = "unlink"
    /\ tr' = [tr EXCEPT ![T].file = 0]
    /\ rq' = [rq EXCEPT !.pc = "inspect"]
    /\ UNCHANGED <<catv, at, usr, rc, claims, up, boot, cnt>>

\* InspectMedia of the restored file.
SInspect ==
    /\ rq.pc = "inspect"
    /\ rq' = IF up /\ at[rq.i][K] # 0
             THEN NextMove([rq EXCEPT !.pc = "link"], "advance")           \* G11 every move, then the advance
             ELSE [rq EXCEPT !.pc = "bstat"]
    /\ UNCHANGED <<catv, diskv, usr, rc, claims, up, boot, cnt>>

\* Rollback of the move rq.i: a file that is in the trash was not moved (T:restore.go:266-268).
SBStat ==
    /\ rq.pc = "bstat"
    /\ rq' = IF up THEN (IF tr[T].file # 0 THEN NextBack(rq) ELSE [rq EXCEPT !.pc = "blink"])
             ELSE Refused(rq, "release", NextBack(rq))
    /\ UNCHANGED <<catv, diskv, usr, rc, claims, up, boot, cnt>>

\* The move back, first half.  A file that cannot be put back is logged and left (QUESTIONS E234).
SBLink ==
    /\ rq.pc = "blink"
    /\ IF up /\ at[rq.i][K] # 0 /\ tr[T].file = 0 /\ (Back = "own" => at[rq.i][K] = 1)
       THEN /\ tr' = [tr EXCEPT ![T].file = at[rq.i][K]]
            /\ rq' = [rq EXCEPT !.pc = "bunlink"]
       ELSE /\ tr' = tr
            /\ rq' = IF up THEN NextBack(rq) ELSE Refused(rq, "release", NextBack(rq))
    /\ UNCHANGED <<catv, at, usr, rc, claims, up, boot, cnt>>

SBUnlink ==
    /\ rq.pc = "bunlink"
    /\ at' = [at EXCEPT ![rq.i][K] = 0]
    /\ rq' = NextBack(rq)
    /\ UNCHANGED <<catv, tr, usr, rc, claims, up, boot, cnt>>

\* R3, R4: prepared -> rolled_back, audit `failed`.
SFail ==
    /\ rq.pc = "fail" /\ jr[rq.j].ph = "prepared"
    /\ jr' = [jr EXCEPT ![rq.j].ph = "rolled_back", ![rq.j].audit = "failed"]
    /\ rq' = [rq EXCEPT !.pc = "release"]
    /\ UNCHANGED <<ent, diskv, usr, rc, claims, up, boot, cnt>>

\* R5 advance_filesystem_applied.
SAdvance ==
    /\ rq.pc = "advance" /\ jr[rq.j].ph = "prepared"
    /\ jr' = [jr EXCEPT ![rq.j].ph = "applied"]
    /\ rq' = [rq EXCEPT !.pc = "commit"]
    /\ UNCHANGED <<ent, diskv, usr, rc, claims, up, boot, cnt>>

\* R6 catalog_commit: entries present, phase `catalog_committed`, one transaction; the journal is not
\* completed here.
SCommit ==
    /\ rq.pc = "commit" /\ jr[rq.j].ph = "applied"
    /\ DoC2(rq.j, Mv(rq.j))
    /\ jr' = [jr EXCEPT ![rq.j].ph = "committed"]
    /\ rq' = [rq EXCEPT !.pc = "finfo", !.i = Min(Plan(rq))]
    /\ UNCHANGED <<diskv, usr, rc, claims, up, boot, cnt>>

\* R8 finish_cleanup: per move the info sidecar, then the trash directory (removeTrashRecord, F8).
\* R9: a refusal leaves the journal `catalog_committed` (amendment 040), or is dropped (as cited).
SFInfo ==
    /\ rq.pc = "finfo"
    /\ IF up THEN /\ tr' = [tr EXCEPT ![T].info = FALSE]
                  /\ rq' = [rq EXCEPT !.pc = "fdir"]
       ELSE /\ tr' = tr
            /\ rq' = Refused(rq, "release", [rq EXCEPT !.pc = "fdir"])
    /\ UNCHANGED <<catv, at, usr, rc, claims, up, boot, cnt>>

SFDir ==
    /\ rq.pc = "fdir"
    /\ IF up THEN /\ tr' = RmDir(T)
                  /\ rq' = NextMove([rq EXCEPT !.pc = "finfo"], "complete")
       ELSE /\ tr' = tr
            /\ rq' = Refused(rq, "release", NextMove([rq EXCEPT !.pc = "finfo"], "complete"))
    /\ UNCHANGED <<catv, at, usr, rc, claims, up, boot, cnt>>

\* R8, the completion: catalog_committed -> completed, audit `succeeded`.
SComplete ==
    /\ rq.pc = "complete" /\ jr[rq.j].ph = "committed"
    /\ jr' = [jr EXCEPT ![rq.j].ph = "completed", ![rq.j].audit = "succeeded"]
    /\ rq' = [rq EXCEPT !.pc = "release"]
    /\ UNCHANGED <<ent, diskv, usr, rc, claims, up, boot, cnt>>

\* R7, R9, R14 and the failure write that fails: a transaction is withdrawn or the writer has stopped; the
\* request returns its error and the journal stays as it is.
STxError ==
    /\ rq.pc \in {"advance", "commit", "complete", "fail"} /\ cnt.abandons < MaxAbandon
    /\ rq' = [rq EXCEPT !.pc = "release"]                                 \* G7 every exit releases (K2, K5)
    /\ Bump("abandons")
    /\ UNCHANGED <<catv, diskv, usr, rc, claims, up, boot>>

\* R14 between file operations: the request's deadline has passed; nothing more is moved or put back.
SCancel ==
    /\ rq.pc \in {"link", "inspect", "bstat", "blink", "finfo", "fdir"} /\ cnt.abandons < MaxAbandon
    /\ rq' = [rq EXCEPT !.pc = "release"]
    /\ Bump("abandons")
    /\ UNCHANGED <<catv, diskv, usr, rc, claims, up, boot>>

\* K2: the deferred releases.
SRelease ==
    /\ rq.pc = "release"
    /\ claims' = Dropped("s")
    /\ rq' = Idle
    /\ UNCHANGED <<catv, diskv, usr, rc, up, boot, cnt>>

SStep == \/ SView \/ SClaim \/ SCheck \/ SBegin \/ SLink \/ SUnlink \/ SInspect \/ SBStat \/ SBLink \/ SBUnlink
         \/ SFail \/ SAdvance \/ SCommit \/ SFInfo \/ SFDir \/ SComplete \/ SRelease

----------------------------------------------------------------------------
(* Recovery (T:recover.go:33-59, :202-278): at startup, then hourly.  The phase splits
   `catalog_committed` (branch "b": finishRestore) from the rest (branch "a": the disk decides per move). *)

VStart ==
    /\ ~boot /\ rc.pc = "idle" /\ \E j \in Jids : Running(j)
    /\ MaxPass = 0 \/ cnt.passes < MaxPass
    /\ rc' = [RIdle EXCEPT !.pc = "list"]
    /\ cnt' = IF MaxPass = 0 THEN cnt ELSE [cnt EXCEPT !.passes = @ + 1]
    /\ UNCHANGED <<catv, diskv, usr, rq, claims, up, boot>>

\* ListIncompleteLifecycleOperations: one read; it carries each journal's phase.  completed,
\* rolled_back x R11: not listed.
VList ==
    /\ rc.pc = "list"
    /\ rc' = [rc EXCEPT !.pc = "next", !.todo = {j \in Jids : Running(j)},
                        !.seen = [j \in Jids |-> IF Running(j) THEN jr[j].ph ELSE "none"]]
    /\ UNCHANGED <<catv, diskv, usr, rq, claims, up, boot, cnt>>

\* The moves the cleanup of branch "b" goes over, and the first of a set.
First(r, S, done) == IF S = {} THEN [r EXCEPT !.pc = done, !.i = 0] ELSE [r EXCEPT !.pc = "rinfo", !.i = Min(S)]

\* claimJournal.  R12 / R13: a journal whose Assets or entries another action holds is still running in
\* this process, or busy; it is left for the next pass.  The pass ends when nothing is left.
VNext ==
    /\ rc.pc = "next"
    /\ IF rc.todo = {}
       THEN /\ rc' = RIdle
            /\ boot' = FALSE
            /\ claims' = claims
       ELSE LET j == Min(rc.todo)
                r == [rc EXCEPT !.j = j, !.moved = {}, !.clean = {}]
            IN /\ boot' = boot
               /\ IF Free(JKeys(j))                                       \* G1 a held journal is skipped
                  THEN /\ claims' = Taken(JKeys(j), "r")
                       /\ rc' = IF rc.seen[j] = "committed"
                                THEN First([r EXCEPT !.br = "b", !.clean = Mv(j)], Mv(j), "complete")
                                ELSE [r EXCEPT !.br = "a", !.pc = "locate", !.i = Min(Mv(j))]
                  ELSE /\ claims' = claims
                       /\ rc' = [rc EXCEPT !.todo = @ \ {j}]
    /\ UNCHANGED <<catv, diskv, usr, rq, up, cnt>>

RT == jr[rc.j].tid[rc.i]
RK == jr[rc.j].tg[rc.i]
VAdvance(r) == LET rest == {e \in Mv(r.j) : e > r.i}
               IN IF rest = {} THEN [r EXCEPT !.pc = "commit", !.i = 0] ELSE [r EXCEPT !.pc = "locate", !.i = Min(rest)]

\* locate (T:recover.go:111-136) and the decision table.  A file at the restored path was moved; with
\* amendment 016 only when the file has left the trash or the two names are one file.
Same == at[rc.i][RK] = tr[RT].file
Done == at[rc.i][RK] # 0 /\ (Moved = "left" => (tr[RT].file = 0 \/ Same))
VLocate ==
    /\ rc.pc = "locate"
    /\ rc' = IF ~up THEN [rc EXCEPT !.pc = "rrelease"]                    \* G9 no answer is not "not there"
             ELSE IF ~Done THEN VAdvance(rc)                              \* G3 moved means found at the restored path
             ELSE IF tr[RT].file # 0 /\ Same THEN [rc EXCEPT !.pc = "drop"]
             ELSE VAdvance([rc EXCEPT !.moved = @ \cup {rc.i}])
    /\ UNCHANGED <<catv, diskv, usr, rq, claims, up, boot, cnt>>

\* F11 recover_dedupe: DropDuplicateLink(keep = restored, drop = the trash name); then counted as moved.
\* The call compares the two names itself and fails when they are no longer one file (the user took the
\* restored name away since `locate`): the journal waits for the next pass.
VDrop ==
    /\ rc.pc = "drop"
    /\ IF ~up \/ ~Same
       THEN /\ tr' = tr
            /\ rc' = [rc EXCEPT !.pc = "rrelease"]
       ELSE /\ tr' = [tr EXCEPT ![RT].file = 0]                           \* G4 one name is left
            /\ rc' = VAdvance([rc EXCEPT !.moved = @ \cup {rc.i}])
    /\ UNCHANGED <<catv, at, usr, rq, claims, up, boot, cnt>>

\* R11, the commit: the moved files present, phase `catalog_committed`, one transaction.  A journal that
\* is no longer running refuses the whole transaction (Qo:36-44).
VCommit ==
    /\ rc.pc = "commit"
    /\ IF Running(rc.j)                                                   \* G2 WHERE status = 'running'
       THEN /\ DoC2(rc.j, rc.moved)
            /\ jr' = [jr EXCEPT ![rc.j].ph = "committed"]
            /\ LET c == IF FinishMode = "moved" THEN Mv(rc.j) ELSE rc.moved
               IN rc' = First([rc EXCEPT !.clean = c], c, "complete")
       ELSE /\ UNCHANGED catv
            /\ rc' = [rc EXCEPT !.pc = "rrelease"]
    /\ UNCHANGED <<diskv, usr, rq, claims, up, boot, cnt>>

VClean(r) == LET rest == {e \in r.clean : e > r.i}
             IN IF rest = {} THEN [r EXCEPT !.pc = "complete", !.i = 0] ELSE [r EXCEPT !.pc = "rinfo", !.i = Min(rest)]

\* removeTrashRecord (F8): the sidecar, then the directory.  With amendment 050 the record of a file
\* that is still in the trash stays, whatever the phase the journal was found in.
VRmInfo ==
    /\ rc.pc = "rinfo"
    /\ IF ~up THEN /\ tr' = tr
                   /\ rc' = Refused(rc, "rrelease", [rc EXCEPT !.pc = "rdir"])
       ELSE IF FinishMode = "moved" /\ tr[RT].file # 0                    \* G8 the record of a trashed file stays
            THEN /\ tr' = tr
                 /\ rc' = VClean(rc)
            ELSE /\ tr' = [tr EXCEPT ![RT].info = FALSE]
                 /\ rc' = [rc EXCEPT !.pc = "rdir"]
    /\ UNCHANGED <<catv, at, usr, rq, claims, up, boot, cnt>>

VRmDir ==
    /\ rc.pc = "rdir"
    /\ IF up THEN /\ tr' = RmDir(RT)
                  /\ rc' = VClean(rc)
       ELSE /\ tr' = tr
            /\ rc' = Refused(rc, "rrelease", VClean(rc))
    /\ UNCHANGED <<catv, at, usr, rq, claims, up, boot, cnt>>

\* R11, the completion.  Branch "a": audit `recovered`.  Branch "b" as written: `succeeded`; with
\* amendment 050 `recovered` when a move of the journal is still trashed.
StillTrashed(j) == \E e \in Mv(j) : RowNames(jr[j].tid[e])
VComplete ==
    /\ rc.pc = "complete"
    /\ IF Running(rc.j)
       THEN jr' = [jr EXCEPT ![rc.j].ph = "completed",
                             ![rc.j].audit = IF rc.br = "a" \/ (FinishMode = "moved" /\ StillTrashed(rc.j))
                                             THEN "recovered" ELSE "succeeded"]
       ELSE jr' = jr
    /\ rc' = [rc EXCEPT !.pc = "rrelease"]
    /\ UNCHANGED <<ent, diskv, usr, rq, claims, up, boot, cnt>>

\* A recovery transaction fails: the journal waits for the next pass.
VTxError ==
    /\ rc.pc \in {"commit", "complete"} /\ cnt.rfaults < MaxRecFault
    /\ rc' = [rc EXCEPT !.pc = "rrelease"]
    /\ Bump("rfaults")
    /\ UNCHANGED <<catv, diskv, usr, rq, claims, up, boot>>

VRelease ==
    /\ rc.pc = "rrelease"
    /\ claims' = Dropped("r")
    /\ rc' = [rc EXCEPT !.pc = "next", !.todo = @ \ {rc.j}, !.j = 0, !.i = 0, !.moved = {}, !.clean = {}, !.br = "a"]
    /\ UNCHANGED <<catv, diskv, usr, rq, up, boot, cnt>>

VStep == VList \/ VNext \/ VLocate \/ VDrop \/ VCommit \/ VRmInfo \/ VRmDir \/ VComplete \/ VRelease

----------------------------------------------------------------------------
(* What runs beside them. *)

\* The user's file manager, a sync tool, an upload: a file at a path that is free.  Not between the two
\* halves of one MoveNoReplace call on that entry (a crash can fall there; the user's hand cannot).
InMove(e) == rq.pc \in {"unlink", "bunlink"} /\ rq.i = e
UserPut(e, k) ==
    /\ at[e][k] = 0 /\ ~usr[e].put /\ cnt.puts < MaxPut /\ ~InMove(e)
    /\ at' = [at EXCEPT ![e][k] = 2]
    /\ usr' = [usr EXCEPT ![e].put = TRUE]
    /\ Bump("puts")
    /\ UNCHANGED <<catv, tr, rq, rc, claims, up, boot>>

UserRemove(e, k) ==
    /\ at[e][k] # 0 /\ cnt.removes < MaxRemove /\ ~InMove(e)
    /\ at' = [at EXCEPT ![e][k] = 0]
    /\ usr' = [usr EXCEPT ![e].rm = @ \cup {at[e][k]}]
    /\ Bump("removes")
    /\ UNCHANGED <<catv, tr, rq, rc, claims, up, boot>>

\* A Delete of a restored file, start to end in one step (trash-assets-operation E1 to E7 under its
\* claims): the file under a new trash id with its record, the row trashed.
Retrash(e) ==
    /\ ~boot /\ up /\ cnt.retrash < MaxRetrash
    /\ ent[e].st = "present" /\ at[e][ent[e].k] = 1
    /\ Free(AKeys({e}) \cup {<<"entry", e>>})
    /\ Exclusive => ~JournalOn({e})
    /\ LET t == (cnt.retrash + 1) * NEnt + e
       IN /\ tr' = [tr EXCEPT ![t] = [file |-> 1, dir |-> TRUE, info |-> TRUE]]
          /\ ent' = [ent EXCEPT ![e] = [st |-> "trashed", tid |-> t, k |-> 0]]
    /\ at' = [at EXCEPT ![e][ent[e].k] = 0]
    /\ Bump("retrash")
    /\ UNCHANGED <<jr, usr, rq, rc, claims, up, boot>>

\* Another trash action claims an Asset and lets it go (trash-assets-operation E12, trash-purge P10).
OClaim(a) ==
    /\ Others /\ ~boot /\ Free(AKeys({a})) /\ ~\E c \in claims : c[2] = "o"
    /\ claims' = Taken(AKeys({a}), "o")
    /\ UNCHANGED <<catv, diskv, usr, rq, rc, up, boot, cnt>>

ORelease ==
    /\ \E c \in claims : c[2] = "o"
    /\ claims' = Dropped("o")
    /\ UNCHANGED <<catv, diskv, usr, rq, rc, up, boot, cnt>>

RepoDown ==
    /\ up /\ cnt.downs < MaxDown
    /\ up' = FALSE
    /\ Bump("downs")
    /\ UNCHANGED <<catv, diskv, usr, rq, rc, claims, boot>>

RepoUp ==
    /\ ~up
    /\ up' = TRUE
    /\ UNCHANGED <<catv, diskv, usr, rq, rc, claims, boot, cnt>>

\* R10 crash_or_restart: memory is gone (K4), rows and disk stay.  Startup recovers the trash journals
\* before anything else runs (DESIGN 8.2 step 5).
Crash ==
    /\ cnt.crashes < MaxCrash
    /\ rq' = Idle
    /\ rc' = [RIdle EXCEPT !.pc = "list"]
    /\ claims' = {}
    /\ boot' = TRUE
    /\ Bump("crashes")
    /\ UNCHANGED <<catv, diskv, usr, up>>

Next ==
    \/ \E S \in SUBSET Entries : SStart(S)
    \/ SStep \/ STxError \/ SCancel
    \/ VStart \/ VStep \/ VTxError
    \/ \E e \in Entries : \/ \E k \in Paths : UserPut(e, k) \/ UserRemove(e, k)
                          \/ Retrash(e)
                          \/ OClaim(e)
    \/ ORelease \/ RepoDown \/ RepoUp \/ Crash

Spec == Init /\ [][Next]_vars

\* The server's own steps are fair; a request's arrival, a fault, an abandoned request, the user, a Delete
\* and a crash are not.
LiveSpec ==
    /\ Spec
    /\ WF_vars(SStep) /\ WF_vars(VStart) /\ WF_vars(VStep) /\ WF_vars(RepoUp) /\ WF_vars(ORelease)

----------------------------------------------------------------------------
(* Checks *)

Phases == {"none", "prepared", "applied", "committed", "completed", "rolled_back"}
TypeOK ==
    /\ ent \in [Entries -> [st : {"trashed", "present"}, tid : {0} \cup Tids, k : {0} \cup Paths]]
    /\ at \in [Entries -> [Paths -> 0..2]]
    /\ usr \in [Entries -> [put : BOOLEAN, rm : SUBSET {1, 2}]]
    /\ tr \in [Tids -> [file : 0..2, dir : BOOLEAN, info : BOOLEAN]]
    /\ jr \in [Jids -> [ph : Phases, tg : [Entries -> {0} \cup Paths], tid : [Entries -> {0} \cup Tids],
                        audit : {"none", "succeeded", "failed", "recovered"}]]
    /\ rq.pc \in {"idle", "view", "claim", "check", "begin", "link", "unlink", "inspect", "bstat", "blink",
                  "bunlink", "fail", "advance", "commit", "finfo", "fdir", "complete", "release"}
    /\ rq.sel \subseteq Entries /\ rq.tid \in [Entries -> {0} \cup Tids] /\ rq.tg \in [Entries -> {0} \cup Paths]
    /\ rq.j \in {0} \cup Jids /\ rq.i \in {0} \cup Entries
    /\ rc.pc \in {"idle", "list", "next", "locate", "drop", "commit", "rinfo", "rdir", "complete", "rrelease"}
    /\ rc.todo \subseteq Jids /\ rc.seen \in [Jids -> Phases] /\ rc.j \in {0} \cup Jids /\ rc.i \in {0} \cup Entries
    /\ rc.moved \subseteq Entries /\ rc.clean \subseteq Entries /\ rc.br \in {"a", "b"}
    /\ \A c \in claims : c[2] \in {"s", "r", "o"}
    /\ up \in BOOLEAN /\ boot \in BOOLEAN

\* INV-32: a key has one owner, and the owner is an action in flight.  A Restore holds its Assets from
\* its View on and its entries and trash ids from the check to its last step; recovery holds the journal's
\* keys while it works on the journal.
RecAt == {"locate", "drop", "commit", "rinfo", "rdir", "complete"}
ClaimsOwned ==
    /\ \A c, d \in claims : c[1] = d[1] => c[2] = d[2]
    /\ \A c \in claims : /\ c[2] = "s" => rq.pc # "idle"
                         /\ c[2] = "r" => rc.pc \in RecAt \cup {"rrelease"}
    /\ rq.pc \notin {"idle", "release"} => \A k \in AKeys(rq.sel) : <<k, "s">> \in claims
    /\ rq.pc \notin {"idle", "view", "claim", "release"} => \A k \in EKeys(rq.tid) : <<k, "s">> \in claims
    /\ rc.pc \in RecAt => \A k \in JKeys(rc.j) : <<k, "r">> \in claims

\* The States column of repository-entry: trashed exactly with a trash id minted for this entry, present
\* exactly with a path.
RowsWellFormed ==
    \A e \in Entries : /\ (ent[e].st = "trashed") = (ent[e].tid # 0)
                       /\ (ent[e].st = "present") = (ent[e].k # 0)
                       /\ ent[e].tid # 0 => EntOf(ent[e].tid) = e

\* INV-27, INV-34: a file in the trash is named by a trashed row.  (A Restore's row stays trashed until
\* its commit, and the commit follows the move.)
FileKnown == \A t \in Tids : tr[t].file # 0 => RowNames(t)

\* INV-26, INV-29: a file is in the trash only because a Delete put it there (file 2 is the user's and
\* was never deleted).
OnlyDeleted == \A t \in Tids : tr[t].file # 2

\* INV-27 the other way: a trashed row has its file in the trash, unless a running journal names it (the
\* file is on its way), the user removed the file, or, as cited, a rollback left it at the restored path
\* (QUESTIONS E234, accepted).
Stranded(t) == /\ Refusal = "cited"
               /\ \E j \in Jids : /\ jr[j].ph = "rolled_back" /\ jr[j].tid[EntOf(t)] = t
                                  /\ at[EntOf(t)][jr[j].tg[EntOf(t)]] # 0
RowHasFile ==
    \A t \in Tids : RowNames(t) => tr[t].file # 0 \/ Named(t) \/ Stranded(t) \/ usr[EntOf(t)].rm # {}

\* INV-28, INV-27: a present row is at a path that has the Asset's own file (or the user removed it).
PresentHasFile ==
    \A e \in Entries : ent[e].st = "present" => at[e][ent[e].k] = 1 \/ 1 \in usr[e].rm

\* INV-31: a trashed row whose file is in the trash has its directory and its info sidecar.
RecordWhole == \A t \in Tids : (RowNames(t) /\ tr[t].file # 0) => tr[t].dir /\ tr[t].info

\* trash-record-on-disk: a directory or a sidecar without a trashed row is a state on the way, under a
\* running journal; none is left behind when the journal has ended.
NoLitter == \A t \in Tids : (tr[t].dir \/ tr[t].info) => RowNames(t) \/ Named(t)

\* `filesystem_applied`: every file of the journal has left the trash.
AppliedMeansMoved ==
    \A j \in Jids : jr[j].ph = "applied" => \A e \in Mv(j) : tr[jr[j].tid[e]].file = 0

\* "A file is never lost and never left under two names" (T:recover.go:27).
Somewhere(e, f) == (\E k \in Paths : at[e][k] = f) \/ \E t \in Tids : EntOf(t) = e /\ tr[t].file = f
NeverLost ==
    \A e \in Entries : /\ 1 \notin usr[e].rm => Somewhere(e, 1)
                       /\ (usr[e].put /\ 2 \notin usr[e].rm) => Somewhere(e, 2)
Names(e) == Cardinality({k \in Paths : at[e][k] = 1}) + Cardinality({t \in Tids : EntOf(t) = e /\ tr[t].file = 1})
OneName == \A e \in Entries : Names(e) > 1 => JournalOn({e})

\* The table, as steps.  A journal row moves only along the cells that are not `refused`, by the actor the
\* cell names; its payload is written once and its audit row once.
JournalSteps ==
    \A j \in Jids :
        LET a == jr[j].ph
            b == jr'[j].ph
            byReq(pc) == rq.pc = pc /\ rq.j = j
            byRec(pc) == rc.pc = pc /\ rc.j = j
        IN /\ a # b =>
                \/ /\ a = "none" /\ b = "prepared" /\ rq.pc = "begin" /\ jr'[j].audit = "none"             \* R1
                   /\ (Exclusive => ~JournalOn({e \in Entries : jr'[j].tg[e] # 0}))
                \/ a = "prepared" /\ b = "applied" /\ byReq("advance") /\ jr'[j].audit = "none"            \* R5
                \/ a = "prepared" /\ b = "rolled_back" /\ byReq("fail") /\ jr'[j].audit = "failed"         \* R3, R4
                \/ a = "applied" /\ b = "committed" /\ byReq("commit") /\ jr'[j].audit = "none"            \* R6
                \/ a \in {"prepared", "applied"} /\ b = "committed" /\ byRec("commit") /\ jr'[j].audit = "none"  \* R11
                \/ a = "committed" /\ b = "completed" /\ byReq("complete") /\ jr'[j].audit = "succeeded"   \* R8
                \/ a = "committed" /\ b = "completed" /\ byRec("complete")                                 \* R11
                   /\ jr'[j].audit \in {"succeeded", "recovered"}
           /\ a = b => jr'[j].audit = jr[j].audit
           /\ a # "none" => jr'[j].tg = jr[j].tg /\ jr'[j].tid = jr[j].tid

\* R2: a file leaves the trash by the request that holds its entry and its trash id, under its own
\* prepared journal, for the same file at the restored path; or by recovery's dedupe.  It enters the
\* trash only by that request's rollback, or by a Delete.
Mine(e, t) == <<<<"entry", e>>, "s">> \in claims /\ <<<<"trash", t>>, "s">> \in claims
FileMoves ==
    \A t \in Tids :
        /\ (tr[t].file # 0 /\ tr'[t].file # tr[t].file) =>
                /\ tr'[t].file = 0
                /\ \/ /\ rq.pc = "unlink" /\ rq.tid[rq.i] = t /\ jr[rq.j].ph = "prepared" /\ Mine(EntOf(t), t)
                      /\ at[EntOf(t)][rq.tg[rq.i]] = tr[t].file
                   \/ /\ rc.pc = "drop" /\ jr[rc.j].tid[rc.i] = t /\ Running(rc.j)
                      /\ at[EntOf(t)][jr[rc.j].tg[rc.i]] = tr[t].file
        /\ (tr[t].file = 0 /\ tr'[t].file # 0) =>
                \/ rq.pc = "blink" /\ rq.tid[rq.i] = t /\ jr[rq.j].ph = "prepared" /\ Mine(EntOf(t), t)
                \/ ent[EntOf(t)].st = "present" /\ ent'[EntOf(t)].tid = t

\* INV-28: nothing is overwritten.  A path that has a file keeps it or loses it; no other file takes it.
NeverReplaces == \A e \in Entries : \A k \in Paths : at[e][k] # 0 => at'[e][k] \in {0, at[e][k]}

\* A row becomes present only in the transaction that takes a journal naming it to `catalog_committed`,
\* and only for a file that has left the trash.
RowRestored ==
    \A e \in Entries : (ent[e].st = "trashed" /\ ent'[e].st = "present") =>
        /\ tr[ent[e].tid].file = 0
        /\ \E j \in Jids : e \in Mv(j) /\ jr[j].ph \in {"prepared", "applied"} /\ jr'[j].ph = "committed"

\* Audit `succeeded`: no move of the journal is still trashed.
Succeeds ==
    \A j \in Jids : (jr[j].audit # "succeeded" /\ jr'[j].audit = "succeeded") => ~StillTrashed(j)

Conf == JournalSteps /\ FileMoves /\ NeverReplaces /\ RowRestored /\ Succeeds
Conformance == [][Conf]_vars

\* Liveness.  Every journal ends: completed or rolled back.
JournalEnds == \A j \in Jids : [](Running(j) => <>~Running(j))
\* Every request returns.
RequestEnds == [](rq.pc # "idle" => <>(rq.pc = "idle"))
=============================================================================
