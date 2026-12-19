------------------------- MODULE RepositoryActivity -------------------------
(* The machine `repository-activity` (migration/design/machines/
   repository-activity.md): `repositories.activity` and `.pause_reason` of one
   Repository, with the statements of its writers: a holder of the activity
   lease (Asset reprocess, sidecar write: `processing`; cloud import:
   `importing`), the capacity monitor, a lifecycle command (stale-clear,
   maintenance-begin, maintenance-end), startup recovery, a manual resume.
   One action is one View, one look at the disk, one registry call, one write
   transaction (DESIGN 6.1, 6.2) or one crash point.
   Q: = legacy server/internal/catalog/repo/queries/repositories.sql,
   RM: = server/internal/storage/repo_manager.go,
   CG: = server/internal/storage/capacity_guard.go,
   RA: = server/internal/storage/repository_actions.go,
   RR: = server/internal/storage/repo_reconnect.go. *)
EXTENDS Naturals, FiniteSets

CONSTANTS
    Amend091,   \* TRUE: the lease is released by its holder's token, not by the activity's value (amendment 091)
    Amend092,   \* TRUE: the capacity monitor releases a held activity no live holder owns (amendment 092)
    Procs,      \* the holders that take `processing` (strings)
    Imports,    \* the holders that take `importing`
    Cmds,       \* the lifecycle commands (reconnect, detach)
    Act0, Why0, \* the stored activity and pause reason at the start
    MaxEnv, MaxRec, MaxCrash, MaxFault, MaxCancel, MaxMan

ASSUME Amend092 => Amend091     \* the release of 092 compares the token of 091

Holders == Procs \cup Imports
Kind(h) == IF h \in Procs THEN "processing" ELSE "importing"
Held    == {"scanning", "importing", "processing"}
NOBODY  == "none"

VARIABLES
    reach,             \* repositories.reachability as far as a writer of this machine reads or writes it: active, offline, maintenance
    act, why,          \* repositories.activity, repositories.pause_reason
    owner,             \* the holder whose begin wrote the held activity.  With amendment 091 the token column; without it a ghost
    space,             \* the volume: "ok" or "short" (below the safety margin, or read-only)
    hpc, canc,         \* per holder: where it is; its request's deadline has passed
    revoked,           \* ghost, per holder: its lease was taken as the design allows (stale-clear of an unavailable original; the process died)
    lease,             \* the Repository's lifecycle lease (DESIGN 6.6 #2): "free" or a command
    mpc, prev,         \* per command: where it is; the reachability its maintenance-begin replaced
    kpc, kOwn, kAct, kWhy, kReach, kObs,   \* the capacity monitor: where, the row its View read, what the disk said
    boot,              \* "step4", "step6" (DESIGN 8.2), then "serving"
    ev,                \* ghost: the table event the last step took ("none": no event taken)
    nEnv, nRec, nCrash, nFault, nCancel, nMan

cat   == <<reach, act, why, owner>>
hv    == <<hpc, canc>>
cmdv  == <<lease, mpc, prev>>
kv    == <<kpc, kOwn, kAct, kWhy, kReach, kObs>>
count == <<nEnv, nRec, nCrash, nFault, nCancel, nMan>>
vars  == <<cat, space, hv, revoked, cmdv, kv, boot, ev, count>>

Serving    == boot = "serving"
LiveTok(h) == h # NOBODY /\ hpc[h] \in {"entered", "working"}     \* the registry of holders, in memory

Init ==
    /\ reach = "active" /\ act = Act0 /\ why = Why0 /\ owner = NOBODY
    /\ space = "ok"
    /\ hpc = [h \in Holders |-> "idle"] /\ canc = [h \in Holders |-> FALSE]
    /\ revoked = [h \in Holders |-> FALSE]
    /\ lease = "free" /\ mpc = [c \in Cmds |-> "idle"] /\ prev = [c \in Cmds |-> "active"]
    /\ kpc = "idle" /\ kOwn = NOBODY /\ kAct = "idle" /\ kWhy = "" /\ kReach = "active" /\ kObs = "ok"
    /\ boot = "serving" /\ ev = "none"
    /\ nEnv = 0 /\ nRec = 0 /\ nCrash = 0 /\ nFault = 0 /\ nCancel = 0 /\ nMan = 0

-----------------------------------------------------------------------------
(* A holder: BeginRepositoryWork / WriteRepositorySidecar (RM:1233, 1263), a
   cloud import (sync_service.go:576).  It enters the registry, takes the
   lease in one transaction, works, and releases in one transaction on the
   budget Cleanup (DESIGN 6.5). *)

HEnter(h) ==                                \* the request arrives; the holder is in the registry before its begin
    /\ Serving /\ hpc[h] = "idle"
    /\ hpc' = [hpc EXCEPT ![h] = "entered"]
    /\ ev' = "none"
    /\ UNCHANGED <<cat, space, canc, revoked, cmdv, kv, boot, count>>

HBegin(h) ==                                \* one transaction: idle x begin-activity, Q:141-149
    /\ Serving /\ hpc[h] = "entered"
    /\ IF /\ reach = "active"                                               \* B2 the row is reachable (Q:147)
          /\ act = "idle"                                                   \* B1 the compare-and-swap: only from idle (Q:148)
       THEN /\ act' = Kind(h) /\ owner' = h
            /\ hpc' = [hpc EXCEPT ![h] = "working"]
            /\ ev' = "begin-activity"
       ELSE /\ UNCHANGED <<act, owner>>                                     \* refused: ErrRepositoryBusy
            /\ hpc' = [hpc EXCEPT ![h] = "done"]
            /\ ev' = IF act = "idle" THEN "none" ELSE "begin-activity"
    /\ UNCHANGED <<reach, why, space, canc, revoked, cmdv, kv, boot, count>>

HCancel(h) ==                               \* the request's deadline passes; the release is deferred (column `shutdown / cancel`)
    /\ hpc[h] = "working" /\ ~canc[h] /\ nCancel < MaxCancel
    /\ canc' = [canc EXCEPT ![h] = TRUE] /\ nCancel' = nCancel + 1
    /\ ev' = "none"
    /\ UNCHANGED <<cat, space, hpc, revoked, cmdv, kv, boot, nEnv, nRec, nCrash, nFault, nMan>>

HFinish(h) ==                               \* one transaction: x finish-activity(X), Q:173-180; it never pauses (amendment 434)
    /\ Serving /\ hpc[h] = "working"
    /\ TRUE                                                                 \* H3 the release runs on Cleanup, not on the request's deadline
    /\ IF /\ act = Kind(h)                                                  \* F1 only the activity this holder took (Q:180)
          /\ (Amend091 => owner = h)                                        \* F2 only the lease this holder took (amendment 091)
       THEN /\ act' = "idle" /\ why' = "" /\ owner' = NOBODY
       ELSE /\ UNCHANGED <<act, why, owner>>                                \* refused: no row matches; harmless no-op
    /\ ev' = "finish-activity"
    /\ hpc' = [hpc EXCEPT ![h] = "done"]
    /\ UNCHANGED <<reach, space, canc, revoked, cmdv, kv, boot, count>>

HFault(h) ==                                \* the release does not commit: withdrawn after Cleanup, or its body fails (DESIGN 6.1)
    /\ hpc[h] = "working" /\ nFault < MaxFault
    /\ hpc' = [hpc EXCEPT ![h] = "done"] /\ nFault' = nFault + 1
    /\ ev' = "none"
    /\ UNCHANGED <<cat, space, canc, revoked, cmdv, kv, boot, nEnv, nRec, nCrash, nCancel, nMan>>

-----------------------------------------------------------------------------
(* The capacity monitor (loop `capacity-monitor`, DESIGN 8.2 step 8; CG:112-139)
   and the pre-write check of an upload (CG:55-71), which takes the same
   event.  A pass is a View, a look at the disk, and one transaction. *)

Orphan ==
    /\ Amend092 /\ kAct \in Held
    /\ ~LiveTok(kOwn)                                                       \* K5 only a lease whose holder is gone is released

KList ==                                    \* View: CG:113
    /\ Serving /\ kpc = "idle"
    /\ kReach' = reach /\ kAct' = act /\ kWhy' = why /\ kOwn' = owner /\ kpc' = "listed"
    /\ ev' = "none"
    /\ UNCHANGED <<cat, space, hv, revoked, cmdv, kObs, boot, count>>

KOrphan ==                                  \* amendment 092: the row is held and the registry has no live holder for its token
    /\ kpc = "listed" /\ Orphan
    /\ kpc' = "reap"
    /\ ev' = "none"
    /\ UNCHANGED <<cat, space, hv, revoked, cmdv, kOwn, kAct, kWhy, kReach, kObs, boot, count>>

KSkip ==                                    \* a row that is not active is skipped: CG:118-120
    /\ kpc = "listed" /\ ~Orphan /\ kReach # "active"
    /\ kpc' = "idle"
    /\ ev' = "none"
    /\ UNCHANGED <<cat, space, hv, revoked, cmdv, kOwn, kAct, kWhy, kReach, kObs, boot, count>>

KLook ==                                    \* hostfs.InspectPath: CG:121-122
    /\ kpc = "listed" /\ ~Orphan /\ kReach = "active"
    /\ kObs' = space
    /\ IF space = "short"
       THEN kpc' = "pause"                                                  \* K6 every pass that finds the volume short takes capacity-short (amendment 434)
       ELSE IF kAct = "paused" /\ kWhy = "low_space"
            THEN kpc' = "resume"
            ELSE kpc' = "idle"
    /\ ev' = "none"
    /\ UNCHANGED <<cat, space, hv, revoked, cmdv, kOwn, kAct, kWhy, kReach, boot, count>>

KPause ==                                   \* one transaction: x capacity-short, Q:120-128; over a held activity nothing is written or kept (amendment 434)
    /\ kpc = "pause"
    /\ IF reach = "active"                                                  \* K2 only an active row is paused for low space (Q:126)
       THEN IF act = "idle"                                                 \* K1 the low-space pause is taken only from idle (E203)
            THEN act' = "paused" /\ why' = "low_space"
            ELSE UNCHANGED <<act, why>>
       ELSE UNCHANGED <<act, why>>
    /\ kpc' = "idle"
    /\ ev' = IF reach = "active" THEN "capacity-short" ELSE "none"
    /\ UNCHANGED <<reach, owner, space, hv, revoked, cmdv, kOwn, kAct, kWhy, kReach, kObs, boot, count>>

KResume ==                                  \* one transaction: x capacity-recovered, Q:130-139
    /\ kpc = "resume"
    /\ IF /\ reach = "active" /\ act = "paused"
          /\ why = "low_space"                                              \* K3 only a low-space pause is resumed (Q:138)
       THEN act' = "idle" /\ why' = ""
       ELSE UNCHANGED <<act, why>>
    /\ kpc' = "idle"
    /\ ev' = IF reach = "active" THEN "capacity-recovered" ELSE "none"
    /\ UNCHANGED <<reach, owner, space, hv, revoked, cmdv, kOwn, kAct, kWhy, kReach, kObs, boot, count>>

KReap ==                                    \* amendment 092, one transaction: held x stale-clear -> idle in the running process
    /\ kpc = "reap"
    /\ IF /\ act \in Held
          /\ owner = kOwn                                                   \* K4 only the lease the pass listed (the token of amendment 091)
       THEN act' = "idle" /\ why' = "" /\ owner' = NOBODY /\ ev' = "stale-clear"
       ELSE UNCHANGED <<act, why, owner>> /\ ev' = "none"
    /\ kpc' = "idle"
    /\ UNCHANGED <<reach, space, hv, revoked, cmdv, kOwn, kAct, kWhy, kReach, kObs, boot, count>>

KStep == KList \/ KOrphan \/ KSkip \/ KLook \/ KPause \/ KResume \/ KReap

-----------------------------------------------------------------------------
(* A lifecycle command (reconnect, detach) under the Repository's lease:
   admission (a View), the stale-clear, maintenance-begin, maintenance-end
   (RM:960-1030; RR:240-290).  Its journal, barrier and cutover are in
   specs/repository-reachability/ and specs/repository-access-barrier/. *)

CStart(c) ==                                \* AcquireLifecycle
    /\ Serving /\ mpc[c] = "idle" /\ lease = "free"
    /\ lease' = c /\ mpc' = [mpc EXCEPT ![c] = "leased"]
    /\ ev' = "none"
    /\ UNCHANGED <<cat, space, hv, revoked, prev, kv, boot, count>>

CAdmit(c) ==                                \* the action policy on a View: RA:162-187
    /\ mpc[c] = "leased"
    /\ mpc' = [mpc EXCEPT ![c] =
                 IF /\ reach # "maintenance"
                    /\ (act = "idle" \/ reach = "offline")                  \* C1 an activity is stale only when the original is positively unavailable (RA:183-187)
                 THEN IF act = "idle" THEN "begin" ELSE "clear"
                 ELSE "release"]
    /\ ev' = "none"
    /\ UNCHANGED <<cat, space, hv, revoked, lease, prev, kv, boot, count>>

CClear(c) ==                                \* one transaction: x stale-clear -> idle, RM:966-974; RR:246-253
    /\ mpc[c] = "clear"
    /\ act' = "idle" /\ why' = "" /\ owner' = NOBODY
    /\ revoked' = [h \in Holders |-> revoked[h] \/ (h = owner /\ reach = "offline")]
    /\ mpc' = [mpc EXCEPT ![c] = "begin"]
    /\ ev' = IF act = "idle" THEN "none" ELSE "stale-clear"
    /\ UNCHANGED <<reach, space, hv, lease, prev, kv, boot, count>>

CBegin(c) ==                                \* one transaction: x maintenance-begin, Q:151-160
    /\ mpc[c] = "begin"
    /\ IF /\ reach # "maintenance"
          /\ act = "idle"                                                   \* C2 maintenance begins only from idle (Q:159)
       THEN /\ prev' = [prev EXCEPT ![c] = reach]
            /\ reach' = "maintenance" /\ act' = "paused" /\ why' = "maintenance"
            /\ mpc' = [mpc EXCEPT ![c] = "held"]
       ELSE /\ UNCHANGED <<prev, reach, act, why>>                          \* refused: ErrRepositoryBusy "has active work"
            /\ mpc' = [mpc EXCEPT ![c] = "release"]
    /\ ev' = "maintenance-begin"
    /\ UNCHANGED <<owner, space, hv, revoked, lease, kv, boot, count>>

CEnd(c) ==                                  \* one transaction: paused/maintenance x maintenance-end, Q:162-171
    /\ mpc[c] = "held"
    /\ IF reach = "maintenance" /\ act = "paused"
       THEN /\ reach' \in {"active", prev[c]}                               \* the cutover, or the restore of a failed command
            /\ act' = "idle" /\ why' = ""
       ELSE UNCHANGED <<reach, act, why>>
    /\ mpc' = [mpc EXCEPT ![c] = "release"]
    /\ ev' = "maintenance-end"
    /\ UNCHANGED <<owner, space, hv, revoked, lease, prev, kv, boot, count>>

CRelease(c) ==
    /\ mpc[c] = "release"
    /\ lease' = "free" /\ mpc' = [mpc EXCEPT ![c] = "done"]
    /\ ev' = "none"
    /\ UNCHANGED <<cat, space, hv, revoked, prev, kv, boot, count>>

CStep(c) == CAdmit(c) \/ CClear(c) \/ CBegin(c) \/ CEnd(c) \/ CRelease(c)

-----------------------------------------------------------------------------
(* What stands beside the machine. *)

Rec ==                                      \* the storage reconciler, under the lease: the original goes away or comes back
    /\ Serving /\ lease = "free" /\ reach \in {"active", "offline"} /\ nRec < MaxRec
    /\ reach' = IF reach = "active" THEN "offline" ELSE "active"
    /\ nRec' = nRec + 1
    /\ ev' = "none"
    /\ UNCHANGED <<act, why, owner, space, hv, revoked, cmdv, kv, boot, nEnv, nCrash, nFault, nCancel, nMan>>

Env ==                                      \* the volume fills, or room is made
    /\ nEnv < MaxEnv
    /\ space' = IF space = "ok" THEN "short" ELSE "ok"
    /\ nEnv' = nEnv + 1
    /\ ev' = "none"
    /\ UNCHANGED <<cat, hv, revoked, cmdv, kv, boot, nRec, nCrash, nFault, nCancel, nMan>>

Manual ==                                   \* x manual-pause / resume: a stored paused / manual can only be resumed (E201, E205)
    /\ Serving /\ nMan < MaxMan
    /\ IF /\ act = "paused"
          /\ why = "manual"                                                 \* U1 a pause is cleared only by the event of its own reason (E205)
       THEN act' = "idle" /\ why' = ""
       ELSE UNCHANGED <<act, why>>
    /\ nMan' = nMan + 1
    /\ ev' = "manual-resume"
    /\ UNCHANGED <<reach, owner, space, hv, revoked, cmdv, kv, boot, nEnv, nRec, nCrash, nFault, nCancel>>

Crash ==                                    \* the process dies at any step; holders, commands and the pass are gone
    /\ Serving /\ nCrash < MaxCrash
    /\ hpc' = [h \in Holders |-> IF hpc[h] \in {"entered", "working"} THEN "dead" ELSE hpc[h]]
    /\ revoked' = [h \in Holders |-> revoked[h] \/ hpc[h] = "working"]
    /\ mpc' = [c \in Cmds |-> IF mpc[c] = "idle" THEN "idle" ELSE "done"] /\ lease' = "free"
    /\ kpc' = "idle"
    /\ boot' = "step4" /\ nCrash' = nCrash + 1
    /\ ev' = "none"
    /\ UNCHANGED <<cat, space, canc, prev, kOwn, kAct, kWhy, kReach, kObs, nEnv, nRec, nFault, nCancel, nMan>>

BMaint ==                                   \* startup step 4: paused/maintenance x crash-restart -> idle (lifecycle_operation.go:772-775)
    /\ boot = "step4"
    /\ IF reach = "maintenance"
       THEN reach' = "active" /\ act' = "idle" /\ why' = "" /\ ev' = "crash-restart"
       ELSE UNCHANGED <<reach, act, why>> /\ ev' = "none"
    /\ boot' = "step6"
    /\ UNCHANGED <<owner, space, hv, revoked, cmdv, kv, count>>

BActivity ==                                \* startup step 6: scanning, importing, processing x crash-restart -> idle (E202, A8)
    /\ boot = "step6"
    /\ IF act \in {"scanning", "importing",
                   "processing"}                                            \* S1 processing is reset as importing is (E202)
       THEN act' = "idle" /\ why' = "" /\ owner' = NOBODY
       ELSE UNCHANGED <<act, why, owner>>
    /\ boot' = "serving"
    /\ ev' = "crash-restart"
    /\ UNCHANGED <<reach, space, hv, revoked, cmdv, kv, count>>

Next ==
    \/ \E h \in Holders : HEnter(h) \/ HBegin(h) \/ HCancel(h) \/ HFinish(h) \/ HFault(h)
    \/ KStep
    \/ \E c \in Cmds : CStart(c) \/ CStep(c)
    \/ Rec \/ Env \/ Manual \/ Crash \/ BMaint \/ BActivity

Spec == Init /\ [][Next]_vars

Fair ==
    /\ \A h \in Holders : WF_vars(HBegin(h)) /\ WF_vars(HFinish(h))
    /\ WF_vars(KStep)
    /\ \A c \in Cmds : WF_vars(CStep(c))
    /\ WF_vars(BMaint \/ BActivity)

LiveSpec == Spec /\ Fair

-----------------------------------------------------------------------------
(* The table of migration/design/machines/repository-activity.md, cell by cell. *)

I == <<"idle", "">>
S == <<"scanning", "">>
M == <<"importing", "">>
P == <<"processing", "">>
L == <<"paused", "low_space">>
T == <<"paused", "maintenance">>
U == <<"paused", "manual">>
States == {I, S, M, P, L, T, U}

Table(s, e) ==
    CASE e = "begin-activity"     -> IF s = I THEN {P, M} ELSE {s}
      [] e = "finish-activity"    -> IF s \in {S, M, P} THEN {I, s} ELSE {s}
      [] e = "stale-clear"        -> IF s = I THEN {s} ELSE {I}
      [] e = "crash-restart"      -> IF s \in {L, U} THEN {s} ELSE {I}
      [] e = "capacity-short"     -> IF s = I THEN {L} ELSE {s}
      [] e = "capacity-recovered" -> IF s = L THEN {I} ELSE {s}
      [] e = "maintenance-begin"  -> IF s = I THEN {T} ELSE {s}
      [] e = "maintenance-end"    -> IF s \in {T, L} THEN {I, U} ELSE {s}
      [] e = "manual-resume"      -> IF s = U THEN {I} ELSE {s}
      [] OTHER                    -> {}

Allowed(s, e) == Table(s, e)

Working == {h \in Holders : hpc[h] = "working" /\ ~revoked[h]}

TypeOK ==
    /\ reach \in {"active", "offline", "maintenance"}
    /\ <<act, why>> \in States
    /\ owner \in Holders \cup {NOBODY}
    /\ space \in {"ok", "short"}
    /\ hpc \in [Holders -> {"idle", "entered", "working", "done", "dead"}]
    /\ canc \in [Holders -> BOOLEAN] /\ revoked \in [Holders -> BOOLEAN]
    /\ lease \in Cmds \cup {"free"}
    /\ mpc \in [Cmds -> {"idle", "leased", "clear", "begin", "held", "release", "done"}]
    /\ prev \in [Cmds -> {"active", "offline"}]
    /\ kpc \in {"idle", "listed", "pause", "resume", "reap"}
    /\ boot \in {"step4", "step6", "serving"}

\* The two columns are one machine: a reason only while paused.
ReasonOnlyPaused == (why # "") <=> (act = "paused")
\* The maintenance pause and the maintenance reachability are written together.
MaintenancePair == (act = "paused" /\ why = "maintenance") <=> (reach = "maintenance")
\* The lease is exclusive: one holder at work, and none under a maintenance pause.
Exclusive == Cardinality(Working) <= 1 /\ (why = "maintenance" => Working = {})
\* The token names the holder of the activity the row reads.
OwnerHeld == owner # NOBODY => act = Kind(owner)
\* The lease of a holder at work is on the row.
LeaseOnRow == \A h \in Working : act = Kind(h) /\ owner = h

Conformance ==
    [][IF ev' = "none" THEN <<act', why'>> = <<act, why>>
       ELSE <<act', why'>> \in Allowed(<<act, why>>, ev')]_vars
\* The input's guard of BeginRepositoryActivity (Q:147): an activity begins only on an active row.
BeginOnlyActive == [][(ev' = "begin-activity" /\ act' # act) => reach = "active"]_vars
\* E201: no manual pause is written.
NeverManual == [][why' = "manual" => why = "manual"]_vars
\* A held activity leaves (A8; the shape of I-1).
ActivityEnds == (act \in Held) ~> (act \notin Held)
\* E203, amendment 434: a low-space pause skipped over a held activity is taken again by a later pass once the row
\* is idle, unless the volume has room again, the row is held again or is no longer active.
PauseRederived ==
    (space = "short" /\ reach = "active" /\ act = "idle")
        ~> (act = "paused" \/ act \in Held \/ space = "ok" \/ reach # "active")
=============================================================================
