------------------------- MODULE RepositoryReachability -------------------------
(* The machine `repository-reachability` (migration/design/machines/
   repository-reachability.md): `repositories.reachability` of one Repository,
   with the statements of its writers: the storage reconciler and its
   ownership claim, a reconnect (the Repository's own, or the one its Storage
   Location takes it through), a detach, a registration, startup recovery.
   One action is one View, one disk observation, one lock or lease call
   (DESIGN 6.6 #1, #2), one write transaction (DESIGN 6.1, 6.2) or one crash
   point.  RC: = legacy server/internal/storage/repo_reconcile.go,
   RO: = .../runtime_storage_ownership.go, RR: = .../repo_reconnect.go,
   RM: = .../repo_manager.go, L: = .../lifecycle_operation.go,
   SL: = .../storage_locations.go, RK: = .../repo_rekey.go. *)
EXTENDS Naturals, FiniteSets

CONSTANTS
    Amend046,    \* TRUE: a running journal whose command is gone is recovered in the running process, under the lease (amendment 046, proposal a)
    Amend086,    \* TRUE: the reconciler loop releases a maintenance flag no command and no running journal owns (amendment 086)
    Amend087,    \* TRUE: `maintenance x detach` deletes the row for the detach that holds the flag (amendment 087)
    Amend088,    \* TRUE: every row the disk says is valid is claimed before it is written active; a lost claim writes offline (amendment 088)
    Reconnects,  \* the reconnect requests (strings), each with its own journal
    Detaches,    \* the detach requests
    Rekey,       \* TRUE: the new path is on a volume with other filename rules: the cutover leaves maintenance to the rekey (INV-48)
    St0,         \* the reachability stored at the start
    Own0,        \* TRUE: this process holds the runtime lock of path 1 at the start
    Disk0,       \* the disk at the start: <<path 1, path 2>>
    DiskVals,    \* what a path can be: a subset of {"ok", "absent", "bad", "unknown"}
    WithHandle,  \* TRUE: handle opens are in the model (the column `handle open (admission)`)
    MaxReg, MaxEnv, MaxLock, MaxCrash, MaxFault, MaxCancel

Cmds   == Reconnects \cup Detaches
Paths  == {1, 2}
New    == 2      \* the path every reconnect names
Live3  == {"active", "offline", "identity_error"}
Open4  == Live3 \cup {"recovery_required"}
Status == Open4 \cup {"maintenance"}
NONE   == "none" \* the pseudo-state: no row

VARIABLES
    st, path,          \* repositories.reachability and .path; "none" / 0 when there is no row
    keyed,             \* the index keys follow the rule stored on the row (FALSE between a cutover with rekey and the end of the rekey)
    jr, old,           \* per request: the journal row's status, and the OldPath of its payload
    epoch,             \* ghost: counts the changes of the row's identity or path
    disk,              \* per path: ok (directory, marker with this id), absent, bad (marker missing, unparseable, another id), unknown (cannot be read)
    other,             \* the paths whose .lumiliorepo.lock another process holds
    mine,              \* the paths whose lock this process holds (`runtime-storage-ownership`)
    lease,             \* the Repository's lifecycle lease: "free" or its holder
    boot,              \* startup: "claim", "lost", "journals", "flags", then "serving"
    cpc, prev, pv, canc,   \* per request: where the command is, the reachability its begin replaced, the one its first View read, its deadline has passed
    rpc, rSt, rPath, rObs, rEp,   \* the reconciler: where, the row it read, what it computed, the epoch it read
    gpc,               \* a registration: where
    stale,             \* ghost: a reconcile write computed from another path or row than it wrote
    gprev,             \* ghost: the reachability the last maintenance-begin replaced
    ev,                \* ghost: the table event the last step took ("none": no event taken)
    nReg, nEnv, nLock, nCrash, nFault, nCancel

cat   == <<st, path, keyed, jr, old, epoch>>
envv  == <<disk, other>>
cmdv  == <<cpc, prev, pv, canc>>
recv  == <<rpc, rSt, rPath, rObs, rEp>>
ghost == <<stale, gprev>>
count == <<nReg, nEnv, nLock, nCrash, nFault, nCancel>>
vars  == <<cat, envv, mine, lease, boot, cmdv, recv, gpc, ghost, ev, count>>

Assess(d) == CASE d = "ok" -> "active" [] d = "absent" -> "offline" [] d = "bad" -> "identity_error" [] OTHER -> "keep"
Event(s)  == CASE s = "active" -> "reconcile-present-valid" [] s = "offline" -> "reconcile-absent" [] OTHER -> "reconcile-identity"
IsDir(d)  == d \in {"ok", "bad"}
Running   == {c \in Cmds : jr[c] = "running"}
\* INV-46: the marker at the new path carries the id; the registered path is positively unavailable
Valid     == path # 0 /\ path # New /\ disk[path] \in {"absent", "bad"} /\ disk[New] = "ok"
Serving   == boot = "serving"
\* The rows the table has claimed before `active` is written (amendment 088: every row)
ClaimsFor(s) == Amend088 \/ s \in {"active", "offline"}

\* The disks a configuration can start from: <<path 1, path 2>>.
D_moved  == <<"absent", "ok">>    \* the tree was moved to path 2: the usual start of a reconnect
D_home   == <<"ok", "absent">>    \* the tree is where the row says

Init ==
    /\ st = St0 /\ path = 1 /\ keyed = TRUE
    /\ jr = [c \in Cmds |-> "none"] /\ old = [c \in Cmds |-> 0] /\ epoch = 0
    /\ disk = [p \in Paths |-> Disk0[p]] /\ other = {}
    /\ mine = IF Own0 THEN {1} ELSE {}
    /\ lease = "free" /\ boot = "serving"
    /\ cpc = [c \in Cmds |-> "idle"] /\ prev = [c \in Cmds |-> "active"]
    /\ pv = [c \in Cmds |-> "active"] /\ canc = [c \in Cmds |-> FALSE]
    /\ rpc = "idle" /\ rSt = St0 /\ rPath = 1 /\ rObs = "active" /\ rEp = 0
    /\ gpc = "idle"
    /\ stale = FALSE /\ gprev = "active" /\ ev = "none"
    /\ nReg = 0 /\ nEnv = 0 /\ nLock = 0 /\ nCrash = 0 /\ nFault = 0 /\ nCancel = 0

-----------------------------------------------------------------------------
(* The reconciler: boot step 7 and the 1-minute loop (DESIGN 8.2).  A pass is
   a View and an observation; when they differ, the Repository's lease taken
   try-only (DESIGN 6.6, 6.7), the row and the disk read again under it
   (RC:81-95), the lock claim when the disk says valid (RC:97-105), and one
   transaction that loads the row, decides and writes (E217). *)

RList ==                                    \* View: RC:35
    /\ Serving /\ rpc = "idle" /\ st # NONE
    /\ rSt' = st /\ rPath' = path /\ rEp' = epoch /\ rpc' = "listed"
    /\ ev' = "none"
    /\ UNCHANGED <<cat, envv, mine, lease, boot, cmdv, rObs, gpc, ghost, count>>

RSkip ==                                    \* maintenance x reconcile-*: refused(skipped), RC:59-61
    /\ rpc = "listed" /\ rSt = "maintenance"
    /\ rpc' = IF Amend046 \/ Amend086 THEN "reap" ELSE "idle"
    /\ ev' = "none"
    /\ UNCHANGED <<cat, envv, mine, lease, boot, cmdv, rSt, rPath, rObs, rEp, gpc, ghost, count>>

RObserve ==                                 \* the path the View read: RC:67-72
    /\ rpc = "listed" /\ rSt # "maintenance"
    /\ LET a == Assess(disk[rPath])
       IN IF a = "keep" \/ (a = rSt /\ (a # "active" \/ rPath \in mine))   \* unreadable leaves the row; a steady pass takes no lease and writes nothing (I-4)
          THEN rpc' = "idle" /\ rObs' = rObs
          ELSE rpc' = "observed" /\ rObs' = a
    /\ ev' = "none"
    /\ UNCHANGED <<cat, envv, mine, lease, boot, cmdv, rSt, rPath, rEp, gpc, ghost, count>>

RLease ==                                   \* AcquireLifecycle, budget TryOnly (DESIGN 6.6)
    /\ rpc \in {"observed", "reap"}
    /\ lease = "free"                                                      \* R1 the reconciler writes under the Repository's lease
    /\ lease' = "rec"                                                      \* R1 taken
    /\ rpc' = IF rpc = "reap" THEN "reaping"
              ELSE "again"                                                 \* R3 the row and the disk are read again under the lease (RC:81-95)
    /\ ev' = "none"
    /\ UNCHANGED <<cat, envv, mine, boot, cmdv, rSt, rPath, rObs, rEp, gpc, ghost, count>>

RBusy ==                                    \* a pass that finds the Repository busy gives up (I-4; the column `timeout`)
    /\ rpc \in {"observed", "reap"} /\ lease # "free"
    /\ rpc' = "idle"
    /\ ev' = "none"
    /\ UNCHANGED <<cat, envv, mine, lease, boot, cmdv, rSt, rPath, rObs, rEp, gpc, ghost, count>>

RAgain ==                                   \* under the lease: the row (a View) and the disk at its path
    /\ rpc = "again"
    /\ IF st = NONE
       THEN rpc' = "release" /\ UNCHANGED <<rSt, rPath, rObs, rEp>>
       ELSE LET a == Assess(disk[path])
            IN IF a = "keep" \/ (a = st /\ (a # "active" \/ path \in mine))
               THEN rpc' = "release" /\ UNCHANGED <<rSt, rPath, rObs, rEp>>
               ELSE /\ rSt' = st /\ rPath' = path /\ rEp' = epoch /\ rObs' = a
                    /\ rpc' = IF /\ a = "active" /\ path \notin mine /\ st # "maintenance"
                                 /\ ClaimsFor(st)                          \* R5 a row is written active only after a successful lock claim
                              THEN "claim" ELSE "leased"
    /\ ev' = "none"
    /\ UNCHANGED <<cat, envv, mine, lease, boot, cmdv, gpc, ghost, count>>

RClaim ==                                   \* the lock file, one try: RO:62-66
    /\ rpc = "claim"
    /\ IF rPath \in other
       THEN rpc' = "lost" /\ mine' = mine
       ELSE rpc' = "leased" /\ mine' = mine \cup {rPath}
    /\ ev' = "none"
    /\ UNCHANGED <<cat, envv, lease, boot, cmdv, rSt, rPath, rObs, rEp, gpc, ghost, count>>

RLost ==                                    \* ownership-lost: one transaction, RO:68-74
    /\ rpc = "lost"
    /\ IF st \in Open4                      \* E217: not over maintenance (never the check that refuses: the lease)
       THEN st' = "offline" /\ ev' = "ownership-lost"
       ELSE st' = st /\ ev' = "none"
    /\ rpc' = "release"
    /\ UNCHANGED <<path, keyed, jr, old, epoch, envv, mine, lease, boot, cmdv, rSt, rPath, rObs, rEp, gpc, ghost, count>>

RWrite ==                                   \* one transaction: load, decide, apply; RC:107-117
    /\ rpc = "leased"
    /\ IF st = NONE
          \/ st = "maintenance"                                            \* R2 maintenance x reconcile-*: refused(skipped), in the transaction (E217)
          \/ st = rObs                      \* no write when equal
       THEN UNCHANGED <<st, stale>> /\ ev' = "none"
       ELSE /\ st' = rObs /\ ev' = Event(rObs)
            /\ stale' = (stale \/ rPath # path \/ rEp # epoch)
    /\ rpc' = "release"
    /\ UNCHANGED <<path, keyed, jr, old, epoch, envv, mine, lease, boot, cmdv, rSt, rPath, rObs, rEp, gpc, gprev, count>>

RReap ==                                    \* amendment 086: startup step 4's release, in the running process, under the lease
    /\ rpc = "reaping" /\ Amend086 /\ st = "maintenance"
    /\ Running = {}                                                        \* R6 only a flag no running journal owns
    /\ st' = "active" /\ ev' = "release"
    /\ UNCHANGED <<path, keyed, jr, old, epoch, envv, mine, lease, boot, cmdv, recv, gpc, ghost, count>>

RReapDone ==                                \* nothing left to settle: the same pass reconciles the row, still under the lease
    /\ rpc = "reaping"
    /\ ~(Amend046 /\ Running # {})
    /\ ~(Amend086 /\ st = "maintenance" /\ Running = {})
    /\ rpc' = IF st \in Open4 THEN "again" ELSE "release"
    /\ ev' = "none"
    /\ UNCHANGED <<cat, envv, mine, lease, boot, cmdv, rSt, rPath, rObs, rEp, gpc, ghost, count>>

RRelease ==
    /\ rpc = "release" /\ rpc' = "idle" /\ lease' = IF lease = "rec" THEN "free" ELSE lease
    /\ ev' = "none"
    /\ UNCHANGED <<cat, envv, mine, boot, cmdv, rSt, rPath, rObs, rEp, gpc, ghost, count>>

RNext == RList \/ RSkip \/ RObserve \/ RLease \/ RBusy \/ RAgain \/ RClaim \/ RLost \/ RWrite \/ RReap \/ RReapDone \/ RRelease

-----------------------------------------------------------------------------
(* A reconnect (RR:150-445; for this row a Storage Location reconnect takes
   the same cells, SL:766-905) and a detach (RM:925-1160), in the order of
   DESIGN 6.6 and 6.7: the lock of the new path, the lease, admission (a View
   under it), the journal, the maintenance transaction, then the cutover (and
   the rekey) or the delete. *)

CStart(c) ==                                \* the request's first View; a reconnect claims the lock of the new path (RR:189)
    /\ Serving /\ cpc[c] = "idle"
    /\ pv' = [pv EXCEPT ![c] = st]
    /\ IF c \in Reconnects /\ New \in other
       THEN cpc' = [cpc EXCEPT ![c] = "done"] /\ mine' = mine
       ELSE /\ cpc' = [cpc EXCEPT ![c] = "started"]
            /\ mine' = IF c \in Reconnects THEN mine \cup {New} ELSE mine
    /\ ev' = "none"
    /\ UNCHANGED <<cat, envv, lease, boot, prev, canc, recv, gpc, ghost, count>>

CLease(c) ==
    /\ cpc[c] = "started"
    /\ lease = "free"                                                      \* C1 a storage command holds the Repository's lease (RR:228, RM:953; DESIGN 6.7)
    /\ lease' = c                                                          \* C1 taken
    /\ cpc' = [cpc EXCEPT ![c] = "leased"]
    /\ ev' = "none"
    /\ UNCHANGED <<cat, envv, mine, boot, prev, pv, canc, recv, gpc, ghost, count>>

CAdmit(c) ==                                \* View under the lease: the action policy (repository_actions.go:159-178)
    /\ cpc[c] = "leased"
    /\ LET ok == /\ st # NONE
                 /\ st # "maintenance"                                     \* C2 blocker `maintenance`
                 /\ st # "recovery_required"                               \* C3 blocker `recovery_required` (E216: a stored one refuses every action)
                 /\ Running = {}                                           \* pending_operation
                 /\ (c \in Reconnects => Valid)
       IN cpc' = [cpc EXCEPT ![c] = IF ok THEN "admitted" ELSE "release"]
    /\ ev' = "none"
    /\ UNCHANGED <<cat, envv, mine, lease, boot, prev, pv, canc, recv, gpc, ghost, count>>

CJournal(c) ==                              \* begin: the journal row with OldPath and NewPath
    /\ cpc[c] = "admitted"
    /\ IF Running = {} /\ st # NONE
       THEN jr' = [jr EXCEPT ![c] = "running"] /\ old' = [old EXCEPT ![c] = path]
            /\ cpc' = [cpc EXCEPT ![c] = "journaled"]
       ELSE UNCHANGED <<jr, old>> /\ cpc' = [cpc EXCEPT ![c] = "release"]
    /\ ev' = "none"
    /\ UNCHANGED <<st, path, keyed, epoch, envv, mine, lease, boot, prev, pv, canc, recv, gpc, ghost, count>>

CBegin(c) ==                                \* maintenance-begin, one transaction: RR:268, RM:1011, SL:782
    /\ cpc[c] = "journaled"
    /\ IF st \in Live3                      \* maintenance, recovery_required x maintenance-begin: refused
       THEN /\ prev' = [prev EXCEPT ![c] = st]                             \* C6 the previous reachability is the one this transaction replaces
            /\ gprev' = st /\ st' = "maintenance"
            /\ cpc' = [cpc EXCEPT ![c] = "begun"] /\ ev' = "maintenance-begin"
       ELSE UNCHANGED <<st, prev, gprev>> /\ cpc' = [cpc EXCEPT ![c] = "failing"] /\ ev' = "none"
    /\ UNCHANGED <<path, keyed, jr, old, epoch, envv, mine, lease, boot, pv, canc, recv, gpc, stale, count>>

CCut(c) ==                                  \* the cutover transaction: path-cutover, and without a rekey maintenance-end in the same transaction (RR:347-369)
    /\ c \in Reconnects /\ cpc[c] = "begun"
    /\ IF st = "maintenance"                \* active, offline, identity_error, recovery_required x path-cutover: refused(not-applicable)
       THEN /\ path' = New /\ epoch' = epoch + 1
            /\ IF Rekey
               THEN st' = "maintenance" /\ keyed' = FALSE /\ ev' = "path-cutover"
                    /\ cpc' = [cpc EXCEPT ![c] = "rekey"]
               ELSE st' = "active" /\ keyed' = keyed /\ ev' = "cutover-end"
                    /\ cpc' = [cpc EXCEPT ![c] = "committed"]
       ELSE UNCHANGED <<st, path, keyed, epoch>> /\ cpc' = [cpc EXCEPT ![c] = "failing"] /\ ev' = "none"
    /\ UNCHANGED <<jr, old, envv, mine, lease, boot, prev, pv, canc, recv, gpc, ghost, count>>

CRekey(c) ==                                \* the index, in batches, outside the cutover transaction (RK:97-123)
    /\ cpc[c] = "rekey"
    /\ keyed' = TRUE /\ cpc' = [cpc EXCEPT ![c] = "rekeyed"]
    /\ ev' = "none"
    /\ UNCHANGED <<st, path, jr, old, epoch, envv, mine, lease, boot, prev, pv, canc, recv, gpc, ghost, count>>

CRekeyEnd(c) ==                             \* rekey-finish: RK:219-226
    /\ cpc[c] = "rekeyed"
    /\ IF st = "maintenance"
       THEN st' = "active" /\ ev' = "rekey-finish"
       ELSE st' = st /\ ev' = "none"
    /\ cpc' = [cpc EXCEPT ![c] = "committed"]
    /\ UNCHANGED <<path, keyed, jr, old, epoch, envv, mine, lease, boot, prev, pv, canc, recv, gpc, ghost, count>>

CDelete(c) ==                               \* detach: the row and the journal's completion in one transaction (RM:1117-1136)
    /\ c \in Detaches /\ cpc[c] = "begun"
    /\ IF st = "maintenance"
       THEN /\ st' = NONE /\ path' = 0 /\ epoch' = epoch + 1 /\ ev' = "detach"
            /\ jr' = [jr EXCEPT ![c] = "completed"]
            /\ mine' = mine \ {path}        \* E243: the claim of the path is released
            /\ cpc' = [cpc EXCEPT ![c] = "release"]
       ELSE UNCHANGED <<st, path, epoch, jr, mine>> /\ cpc' = [cpc EXCEPT ![c] = "failing"] /\ ev' = "none"
    /\ UNCHANGED <<keyed, old, envv, lease, boot, prev, pv, canc, recv, gpc, ghost, count>>

CStop(c) ==                                 \* any failure after maintenance committed: the drain, a key collision, a path taken
    /\ cpc[c] = "begun"
    /\ cpc' = [cpc EXCEPT ![c] = "aborting"]
    /\ ev' = "none"
    /\ UNCHANGED <<cat, envv, mine, lease, boot, prev, pv, canc, recv, gpc, ghost, count>>

CRestore(c) ==                              \* maintenance-end with the previous value: the deferred block, on Cleanup (RR:278-287, RM:1020-1030, SL:796-812)
    /\ cpc[c] = "aborting"
    /\ IF /\ st = "maintenance"
          /\ TRUE                                                          \* C7 the restore runs on Cleanup, not on the request's deadline
       THEN st' = prev[c] /\ ev' = "maintenance-end"
       ELSE st' = st /\ ev' = "none"
    /\ cpc' = [cpc EXCEPT ![c] = "failing"]
    /\ UNCHANGED <<path, keyed, jr, old, epoch, envv, mine, lease, boot, prev, pv, canc, recv, gpc, ghost, count>>

CFail(c) ==                                 \* the journal's failure write, on Cleanup (DESIGN 6.8)
    /\ cpc[c] = "failing"
    /\ jr' = [jr EXCEPT ![c] = IF @ = "running" THEN "failed" ELSE @]
    /\ cpc' = [cpc EXCEPT ![c] = "release"]
    /\ ev' = "none"
    /\ UNCHANGED <<st, path, keyed, old, epoch, envv, mine, lease, boot, prev, pv, canc, recv, gpc, ghost, count>>

CComplete(c) ==
    /\ cpc[c] = "committed"
    /\ jr' = [jr EXCEPT ![c] = IF @ = "running" THEN "completed" ELSE @]
    /\ cpc' = [cpc EXCEPT ![c] = "release"]
    /\ ev' = "none"
    /\ UNCHANGED <<st, path, keyed, old, epoch, envv, mine, lease, boot, prev, pv, canc, recv, gpc, ghost, count>>

CRelease(c) ==
    /\ cpc[c] = "release"
    /\ cpc' = [cpc EXCEPT ![c] = "done"] /\ lease' = IF lease = c THEN "free" ELSE lease
    /\ ev' = "none"
    /\ UNCHANGED <<cat, envv, mine, boot, prev, pv, canc, recv, gpc, ghost, count>>

\* A write transaction fails or is withdrawn in the writer's queue (DESIGN 6.1): nothing is written.
CFault(c) ==
    /\ nFault < MaxFault /\ nFault' = nFault + 1
    /\ cpc[c] \in {"journaled", "begun", "aborting", "rekey", "rekeyed", "failing", "committed"}
    /\ cpc' = [cpc EXCEPT ![c] = CASE @ = "journaled" -> "failing"       \* the maintenance transaction
                                   [] @ = "begun"     -> "aborting"      \* the cutover, the delete
                                   [] @ = "aborting"  -> "failing"       \* the restore: lost (the old code ignores its error, RR:284)
                                   [] OTHER           -> "release"]      \* the rekey, rekey-finish, the journal's terminal write: the journal stays running (RR:408-413; amendment 046)
    /\ ev' = "none"
    /\ UNCHANGED <<cat, envv, mine, lease, boot, prev, pv, canc, recv, gpc, ghost, nReg, nEnv, nLock, nCrash, nCancel>>

\* The request's deadline passes: no step on that deadline runs any more; what is on Cleanup still does.
Cancel(c) ==
    /\ nCancel < MaxCancel /\ nCancel' = nCancel + 1
    /\ cpc[c] \in {"started", "leased", "admitted", "journaled", "begun", "rekey", "rekeyed", "committed"}
    /\ canc' = [canc EXCEPT ![c] = TRUE]
    /\ cpc' = [cpc EXCEPT ![c] = CASE @ = "started" -> "done" [] @ = "journaled" -> "failing"
                                   [] @ = "begun" -> "aborting" [] OTHER -> "release"]
    /\ ev' = "none"
    /\ UNCHANGED <<cat, envv, mine, lease, boot, prev, pv, recv, gpc, ghost, nReg, nEnv, nLock, nCrash, nFault>>

CProg(c) == CLease(c) \/ CAdmit(c) \/ CJournal(c) \/ CBegin(c) \/ CCut(c) \/ CRekey(c) \/ CRekeyEnd(c) \/ CDelete(c)
            \/ CRestore(c) \/ CFail(c) \/ CComplete(c) \/ CRelease(c)
CNext(c) == CStart(c) \/ CProg(c) \/ CStop(c) \/ CFault(c) \/ Cancel(c)

-----------------------------------------------------------------------------
(* create / open / register-copy (RM:340-419, repo_open.go): a storage command
   under the lease; the lock, the marker and the insert are one step here. *)

GLease ==
    /\ Serving /\ gpc = "idle" /\ nReg < MaxReg /\ nReg' = nReg + 1
    /\ lease = "free" /\ lease' = "reg" /\ gpc' = "leased"
    /\ ev' = "none"
    /\ UNCHANGED <<cat, envv, mine, boot, cmdv, recv, ghost, nEnv, nLock, nCrash, nFault, nCancel>>

GTx ==                                      \* every row x create: refused(unique path); no row: the row is made, active
    /\ gpc = "leased"
    /\ \/ /\ st = NONE
          /\ \E p \in Paths : /\ disk[p] = "ok" /\ p \notin other
                              /\ st' = "active" /\ path' = p /\ keyed' = TRUE /\ epoch' = epoch + 1
                              /\ mine' = mine \cup {p} /\ ev' = "create"
       \/ /\ st # NONE \/ \A p \in Paths : ~(disk[p] = "ok" /\ p \notin other)
          /\ UNCHANGED <<st, path, keyed, epoch, mine>> /\ ev' = "none"
    /\ gpc' = "release"
    /\ UNCHANGED <<jr, old, envv, lease, boot, cmdv, recv, ghost, count>>

GRelease ==
    /\ gpc = "release" /\ gpc' = "idle" /\ lease' = IF lease = "reg" THEN "free" ELSE lease
    /\ ev' = "none"
    /\ UNCHANGED <<cat, envv, mine, boot, cmdv, recv, ghost, count>>

GProg == GTx \/ GRelease

HOpen ==                                    \* handle open (admission): repository_fs.go:176-185
    /\ WithHandle /\ Serving
    /\ st = "active"                                                       \* H1 only active admits a handle; maintenance answers busy (INV-52)
    /\ ev' = "handle-open"
    /\ UNCHANGED <<cat, envv, mine, lease, boot, cmdv, recv, gpc, ghost, count>>

-----------------------------------------------------------------------------
(* The process dies.  Startup (DESIGN 8.2): step 3 claims the lock of an
   active row whose directory exists (RO:38-41); step 4 settles the running
   journal by the decision table (L:690-760) and then releases every
   maintenance flag no running journal owns (L:594-618).  With amendment 046
   the journal steps also run in the running process, for a journal whose
   command is gone, under the lease the reconciler took (rpc = "reaping"). *)

Crash ==
    /\ nCrash < MaxCrash /\ nCrash' = nCrash + 1
    /\ lease' = "free" /\ boot' = "claim" /\ mine' = {}
    /\ cpc' = [c \in Cmds |-> IF cpc[c] = "idle" THEN "idle" ELSE "done"]
    /\ canc' = [c \in Cmds |-> FALSE]
    /\ rpc' = "idle" /\ gpc' = "idle"
    /\ ev' = "none"
    /\ UNCHANGED <<cat, envv, prev, pv, rSt, rPath, rObs, rEp, ghost, nReg, nEnv, nLock, nFault, nCancel>>

BClaim ==                                   \* step 3
    /\ boot = "claim"
    /\ IF st = "active" /\ IsDir(disk[path])
       THEN IF path \in other
            THEN boot' = "lost" /\ mine' = mine
            ELSE boot' = "journals" /\ mine' = mine \cup {path}
       ELSE boot' = "journals" /\ mine' = mine
    /\ ev' = "none"
    /\ UNCHANGED <<cat, envv, lease, cmdv, recv, gpc, ghost, count>>

BLost ==                                    \* active x ownership-lost -> offline; boot continues (RO:68-74)
    /\ boot = "lost"
    /\ IF st = "active"
       THEN st' = "offline" /\ ev' = "ownership-lost"
       ELSE st' = st /\ ev' = "none"
    /\ boot' = "journals"
    /\ UNCHANGED <<path, keyed, jr, old, epoch, envv, mine, lease, cmdv, recv, gpc, ghost, count>>

RecOn  == boot = "journals" \/ (Amend046 /\ rpc = "reaping")
Cut(c) == c \in Reconnects /\ path = New /\ old[c] # New     \* the cutover of journal c committed

BRekey(c) ==                                \* path equals new path, Rekey: the rekey is run to completion (L:738-749)
    /\ RecOn /\ jr[c] = "running" /\ Cut(c) /\ ~keyed
    /\ keyed' = TRUE
    /\ ev' = "none"
    /\ UNCHANGED <<st, path, jr, old, epoch, envv, mine, lease, boot, cmdv, recv, gpc, ghost, count>>

BRekeyEnd(c) ==                             \* ... before the repository leaves maintenance
    /\ RecOn /\ jr[c] = "running" /\ Cut(c) /\ st = "maintenance"
    /\ keyed                                                               \* B2 recovery finishes the rekey before rekey-finish
    /\ st' = "active" /\ ev' = "rekey-finish"
    /\ UNCHANGED <<path, keyed, jr, old, epoch, envv, mine, lease, boot, cmdv, recv, gpc, ghost, count>>

BFree(c) ==                                 \* maintenance x crash-restart -> active: the flag of a journal that never cut over (L:754, 712, 768-779)
    /\ RecOn /\ jr[c] = "running" /\ ~Cut(c)
    /\ st = "maintenance"                                                  \* B1 recovery writes active only over maintenance
    /\ st' = "active" /\ ev' = "crash-restart"
    /\ UNCHANGED <<path, keyed, jr, old, epoch, envv, mine, lease, boot, cmdv, recv, gpc, ghost, count>>

BSettle(c) ==                               \* the journal's terminal write
    /\ RecOn /\ jr[c] = "running" /\ st # "maintenance" /\ (Cut(c) => keyed)
    /\ jr' = [jr EXCEPT ![c] = IF Cut(c) \/ st = NONE THEN "completed" ELSE "failed"]
    /\ ev' = "none"
    /\ UNCHANGED <<st, path, keyed, old, epoch, envv, mine, lease, boot, cmdv, recv, gpc, ghost, count>>

BJournalsDone ==
    /\ boot = "journals"
    /\ Running = {}                                                        \* B3 the flags are released only after every journal is settled
    /\ boot' = "flags"
    /\ ev' = "none"
    /\ UNCHANGED <<cat, envv, mine, lease, cmdv, recv, gpc, ghost, count>>

BFlags ==                                   \* "Release every maintenance flag no running journal owns" (E218)
    /\ boot = "flags"
    /\ IF st = "maintenance"
       THEN st' = "active" /\ ev' = "crash-restart"
       ELSE st' = st /\ ev' = "none"
    /\ boot' = "serving"
    /\ UNCHANGED <<path, keyed, jr, old, epoch, envv, mine, lease, cmdv, recv, gpc, ghost, count>>

BNext == BClaim \/ BLost \/ (\E c \in Cmds : BRekey(c) \/ BRekeyEnd(c) \/ BFree(c) \/ BSettle(c)) \/ BJournalsDone \/ BFlags

Env ==                                      \* external filesystem change: unplug, remount, marker edit, folder move
    /\ nEnv < MaxEnv /\ nEnv' = nEnv + 1
    /\ \E p \in Paths, v \in DiskVals : v # disk[p] /\ disk' = [disk EXCEPT ![p] = v]
    /\ ev' = "none"
    /\ UNCHANGED <<cat, other, mine, lease, boot, cmdv, recv, gpc, ghost, nReg, nLock, nCrash, nFault, nCancel>>

EnvLock ==                                  \* another process takes or drops the lock of a path this process does not hold
    /\ nLock < MaxLock /\ nLock' = nLock + 1
    /\ \E p \in Paths \ mine : other' = IF p \in other THEN other \ {p} ELSE other \cup {p}
    /\ ev' = "none"
    /\ UNCHANGED <<cat, disk, mine, lease, boot, cmdv, recv, gpc, ghost, nReg, nEnv, nCrash, nFault, nCancel>>

Next ==
    \/ RNext \/ (\E c \in Cmds : CNext(c))
    \/ GLease \/ GProg \/ HOpen
    \/ Crash \/ BNext \/ Env \/ EnvLock

Spec == Init /\ [][Next]_vars

\* Every actor that has started goes on; a request, a failure, a crash, the environment need not happen.
LiveSpec ==
    /\ Spec
    /\ WF_vars(RNext) /\ WF_vars(GProg) /\ WF_vars(BNext)
    /\ \A c \in Cmds : WF_vars(CProg(c))

-----------------------------------------------------------------------------
TypeOK ==
    /\ st \in Status \cup {NONE} /\ path \in Paths \cup {0} /\ keyed \in BOOLEAN
    /\ jr \in [Cmds -> {"none", "running", "completed", "failed"}] /\ old \in [Cmds -> Paths \cup {0}]
    /\ epoch \in Nat /\ disk \in [Paths -> DiskVals] /\ other \subseteq Paths /\ mine \subseteq Paths
    /\ lease \in {"free", "rec", "reg"} \cup Cmds
    /\ boot \in {"claim", "lost", "journals", "flags", "serving"}
    /\ cpc \in [Cmds -> {"idle", "started", "leased", "admitted", "journaled", "begun", "rekey", "rekeyed",
                         "committed", "aborting", "failing", "release", "done"}]
    /\ prev \in [Cmds -> Status \cup {NONE}] /\ pv \in [Cmds -> Status \cup {NONE}] /\ canc \in [Cmds -> BOOLEAN]
    /\ rpc \in {"idle", "listed", "observed", "reap", "again", "claim", "lost", "leased", "reaping", "release"}
    /\ rSt \in Status /\ rPath \in Paths /\ rObs \in Live3
    /\ gpc \in {"idle", "leased", "release"}
    /\ stale \in BOOLEAN /\ gprev \in Status \cup {NONE}

\* The row and its path exist together.
RowHasPath == (st = NONE) <=> (path = 0)

\* The lock of a path has one holder.
Exclusive == mine \cap other = {}

\* The persisted barrier: between a command's maintenance transaction and its cutover, rekey-finish, delete
\* or restore the row reads maintenance (INV-52; E217).
BarrierPersisted == \A c \in Cmds : cpc[c] \in {"begun", "aborting", "rekey", "rekeyed"} => st = "maintenance"

\* INV-48: outside maintenance every entry is keyed under the rule on the row.
KeyedWhenOpen == st \in Open4 => keyed

\* A reachability the reconciler writes was computed from the path the row has, for the row it is written to.
FreshWrite == ~stale

\* Blockers `maintenance` and `recovery_required`: no command opens a journal on such a row.
NoWorkOnBlocked == \A c \in Cmds : cpc[c] = "journaled" => st \notin {"maintenance", "recovery_required"}

\* INV-53, pending_operation: one running journal per Repository.
OneRunning == Cardinality(Running) <= 1

\* A lease is held by an actor that is at work.
LeaseOwned ==
    /\ lease = "rec" <=> rpc \in {"again", "claim", "lost", "leased", "reaping", "release"}
    /\ lease = "reg" <=> gpc \in {"leased", "release"}
    /\ \A c \in Cmds : lease = c <=> cpc[c] \notin {"idle", "started", "done"}

\* The table, cell by cell: what a taken event may do to the reachability.
\* "cutover-end" is path-cutover and maintenance-end in one transaction; "release" is the cell of amendment 086.
Cell(s, e, t) ==
    CASE e = "create"                  -> s = NONE /\ t = "active"
      [] e = "reconcile-present-valid" -> s \in Open4 /\ t = "active"
      [] e = "reconcile-absent"        -> s \in Open4 /\ t = "offline"
      [] e = "reconcile-identity"      -> s \in Open4 /\ t = "identity_error"
      [] e = "ownership-lost"          -> /\ t = "offline"
                                          /\ s \in {"active", "offline"} \/ (Amend088 /\ s \in {"identity_error", "recovery_required"})
      [] e = "maintenance-begin"       -> s \in Live3 /\ t = "maintenance"
      [] e = "path-cutover"            -> s = "maintenance" /\ t = "maintenance"
      [] e = "cutover-end"             -> s = "maintenance" /\ t = "active"
      [] e = "maintenance-end"         -> s = "maintenance" /\ t \in Live3
      [] e = "rekey-finish"            -> s = "maintenance" /\ t = "active"
      [] e = "detach"                  -> t = NONE /\ (IF Amend087 THEN s = "maintenance" ELSE s \in Live3)
      [] e = "crash-restart"           -> s = "maintenance" /\ t = "active"
      [] e = "release"                 -> Amend086 /\ s = "maintenance" /\ t = "active"
      [] e = "handle-open"             -> s = "active" /\ t = s
      [] OTHER                         -> FALSE
Conformance == [][IF ev' = "none" THEN st' = st ELSE Cell(st, ev', st')]_vars

\* maintenance x maintenance-end, "previous value on failure": what the begin replaced.
RestoresPrevious == [][ev' = "maintenance-end" => st' = gprev]_vars

\* A7, E216: nothing writes recovery_required.
NeverRecoveryRequired == [][st' = "recovery_required" => st = "recovery_required"]_vars

\* State `active`: "this process holds the runtime lock": the reconciler writes it only with the lock.
ReconcileActiveOwned == [][ev' = "reconcile-present-valid" => path' \in mine']_vars

\* ... and never for a path whose lock another process holds (two servers on one tree).
NotActiveUnderForeignLock == [][ev' = "reconcile-present-valid" => path' \notin other']_vars

\* No reachability is an end: a maintenance flag leaves.
MaintenanceEnds == (st = "maintenance") ~> (st # "maintenance")
=============================================================================
