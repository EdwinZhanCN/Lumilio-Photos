------------------------- MODULE StorageLocationStatus -------------------------
(* The machine `storage-location-status` (migration/design/machines/
   storage-location-status.md): `storage_locations.status` of one Storage
   Location, with the statements of its five writers: the registration upsert,
   the storage reconciler, a Storage Location reconnect, startup recovery, the
   delete.  One action is one View, one disk observation, one write
   transaction (DESIGN 6.1, 6.2), one lease call (DESIGN 6.6 #2) or one crash
   point.  S: = legacy server/internal/storage/storage_locations.go,
   L: = legacy server/internal/storage/lifecycle_operation.go. *)
EXTENDS Naturals, FiniteSets

CONSTANTS
    Amend076,    \* TRUE: the reconciler reads the row and the disk again under the lease (amendment 076)
    Amend077,    \* TRUE: the reconciler loop releases a maintenance status no command owns (amendment 077)
    Cmds,        \* the reconnect requests (strings), each with its own request id and journal
    DiskVals,    \* what a path can be: a subset of {"ok", "absent", "bad", "unknown"}
    Disk0,       \* the disk at the start: <<path 1, path 2>>
    WithChild,   \* TRUE: a child Repository can be registered under the Location
    MaxReg, MaxDel, MaxEnv, MaxCrash, MaxFault, MaxCancel

Paths  == {1, 2}
New    == 2      \* the path every reconnect names
Live3  == {"active", "offline", "error"}
Status == Live3 \cup {"maintenance"}
NONE   == "none" \* the pseudo-state: no row

VARIABLES
    st, path,          \* storage_locations.status and .path; "none" / 0 when there is no row
    child,             \* a repositories row names the Location
    jr, old,           \* per request: the journal row's status, and the OldPath of its payload
    epoch,             \* ghost: counts the changes of the row's identity or path
    disk,              \* per path: ok (directory, marker with the registered id), absent, bad (marker unreadable or another id), unknown (cannot be read)
    lease,             \* the Location's lifecycle lease: "free" or its holder
    boot,              \* startup: "journals", "replay", "replayed", "flags", then "serving"
    brc, bprev,        \* recovery's journal in hand, and the status its replay replaced
    cpc, prev, canc,   \* per request: where the command is, the status its begin replaced, its deadline has passed
    rpc, rSt, rPath, rObs, rEp,   \* the reconciler: where, the row it read, what it computed, the epoch it read
    gpc, gP,           \* a registration: where, the path it validated
    dpc,               \* a delete: where
    stale,             \* ghost: a reconcile write computed from another path or row than it wrote
    ev,                \* ghost: the table event the last step took ("none": no event taken)
    nReg, nDel, nEnv, nCrash, nFault, nCancel

cat   == <<st, path, child, jr, old, epoch>>
mem   == <<lease, boot, brc, bprev, cpc, prev, canc, rpc, rSt, rPath, rObs, rEp, gpc, gP, dpc>>
count == <<nReg, nDel, nEnv, nCrash, nFault, nCancel>>
vars  == <<cat, disk, mem, stale, ev, count>>

Assess(d) == CASE d = "ok" -> "active" [] d = "absent" -> "offline" [] d = "bad" -> "error" [] OTHER -> "keep"
Event(s)  == CASE s = "active" -> "reconcile-healthy" [] s = "offline" -> "reconcile-absent" [] OTHER -> "reconcile-bad-marker"
Running   == {c \in Cmds : jr[c] = "running"}
\* INV-46: the marker at the new path carries the id; the registered path is positively unavailable
Valid     == disk[New] = "ok" /\ (path = New \/ disk[path] \in {"absent", "bad"})
Serving   == boot = "serving"

\* The disks a configuration can start from: <<path 1, path 2>>.
D_moved  == <<"absent", "ok">>    \* the Location was moved to path 2: the usual start of a reconnect
D_online == <<"ok", "ok">>        \* a copy at path 2 while the original is online

Init ==
    /\ st = "active" /\ path = 1 /\ child = FALSE
    /\ jr = [c \in Cmds |-> "none"] /\ old = [c \in Cmds |-> 0] /\ epoch = 0
    /\ disk = [p \in Paths |-> Disk0[p]]
    /\ lease = "free" /\ boot = "serving" /\ brc = "none" /\ bprev = "active"
    /\ cpc = [c \in Cmds |-> "idle"] /\ prev = [c \in Cmds |-> "active"] /\ canc = [c \in Cmds |-> FALSE]
    /\ rpc = "idle" /\ rSt = "active" /\ rPath = 1 /\ rObs = "active" /\ rEp = 0
    /\ gpc = "idle" /\ gP = 1 /\ dpc = "idle"
    /\ stale = FALSE /\ ev = "none"
    /\ nReg = 0 /\ nDel = 0 /\ nEnv = 0 /\ nCrash = 0 /\ nFault = 0 /\ nCancel = 0

-----------------------------------------------------------------------------
(* The reconciler: boot step 7 and the 1-minute loop (DESIGN 8.2).  DESIGN 6.2:
   a disk read cannot be inside a transaction, so a pass is a View, an
   observation, and, when the two differ, a lease taken try-only (6.6, 6.7)
   and one transaction that loads the row, decides and writes (E264). *)

RList ==                                    \* View: S:1007
    /\ Serving /\ rpc = "idle" /\ st # NONE
    /\ rSt' = st /\ rPath' = path /\ rEp' = epoch /\ rpc' = "listed"
    /\ ev' = "none"
    /\ UNCHANGED <<cat, disk, lease, boot, brc, bprev, cpc, prev, canc, rObs, gpc, gP, dpc, stale, count>>

RSkip ==                                    \* maintenance x reconcile-*: refused(skipped), S:1012-1014
    /\ rpc = "listed" /\ rSt = "maintenance"
    /\ rpc' = IF Amend077 THEN "reap" ELSE "idle"
    /\ ev' = "none"
    /\ UNCHANGED <<cat, disk, lease, boot, brc, bprev, cpc, prev, canc, rSt, rPath, rObs, rEp, gpc, gP, dpc, stale, count>>

RObserve ==                                 \* os.Stat and the marker of the path the View read: S:1017-1024
    /\ rpc = "listed" /\ rSt # "maintenance"
    /\ LET a == Assess(disk[rPath])
       IN IF a = "keep" \/ a = rSt          \* E266: unreadable leaves the status; a steady pass takes no lease and writes nothing (I-4)
          THEN rpc' = "idle" /\ rObs' = rObs
          ELSE rpc' = "observed" /\ rObs' = a
    /\ ev' = "none"
    /\ UNCHANGED <<cat, disk, lease, boot, brc, bprev, cpc, prev, canc, rSt, rPath, rEp, gpc, gP, dpc, stale, count>>

RLease ==                                   \* AcquireLifecycle, budget TryOnly (DESIGN 6.6)
    /\ rpc \in {"observed", "reap"}
    /\ lease = "free"                                                      \* R1 the reconciler writes under the Location's lease
    /\ lease' = "rec"                                                      \* R1 taken
    /\ rpc' = IF rpc = "reap" THEN "reaping" ELSE IF Amend076 THEN "again" ELSE "leased"
    /\ ev' = "none"
    /\ UNCHANGED <<cat, disk, boot, brc, bprev, cpc, prev, canc, rSt, rPath, rObs, rEp, gpc, gP, dpc, stale, count>>

RBusy ==                                    \* a pass that finds the Location busy gives up (I-4)
    /\ rpc \in {"observed", "reap"} /\ lease # "free"
    /\ rpc' = "idle"
    /\ ev' = "none"
    /\ UNCHANGED <<cat, disk, lease, boot, brc, bprev, cpc, prev, canc, rSt, rPath, rObs, rEp, gpc, gP, dpc, stale, count>>

RAgain ==                                   \* amendment 076: the row and the disk, read again under the lease
    /\ rpc = "again"
    /\ LET a == IF st = NONE THEN "keep" ELSE Assess(disk[path])
       IN IF a = "keep" \/ a = st
          THEN rpc' = "release" /\ UNCHANGED <<rSt, rPath, rObs, rEp>>
          ELSE rpc' = "leased" /\ rSt' = st /\ rPath' = path /\ rEp' = epoch /\ rObs' = a
    /\ ev' = "none"
    /\ UNCHANGED <<cat, disk, lease, boot, brc, bprev, cpc, prev, canc, gpc, gP, dpc, stale, count>>

RWrite ==                                   \* one transaction: load, decide, apply (E264); S:1026
    /\ rpc = "leased"
    /\ IF st = NONE
          \/ st = "maintenance"                                            \* R2 maintenance x reconcile-*: refused(skipped)
       THEN UNCHANGED <<st, stale>> /\ ev' = "none"
       ELSE /\ st' = rObs /\ ev' = Event(rObs)
            /\ stale' = (stale \/ rPath # path \/ rEp # epoch)
    /\ rpc' = "release"
    /\ UNCHANGED <<path, child, jr, old, epoch, disk, lease, boot, brc, bprev, cpc, prev, canc, rSt, rPath, rObs, rEp, gpc, gP, dpc, count>>

RReap ==                                    \* amendment 077: startup step 4's release, in the running process, under the lease
    /\ rpc = "reaping"
    /\ IF st = "maintenance"
       THEN st' = "active" /\ ev' = "release"
       ELSE st' = st /\ ev' = "none"
    /\ rpc' = "release"
    /\ UNCHANGED <<path, child, jr, old, epoch, disk, lease, boot, brc, bprev, cpc, prev, canc, rSt, rPath, rObs, rEp, gpc, gP, dpc, stale, count>>

RRelease ==
    /\ rpc = "release" /\ rpc' = "idle" /\ lease' = IF lease = "rec" THEN "free" ELSE lease
    /\ ev' = "none"
    /\ UNCHANGED <<cat, disk, boot, brc, bprev, cpc, prev, canc, rSt, rPath, rObs, rEp, gpc, gP, dpc, stale, count>>

RNext == RList \/ RSkip \/ RObserve \/ RLease \/ RBusy \/ RAgain \/ RWrite \/ RReap \/ RRelease

-----------------------------------------------------------------------------
(* A Storage Location reconnect (S:585-905), in the order of DESIGN 6.7 and of
   specs/lifecycle-operation: the lease, admission (a View under it), the
   journal, the maintenance transaction, the cutover transaction, completion. *)

CLease(c) ==
    /\ Serving /\ cpc[c] = "idle"
    /\ lease = "free"                                                      \* C1 a storage command holds the Location's lease, exclusive (S:693-696)
    /\ lease' = c                                                          \* C1 taken
    /\ cpc' = [cpc EXCEPT ![c] = "leased"]
    /\ ev' = "none"
    /\ UNCHANGED <<cat, disk, boot, brc, bprev, prev, canc, rpc, rSt, rPath, rObs, rEp, gpc, gP, dpc, stale, count>>

CAdmit(c) ==                                \* View under the lease: the action policy (storage_location_actions.go:81-102)
    /\ cpc[c] = "leased"
    /\ LET ok == /\ st # NONE
                 /\ st # "maintenance"                                     \* C2 blocker `maintenance`; E265: no work starts on it
                 /\ Running = {}                                           \* pending_operation
                 /\ Valid
       IN cpc' = [cpc EXCEPT ![c] = IF ok THEN "admitted" ELSE "release"]
    /\ ev' = "none"
    /\ UNCHANGED <<cat, disk, lease, boot, brc, bprev, prev, canc, rpc, rSt, rPath, rObs, rEp, gpc, gP, dpc, stale, count>>

CJournal(c) ==                              \* begin: the journal row, with OldPath and NewPath (S:616-618)
    /\ cpc[c] = "admitted"
    /\ IF Running = {} /\ st # NONE
       THEN jr' = [jr EXCEPT ![c] = "running"] /\ old' = [old EXCEPT ![c] = path]
            /\ cpc' = [cpc EXCEPT ![c] = "journaled"]
       ELSE UNCHANGED <<jr, old>> /\ cpc' = [cpc EXCEPT ![c] = "release"]
    /\ ev' = "none"
    /\ UNCHANGED <<st, path, child, epoch, disk, lease, boot, brc, bprev, prev, canc, rpc, rSt, rPath, rObs, rEp, gpc, gP, dpc, stale, count>>

CBegin(c) ==                                \* reconnect-begin, one transaction: S:766-795
    /\ cpc[c] = "journaled"
    /\ IF st \in Live3                                                     \* C3 maintenance x reconnect-begin: refused
       THEN /\ prev' = [prev EXCEPT ![c] = st] /\ st' = "maintenance"
            /\ cpc' = [cpc EXCEPT ![c] = "begun"] /\ ev' = "reconnect-begin"
       ELSE UNCHANGED <<st, prev>> /\ cpc' = [cpc EXCEPT ![c] = "failing"] /\ ev' = "none"
    /\ UNCHANGED <<path, child, jr, old, epoch, disk, lease, boot, brc, bprev, canc, rpc, rSt, rPath, rObs, rEp, gpc, gP, dpc, stale, count>>

CCommit(c) ==                               \* reconnect-commit, the cutover transaction: S:875-881
    /\ cpc[c] = "begun"
    /\ IF st = "maintenance"                \* active, offline, error x reconnect-commit: refused(not-applicable)
       THEN /\ st' = "active" /\ path' = New /\ epoch' = IF path = New THEN epoch ELSE epoch + 1
            /\ cpc' = [cpc EXCEPT ![c] = "committed"] /\ ev' = "reconnect-commit"
       ELSE UNCHANGED <<st, path, epoch>> /\ cpc' = [cpc EXCEPT ![c] = "aborting"] /\ ev' = "none"
    /\ UNCHANGED <<child, jr, old, disk, lease, boot, brc, bprev, prev, canc, rpc, rSt, rPath, rObs, rEp, gpc, gP, dpc, stale, count>>

CStop(c) ==                                 \* any failure after maintenance committed: a child's marker, the drain, a collision
    /\ cpc[c] = "begun"
    /\ cpc' = [cpc EXCEPT ![c] = "aborting"]
    /\ ev' = "none"
    /\ UNCHANGED <<cat, disk, lease, boot, brc, bprev, prev, canc, rpc, rSt, rPath, rObs, rEp, gpc, gP, dpc, stale, count>>

CRestore(c) ==                              \* reconnect-abort: the deferred restore, on the budget Cleanup (S:796-812; DESIGN 6.5)
    /\ cpc[c] = "aborting"
    /\ TRUE                                                                \* C4 the restore runs on Cleanup, not on the request's deadline
    /\ IF st = "maintenance"                \* active: no-op; offline, error: refused(not-applicable)
       THEN st' = prev[c] /\ ev' = "reconnect-abort"
       ELSE st' = st /\ ev' = "none"
    /\ cpc' = [cpc EXCEPT ![c] = "failing"]
    /\ UNCHANGED <<path, child, jr, old, epoch, disk, lease, boot, brc, bprev, prev, canc, rpc, rSt, rPath, rObs, rEp, gpc, gP, dpc, stale, count>>

CFail(c) ==                                 \* the journal's failure write, on Cleanup (DESIGN 6.8)
    /\ cpc[c] = "failing"
    /\ jr' = [jr EXCEPT ![c] = IF @ = "running" THEN "failed" ELSE @]
    /\ cpc' = [cpc EXCEPT ![c] = "release"]
    /\ ev' = "none"
    /\ UNCHANGED <<st, path, child, old, epoch, disk, lease, boot, brc, bprev, prev, canc, rpc, rSt, rPath, rObs, rEp, gpc, gP, dpc, stale, count>>

CComplete(c) ==
    /\ cpc[c] = "committed"
    /\ jr' = [jr EXCEPT ![c] = IF @ = "running" THEN "completed" ELSE @]
    /\ cpc' = [cpc EXCEPT ![c] = "release"]
    /\ ev' = "none"
    /\ UNCHANGED <<st, path, child, old, epoch, disk, lease, boot, brc, bprev, prev, canc, rpc, rSt, rPath, rObs, rEp, gpc, gP, dpc, stale, count>>

CRelease(c) ==
    /\ cpc[c] = "release"
    /\ cpc' = [cpc EXCEPT ![c] = "done"] /\ lease' = IF lease = c THEN "free" ELSE lease
    /\ ev' = "none"
    /\ UNCHANGED <<cat, disk, boot, brc, bprev, prev, canc, rpc, rSt, rPath, rObs, rEp, gpc, gP, dpc, stale, count>>

\* A write transaction fails or is withdrawn in the writer's queue (DESIGN 6.1): nothing is written.
CFault(c) ==
    /\ nFault < MaxFault /\ nFault' = nFault + 1
    /\ cpc[c] \in {"journaled", "begun", "aborting", "failing", "committed"}
    /\ cpc' = [cpc EXCEPT ![c] = CASE @ = "journaled" -> "failing"       \* the maintenance transaction
                                   [] @ = "begun"     -> "aborting"      \* the cutover
                                   [] @ = "aborting"  -> "failing"       \* the restore: lost (the old code ignores its error, S:803)
                                   [] OTHER           -> "release"]      \* the journal's terminal write (amendment 046)
    /\ ev' = "none"
    /\ UNCHANGED <<cat, disk, lease, boot, brc, bprev, prev, canc, rpc, rSt, rPath, rObs, rEp, gpc, gP, dpc, stale, nReg, nDel, nEnv, nCrash, nCancel>>

\* The request's deadline passes: no step on that deadline runs any more; what is on Cleanup still does.
Cancel(c) ==
    /\ nCancel < MaxCancel /\ nCancel' = nCancel + 1
    /\ cpc[c] \in {"leased", "admitted", "journaled", "begun", "committed"}
    /\ canc' = [canc EXCEPT ![c] = TRUE]
    /\ cpc' = [cpc EXCEPT ![c] = CASE @ = "journaled" -> "failing" [] @ = "begun" -> "aborting" [] OTHER -> "release"]
    /\ ev' = "none"
    /\ UNCHANGED <<cat, disk, lease, boot, brc, bprev, prev, rpc, rSt, rPath, rObs, rEp, gpc, gP, dpc, stale, nReg, nDel, nEnv, nCrash, nFault>>

CProg(c) == CAdmit(c) \/ CJournal(c) \/ CBegin(c) \/ CCommit(c) \/ CRestore(c) \/ CFail(c) \/ CComplete(c) \/ CRelease(c)
CNext(c) == CLease(c) \/ CProg(c) \/ CStop(c) \/ CFault(c) \/ Cancel(c)

-----------------------------------------------------------------------------
(* register: create_storage_location, a storage command (DESIGN 6.7): the
   lease, the path validated, the upsert with status active (S:971-980). *)

GLease ==
    /\ Serving /\ gpc = "idle" /\ nReg < MaxReg /\ nReg' = nReg + 1
    /\ lease = "free"                                                      \* G1 a registration holds the Location's lease
    /\ lease' = "reg"                                                      \* G1 taken
    /\ gpc' = "leased"
    /\ ev' = "none"
    /\ UNCHANGED <<cat, disk, boot, brc, bprev, cpc, prev, canc, rpc, rSt, rPath, rObs, rEp, gP, dpc, stale, nDel, nEnv, nCrash, nFault, nCancel>>

GCheck ==                                   \* validateStorageLocationPath and the marker, S:467-486
    /\ gpc = "leased"
    /\ \/ \E p \in Paths : /\ disk[p] = "ok" /\ (st = NONE \/ p = path)
                           /\ gP' = p /\ gpc' = "checked"
       \/ /\ \A p \in Paths : ~(disk[p] = "ok" /\ (st = NONE \/ p = path))
          /\ gP' = gP /\ gpc' = "release"
    /\ ev' = "none"
    /\ UNCHANGED <<cat, disk, lease, boot, brc, bprev, cpc, prev, canc, rpc, rSt, rPath, rObs, rEp, dpc, stale, count>>

GUpsert ==                                  \* register: every state -> active (queries/storage_locations.sql:18)
    /\ gpc = "checked"
    /\ IF st = NONE
       THEN st' = "active" /\ path' = gP /\ epoch' = epoch + 1 /\ ev' = "register"
       ELSE IF path = gP
            THEN st' = "active" /\ UNCHANGED <<path, epoch>> /\ ev' = "register"
            ELSE UNCHANGED <<st, path, epoch>> /\ ev' = "none"          \* registered at another path: StorageLocationConflictError
    /\ gpc' = "release"
    /\ UNCHANGED <<child, jr, old, disk, lease, boot, brc, bprev, cpc, prev, canc, rpc, rSt, rPath, rObs, rEp, gP, dpc, stale, count>>

GRelease ==
    /\ gpc = "release" /\ gpc' = "idle" /\ lease' = IF lease = "reg" THEN "free" ELSE lease
    /\ ev' = "none"
    /\ UNCHANGED <<cat, disk, boot, brc, bprev, cpc, prev, canc, rpc, rSt, rPath, rObs, rEp, gP, dpc, stale, count>>

GProg == GCheck \/ GUpsert \/ GRelease

(* delete: the lease, then one transaction with the guards of the statement
   (queries/storage_locations.sql:57-63) and of the policy (S:1088-1133). *)

DLease ==
    /\ Serving /\ dpc = "idle" /\ nDel < MaxDel /\ nDel' = nDel + 1
    /\ lease = "free" /\ lease' = "del" /\ dpc' = "leased"
    /\ ev' = "none"
    /\ UNCHANGED <<cat, disk, boot, brc, bprev, cpc, prev, canc, rpc, rSt, rPath, rObs, rEp, gpc, gP, stale, nReg, nEnv, nCrash, nFault, nCancel>>

DTx ==
    /\ dpc = "leased"
    /\ IF /\ st \in Status
          /\ st # "maintenance"                                            \* D1 maintenance x delete: refused
          /\ ~child                                                        \* D2 NOT EXISTS (a repositories row): ErrStorageLocationInUse
          /\ Running = {}                                                  \* active_operation
       THEN st' = NONE /\ path' = 0 /\ epoch' = epoch + 1 /\ ev' = "delete"
       ELSE UNCHANGED <<st, path, epoch>> /\ ev' = "none"
    /\ dpc' = "release"
    /\ UNCHANGED <<child, jr, old, disk, lease, boot, brc, bprev, cpc, prev, canc, rpc, rSt, rPath, rObs, rEp, gpc, gP, stale, count>>

DRelease ==
    /\ dpc = "release" /\ dpc' = "idle" /\ lease' = "free"
    /\ ev' = "none"
    /\ UNCHANGED <<cat, disk, boot, brc, bprev, cpc, prev, canc, rpc, rSt, rPath, rObs, rEp, gpc, gP, stale, count>>

DProg == DTx \/ DRelease

AddChild ==                                 \* a Repository is registered under the Location: one transaction of `repository-reachability`
    /\ WithChild /\ Serving /\ st # NONE /\ ~child
    /\ child' = TRUE
    /\ ev' = "none"
    /\ UNCHANGED <<st, path, jr, old, epoch, disk, mem, stale, count>>

-----------------------------------------------------------------------------
(* The process dies; startup step 4 (DESIGN 8.2): the running journal by the
   decision table of lifecycle-operation (L:845-880), then "release every
   maintenance flag no running journal owns".  Nothing else runs before it. *)

Crash ==
    /\ nCrash < MaxCrash /\ nCrash' = nCrash + 1
    /\ lease' = "free" /\ boot' = "journals" /\ brc' = "none"
    /\ cpc' = [c \in Cmds |-> IF cpc[c] = "idle" THEN "idle" ELSE "done"]
    /\ canc' = [c \in Cmds |-> FALSE]
    /\ rpc' = "idle" /\ gpc' = "idle" /\ dpc' = "idle"
    /\ ev' = "none"
    /\ UNCHANGED <<cat, disk, bprev, prev, rSt, rPath, rObs, rEp, gP, stale, nReg, nDel, nEnv, nFault, nCancel>>

BSettle(c) ==                               \* path equals new path: -> completed (L:873-880)
    /\ boot = "journals" /\ jr[c] = "running" /\ path = New /\ old[c] # New
    /\ jr' = [jr EXCEPT ![c] = "completed"]
    /\ ev' = "none"
    /\ UNCHANGED <<st, path, child, old, epoch, disk, mem, stale, count>>

BFree(c) ==                                 \* maintenance x crash-restart -> active, only at the old path (L:850-853)
    /\ boot = "journals" /\ jr[c] = "running"
    /\ path = old[c]                        \* active, offline, error x crash-restart: no effect
    /\ st = "maintenance"                                                  \* B1 recovery writes active only over maintenance
    /\ st' = "active" /\ ev' = "crash-restart"
    /\ UNCHANGED <<path, child, jr, old, epoch, disk, mem, stale, count>>

BReplayBegin(c) ==                          \* replay the relocation (L:866): its maintenance transaction
    /\ boot = "journals" /\ jr[c] = "running" /\ path = old[c] /\ st \in Live3 /\ Valid
    /\ bprev' = st /\ st' = "maintenance" /\ brc' = c /\ boot' = "replay" /\ ev' = "reconnect-begin"
    /\ UNCHANGED <<path, child, jr, old, epoch, disk, lease, cpc, prev, canc, rpc, rSt, rPath, rObs, rEp, gpc, gP, dpc, stale, count>>

BReplayCommit ==
    /\ boot = "replay"
    /\ st' = "active" /\ path' = New /\ epoch' = IF path = New THEN epoch ELSE epoch + 1
    /\ boot' = "replayed" /\ ev' = "reconnect-commit"
    /\ UNCHANGED <<child, jr, old, disk, lease, brc, bprev, cpc, prev, canc, rpc, rSt, rPath, rObs, rEp, gpc, gP, dpc, stale, count>>

BReplayStop ==                              \* the replay fails after its maintenance: its own restore; the journal stays running
    /\ boot = "replay"
    /\ st' = bprev /\ boot' = "flags" /\ ev' = "reconnect-abort"
    /\ UNCHANGED <<path, child, jr, old, epoch, disk, lease, brc, bprev, cpc, prev, canc, rpc, rSt, rPath, rObs, rEp, gpc, gP, dpc, stale, count>>

BReplayDone ==
    /\ boot = "replayed"
    /\ jr' = [jr EXCEPT ![brc] = "completed"] /\ boot' = "journals"
    /\ ev' = "none"
    /\ UNCHANGED <<st, path, child, old, epoch, disk, lease, brc, bprev, cpc, prev, canc, rpc, rSt, rPath, rObs, rEp, gpc, gP, dpc, stale, count>>

BJournalsDone ==                            \* every running journal is one recovery cannot decide now: degraded mode (E125)
    /\ boot = "journals"
    /\ \A c \in Running : st = NONE \/ (path = old[c] /\ st \in Live3 /\ ~Valid)
    /\ boot' = "flags"
    /\ ev' = "none"
    /\ UNCHANGED <<cat, disk, lease, brc, bprev, cpc, prev, canc, rpc, rSt, rPath, rObs, rEp, gpc, gP, dpc, stale, count>>

BFlags ==                                   \* "Release every maintenance flag no running journal owns"
    /\ boot = "flags"
    /\ IF st = "maintenance" /\ Running = {}
       THEN st' = "active" /\ ev' = "crash-restart"
       ELSE st' = st /\ ev' = "none"
    /\ boot' = "serving"
    /\ UNCHANGED <<path, child, jr, old, epoch, disk, lease, brc, bprev, cpc, prev, canc, rpc, rSt, rPath, rObs, rEp, gpc, gP, dpc, stale, count>>

BNext == (\E c \in Cmds : BSettle(c) \/ BFree(c) \/ BReplayBegin(c)) \/ BReplayCommit \/ BReplayDone \/ BJournalsDone \/ BFlags

Env ==                                      \* unplug, remount, marker edit
    /\ nEnv < MaxEnv /\ nEnv' = nEnv + 1
    /\ \E p \in Paths, v \in DiskVals : v # disk[p] /\ disk' = [disk EXCEPT ![p] = v]
    /\ ev' = "none"
    /\ UNCHANGED <<cat, mem, stale, nReg, nDel, nCrash, nFault, nCancel>>

Next ==
    \/ RNext \/ (\E c \in Cmds : CNext(c))
    \/ GLease \/ GProg \/ DLease \/ DProg \/ AddChild
    \/ Crash \/ BNext \/ BReplayStop \/ Env

Spec == Init /\ [][Next]_vars

\* Every actor that has started goes on; a request, a failure, a crash, the environment need not happen.
LiveSpec ==
    /\ Spec
    /\ WF_vars(RNext) /\ WF_vars(GProg) /\ WF_vars(DProg) /\ WF_vars(BNext)
    /\ \A c \in Cmds : WF_vars(CProg(c))

-----------------------------------------------------------------------------
TypeOK ==
    /\ st \in Status \cup {NONE} /\ path \in Paths \cup {0} /\ child \in BOOLEAN
    /\ jr \in [Cmds -> {"none", "running", "completed", "failed"}] /\ old \in [Cmds -> Paths \cup {0}]
    /\ epoch \in Nat /\ disk \in [Paths -> DiskVals]
    /\ lease \in {"free", "rec", "reg", "del"} \cup Cmds
    /\ boot \in {"journals", "replay", "replayed", "flags", "serving"}
    /\ cpc \in [Cmds -> {"idle", "leased", "admitted", "journaled", "begun", "committed", "aborting", "failing", "release", "done"}]
    /\ prev \in [Cmds -> Live3] /\ bprev \in Live3 /\ canc \in [Cmds -> BOOLEAN]
    /\ rpc \in {"idle", "listed", "observed", "reap", "again", "leased", "reaping", "release"}
    /\ rSt \in Status /\ rPath \in Paths /\ rObs \in Live3
    /\ gpc \in {"idle", "leased", "checked", "release"} /\ dpc \in {"idle", "leased", "release"}
    /\ stale \in BOOLEAN

\* The row and its path exist together.
RowHasPath == (st = NONE) <=> (path = 0)

\* "persisted so reads and BeginRepositoryActivity callers see it": while a reconnect is between its
\* maintenance transaction and its cutover or restore, the row reads maintenance.
BarrierPersisted == \A c \in Cmds : cpc[c] \in {"begun", "aborting"} => st = "maintenance"

\* E264, "the latest reconciled reachability projection" (S:987-990): a status the reconciler writes was
\* computed from the path the row has, and from the row it is written to.
FreshWrite == ~stale

\* repositories.storage_location_id: no child of a Location that is not registered.
ChildHasLocation == child => st # NONE

\* E265: "no work starts on it": no command opens a journal on a Location that reads maintenance.
NoWorkOnMaintenance == \A c \in Cmds : cpc[c] = "journaled" => st # "maintenance"

\* INV-53, pending_operation: one running journal per Location.
OneRunning == Cardinality(Running) <= 1

\* A lease is held by an actor that is at work.
LeaseOwned ==
    /\ lease = "rec" <=> rpc \in {"again", "leased", "reaping", "release"}
    /\ lease = "reg" <=> gpc \in {"leased", "checked", "release"}
    /\ lease = "del" <=> dpc \in {"leased", "release"}
    /\ \A c \in Cmds : lease = c <=> cpc[c] \notin {"idle", "done"}

\* The table, cell by cell: what a taken event may do to the status.  "release" is the cell of amendment 077.
Cell(s, e, t) ==
    CASE e = "register"             -> t = "active"
      [] e = "reconcile-healthy"    -> s \in Live3 /\ t = "active"
      [] e = "reconcile-absent"     -> s \in Live3 /\ t = "offline"
      [] e = "reconcile-bad-marker" -> s \in Live3 /\ t = "error"
      [] e = "reconnect-begin"      -> s \in Live3 /\ t = "maintenance"
      [] e = "reconnect-commit"     -> s = "maintenance" /\ t = "active"
      [] e = "reconnect-abort"      -> (s = "maintenance" /\ t \in Live3) \/ (s = "active" /\ t = "active")
      [] e = "crash-restart"        -> (s = "maintenance" /\ t = "active") \/ (s \in Live3 /\ t = s)
      [] e = "delete"               -> s \in Live3 /\ t = NONE
      [] e = "release"              -> Amend077 /\ s = "maintenance" /\ t = "active"
      [] OTHER                      -> FALSE
Conformance == [][IF ev' = "none" THEN st' = st ELSE Cell(st, ev', st')]_vars

\* No status is an end: a maintenance status leaves.  The table has no timeout for it ("no status expires").
MaintenanceEnds == (st = "maintenance") ~> (st # "maintenance")
=============================================================================
