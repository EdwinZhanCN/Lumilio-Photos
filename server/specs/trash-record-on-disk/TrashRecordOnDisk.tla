-------------------------- MODULE TrashRecordOnDisk --------------------------
(* The machine `trash-record-on-disk` (migration/design/machines/trash-record-on-disk.md):
   the record of one trash id in one Repository, as the files that make it:
   the trashed file `trash/files/<id>/<name>`, its directory, the info sidecar
   `trash/info/<id>.json`, and the two media paths the file can be at (the
   original path and `name (restored).ext`).  Beside it: the row of the entry,
   the journal of the Delete or Restore that works on the record, the trash
   claim of the record, the user, a catalog that is lost, and the process
   dying at any step.

   One action is one statement of `repofs.Trash` (one mkdir, one sidecar write,
   one link, one unlink, one lstat, one rename, one removal), one claim, one
   writer transaction, or the crash.  Every statement that ends an event of
   the table writes `obs` (the event and the state it started in); the
   invariant `Conformance` compares the state then reached with the cell.

   Citations: T = legacy server/internal/storage/trash/,
   FS = legacy server/internal/storage/repository_trash_fs.go. *)
EXTENDS Naturals, Sequences

CONSTANTS
    Links,        \* TRUE: the volume has hard links.  FALSE: lstat, then rename (FS:79-90)
    NoReplace,    \* migration/amendments/058.md: the fallback's rename refuses a taken destination
    RestoreCells, \* migration/amendments/059.md: the cells a Restore's rollback and recovery take
    F13Cell,      \* "same" = the column as written; "recomputed" = migration/amendments/060.md
    MaxCrash,     \* crashes
    MaxFault,     \* statements that fail: an unlink of the source, a commit
    MaxUser,      \* files the user puts at a free media path
    MaxF13,       \* removals by the user under .lumilio/trash (F13)
    MaxLoss,      \* starts on a catalog that does not know the record (INV-30, INV-31)
    MaxRebuild    \* trash rebuilds (F12)

VARIABLES
    f,        \* what each name holds: t = the trash path, o = the original path, r = the sibling name;
              \* 0 nothing, 1 the Asset's file, 2 a file the user put (another inode)
    dir,      \* trash/files/<id>/ exists
    info,     \* the info sidecar: "none" or "v1"
    row,      \* the entry: "present" (at o), "trashed", "restored" (at rp), "purged", "unknown" (catalog lost)
    rp,       \* the path of a restored row
    held,     \* the row was adopted by a rebuild (trash_hold = 'inherited')
    jr,       \* the journal of the action on this record: kind, restored path, phase
    claim,    \* trash-claim of this trash id: "free" or its owner
    act,      \* the action that holds the claim, and where it stands
    rb,       \* the trash rebuild: "idle", "checked", "read"
    boot,     \* the process is starting: only recovery runs (DESIGN 8.2)
    ever,     \* ghost: a file has been at the trash path (`staged` before, `emptied` after)
    touched,  \* ghost: the user changed something under .lumilio/trash (F13)
    pu,       \* ghost: a purge has removed the trashed file
    bare,     \* ghost: a rebuild adopted a record with no file in the trash
    obs,      \* ghost: the event the last step ended, and the state it started in
    n         \* counters

disk == <<f, dir, info>>
cat == <<row, rp, held, jr>>
ghost == <<ever, touched, pu, bare>>
vars == <<f, dir, info, row, rp, held, jr, claim, act, rb, boot, ever, touched, pu, bare, obs, n>>

States == {"absent", "staged", "linked", "in_trash", "emptied"}

\* The state of the record, read from the disk as the States table words it.  "bare" is a file in
\* the trash without its sidecar: no state of the table.
St == IF f.t # 0
      THEN IF f.o = f.t \/ f.r = f.t THEN "linked"
           ELSE IF info = "none" THEN "bare" ELSE "in_trash"
      ELSE IF ~dir /\ info = "none" THEN "absent"
           ELSE IF ever THEN "emptied" ELSE "staged"

\* The table.  {} is `refused`.
Written(s, e) ==
    CASE e = "F1"  -> IF s \in {"absent", "staged"} THEN {"staged"} ELSE {}
      [] e = "F2"  -> IF s = "staged" THEN {"linked"} ELSE {}
      [] e = "F3"  -> IF s = "linked" THEN {"in_trash"} ELSE {}
      [] e = "F4"  -> IF s \in {"absent", "staged", "linked"} THEN {"absent"} ELSE {}
      [] e = "F5a" -> IF s = "in_trash" THEN {"absent"} ELSE IF s = "linked" THEN {} ELSE {s}
      [] e = "F5b" -> IF s = "in_trash" THEN {"in_trash"} ELSE {}
      [] e = "F6"  -> IF s = "in_trash" THEN {"linked"} ELSE {}
      [] e = "F7"  -> IF s = "linked" THEN {"emptied"} ELSE {}
      [] e = "F8"  -> IF s \in {"absent", "staged", "emptied"} THEN {"absent"} ELSE {}
      [] e = "F9"  -> {"absent"}
      [] e = "F10" -> IF s \in {"linked", "in_trash"} THEN {"in_trash"} ELSE {"absent"}
      [] e = "F11" -> IF s = "linked" THEN {"in_trash"} ELSE {}
      [] e = "F12" -> {s}
      [] e = "F13" -> {s}
      [] e = "F14" -> {s}

One(s, e) ==
    IF e = "F13" /\ F13Cell = "recomputed" THEN States \cup {"bare"}          \* amendment 060
    ELSE IF RestoreCells /\ e = "F2" /\ s = "emptied" THEN {"linked"}         \* amendment 059
    ELSE IF RestoreCells /\ e = "F11" /\ s = "linked" THEN {"in_trash", "emptied"}
    ELSE IF RestoreCells /\ e = "F10" /\ s = "linked" THEN {"in_trash", "absent"}
    ELSE Written(s, e)

Named(s, e) ==
    IF e = "F2F3" THEN UNION {One(m, "F3") : m \in One(s, "F2")}              \* one rename is link and unlink
    ELSE IF e = "F6F7" THEN UNION {One(m, "F7") : m \in One(s, "F6")}
    ELSE One(s, e)

\* After the user's hand (F13) a file can be in the trash without its sidecar: where a cell says
\* `in_trash` the disk may then hold "bare", and from "bare" the table has no row.
Cell(s, e) ==
    IF s = "bare" THEN (IF touched THEN States \cup {"bare"} ELSE {})
    ELSE IF touched /\ "in_trash" \in Named(s, e) THEN Named(s, e) \cup {"bare"}
    ELSE Named(s, e)

NoObs == [e |-> "none", from |-> ""]
Idle == [k |-> "none", pc |-> "", src |-> "", dst |-> "", ok |-> "", fail |-> "", el |-> "", eu |-> "", from |-> ""]
NoJournal == [k |-> "none", d |-> "", ph |-> ""]
Move(k, src, dst, ok, fail, el, eu) ==
    [k |-> k, pc |-> "link", src |-> src, dst |-> dst, ok |-> ok, fail |-> fail, el |-> el, eu |-> eu, from |-> St]
Seen(e, s) == IF e = "" THEN NoObs ELSE [e |-> e, from |-> s]
Count(c) == n' = [n EXCEPT ![c] = @ + 1]

Init ==
    /\ f = [t |-> 0, o |-> 1, r |-> 0] /\ dir = FALSE /\ info = "none"
    /\ row = "present" /\ rp = "o" /\ held = FALSE /\ jr = NoJournal
    /\ claim = "free" /\ act = Idle /\ rb = "idle" /\ boot = FALSE
    /\ ever = FALSE /\ touched = FALSE /\ pu = FALSE /\ bare = FALSE /\ obs = NoObs
    /\ n = [crash |-> 0, fault |-> 0, user |-> 0, f13 |-> 0, loss |-> 0, rebuild |-> 0]

Quiet == ~boot /\ claim = "free" /\ act = Idle /\ jr = NoJournal

--------------------------------------------------------------------------------
\* MoveNoReplace (FS:46-95): link, then unlink of the source; or lstat, then rename.

\* The state a failed move of a Delete leaves for its cleanup (F4); a rollback keeps the state it began in.
Left == IF act.k = "delete" /\ act.dst = "t" THEN St ELSE act.from

MLink ==
    /\ Links /\ act.pc = "link"
    /\ IF /\ f[act.src] # 0
          /\ f[act.dst] = 0                                                    \* G2 link fails on a taken name
          /\ (act.dst = "t" => dir)
       THEN /\ f' = [f EXCEPT ![act.dst] = f[act.src]]
            /\ ever' = (ever \/ act.dst = "t")
            /\ act' = [act EXCEPT !.pc = "unlink"]
            /\ obs' = Seen(act.el, St)
       ELSE /\ act' = [act EXCEPT !.pc = act.fail, !.from = Left]
            /\ obs' = NoObs
            /\ UNCHANGED <<f, ever>>
    /\ UNCHANGED <<dir, info, cat, claim, rb, boot, touched, pu, bare, n>>

MUnlink ==
    /\ act.pc = "unlink"
    /\ f' = [f EXCEPT ![act.src] = 0]
    /\ act' = [act EXCEPT !.pc = act.ok]
    /\ obs' = Seen(act.eu, St)
    /\ UNCHANGED <<dir, info, cat, claim, rb, boot, ghost, n>>

\* The source cannot be removed: the second name is taken back (FS:74-77), and the move has failed.
MUnlinkFail ==
    /\ act.pc = "unlink" /\ n.fault < MaxFault
    /\ f' = [f EXCEPT ![act.dst] = 0]                                          \* G6 the second name goes first
    /\ act' = [act EXCEPT !.pc = act.fail, !.from = Left]
    /\ obs' = NoObs /\ Count("fault")
    /\ UNCHANGED <<dir, info, cat, claim, rb, boot, ghost>>

MCheck ==
    /\ ~Links /\ act.pc = "link"
    /\ IF f[act.src] # 0 /\ f[act.dst] = 0 /\ (act.dst = "t" => dir)
       THEN act' = [act EXCEPT !.pc = "rename"]
       ELSE act' = [act EXCEPT !.pc = act.fail, !.from = Left]
    /\ obs' = NoObs
    /\ UNCHANGED <<disk, cat, claim, rb, boot, ghost, n>>

MRename ==
    /\ act.pc = "rename"
    /\ IF /\ f[act.src] # 0 /\ (act.dst = "t" => dir)
          /\ (NoReplace => f[act.dst] = 0)                                     \* amendment 058
       THEN /\ f' = [f EXCEPT ![act.dst] = f[act.src], ![act.src] = 0]
            /\ ever' = (ever \/ act.dst = "t")
            /\ act' = [act EXCEPT !.pc = act.ok]
            /\ obs' = Seen(IF act.el = "" THEN "" ELSE act.el \o act.eu, St)
       ELSE /\ act' = [act EXCEPT !.pc = act.fail, !.from = Left]
            /\ obs' = NoObs
            /\ UNCHANGED <<f, ever>>
    /\ UNCHANGED <<dir, info, cat, claim, rb, boot, touched, pu, bare, n>>

\* The end of an action: the journal row is closed and the claim released (K2).
End ==
    /\ act.pc = "end"
    /\ jr' = NoJournal /\ claim' = "free" /\ act' = Idle /\ boot' = FALSE
    /\ obs' = NoObs
    /\ UNCHANGED <<disk, row, rp, held, rb, ghost, n>>

--------------------------------------------------------------------------------
\* Delete (T:delete.go:223-302).  A trash id is minted once: one Delete per record.

DBegin ==
    /\ Quiet /\ row = "present" /\ St = "absent" /\ ~ever /\ f.o = 1
    /\ claim' = "delete" /\ jr' = [k |-> "trash", d |-> "", ph |-> "prepared"]
    /\ act' = [Idle EXCEPT !.k = "delete", !.pc = "mkdir", !.from = St]
    /\ obs' = NoObs
    /\ UNCHANGED <<disk, row, rp, held, rb, boot, ghost, n>>

DMkdir ==
    /\ act.pc = "mkdir"
    /\ dir' = TRUE /\ act' = [act EXCEPT !.pc = "stage"]
    /\ obs' = NoObs
    /\ UNCHANGED <<f, info, cat, claim, rb, boot, ghost, n>>

DInfo ==
    /\ act.pc = "stage" /\ info = "none"
    /\ info' = "v1"
    /\ obs' = Seen("F1", act.from)
    /\ UNCHANGED <<f, dir, cat, claim, act, rb, boot, ghost, n>>

DMove ==
    /\ act.pc = "stage"
    /\ info = "v1"                                                             \* G1 the sidecar is written before the move
    /\ act' = Move("delete", "o", "t", "dcommit", "cinfo", "F2", "F3")
    /\ obs' = NoObs
    /\ UNCHANGED <<disk, cat, claim, rb, boot, ghost, n>>

\* F4: the failed move's sidecar, then its directory.
DCInfo ==
    /\ act.pc = "cinfo"
    /\ info' = "none" /\ act' = [act EXCEPT !.pc = "cdir"]
    /\ obs' = NoObs
    /\ UNCHANGED <<f, dir, cat, claim, rb, boot, ghost, n>>

DCDir ==
    /\ act.pc = "cdir"
    /\ dir' = (dir /\ f.t # 0)                         \* Remove is not recursive (R:606-619)
    /\ act' = [act EXCEPT !.pc = "end"]
    /\ obs' = Seen("F4", act.from)
    /\ UNCHANGED <<f, info, cat, claim, rb, boot, ghost, n>>

DCommit ==
    /\ act.pc = "dcommit"
    /\ row' = "trashed" /\ jr' = NoJournal /\ claim' = "free" /\ act' = Idle
    /\ obs' = NoObs
    /\ UNCHANGED <<disk, rp, held, rb, boot, ghost, n>>

DCommitFail ==
    /\ act.pc = "dcommit" /\ n.fault < MaxFault
    /\ act' = [act EXCEPT !.pc = "rbchk"]
    /\ obs' = NoObs /\ Count("fault")
    /\ UNCHANGED <<disk, cat, claim, rb, boot, ghost>>

\* rollbackTrash (T:delete.go:266-291): is the file in the trash; move it back; remove the record.
DRbChk ==
    /\ act.pc = "rbchk"
    /\ IF f.t = 0
       THEN act' = [act EXCEPT !.pc = "end"] /\ obs' = Seen("F5a", St)
       ELSE act' = Move("delete", "t", "o", "rbinfo", "kept", "", "") /\ obs' = NoObs
    /\ UNCHANGED <<disk, cat, claim, rb, boot, ghost, n>>

DRbInfo ==
    /\ act.pc = "rbinfo"
    /\ info' = "none" /\ act' = [act EXCEPT !.pc = "rbdir"]
    /\ obs' = NoObs
    /\ UNCHANGED <<f, dir, cat, claim, rb, boot, ghost, n>>

DRbDir ==
    /\ act.pc = "rbdir"
    /\ dir' = (dir /\ f.t # 0) /\ act' = [act EXCEPT !.pc = "end"]
    /\ obs' = Seen("F5a", act.from)
    /\ UNCHANGED <<f, info, cat, claim, rb, boot, ghost, n>>

\* F5b: the original path is taken again; the file stays and its row is committed trashed
\* (with the journal's end in one transaction: amendment 042).
DKept ==
    /\ act.pc = "kept"
    /\ row' = "trashed" /\ jr' = NoJournal /\ claim' = "free" /\ act' = Idle
    /\ obs' = Seen("F5b", act.from)
    /\ UNCHANGED <<disk, rp, held, rb, boot, ghost, n>>

--------------------------------------------------------------------------------
\* Restore (T:restore.go:229-316).

SBegin ==
    /\ Quiet /\ row = "trashed"
    /\ St \in {"in_trash", "bare"}                                             \* G7 F6 is refused in every other state
    /\ f.o = 0 \/ f.r = 0
    /\ LET d == IF f.o = 0 THEN "o" ELSE "r"                                   \* the first free name
       IN /\ jr' = [k |-> "restore", d |-> d, ph |-> "prepared"]
          /\ act' = Move("restore", "t", d, "scommit", "end", "F6", "F7")
    /\ claim' = "restore" /\ obs' = NoObs
    /\ UNCHANGED <<disk, row, rp, held, rb, boot, ghost, n>>

SCommit ==
    /\ act.pc = "scommit"
    /\ row' = "restored" /\ rp' = jr.d /\ held' = FALSE
    /\ jr' = [jr EXCEPT !.ph = "committed"]
    /\ act' = [act EXCEPT !.pc = "sinfo", !.from = St]
    /\ obs' = NoObs
    /\ UNCHANGED <<disk, claim, rb, boot, ghost, n>>

\* rollbackRestore (T:restore.go:257-275): the file goes back into the trash.
SCommitFail ==
    /\ act.pc = "scommit" /\ n.fault < MaxFault
    /\ IF f.t # 0
       THEN act' = [act EXCEPT !.pc = "end"]
       ELSE act' = Move("restore", jr.d, "t", "end", "end", "F2", "F3")
    /\ obs' = NoObs /\ Count("fault")
    /\ UNCHANGED <<disk, cat, claim, rb, boot, ghost>>

\* F8 removeTrashRecord: the sidecar, then the directory.
SInfo ==
    /\ act.pc = "sinfo"
    /\ IF f.t = 0                                                              \* G4 only when the trash path holds no file
       THEN info' = "none" /\ act' = [act EXCEPT !.pc = "sdir"]
       ELSE info' = info /\ act' = [act EXCEPT !.pc = "end"]
    /\ obs' = NoObs
    /\ UNCHANGED <<f, dir, cat, claim, rb, boot, ghost, n>>

SDir ==
    /\ act.pc = "sdir"
    /\ dir' = (dir /\ f.t # 0) /\ act' = [act EXCEPT !.pc = "end"]
    /\ obs' = Seen(IF act.k = "recover" THEN "F10" ELSE "F8", act.from)
    /\ UNCHANGED <<f, info, cat, claim, rb, boot, ghost, n>>

--------------------------------------------------------------------------------
\* Purge (T:purge.go:229-253): file, directory, sidecar; then the row.

PBegin ==
    /\ Quiet /\ row = "trashed"
    /\ claim' = "purge" /\ act' = [Idle EXCEPT !.k = "purge", !.pc = "pfile", !.from = St]
    /\ obs' = NoObs
    /\ UNCHANGED <<disk, cat, rb, boot, ghost, n>>

PFile ==
    /\ act.pc = "pfile"
    /\ f' = [f EXCEPT !.t = 0] /\ pu' = TRUE
    /\ act' = [act EXCEPT !.pc = "pdir"]
    /\ obs' = NoObs
    /\ UNCHANGED <<dir, info, cat, claim, rb, boot, ever, touched, bare, n>>

PDir ==
    /\ act.pc = "pdir"
    /\ dir' = (dir /\ f.t # 0) /\ act' = [act EXCEPT !.pc = "pinfo"]
    /\ obs' = NoObs
    /\ UNCHANGED <<f, info, cat, claim, rb, boot, ghost, n>>

PInfo ==
    /\ act.pc \in {"pinfo"}                                                    \* G5 the sidecar goes after the file
    /\ info' = "none" /\ act' = [act EXCEPT !.pc = "pcommit"]
    /\ obs' = Seen("F9", act.from)
    /\ UNCHANGED <<f, dir, cat, claim, rb, boot, ghost, n>>

PCommit ==
    /\ act.pc = "pcommit"
    /\ row' = "purged" /\ claim' = "free" /\ act' = Idle
    /\ obs' = NoObs
    /\ UNCHANGED <<disk, rp, held, jr, rb, boot, ghost, n>>

--------------------------------------------------------------------------------
\* Recovery at startup (T:recover.go:111-278), with the rules of amendments 016 and 050.

RNone ==
    /\ boot /\ act = Idle /\ jr = NoJournal
    /\ boot' = FALSE /\ obs' = NoObs
    /\ UNCHANGED <<disk, cat, claim, act, rb, ghost, n>>

RBegin ==
    /\ boot /\ act = Idle /\ jr # NoJournal
    /\ claim' = "recover"
    /\ act' = [Idle EXCEPT !.k = "recover", !.pc = "locate", !.from = St]
    /\ obs' = NoObs
    /\ UNCHANGED <<disk, cat, rb, boot, ghost, n>>

\* locate: did the move happen.
RLocate ==
    /\ act.pc = "locate"
    /\ IF jr.k = "trash"
       THEN IF f.t = 0 THEN act' = [act EXCEPT !.pc = "sinfo"] /\ obs' = NoObs
            ELSE IF f.o # 0 /\ f.o = f.t                                        \* G3 the same file under both names
                 THEN act' = [act EXCEPT !.pc = "dedupe"] /\ obs' = NoObs
                 ELSE act' = [act EXCEPT !.pc = "rcommit"] /\ obs' = NoObs
       ELSE IF jr.ph = "committed" THEN act' = [act EXCEPT !.pc = "sinfo"] /\ obs' = NoObs
            ELSE IF f.t = 0 THEN act' = [act EXCEPT !.pc = "rcommit"] /\ obs' = NoObs
            ELSE IF f[jr.d] = f.t THEN act' = [act EXCEPT !.pc = "dedupe"] /\ obs' = NoObs
            ELSE /\ act' = [act EXCEPT !.pc = "sinfo"]                          \* not moved: F8 is asked and refuses (G4; amendment 050)
                 /\ obs' = Seen("F10", act.from)
    /\ UNCHANGED <<disk, cat, claim, rb, boot, ghost, n>>

\* F11: the destination's name is kept, the source's dropped.
RDedupe ==
    /\ act.pc = "dedupe"
    /\ f' = [f EXCEPT ![IF jr.k = "trash" THEN "o" ELSE "t"] = 0]
    /\ act' = [act EXCEPT !.pc = "rcommit"]
    /\ obs' = Seen("F11", St)
    /\ UNCHANGED <<dir, info, cat, claim, rb, boot, ghost, n>>

RCommit ==
    /\ act.pc = "rcommit"
    /\ IF jr.k = "trash"
       THEN /\ row' = "trashed" /\ jr' = NoJournal /\ claim' = "free" /\ act' = Idle /\ boot' = FALSE
            /\ obs' = Seen("F10", act.from)
            /\ UNCHANGED <<rp, held>>
       ELSE /\ row' = "restored" /\ rp' = jr.d /\ held' = FALSE
            /\ jr' = [jr EXCEPT !.ph = "committed"]
            /\ act' = [act EXCEPT !.pc = "sinfo"]
            /\ obs' = NoObs
            /\ UNCHANGED <<claim, boot>>
    /\ UNCHANGED <<disk, rb, ghost, n>>

--------------------------------------------------------------------------------
\* Trash rebuild (T:rebuild.go:42-152), with the claim of amendment 018.

BCheck ==
    /\ ~boot /\ rb = "idle" /\ n.rebuild < MaxRebuild
    /\ jr = NoJournal                                  \* never while a trash or restore journal is open
    /\ rb' = "checked" /\ obs' = NoObs /\ Count("rebuild")
    /\ UNCHANGED <<disk, cat, claim, act, boot, ghost>>

BRead ==
    /\ rb = "checked"
    /\ IF /\ info = "v1" /\ claim = "free"
          /\ f.t # 0                                                           \* G8 a sidecar whose file is gone is ignored
       THEN rb' = "read" /\ claim' = "rebuild"
       ELSE rb' = "idle" /\ claim' = claim
    /\ obs' = Seen("F12", St)
    /\ UNCHANGED <<disk, cat, act, boot, ghost, n>>

BAdopt ==
    /\ rb = "read"
    /\ IF row = "unknown"
       THEN row' = "trashed" /\ held' = TRUE /\ bare' = (bare \/ (f.t = 0 /\ ~touched))
       ELSE UNCHANGED <<row, held, bare>>
    /\ rb' = "idle" /\ claim' = "free" /\ obs' = NoObs
    /\ UNCHANGED <<disk, rp, jr, act, boot, ever, touched, pu, n>>

--------------------------------------------------------------------------------
\* The world.

UserPut ==
    /\ n.user < MaxUser
    /\ \E p \in {"o", "r"} : f[p] = 0 /\ f' = [f EXCEPT ![p] = 2]
    /\ obs' = NoObs /\ Count("user")
    /\ UNCHANGED <<dir, info, cat, claim, act, rb, boot, ghost>>

\* F13: the user removes the trashed file, or the sidecar.
UserTrash ==
    /\ n.f13 < MaxF13 /\ act = Idle                   \* not between two statements of one action
    /\ \/ f.t # 0 /\ f' = [f EXCEPT !.t = 0] /\ info' = info
       \/ info # "none" /\ info' = "none" /\ f' = f
    /\ touched' = TRUE /\ obs' = Seen("F13", St) /\ Count("f13")
    /\ UNCHANGED <<dir, cat, claim, act, rb, boot, ever, pu, bare>>

\* F14, K4.
Crash ==
    /\ (~boot \/ act # Idle) /\ n.crash < MaxCrash
    /\ act' = Idle /\ claim' = "free" /\ rb' = "idle" /\ boot' = TRUE
    /\ obs' = Seen("F14", St) /\ Count("crash")
    /\ UNCHANGED <<disk, cat, ghost>>

\* The process starts on a catalog that never saw the Delete: restored from a backup, or new.
LoseCatalog ==
    /\ boot /\ act = Idle /\ n.loss < MaxLoss /\ row # "unknown" /\ St # "absent"
    /\ row' = "unknown" /\ held' = FALSE /\ jr' = NoJournal
    /\ obs' = NoObs /\ Count("loss")
    /\ UNCHANGED <<disk, rp, claim, act, rb, boot, ghost>>

Next ==
    \/ MLink \/ MUnlink \/ MUnlinkFail \/ MCheck \/ MRename \/ End
    \/ DBegin \/ DMkdir \/ DInfo \/ DMove \/ DCInfo \/ DCDir \/ DCommit \/ DCommitFail \/ DRbChk \/ DRbInfo \/ DRbDir \/ DKept
    \/ SBegin \/ SCommit \/ SCommitFail \/ SInfo \/ SDir
    \/ PBegin \/ PFile \/ PDir \/ PInfo \/ PCommit
    \/ RNone \/ RBegin \/ RLocate \/ RDedupe \/ RCommit
    \/ BCheck \/ BRead \/ BAdopt
    \/ UserPut \/ UserTrash \/ Crash \/ LoseCatalog

Spec == Init /\ [][Next]_vars

--------------------------------------------------------------------------------
\* Checks.

TypeOK ==
    /\ f \in [{"t", "o", "r"} -> 0..2] /\ dir \in BOOLEAN /\ info \in {"none", "v1"}
    /\ row \in {"present", "trashed", "restored", "purged", "unknown"} /\ rp \in {"o", "r"}
    /\ held \in BOOLEAN /\ boot \in BOOLEAN
    /\ jr.k \in {"none", "trash", "restore"}
    /\ claim \in {"free", "delete", "restore", "purge", "recover", "rebuild"}
    /\ act.k \in {"none", "delete", "restore", "purge", "recover"}
    /\ rb \in {"idle", "checked", "read"}

\* Every event that was taken ended in a state its cell names.
Conformance == obs.e # "none" => St \in Cell(obs.from, obs.e)

\* INV-31: a file the server put in the trash has its sidecar; only the user's hand parts them.
HasSidecar == St = "bare" => touched

\* INV-26, INV-28, INV-35: the server never removes or replaces a file the user put at a media path.
UserFileStays == [][\A p \in {"o", "r"} : f[p] = 2 => f'[p] = 2]_vars

\* INV-27, INV-29: the Asset's file is under some name until a purge takes it (or the user does).
NeverLost == (~pu /\ ~touched) => \E p \in {"t", "o", "r"} : f[p] = 1

\* A row and its file agree once nothing works on the record.
RowHasFile ==
    (Quiet /\ rb = "idle" /\ ~touched) =>
        /\ row = "present" => f.o = 1 /\ f.t = 0
        /\ row = "restored" => f[rp] = 1 /\ f.t = 0
        /\ (row = "trashed" /\ ~pu) => f.t = 1
        /\ (row = "trashed" /\ ~pu /\ ~held) => St = "in_trash"

\* No directory or sidecar outlives its action without a trashed row.
NoLitter ==
    (Quiet /\ rb = "idle" /\ ~touched /\ row \in {"present", "restored", "purged"}) => St = "absent"

\* INV-31: a rebuild adopts only a record whose file is in the trash.
AdoptedHasFile == ~bare
================================================================================
