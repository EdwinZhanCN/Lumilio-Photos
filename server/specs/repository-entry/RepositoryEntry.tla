--------------------------- MODULE RepositoryEntry ---------------------------
(* The machine `repository-entry` (migration/design/machines/repository-entry.md): the rows of
   `repository_entries` of one Repository under the writers that run beside one another: the scan walk,
   the hash pass, an upload bind, the trash commit, the restore commit, the purges, the trash rebuild
   (adoption), the hold release, and the recovery of trash and restore journals at startup.
   Several contents, so several Assets; a row has a revision that every write moves on.
   Catalog (`ent`, `ast`, the journals `tj`, `rj`) and disk (`disk`, `tf`) survive a crash; everything
   else is memory.  One action is one atomic step: one writer transaction, one `View`, one file
   operation.  README.md maps the actions to the cells of the table. *)
EXTENDS Naturals, FiniteSets

CONSTANTS
    Paths,              \* media paths of the Repository
    Contents,           \* contents a media file can have
    Vers,               \* stat tuples per content: {0} or {0, 1} (1: the same bytes, another mtime)
    JunkPaths,          \* paths whose name is not a media type: the hash pass calls their files unsupported
    None,
    MaxE, MaxA, MaxT,   \* entry ids 1..MaxE, asset ids 1..MaxA, trash ids 1..MaxT
    MaxEnv,             \* file operations of the user in the tree
    MaxUpload, MaxDelete, MaxRestore, MaxPurge, MaxRemove, MaxAdopt, MaxCrash,
    Start,              \* the initial states: a subset of {"empty", "file", "bound", "copies", "trashed", "inherited"}
    RecoveryMayBlock,   \* TRUE: startup may end with a journal still open (its Repository was offline)
    LooseC3,            \* TRUE: C3 by remedy 2.1 of amendment 014 (`Amend014b` of `asset-lifecycle`).  FALSE: as the table has it
    C3KeepsLast,        \* TRUE: C3 never takes an Asset's last row: the row becomes missing.  README, "Found, not filed"
    HashedTupleOnly,    \* TRUE: a row is `present` without a hash only on the tuple its content was hashed under.  Amendment 017
    AdoptClaims,        \* TRUE: the rebuild claims the trash ids it read until its commit.  Amendment 018
    RepointSole,        \* TRUE: an Asset is re-pointed only when no other row carries its content.  Amendment 019
    C1ByContent         \* TRUE: the trash commit matches and binds its row by content.  Amendment 019

Eids == 1..MaxE
Aids == 1..MaxA
Tids == 1..MaxT
Media == [c : Contents, v : Vers]
Files == Media
MediaPaths == Paths \ JunkPaths

VARIABLES
    disk,       \* disk[p]: None, or the file at the path (its stat tuple; the tuple names the content)
    tf,         \* tf[t]: None, or the file in `.lumilio/trash/files/<t>/` with its info record: [p, f]
    inh,        \* ghost: trash ids this catalog has never known (inherited Trash, INV-30)
    ent,        \* repository_entries: id -> row
    ast,        \* assets: id -> content_id, None for no row
    tj,         \* the Delete journal (`trash-assets-operation`), open or not
    rj,         \* the Restore journal (`restore-assets-operation`)
    sc,         \* the scan walk at one path: its listing, its View of the rows, its absence probe
    hp,         \* the hash pass at one row: its View, its inspection of the file
    up,         \* the file an upload has created and not yet bound
    tm,         \* the Delete request in flight (its claims, its moves)
    rm,         \* the Restore request in flight
    pg,         \* a purge of trashed rows in flight (expiry, delete-permanently)
    rv,         \* a remove-missing request in flight
    ad,         \* a trash rebuild in flight: the info records it read
    boot,       \* TRUE between a crash and the end of startup step 5 (DESIGN 8.2)
    idxerr,     \* ghost: a transaction failed on the index `repository_entries_one_live_path`
    n           \* counters of the bounded events

vars == <<disk, tf, inh, ent, ast, tj, rj, sc, hp, up, tm, rm, pg, rv, ad, boot, idxerr, n>>

NoEnt == [st |-> "none", p |-> None, tup |-> None, con |-> None, aid |-> 0, tid |-> 0, hold |-> FALSE]
NoJ == [open |-> FALSE, aid |-> 0, moves |-> {}]
IdleSc == [pc |-> "idle", p |-> None, obs |-> None, view |-> {}, fresh |-> {}, gone |-> FALSE]
IdleHp == [pc |-> "idle", e |-> 0, p |-> None, aid |-> 0, fresh |-> FALSE, obs |-> None]
IdleTm == [pc |-> "idle", aid |-> 0, moves |-> {}]
IdleRm == [pc |-> "idle", aid |-> 0, moves |-> {}]
IdlePg == [pc |-> "idle", kind |-> "none", aid |-> 0, list |-> {}, fresh |-> {}]
IdleRv == [pc |-> "idle", list |-> {}, fresh |-> {}]
IdleAd == [pc |-> "idle", recs |-> {}, held |-> FALSE]

LiveSt == {"pending", "present"}                    \* the states of the unique index (M:1870-1872)
TreeSt == {"pending", "present", "unsupported"}     \* the states the walk calls live (W:446-453)

----------------------------------------------------------------------------
(* The catalog *)

At(E, p, S) == {i \in Eids : E[i].st \in S /\ E[i].p = p}
Of(E, a) == {i \in Eids : E[i].st # "none" /\ E[i].aid = a}
PresentOf(E, a) == {i \in Of(E, a) : E[i].st = "present"}
Changed(E) == {i \in Eids : E[i] # ent[i]}

\* An id something still names is not given to a new row: ids are never reused in the catalog.
RefE == {s.e : s \in sc.view} \cup {hp.e} \cup {m.e : m \in tm.moves} \cup {m.e : m \in tj.moves}
        \cup {m.e : m \in rm.moves} \cup {m.e : m \in rj.moves} \cup {x.e : x \in pg.list} \cup rv.list
FreeIn(E) == {i \in Eids : E[i].st = "none" /\ i \notin RefE}
NewIn(E) == CHOOSE i \in FreeIn(E) : \A j \in FreeIn(E) : i <= j
FreeE == FreeIn(ent)
RefA == {ent[i].aid : i \in Eids} \cup {s.aid : s \in sc.view} \cup {hp.aid, tm.aid, rm.aid, tj.aid, rj.aid, pg.aid}
FreeAIn(A) == {a \in Aids : A[a] = None /\ a \notin RefA}
NewAIn(A) == CHOOSE a \in FreeAIn(A) : \A b \in FreeAIn(A) : a <= b
UsedT == {t \in Tids : tf[t] # None} \cup {ent[i].tid : i \in Eids} \cup {m.tid : m \in tm.moves}
         \cup {m.tid : m \in tj.moves} \cup {m.tid : m \in rm.moves} \cup {m.tid : m \in rj.moves}
         \cup {x.tid : x \in pg.list} \cup {r.tid : r \in ad.recs}
FreeT == Tids \ UsedT
Inj(S, T) == CHOOSE f \in [S -> T] : \A x, y \in S : x # y => f[x] # f[y]

\* The revision: a row written since a reader read it is no longer fresh for that reader.  `own` is
\* the reader whose own step this is (it resets itself).
Readers(W, own) ==
    /\ own # "sc" => sc' = [sc EXCEPT !.fresh = @ \ W]
    /\ own # "hp" => hp' = IF hp.e \in W THEN [hp EXCEPT !.fresh = FALSE] ELSE hp
    /\ own # "pg" => pg' = [pg EXCEPT !.fresh = @ \ W]
    /\ own # "rv" => rv' = [rv EXCEPT !.fresh = @ \ W]

\* One writer transaction: rows E1, Assets A1; W are the rows whose revision it moved.
Tx(E1, A1, W, own) == ent' = E1 /\ ast' = A1 /\ Readers(W, own)
NoTx(own) == ent' = ent /\ ast' = ast /\ Readers({}, own)

\* Trash claims (`trash-claim`): asset keys, entry keys, trash-id keys; all or `busy` at once.
AssetBusy(a) == (tm.pc # "idle" /\ tm.aid = a) \/ (rm.pc # "idle" /\ rm.aid = a)
                \/ (pg.pc # "idle" /\ pg.kind = "perm" /\ pg.aid = a)
EntryClaims == {m.e : m \in tm.moves} \cup {m.e : m \in rm.moves}
               \cup (IF pg.pc = "claimed" THEN {x.e : x \in pg.list} ELSE {})
TrashClaims == {m.tid : m \in tm.moves} \cup {m.tid : m \in rm.moves}
               \cup (IF pg.pc = "claimed" THEN {x.tid : x \in pg.list} ELSE {})
               \cup (IF ad.held THEN {r.tid : r \in ad.recs} ELSE {})

JournalNames(a) == (tj.open /\ tj.aid = a) \/ (rj.open /\ rj.aid = a)

----------------------------------------------------------------------------
(* Initial states *)

P1 == CHOOSE p \in Paths : TRUE
C1 == CHOOSE c \in Contents : TRUE
F1 == [c |-> C1, v |-> 0]
Row(st, p, f, a, t) == [st |-> st, p |-> p, tup |-> f, con |-> f.c, aid |-> a, tid |-> t, hold |-> FALSE]

Init ==
    /\ tj = NoJ /\ rj = NoJ /\ sc = IdleSc /\ hp = IdleHp /\ up = None /\ tm = IdleTm /\ rm = IdleRm
    /\ pg = IdlePg /\ rv = IdleRv /\ ad = IdleAd /\ boot = FALSE /\ idxerr = FALSE
    /\ n = [env |-> 0, up |-> 0, del |-> 0, rest |-> 0, purge |-> 0, remove |-> 0, adopt |-> 0, crash |-> 0]
    /\ \E s \in Start :
        \/ /\ s = "empty"
           /\ disk = [p \in Paths |-> None] /\ tf = [t \in Tids |-> None] /\ inh = {}
           /\ ent = [i \in Eids |-> NoEnt] /\ ast = [a \in Aids |-> None]
        \/ /\ s = "file"            \* a file nobody has scanned
           /\ disk = [p \in Paths |-> IF p = P1 THEN F1 ELSE None] /\ tf = [t \in Tids |-> None] /\ inh = {}
           /\ ent = [i \in Eids |-> NoEnt] /\ ast = [a \in Aids |-> None]
        \/ /\ s = "bound"           \* an active Asset with one file
           /\ disk = [p \in Paths |-> IF p = P1 THEN F1 ELSE None] /\ tf = [t \in Tids |-> None] /\ inh = {}
           /\ ent = [i \in Eids |-> IF i = 1 THEN Row("present", P1, F1, 1, 0) ELSE NoEnt]
           /\ ast = [a \in Aids |-> IF a = 1 THEN C1 ELSE None]
        \/ /\ s = "copies"          \* an active Asset with a copy at every path
           /\ disk = [p \in Paths |-> F1] /\ tf = [t \in Tids |-> None] /\ inh = {}
           /\ LET f == Inj(Paths, Eids) IN
              ent = [i \in Eids |-> IF \E p \in Paths : f[p] = i
                                    THEN Row("present", CHOOSE p \in Paths : f[p] = i, F1, 1, 0) ELSE NoEnt]
           /\ ast = [a \in Aids |-> IF a = 1 THEN C1 ELSE None]
        \/ /\ s = "trashed"         \* a trashed Asset
           /\ disk = [p \in Paths |-> None] /\ tf = [t \in Tids |-> IF t = 1 THEN [p |-> P1, f |-> F1] ELSE None]
           /\ inh = {}
           /\ ent = [i \in Eids |-> IF i = 1 THEN Row("trashed", P1, F1, 1, 1) ELSE NoEnt]
           /\ ast = [a \in Aids |-> IF a = 1 THEN C1 ELSE None]
        \/ /\ s = "inherited"       \* a trash record the catalog does not know (INV-30, INV-31)
           /\ disk = [p \in Paths |-> None] /\ tf = [t \in Tids |-> IF t = 1 THEN [p |-> P1, f |-> F1] ELSE None]
           /\ inh = {1}
           /\ ent = [i \in Eids |-> NoEnt] /\ ast = [a \in Aids |-> None]

----------------------------------------------------------------------------
(* The user's file manager *)

UserWrite(p, f) ==      \* a new file, an edit in place, a touch
    /\ n.env < MaxEnv /\ disk[p] # f
    /\ disk' = [disk EXCEPT ![p] = f]
    /\ n' = [n EXCEPT !.env = @ + 1]
    /\ UNCHANGED <<tf, inh, ent, ast, tj, rj, sc, hp, up, tm, rm, pg, rv, ad, boot, idxerr>>

UserRemove(p) ==
    /\ n.env < MaxEnv /\ disk[p] # None
    /\ disk' = [disk EXCEPT ![p] = None]
    /\ n' = [n EXCEPT !.env = @ + 1]
    /\ UNCHANGED <<tf, inh, ent, ast, tj, rj, sc, hp, up, tm, rm, pg, rv, ad, boot, idxerr>>

----------------------------------------------------------------------------
(* The scan walk at one path: listing, View of the rows, absence probe, commit (A1 to A7) *)

WalkList(p) ==          \* readdir and lstat
    /\ ~boot /\ sc.pc = "idle"
    /\ sc' = [IdleSc EXCEPT !.pc = "listed", !.p = p, !.obs = disk[p]]
    /\ UNCHANGED <<disk, tf, inh, ent, ast, tj, rj, hp, up, tm, rm, pg, rv, ad, boot, idxerr, n>>

WalkView ==             \* one View: the rows of the path that are not trashed (Q:5-12)
    /\ sc.pc = "listed"
    /\ LET ids == At(ent, sc.p, TreeSt \cup {"missing"})
           view == {[e |-> i, st |-> ent[i].st, tup |-> ent[i].tup, aid |-> ent[i].aid] : i \in ids}
           probe == sc.obs = None /\ \E s \in view : s.st \in TreeSt
       IN sc' = [sc EXCEPT !.pc = IF probe THEN "viewed" ELSE "probed", !.view = view, !.fresh = ids]
    /\ UNCHANGED <<disk, tf, inh, ent, ast, tj, rj, hp, up, tm, rm, pg, rv, ad, boot, idxerr, n>>

WalkProbe ==            \* repofs.ScanFS.ProveAbsent (DESIGN 11): a live row the listing lacks
    /\ sc.pc = "viewed"
    /\ sc' = [sc EXCEPT !.pc = "probed", !.gone = (disk[sc.p] = None)]
    /\ UNCHANGED <<disk, tf, inh, ent, ast, tj, rj, hp, up, tm, rm, pg, rv, ad, boot, idxerr, n>>

WalkFresh(e) == e \in sc.fresh                                        \* G1 every scan write is a compare-and-swap on the revision
VanishFresh(e) == e \in sc.fresh                                      \* G2 so is the scan's DELETE
PathFree(E, p) == At(E, p, LiveSt) = {}                               \* G3 no A1, no A4 beside a live row
LastEntryKept(E, s) == \E j \in Eids : j # s.e /\ E[j].st = "present" /\ E[j].aid = s.aid   \* G4 a scan never deletes an Asset's last entry

\* UpdateRepositoryEntryObservedCAS: the tuple and the state; the binding is kept (Q:55-71).
Observe(E, s, st, f) ==
    IF WalkFresh(s.e) /\ E[s.e].st # "none" THEN [E EXCEPT ![s.e].st = st, ![s.e].tup = f] ELSE E

\* removeEntryTx (W:781-827): A6 and A7 for one row the walk proved absent.
VanishOne(E, s) ==
    LET twin == \E j \in Eids : j # s.e /\ E[j].st = "trashed" /\ E[j].aid = s.aid /\ E[j].p = sc.p IN
    IF E[s.e].st = "none" THEN E
    ELSE IF s.aid = 0 \/ twin \/ LastEntryKept(E, s)
         THEN IF VanishFresh(s.e) THEN [E EXCEPT ![s.e] = NoEnt] ELSE E                       \* A7
         ELSE IF WalkFresh(s.e) /\ E[s.e].st \in TreeSt                                       \* Q:73-81
              THEN [E EXCEPT ![s.e].st = "missing",                                           \* A6
                             ![s.e].tup = IF HashedTupleOnly /\ E[s.e].st # "present" THEN None ELSE @]
              ELSE E
RECURSIVE VanishAll(_, _)
VanishAll(E, S) == IF S = {} THEN E
                   ELSE LET s == CHOOSE x \in S : TRUE IN VanishAll(VanishOne(E, s), S \ {s})

IdxBad(E) == \E q \in Paths : Cardinality(At(E, q, LiveSt)) > 1         \* what the unique index refuses

WalkCommit ==           \* one writer transaction: the writes of the path
    /\ sc.pc = "probed"
    /\ LET p == sc.p
           tree == {s \in sc.view : s.st \in TreeSt}
           miss == {s \in sc.view : s.st = "missing"}
           done(E1) == IF IdxBad(E1) THEN Tx(ent, ast, {}, "sc") /\ idxerr' = TRUE
                       ELSE Tx(E1, ast, Changed(E1), "sc") /\ idxerr' = idxerr
       IN
       IF sc.obs # None THEN
            IF tree # {} THEN
                \E s \in tree :                \* the row the walk takes for the path (W:446-453)
                    IF s.tup = sc.obs THEN done(ent)                                 \* A3
                    ELSE done(Observe(ent, s, "pending", sc.obs))                    \* A2
            ELSE IF miss # {} THEN
                \E s \in miss :
                    IF PathFree(ent, p)
                    THEN done(Observe(ent, s, IF s.tup = sc.obs /\ s.aid # 0 THEN "present" ELSE "pending", sc.obs))  \* A4a, A4b
                    ELSE done(ent)
            ELSE IF PathFree(ent, p) /\ FreeE # {}
                 THEN done([ent EXCEPT ![NewIn(ent)] = [NoEnt EXCEPT !.st = "pending", !.p = p, !.tup = sc.obs]])    \* A1
                 ELSE done(ent)
       ELSE IF sc.gone THEN done(VanishAll(ent, tree))                              \* A6, A7
            ELSE done(ent)
    /\ sc' = IdleSc
    /\ UNCHANGED <<disk, tf, inh, tj, rj, up, tm, rm, ad, boot, n>>

----------------------------------------------------------------------------
(* The hash pass at one row (B1, B2, B3, B5, B6), and an upload (B4) *)

HashList(i) ==          \* one View: a pending row (Q:100-105)
    /\ ~boot /\ hp.pc = "idle" /\ ent[i].st = "pending"
    /\ hp' = [pc |-> "listed", e |-> i, p |-> ent[i].p, aid |-> ent[i].aid, fresh |-> TRUE, obs |-> None]
    /\ UNCHANGED <<disk, tf, inh, ent, ast, tj, rj, sc, up, tm, rm, pg, rv, ad, boot, idxerr, n>>

HashInspect ==          \* repofs.ScanFS.Hash: a stable read of the file, or B3 (gone before it was hashed)
    /\ hp.pc = "listed"
    /\ hp' = IF disk[hp.p] = None THEN IdleHp ELSE [hp EXCEPT !.pc = "inspected", !.obs = disk[hp.p]]
    /\ UNCHANGED <<disk, tf, inh, ent, ast, tj, rj, sc, up, tm, rm, pg, rv, ad, boot, idxerr, n>>

KeptTuple(t) == IF HashedTupleOnly THEN None ELSE t                  \* G22 the row B6 keeps records no tuple (amendment 017)

\* asset.DecideRebind and the bind (H:183-300): row i of E0, bound to `was` (0: unbound), holds the file f.
Rebind(E0, A0, i, was, f) ==
    LET c == f.c
        bound == was # 0
        same == bound /\ A0[was] = c
        ex == {a \in Aids : A0[a] = c}                                             \* G5 one Asset per content
        others == {j \in Eids : j # i /\ E0[j].st = "present" /\ E0[j].aid = was}
        rest == {j \in Eids : j # i /\ E0[j].st \notin {"none", "missing"} /\ E0[j].aid = was}
        sole == IF RepointSole THEN rest = {} ELSE others = {}
        target == IF same THEN was
                  ELSE IF ex # {} THEN CHOOSE a \in ex : TRUE                       \* case 3 of INV-39
                  ELSE IF bound /\ sole THEN was                                    \* case 1: re-point
                  ELSE NewAIn(A0)                                                   \* case 2, or a new file
        A1 == IF same \/ ex # {} THEN A0 ELSE [A0 EXCEPT ![target] = c]
        keep == bound /\ ~same /\ ex # {} /\ others = {}                           \* G6 B6: the old Asset keeps a missing row
        k == NewIn(E0)
    IN [a |-> A1,
        e |-> [j \in Eids |->
                IF j = i THEN [E0[i] EXCEPT !.st = "present", !.tup = f, !.con = c, !.aid = target]      \* B1
                ELSE IF keep /\ j = k
                     THEN [NoEnt EXCEPT !.st = "missing", !.p = E0[i].p, !.con = A0[was], !.aid = was,
                                        !.tup = KeptTuple(E0[i].tup)]
                ELSE IF E0[j].st = "missing" /\ E0[j].aid = target THEN NoEnt                            \* G7 B5
                ELSE E0[j]]]

HashFresh == hp.fresh                                                 \* G8 the bind is a compare-and-swap on the revision
HashCommit ==           \* one writer transaction
    /\ hp.pc = "inspected"
    /\ Cardinality(FreeE) >= 1 /\ FreeAIn(ast) # {}
    /\ LET i == hp.e IN
       IF ~(HashFresh /\ ent[i].st = "pending") THEN NoTx("hp")                                          \* B3 errStale
       ELSE IF hp.p \in JunkPaths
            THEN LET E1 == [ent EXCEPT ![i].st = "unsupported"] IN Tx(E1, ast, Changed(E1), "hp")        \* B2
            ELSE LET r == Rebind(ent, ast, i, hp.aid, hp.obs) IN Tx(r.e, r.a, Changed(r.e), "hp")
    /\ hp' = IdleHp
    /\ UNCHANGED <<disk, tf, inh, tj, rj, up, tm, rm, ad, boot, idxerr, n>>

UploadWrite(p, c) ==    \* repofs.UploadFS.CreateNew: exclusive create (DESIGN 11)
    /\ ~boot /\ n.up < MaxUpload /\ up = None /\ disk[p] = None /\ p \in MediaPaths
    /\ disk' = [disk EXCEPT ![p] = [c |-> c, v |-> 0]]
    /\ up' = [p |-> p, f |-> [c |-> c, v |-> 0]]
    /\ n' = [n EXCEPT !.up = @ + 1]
    /\ UNCHANGED <<tf, inh, ent, ast, tj, rj, sc, hp, tm, rm, pg, rv, ad, boot, idxerr>>

KeyRow(E, p) == At(E, p, LiveSt)                                      \* the live-key lookup (Q:306-310)
BindRow == KeyRow(ent, up.p)                                          \* G9 an upload binds the row that is at its path (K:91-106)
UploadBind ==           \* one writer transaction (K:84-130)
    /\ up # None
    /\ Cardinality(FreeE) >= 2 /\ FreeAIn(ast) # {}
    /\ LET live == BindRow
           i == IF live = {} THEN NewIn(ent) ELSE CHOOSE j \in live : TRUE
           E0 == IF live = {} THEN [ent EXCEPT ![i] = [NoEnt EXCEPT !.st = "pending", !.p = up.p, !.tup = up.f]]
                 ELSE [ent EXCEPT ![i].st = "pending", ![i].tup = up.f]
           r == Rebind(E0, ast, i, E0[i].aid, up.f)
       IN IF IdxBad(r.e)
          THEN NoTx("none") /\ idxerr' = TRUE
          ELSE Tx(r.e, r.a, Changed(r.e), "none") /\ idxerr' = idxerr
    /\ up' = None
    /\ UNCHANGED <<disk, tf, inh, tj, rj, tm, rm, ad, boot, n>>

----------------------------------------------------------------------------
(* Delete: the trash commit C1 *)

C1State(E, m, a) == /\ E[m.e].st \in {"present", "missing"} /\ E[m.e].aid = a      \* G10 the UPDATE's guard (Q:335-348)
                    /\ C1ByContent => E[m.e].con = m.f.c
C1Once(E, m) == \A j \in Eids : E[j].tid # m.tid                                \* G11 trashed x C1: refused
C1Insert == TRUE                                                                \* G12 a row a scan dropped gets a trashed row all the same
C1Bumps == TRUE                                                                 \* G13 the commit moves the revision on

\* C1 for one move, on [e, a].  The inserted row is bound to the journal's Asset; with C1ByContent to
\* the Asset of the moved file's content, which is that Asset unless it was re-pointed since the View.
TrashOne(S, m, a) ==
    LET E == S.e
        ex == {x \in Aids : S.a[x] = m.f.c}
        t == IF ~C1ByContent THEN a ELSE IF ex # {} THEN CHOOSE x \in ex : TRUE ELSE NewAIn(S.a)
    IN IF ~C1Once(E, m) THEN S
       ELSE IF C1State(E, m, a)
            THEN [S EXCEPT !.e = [E EXCEPT ![m.e].st = "trashed", ![m.e].tid = m.tid, ![m.e].hold = FALSE]]
       ELSE IF C1Insert
            THEN [a |-> IF C1ByContent THEN [S.a EXCEPT ![t] = m.f.c] ELSE S.a,
                  e |-> [E EXCEPT ![NewIn(E)] =
                            [st |-> "trashed", p |-> m.p, tup |-> m.f, con |-> m.f.c, aid |-> t, tid |-> m.tid, hold |-> FALSE]]]
       ELSE S
RECURSIVE TrashAll(_, _, _)
TrashAll(S, M, a) == IF M = {} THEN S
                     ELSE LET m == CHOOSE x \in M : TRUE IN TrashAll(TrashOne(S, m, a), M \ {m}, a)

CommitTrash(M, a) ==
    LET S == TrashAll([e |-> ent, a |-> ast], M, a) IN Tx(S.e, S.a, IF C1Bumps THEN Changed(S.e) ELSE {}, "none")

DeleteBegin(a) ==       \* asset claim, one View, entry and trash-id claims (T:delete.go:65-128)
    /\ ~boot /\ n.del < MaxDelete /\ tm.pc = "idle" /\ ~tj.open /\ ast[a] # None /\ ~AssetBusy(a)
    /\ LET mine == Of(ent, a)
           pres == PresentOf(ent, a)
       IN /\ \A i \in mine : ent[i].st # "pending"
          /\ pres # {} /\ pres \cap EntryClaims = {}
          /\ Cardinality(FreeT) >= Cardinality(pres)
          /\ LET t == Inj(pres, FreeT) IN
             tm' = [pc |-> "viewed", aid |-> a,
                    moves |-> {[e |-> i, p |-> ent[i].p, f |-> ent[i].tup, tid |-> t[i]] : i \in pres}]
    /\ n' = [n EXCEPT !.del = @ + 1]
    /\ UNCHANGED <<disk, tf, inh, ent, ast, tj, rj, sc, hp, up, rm, pg, rv, ad, boot, idxerr>>

DeleteJournal ==        \* the stat check, then one writer transaction: begin-journal
    /\ tm.pc = "viewed"
    /\ IF (\A m \in tm.moves : disk[m.p] = m.f) /\ ast[tm.aid] # None
       THEN tj' = [open |-> TRUE, aid |-> tm.aid, moves |-> tm.moves] /\ tm' = [tm EXCEPT !.pc = "run"]
       ELSE tj' = tj /\ tm' = IdleTm
    /\ UNCHANGED <<disk, tf, inh, ent, ast, rj, sc, hp, up, rm, pg, rv, ad, boot, idxerr, n>>

DeleteMove(m) ==        \* repofs.TrashFS.MoveNoReplace with its info record
    /\ tm.pc = "run" /\ m \in tm.moves /\ tf[m.tid] = None /\ disk[m.p] = m.f
    /\ disk' = [disk EXCEPT ![m.p] = None]
    /\ tf' = [tf EXCEPT ![m.tid] = [p |-> m.p, f |-> m.f]]
    /\ UNCHANGED <<inh, ent, ast, tj, rj, sc, hp, up, tm, rm, pg, rv, ad, boot, idxerr, n>>

DeleteCommit ==         \* one writer transaction: C1 and the end of the journal
    /\ tm.pc = "run" /\ \A m \in tm.moves : tf[m.tid] # None
    /\ ast[tj.aid] # None /\ Cardinality(FreeE) >= Cardinality(tj.moves) /\ FreeAIn(ast) # {}
    /\ CommitTrash(tj.moves, tj.aid)
    /\ tj' = NoJ /\ tm' = IdleTm
    /\ UNCHANGED <<disk, tf, inh, rj, up, rm, ad, boot, idxerr, n>>

DeleteRollback ==       \* a move failed: moved files go back where the path is free, the others are committed
    /\ tm.pc = "run" /\ \E m \in tm.moves : tf[m.tid] = None /\ disk[m.p] # m.f
    /\ ast[tj.aid] # None /\ Cardinality(FreeE) >= Cardinality(tj.moves) /\ FreeAIn(ast) # {}
    /\ LET moved == {m \in tm.moves : tf[m.tid] # None}
           back == {m \in moved : disk[m.p] = None}
       IN /\ disk' = [p \in Paths |-> IF \E m \in back : m.p = p THEN (CHOOSE m \in back : m.p = p).f ELSE disk[p]]
          /\ tf' = [t \in Tids |-> IF \E m \in back : m.tid = t THEN None ELSE tf[t]]
          /\ CommitTrash(moved \ back, tj.aid)
    /\ tj' = NoJ /\ tm' = IdleTm
    /\ UNCHANGED <<inh, rj, up, rm, ad, boot, idxerr, n>>

RecMoved(m) == tf[m.tid] # None                                       \* G14 recovery commits what the disk shows moved
RecoverDelete ==        \* startup step 5, and the hourly pass: the disk decides per move (T:recover.go:138-200)
    /\ tj.open /\ tm.pc = "idle"
    /\ ast[tj.aid] # None /\ Cardinality(FreeE) >= Cardinality(tj.moves) /\ FreeAIn(ast) # {}
    /\ CommitTrash({m \in tj.moves : RecMoved(m)}, tj.aid)
    /\ tj' = NoJ
    /\ UNCHANGED <<disk, tf, inh, rj, up, tm, rm, ad, boot, idxerr, n>>

----------------------------------------------------------------------------
(* Restore: the restore commit C2, C3 *)

RestoreBegin(a) ==      \* asset claim, one View, entry and trash-id claims, the files and the free paths
    /\ ~boot /\ n.rest < MaxRestore /\ rm.pc = "idle" /\ ~rj.open /\ ast[a] # None /\ ~AssetBusy(a)
    /\ LET T == {i \in Of(ent, a) : ent[i].st = "trashed"}
           free == {p \in MediaPaths : disk[p] = None}
           targets == {g \in [T -> free] :
                        /\ \A x, y \in T : x # y => g[x] # g[y]
                        /\ \A x \in T : g[x] # ent[x].p => (ent[x].p \notin free \/ \E y \in T : y # x /\ g[y] = ent[x].p)}
       IN /\ T # {} /\ T \cap EntryClaims = {} /\ {ent[i].tid : i \in T} \cap TrashClaims = {}
          /\ \A i \in T : tf[ent[i].tid] # None
          /\ targets # {}
          /\ LET g == CHOOSE g \in targets : TRUE IN
             rm' = [pc |-> "viewed", aid |-> a,
                    moves |-> {[e |-> i, tid |-> ent[i].tid, dest |-> g[i], f |-> tf[ent[i].tid].f] : i \in T}]
    /\ n' = [n EXCEPT !.rest = @ + 1]
    /\ UNCHANGED <<disk, tf, inh, ent, ast, tj, rj, sc, hp, up, tm, pg, rv, ad, boot, idxerr>>

RestoreJournal ==       \* one writer transaction: begin-journal
    /\ rm.pc = "viewed"
    /\ IF ast[rm.aid] # None
       THEN rj' = [open |-> TRUE, aid |-> rm.aid, moves |-> rm.moves] /\ rm' = [rm EXCEPT !.pc = "run"]
       ELSE rj' = rj /\ rm' = IdleRm
    /\ UNCHANGED <<disk, tf, inh, ent, ast, tj, sc, hp, up, tm, pg, rv, ad, boot, idxerr, n>>

RestoreMove(m) ==       \* MoveNoReplace out of the trash; the record goes with the file
    /\ rm.pc = "run" /\ m \in rm.moves /\ tf[m.tid] # None /\ disk[m.dest] = None
    /\ disk' = [disk EXCEPT ![m.dest] = m.f]
    /\ tf' = [tf EXCEPT ![m.tid] = None]
    /\ UNCHANGED <<inh, ent, ast, tj, rj, sc, hp, up, tm, rm, pg, rv, ad, boot, idxerr, n>>

DestTaken(E, m) == KeyRow(E, m.dest) # {}                             \* G15 C3: a live row is at the restored path
\* C2 and C3 for one move; obs is the stat of the file at the restored path: taken with the move by
\* the request, taken again by recovery (T:recover.go:245-249).
RestoreOne(E, m, obs) ==
    LET at == KeyRow(E, m.dest)
        loose == at # {} /\ \A j \in at : E[j].aid = 0
        st == IF HashedTupleOnly /\ obs # E[m.e].tup THEN "pending" ELSE "present"
        last == Of(E, E[m.e].aid) = {m.e}
    IN IF E[m.e].st # "trashed" THEN E
       ELSE IF DestTaken(E, m) /\ ~(LooseC3 /\ loose)
            THEN IF C3KeepsLast /\ last
                 THEN [E EXCEPT ![m.e].st = "missing", ![m.e].p = m.dest, ![m.e].tid = 0, ![m.e].hold = FALSE]
                 ELSE [E EXCEPT ![m.e] = NoEnt]                                                          \* C3
       ELSE [j \in Eids |->
                IF j = m.e THEN [E[j] EXCEPT !.st = st, !.p = m.dest, !.tup = obs, !.tid = 0, !.hold = FALSE]         \* C2
                ELSE IF LooseC3 /\ loose /\ j \in at THEN NoEnt
                ELSE E[j]]
RECURSIVE RestoreAll(_, _, _)
RestoreAll(E, M, rec) ==
    IF M = {} THEN E
    ELSE LET m == CHOOSE x \in M : TRUE IN
         RestoreAll(RestoreOne(E, m, IF rec THEN disk[m.dest] ELSE m.f), M \ {m}, rec)

CommitRestore(M, rec) ==
    LET E1 == RestoreAll(ent, M, rec) IN
    IF IdxBad(E1)
    THEN NoTx("none") /\ idxerr' = TRUE
    ELSE Tx(E1, ast, Changed(E1), "none") /\ idxerr' = idxerr

RestoreCommit ==        \* one writer transaction: C2, C3 and the end of the journal
    /\ rm.pc = "run" /\ \A m \in rm.moves : tf[m.tid] = None
    /\ CommitRestore(rj.moves, FALSE)
    /\ rj' = NoJ /\ rm' = IdleRm
    /\ UNCHANGED <<disk, tf, inh, tj, up, tm, ad, boot, n>>

RestoreRollback ==      \* a move failed (its path was taken): what was moved goes back into the trash
    /\ rm.pc = "run"
    /\ \E m \in rm.moves : tf[m.tid] # None /\ disk[m.dest] # None
    /\ LET back == {m \in rm.moves : tf[m.tid] = None /\ disk[m.dest] = m.f} IN
        /\ disk' = [p \in Paths |-> IF \E m \in back : m.dest = p THEN None ELSE disk[p]]
        /\ tf' = [t \in Tids |-> IF \E m \in back : m.tid = t
                                 THEN [p |-> ent[(CHOOSE m \in back : m.tid = t).e].p, f |-> (CHOOSE m \in back : m.tid = t).f]
                                 ELSE tf[t]]
    /\ rj' = NoJ /\ rm' = IdleRm
    /\ UNCHANGED <<inh, ent, ast, tj, sc, hp, up, tm, pg, rv, ad, boot, idxerr, n>>

RecRestored(m) == tf[m.tid] = None /\ disk[m.dest] # None             \* G16 recovery commits what the disk shows moved
RecoverRestore ==       \* startup step 5, and the hourly pass
    /\ rj.open /\ rm.pc = "idle"
    /\ CommitRestore({m \in rj.moves : RecRestored(m)}, TRUE)
    /\ rj' = NoJ
    /\ UNCHANGED <<disk, tf, inh, tj, up, tm, rm, ad, boot, n>>

----------------------------------------------------------------------------
(* The purges (D1) and the one `DELETE FROM assets` (INV-33) *)

\* The rows W go when they are in a state of S; an Asset goes with its last row.  A purge that would
\* take the Asset a running journal names is refused (amendment 015, remedy 1).
DoPurge(W, S, own) ==
    LET W1 == {i \in W : ent[i].st \in S}
        E1 == [i \in Eids |-> IF i \in W1 THEN NoEnt ELSE ent[i]]
        orphans == {a \in Aids : ast[a] # None /\ Of(ent, a) \cap W1 # {} /\ Of(E1, a) = {}}
    IN IF \E a \in orphans : JournalNames(a) THEN NoTx(own)
       ELSE Tx(E1, [a \in Aids |-> IF a \in orphans THEN None ELSE ast[a]], Changed(E1), own)

ExpireLists(i) == ent[i].st = "trashed" /\ ~ent[i].hold               \* G17 a held row is never listed for expiry (Q:405-414)
PurgeList(k, a) ==      \* one View
    /\ ~boot /\ n.purge < MaxPurge /\ pg.pc = "idle"
    /\ LET L == IF k = "expire" THEN {i \in Eids : ExpireLists(i)}
                ELSE {i \in Of(ent, a) : ent[i].st = "trashed"}
       IN /\ L # {}
          /\ k = "perm" => (ast[a] # None /\ ~AssetBusy(a))
          /\ k = "expire" => a = 0
          /\ pg' = [pc |-> "listed", kind |-> k, aid |-> a, list |-> {[e |-> i, tid |-> ent[i].tid] : i \in L}, fresh |-> L]
    /\ n' = [n EXCEPT !.purge = @ + 1]
    /\ UNCHANGED <<disk, tf, inh, ent, ast, tj, rj, sc, hp, up, tm, rm, rv, ad, boot, idxerr>>

StillListed(x) == x.e \in pg.fresh /\ ent[x.e].st = "trashed"         \* G18 read again after the claim: state and revision
PurgeClaim ==           \* the claims, then one View (T:service.go:190-218)
    /\ pg.pc = "listed"
    /\ LET still == {x \in pg.list : StillListed(x)}
           free == {x \in still : x.e \notin EntryClaims /\ x.tid \notin TrashClaims}
           got == IF pg.kind = "expire" \/ free = still THEN free ELSE {}
       IN pg' = IF got = {} THEN IdlePg ELSE [pg EXCEPT !.pc = "claimed", !.list = got]
    /\ UNCHANGED <<disk, tf, inh, ent, ast, tj, rj, sc, hp, up, tm, rm, rv, ad, boot, idxerr, n>>

PurgeUnlink(x) ==       \* repofs.TrashFS: unlink of a trashed file with its record
    /\ pg.pc = "claimed" /\ x \in pg.list /\ tf[x.tid] # None
    /\ tf' = [tf EXCEPT ![x.tid] = None]
    /\ UNCHANGED <<disk, inh, ent, ast, tj, rj, sc, hp, up, tm, rm, pg, rv, ad, boot, idxerr, n>>

PurgeCommit ==          \* one writer transaction
    /\ pg.pc = "claimed" /\ \A x \in pg.list : tf[x.tid] = None
    /\ DoPurge({x.e : x \in pg.list}, {"trashed"}, "pg")
    /\ pg' = IdlePg
    /\ UNCHANGED <<disk, tf, inh, tj, rj, up, tm, rm, ad, boot, idxerr, n>>

RemoveList ==           \* one View: the missing rows; remove-missing claims nothing
    /\ ~boot /\ n.remove < MaxRemove /\ rv.pc = "idle"
    /\ LET L == {i \in Eids : ent[i].st = "missing"} IN
        L # {} /\ rv' = [pc |-> "listed", list |-> L, fresh |-> L]
    /\ n' = [n EXCEPT !.remove = @ + 1]
    /\ UNCHANGED <<disk, tf, inh, ent, ast, tj, rj, sc, hp, up, tm, rm, pg, ad, boot, idxerr>>

StillMissing(i) == i \in rv.fresh /\ ent[i].st = "missing"            \* G19 `trash-purge` P12: read again inside the transaction
RemoveCommit ==         \* one writer transaction
    /\ rv.pc = "listed"
    /\ DoPurge({i \in rv.list : StillMissing(i)}, {"missing", "pending", "present", "unsupported", "trashed"}, "rv")
    /\ rv' = IdleRv
    /\ UNCHANGED <<disk, tf, inh, tj, rj, up, tm, rm, ad, boot, idxerr, n>>

----------------------------------------------------------------------------
(* The trash rebuild (C4, C5) and the hold release (C6) *)

NoOpenJournal == ~tj.open /\ ~rj.open                                 \* G20 a journaled move is recovery's, not the rebuild's
AdoptCheck ==           \* one View: the incomplete journals (T:rebuild.go:58-67)
    /\ ~boot /\ n.adopt < MaxAdopt /\ ad.pc = "idle"
    /\ NoOpenJournal
    /\ ad' = [ad EXCEPT !.pc = "checked"]
    /\ n' = [n EXCEPT !.adopt = @ + 1]
    /\ UNCHANGED <<disk, tf, inh, ent, ast, tj, rj, sc, hp, up, tm, rm, pg, rv, boot, idxerr>>

AdoptRead ==            \* the info records whose file is in the trash and whose id no action claims (F12)
    /\ ad.pc = "checked"
    /\ LET recs == {[tid |-> t, p |-> tf[t].p, f |-> tf[t].f] : t \in {u \in Tids : tf[u] # None /\ u \notin TrashClaims}}
       IN ad' = IF recs = {} THEN IdleAd ELSE [pc |-> "read", recs |-> recs, held |-> AdoptClaims]
    /\ UNCHANGED <<disk, tf, inh, ent, ast, tj, rj, sc, hp, up, tm, rm, pg, rv, boot, idxerr, n>>

AdoptKnown(E, r) == \E j \in Eids : E[j].tid = r.tid                  \* G21 a known trash id is skipped (L:218-224)
\* C4 and C5 for one record: [e, a].
AdoptOne(S, r) ==
    IF AdoptKnown(S.e, r) THEN S
    ELSE LET ex == {a \in Aids : S.a[a] = r.f.c}
             a == IF ex # {} THEN CHOOSE x \in ex : TRUE ELSE NewAIn(S.a)
             k == NewIn(S.e)
         IN [a |-> [S.a EXCEPT ![a] = r.f.c],
             e |-> [j \in Eids |->
                     IF j = k THEN [st |-> "trashed", p |-> r.p, tup |-> r.f, con |-> r.f.c, aid |-> a, tid |-> r.tid, hold |-> TRUE]  \* C4
                     ELSE IF S.e[j].st = "missing" /\ S.e[j].aid = a /\ S.e[j].p = r.p THEN NoEnt                                   \* C5
                     ELSE S.e[j]]]
RECURSIVE AdoptAll(_, _)
AdoptAll(S, R) == IF R = {} THEN S
                  ELSE LET r == CHOOSE x \in R : TRUE IN AdoptAll(AdoptOne(S, r), R \ {r})

AdoptCommit ==          \* one writer transaction (L:209-316)
    /\ ad.pc = "read"
    /\ Cardinality(FreeE) >= Cardinality(ad.recs) /\ Cardinality(FreeAIn(ast)) >= Cardinality(ad.recs)
    /\ LET S == AdoptAll([e |-> ent, a |-> ast], ad.recs) IN
        /\ Tx(S.e, S.a, Changed(S.e), "none")
        /\ inh' = inh \ {S.e[j].tid : j \in Changed(S.e)}
    /\ ad' = IdleAd
    /\ UNCHANGED <<disk, tf, tj, rj, up, tm, rm, boot, idxerr, n>>

ReleaseHold(i) ==       \* one writer transaction: accept-retention (Q:434-445)
    /\ ~boot /\ ent[i].st = "trashed" /\ ent[i].hold
    /\ LET E1 == [ent EXCEPT ![i].hold = FALSE] IN Tx(E1, ast, Changed(E1), "none")
    /\ UNCHANGED <<disk, tf, inh, tj, rj, up, tm, rm, ad, boot, idxerr, n>>

----------------------------------------------------------------------------
(* The process dies and is started again (D4): memory is lost, catalog and disk are not.  Nothing but
   recovery runs before startup step 5 is over (DESIGN 8.2). *)

Crash ==
    /\ n.crash < MaxCrash
    /\ n' = [n EXCEPT !.crash = @ + 1]
    /\ sc' = IdleSc /\ hp' = IdleHp /\ up' = None /\ tm' = IdleTm /\ rm' = IdleRm /\ pg' = IdlePg
    /\ rv' = IdleRv /\ ad' = IdleAd
    /\ boot' = TRUE
    /\ UNCHANGED <<disk, tf, inh, ent, ast, tj, rj, idxerr>>

BootDone ==
    /\ boot
    /\ RecoveryMayBlock \/ (~tj.open /\ ~rj.open)
    /\ boot' = FALSE
    /\ UNCHANGED <<disk, tf, inh, ent, ast, tj, rj, sc, hp, up, tm, rm, pg, rv, ad, idxerr, n>>

Env == \E p \in Paths : UserRemove(p) \/ \E f \in Files : UserWrite(p, f)
Walk == WalkView \/ WalkProbe \/ WalkCommit
Hash == HashInspect \/ HashCommit
DeleteStep == DeleteJournal \/ DeleteCommit \/ DeleteRollback \/ \E m \in tm.moves : DeleteMove(m)
RestoreStep == RestoreJournal \/ RestoreCommit \/ RestoreRollback \/ \E m \in rm.moves : RestoreMove(m)
PurgeStep == PurgeClaim \/ PurgeCommit \/ RemoveCommit \/ \E x \in pg.list : PurgeUnlink(x)
AdoptStep == AdoptRead \/ AdoptCommit

Next ==
    \/ Env
    \/ \E p \in Paths : WalkList(p) \/ \E c \in Contents : UploadWrite(p, c)
    \/ Walk \/ Hash \/ UploadBind
    \/ \E i \in Eids : HashList(i) \/ ReleaseHold(i)
    \/ \E a \in Aids : DeleteBegin(a) \/ RestoreBegin(a) \/ PurgeList("perm", a)
    \/ DeleteStep \/ RecoverDelete \/ RestoreStep \/ RecoverRestore
    \/ PurgeList("expire", 0) \/ RemoveList \/ PurgeStep
    \/ AdoptCheck \/ AdoptStep
    \/ Crash \/ BootDone

Spec == Init /\ [][Next]_vars

\* What the scan does by itself is fair; the user, the requests, the trash actions and a crash are not.
LiveSpec ==
    /\ Init /\ [][Next]_vars
    /\ \A p \in Paths : SF_vars(WalkList(p))
    /\ \A i \in Eids : SF_vars(HashList(i))
    /\ WF_vars(Walk) /\ WF_vars(Hash) /\ WF_vars(UploadBind) /\ WF_vars(BootDone)
    /\ WF_vars(RecoverDelete) /\ WF_vars(RecoverRestore)

----------------------------------------------------------------------------
(* Invariants *)

EntType == [st : {"pending", "present", "missing", "unsupported", "trashed"}, p : Paths, tup : Files \cup {None},
            con : Contents \cup {None}, aid : 0..MaxA, tid : 0..MaxT, hold : BOOLEAN]
TMove == [e : Eids, p : Paths, f : Media, tid : Tids]
RMove == [e : Eids, tid : Tids, dest : Paths, f : Media]
TypeOK ==
    /\ disk \in [Paths -> Files \cup {None}]
    /\ tf \in [Tids -> [p : Paths, f : Media] \cup {None}]
    /\ inh \subseteq Tids
    /\ \A i \in Eids : ent[i] = NoEnt \/ ent[i] \in EntType
    /\ ast \in [Aids -> Contents \cup {None}]
    /\ tj.open \in BOOLEAN /\ tj.aid \in 0..MaxA /\ tj.moves \subseteq TMove
    /\ rj.open \in BOOLEAN /\ rj.aid \in 0..MaxA /\ rj.moves \subseteq RMove
    /\ sc.pc \in {"idle", "listed", "viewed", "probed"} /\ sc.p \in Paths \cup {None}
    /\ sc.obs \in Files \cup {None} /\ sc.fresh \subseteq Eids /\ sc.gone \in BOOLEAN
    /\ hp.pc \in {"idle", "listed", "inspected"} /\ hp.e \in 0..MaxE /\ hp.fresh \in BOOLEAN
    /\ up = None \/ up \in [p : Paths, f : Media]
    /\ tm.pc \in {"idle", "viewed", "run"} /\ tm.moves \subseteq TMove
    /\ rm.pc \in {"idle", "viewed", "run"} /\ rm.moves \subseteq RMove
    /\ pg.pc \in {"idle", "listed", "claimed"} /\ pg.kind \in {"none", "expire", "perm"} /\ pg.fresh \subseteq Eids
    /\ rv.pc \in {"idle", "listed"} /\ rv.list \subseteq Eids /\ rv.fresh \subseteq Eids
    /\ ad.pc \in {"idle", "checked", "read"} /\ ad.held \in BOOLEAN
    /\ boot \in BOOLEAN /\ idxerr \in BOOLEAN

\* The bounds on the ids never refuse a step.
IdsSuffice == Cardinality(FreeE) >= 2 /\ FreeAIn(ast) # {} /\ FreeT # {}

\* The CHECK constraints of the table (M:1185-1192), for file rows.
RowsWellFormed ==
    \A i \in Eids : ent[i].st # "none" =>
        /\ (ent[i].con = None) = (ent[i].aid = 0)
        /\ ent[i].st \in {"present", "trashed", "missing"} => ent[i].aid # 0
        /\ (ent[i].st = "trashed") = (ent[i].tid # 0)
        /\ ent[i].hold => ent[i].st = "trashed"

\* The index repository_entries_one_live_path, and that no transaction ran into it.  The walk keeps one
\* row per path (`live[row.PathKey] = row`): there is no second one.
OneLivePath == \A p \in Paths : Cardinality(At(ent, p, TreeSt)) <= 1
NoIndexError == ~idxerr

\* A trash id names one row (the resolved cell trashed x C1; C4 x trashed).
TrashIdUnique == \A i, j \in Eids : i # j /\ ent[i].tid # 0 => ent[i].tid # ent[j].tid

\* assets(asset_id) ON DELETE RESTRICT (M:1169), and UNIQUE(owner_id, content_id).
BoundAssetExists == \A i \in Eids : ent[i].aid # 0 => ast[ent[i].aid] # None
OneAssetPerContent == \A a, b \in Aids : a # b /\ ast[a] # None => ast[a] # ast[b]

\* INV-33, INV-39: no Asset is left with zero entries.
AssetHasEntry == \A a \in Aids : ast[a] # None => Of(ent, a) # {}

\* INV-38: the rows of an Asset are copies of its content.  A pending row has still to be hashed.
ContentAgrees == \A i \in Eids : ent[i].st \in {"present", "missing", "unsupported", "trashed"} /\ ent[i].aid # 0
                    => ent[i].con = ast[ent[i].aid]
PresentContentAgrees == \A i \in Eids : ent[i].st = "present" => ent[i].con = ast[ent[i].aid]

\* A present row's content is the content of the tuple it recorded.
TupleIsContent == \A i \in Eids : ent[i].st = "present" => ent[i].tup.c = ent[i].con

\* A journal's Asset exists while the journal is open.
JournalAssetExists == (tj.open => ast[tj.aid] # None) /\ (rj.open => ast[rj.aid] # None)

\* No file in the trash is unknown to the catalog, unless the catalog never knew it (INV-27, INV-31).
TrashFileKnown ==
    \A t \in Tids : tf[t] # None =>
        \/ \E i \in Eids : ent[i].tid = t
        \/ \E m \in tj.moves : m.tid = t
        \/ \E m \in tm.moves : m.tid = t
        \/ t \in inh

----------------------------------------------------------------------------
(* Conformance: every step of every row is a cell of the table, taken by the writer that owns the cell. *)

Alive == n'.crash = n.crash
WalkC == sc.pc = "probed" /\ sc'.pc = "idle" /\ Alive
HashC == hp.pc = "inspected" /\ hp'.pc = "idle" /\ Alive
UpC == up # None /\ up' = None /\ Alive
TrashC == tj.open /\ ~tj'.open
RestC == rj.open /\ ~rj'.open
PurgeC == pg.pc = "claimed" /\ pg'.pc = "idle" /\ Alive
RemC == rv.pc = "listed" /\ rv'.pc = "idle" /\ Alive
AdoptC == ad.pc = "read" /\ ad'.pc = "idle" /\ Alive

RowStep(i) ==
    LET a == ent[i]
        b == ent'[i]
        x == a.st
        y == b.st
        bind == a.aid = b.aid /\ a.con = b.con
    IN \/ a = b
       \/ WalkC /\ \/ x = "none" /\ y = "pending" /\ b.aid = 0                               \* A1
                   \/ x \in TreeSt /\ y = "pending" /\ bind                                  \* A2
                   \/ x = "missing" /\ y \in {"present", "pending"} /\ bind                  \* A4a, A4b
                   \/ x \in TreeSt /\ y = "missing" /\ bind /\ a.aid # 0                     \* A6
                   \/ x \in TreeSt /\ y = "none"                                             \* A7
       \/ (HashC \/ UpC) /\ \/ x = "pending" /\ y = "present"                                \* B1
                            \/ x = "missing" /\ y = "none"                                   \* B5
                            \/ x = "none" /\ y = "missing"                                   \* B6
       \/ HashC /\ x = "pending" /\ y = "unsupported" /\ bind                                \* B2
       \/ UpC /\ x \in {"none", "present"} /\ y = "present"                                  \* B4
       \/ TrashC /\ \/ x \in {"present", "missing"} /\ y = "trashed" /\ bind /\ ~b.hold      \* C1
                    \/ x = "none" /\ y = "trashed" /\ ~b.hold                                \* C1, the insert
       \/ RestC /\ \/ x = "trashed" /\ y = "present" /\ bind /\ b.tid = 0                    \* C2
                   \/ HashedTupleOnly /\ x = "trashed" /\ y = "pending" /\ bind /\ b.tid = 0 /\ b.tup # a.tup
                   \/ x = "trashed" /\ y = "none"                                            \* C3
                   \/ C3KeepsLast /\ x = "trashed" /\ y = "missing" /\ bind /\ b.tid = 0
                   \/ LooseC3 /\ x = "pending" /\ a.aid = 0 /\ y = "none"
       \/ PurgeC /\ x = "trashed" /\ y = "none" /\ (pg.kind = "expire" => ~a.hold)           \* D1; INV-30
       \/ RemC /\ x = "missing" /\ y = "none"                                                \* D1
       \/ AdoptC /\ \/ x = "none" /\ y = "trashed" /\ b.hold                                 \* C4
                    \/ x = "missing" /\ y = "none"                                           \* C5
       \/ x = "trashed" /\ b = [a EXCEPT !.hold = FALSE]                                     \* C6

\* A row becomes trashed only for a file that is in the trash; a held row only for a record the catalog
\* never knew; a row leaves the trash only for a file that left it; an Asset goes only at the purge boundary.
TrashedMeansMoved == \A i \in Eids : ent[i].st # "trashed" /\ ent'[i].st = "trashed" => tf'[ent'[i].tid] # None
HeldMeansInherited == \A i \in Eids : ent[i].st = "none" /\ ent'[i].hold => ent'[i].tid \in inh
RestoredMeansMoved == \A i \in Eids : ent[i].st = "trashed" /\ ent'[i].st \in LiveSt => tf[ent[i].tid] = None
PurgeBoundary == \A a \in Aids : ast[a] # None /\ ast'[a] = None => PurgeC \/ RemC

Conformance == [][/\ \A i \in Eids : RowStep(i)
                  /\ TrashedMeansMoved /\ HeldMeansInherited /\ RestoredMeansMoved /\ PurgeBoundary]_vars

----------------------------------------------------------------------------
(* Liveness: when the tree has stopped changing, the rows come to mirror it. *)

Mirrors(p) ==
    IF disk[p] = None THEN At(ent, p, TreeSt) = {}
    ELSE \E i \in At(ent, p, {"present", "unsupported"}) : ent[i].tup = disk[p] /\ At(ent, p, TreeSt) = {i}
Converges == \A p \in Paths : <>[]Mirrors(p)
=============================================================================
