-------------------------- MODULE StorageLocationKind --------------------------
(* The machine `storage-location-kind` (migration/design/machines/
   storage-location-kind.md): `storage_locations.kind` of every Storage
   Location row, with the statements of its writers: the startup bootstrap of
   the default (ensure-default, switch-default, replace-unused-default), an
   external add, the reconnect of an external Location, the delete, and
   startup recovery of the journals the first two leave.  One action is one
   View, one read or write of a marker, one write transaction (DESIGN 6.1,
   6.2) or one crash point.  S: = legacy server/internal/storage/
   storage_locations.go, L: = legacy .../lifecycle_operation.go. *)
EXTENDS Naturals, FiniteSets

CONSTANTS
    Amend081,     \* TRUE: a startup command opens its journal anew; FALSE: its key is a function of the path and is replayed (S:124, S:190, S:335; E128)
    Amend082,     \* TRUE: storage commands are recovered before the default is registered (the old order, app.go:477, :483); FALSE: DESIGN 8.2, step 2 before step 4
    Amend083,     \* TRUE: `default x replace-unused-default` reads -> (deleted) for the old row; FALSE: -> default, as written
    Paths,        \* the paths `storage.path` and an add can name (numbers)
    MaxId,        \* Storage Location ids 1..MaxId, minted in order
    Adds,         \* the add requests (numbers), each with its own request id
    AddPath,      \* the path every add names
    Start,        \* "fresh": an empty catalog and disk; "registered": the default is id 1 at path 1
    WithChild,    \* TRUE: a Repository can be registered under a Location
    CrashInBoot,  \* FALSE: the process only ends while it serves and no command is at work (a clean restart)
    MaxCrash, MaxCfg, MaxEnv, MaxDel, MaxRec

Ids  == 1..MaxId
NONE == "none"    \* the pseudo-state: no row
Kind == {"default", "external"}
\* A journal's request id.  ensure: of the path; switch, fresh: of the default's id and the new path; add: the client's.
Keys == ({"ensure"} \X {0} \X Paths) \cup ({"switch", "fresh"} \X Ids \X Paths) \cup ({"add"} \X Adds \X {0})
K0   == <<"ensure", 0, CHOOSE p \in Paths : TRUE>>
NoJ  == [s |-> NONE, tgt |-> 0, new |-> 0, mk |-> FALSE, old |-> 0, p |-> 0]

VARIABLES
    kind, rpath,       \* per id: storage_locations.kind and .path; "none" / 0 when there is no row
    child,             \* per id: a repositories row names the Location (under the default: the Primary too)
    jr,                \* per request id: the journal row: status, target, the new id (fresh), MarkerCreated, OldPath, the path
    mark,              \* the disk, per path: the id its `.lumilioroot` carries, 0 when it has none
    cfg,               \* `storage.path`; changes only between two processes
    nid,               \* the next id a new marker gets
    boot,              \* "recover" (8.2 step 4), "ensure" (step 2), "serving"
    bpc, bop, bid, bd, bmk, bk,   \* the bootstrap: where; create, switch or fresh; the id it registers; the default it read; it creates the marker; its key
    bres,              \* how the bootstrap ended: ok, state (refused for what the disk or the rows are), recovery (a journal recovery cannot decide), key, running
    apc, aid, amk,     \* per add: where, the id, it creates the marker
    ev, evi, evn,      \* ghost: the table event the last step took, the row it took it on, the row a replacement made
    had,               \* ghost: a default has been registered
    nCrash, nCfg, nEnv, nDel, nRec

cat   == <<kind, rpath, child, jr>>
bvars == <<boot, bpc, bop, bid, bd, bmk, bk, bres>>
avars == <<apc, aid, amk>>
count == <<nCrash, nCfg, nEnv, nDel, nRec>>
vars  == <<cat, mark, cfg, nid, bvars, avars, ev, evi, evn, had, count>>

Def       == {i \in Ids : kind[i] = "default"}
TheDef    == CHOOSE d \in Def : TRUE
RowAt(p)  == {i \in Ids : kind[i] # NONE /\ rpath[i] = p}
RunOn(i)  == {k \in Keys : jr[k].s = "running" /\ jr[k].tgt = i}
First     == IF Amend082 THEN "recover" ELSE "ensure"

E262(i)    == Def \subseteq {i}                \* E262 a second `default` registration is refused (the old schema: storage_locations_one_default_idx)
E263(i, k) == kind[i] \in {NONE, k}            \* E263 an upsert whose kind differs from the stored one is refused

NoEv         == ev' = NONE /\ evi' = 0 /\ evn' = 0 /\ had' = had
Ev(e, i, n)  == ev' = e /\ evi' = i /\ evn' = n /\ had' = (had \/ \E j \in Ids : kind'[j] = "default")

Init ==
    /\ child = [i \in Ids |-> FALSE] /\ cfg = 1
    /\ IF Start = "registered"
       THEN /\ kind = [i \in Ids |-> IF i = 1 THEN "default" ELSE NONE] /\ rpath = [i \in Ids |-> IF i = 1 THEN 1 ELSE 0]
            /\ mark = [p \in Paths |-> IF p = 1 THEN 1 ELSE 0] /\ nid = 2 /\ had = TRUE
            /\ jr = [k \in Keys |-> IF k = <<"ensure", 0, 1>> THEN [NoJ EXCEPT !.s = "completed", !.tgt = 1, !.p = 1] ELSE NoJ]
       ELSE /\ kind = [i \in Ids |-> NONE] /\ rpath = [i \in Ids |-> 0]
            /\ mark = [p \in Paths |-> 0] /\ nid = 1 /\ had = FALSE
            /\ jr = [k \in Keys |-> NoJ]
    /\ boot = First /\ bpc = "view" /\ bop = "create" /\ bid = 0 /\ bd = 0 /\ bmk = FALSE /\ bk = K0 /\ bres = NONE
    /\ apc = [c \in Adds |-> "idle"] /\ aid = [c \in Adds |-> 0] /\ amk = [c \in Adds |-> FALSE]
    /\ ev = NONE /\ evi = 0 /\ evn = 0
    /\ nCrash = 0 /\ nCfg = 0 /\ nEnv = 0 /\ nDel = 0 /\ nRec = 0

-----------------------------------------------------------------------------
(* Startup recovery of a running journal, by the decision table of
   `lifecycle-operation`: create_storage_location (L:931-971), the switch
   (L:825-880), the fresh default (S:408-456).  "stuck": recovery cannot
   decide, the row stays running and startup goes on (DESIGN 8.2 step 4). *)
Dec(k) ==
    LET j == jr[k]  t == j.tgt  p == j.p  n == j.new
    IN CASE k[1] \in {"ensure", "add"} ->
              IF kind[t] # NONE THEN (IF rpath[t] = p /\ mark[p] = t THEN "complete" ELSE "stuck")
              ELSE IF mark[p] \notin {0, t} THEN "stuck"
              ELSE IF j.mk /\ mark[p] = t THEN "undo" ELSE "rollback"
         [] k[1] = "switch" ->
              IF kind[t] = NONE \/ mark[p] # t THEN "stuck"
              ELSE IF rpath[t] = p THEN "complete"
              ELSE IF rpath[t] = j.old /\ RowAt(p) = {} THEN "replay" ELSE "stuck"
         [] OTHER ->
              IF kind[n] # NONE THEN "complete"
              ELSE IF kind[t] = NONE THEN (IF mark[p] = n /\ RowAt(p) = {} /\ E262(n) THEN "forward" ELSE "stuck")
              ELSE IF j.mk /\ mark[p] = n THEN "undo" ELSE "rollback"

Rec(k) ==
    /\ boot = "recover" /\ jr[k].s = "running"
    /\ LET d == Dec(k)  j == jr[k]
       IN \/ /\ d = "complete"                                  \* the journal's terminal write
             /\ jr' = [jr EXCEPT ![k].s = "completed"] /\ UNCHANGED <<kind, rpath, mark>>
             /\ Ev("crash-restart", IF k[1] = "fresh" THEN j.new ELSE j.tgt, 0)
          \/ /\ d = "undo"                                      \* the created marker is removed
             /\ mark' = [mark EXCEPT ![j.p] = 0] /\ UNCHANGED <<kind, rpath, jr>> /\ NoEv
          \/ /\ d = "rollback"
             /\ jr' = [jr EXCEPT ![k].s = "rolled_back"] /\ UNCHANGED <<kind, rpath, mark>> /\ NoEv
          \/ /\ d = "replay"                                    \* default x crash-restart -> default: the relocation, replayed (L:867)
             /\ rpath' = [rpath EXCEPT ![j.tgt] = j.p] /\ UNCHANGED <<kind, jr, mark>>
             /\ Ev("crash-restart", j.tgt, 0)
          \/ /\ d = "forward"                                   \* the old row gone, the new marker on disk: registered (S:436-444)
             /\ kind' = [kind EXCEPT ![j.new] = "default"] /\ rpath' = [rpath EXCEPT ![j.new] = j.p] /\ UNCHANGED <<jr, mark>>
             /\ Ev("crash-restart", j.new, 0)
    /\ UNCHANGED <<child, cfg, nid, bvars, avars, count>>

RDone ==                                    \* every journal left running is one recovery cannot decide
    /\ boot = "recover" /\ \A k \in Keys : jr[k].s = "running" => Dec(k) = "stuck"
    /\ boot' = (IF Amend082 THEN "ensure" ELSE "serving")
    /\ NoEv /\ UNCHANGED <<cat, mark, cfg, nid, bpc, bop, bid, bd, bmk, bk, bres, avars, count>>

-----------------------------------------------------------------------------
(* The bootstrap: DESIGN 8.2 step 2, S:63-181 (ensure), S:184-253 (switch),
   S:299-401 (fresh).  Whether a default at another path is moved or replaced
   is the marker at the configured path (S:262-264); whether it may be
   replaced is decided inside the write (DESIGN 14, INV-03). *)
BView ==
    /\ boot = "ensure" /\ bpc = "view"
    /\ IF Def = {} \/ (rpath[TheDef] = cfg /\ mark[cfg] = TheDef)
       THEN /\ bop' = "create" /\ bd' = 0 /\ bk' = <<"ensure", 0, cfg>> /\ bpc' = "begin" /\ bres' = bres
            /\ IF Def # {} THEN bid' = TheDef /\ bmk' = FALSE /\ nid' = nid
               ELSE IF mark[cfg] # 0 THEN bid' = mark[cfg] /\ bmk' = FALSE /\ nid' = nid
               ELSE nid <= MaxId /\ bid' = nid /\ bmk' = TRUE /\ nid' = nid + 1
       ELSE IF rpath[TheDef] = cfg          \* the registered default's marker is missing or names another id (S:86-96, :117-119)
       THEN bpc' = "end" /\ bres' = "state" /\ UNCHANGED <<bop, bid, bd, bmk, bk, nid>>
       ELSE IF mark[cfg] = TheDef           \* the configured path carries the registered identity: a move
       THEN /\ bop' = "switch" /\ bd' = TheDef /\ bid' = TheDef /\ bmk' = FALSE /\ nid' = nid
            /\ bk' = <<"switch", TheDef, cfg>> /\ bpc' = "begin" /\ bres' = bres
       ELSE /\ bop' = "fresh" /\ bd' = TheDef /\ bk' = <<"fresh", TheDef, cfg>> /\ bpc' = "begin" /\ bres' = bres
            /\ IF mark[cfg] # 0 THEN bid' = mark[cfg] /\ bmk' = FALSE /\ nid' = nid
               ELSE nid <= MaxId /\ bid' = nid /\ bmk' = TRUE /\ nid' = nid + 1
    /\ NoEv /\ UNCHANGED <<cat, mark, cfg, boot, avars, count>>

BBegin ==                                   \* one transaction: the request id, the journals of the target, the insert
    /\ boot = "ensure" /\ bpc = "begin"
    /\ LET tgt      == IF bop = "create" THEN bid ELSE bd
           blockers == {k \in Keys : jr[k].s = "running" /\ (k = bk \/ jr[k].tgt = tgt)}
           open     == /\ jr' = [jr EXCEPT ![bk] = [s |-> "running", tgt |-> tgt, new |-> (IF bop = "fresh" THEN bid ELSE 0),
                                                     mk |-> (bop = "fresh" /\ bmk), old |-> (IF bop = "create" THEN 0 ELSE rpath[bd]), p |-> cfg]]
                       /\ bpc' = (IF bmk THEN "marker" ELSE "apply") /\ bres' = bres
           refuse(r) == jr' = jr /\ bpc' = "end" /\ bres' = r
       IN IF blockers # {}                  \* a running journal under the key or on the target (ErrLifecycleOperationRunning; pending_operation)
          THEN refuse(IF \A k \in blockers : Dec(k) = "stuck" THEN "recovery" ELSE "running")
          ELSE IF Amend081 \/ jr[bk].s = NONE THEN open
          ELSE IF jr[bk].s = "rolled_back" THEN refuse("key")        \* E128: the key is burned (L:1019-1023)
          ELSE IF bop = "create"                                     \* a completed row under the key: the replay returns early
               THEN refuse(IF Def # {} /\ mark[cfg] = TheDef THEN "ok" ELSE "key")   \* S:137-150
          ELSE IF bop = "switch" THEN refuse("ok")                   \* S:225-234: the row as it is
          ELSE refuse(IF kind[bid] # NONE THEN "ok" ELSE "key")      \* S:351-360
    /\ NoEv /\ UNCHANGED <<kind, rpath, child, mark, cfg, nid, boot, bop, bid, bd, bmk, bk, avars, count>>

BMarker ==                                  \* LifecycleFS.WriteMarkerGuarded: never over a marker
    /\ boot = "ensure" /\ bpc = "marker"
    /\ IF mark[cfg] = 0
       THEN mark' = [mark EXCEPT ![cfg] = bid] /\ bpc' = (IF bop = "create" THEN "phase" ELSE "apply")
       ELSE mark' = mark /\ bpc' = "undo"
    /\ NoEv /\ UNCHANGED <<cat, cfg, nid, boot, bop, bid, bd, bmk, bk, bres, avars, count>>

BPhase ==                                   \* phase filesystem_applied, MarkerCreated (S:158)
    /\ boot = "ensure" /\ bpc = "phase"
    /\ jr' = [jr EXCEPT ![bk].mk = TRUE] /\ bpc' = "apply"
    /\ NoEv /\ UNCHANGED <<kind, rpath, child, mark, cfg, nid, boot, bop, bid, bd, bmk, bk, bres, avars, count>>

BApply ==                                   \* the catalog effect: one transaction, load, decide, apply
    /\ boot = "ensure" /\ bpc = "apply"
    /\ \/ /\ bop = "create"                 \* (no row), default x ensure-default -> default (S:165)
          /\ IF E263(bid, "default") /\ E262(bid) /\ RowAt(cfg) \subseteq {bid}
             THEN /\ kind' = [kind EXCEPT ![bid] = "default"] /\ rpath' = [rpath EXCEPT ![bid] = cfg]
                  /\ bpc' = "done" /\ Ev("ensure-default", bid, 0)
             ELSE UNCHANGED <<kind, rpath>> /\ bpc' = "undo" /\ NoEv
       \/ /\ bop = "switch"                 \* default x switch-default -> default (the row's path moves)
          /\ IF kind[bd] = "default" /\ mark[cfg] = bd /\ RowAt(cfg) = {}
             THEN /\ rpath' = [rpath EXCEPT ![bd] = cfg] /\ kind' = kind
                  /\ bpc' = "done" /\ Ev("switch-default", bd, 0)
             ELSE UNCHANGED <<kind, rpath>> /\ bpc' = "undo" /\ NoEv
       \/ /\ bop = "fresh"                  \* default x replace-unused-default: the old row deleted, the new id inserted (S:376, :383)
          /\ IF /\ kind[bd] = "default"
                /\ ~child[bd]                                             \* F1 DecideFreshDefault: no Primary, no child registration (sql:65-71)
                /\ RunOn(bd) \subseteq {bk}                                \* DecideFreshDefault: no pending command
                /\ kind[bid] = NONE                                       \* R1 external x replace-unused-default: refused (the marker's id is registered, S:320-322)
                /\ RowAt(cfg) \subseteq {bid}
             THEN /\ kind' = [kind EXCEPT ![bd] = NONE, ![bid] = "default"]
                  /\ rpath' = [rpath EXCEPT ![bd] = 0, ![bid] = cfg]
                  /\ bpc' = "done" /\ Ev("replace-unused-default", bd, bid)
             ELSE UNCHANGED <<kind, rpath>> /\ bpc' = "undo" /\ NoEv
    /\ UNCHANGED <<child, jr, mark, cfg, nid, boot, bop, bid, bd, bmk, bk, bres, avars, count>>

BUndo ==                                    \* a refused catalog effect: the created marker is removed (S:361-366)
    /\ boot = "ensure" /\ bpc = "undo"
    /\ mark' = (IF bmk /\ mark[cfg] = bid THEN [mark EXCEPT ![cfg] = 0] ELSE mark) /\ bpc' = "fail"
    /\ NoEv /\ UNCHANGED <<cat, cfg, nid, boot, bop, bid, bd, bmk, bk, bres, avars, count>>

BFail ==
    /\ boot = "ensure" /\ bpc = "fail"
    /\ jr' = [jr EXCEPT ![bk].s = "rolled_back"] /\ bpc' = "end" /\ bres' = "state"
    /\ NoEv /\ UNCHANGED <<kind, rpath, child, mark, cfg, nid, boot, bop, bid, bd, bmk, bk, avars, count>>

BDone ==
    /\ boot = "ensure" /\ bpc = "done"
    /\ jr' = [jr EXCEPT ![bk].s = "completed"] /\ bpc' = "end" /\ bres' = "ok"
    /\ NoEv /\ UNCHANGED <<kind, rpath, child, mark, cfg, nid, boot, bop, bid, bd, bmk, bk, avars, count>>

BEnd ==
    /\ boot = "ensure" /\ bpc = "end"
    /\ boot' = (IF Amend082 THEN "serving" ELSE "recover")
    /\ bpc' = "view" /\ bop' = "create" /\ bid' = 0 /\ bd' = 0 /\ bmk' = FALSE /\ bk' = K0
    /\ NoEv /\ UNCHANGED <<cat, mark, cfg, nid, bres, avars, count>>

BNext == BView \/ BBegin \/ BMarker \/ BPhase \/ BApply \/ BUndo \/ BFail \/ BDone \/ BEnd

-----------------------------------------------------------------------------
(* An external add (S:467-571): the marker read, the journal, the marker,
   the upsert, completion. *)
AK(c) == <<"add", c, 0>>

AView(c) ==
    /\ boot = "serving" /\ apc[c] = "idle"
    /\ IF mark[AddPath] # 0
       THEN aid' = [aid EXCEPT ![c] = mark[AddPath]] /\ amk' = [amk EXCEPT ![c] = FALSE] /\ nid' = nid
       ELSE nid <= MaxId /\ aid' = [aid EXCEPT ![c] = nid] /\ amk' = [amk EXCEPT ![c] = TRUE] /\ nid' = nid + 1
    /\ apc' = [apc EXCEPT ![c] = "begin"]
    /\ NoEv /\ UNCHANGED <<cat, mark, cfg, bvars, count>>

ABegin(c) ==
    /\ boot = "serving" /\ apc[c] = "begin"
    /\ IF RunOn(aid[c]) # {}
       THEN jr' = jr /\ apc' = [apc EXCEPT ![c] = "done"]
       ELSE /\ jr' = [jr EXCEPT ![AK(c)] = [NoJ EXCEPT !.s = "running", !.tgt = aid[c], !.p = AddPath]]
            /\ apc' = [apc EXCEPT ![c] = IF amk[c] THEN "marker" ELSE "apply"]
    /\ NoEv /\ UNCHANGED <<kind, rpath, child, mark, cfg, nid, bvars, aid, amk, count>>

AMarker(c) ==
    /\ boot = "serving" /\ apc[c] = "marker"
    /\ IF mark[AddPath] = 0
       THEN mark' = [mark EXCEPT ![AddPath] = aid[c]] /\ apc' = [apc EXCEPT ![c] = "phase"]
       ELSE mark' = mark /\ apc' = [apc EXCEPT ![c] = "undo"]
    /\ NoEv /\ UNCHANGED <<cat, cfg, nid, bvars, aid, amk, count>>

APhase(c) ==
    /\ boot = "serving" /\ apc[c] = "phase"
    /\ jr' = [jr EXCEPT ![AK(c)].mk = TRUE] /\ apc' = [apc EXCEPT ![c] = "apply"]
    /\ NoEv /\ UNCHANGED <<kind, rpath, child, mark, cfg, nid, bvars, aid, amk, count>>

AApply(c) ==                                \* (no row), external x add-external -> external; default x add-external: refused
    /\ boot = "serving" /\ apc[c] = "apply"
    /\ LET i == aid[c]
       IN IF /\ RowAt(AddPath) \subseteq {i}                              \* a path already registered: the existing row, unchanged (S:525-534)
             /\ E263(i, "external")
             /\ (kind[i] = "external" => rpath[i] = AddPath)             \* an external id registered at another path: conflict (S:949-961)
          THEN /\ kind' = [kind EXCEPT ![i] = "external"] /\ rpath' = [rpath EXCEPT ![i] = AddPath]
               /\ apc' = [apc EXCEPT ![c] = "complete"] /\ Ev("add-external", i, 0)
          ELSE UNCHANGED <<kind, rpath>> /\ apc' = [apc EXCEPT ![c] = "undo"] /\ NoEv
    /\ UNCHANGED <<child, jr, mark, cfg, nid, bvars, aid, amk, count>>

AUndo(c) ==
    /\ boot = "serving" /\ apc[c] = "undo"
    /\ mark' = (IF amk[c] /\ mark[AddPath] = aid[c] THEN [mark EXCEPT ![AddPath] = 0] ELSE mark)
    /\ apc' = [apc EXCEPT ![c] = "fail"]
    /\ NoEv /\ UNCHANGED <<cat, cfg, nid, bvars, aid, amk, count>>

AEnd(c) ==                                  \* the journal's terminal write
    /\ boot = "serving" /\ apc[c] \in {"fail", "complete"}
    /\ jr' = [jr EXCEPT ![AK(c)].s = IF apc[c] = "fail" THEN "rolled_back" ELSE "completed"]
    /\ apc' = [apc EXCEPT ![c] = "done"]
    /\ NoEv /\ UNCHANGED <<kind, rpath, child, mark, cfg, nid, bvars, aid, amk, count>>

ANext(c) == AView(c) \/ ABegin(c) \/ AMarker(c) \/ APhase(c) \/ AApply(c) \/ AUndo(c) \/ AEnd(c)

-----------------------------------------------------------------------------
Delete(i) ==                                \* one transaction with the statement's guards (sql:57-63)
    /\ boot = "serving" /\ kind[i] # NONE /\ nDel < MaxDel /\ nDel' = nDel + 1
    /\ IF /\ kind[i] = "external"                                         \* D1 default x delete: refused(ErrStorageLocationNotRemovable)
          /\ ~child[i]                                                     \* D2 NOT EXISTS (a repositories row): ErrStorageLocationInUse
       THEN kind' = [kind EXCEPT ![i] = NONE] /\ rpath' = [rpath EXCEPT ![i] = 0] /\ Ev("delete", i, 0)
       ELSE UNCHANGED <<kind, rpath>> /\ NoEv
    /\ UNCHANGED <<child, jr, mark, cfg, nid, bvars, avars, nCrash, nCfg, nEnv, nRec>>

Reconnect(i) ==                             \* the cutover transaction of a reconnect: the path moves, the kind is not written
    /\ boot = "serving" /\ kind[i] # NONE /\ nRec < MaxRec /\ nRec' = nRec + 1
    /\ IF kind[i] = "external"                                             \* C1 default x reconnect-external: refused(ErrStorageLocationNotRemovable)
       THEN /\ \E p \in Paths : (p = rpath[i] \/ (mark[p] = i /\ RowAt(p) = {})) /\ rpath' = [rpath EXCEPT ![i] = p]
            /\ kind' = kind /\ Ev("reconnect-external", i, 0)
       ELSE UNCHANGED <<kind, rpath>> /\ NoEv
    /\ UNCHANGED <<child, jr, mark, cfg, nid, bvars, avars, nCrash, nCfg, nEnv, nDel>>

AddChild(i) ==                              \* a Repository is registered under the Location
    /\ boot = "serving" /\ WithChild /\ kind[i] # NONE /\ ~child[i]
    /\ child' = [child EXCEPT ![i] = TRUE]
    /\ NoEv /\ UNCHANGED <<kind, rpath, jr, mark, cfg, nid, bvars, avars, count>>

Env ==                                      \* a tree is copied to a path, or a marker removed
    /\ boot = "serving" /\ nEnv < MaxEnv /\ nEnv' = nEnv + 1
    /\ \E p \in Paths, v \in {0} \cup {mark[q] : q \in Paths} : v # mark[p] /\ mark' = [mark EXCEPT ![p] = v]
    /\ NoEv /\ UNCHANGED <<cat, cfg, nid, bvars, avars, nCrash, nCfg, nDel, nRec>>

Crash ==                                    \* the process ends at any step; the next one may start with another `storage.path`
    /\ nCrash < MaxCrash /\ nCrash' = nCrash + 1
    /\ CrashInBoot \/ (boot = "serving" /\ \A c \in Adds : apc[c] \in {"idle", "done"})
    /\ \E c2 \in Paths : cfg' = c2 /\ nCfg' = nCfg + (IF c2 = cfg THEN 0 ELSE 1) /\ nCfg' <= MaxCfg
    /\ boot' = First /\ bpc' = "view" /\ bop' = "create" /\ bid' = 0 /\ bd' = 0 /\ bmk' = FALSE /\ bk' = K0 /\ bres' = NONE
    /\ apc' = [c \in Adds |-> IF apc[c] = "idle" THEN "idle" ELSE "done"]
    /\ NoEv /\ UNCHANGED <<cat, mark, nid, aid, amk, nEnv, nDel, nRec>>

Next ==
    \/ (\E k \in Keys : Rec(k)) \/ RDone \/ BNext
    \/ (\E c \in Adds : ANext(c))
    \/ (\E i \in Ids : Delete(i) \/ Reconnect(i) \/ AddChild(i))
    \/ Env \/ Crash

Spec == Init /\ [][Next]_vars

-----------------------------------------------------------------------------
TypeOK ==
    /\ kind \in [Ids -> Kind \cup {NONE}] /\ rpath \in [Ids -> Paths \cup {0}] /\ child \in [Ids -> BOOLEAN]
    /\ \A k \in Keys : /\ jr[k].s \in {NONE, "running", "completed", "rolled_back"}
                       /\ jr[k].tgt \in Ids \cup {0} /\ jr[k].new \in Ids \cup {0} /\ jr[k].mk \in BOOLEAN
                       /\ jr[k].old \in Paths \cup {0} /\ jr[k].p \in Paths \cup {0}
    /\ mark \in [Paths -> Ids \cup {0}] /\ cfg \in Paths /\ nid \in 1..(MaxId + 1)
    /\ boot \in {"recover", "ensure", "serving"}
    /\ bpc \in {"view", "begin", "marker", "phase", "apply", "undo", "fail", "done", "end"}
    /\ bop \in {"create", "switch", "fresh"} /\ bid \in Ids \cup {0} /\ bd \in Ids \cup {0} /\ bmk \in BOOLEAN /\ bk \in Keys
    /\ bres \in {NONE, "ok", "state", "recovery", "key", "running"}
    /\ apc \in [Adds -> {"idle", "begin", "marker", "phase", "apply", "undo", "fail", "complete", "done"}]
    /\ aid \in [Adds -> Ids \cup {0}] /\ amk \in [Adds -> BOOLEAN]

\* A row has a path, and no two rows have one (UNIQUE(path)).
RowHasPath ==
    /\ \A i \in Ids : (kind[i] = NONE) <=> (rpath[i] = 0)
    /\ \A i, j \in Ids : (kind[i] # NONE /\ kind[j] # NONE /\ rpath[i] = rpath[j]) => i = j

\* E262; INV-01 "the non-removable default Storage Location"; `GetDefaultStorageLocation` is read as one row.
OneDefault == Cardinality(Def) <= 1

\* INV-01 "non-removable": once a default is registered there is one.
DefaultStays == had => Def # {}

\* repositories.storage_location_id: no child of a Location that is not registered.
ChildHasLocation == \A i \in Ids : child[i] => kind[i] # NONE

\* INV-01, DESIGN 8.2 step 2: "Starting the server registers `storage.path` as the default Storage
\* Location".  When startup has ended the default is registered at the configured path, unless the
\* bootstrap was refused for what the disk or the rows are, or by a journal recovery cannot decide.
BootRegisters == boot = "serving" => (bres \in {"state", "recovery"} \/ \E d \in Def : rpath[d] = cfg)

\* Probe: with recovery first (amendment 082) the fresh default is never rolled forward; the replacement is one
\* transaction, so the old row gone and the new one absent is a state only a later bootstrap can make.
NoForward == \A k \in Keys : jr[k].s = "running" => Dec(k) # "forward"

\* E263: a row's kind never changes.
KindStable == [][\A i \in Ids : (kind[i] # NONE /\ kind'[i] # NONE) => kind'[i] = kind[i]]_vars

\* The table, cell by cell: what a taken event does to the kind of the row it is taken on ("none": no row,
\* the table's Initial column).  Amendment 083 is the outcome of `default x replace-unused-default`.
Cell(s, e, t) ==
    CASE e = "ensure-default"         -> s \in {NONE, "default"} /\ t = "default"
      [] e = "add-external"           -> s \in {NONE, "external"} /\ t = "external"
      [] e = "switch-default"         -> s = "default" /\ t = "default"
      [] e = "replace-unused-default" -> s = "default" /\ t = (IF Amend083 THEN NONE ELSE "default")
      [] e = "reconnect-external"     -> s = "external" /\ t = "external"
      [] e = "delete"                 -> s = "external" /\ t = NONE
      [] e = "crash-restart"          -> (s # NONE /\ t = s) \/ (s = NONE /\ t = "default")
      [] OTHER                        -> FALSE
Conformance ==
    [][IF ev' = NONE THEN kind' = kind
       ELSE /\ Cell(kind[evi'], ev', kind'[evi'])
            /\ \A i \in Ids \ {evi'} : \/ kind'[i] = kind[i]
                                       \/ (Amend083 /\ i = evn' /\ kind[i] = NONE /\ kind'[i] = "default")]_vars
=============================================================================
