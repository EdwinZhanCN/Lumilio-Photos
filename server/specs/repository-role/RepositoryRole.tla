---------------------------- MODULE RepositoryRole ----------------------------
\* The machine `repository-role` (migration/design/machines/repository-role.md):
\* `repositories.role` of every Repository row, with the two setup commands
\* that race for the one `primary` slot, the registrations of a regular
\* Repository, the detach, and startup recovery of the create and adopt
\* journals.  One action is one View, one lease acquisition, one filesystem
\* step, one write transaction or one crash point.
\*
\* Beside the role the model has what its writers read and what the state
\* `primary` is defined by ("the setup repository at <default>/primary"):
\* the tree at that one path (`ptree`), the journal of each setup command,
\* the lifecycle lease.
EXTENDS Integers, FiniteSets

CONSTANTS
    Amend096,   \* TRUE: create-primary and adopt-primary hold one exclusive lease of the primary target (amendment 096)
    Cell097,    \* TRUE: recovery takes the outcome `-> primary` of the cell (none) x crash-restart as written (amendment 097)
    MarkerReplace, \* TRUE: a create writes its marker with the old plain write, which replaces one that is there (legacy: repocfg/repo_config.go:172)
    Creators,   \* create-primary requests; a creator's number is also the fresh Repository id it makes
    Adopters,   \* adopt-primary requests
    Regulars,   \* registrations of a regular Repository (create-regular, open-existing(regular), register-copy); number = id
    OpensP,     \* open-existing(primary) requests; number = the id of the tree they name
    Start,      \* "absent": nothing at <default>/primary;  "leftover": a compatible unregistered tree is there
    MaxCrash,   \* crashes
    MaxEnv,     \* times a user restores a leftover tree at the path while the server is down
    MaxDet      \* detach requests

ABSENT == 0        \* <default>/primary does not exist
EMPTY  == -1       \* it is an empty directory
LId    == 9        \* the identity in the marker of the leftover tree

Cmds == Creators \cup Adopters                      \* the journaled setup commands
All  == Cmds \cup Regulars \cup OpensP
Ids  == Creators \cup Regulars \cup OpensP \cup {LId}

SetupEvents   == {"create-primary", "adopt-primary"}
RegularEvents == {"create-regular", "open-existing(regular)", "register-copy"}

VARIABLES
    role,      \* [Ids -> none | primary | regular | deleted]: repositories.role, or no row
    via,       \* the event that inserted the row (history; for INV-01)
    ptree,     \* the tree at <default>/primary: ABSENT, EMPTY, or the id in its marker
    jst,       \* journal of a setup command: none | running | stuck | completed | rolled_back
    jtid,      \* its target id
    jcreated,  \* its rollback data: TargetCreated
    pc,        \* where each request stands (memory)
    seen,      \* the id an adopter read in the marker (memory)
    ulease,    \* lifecycle lease of a Repository id: the holder or 0 (memory)
    slot,      \* lifecycle lease of the primary target: the holder or 0 (memory; used with Amend096)
    phase,     \* up | down | boot
    rec,       \* the journal whose undo recovery has done and whose terminal write is still to come, or 0
    crashes, envs, dets,
    ev         \* the event of the last step (history; for Conformance)

vars == <<role, via, ptree, jst, jtid, jcreated, pc, seen, ulease, slot, phase, rec, crashes, envs, dets, ev>>

HasPrimary == \E r \in Ids : role[r] = "primary"

TypeOK ==
    /\ role \in [Ids -> {"none", "primary", "regular", "deleted"}]
    /\ ptree \in {ABSENT, EMPTY} \cup Ids
    /\ jst \in [Cmds -> {"none", "running", "stuck", "completed", "rolled_back"}]
    /\ jtid \in [Cmds -> Ids \cup {0}]
    /\ jcreated \in [Cmds -> BOOLEAN]
    /\ seen \in [Adopters -> Ids \cup {0}]
    /\ ulease \in [Ids -> Cmds \cup {0}]
    /\ slot \in Cmds \cup {0}
    /\ phase \in {"up", "down", "boot"}
    /\ rec \in Cmds \cup {0}

Init ==
    /\ role = [r \in Ids |-> "none"]
    /\ via = [r \in Ids |-> "none"]
    /\ ptree = IF Start = "leftover" THEN LId ELSE ABSENT
    /\ jst = [c \in Cmds |-> "none"]
    /\ jtid = [c \in Cmds |-> 0]
    /\ jcreated = [c \in Cmds |-> FALSE]
    /\ pc = [c \in All |-> "idle"]
    /\ seen = [a \in Adopters |-> 0]
    /\ ulease = [r \in Ids |-> 0]
    /\ slot = 0
    /\ phase = "up"
    /\ rec = 0
    /\ crashes = 0 /\ envs = 0 /\ dets = 0
    /\ ev = "init"

Go(c, to) == pc' = [pc EXCEPT ![c] = to]
Mem == <<seen, ulease, slot>>
Disk == <<ptree>>
Jrn == <<jst, jtid, jcreated>>
Cat == <<role, via>>
Env == <<phase, rec, crashes, envs, dets>>

\* The undo of a create: the directory it made is removed whole; in a
\* directory it found empty only what it wrote is removed (legacy:
\* repo_manager.go:801-818).
Cleaned(c) == IF jcreated[c] THEN ABSENT ELSE IF ptree = ABSENT THEN ABSENT ELSE EMPTY

--------------------------------------------------------------------------------
\* create-primary (legacy: repo_provisioning.go:113-216, repo_manager.go:640-735)

CStart(c) ==
    /\ phase = "up" /\ pc[c] = "idle"
    /\ Go(c, "lease") /\ ev' = "request"
    /\ UNCHANGED <<Cat, Disk, Jrn, Mem, Env>>

\* DESIGN 6.6 resource 2: the Location shared, then the Repository by id.
\* The id of a create is fresh, so as written this lease is never contended.
CLease(c) ==
    /\ phase = "up" /\ pc[c] = "lease"
    /\ ulease[c] = 0
    /\ (Amend096 => slot = 0)                                                  \* L1 the primary target has one exclusive lease (amendment 096)
    /\ ulease' = [ulease EXCEPT ![c] = c]
    /\ slot' = IF Amend096 THEN c ELSE slot
    /\ Go(c, "admit") /\ ev' = "lease"
    /\ UNCHANGED <<Cat, Disk, Jrn, seen, Env>>

\* The budget `Lease` ends: repository/busy.
CBusy(c) ==
    /\ phase = "up" /\ pc[c] = "lease"
    /\ ~(ulease[c] = 0 /\ (Amend096 => slot = 0))
    /\ Go(c, "done") /\ ev' = "busy"
    /\ UNCHANGED <<Cat, Disk, Jrn, Mem, Env>>

\* The precondition, a View under the lease (specs/lifecycle-operation G9).
CAdmit(c) ==
    /\ phase = "up" /\ pc[c] = "admit"
    /\ Go(c, IF HasPrimary THEN "release" ELSE "journal")
    /\ ev' = "admit"
    /\ UNCHANGED <<Cat, Disk, Jrn, Mem, Env>>

CJournal(c) ==
    /\ phase = "up" /\ pc[c] = "journal"
    /\ jst' = [jst EXCEPT ![c] = "running"]
    /\ jtid' = [jtid EXCEPT ![c] = c]
    /\ Go(c, "prep") /\ ev' = "journal"
    /\ UNCHANGED <<Cat, Disk, jcreated, Mem, Env>>

\* The target: made when absent, taken when empty, refused otherwise
\* (repo_manager.go:755-775).  TargetCreated goes to the journal's rollback data.
CPrep(c) ==
    /\ phase = "up" /\ pc[c] = "prep"
    /\ IF ptree \in {ABSENT, EMPTY}                                            \* P1 setup never initializes over files (ErrRepositoryTargetNotEmpty)
       THEN /\ jcreated' = [jcreated EXCEPT ![c] = (ptree = ABSENT)]
            /\ ptree' = IF ptree = ABSENT THEN EMPTY ELSE ptree
            /\ Go(c, "marker")
       ELSE /\ Go(c, "fail")
            /\ UNCHANGED <<ptree, jcreated>>
    /\ ev' = "prepare"
    /\ UNCHANGED <<Cat, jst, jtid, Mem, Env>>

\* Layout and marker.  With MarkerReplace = FALSE the marker is created, never
\* replaced: a directory that is gone or carries a marker fails the step and
\* the command undoes.  With TRUE only a directory that is gone fails it.
CMarker(c) ==
    /\ phase = "up" /\ pc[c] = "marker"
    /\ IF ptree = EMPTY \/ (MarkerReplace /\ ptree # ABSENT)
       THEN ptree' = c /\ Go(c, "insert")
       ELSE UNCHANGED ptree /\ Go(c, "undo")
    /\ ev' = "marker"
    /\ UNCHANGED <<Cat, Jrn, Mem, Env>>

\* The write transaction: load, decide, apply (DESIGN 6.2).
CInsert(c) ==
    /\ phase = "up" /\ pc[c] = "insert"
    /\ IF /\ ~HasPrimary                                                       \* G1 primary x create-primary: refused(ErrPrimaryRepositoryExists)
          /\ role[c] = "none"
       THEN /\ role' = [role EXCEPT ![c] = "primary"]
            /\ via' = [via EXCEPT ![c] = "create-primary"]
            /\ Go(c, "complete")
       ELSE /\ Go(c, "undo")
            /\ UNCHANGED Cat
    /\ ev' = "create-primary"
    /\ UNCHANGED <<Disk, Jrn, Mem, Env>>

\* The transaction fails or is withdrawn (DESIGN 6.1).
CFault(c) ==
    /\ phase = "up" /\ pc[c] = "insert"
    /\ Go(c, "undo") /\ ev' = "fault"
    /\ UNCHANGED <<Cat, Disk, Jrn, Mem, Env>>

CUndo(c) ==
    /\ phase = "up" /\ pc[c] = "undo"
    /\ ptree' = Cleaned(c)
    /\ Go(c, "fail") /\ ev' = "undo"
    /\ UNCHANGED <<Cat, Jrn, Mem, Env>>

SFail(c) ==
    /\ phase = "up" /\ pc[c] = "fail"
    /\ jst' = [jst EXCEPT ![c] = "rolled_back"]
    /\ Go(c, "release") /\ ev' = "journal"
    /\ UNCHANGED <<Cat, Disk, jtid, jcreated, Mem, Env>>

SComplete(c) ==
    /\ phase = "up" /\ pc[c] = "complete"
    /\ jst' = [jst EXCEPT ![c] = "completed"]
    /\ Go(c, "release") /\ ev' = "journal"
    /\ UNCHANGED <<Cat, Disk, jtid, jcreated, Mem, Env>>

SRelease(c) ==
    /\ phase = "up" /\ pc[c] = "release"
    /\ ulease' = [r \in Ids |-> IF ulease[r] = c THEN 0 ELSE ulease[r]]
    /\ slot' = IF slot = c THEN 0 ELSE slot
    /\ Go(c, "done") /\ ev' = "release"
    /\ UNCHANGED <<Cat, Disk, Jrn, seen, Env>>

--------------------------------------------------------------------------------
\* adopt-primary (legacy: setup_primary.go:272-440)

AStart(a) ==
    /\ phase = "up" /\ pc[a] = "idle"
    /\ Go(a, "view") /\ ev' = "request"
    /\ UNCHANGED <<Cat, Disk, Jrn, Mem, Env>>

\* The assessment (setup-primary-state): a marker whose id is not registered.
AView(a) ==
    /\ phase = "up" /\ pc[a] = "view"
    /\ IF ptree \in Ids /\ role[ptree] = "none"
       THEN seen' = [seen EXCEPT ![a] = ptree] /\ Go(a, "lease")
       ELSE UNCHANGED seen /\ Go(a, "done")
    /\ ev' = "assess"
    /\ UNCHANGED <<Cat, Disk, Jrn, ulease, slot, Env>>

ALease(a) ==
    /\ phase = "up" /\ pc[a] = "lease"
    /\ ulease[seen[a]] = 0
    /\ (Amend096 => slot = 0)
    /\ ulease' = [ulease EXCEPT ![seen[a]] = a]
    /\ slot' = IF Amend096 THEN a ELSE slot
    /\ Go(a, "admit") /\ ev' = "lease"
    /\ UNCHANGED <<Cat, Disk, Jrn, seen, Env>>

ABusy(a) ==
    /\ phase = "up" /\ pc[a] = "lease"
    /\ ~(ulease[seen[a]] = 0 /\ (Amend096 => slot = 0))
    /\ Go(a, "done") /\ ev' = "busy"
    /\ UNCHANGED <<Cat, Disk, Jrn, Mem, Env>>

\* The assessment again, under the lease.
AAdmit(a) ==
    /\ phase = "up" /\ pc[a] = "admit"
    /\ Go(a, IF ptree = seen[a] /\ role[seen[a]] = "none" /\ ~HasPrimary THEN "journal" ELSE "release")
    /\ ev' = "admit"
    /\ UNCHANGED <<Cat, Disk, Jrn, Mem, Env>>

\* The journal; the layout repair that follows writes no marker and is not a step here.
AJournal(a) ==
    /\ phase = "up" /\ pc[a] = "journal"
    /\ jst' = [jst EXCEPT ![a] = "running"]
    /\ jtid' = [jtid EXCEPT ![a] = seen[a]]
    /\ Go(a, "insert") /\ ev' = "journal"
    /\ UNCHANGED <<Cat, Disk, jcreated, Mem, Env>>

AInsert(a) ==
    /\ phase = "up" /\ pc[a] = "insert"
    /\ IF /\ ~HasPrimary                                                       \* G2 primary x adopt-primary: refused(ErrPrimaryRepositoryExists)
          /\ role[seen[a]] = "none"
       THEN /\ role' = [role EXCEPT ![seen[a]] = "primary"]
            /\ via' = [via EXCEPT ![seen[a]] = "adopt-primary"]
            /\ Go(a, "complete")
       ELSE /\ Go(a, "fail")
            /\ UNCHANGED Cat
    /\ ev' = "adopt-primary"
    /\ UNCHANGED <<Disk, Jrn, Mem, Env>>

AFault(a) ==
    /\ phase = "up" /\ pc[a] = "insert"
    /\ Go(a, "fail") /\ ev' = "fault"
    /\ UNCHANGED <<Cat, Disk, Jrn, Mem, Env>>

--------------------------------------------------------------------------------
\* The registrations of a regular Repository, each its one transaction on the role.

GInsert(g, kind) ==
    /\ phase = "up" /\ pc[g] = "idle"
    /\ IF /\ role[g] = "none"
          /\ (kind = "create-regular" => HasPrimary)                           \* G3 (none) x create-regular: refused(ErrPrimaryRepositoryRequired)
          /\ (kind # "create-regular" => HasPrimary)                           \* G4 E220: (none) x open-existing(regular), x register-copy: refused(ErrPrimaryRepositoryRequired)
       THEN /\ role' = [role EXCEPT ![g] = "regular"]
            /\ via' = [via EXCEPT ![g] = kind]
       ELSE UNCHANGED Cat
    /\ Go(g, "done") /\ ev' = kind
    /\ UNCHANGED <<Disk, Jrn, Mem, Env>>

\* open-existing(primary): the open path never registers a primary.
OpenPrimary(o) ==
    /\ phase = "up" /\ pc[o] = "idle"
    /\ IF TRUE                                                                 \* G5 x open-existing(primary): refused(ErrPathNotAllowed)
       THEN UNCHANGED Cat
       ELSE IF ~HasPrimary /\ role[o] = "none"
            THEN /\ role' = [role EXCEPT ![o] = "primary"]
                 /\ via' = [via EXCEPT ![o] = "open-existing(primary)"]
            ELSE UNCHANGED Cat
    /\ Go(o, "done") /\ ev' = "open-existing(primary)"
    /\ UNCHANGED <<Disk, Jrn, Mem, Env>>

\* detach: the delete matches no primary row (E222).
Detach(r) ==
    /\ phase = "up" /\ dets < MaxDet
    /\ dets' = dets + 1
    /\ IF role[r] = "regular"                                                  \* G6 primary x detach: refused(primary_protected); E222
       THEN role' = [role EXCEPT ![r] = "deleted"]
       ELSE UNCHANGED role
    /\ ev' = "detach"
    /\ UNCHANGED <<via, Disk, Jrn, pc, Mem, phase, rec, crashes, envs>>

--------------------------------------------------------------------------------
\* crash-restart

Crash ==
    /\ phase \in {"up", "boot"} /\ crashes < MaxCrash
    /\ crashes' = crashes + 1
    /\ phase' = "down" /\ rec' = 0
    /\ pc' = [c \in All |-> IF pc[c] = "idle" THEN "idle" ELSE "done"]
    /\ seen' = [a \in Adopters |-> 0]
    /\ ulease' = [r \in Ids |-> 0]
    /\ slot' = 0
    /\ ev' = "crash"
    /\ UNCHANGED <<Cat, Disk, Jrn, envs, dets>>

\* While the server is down a user restores an old primary tree at the path.
EnvRestore ==
    /\ phase = "down" /\ envs < MaxEnv
    /\ ptree \in {ABSENT, EMPTY} /\ role[LId] = "none"
    /\ ptree' = LId /\ envs' = envs + 1
    /\ ev' = "external fs change"
    /\ UNCHANGED <<Cat, Jrn, pc, Mem, phase, rec, crashes, dets>>

BootStart ==
    /\ phase = "down"
    /\ phase' = "boot" /\ ev' = "boot"
    /\ UNCHANGED <<Cat, Disk, Jrn, pc, Mem, rec, crashes, envs, dets>>

\* DESIGN 8.2 step 4, a create journal, by the decision table of
\* lifecycle-operation (legacy: lifecycle_operation.go:973-1013).
RecCreate(c) ==
    /\ phase = "boot" /\ rec = 0 /\ jst[c] = "running"
    /\ ev' = "crash-restart"
    /\ IF role[c] # "none"                                                     \* R1 recovery decides from the row: a registered target is not undone
       THEN /\ jst' = [jst EXCEPT ![c] = IF ptree = c THEN "completed" ELSE "stuck"]
            /\ UNCHANGED <<Cat, Disk, rec>>
       ELSE IF Cell097 /\ ptree = c
       THEN /\ role' = [role EXCEPT ![c] = "primary"]                          \* the cell as written: (none) x crash-restart -> primary
            /\ via' = [via EXCEPT ![c] = "crash-restart"]
            /\ jst' = [jst EXCEPT ![c] = "completed"]
            /\ UNCHANGED <<Disk, rec>>
       ELSE IF ptree \in Ids \ {c}                                             \* R2 a target that now carries another identity is not cleaned (ErrLifecycleRecoveryRequired)
       THEN /\ jst' = [jst EXCEPT ![c] = "stuck"]
            /\ UNCHANGED <<Cat, Disk, rec>>
       ELSE /\ ptree' = Cleaned(c)
            /\ rec' = c
            /\ UNCHANGED <<Cat, jst>>
    /\ UNCHANGED <<jtid, jcreated, pc, Mem, phase, crashes, envs, dets>>

\* The terminal write after the undo.
RecWrite ==
    /\ phase = "boot" /\ rec # 0
    /\ jst' = [jst EXCEPT ![rec] = "rolled_back"]
    /\ rec' = 0 /\ ev' = "crash-restart"
    /\ UNCHANGED <<Cat, Disk, jtid, jcreated, pc, Mem, phase, crashes, envs, dets>>

\* An adopt journal (legacy: setup_primary.go:508-556): the rollback is of the layout only.
RecAdopt(a) ==
    /\ phase = "boot" /\ rec = 0 /\ jst[a] = "running"
    /\ jst' = [jst EXCEPT ![a] =
                 IF role[jtid[a]] = "none" THEN (IF ptree = jtid[a] THEN "rolled_back" ELSE "stuck")
                 ELSE IF ptree = jtid[a] THEN "completed" ELSE "stuck"]
    /\ ev' = "crash-restart"
    /\ UNCHANGED <<Cat, Disk, jtid, jcreated, pc, Mem, Env>>

\* Startup goes on (degraded when a journal is stuck: it stays `running` in the catalog).
BootDone ==
    /\ phase = "boot" /\ rec = 0
    /\ \A c \in Cmds : jst[c] # "running"
    /\ phase' = "up" /\ ev' = "boot"
    /\ UNCHANGED <<Cat, Disk, Jrn, pc, Mem, rec, crashes, envs, dets>>

--------------------------------------------------------------------------------
Next ==
    \/ \E c \in Creators : CStart(c) \/ CLease(c) \/ CBusy(c) \/ CAdmit(c) \/ CJournal(c) \/ CPrep(c)
                           \/ CMarker(c) \/ CInsert(c) \/ CFault(c) \/ CUndo(c)
    \/ \E a \in Adopters : AStart(a) \/ AView(a) \/ ALease(a) \/ ABusy(a) \/ AAdmit(a) \/ AJournal(a)
                           \/ AInsert(a) \/ AFault(a)
    \/ \E c \in Cmds : SFail(c) \/ SComplete(c) \/ SRelease(c)
    \/ \E g \in Regulars, k \in RegularEvents : GInsert(g, k)
    \/ \E o \in OpensP : OpenPrimary(o)
    \/ \E r \in Ids : Detach(r)
    \/ Crash \/ EnvRestore \/ BootStart \/ BootDone \/ RecWrite
    \/ \E c \in Creators : RecCreate(c)
    \/ \E a \in Adopters : RecAdopt(a)

Spec == Init /\ [][Next]_vars

--------------------------------------------------------------------------------
\* At most one primary (repositories_one_primary_idx).
OnePrimary == Cardinality({r \in Ids : role[r] = "primary"}) <= 1

\* A regular Repository exists only beside a primary.
RegularNeedsPrimary == (\E r \in Ids : role[r] = "regular") => HasPrimary

\* INV-01: a primary row is made by one of the two setup writes.
PrimaryOnlyBySetup == \A r \in Ids : role[r] = "primary" => via[r] \in SetupEvents

\* The state `primary` is "the setup repository at <default>/primary": the
\* tree at that path carries the row's identity.
PrimaryHasTree == \A r \in Ids : role[r] = "primary" => ptree = r

\* A leased step has its lease.
LeaseHeld == \A c \in Creators : pc[c] \in {"admit", "journal", "prep", "marker", "insert", "undo", "fail", "complete"} => ulease[c] = c

\* The table, cell by cell: a role changes only as a cell says.
Conformance == [][\A r \in Ids : role'[r] # role[r] =>
    \/ role[r] = "none" /\ role'[r] = "primary" /\ ~HasPrimary /\ ev' \in SetupEvents
    \/ role[r] = "none" /\ role'[r] = "primary" /\ ~HasPrimary /\ Cell097 /\ ev' = "crash-restart"
    \/ role[r] = "none" /\ role'[r] = "regular" /\ HasPrimary /\ ev' \in RegularEvents
    \/ role[r] = "regular" /\ role'[r] = "deleted" /\ ev' = "detach"]_vars

\* primary x every event: -> primary or refused (E221, E222).
PrimaryStays == [][\A r \in Ids : role[r] = "primary" => role'[r] = "primary"]_vars

\* INV-01, DESIGN 14: startup creates no Repository.
StartupInsertsNothing == [][(phase # "up") => (role' = role)]_vars

\* INV-03: a leftover tree at the path is never written over or removed.
LeftoverKept == [][ptree = LId => (ptree' = LId)]_vars
================================================================================
