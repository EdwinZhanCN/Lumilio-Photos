------------------------------ MODULE RuntimeStorageOwnership ------------------------------
(***************************************************************************)
(* runtime-storage-ownership: the path claims of `repofs/access` (DESIGN   *)
(* 6.6, resource 1), an OS advisory lock on the lock file of a tree, held  *)
(* by one process per tree, kept in one `cell.Cell` per process: the map   *)
(* key -> identity of the lock file held.  Two server processes on one     *)
(* disk (each with its own catalog), the lifecycle operations that claim   *)
(* (attach, create, reconnect) and release (detach) beside the lifecycle   *)
(* lease of the Repository, boot (acquire-all), shutdown (release-all), a  *)
(* crash (the OS drops the locks), an external move of a tree.             *)
(*                                                                         *)
(* One action is one `cell.Do` (a claim, a release), one wait that         *)
(* returns (a lease), one catalog transaction, one file-system step, or a  *)
(* crash.  RO: = legacy server/internal/storage/runtime_storage_ownership.go*)
(***************************************************************************)
EXTENDS Naturals, FiniteSets, Sequences

CONSTANTS
    Scenario,    \* which processes, paths, trees and operations (Sc below)
    Amend126,    \* remedy of amendment 126: the claim is taken under the lease of the Repository
    Amend127,    \* remedy of amendment 127: an operation that took a claim and fails releases it
    Deadlines,   \* a lease wait or a writer transaction may run out of its deadline
    MaxCrash,    \* crashes of either process, in all
    MaxBoot,     \* generations per process (the first boot counts)
    MaxMoves     \* external renames of a tree to an empty path

Servers == {"s1", "s2"}
None == 0

(* Scenarios.  at: the tree at each path (0: none).  reg: per process, the  *)
(* Repository id registered (active) at each path in its catalog.           *)
Sc ==
  CASE Scenario = "detach" ->
        [np |-> 1, nt |-> 1, dat |-> <<1>>,
         dreg |-> [s1 |-> <<1>>, s2 |-> <<0>>],
         ops |-> << [s |-> "s1", k |-> "detach", p |-> 1, q |-> 0],
                    [s |-> "s1", k |-> "attach", p |-> 1, q |-> 0],
                    [s |-> "s2", k |-> "attach", p |-> 1, q |-> 0] >>]
    [] Scenario = "move" ->
        [np |-> 2, nt |-> 1, dat |-> <<1, 0>>,
         dreg |-> [s1 |-> <<1, 0>>, s2 |-> <<0, 0>>],
         ops |-> << [s |-> "s1", k |-> "reconnect", p |-> 1, q |-> 2],
                    [s |-> "s2", k |-> "attach", p |-> 2, q |-> 0],
                    [s |-> "s1", k |-> "detach", p |-> 2, q |-> 0] >>]
    [] Scenario = "create" ->
        [np |-> 1, nt |-> 2, dat |-> <<0>>,
         dreg |-> [s1 |-> <<0>>, s2 |-> <<0>>],
         ops |-> << [s |-> "s1", k |-> "create", p |-> 1, q |-> 0],
                    [s |-> "s1", k |-> "create", p |-> 1, q |-> 0],
                    [s |-> "s2", k |-> "attach", p |-> 1, q |-> 0] >>]
    [] Scenario = "cross" ->
        [np |-> 2, nt |-> 2, dat |-> <<1, 2>>,
         dreg |-> [s1 |-> <<1, 0>>, s2 |-> <<0, 2>>],
         ops |-> << [s |-> "s1", k |-> "attach", p |-> 2, q |-> 0],
                    [s |-> "s2", k |-> "attach", p |-> 1, q |-> 0] >>]

Paths == 1..Sc.np
Trees == 1..Sc.nt
Ops   == 1..Len(Sc.ops)
Op(o)   == Sc.ops[o]
Srv(o)  == Op(o).s
Kind(o) == Op(o).k
CPath(o) == IF Kind(o) = "reconnect" THEN Op(o).q ELSE Op(o).p   \* the path the operation claims
Keys == ({"t"} \X Trees) \cup ({"p"} \X Paths)   \* lease keys: a Repository id; a create's target path (096 a)

VARIABLES
    phase,   \* per process: "down", "boot" (startup step 3), "up" (serving)
    on,      \* per process: ownershipOn
    own,     \* per process: key (path) -> identity of the lock file held (None: key not in the map)
    lk,      \* per lock file: the process holding its OS lock, or "none"
    at,      \* per path: the tree (with its marker id and lock file) on disk
    born,    \* the trees that exist or existed (a create takes a fresh one)
    reg,     \* per process, per path: "none", "active", "offline" (its catalog)
    rid,     \* per process, per path: the registered Repository id
    todo,    \* per process: the boot claims still to make, ascending path order
    st,      \* per operation: "idle", "run", "undo", "done", "failed", "dead"
    pc,      \* per operation: index into Steps
    tid,     \* per operation: the Repository id it works on (its lease key)
    made,    \* per operation: the identity its claim took (unclaimed -> held), or None
    passed,  \* per operation: its claim succeeded
    created, \* per operation: a create made the directory
    lease,   \* per process, per key: the operation holding the lifecycle lease
    cell,    \* per process: an operation waiting inside the ownership cell (never, but in mutant M07)
    ev,      \* ghost: <<event, process, identities>> of the last step
    crashes, boots, moves

vars == <<phase, on, own, lk, at, born, reg, rid, todo, st, pc, tid, made, passed, created,
          lease, cell, ev, crashes, boots, moves>>
opv  == <<st, pc, tid, made, passed, created>>

Steps(o) ==
  CASE Kind(o) \in {"attach", "reconnect"} ->
         IF Amend126 THEN <<"lease", "claim", "commit", "unlease">>
                     ELSE <<"claim", "lease", "commit", "unlease">>      \* DESIGN 6.6: 1 before 2
    [] Kind(o) = "detach" -> <<"lease", "commit", "release", "unlease">>
    [] Kind(o) = "create" -> <<"lease", "prepare", "claim", "commit", "unlease">>
Cur(o) == Steps(o)[pc[o]]
LKey(o) == IF Kind(o) = "create" THEN <<"p", Op(o).p>> ELSE <<"t", tid[o]>>

SortedSeq(S) == [i \in 1..Cardinality(S) |-> CHOOSE x \in S : Cardinality({y \in S : y < x}) = i - 1]

-----------------------------------------------------------------------------
(* The claim: one cell.Do (RO:112-154), the lock call is one try (DESIGN 6.6). *)

Outcome(s, p) ==
  IF ~on[s] THEN "off"                                                    \* RO:116-118
  ELSE IF own[s][p] # None THEN "key"                                     \* G1 RO:121-123
  ELSE IF at[p] = None THEN "nofile"
  ELSE IF \E q \in Paths : own[s][q] = at[p] THEN "follow"                \* G2 same file RO:125-137
  ELSE IF lk[at[p]] = "none" THEN "take"                                  \* G3 RO:144-146
  ELSE "contended"

Ok(oc) == oc \in {"off", "key", "follow", "take"}
FollowFrom(s, p) == CHOOSE q \in Paths : own[s][q] = at[p]

ClaimOwn(s, p, oc) ==
  CASE oc = "take"   -> [own EXCEPT ![s][p] = at[p]]
    [] oc = "follow" -> [own EXCEPT ![s][FollowFrom(s, p)] = None, ![s][p] = at[p]]   \* F1
    [] OTHER         -> own
ClaimLk(s, p, oc) == IF oc = "take" THEN [lk EXCEPT ![at[p]] = s] ELSE lk
ClaimEv(s, p, oc) ==
  CASE oc = "off"       -> <<"claim", s, IF at[p] = None THEN {} ELSE {at[p]}>>
    [] oc = "key"       -> <<"claim", s, {own[s][p]}>>
    [] oc = "follow"    -> <<"follow-moved-tree", s, {at[p]}>>
    [] oc = "take"      -> <<"claim", s, {at[p]}>>
    [] oc = "contended" -> <<"claim-contended", s, {at[p]}>>
    [] OTHER            -> <<"claim-contended", s, {}>>

TryOnce == TRUE                        \* T1: the claim never waits (DESIGN 6.6 #1 "no: try once"; 6.4)

-----------------------------------------------------------------------------

Init ==
    /\ phase = [s \in Servers |-> "down"]
    /\ on = [s \in Servers |-> FALSE]
    /\ own = [s \in Servers |-> [p \in Paths |-> None]]
    /\ lk = [t \in Trees |-> "none"]
    /\ at = [p \in Paths |-> Sc.dat[p]]
    /\ born = {Sc.dat[p] : p \in Paths} \ {None}
    /\ reg = [s \in Servers |-> [p \in Paths |-> IF Sc.dreg[s][p] # None THEN "active" ELSE "none"]]
    /\ rid = [s \in Servers |-> [p \in Paths |-> Sc.dreg[s][p]]]
    /\ todo = [s \in Servers |-> <<>>]
    /\ st = [o \in Ops |-> "idle"]
    /\ pc = [o \in Ops |-> 1]
    /\ tid = [o \in Ops |-> None]
    /\ made = [o \in Ops |-> None]
    /\ passed = [o \in Ops |-> FALSE]
    /\ created = [o \in Ops |-> FALSE]
    /\ lease = [s \in Servers |-> [k \in Keys |-> None]]
    /\ cell = [s \in Servers |-> None]
    /\ ev = <<"init", "env", {}>>
    /\ crashes = 0 /\ boots = [s \in Servers |-> 0] /\ moves = 0

(* acquire-all, first statement (RO:22-30): ownership on, map created; the  *)
(* claims follow one cell.Do each, active rows whose directory exists, by path. *)
Boot(s) ==
    /\ phase[s] = "down" /\ boots[s] < MaxBoot
    /\ phase' = [phase EXCEPT ![s] = "boot"]
    /\ on' = [on EXCEPT ![s] = TRUE]
    /\ own' = [own EXCEPT ![s] = [p \in Paths |-> None]]
    /\ todo' = [todo EXCEPT ![s] = SortedSeq({p \in Paths : reg[s][p] = "active" /\ at[p] # None})]
    /\ boots' = [boots EXCEPT ![s] = @ + 1]
    /\ ev' = <<"acquire-all", s, Trees>>
    /\ UNCHANGED <<lk, at, born, reg, rid, opv, lease, cell, crashes, moves>>

(* One boot claim: one immediate try (RO:60-66); a contended path is written *)
(* offline and boot continues (RO:67-76), here in the same step.            *)
BootClaim(s) ==
    /\ phase[s] = "boot" /\ todo[s] # <<>> /\ cell[s] = None
    /\ LET p == Head(todo[s])
           oc == Outcome(s, p)
       IN /\ own' = ClaimOwn(s, p, oc)
          /\ lk' = ClaimLk(s, p, oc)
          /\ reg' = IF Ok(oc) THEN reg ELSE [reg EXCEPT ![s][p] = "offline"]     \* B1
          /\ ev' = ClaimEv(s, p, oc)
    /\ todo' = [todo EXCEPT ![s] = Tail(@)]
    /\ UNCHANGED <<phase, on, at, born, rid, opv, lease, cell, crashes, boots, moves>>

BootDone(s) ==
    /\ phase[s] = "boot" /\ todo[s] = <<>>
    /\ phase' = [phase EXCEPT ![s] = "up"]
    /\ ev' = <<"none", s, {}>>
    /\ UNCHANGED <<on, own, lk, at, born, reg, rid, todo, opv, lease, cell, crashes, boots, moves>>

Running(o) == st[o] \in {"run", "undo"}

(* release-all at the end of a generation, after the operations have ended  *)
(* (DESIGN 8.3): every lock released, map dropped, ownership off (RO:156-170). *)
Stop(s) ==
    /\ phase[s] = "up" /\ cell[s] = None
    /\ \A o \in Ops : Srv(o) = s => ~Running(o)
    /\ phase' = [phase EXCEPT ![s] = "down"]
    /\ on' = [on EXCEPT ![s] = FALSE]
    /\ own' = [own EXCEPT ![s] = [p \in Paths |-> None]]
    /\ lk' = [t \in Trees |-> IF lk[t] = s THEN "none" ELSE lk[t]]                    \* R1
    /\ ev' = <<"release-all", s, Trees>>
    /\ UNCHANGED <<at, born, reg, rid, todo, opv, lease, cell, crashes, boots, moves>>

(* The process dies: the OS drops its advisory locks; nothing in memory survives. *)
Crash(s) ==
    /\ phase[s] # "down" /\ crashes < MaxCrash
    /\ phase' = [phase EXCEPT ![s] = "down"]
    /\ on' = [on EXCEPT ![s] = FALSE]
    /\ own' = [own EXCEPT ![s] = [p \in Paths |-> None]]
    /\ lk' = [t \in Trees |-> IF lk[t] = s THEN "none" ELSE lk[t]]
    /\ st' = [o \in Ops |-> IF Srv(o) = s /\ Running(o) THEN "dead" ELSE st[o]]
    /\ lease' = [lease EXCEPT ![s] = [k \in Keys |-> None]]
    /\ cell' = [cell EXCEPT ![s] = None]
    /\ todo' = [todo EXCEPT ![s] = <<>>]
    /\ crashes' = crashes + 1
    /\ ev' = <<"process-exit", s, Trees>>
    /\ UNCHANGED <<at, born, reg, rid, pc, tid, made, passed, created, boots, moves>>

(* An operation is called: its first View (marker read, catalog read).      *)
Start(o) ==
    LET s == Srv(o)
        p == Op(o).p
        ok == CASE Kind(o) = "attach"    -> at[p] # None
                [] Kind(o) = "detach"    -> reg[s][p] # "none"
                [] Kind(o) = "reconnect" -> reg[s][p] # "none" /\ at[Op(o).q] # None
                [] OTHER                 -> TRUE
        t == CASE Kind(o) = "attach" -> at[p]
               [] Kind(o) = "create" -> None
               [] OTHER              -> rid[s][p]
    IN /\ st[o] = "idle" /\ phase[s] = "up"
       /\ st' = [st EXCEPT ![o] = IF ok THEN "run" ELSE "failed"]
       /\ tid' = [tid EXCEPT ![o] = IF ok THEN t ELSE None]
       /\ ev' = <<"none", s, {}>>
       /\ UNCHANGED <<phase, on, own, lk, at, born, reg, rid, todo, pc, made, passed, created,
                      lease, cell, crashes, boots, moves>>

(* The lifecycle lease of the Repository (exclusive; DESIGN 6.6 #2): the wait returns. *)
TakeLease(o) ==
    LET s == Srv(o) IN
    /\ st[o] = "run" /\ Cur(o) = "lease" /\ lease[s][LKey(o)] = None
    /\ lease' = [lease EXCEPT ![s][LKey(o)] = o]
    /\ pc' = [pc EXCEPT ![o] = @ + 1]
    /\ ev' = <<"none", s, {}>>
    /\ UNCHANGED <<phase, on, own, lk, at, born, reg, rid, todo, st, tid, made, passed, created,
                   cell, crashes, boots, moves>>

LeaseTimeout(o) ==
    LET s == Srv(o) IN
    /\ Deadlines /\ st[o] = "run" /\ Cur(o) = "lease" /\ lease[s][LKey(o)] \notin {None, o}
    /\ st' = [st EXCEPT ![o] = "undo"]
    /\ ev' = <<"none", s, {}>>
    /\ UNCHANGED <<phase, on, own, lk, at, born, reg, rid, todo, pc, tid, made, passed, created,
                   lease, cell, crashes, boots, moves>>

Claim(o) ==
    LET s == Srv(o)
        p == CPath(o)
        oc == Outcome(s, p)
    IN /\ st[o] = "run" /\ Cur(o) = "claim" /\ cell[s] \in {None, o}
       /\ (cell[s] = o => Ok(oc))
       /\ IF Ok(oc)
            THEN /\ own' = ClaimOwn(s, p, oc)
                 /\ lk' = ClaimLk(s, p, oc)
                 /\ ev' = ClaimEv(s, p, oc)
                 /\ cell' = [cell EXCEPT ![s] = None]
                 /\ pc' = [pc EXCEPT ![o] = @ + 1]
                 /\ passed' = [passed EXCEPT ![o] = TRUE]
                 /\ made' = [made EXCEPT ![o] = IF oc = "take" THEN at[p] ELSE None]
                 /\ UNCHANGED st
            ELSE IF TryOnce \/ oc = "nofile"
            THEN /\ st' = [st EXCEPT ![o] = "undo"]
                 /\ ev' = ClaimEv(s, p, oc)
                 /\ UNCHANGED <<own, lk, cell, pc, passed, made>>
            ELSE \* the old Acquire: wait for the other process inside ownershipMu (RO:139-146)
                 /\ cell' = [cell EXCEPT ![s] = o]
                 /\ ev' = <<"none", s, {}>>
                 /\ UNCHANGED <<own, lk, st, pc, passed, made>>
       /\ UNCHANGED <<phase, on, at, born, reg, rid, todo, tid, created, lease, crashes, boots, moves>>

(* create: prepare the target (absent: mkdir, which makes a fresh tree and its lock file). *)
Prepare(o) ==
    LET s == Srv(o)
        p == Op(o).p
        free == Trees \ born
    IN /\ st[o] = "run" /\ Cur(o) = "prepare"
       /\ IF at[p] = None /\ free # {}
            THEN LET t == CHOOSE x \in free : \A y \in free : x <= y IN
                 /\ at' = [at EXCEPT ![p] = t]
                 /\ born' = born \cup {t}
                 /\ tid' = [tid EXCEPT ![o] = t]
                 /\ created' = [created EXCEPT ![o] = TRUE]
                 /\ pc' = [pc EXCEPT ![o] = @ + 1]
                 /\ UNCHANGED st
            ELSE /\ st' = [st EXCEPT ![o] = "undo"]
                 /\ UNCHANGED <<at, born, tid, created, pc>>
       /\ ev' = <<"none", s, {}>>
       /\ UNCHANGED <<phase, on, own, lk, reg, rid, todo, made, passed, lease, cell, crashes, boots, moves>>

(* The operation's write transaction, with its View inside (DESIGN 6.2). *)
Commit(o) ==
    LET s == Srv(o)
        p == Op(o).p
        q == Op(o).q
        ok == CASE Kind(o) \in {"attach", "create"} -> reg[s][p] = "none" /\ at[p] = tid[o]
                [] Kind(o) = "detach"    -> reg[s][p] # "none"
                [] Kind(o) = "reconnect" -> reg[s][p] # "none" /\ reg[s][q] = "none" /\ at[q] = rid[s][p]
    IN /\ st[o] = "run" /\ Cur(o) = "commit"
       /\ IF ok
            THEN /\ reg' = CASE Kind(o) \in {"attach", "create"} -> [reg EXCEPT ![s][p] = "active"]
                             [] Kind(o) = "detach" -> [reg EXCEPT ![s][p] = "none"]
                             [] OTHER -> [reg EXCEPT ![s][p] = "none", ![s][q] = "active"]
                 /\ rid' = CASE Kind(o) \in {"attach", "create"} -> [rid EXCEPT ![s][p] = tid[o]]
                             [] Kind(o) = "detach" -> [rid EXCEPT ![s][p] = None]
                             [] OTHER -> [rid EXCEPT ![s][p] = None, ![s][q] = rid[s][p]]
                 /\ pc' = [pc EXCEPT ![o] = @ + 1]
                 /\ UNCHANGED st
            ELSE /\ st' = [st EXCEPT ![o] = "undo"]
                 /\ UNCHANGED <<reg, rid, pc>>
       /\ ev' = <<"none", s, {}>>
       /\ UNCHANGED <<phase, on, own, lk, at, born, todo, tid, made, passed, created, lease, cell,
                      crashes, boots, moves>>

CommitFail(o) ==
    /\ Deadlines /\ st[o] = "run" /\ Cur(o) = "commit"
    /\ st' = [st EXCEPT ![o] = "undo"]
    /\ ev' = <<"none", Srv(o), {}>>
    /\ UNCHANGED <<phase, on, own, lk, at, born, reg, rid, todo, pc, tid, made, passed, created,
                   lease, cell, crashes, boots, moves>>

(* detach: the claim of the path is released (E243, the added column `detach`). *)
Release(o) ==
    LET s == Srv(o)
        p == Op(o).p
        h == own[s][p]
    IN /\ st[o] = "run" /\ Cur(o) = "release" /\ cell[s] = None
       /\ IF h # None                                                                \* D1
            THEN /\ own' = [own EXCEPT ![s][p] = None]
                 /\ lk' = [lk EXCEPT ![h] = "none"]
                 /\ ev' = <<"detach", s, {h}>>
            ELSE /\ ev' = <<"detach", s, IF h # None THEN {h} ELSE {tid[o]}>>
                 /\ UNCHANGED <<own, lk>>
       /\ pc' = [pc EXCEPT ![o] = @ + 1]
       /\ UNCHANGED <<phase, on, at, born, reg, rid, todo, st, tid, made, passed, created, lease,
                      cell, crashes, boots, moves>>

Unlease(o) ==
    LET s == Srv(o) IN
    /\ st[o] = "run" /\ Cur(o) = "unlease"
    /\ lease' = [lease EXCEPT ![s][LKey(o)] = None]
    /\ st' = [st EXCEPT ![o] = "done"]
    /\ ev' = <<"none", s, {}>>
    /\ UNCHANGED <<phase, on, own, lk, at, born, reg, rid, todo, pc, tid, made, passed, created,
                   cell, crashes, boots, moves>>

(* A failed operation's undo under its lease: a create removes the directory  *)
(* it made (repo_manager.go:801-818); with 127 the claim it took is released;  *)
(* then the lease is returned.  One step.                                      *)
Undo(o) ==
    LET s == Srv(o)
        p == Op(o).p
        c == CPath(o)
        rel == Amend127 /\ made[o] # None /\ own[s][c] = made[o]
    IN /\ st[o] = "undo" /\ cell[s] = None
       /\ at' = IF created[o] /\ at[p] = tid[o] THEN [at EXCEPT ![p] = None] ELSE at
       /\ own' = IF rel THEN [own EXCEPT ![s][c] = None] ELSE own
       /\ lk' = IF rel THEN [lk EXCEPT ![made[o]] = "none"] ELSE lk
       /\ ev' = IF rel THEN <<"undo-release", s, {made[o]}>> ELSE <<"none", s, {}>>
       /\ lease' = IF lease[s][LKey(o)] = o THEN [lease EXCEPT ![s][LKey(o)] = None] ELSE lease
       /\ st' = [st EXCEPT ![o] = "failed"]
       /\ UNCHANGED <<phase, on, born, reg, rid, todo, pc, tid, made, passed, created, cell,
                      crashes, boots, moves>>

(* An external rename of a tree (with its lock file) to an empty path. *)
Move(p, q) ==
    /\ moves < MaxMoves /\ at[p] # None /\ at[q] = None
    /\ at' = [at EXCEPT ![p] = None, ![q] = at[p]]
    /\ moves' = moves + 1
    /\ ev' = <<"none", "env", {}>>
    /\ UNCHANGED <<phase, on, own, lk, born, reg, rid, todo, opv, lease, cell, crashes, boots>>

(* Nothing in flight: the system may rest (so that TLC's deadlock check finds stuck operations only). *)
Quiet ==
    /\ \A o \in Ops : ~Running(o)
    /\ \A s \in Servers : phase[s] # "boot"
    /\ UNCHANGED vars

Next ==
    \/ \E s \in Servers : Boot(s) \/ BootClaim(s) \/ BootDone(s) \/ Stop(s) \/ Crash(s)
    \/ \E o \in Ops : Start(o) \/ TakeLease(o) \/ LeaseTimeout(o) \/ Claim(o) \/ Prepare(o)
                      \/ Commit(o) \/ CommitFail(o) \/ Release(o) \/ Unlease(o) \/ Undo(o)
    \/ \E p, q \in Paths : Move(p, q)
    \/ Quiet

Spec == Init /\ [][Next]_vars

-----------------------------------------------------------------------------
(* Properties *)

TypeOK ==
    /\ phase \in [Servers -> {"down", "boot", "up"}]
    /\ on \in [Servers -> BOOLEAN]
    /\ own \in [Servers -> [Paths -> Trees \cup {None}]]
    /\ lk \in [Trees -> Servers \cup {"none"}]
    /\ at \in [Paths -> Trees \cup {None}]
    /\ reg \in [Servers -> [Paths -> {"none", "active", "offline"}]]
    /\ st \in [Ops -> {"idle", "run", "undo", "done", "failed", "dead"}]
    /\ lease \in [Servers -> [Keys -> Ops \cup {None}]]
    /\ cell \in [Servers -> Ops \cup {None}]

\* the cell's map is exactly the locks the process holds (no leaked lock, no entry without its lock)
MapIsLocks == \A s \in Servers, t \in Trees :
                 (lk[t] = s) <=> (on[s] /\ \E p \in Paths : own[s][p] = t)
OneKeyPerLock == \A s \in Servers, p, q \in Paths :
                    (p # q /\ own[s][p] # None) => own[s][p] # own[s][q]
OffIsEmpty == \A s \in Servers : (~on[s] => \A p \in Paths : own[s][p] = None) /\ (on[s] <=> phase[s] # "down")

\* a process uses a tree when it serves it (an active registration naming the tree at its path)
\* or an operation of it works inside its claim and its lease on it
InBody(o) == st[o] = "run" /\ passed[o] /\ lease[Srv(o)][LKey(o)] = o
Uses(s, t) ==
    /\ phase[s] = "up"
    /\ \/ \E p \in Paths : at[p] = t /\ reg[s][p] = "active" /\ rid[s][p] = t
       \/ \E o \in Ops : Srv(o) = s /\ InBody(o) /\ tid[o] = t /\ at[CPath(o)] = t
OwnedUse == \A s \in Servers, t \in Trees : Uses(s, t) => lk[t] = s
Excl == \A t \in Trees : \A a, b \in Servers : a # b => ~(Uses(a, t) /\ Uses(b, t))
\* DESIGN 6.6 #1 "held while the path is registered": no lock without a registration of that
\* Repository id, or an operation in flight on the path
HeldWhileRegistered ==
    \A s \in Servers, p \in Paths :
        own[s][p] # None =>
            \/ \E r \in Paths : reg[s][r] # "none" /\ rid[s][r] = own[s][p]
            \/ \E o \in Ops : Srv(o) = s /\ Running(o) /\ p \in {Op(o).p, CPath(o)}
NoWaitInCell == \A s \in Servers : cell[s] = None

\* The table, per (process, lock identity).  undo-release is amendment 127's cell.
Stt(s, t) == IF ~on[s] THEN "ownership-off"
             ELSE IF \E p \in Paths : own[s][p] = t THEN "held" ELSE "unclaimed"
Cells ==
    { <<"acquire-all", "ownership-off", "unclaimed">>,
      <<"claim", "ownership-off", "ownership-off">>,
      <<"process-exit", "ownership-off", "ownership-off">>,
      <<"detach", "ownership-off", "ownership-off">>,
      <<"claim", "unclaimed", "held">>,
      <<"claim-contended", "unclaimed", "unclaimed">>,
      <<"release-all", "unclaimed", "ownership-off">>,
      <<"process-exit", "unclaimed", "ownership-off">>,
      <<"detach", "unclaimed", "unclaimed">>,
      <<"claim", "held", "held">>,
      <<"follow-moved-tree", "held", "held">>,
      <<"release-all", "held", "ownership-off">>,
      <<"process-exit", "held", "ownership-off">>,
      <<"detach", "held", "unclaimed">> }
    \cup (IF Amend127 THEN {<<"undo-release", "held", "unclaimed">>} ELSE {})
Conformance ==
    [][\A s \in Servers, t \in Trees :
          IF ev'[2] = s /\ t \in ev'[3]
            THEN <<ev'[1], Stt(s, t), Stt(s, t)'>> \in Cells
            ELSE Stt(s, t)' = Stt(s, t)]_vars
=============================================================================
