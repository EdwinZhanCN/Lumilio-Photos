------------------------ MODULE TrashAssetsOperation ------------------------
(* The machine `trash-assets-operation`
   (migration/design/machines/trash-assets-operation.md): one Delete request
   as the statements it will be made of (trash-claim calls, one catalog View,
   file operations of `repofs`, writer transactions), its journal row, the
   recovery pass (startup and hourly) that reconciles a journal left
   `running`, and what runs beside them: the user's file manager at the
   original paths, the scan and the hash pass on the same rows, a Repository
   that stops admitting file operations, another trash action that holds a
   claim, and the process dying at any step.

   One action is one atomic step: one claim call (trash-claim K1, K2), one
   read (catalog.View), one file operation (the link and the unlink of a
   move are two: a crash falls between them), one writer transaction, or
   the crash.  Citations: T = legacy server/internal/storage/trash/,
   L = legacy server/internal/storage/scan/lifecycle.go,
   Qo = legacy server/internal/catalog/repo/queries/lifecycle_operations.sql. *)
EXTENDS Naturals, FiniteSets

CONSTANTS
    NEnt,         \* files at the start, each `present` at its own path
    Shared,       \* TRUE: the files are copies of one Asset
    MaxReq,       \* Delete requests; each may open one journal
    MaxAbandon,   \* requests that end early with their journal running (E8, E13, a failed failure write)
    MaxCrash,     \* crashes (E9)
    MaxDown,      \* times the Repository stops admitting file operations (offline, a barrier; E5, E11)
    MaxPut,       \* files the user puts at an original path that is free
    MaxRemove,    \* files the user removes from an original path
    MaxRecFault,  \* recovery transactions that fail
    MaxPass,      \* hourly recovery passes; 0 = no bound
    Others,       \* TRUE: another trash action (Restore, delete permanently) may hold an Asset
    C1Mode,       \* repository-entry `trashed x C1`: "refuse" = the cell as written, "byid" = amendment 041,
                  \* "insert" = the old code (L:53-75)
    KeptTx,       \* E4, the kept files: "after" = as written (the failure write, then a second transaction,
                  \* T:delete.go:195-200), "same" = amendment 042 (one transaction)
    Refusal       \* a rollback, cleanup or removal step the Repository refuses: "cited" = the old code's
                  \* `continue` and `_ =` (T:delete.go:255-302), "kept" = the States row read broadly (a moved
                  \* file that was not looked at is kept), "defer" = amendment 040 (the journal stays running)

Entries == 1..NEnt
Jids == 1..MaxReq
Tids == 1..(MaxReq * NEnt)
Tid(j, e) == (j - 1) * NEnt + e                   \* the trash id journal j mints for entry e (uuid.New, T:delete.go:100)
EntOf(t) == ((t - 1) % NEnt) + 1
JrOf(t) == ((t - 1) \div NEnt) + 1
AssetOf(e) == IF Shared THEN 1 ELSE e
Assets == {AssetOf(e) : e \in Entries}
Min(S) == CHOOSE x \in S : \A y \in S : x <= y
Max(S) == CHOOSE x \in S : \A y \in S : y <= x

VARIABLES
    ent,      \* repository_entries: the row of each entry (state, trash id, recorded stat tuple)
    extra,    \* trashed rows C1 inserted under a new entry id, per trash id
    at,       \* the file at each original path: 0 none, 1 the file of the start, 2 a file the user put there
    usr,      \* what the user did at each path: the file put there, the files removed
    tr,       \* the trash record of each trash id: the file, its directory, its info sidecar
    jr,       \* trash_operations: the journal rows (phase, payload, audit result)
    rq,       \* the Delete request in flight
    rc,       \* the recovery pass in flight
    claims,   \* trash-claim: pairs <<key, owner>>
    up,       \* the Repository admits file operations
    boot,     \* the process is starting: nothing but recovery runs (DESIGN 8.2 step 5)
    cnt       \* bounds of the model

catv == <<ent, extra, jr>>
diskv == <<at, tr>>
vars == <<ent, extra, at, usr, tr, jr, rq, rc, claims, up, boot, cnt>>

NoRec == [file |-> 0, dir |-> FALSE, info |-> FALSE]
NoJr == [ph |-> "none", mv |-> {}, audit |-> "none"]
Idle == [pc |-> "idle", sel |-> {}, plan |-> {}, vt |-> {}, j |-> 0, i |-> 0, moved |-> {}, kept |-> {}]
RIdle == [pc |-> "idle", todo |-> {}, j |-> 0, i |-> 0, moved |-> {}]

Init ==
    /\ ent = [e \in Entries |-> [st |-> "present", tid |-> 0, tup |-> 1]]
    /\ extra = [t \in Tids |-> 0]
    /\ at = [e \in Entries |-> 1]
    /\ usr = [e \in Entries |-> [put |-> "no", rm |-> {}]]
    /\ tr = [t \in Tids |-> NoRec]
    /\ jr = [j \in Jids |-> NoJr]
    /\ rq = Idle
    /\ rc = RIdle
    /\ claims = {}
    /\ up = TRUE
    /\ boot = FALSE
    /\ cnt = [reqs |-> 0, abandons |-> 0, crashes |-> 0, downs |-> 0, puts |-> 0, removes |-> 0,
              rfaults |-> 0, passes |-> 0]

Bump(f) == cnt' = [cnt EXCEPT ![f] = @ + 1]

\* The stat tuple of file f at the path of entry e.  A file the user puts back may carry the tuple of the
\* one that was there (a copy that keeps size and mtime; ctime and file id are compared only when recorded).
Tuple(e, f) == IF f = 2 /\ usr[e].put = "other" THEN 2 ELSE 1

Running(j) == jr[j].ph \in {"prepared", "applied"}
\* The trashed rows that name trash id t.
Rows(t) == (IF ent[EntOf(t)].st = "trashed" /\ ent[EntOf(t)].tid = t THEN 1 ELSE 0) + extra[t]
Named(t) == Running(JrOf(t)) /\ EntOf(t) \in jr[JrOf(t)].mv

----------------------------------------------------------------------------
(* trash-claim: every key or none (K1); the release drops what the owner took (K2) *)

AKeys(A) == {<<"asset", a>> : a \in A}
EKeys(j, P) == UNION {{<<"entry", e>>, <<"trash", Tid(j, e)>>} : e \in P}
JKeys(j) == AKeys({AssetOf(e) : e \in jr[j].mv}) \cup EKeys(j, jr[j].mv)       \* claimJournal, T:recover.go:79-94
Held == {c[1] : c \in claims}
Free(K) == K \cap Held = {}
Taken(K, o) == claims \cup {<<k, o>> : k \in K}
Dropped(o) == {c \in claims : c[2] # o}

----------------------------------------------------------------------------
(* repository-entry C1 for the moves S of journal j, inside the caller's transaction (L:41-83).
   present, missing -> trashed; (none), pending_hash: a trashed row is inserted; trashed: C1Mode. *)

Known(t) == Rows(t) > 0
Upd(e, t) == ent[e].st \in {"present", "missing"} /\ (C1Mode = "byid" => ~Known(t))
Ins(e, t) ==
    /\ extra[t] < 2
    /\ CASE ent[e].st \in {"pending", "none"} -> (C1Mode = "byid" => ~Known(t))
         [] ent[e].st = "trashed" -> C1Mode = "insert" \/ (C1Mode = "byid" /\ ~Known(t))
         [] OTHER -> FALSE
DoC1(j, S) ==
    /\ ent' = [e \in Entries |-> IF e \in S /\ Upd(e, Tid(j, e))
                                 THEN [st |-> "trashed", tid |-> Tid(j, e), tup |-> ent[e].tup]
                                 ELSE ent[e]]
    /\ extra' = [t \in Tids |-> IF JrOf(t) = j /\ EntOf(t) \in S /\ Ins(EntOf(t), t)
                                THEN extra[t] + 1 ELSE extra[t]]

----------------------------------------------------------------------------
(* The Delete request (T:delete.go:65-219), as the step list of DESIGN 6.8. *)

\* K1 on the selected Assets, before their entries are read.  (none) x E12: busy, nothing changes.
DStart(S) ==
    /\ ~boot /\ rq.pc = "idle" /\ cnt.reqs < MaxReq
    /\ S \in (SUBSET Assets) \ {{}}
    /\ IF Free(AKeys(S))                                                  \* G10 a held Asset is not taken
       THEN /\ claims' = Taken(AKeys(S), "d")
            /\ rq' = [Idle EXCEPT !.pc = "view", !.sel = S]
       ELSE UNCHANGED <<claims, rq>>
    /\ Bump("reqs")
    /\ UNCHANGED <<catv, diskv, usr, rc, up, boot>>

\* One View: the preflight per Asset (T:delete.go:88-121).  A pending_hash entry, or an Asset with neither
\* a present nor a trashed file, refuses the request; nothing to move ends it.
DView ==
    /\ rq.pc = "view"
    /\ LET mine == {e \in Entries : AssetOf(e) \in rq.sel}
           plan == {e \in mine : ent[e].st = "present"}
           inTrash(a) == \E e \in mine : /\ AssetOf(e) = a
                                         /\ \/ ent[e].st = "trashed"
                                            \/ \E t \in Tids : EntOf(t) = e /\ extra[t] > 0
           bad == \/ \E e \in mine : ent[e].st = "pending"
                  \/ \E a \in rq.sel : {e \in plan : AssetOf(e) = a} = {} /\ ~inTrash(a)
       IN rq' = IF bad \/ plan = {} THEN [rq EXCEPT !.pc = "release"]
                ELSE [rq EXCEPT !.pc = "claim", !.plan = plan, !.vt = {e \in plan : ent[e].tup = 2}]
    /\ UNCHANGED <<catv, diskv, usr, rc, claims, up, boot, cnt>>

\* K1 on every entry and every new trash id (T:delete.go:124-128).
DClaim ==
    /\ rq.pc = "claim"
    /\ LET j == Min({k \in Jids : jr[k].ph = "none"})
       IN IF Free(EKeys(j, rq.plan))
          THEN /\ claims' = Taken(EKeys(j, rq.plan), "d")
               /\ rq' = [rq EXCEPT !.pc = "check", !.j = j]
          ELSE /\ claims' = claims
               /\ rq' = [rq EXCEPT !.pc = "release"]
    /\ UNCHANGED <<catv, diskv, usr, rc, up, boot, cnt>>

\* The Repository is reachable and every file has the stat tuple of the View (T:delete.go:134-160).
DCheck ==
    /\ rq.pc = "check"
    /\ LET ok == up /\ \A e \in rq.plan : at[e] # 0 /\ Tuple(e, at[e]) = (IF e \in rq.vt THEN 2 ELSE 1)
       IN rq' = [rq EXCEPT !.pc = IF ok THEN "begin" ELSE "release"]
    /\ UNCHANGED <<catv, diskv, usr, rc, claims, up, boot, cnt>>

\* E1 begin_journal: (none) -> prepared; the payload lists every move.
DBegin ==
    /\ rq.pc = "begin"
    /\ jr' = [jr EXCEPT ![rq.j] = [ph |-> "prepared", mv |-> rq.plan, audit |-> "none"]]
    /\ rq' = [rq EXCEPT !.pc = "mkdir", !.i = Min(rq.plan)]
    /\ UNCHANGED <<ent, extra, diskv, usr, rc, claims, up, boot, cnt>>

\* Where the request goes when the move of rq.i has failed and its own stage is cleared: the moved files
\* are put back, newest first (rollbackTrash, T:delete.go:266-291).
StartBack(r) == IF r.moved = {} THEN [r EXCEPT !.pc = "fail", !.i = 0]
                ELSE [r EXCEPT !.pc = "bstat", !.i = Max(r.moved)]
NextBack(r) == LET prev == {e \in r.moved : e < r.i}
               IN IF prev = {} THEN [r EXCEPT !.pc = "fail", !.i = 0]
                  ELSE [r EXCEPT !.pc = "bstat", !.i = Max(prev)]
\* A rollback or cleanup step the Repository refuses.  As cited the error is dropped and the request goes
\* on to `otherwise`; with amendment 040 the request ends and the journal stays running for recovery.
Refused(r, otherwise) == IF Refusal = "defer" THEN [r EXCEPT !.pc = "release"] ELSE otherwise
Keep(r) == [r EXCEPT !.kept = @ \cup {r.i}]                               \* G8 a file that stays is kept
\* RemovePrivate of a trash directory is not recursive: a directory with its file in it stays.
RmDir(t) == [tr EXCEPT ![t].dir = IF tr[t].file = 0 THEN FALSE ELSE @]

\* E2 file_moved is four file operations (moveToTrash, T:delete.go:223-264; trash-record-on-disk F1-F3):
\* the trash directory, the info sidecar, the link, the unlink of the original name.
DMkdir ==
    /\ rq.pc = "mkdir"
    /\ IF up THEN /\ tr' = [tr EXCEPT ![Tid(rq.j, rq.i)].dir = TRUE]
                  /\ rq' = [rq EXCEPT !.pc = "info"]
       ELSE /\ tr' = tr
            /\ rq' = StartBack(rq)                                       \* E5 when nothing was moved
    /\ UNCHANGED <<catv, at, usr, rc, claims, up, boot, cnt>>

DInfo ==
    /\ rq.pc = "info"
    /\ IF up THEN /\ tr' = [tr EXCEPT ![Tid(rq.j, rq.i)].info = TRUE]
                  /\ rq' = [rq EXCEPT !.pc = "link"]
       ELSE /\ tr' = tr
            /\ rq' = [rq EXCEPT !.pc = "cdir"]
    /\ UNCHANGED <<catv, at, usr, rc, claims, up, boot, cnt>>

\* MoveNoReplace, first half.  The source must be there; the destination is a directory of its own.
DLink ==
    /\ rq.pc = "link"
    /\ IF up /\ at[rq.i] # 0
       THEN /\ tr' = [tr EXCEPT ![Tid(rq.j, rq.i)].file = at[rq.i]]
            /\ rq' = [rq EXCEPT !.pc = "unlink"]
       ELSE /\ tr' = tr
            /\ rq' = [rq EXCEPT !.pc = "cinfo"]
    /\ UNCHANGED <<catv, at, usr, rc, claims, up, boot, cnt>>

\* MoveNoReplace, second half (same handle: no admission between the two).
DUnlink ==
    /\ rq.pc = "unlink"
    /\ at' = [at EXCEPT ![rq.i] = 0]
    /\ LET rest == {e \in rq.plan : e > rq.i}
       IN rq' = IF rest = {} THEN [rq EXCEPT !.pc = "advance", !.i = 0, !.moved = @ \cup {rq.i}]
                ELSE [rq EXCEPT !.pc = "mkdir", !.i = Min(rest), !.moved = @ \cup {rq.i}]
    /\ UNCHANGED <<catv, tr, usr, rc, claims, up, boot, cnt>>

\* F4 stage_failed_cleanup: the failed move's sidecar, then its directory.
DCInfo ==
    /\ rq.pc = "cinfo"
    /\ IF up THEN /\ tr' = [tr EXCEPT ![Tid(rq.j, rq.i)].info = FALSE]
                  /\ rq' = [rq EXCEPT !.pc = "cdir"]
       ELSE /\ tr' = tr
            /\ rq' = Refused(rq, [rq EXCEPT !.pc = "cdir"])
    /\ UNCHANGED <<catv, at, usr, rc, claims, up, boot, cnt>>

DCDir ==
    /\ rq.pc = "cdir"
    /\ IF up THEN /\ tr' = RmDir(Tid(rq.j, rq.i))
                  /\ rq' = StartBack(rq)
       ELSE /\ tr' = tr
            /\ rq' = Refused(rq, StartBack(rq))
    /\ UNCHANGED <<catv, at, usr, rc, claims, up, boot, cnt>>

\* Rollback of the moved file rq.i: is it in the trash (T:delete.go:278-281)?
DBStat ==
    /\ rq.pc = "bstat"
    /\ rq' = IF up THEN (IF tr[Tid(rq.j, rq.i)].file # 0 THEN [rq EXCEPT !.pc = "blink"] ELSE NextBack(rq))
             ELSE Refused(rq, NextBack(IF Refusal = "kept" THEN Keep(rq) ELSE rq))
    /\ UNCHANGED <<catv, diskv, usr, rc, claims, up, boot, cnt>>

\* F5a / F5b: the move back never replaces; a file that cannot go back is kept (T:delete.go:282-286).
DBLink ==
    /\ rq.pc = "blink"
    /\ IF up /\ at[rq.i] = 0                                              \* G6 the original path is free
       THEN /\ at' = [at EXCEPT ![rq.i] = tr[Tid(rq.j, rq.i)].file]
            /\ rq' = [rq EXCEPT !.pc = "bunlink"]
       ELSE /\ at' = at
            /\ rq' = NextBack(Keep(rq))
    /\ UNCHANGED <<catv, tr, usr, rc, claims, up, boot, cnt>>

DBUnlink ==
    /\ rq.pc = "bunlink"
    /\ tr' = [tr EXCEPT ![Tid(rq.j, rq.i)].file = 0]
    /\ rq' = [rq EXCEPT !.pc = "binfo"]
    /\ UNCHANGED <<catv, at, usr, rc, claims, up, boot, cnt>>

\* F8 remove_record after the move back.
DBInfo ==
    /\ rq.pc = "binfo"
    /\ IF up THEN /\ tr' = [tr EXCEPT ![Tid(rq.j, rq.i)].info = FALSE]
                  /\ rq' = [rq EXCEPT !.pc = "bdir"]
       ELSE /\ tr' = tr
            /\ rq' = Refused(rq, [rq EXCEPT !.pc = "bdir"])
    /\ UNCHANGED <<catv, at, usr, rc, claims, up, boot, cnt>>

DBDir ==
    /\ rq.pc = "bdir"
    /\ IF up THEN /\ tr' = RmDir(Tid(rq.j, rq.i))
                  /\ rq' = NextBack(rq)
       ELSE /\ tr' = tr
            /\ rq' = Refused(rq, NextBack(rq))
    /\ UNCHANGED <<catv, at, usr, rc, claims, up, boot, cnt>>

\* E3, E4, E5: prepared -> rolled_back, audit `failed`.  As written the kept files are "committed
\* separately", after this transaction; with amendment 042 they become trashed in it.
DFail ==
    /\ rq.pc = "fail" /\ jr[rq.j].ph = "prepared"
    /\ LET now == IF KeptTx = "same" THEN rq.kept ELSE {}
       IN /\ DoC1(rq.j, now)
          /\ rq' = [rq EXCEPT !.pc = IF rq.kept \ now = {} THEN "release" ELSE "keep"]
    /\ jr' = [jr EXCEPT ![rq.j].ph = "rolled_back", ![rq.j].audit = "failed"]
    /\ UNCHANGED <<diskv, usr, rc, claims, up, boot, cnt>>

\* E4 as written: the second transaction, for the kept files, "with no new journal completion"
\* (commitTrash with complete = false, T:delete.go:196-200).
DKeep ==
    /\ rq.pc = "keep"
    /\ DoC1(rq.j, rq.kept)
    /\ rq' = [rq EXCEPT !.pc = "release"]
    /\ UNCHANGED <<jr, diskv, usr, rc, claims, up, boot, cnt>>

\* E6 advance_filesystem_applied: prepared -> filesystem_applied.
DAdvance ==
    /\ rq.pc = "advance" /\ jr[rq.j].ph = "prepared"
    /\ jr' = [jr EXCEPT ![rq.j].ph = "applied"]
    /\ rq' = [rq EXCEPT !.pc = "commit"]
    /\ UNCHANGED <<ent, extra, diskv, usr, rc, claims, up, boot, cnt>>

\* E7 catalog_commit: entries trashed, journal completed, audit `succeeded`, one transaction.
DCommit ==
    /\ rq.pc = "commit" /\ jr[rq.j].ph = "applied"
    /\ DoC1(rq.j, jr[rq.j].mv)
    /\ jr' = [jr EXCEPT ![rq.j].ph = "completed", ![rq.j].audit = "succeeded"]
    /\ rq' = [rq EXCEPT !.pc = "release"]
    /\ UNCHANGED <<diskv, usr, rc, claims, up, boot, cnt>>

\* E8, E13 and the failure write that fails: a transaction is withdrawn or the writer has stopped; the
\* request returns its error and the journal stays as it is.  As written the error of the failure write is
\* only logged and the kept files are committed all the same (T:service.go:326-328, QUESTIONS E272).
AfterError == IF rq.pc = "fail" /\ KeptTx = "after" /\ rq.kept # {} THEN "keep" ELSE "release"
DTxError ==
    /\ rq.pc \in {"advance", "commit", "fail", "keep"} /\ cnt.abandons < MaxAbandon
    /\ rq' = [rq EXCEPT !.pc = AfterError]                                \* G7 every exit releases (K2, K5)
    /\ Bump("abandons")
    /\ UNCHANGED <<catv, diskv, usr, rc, claims, up, boot>>

\* E13 between file operations: the request's deadline has passed; nothing more is moved or put back.
DCancel ==
    /\ rq.pc \in {"mkdir", "info", "link", "cinfo", "cdir", "bstat", "blink", "binfo", "bdir"}
    /\ cnt.abandons < MaxAbandon
    /\ rq' = [rq EXCEPT !.pc = "release"]
    /\ Bump("abandons")
    /\ UNCHANGED <<catv, diskv, usr, rc, claims, up, boot>>

\* K2: the deferred releases.
DRelease ==
    /\ rq.pc = "release"
    /\ claims' = Dropped("d")
    /\ rq' = Idle
    /\ UNCHANGED <<catv, diskv, usr, rc, up, boot, cnt>>

DStep == \/ DView \/ DClaim \/ DCheck \/ DBegin \/ DMkdir \/ DInfo \/ DLink \/ DUnlink \/ DCInfo \/ DCDir
         \/ DBStat \/ DBLink \/ DBUnlink \/ DBInfo \/ DBDir \/ DFail \/ DKeep \/ DAdvance \/ DCommit
         \/ DRelease

----------------------------------------------------------------------------
(* Recovery (T:recover.go:33-59, :138-200): at startup, then hourly (trash-maintenance-pass M1, M4).
   The disk decides per move, by the decision table. *)

RStart ==
    /\ ~boot /\ rc.pc = "idle" /\ \E j \in Jids : Running(j)
    /\ MaxPass = 0 \/ cnt.passes < MaxPass
    /\ rc' = [RIdle EXCEPT !.pc = "list"]
    /\ cnt' = IF MaxPass = 0 THEN cnt ELSE [cnt EXCEPT !.passes = @ + 1]
    /\ UNCHANGED <<catv, diskv, usr, rq, claims, up, boot>>

\* ListIncompleteLifecycleOperations: one read.  completed, rolled_back x E10: not listed.
RList ==
    /\ rc.pc = "list"
    /\ rc' = [rc EXCEPT !.pc = "next", !.todo = {j \in Jids : Running(j)}]
    /\ UNCHANGED <<catv, diskv, usr, rq, claims, up, boot, cnt>>

\* claimJournal.  E12 / E11: a journal whose Assets or entries another action holds is still running in
\* this process, or busy; it is left for the next pass.  The pass ends when nothing is left.
RNext ==
    /\ rc.pc = "next"
    /\ IF rc.todo = {}
       THEN /\ rc' = RIdle
            /\ boot' = FALSE
            /\ claims' = claims
       ELSE LET j == Min(rc.todo)
            IN /\ boot' = boot
               /\ IF Free(JKeys(j))                                       \* G1 a held journal is skipped
                  THEN /\ claims' = Taken(JKeys(j), "r")
                       /\ rc' = [rc EXCEPT !.pc = "locate", !.j = j, !.i = Min(jr[j].mv), !.moved = {}]
                  ELSE /\ claims' = claims
                       /\ rc' = [rc EXCEPT !.todo = @ \ {j}]
    /\ UNCHANGED <<catv, diskv, usr, rq, up, cnt>>

RAdvance(r) == LET rest == {e \in jr[r.j].mv : e > r.i}
               IN IF rest = {} THEN [r EXCEPT !.pc = "commit", !.i = 0] ELSE [r EXCEPT !.pc = "locate", !.i = Min(rest)]

\* locate (T:recover.go:111-136): a file at the trash path was moved.  E11: a Repository that does not
\* answer leaves the journal running.
RLocate ==
    /\ rc.pc = "locate"
    /\ LET t == Tid(rc.j, rc.i)
       IN rc' = IF ~up THEN [rc EXCEPT !.pc = "rrelease"]                 \* G9 no answer is not "not there" 
                ELSE IF tr[t].file = 0 THEN [rc EXCEPT !.pc = "rinfo"]    \* G3 moved means the file is in the trash
                ELSE IF at[rc.i] # 0 THEN [rc EXCEPT !.pc = "drop"]
                ELSE RAdvance([rc EXCEPT !.moved = @ \cup {rc.i}])
    /\ UNCHANGED <<catv, diskv, usr, rq, claims, up, boot, cnt>>

\* F11 recover_dedupe: DropDuplicateLink removes the original name only when it is the same file; a
\* different file at the original path arrived after the move and stays.  Counted as moved either way.
RDrop ==
    /\ rc.pc = "drop"
    /\ IF ~up THEN /\ at' = at
                   /\ rc' = [rc EXCEPT !.pc = "rrelease"]
       ELSE /\ at' = [at EXCEPT ![rc.i] = IF at[rc.i] = tr[Tid(rc.j, rc.i)].file    \* G5 the same file
                                          THEN 0                                    \* G4 one name is left
                                          ELSE @]
            /\ rc' = RAdvance([rc EXCEPT !.moved = @ \cup {rc.i}])
    /\ UNCHANGED <<catv, tr, usr, rq, claims, up, boot, cnt>>

\* Not moved: removeTrashRecord (F8, F10): the sidecar, then the directory.
RRmInfo ==
    /\ rc.pc = "rinfo"
    /\ IF up THEN /\ tr' = [tr EXCEPT ![Tid(rc.j, rc.i)].info = FALSE]
                  /\ rc' = [rc EXCEPT !.pc = "rdir"]
       ELSE /\ tr' = tr
            /\ rc' = IF Refusal = "defer" THEN [rc EXCEPT !.pc = "rrelease"] ELSE [rc EXCEPT !.pc = "rdir"]
    /\ UNCHANGED <<catv, at, usr, rq, claims, up, boot, cnt>>

RRmDir ==
    /\ rc.pc = "rdir"
    /\ IF up THEN /\ tr' = RmDir(Tid(rc.j, rc.i))
                  /\ rc' = RAdvance(rc)
       ELSE /\ tr' = tr
            /\ rc' = IF Refusal = "defer" THEN [rc EXCEPT !.pc = "rrelease"] ELSE RAdvance(rc)
    /\ UNCHANGED <<catv, at, usr, rq, claims, up, boot, cnt>>

\* E10 recover: prepared, filesystem_applied -> completed, audit `recovered`, the moved files trashed, one
\* transaction.  A journal that is no longer running refuses the whole transaction (Qo:46-57).
RCommit ==
    /\ rc.pc = "commit"
    /\ IF Running(rc.j)                                                   \* G2 WHERE status = 'running'
       THEN /\ DoC1(rc.j, rc.moved)
            /\ jr' = [jr EXCEPT ![rc.j].ph = "completed", ![rc.j].audit = "recovered"]
       ELSE UNCHANGED catv
    /\ rc' = [rc EXCEPT !.pc = "rrelease"]
    /\ UNCHANGED <<diskv, usr, rq, claims, up, boot, cnt>>

\* The recovery transaction fails: the journal waits for the next pass.
RCommitError ==
    /\ rc.pc = "commit" /\ cnt.rfaults < MaxRecFault
    /\ rc' = [rc EXCEPT !.pc = "rrelease"]
    /\ Bump("rfaults")
    /\ UNCHANGED <<catv, diskv, usr, rq, claims, up, boot>>

RRelease ==
    /\ rc.pc = "rrelease"
    /\ claims' = Dropped("r")
    /\ rc' = [rc EXCEPT !.pc = "next", !.todo = @ \ {rc.j}, !.j = 0, !.i = 0, !.moved = {}]
    /\ UNCHANGED <<catv, diskv, usr, rq, up, boot, cnt>>

RStep == RList \/ RNext \/ RLocate \/ RDrop \/ RRmInfo \/ RRmDir \/ RCommit \/ RRelease

----------------------------------------------------------------------------
(* What runs beside them. *)

\* The user's file manager, a sync tool, an upload: a file at an original path that is free.  Not between
\* the two halves of one MoveNoReplace call on that path (a crash can fall there; the user's hand cannot).
InMove(e) == rq.pc \in {"unlink", "bunlink"} /\ rq.i = e
UserPut(e, k) ==
    /\ at[e] = 0 /\ usr[e].put = "no" /\ cnt.puts < MaxPut /\ ~InMove(e)
    /\ k \in {"twin", "other"}
    /\ at' = [at EXCEPT ![e] = 2]
    /\ usr' = [usr EXCEPT ![e].put = k]
    /\ Bump("puts")
    /\ UNCHANGED <<catv, tr, rq, rc, claims, up, boot>>

UserRemove(e) ==
    /\ at[e] # 0 /\ cnt.removes < MaxRemove /\ ~InMove(e)
    /\ at' = [at EXCEPT ![e] = 0]
    /\ usr' = [usr EXCEPT ![e].rm = @ \cup {at[e]}]
    /\ Bump("removes")
    /\ UNCHANGED <<catv, tr, rq, rc, claims, up, boot>>

\* The walk, one path, observation and write in one step (repository-entry A2, A4a, A4b, A6, A7).  It takes
\* no claim.  A vanished row is dropped instead when its Asset keeps another row (A7; amendment 014).
Scan(e, drop) ==
    /\ ~boot
    /\ LET r == ent[e]
           others == \E o \in Entries : o # e /\ AssetOf(o) = AssetOf(e) /\ ent[o].st # "none"
           new == CASE r.st \in {"present", "pending"} /\ at[e] = 0 ->
                         IF drop /\ others THEN [st |-> "none", tid |-> 0, tup |-> 1] ELSE [r EXCEPT !.st = "missing"]
                    [] r.st = "present" /\ at[e] # 0 /\ Tuple(e, at[e]) # r.tup -> [r EXCEPT !.st = "pending"]
                    [] r.st = "missing" /\ at[e] # 0 ->
                         [r EXCEPT !.st = IF Tuple(e, at[e]) = r.tup THEN "present" ELSE "pending"]
                    [] OTHER -> r
       IN /\ new # r
          /\ ent' = [ent EXCEPT ![e] = new]
    /\ UNCHANGED <<extra, jr, diskv, usr, rq, rc, claims, up, boot, cnt>>

\* The hash commit (B1): the row is present on the tuple of the file that is there.
Hash(e) ==
    /\ ~boot /\ ent[e].st = "pending" /\ at[e] # 0
    /\ ent' = [ent EXCEPT ![e] = [@ EXCEPT !.st = "present", !.tup = Tuple(e, at[e])]]
    /\ UNCHANGED <<extra, jr, diskv, usr, rq, rc, claims, up, boot, cnt>>

\* Another trash action claims an Asset and lets it go (restore-assets-operation R13, trash-purge P10).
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

\* E9 crash_or_restart: memory is gone (K4), rows and disk stay.  Startup recovers the trash journals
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
    \/ \E S \in SUBSET Assets : DStart(S)
    \/ DStep \/ DTxError \/ DCancel
    \/ RStart \/ RStep \/ RCommitError
    \/ \E e \in Entries : \/ \E k \in {"twin", "other"} : UserPut(e, k)
                          \/ UserRemove(e)
                          \/ \E d \in BOOLEAN : Scan(e, d)
                          \/ Hash(e)
    \/ \E a \in Assets : OClaim(a)
    \/ ORelease \/ RepoDown \/ RepoUp \/ Crash

Spec == Init /\ [][Next]_vars

\* The server's own steps are fair; a request's arrival, a fault, an abandoned request, the user and a
\* crash are not.
LiveSpec ==
    /\ Spec
    /\ WF_vars(DStep) /\ WF_vars(RStart) /\ WF_vars(RStep) /\ WF_vars(RepoUp) /\ WF_vars(ORelease)

----------------------------------------------------------------------------
(* Checks *)

TypeOK ==
    /\ ent \in [Entries -> [st : {"none", "present", "pending", "missing", "trashed"}, tid : {0} \cup Tids,
                            tup : {1, 2}]]
    /\ extra \in [Tids -> 0..2]
    /\ at \in [Entries -> 0..2]
    /\ usr \in [Entries -> [put : {"no", "twin", "other"}, rm : SUBSET {1, 2}]]
    /\ tr \in [Tids -> [file : 0..2, dir : BOOLEAN, info : BOOLEAN]]
    /\ jr \in [Jids -> [ph : {"none", "prepared", "applied", "completed", "rolled_back"}, mv : SUBSET Entries,
                        audit : {"none", "succeeded", "failed", "recovered"}]]
    /\ rq.pc \in {"idle", "view", "claim", "check", "begin", "mkdir", "info", "link", "unlink", "cinfo", "cdir",
                  "bstat", "blink", "bunlink", "binfo", "bdir", "fail", "keep", "advance", "commit", "release"}
    /\ rq.sel \subseteq Assets /\ rq.plan \subseteq Entries /\ rq.vt \subseteq Entries
    /\ rq.j \in {0} \cup Jids /\ rq.i \in {0} \cup Entries
    /\ rq.moved \subseteq Entries /\ rq.kept \subseteq Entries
    /\ rc.pc \in {"idle", "list", "next", "locate", "drop", "rinfo", "rdir", "commit", "rrelease"}
    /\ rc.todo \subseteq Jids /\ rc.j \in {0} \cup Jids /\ rc.i \in {0} \cup Entries /\ rc.moved \subseteq Entries
    /\ \A c \in claims : c[2] \in {"d", "r", "o"}
    /\ up \in BOOLEAN /\ boot \in BOOLEAN

\* INV-32: a key has one owner, and the owner is an action in flight.  A Delete holds its Assets from its
\* View on and its entries and trash ids from the check to its last step; recovery holds the journal's keys
\* while it looks at the journal's files.
ClaimsOwned ==
    /\ \A c, d \in claims : c[1] = d[1] => c[2] = d[2]
    /\ \A c \in claims : /\ c[2] = "d" => rq.pc # "idle"
                         /\ c[2] = "r" => rc.pc \in {"locate", "drop", "rinfo", "rdir", "commit", "rrelease"}
    /\ rq.pc \notin {"idle", "release"} => \A k \in AKeys(rq.sel) : <<k, "d">> \in claims
    /\ rq.pc \notin {"idle", "view", "claim", "release"} => \A k \in EKeys(rq.j, rq.plan) : <<k, "d">> \in claims
    /\ rc.pc \in {"locate", "drop", "rinfo", "rdir", "commit"} => \A k \in JKeys(rc.j) : <<k, "r">> \in claims

\* The States column.  A row is trashed exactly when it has a trash id, and that id is one a journal minted
\* for this entry.
RowsWellFormed ==
    \A e \in Entries : /\ (ent[e].st = "trashed") = (ent[e].tid # 0)
                       /\ ent[e].tid # 0 => EntOf(ent[e].tid) = e

\* INV-27, INV-34: a file in the trash is named by a trashed row or by a running journal (or, with E4 as
\* written, by the request that is between its two transactions).
Owed(t) == rq.pc = "keep" /\ rq.j = JrOf(t) /\ EntOf(t) \in rq.kept
FileKnown == \A t \in Tids : tr[t].file # 0 => Known(t) \/ Named(t) \/ Owed(t)

\* trash-record-on-disk: a directory or a sidecar without a trashed row (`staged`, `emptied`) is a state on
\* the way, under a running journal; none is left behind when the journal has ended.
NoLitter == \A t \in Tids : (tr[t].dir \/ tr[t].info) => Known(t) \/ Named(t) \/ Owed(t)

\* repository-entry `trashed x C1`: one trashed row per trash record.
OneRowPerRecord == \A t \in Tids : Rows(t) <= 1

\* INV-27 the other way: a trashed row has its file in the trash (nothing in this model takes it out).
RowHasFile == \A t \in Tids : Known(t) => tr[t].file # 0

\* `filesystem_applied`: all n files are in the trash.
AppliedMeansMoved ==
    \A j \in Jids : jr[j].ph = "applied" => \A e \in jr[j].mv : tr[Tid(j, e)].file # 0 /\ at[e] # tr[Tid(j, e)].file

\* `completed` with audit `succeeded`: every move has its trashed row (INV-26, all or nothing).
SucceededMeansAll ==
    \A j \in Jids : jr[j].audit = "succeeded" => \A e \in jr[j].mv : Known(Tid(j, e))

\* "A file is never lost and never left under two names" (T:recover.go:27).
Somewhere(e, f) == at[e] = f \/ \E t \in Tids : EntOf(t) = e /\ tr[t].file = f
NeverLost ==
    \A e \in Entries : /\ 1 \notin usr[e].rm => Somewhere(e, 1)
                       /\ (usr[e].put # "no" /\ 2 \notin usr[e].rm) => Somewhere(e, 2)
OneName ==
    \A t \in Tids : (tr[t].file # 0 /\ at[EntOf(t)] = tr[t].file) => Running(JrOf(t))

\* The table, as steps.  A journal row moves only along the cells that are not `refused`, by the actor the
\* cell names; its payload is written once and its audit row once.
JournalSteps ==
    \A j \in Jids :
        LET a == jr[j].ph
            b == jr'[j].ph
            byReq(pc) == rq.pc = pc /\ rq.j = j
            byRec == rc.pc = "commit" /\ rc.j = j
        IN /\ a # b =>
                \/ a = "none" /\ b = "prepared" /\ byReq("begin") /\ jr'[j].audit = "none"                 \* E1
                \/ a = "prepared" /\ b = "applied" /\ byReq("advance") /\ jr'[j].audit = "none"            \* E6
                \/ a = "prepared" /\ b = "rolled_back" /\ byReq("fail") /\ jr'[j].audit = "failed"         \* E3, E4, E5
                \/ a = "applied" /\ b = "completed" /\ byReq("commit") /\ jr'[j].audit = "succeeded"       \* E7
                \/ a \in {"prepared", "applied"} /\ b = "completed" /\ byRec /\ jr'[j].audit = "recovered" \* E10
           /\ a = b => jr'[j].audit = jr[j].audit
           /\ a # "none" => jr'[j].mv = jr[j].mv

\* E2: a file enters the trash by the request that holds its entry and its trash id, under its own
\* prepared journal.  It leaves the trash only by that request's rollback, to its original path.
Mine(e, t) == <<<<"entry", e>>, "d">> \in claims /\ <<<<"trash", t>>, "d">> \in claims
FileMoves ==
    \A t \in Tids :
        /\ (tr[t].file = 0 /\ tr'[t].file # 0) =>
                /\ rq.pc = "link" /\ rq.j = JrOf(t) /\ rq.i = EntOf(t)
                /\ jr[JrOf(t)].ph = "prepared" /\ Mine(EntOf(t), t)
        /\ (tr[t].file # 0 /\ tr'[t].file # tr[t].file) =>
                /\ rq.pc = "bunlink" /\ rq.j = JrOf(t) /\ jr[JrOf(t)].ph = "prepared" /\ Mine(EntOf(t), t)
                /\ at[EntOf(t)] = tr[t].file /\ tr'[t].file = 0

\* The original name of a file goes only when the same file is in the trash, or by the user's hand.
NameGoes ==
    \A e \in Entries : (at[e] # 0 /\ at'[e] # at[e]) =>
        \/ at'[e] = 0 /\ at[e] \in usr'[e].rm /\ at[e] \notin usr[e].rm
        \/ at'[e] = 0 /\ \E t \in Tids : EntOf(t) = e /\ tr[t].file = at[e]

\* A row is trashed, or a trashed row inserted, only in the transaction that ends the journal of its trash
\* id (E7, E10, E4) or, as written, in E4's second transaction; and only for a file that is in the trash.
RowTrashed ==
    \A t \in Tids : (Rows(t)' > Rows(t)) =>
        /\ tr[t].file # 0
        /\ \/ Running(JrOf(t)) /\ ~Running(JrOf(t))'
           \/ Owed(t)

Conf == JournalSteps /\ FileMoves /\ NameGoes /\ RowTrashed
Conformance == [][Conf]_vars

\* Liveness.  Every journal ends: committed, rolled back or recovered.
JournalEnds == \A j \in Jids : [](Running(j) => <>~Running(j))
\* Every request returns.
RequestEnds == [](rq.pc # "idle" => <>(rq.pc = "idle"))
=============================================================================
