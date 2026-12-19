--------------------------- MODULE AssetLifecycle ---------------------------
(* The machine `asset-lifecycle` (migration/design/machines/asset-lifecycle.md): `assets.lifecycle_state`
   of one Asset, a value derived from the Asset's `repository_entries` rows and recomputed by its writer in
   the transaction of every entry write (DESIGN 4.2: no triggers), and every writer of those rows that runs
   beside another: Delete and Restore (journaled, DESIGN 6.8), the purges (expiry, delete-permanently, empty
   trash, remove-missing), the scan walk, the hash pass, an upload, and recovery after a crash.  One
   content, so at most one Asset at a time; one Repository with the paths `Paths`.
   The catalog (`ent`, `ast`, `gen`, the journals `tj`, `rj`) and the disk (`disk`, `dirty`, `tfile`)
   survive a crash; everything else is memory.  One action is one atomic step: one writer transaction, one
   file operation, one claim.  README.md maps the actions to the cells of the tables. *)
EXTENDS Naturals, FiniteSets

CONSTANTS
    Paths,              \* media paths of the Repository
    None,
    MaxE,               \* entry ids are 1..MaxE
    MaxT,               \* trash ids are 1..MaxT
    MaxEnv,             \* file operations of the user in the tree (copy in, remove, touch, replace by a directory)
    MaxUpload,
    MaxDelete,          \* Delete requests
    MaxRestore,         \* Restore requests
    MaxPurge,           \* purge requests: expiry passes, delete-permanently, empty trash, remove-missing
    MaxScan,            \* observations of the scan walk; 0: no bound
    MaxUnsup,           \* hash passes that find a file the user changed unsupported (B2)
    MaxCrash,
    MayAbandon,         \* TRUE: a request may end with its journal left `running` (E8, E13; R7, R9, R14)
    RecoveryMayBlock,   \* TRUE: startup recovery may leave a journal `running` (E11, R12: Repository offline)
    Dirs,               \* TRUE: the user may replace a file by a directory of the same name (A8)
    Amend014a,          \* FALSE: A8 kind_changed deletes the row, as the table has it.  Amendment 014, part 1
    Amend014b,          \* FALSE: C3 restore_path_taken as the table has it.  Amendment 014, part 2
    Amend015,           \* FALSE: no purge is fenced by a journal and begin-journal trusts its View.  Amendment 015
    Amend016            \* FALSE: recovery of a Restore counts any file at the restored path as moved.  Amendment 016

Eids == 1..MaxE
Tids == 1..MaxT

VARIABLES
    disk,       \* disk[p]: "none", "file" (a copy of the content), "dir"
    dirty,      \* paths whose file has another stat tuple than its entry recorded
    tfile,      \* trash ids whose file is in `.lumilio/trash/files/<id>/`
    ent,        \* repository_entries: id -> row
    ast,        \* assets.lifecycle_state of the Asset; "none": no Asset row
    gen,        \* asset_id of the Asset (of the last one, when there is none)
    tj,         \* the Delete journal (`trash-assets-operation`); ph "none": no running row
    rj,         \* the Restore journal (`restore-assets-operation`)
    tm,         \* the Delete request in flight: its claims, its View, its moves
    rm,         \* the Restore request in flight
    pg,         \* a purge of trashed entries in flight (`trash-purge`)
    rmv,        \* a remove-missing request in flight
    up,         \* the path an upload has written and not yet bound
    sc,         \* the scan walk's observation of one path, not yet committed
    boot,       \* TRUE between a crash and the end of startup step 5 (DESIGN 8.2)
    envs, ups, dels, rests, purges, scans, unsups, crashes

diskv == <<disk, dirty, tfile>>
catv == <<ent, ast, gen>>
jv == <<tj, rj>>
opv == <<tm, rm, pg, rmv, up>>
cnt == <<envs, ups, dels, rests, purges, scans, unsups, crashes>>
vars == <<disk, dirty, tfile, ent, ast, gen, tj, rj, tm, rm, pg, rmv, up, sc, boot, envs, ups, dels, rests, purges, scans, unsups, crashes>>

NoEnt == [st |-> "none", p |-> None, aid |-> 0, tid |-> 0, exp |-> FALSE]
NoTj == [ph |-> "none", aid |-> 0, moves |-> {}]
NoRj == [ph |-> "none", aid |-> 0, moves |-> {}]
IdleTm == [pc |-> "idle", aid |-> 0, view |-> {}, chg |-> {}, moves |-> {}]
IdleRm == [pc |-> "idle", aid |-> 0, view |-> {}]
IdlePg == [pc |-> "idle", kind |-> "none", list |-> {}]
IdleRmv == [pc |-> "idle", list |-> {}]
NoScan == [p |-> None, seen |-> "none", chg |-> FALSE, ok |-> FALSE]

----------------------------------------------------------------------------
(* The catalog *)

Mine(E, g) == {i \in Eids : E[i].st # "none" /\ E[i].aid = g}
LiveAt(p) == {i \in Eids : ent[i].st \in {"pending", "present"} /\ ent[i].p = p}       \* M:1870: one per path
WalkAt(p) == {i \in Eids : ent[i].st \in {"pending", "present", "unsupported"} /\ ent[i].p = p}   \* what the walk lists
UnsupAt(p) == {i \in Eids : ent[i].st = "unsupported" /\ ent[i].p = p}
MissingAt(p) == {i \in Eids : ent[i].st = "missing" /\ ent[i].p = p}

\* The recompute of the three old triggers (input, Guards; M:2023-2040): a CASE without ELSE.
Calc(E, g) ==
    LET S == {E[i].st : i \in Mine(E, g)} IN
    IF S \cap {"present", "pending"} # {} THEN "active"               \* G7 pending_hash counts as active
    ELSE IF "missing" \in S THEN "missing"                            \* G6 missing beats trashed
    ELSE IF "trashed" \in S THEN "trashed"
    ELSE "null"                                                       \* no entry, or `unsupported` entries only
\* L1 to L3: the value the CASE gives.  (none) x L1 to L4: no row, no write.
Recompute(old, E, g) ==
    IF old = "none" THEN old
    ELSE IF Calc(E, g) = "null" THEN old                              \* G20 L4: no value, no write
    ELSE Calc(E, g)

\* Ids something still names are not given to a new row (an id is never reused in the catalog).
RefE == {m.e : m \in tj.moves} \cup {m.e : m \in tm.moves} \cup {v.e : v \in tm.view}
        \cup {m.e : m \in rj.moves} \cup {v.e : v \in rm.view} \cup {x.e : x \in pg.list} \cup rmv.list
FreeE == {i \in Eids : ent[i].st = "none" /\ i \notin RefE}
NewE == CHOOSE i \in FreeE : \A j \in FreeE : i <= j
UsedT == tfile \cup {ent[i].tid : i \in Eids} \cup {m.tid : m \in tj.moves} \cup {m.tid : m \in tm.moves}
         \cup {m.tid : m \in rj.moves} \cup {v.tid : v \in rm.view} \cup {x.tid : x \in pg.list}
FreeT == Tids \ UsedT
Inj(S, T) == CHOOSE f \in [S -> T] : \A x, y \in S : x # y => f[x] # f[y]

\* The scan's compare-and-swap on the row revision: a row of the observed path written since the
\* observation makes the walk's write of that path a no-op.
ScTouch(P) == IF sc.p \in P THEN [sc EXCEPT !.ok = FALSE] ELSE sc

JournalNames == (tj.ph # "none" /\ tj.aid = gen) \/ (rj.ph # "none" /\ rj.aid = gen)
Fenced == Amend015 /\ JournalNames                                    \* G19 the purge does not orphan an Asset a running journal names
AssetThere(a) == ~Amend015 \/ (ast # "none" /\ gen = a)                \* G18 begin-journal decides on the catalog as it then is

\* Trash claims (`trash-claim`): asset keys and entry keys; all or `busy` at once.
AssetClaimed == tm.pc # "idle" \/ rm.pc # "idle" \/ (pg.pc # "idle" /\ pg.kind = "perm")
EntryClaims == {v.e : v \in tm.view} \cup {m.e : m \in tm.moves} \cup {v.e : v \in rm.view}
               \cup (IF pg.pc = "claimed" THEN {x.e : x \in pg.list} ELSE {})

----------------------------------------------------------------------------
(* Initial states: a Repository with one file nobody has scanned; an active Asset; a trashed Asset. *)

Init ==
    /\ dirty = {} /\ tj = NoTj /\ rj = NoRj /\ tm = IdleTm /\ rm = IdleRm /\ pg = IdlePg /\ rmv = IdleRmv
    /\ up = None /\ sc = NoScan /\ boot = FALSE
    /\ envs = 0 /\ ups = 0 /\ dels = 0 /\ rests = 0 /\ purges = 0 /\ scans = 0 /\ unsups = 0 /\ crashes = 0
    /\ LET p == CHOOSE q \in Paths : TRUE IN
        \/ /\ disk = [q \in Paths |-> IF q = p THEN "file" ELSE "none"] /\ tfile = {}
           /\ ent = [i \in Eids |-> NoEnt] /\ ast = "none" /\ gen = 0
        \/ /\ disk = [q \in Paths |-> IF q = p THEN "file" ELSE "none"] /\ tfile = {}
           /\ ent = [i \in Eids |-> IF i = 1 THEN [st |-> "present", p |-> p, aid |-> 1, tid |-> 0, exp |-> FALSE] ELSE NoEnt]
           /\ ast = "active" /\ gen = 1
        \/ /\ disk = [q \in Paths |-> "none"] /\ tfile = {1}
           /\ ent = [i \in Eids |-> IF i = 1 THEN [st |-> "trashed", p |-> p, aid |-> 1, tid |-> 1, exp |-> FALSE] ELSE NoEnt]
           /\ ast = "trashed" /\ gen = 1

----------------------------------------------------------------------------
(* The user's file manager, and time *)

\* A Delete compares each file with the stat tuple of its own View (T:delete.go:144), not with the row as
\* it is by then: a file the user wrote after the View differs, whatever a scan has recorded since.
TmSees(P) == IF tm.pc = "viewed" THEN [tm EXCEPT !.chg = @ \cup P] ELSE tm

UserAdd(p, d) ==
    /\ envs < MaxEnv /\ disk[p] = "none"
    /\ d => MissingAt(p) # {}
    /\ disk' = [disk EXCEPT ![p] = "file"]
    /\ dirty' = IF d THEN dirty \cup {p} ELSE dirty
    /\ tm' = IF d THEN TmSees({p}) ELSE tm
    /\ envs' = envs + 1
    /\ UNCHANGED <<tfile, catv, jv, rm, pg, rmv, up, sc, boot, ups, dels, rests, purges, scans, unsups, crashes>>

UserRemove(p) ==
    /\ envs < MaxEnv /\ disk[p] # "none"
    /\ UnsupAt(p) = {}                           \* not modelled: an unsupported file that leaves its path
    /\ disk' = [disk EXCEPT ![p] = "none"] /\ dirty' = dirty \ {p}
    /\ envs' = envs + 1
    /\ UNCHANGED <<tfile, catv, jv, opv, sc, boot, ups, dels, rests, purges, scans, unsups, crashes>>

UserTouch(p) ==
    /\ envs < MaxEnv /\ disk[p] = "file" /\ p \notin dirty /\ WalkAt(p) # {}
    /\ dirty' = dirty \cup {p}
    /\ tm' = TmSees({p})
    /\ envs' = envs + 1
    /\ UNCHANGED <<disk, tfile, catv, jv, rm, pg, rmv, up, sc, boot, ups, dels, rests, purges, scans, unsups, crashes>>

UserMkdir(p) ==
    /\ Dirs /\ envs < MaxEnv /\ disk[p] = "file" /\ UnsupAt(p) = {}
    /\ disk' = [disk EXCEPT ![p] = "dir"] /\ dirty' = dirty \ {p}
    /\ envs' = envs + 1
    /\ UNCHANGED <<tfile, catv, jv, opv, sc, boot, ups, dels, rests, purges, scans, unsups, crashes>>

\* trash-retention H4: the cutoff passes for one trashed entry.
CutoffPasses(i) ==
    /\ ent[i].st = "trashed" /\ ~ent[i].exp
    /\ purges < MaxPurge /\ pg.pc = "idle"       \* time matters to the next expiry pass only
    /\ ent' = [ent EXCEPT ![i].exp = TRUE]
    /\ UNCHANGED <<diskv, ast, gen, jv, opv, sc, boot, cnt>>

----------------------------------------------------------------------------
(* The scan walk (one path), the hash pass, an upload *)

ScanObserve(p) ==
    /\ ~boot /\ sc.p = None
    /\ MaxScan = 0 \/ scans < MaxScan
    /\ sc' = [p |-> p, seen |-> disk[p], chg |-> p \in dirty, ok |-> TRUE]
    /\ scans' = IF MaxScan = 0 THEN scans ELSE scans + 1
    /\ UNCHANGED <<diskv, catv, jv, opv, boot, envs, ups, dels, rests, purges, unsups, crashes>>

\* repository-entry A6, A7 (and A8): what the walk writes for a live row whose file it did not find.
Vanished(i) ==
    LET e == ent[i] IN
    IF e.aid = 0 THEN NoEnt
    ELSE IF ~Amend014a /\ sc.seen = "dir" THEN NoEnt
    ELSE IF \E j \in Eids : j # i /\ ent[j].st = "trashed" /\ ent[j].aid = e.aid /\ ent[j].p = e.p THEN NoEnt
    ELSE IF \E j \in Eids : j # i /\ ent[j].st = "present" /\ ent[j].aid = e.aid   \* G16 a scan never deletes an Asset's last entry
         THEN NoEnt
    ELSE [e EXCEPT !.st = "missing"]

ScanWrite(E1) ==
    /\ ent' = E1
    /\ ast' = Recompute(ast, E1, gen)                                 \* G3 the walk's write recomputes
    /\ UNCHANGED gen

ScanCommit ==
    /\ sc.p # None
    /\ LET p == sc.p
           live == WalkAt(p)
           miss == MissingAt(p)
       IN
       IF ~sc.ok THEN UNCHANGED <<catv, dirty>>
       ELSE IF sc.seen = "file" THEN
            /\ dirty' = dirty \ {p}
            /\ IF live # {} THEN
                    LET i == CHOOSE i \in live : TRUE IN
                    IF sc.chg /\ ent[i].st \in {"present", "unsupported"}
                    THEN ScanWrite([ent EXCEPT ![i].st = "pending"])                  \* A2
                    ELSE UNCHANGED catv                                               \* A3
               ELSE IF miss # {} THEN
                    LET i == CHOOSE i \in miss : TRUE IN
                    ScanWrite([ent EXCEPT ![i].st = IF sc.chg THEN "pending" ELSE "present"])   \* A4b, A4a
               ELSE IF FreeE # {} THEN
                    ScanWrite([ent EXCEPT ![NewE] = [st |-> "pending", p |-> p, aid |-> 0, tid |-> 0, exp |-> FALSE]])  \* A1
               ELSE UNCHANGED catv
       ELSE /\ dirty' = dirty
            /\ IF live # {} THEN
                    LET i == CHOOSE i \in live : TRUE IN ScanWrite([ent EXCEPT ![i] = Vanished(i)])   \* A6, A7, A8
               ELSE UNCHANGED catv
    /\ sc' = NoScan
    /\ UNCHANGED <<disk, tfile, jv, opv, boot, cnt>>

\* The hash commit (B1; B4 for an upload): the row becomes present and bound to the Asset of its content,
\* which is created when there is none (L5); the Asset's missing rows go (B5).
DoBind(i, row) ==
    LET g == IF ast = "none" THEN gen + 1 ELSE gen
        gone == {j \in Eids : j # i /\ ent[j].st = "missing" /\ ent[j].aid = g}
        E1 == [j \in Eids |-> IF j = i THEN [row EXCEPT !.st = "present", !.aid = g]
                              ELSE IF j \in gone THEN NoEnt ELSE ent[j]]
    IN /\ ent' = E1
       /\ gen' = g
       /\ ast' = Recompute(IF ast = "none" THEN "active" ELSE ast, E1, g)   \* G4 a bind recomputes (INV-10)
       /\ sc' = ScTouch({row.p} \cup {ent[j].p : j \in gone})

Hash(i) ==
    /\ ~boot /\ ent[i].st = "pending" /\ disk[ent[i].p] = "file"
    /\ DoBind(i, ent[i])
    /\ dirty' = dirty \ {ent[i].p}
    /\ UNCHANGED <<disk, tfile, jv, opv, boot, cnt>>

\* B2 hash_unsupported: what the user put there is not media.  The row keeps its binding and counts for
\* nothing.  Not a file the server placed itself (an upload, a restored file), and not at a path a Delete
\* in flight names: an unsupported file stays where it is (README, Not modelled).
HashUnsupported(i) ==
    /\ ~boot /\ unsups < MaxUnsup /\ ent[i].st = "pending" /\ disk[ent[i].p] = "file"
    /\ ent[i].p # up /\ ~\E m \in rj.moves : m.dest = ent[i].p
    /\ ~\E m \in tm.moves : m.p = ent[i].p
    /\ ~\E v \in tm.view : v.p = ent[i].p
    /\ LET E1 == [ent EXCEPT ![i].st = "unsupported"] IN
        /\ ent' = E1
        /\ ast' = Recompute(ast, E1, gen)                             \* G21 the hash pass's other write recomputes
    /\ gen' = gen
    /\ sc' = ScTouch({ent[i].p})
    /\ dirty' = dirty \ {ent[i].p}
    /\ unsups' = unsups + 1
    /\ UNCHANGED <<disk, tfile, jv, opv, boot, envs, ups, dels, rests, purges, scans, crashes>>

UploadWrite(p) ==
    /\ ~boot /\ ups < MaxUpload /\ up = None /\ disk[p] = "none"
    /\ disk' = [disk EXCEPT ![p] = "file"]
    /\ dirty' = IF WalkAt(p) \cup MissingAt(p) # {} THEN dirty \cup {p} ELSE dirty   \* a new file, not the tuple a row recorded
    /\ tm' = TmSees({p})
    /\ up' = p /\ ups' = ups + 1
    /\ UNCHANGED <<tfile, catv, jv, rm, pg, rmv, sc, boot, envs, dels, rests, purges, scans, unsups, crashes>>

UploadBind ==
    /\ ~boot /\ up # None
    /\ IF LiveAt(up) # {}
       THEN LET i == CHOOSE i \in LiveAt(up) : TRUE IN DoBind(i, ent[i])
       ELSE FreeE # {} /\ DoBind(NewE, [st |-> "pending", p |-> up, aid |-> 0, tid |-> 0, exp |-> FALSE])
    /\ dirty' = dirty \ {up}
    /\ up' = None
    /\ UNCHANGED <<disk, tfile, jv, tm, rm, pg, rmv, boot, cnt>>

----------------------------------------------------------------------------
(* Delete: `trash-assets-operation` *)

\* C1 trash_commit for the moves M of the Asset a.
TrashEnt(M, a) ==
    LET upd == {m \in M : ent[m.e].st \in {"present", "missing"} /\ ent[m.e].aid = a}
        ins == M \ upd                                                \* G15 a vanished row gets a trashed row all the same
        f == Inj(ins, FreeE)
    IN [i \in Eids |->
            IF \E m \in upd : m.e = i
            THEN [ent[i] EXCEPT !.st = "trashed", !.tid = (CHOOSE m \in upd : m.e = i).tid, !.exp = FALSE]
            ELSE IF \E m \in ins : f[m] = i
            THEN LET m == CHOOSE m \in ins : f[m] = i IN
                 [st |-> "trashed", p |-> m.p, aid |-> a, tid |-> m.tid, exp |-> FALSE]
            ELSE ent[i]]

\* The commit transaction.  Its rows reference the Asset (M:1169): without the Asset it fails.
CommitTrashTx(M, a) ==
    IF M = {} THEN UNCHANGED catv /\ sc' = sc
    ELSE /\ ast # "none" /\ gen = a
         /\ Cardinality(FreeE) >= Cardinality(M)
         /\ LET E1 == TrashEnt(M, a) IN
             /\ ent' = E1
             /\ ast' = Recompute(ast, E1, gen)                        \* G1 the trash commit recomputes
         /\ gen' = gen
         /\ sc' = ScTouch({m.p : m \in M})

TrashBegin ==
    /\ ~boot /\ tm.pc = "idle" /\ tj.ph = "none" /\ ast # "none" /\ ~AssetClaimed
    /\ dels < MaxDelete /\ dels' = dels + 1
    /\ LET mine == Mine(ent, gen)
           pres == {i \in mine : ent[i].st = "present"}
       IN /\ \A i \in mine : ent[i].st # "pending"
          /\ pres # {} /\ pres \cap EntryClaims = {}
          /\ tm' = [pc |-> "viewed", aid |-> gen, view |-> {[e |-> i, p |-> ent[i].p] : i \in pres},
                    chg |-> {ent[i].p : i \in pres} \cap dirty, moves |-> {}]
    /\ UNCHANGED <<diskv, catv, jv, rm, pg, rmv, up, sc, boot, envs, ups, rests, purges, scans, unsups, crashes>>

TrashJournal ==
    /\ tm.pc = "viewed"
    /\ IF /\ \A v \in tm.view : disk[v.p] = "file" /\ v.p \notin tm.chg
          /\ Cardinality(FreeT) >= Cardinality(tm.view)
          /\ AssetThere(tm.aid)
       THEN LET f == Inj(tm.view, FreeT)
                M == {[e |-> v.e, p |-> v.p, tid |-> f[v]] : v \in tm.view}
            IN /\ tj' = [ph |-> "prepared", aid |-> tm.aid, moves |-> M]
               /\ tm' = [tm EXCEPT !.pc = "run", !.view = {}, !.chg = {}, !.moves = M]
       ELSE tj' = tj /\ tm' = IdleTm
    /\ UNCHANGED <<diskv, catv, rj, rm, pg, rmv, up, sc, boot, cnt>>

TrashMove(m) ==
    /\ tm.pc = "run" /\ m \in tm.moves /\ m.tid \notin tfile /\ disk[m.p] = "file"
    /\ disk' = [disk EXCEPT ![m.p] = "none"] /\ dirty' = dirty \ {m.p}
    /\ tfile' = tfile \cup {m.tid}
    /\ UNCHANGED <<catv, jv, opv, sc, boot, cnt>>

TrashAdvance ==
    /\ tm.pc = "run" /\ tj.ph = "prepared"
    /\ \A m \in tm.moves : m.tid \in tfile
    /\ tj' = [tj EXCEPT !.ph = "applied"]
    /\ UNCHANGED <<diskv, catv, rj, opv, sc, boot, cnt>>

TrashCommit ==
    /\ tm.pc = "run" /\ tj.ph = "applied"
    /\ tj.moves # {} /\ CommitTrashTx(tj.moves, tj.aid)
    /\ tj' = NoTj /\ tm' = IdleTm
    /\ UNCHANGED <<diskv, rj, rm, pg, rmv, up, boot, cnt>>

\* E8: the commit transaction fails; the journal stays for recovery.
TrashCommitError ==
    /\ tm.pc = "run" /\ tj.ph = "applied" /\ ~(ast # "none" /\ gen = tj.aid)
    /\ tm' = IdleTm
    /\ UNCHANGED <<diskv, catv, jv, rm, pg, rmv, up, sc, boot, cnt>>

\* E3, E4: a move fails; every moved file whose path is free goes back, the others stay and are committed.
TrashRollback ==
    /\ tm.pc = "run" /\ tj.ph = "prepared"
    /\ \E m \in tm.moves : m.tid \notin tfile /\ disk[m.p] # "file"
    /\ LET moved == {m \in tm.moves : m.tid \in tfile}
           back == {m \in moved : disk[m.p] = "none"}
       IN /\ disk' = [p \in Paths |-> IF \E m \in back : m.p = p THEN "file" ELSE disk[p]]
          /\ tfile' = tfile \ {m.tid : m \in back}
          /\ CommitTrashTx(moved \ back, tj.aid)
    /\ tj' = NoTj /\ tm' = IdleTm
    /\ UNCHANGED <<dirty, rj, rm, pg, rmv, up, boot, cnt>>

\* E13, E8: the request ends; a journal it began stays `running`.
TrashAbandon ==
    /\ MayAbandon /\ tm.pc # "idle"
    /\ tm' = IdleTm
    /\ UNCHANGED <<diskv, catv, jv, rm, pg, rmv, up, sc, boot, cnt>>

\* E10: the disk decides per move.  E12: not while the action that owns the journal is running here.
RecoverTrash ==
    /\ tj.ph # "none"
    /\ ~AssetClaimed /\ {m.e : m \in tj.moves} \cap EntryClaims = {}   \* G17 a journal whose action still runs is skipped
    /\ CommitTrashTx({m \in tj.moves : m.tid \in tfile}, tj.aid)
    /\ tj' = NoTj
    /\ UNCHANGED <<diskv, rj, opv, boot, cnt>>

----------------------------------------------------------------------------
(* Restore: `restore-assets-operation` *)

\* C2 restore_commit and C3 restore_path_taken for the moves M.
RestoreEnt(M) ==
    LET todo == {m \in M : ent[m.e].st = "trashed"}
        \* a live row at the restored path that no Asset owns yet: the walk saw the restored file first
        loose(m) == LiveAt(m.dest) # {} /\ \A j \in LiveAt(m.dest) : ent[j].aid = 0
        wins(m) == LiveAt(m.dest) = {} \/ (Amend014b /\ loose(m))
    IN [i \in Eids |->
            IF \E m \in todo : m.e = i
            THEN LET m == CHOOSE m \in todo : m.e = i IN
                 IF wins(m) THEN [ent[i] EXCEPT !.st = "present", !.p = m.dest, !.tid = 0, !.exp = FALSE]   \* C2
                 ELSE NoEnt                                                                                 \* C3
            ELSE IF \E m \in todo : Amend014b /\ loose(m) /\ i \in LiveAt(m.dest) THEN NoEnt
            ELSE ent[i]]

CommitRestoreTx(M) ==
    LET E1 == RestoreEnt(M) IN
    /\ ent' = E1
    /\ ast' = Recompute(ast, E1, gen)                                 \* G2 the restore commit recomputes
    /\ gen' = gen
    /\ sc' = ScTouch({m.dest : m \in M} \cup {ent[m.e].p : m \in M})

RestoreBegin ==
    /\ ~boot /\ rm.pc = "idle" /\ rj.ph = "none" /\ ast # "none" /\ ~AssetClaimed
    /\ rests < MaxRestore /\ rests' = rests + 1
    /\ LET T == {i \in Mine(ent, gen) : ent[i].st = "trashed"}
       IN /\ T # {} /\ T \cap EntryClaims = {}
          /\ rm' = [pc |-> "viewed", aid |-> gen, view |-> {[e |-> i, tid |-> ent[i].tid, p |-> ent[i].p] : i \in T}]
    /\ UNCHANGED <<diskv, catv, jv, tm, pg, rmv, up, sc, boot, envs, ups, dels, purges, scans, unsups, crashes>>

\* INV-28: the original path when it is free, else a free sibling; never the same path twice.
Targets ==
    LET free == {p \in Paths : disk[p] = "none"} IN
    {f \in [rm.view -> free] :
        /\ \A x, y \in rm.view : x # y => f[x] # f[y]
        /\ \A v \in rm.view : f[v] # v.p => (v.p \notin free \/ \E w \in rm.view : w # v /\ f[w] = v.p)}

RestoreJournal ==
    /\ rm.pc = "viewed"
    /\ IF (\A v \in rm.view : v.tid \in tfile) /\ Targets # {} /\ AssetThere(rm.aid)
       THEN LET f == CHOOSE f \in Targets : TRUE IN
            /\ rj' = [ph |-> "prepared", aid |-> rm.aid,
                      moves |-> {[e |-> v.e, tid |-> v.tid, dest |-> f[v]] : v \in rm.view}]
            /\ rm' = [rm EXCEPT !.pc = "run"]
       ELSE rj' = rj /\ rm' = IdleRm
    /\ UNCHANGED <<diskv, catv, tj, tm, pg, rmv, up, sc, boot, cnt>>

RestoreMove(m) ==
    /\ rm.pc = "run" /\ rj.ph = "prepared" /\ m \in rj.moves
    /\ m.tid \in tfile /\ disk[m.dest] = "none"
    /\ tfile' = tfile \ {m.tid}
    /\ disk' = [disk EXCEPT ![m.dest] = "file"]
    /\ UNCHANGED <<dirty, catv, jv, opv, sc, boot, cnt>>

RestoreAdvance ==
    /\ rm.pc = "run" /\ rj.ph = "prepared"
    /\ \A m \in rj.moves : m.tid \notin tfile
    /\ rj' = [rj EXCEPT !.ph = "applied"]
    /\ UNCHANGED <<diskv, catv, tj, opv, sc, boot, cnt>>

RestoreCommit ==
    /\ rm.pc = "run" /\ rj.ph = "applied"
    /\ CommitRestoreTx(rj.moves)
    /\ rj' = [rj EXCEPT !.ph = "committed"]
    /\ UNCHANGED <<diskv, tj, opv, boot, cnt>>

RestoreFinish ==
    /\ rm.pc = "run" /\ rj.ph = "committed"
    /\ rj' = NoRj /\ rm' = IdleRm
    /\ UNCHANGED <<diskv, catv, tj, tm, pg, rmv, up, sc, boot, cnt>>

\* R3: a move fails (the path was taken after it was chosen); the restored files go back into the trash.
RestoreRollback ==
    /\ rm.pc = "run" /\ rj.ph = "prepared"
    /\ \E m \in rj.moves : m.tid \in tfile /\ disk[m.dest] # "none"
    /\ LET back == {m \in rj.moves : m.tid \notin tfile /\ disk[m.dest] = "file"}
       IN /\ disk' = [p \in Paths |-> IF \E m \in back : m.dest = p THEN "none" ELSE disk[p]]
          /\ dirty' = dirty \ {m.dest : m \in back}
          /\ tfile' = tfile \cup {m.tid : m \in back}
    /\ rj' = NoRj /\ rm' = IdleRm
    /\ UNCHANGED <<catv, tj, tm, pg, rmv, up, sc, boot, cnt>>

\* R7, R9, R14: the request ends; a journal it began stays `running`.
RestoreAbandon ==
    /\ MayAbandon /\ rm.pc # "idle"
    /\ rm' = IdleRm
    /\ UNCHANGED <<diskv, catv, jv, tm, pg, rmv, up, sc, boot, cnt>>

\* R11: `catalog_committed` is finished; otherwise the moved files are committed and the others stay trashed.
RestoreMoved(m) ==
    /\ disk[m.dest] = "file"
    /\ ~Amend016 \/ m.tid \notin tfile

RecoverRestore ==
    /\ rj.ph # "none"
    /\ ~AssetClaimed /\ {m.e : m \in rj.moves} \cap EntryClaims = {}
    /\ IF rj.ph = "committed" THEN UNCHANGED catv /\ sc' = sc
       ELSE CommitRestoreTx({m \in rj.moves : RestoreMoved(m)})
    /\ rj' = NoRj
    /\ UNCHANGED <<diskv, tj, opv, boot, cnt>>

----------------------------------------------------------------------------
(* The purges: `trash-purge`, `trash-retention` H5 and H7, and the one `DELETE FROM assets` (L6) *)

\* INV-33: the entries go, and the Asset with them when none is left.
DoPurge(W) ==
    LET E1 == [i \in Eids |-> IF i \in W THEN NoEnt ELSE ent[i]]
        cand == \E i \in W : ent[i].st # "none" /\ ent[i].aid = gen
        orphan == Mine(E1, gen) = {}
    IN IF W = {} \/ (cand /\ orphan /\ Fenced) THEN UNCHANGED catv /\ sc' = sc
       ELSE /\ ent' = E1
            /\ ast' = IF ast # "none" /\ cand /\ orphan                \* G8 only an Asset without an entry is deleted
                      THEN "none"                                      \* G9 the Asset goes with its last entry
                      ELSE Recompute(ast, E1, gen)                     \* G5 a purge that leaves entries recomputes
            /\ gen' = gen
            /\ sc' = ScTouch({ent[i].p : i \in W})

PurgeList(k) ==
    /\ ~boot /\ pg.pc = "idle" /\ purges < MaxPurge
    /\ k = "perm" => ~AssetClaimed
    /\ LET L == {i \in Eids : ent[i].st = "trashed"
                              /\ (k = "expire" => ent[i].exp)}        \* G13 expiry lists only what is past the cutoff
       IN /\ L # {}
          /\ pg' = [pc |-> "listed", kind |-> k, list |-> {[e |-> i, tid |-> ent[i].tid] : i \in L}]
    /\ purges' = purges + 1
    /\ UNCHANGED <<diskv, catv, jv, tm, rm, rmv, up, sc, boot, envs, ups, dels, rests, scans, unsups, crashes>>

PurgeClaim ==
    /\ pg.pc = "listed"
    /\ LET still == {x \in pg.list : ent[x.e].st = "trashed" /\ ent[x.e].tid = x.tid}   \* G11 read again after the claim
           free == {x \in still : x.e \notin EntryClaims}             \* G12 an entry another action holds is not claimed
           got == IF pg.kind = "expire" \/ free = still THEN free ELSE {}
       IN pg' = IF got = {} THEN IdlePg ELSE [pg EXCEPT !.pc = "claimed", !.list = got]
    /\ UNCHANGED <<diskv, catv, jv, tm, rm, rmv, up, sc, boot, cnt>>

PurgeUnlink(x) ==
    /\ pg.pc = "claimed" /\ x \in pg.list /\ x.tid \in tfile
    /\ tfile' = tfile \ {x.tid}
    /\ UNCHANGED <<disk, dirty, catv, jv, opv, sc, boot, cnt>>

PurgeCommit ==
    /\ pg.pc = "claimed"
    /\ \A x \in pg.list : x.tid \notin tfile                          \* G14 the files are unlinked before the purge
    /\ DoPurge({x.e : x \in pg.list})
    /\ pg' = IdlePg
    /\ UNCHANGED <<diskv, jv, tm, rm, rmv, up, boot, cnt>>

\* P6, P8: the request ends before its purge; entries whose file is gone stay trashed for a later purge.
PurgeAbandon ==
    /\ MayAbandon /\ pg.pc # "idle"
    /\ pg' = IdlePg
    /\ UNCHANGED <<diskv, catv, jv, tm, rm, rmv, up, sc, boot, cnt>>

\* P4: remove-missing lists, claims nothing, and purges.
RmList ==
    /\ ~boot /\ rmv.pc = "idle" /\ purges < MaxPurge
    /\ LET L == {i \in Eids : ent[i].st = "missing"} IN
        L # {} /\ rmv' = [pc |-> "listed", list |-> L]
    /\ purges' = purges + 1
    /\ UNCHANGED <<diskv, catv, jv, tm, rm, pg, up, sc, boot, envs, ups, dels, rests, scans, unsups, crashes>>

RmCommit ==
    /\ rmv.pc = "listed"
    /\ DoPurge({i \in rmv.list : ent[i].st = "missing"})              \* G10 an entry that is no longer missing is refused (P12)
    /\ rmv' = IdleRmv
    /\ UNCHANGED <<diskv, jv, tm, rm, pg, up, boot, cnt>>

----------------------------------------------------------------------------
(* The process dies and is started again: memory is lost, catalog and disk are not (L8, D4, K4).
   Nothing but recovery runs before startup step 5 is over. *)

Crash ==
    /\ crashes < MaxCrash
    /\ crashes' = crashes + 1
    /\ tm' = IdleTm /\ rm' = IdleRm /\ pg' = IdlePg /\ rmv' = IdleRmv /\ up' = None /\ sc' = NoScan
    /\ boot' = TRUE
    /\ UNCHANGED <<diskv, catv, jv, envs, ups, dels, rests, purges, scans, unsups>>

BootDone ==
    /\ boot
    /\ RecoveryMayBlock \/ (tj.ph = "none" /\ rj.ph = "none")
    /\ boot' = FALSE
    /\ UNCHANGED <<diskv, catv, jv, opv, sc, cnt>>

Env ==
    \/ \E p \in Paths : UserRemove(p) \/ UserTouch(p) \/ UserMkdir(p) \/ \E d \in BOOLEAN : UserAdd(p, d)
    \/ \E i \in Eids : CutoffPasses(i)

DeleteStep ==
    \/ TrashJournal \/ TrashAdvance \/ TrashCommit \/ TrashCommitError \/ TrashRollback
    \/ \E m \in tm.moves : TrashMove(m)
RestoreStep ==
    \/ RestoreJournal \/ RestoreAdvance \/ RestoreCommit \/ RestoreFinish \/ RestoreRollback
    \/ \E m \in rj.moves : RestoreMove(m)
PurgeStep == PurgeClaim \/ PurgeCommit \/ RmCommit \/ \E x \in pg.list : PurgeUnlink(x)

Next ==
    \/ Env
    \/ \E p \in Paths : ScanObserve(p) \/ UploadWrite(p)
    \/ ScanCommit \/ UploadBind
    \/ \E i \in Eids : Hash(i) \/ HashUnsupported(i)
    \/ TrashBegin \/ DeleteStep \/ TrashAbandon \/ RecoverTrash
    \/ RestoreBegin \/ RestoreStep \/ RestoreAbandon \/ RecoverRestore
    \/ \E k \in {"expire", "perm", "empty"} : PurgeList(k)
    \/ RmList \/ PurgeStep \/ PurgeAbandon
    \/ Crash \/ BootDone

Spec == Init /\ [][Next]_vars

\* What the server does by itself is fair; the user, time, a request's begin, its abandon and a crash are not.
LiveSpec ==
    /\ Init /\ [][Next]_vars
    /\ \A p \in Paths : SF_vars(ScanObserve(p))
    /\ WF_vars(ScanCommit) /\ WF_vars(UploadBind)
    /\ \A i \in Eids : WF_vars(Hash(i))
    /\ WF_vars(DeleteStep) /\ WF_vars(RestoreStep) /\ WF_vars(PurgeStep)
    /\ SF_vars(RecoverTrash) /\ SF_vars(RecoverRestore)
    /\ WF_vars(BootDone)

----------------------------------------------------------------------------
(* Checks *)

EntType == [st : {"pending", "present", "unsupported", "missing", "trashed"}, p : Paths, aid : 0..(MaxPurge + 1),
            tid : 0..MaxT, exp : BOOLEAN]

TypeOK ==
    /\ disk \in [Paths -> {"none", "file", "dir"}]
    /\ dirty \subseteq Paths /\ tfile \subseteq Tids
    /\ ent \in [Eids -> EntType \cup {NoEnt}]
    /\ ast \in {"none", "active", "missing", "trashed"}
    /\ gen \in 0..(MaxPurge + 1)
    /\ tj.ph \in {"none", "prepared", "applied"} /\ tj.aid \in 0..(MaxPurge + 1)
    /\ tj.moves \subseteq [e : Eids, p : Paths, tid : Tids]
    /\ rj.ph \in {"none", "prepared", "applied", "committed"} /\ rj.aid \in 0..(MaxPurge + 1)
    /\ rj.moves \subseteq [e : Eids, tid : Tids, dest : Paths]
    /\ tm.pc \in {"idle", "viewed", "run"} /\ tm.view \subseteq [e : Eids, p : Paths] /\ tm.chg \subseteq Paths
    /\ tm.moves \subseteq [e : Eids, p : Paths, tid : Tids]
    /\ rm.pc \in {"idle", "viewed", "run"} /\ rm.view \subseteq [e : Eids, tid : Tids, p : Paths]
    /\ pg.pc \in {"idle", "listed", "claimed"} /\ pg.kind \in {"none", "expire", "perm", "empty"}
    /\ pg.list \subseteq [e : Eids, tid : Tids]
    /\ rmv.pc \in {"idle", "listed"} /\ rmv.list \subseteq Eids
    /\ up \in Paths \cup {None}
    /\ sc.p \in Paths \cup {None} /\ sc.seen \in {"none", "file", "dir"} /\ sc.chg \in BOOLEAN /\ sc.ok \in BOOLEAN
    /\ boot \in BOOLEAN
    /\ envs \in 0..MaxEnv /\ ups \in 0..MaxUpload /\ dels \in 0..MaxDelete /\ rests \in 0..MaxRestore
    /\ purges \in 0..MaxPurge /\ scans \in 0..MaxScan /\ unsups \in 0..MaxUnsup /\ crashes \in 0..MaxCrash

\* The model's bounds do not bite: a row that has to be written always finds an id.
IdsSuffice == Cardinality(FreeE) >= 2

\* The state table, States: the value is the function of the Asset's entries, active before missing before
\* trashed (INV-15); `unsupported` entries count for nothing, and an Asset with no entry that counts may
\* have any value (L4: it keeps the one it had, `Step`).
Counting(E, g) == {E[i].st : i \in Mine(E, g)} \ {"unsupported"}
Derived ==
    ast # "none" =>
        LET S == Counting(ent, gen) IN
        /\ ("present" \in S \/ "pending" \in S) => ast = "active"
        /\ ("present" \notin S /\ "pending" \notin S /\ "missing" \in S) => ast = "missing"
        /\ (S = {"trashed"}) => ast = "trashed"

\* INV-33, and the table's `(deleted)`: an Asset exists only while it has an entry.
AssetHasEntry == ast # "none" => Mine(ent, gen) # {}

\* M:1169: an entry is bound to an Asset that exists.
EntryHasAsset == \A i \in Eids : ent[i].aid # 0 => (ast # "none" /\ ent[i].aid = gen)

\* M:1188, M:1870: a present row is bound; one live row per path.  The last conjunct is the model's own
\* bound: no path has two rows the walk lists (what the walk does with two is not in the tables).
RowsWellFormed ==
    /\ \A i \in Eids : ent[i].st \in {"present", "missing", "trashed"} => ent[i].aid # 0
    /\ \A i \in Eids : (ent[i].st = "trashed") <=> (ent[i].tid # 0)
    /\ \A i, j \in Eids : (i # j /\ ent[i].st \in {"pending", "present"} /\ ent[j].st \in {"pending", "present"})
                              => ent[i].p # ent[j].p
    /\ \A q \in Paths : Cardinality(WalkAt(q)) <= 1

\* INV-27: a journaled Delete or Restore still has its Asset when it is committed or recovered.
JournalAssetExists ==
    /\ tj.ph # "none" => (ast # "none" /\ gen = tj.aid)
    /\ rj.ph # "none" => (ast # "none" /\ gen = rj.aid)

\* The harm of a journal without its Asset (amendment 015; implied by `JournalAssetExists`): a file is in the
\* trash under a running Delete whose Asset is gone, so the commit, which writes a row that references the
\* Asset (M:1169), fails every time it is tried, by the request and by every recovery.
TrashCommittable ==
    (tj.ph # "none" /\ \E m \in tj.moves : m.tid \in tfile) => (ast # "none" /\ gen = tj.aid)

\* INV-27, INV-34: a file in the trash is known to the catalog: a trashed entry or a running Delete names it.
TrashFileKnown ==
    \A t \in tfile :
        \/ \E i \in Eids : ent[i].st = "trashed" /\ ent[i].tid = t
        \/ tj.ph # "none" /\ \E m \in tj.moves : m.tid = t

PurgeCommits == pg.pc = "claimed" /\ pg'.pc = "idle"
RmCommits == rmv.pc = "listed" /\ rmv'.pc = "idle"
Gone(i) == ent[i].st # "none" /\ ent'[i].st = "none"

Step ==
    \* L7, L8: the value changes only with the entries; a crash changes neither.
    /\ ast' # ast => ent' # ent
    \* L4: a write that leaves the Asset no entry that counts leaves the value as it was.
    /\ (ast # "none" /\ ast' # "none" /\ Counting(ent', gen') = {}) => ast' = ast
    /\ crashes' # crashes => (ent' = ent /\ ast' = ast /\ gen' = gen)
    \* L5: an Asset row appears active, with a new id.  L6: it disappears only in a purge, without an entry.
    /\ (ast = "none" /\ ast' # "none") => (ast' = "active" /\ gen' = gen + 1)
    /\ gen' # gen => (ast = "none" /\ ast' = "active")
    /\ (ast # "none" /\ ast' = "none") => ((PurgeCommits \/ RmCommits) /\ Mine(ent', gen) = {})
    \* repository-entry D1: a purge deletes trashed rows, remove-missing deletes missing rows, nothing else.
    /\ PurgeCommits => \A i \in Eids : Gone(i) => ent[i].st = "trashed"
    /\ RmCommits => \A i \in Eids : Gone(i) => ent[i].st = "missing"
    \* INV-29, INV-32: a file leaves the trash for nowhere only in a purge; in an expiry only past the
    \* cutoff; never while a Restore holds its entry.
    /\ (tfile' # tfile /\ tfile' \subseteq tfile /\ disk' = disk) =>
            /\ pg.pc = "claimed"
            /\ \A t \in tfile \ tfile' :
                /\ pg.kind = "expire" => \E i \in Eids : ent[i].tid = t /\ ent[i].exp
                /\ ~\E v \in rm.view : v.tid = t
Conformance == [][Step]_vars

\* Every journal ends: committed, recovered or rolled back.
JournalEnds == (tj.ph # "none" ~> tj.ph = "none") /\ (rj.ph # "none" ~> rj.ph = "none")

\* INV-10, INV-37: a file in the tree makes its Asset active (or leaves the tree first).
FileSeen == \A p \in Paths : (disk[p] = "file") ~> (ast = "active" \/ disk[p] # "file")

\* INV-15: an Asset with no file in the tree does not stay active.
GoneSeen == (ast = "active" /\ \A p \in Paths : disk[p] # "file") ~> (ast # "active" \/ \E p \in Paths : disk[p] = "file")

\* INV-33 over time: an Asset without an entry gets one or goes.  With `AssetHasEntry` there is no such
\* Asset; as written there is the window of C3 (amendment 014, part 2), and this says whether it closes.
NoGhost == (ast # "none" /\ Mine(ent, gen) = {}) ~> (ast = "none" \/ Mine(ent, gen) # {})
=============================================================================
