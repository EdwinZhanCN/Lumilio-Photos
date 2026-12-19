----------------------------- MODULE TrashPurge -----------------------------
(* The machine `trash-purge` (migration/design/machines/trash-purge.md): one
   purge call of `trash/ops.Purge` over the entries it lists, with everything
   that can run beside it: the hourly expiry pass, the HTTP purges (delete
   permanently, empty trash, remove missing), a Restore with its journal, a
   Delete, the trash record on disk (file, directory, info sidecar), the
   claims, the entry and Asset rows, and the process dying at any step.

   One action is one atomic step: one claim call (trash-claim K1, K2), one
   read (catalog.View), one removal of a file, one writer transaction, or
   the crash.  Citations: T = legacy server/internal/storage/trash/. *)
EXTENDS Naturals, FiniteSets, Sequences

CONSTANTS
    InitSt,       \* what each entry is at the start: "retained", "expired", "held", "missing", "present"
    Shared,       \* TRUE: entries 1 and 2 are files of one Asset
    Https,        \* the HTTP purge requests that can run side by side
    Batch,        \* purgeBatch (256 in the old server)
    MaxPurge,     \* HTTP purge requests
    MaxRestore,   \* Restore requests
    MaxAbandon,   \* Restore requests that end with their journal running (R7, R9, R14)
    MaxDelete,    \* Deletes of a present entry
    MaxCrash,     \* crashes
    MaxFault,     \* purge transactions that fail (P8)
    MaxBreak,     \* entries whose trashed file cannot be removed (P6); the fault stays
    MaxDown,      \* times the Repository becomes unavailable (P11)
    MaxPass,      \* expiry passes; 0 = no bound
    Amend015,     \* migration/amendments/015.md, remedy 1
    Amend035      \* migration/amendments/035.md, remedy 1

\* The starting layouts the configurations name (a .cfg file cannot write a sequence).
ExpiredRetained == <<"expired", "retained">>
ExpiredExpired == <<"expired", "expired">>
ExpiredPresent == <<"expired", "present">>
HeldExpired == <<"held", "expired">>
MissingExpired == <<"missing", "expired">>
ThreeExpired == <<"expired", "expired", "expired">>

Entries == 1..Len(InitSt)
AssetOf(e) == IF Shared /\ e = 2 THEN 1 ELSE e
Assets == {AssetOf(e) : e \in Entries}
Tids == 1..(Len(InitSt) + MaxDelete)
Parts == <<"file", "dir", "info">>              \* the order of unlinkTrashed, T:purge.go:247
AllParts == {"file", "dir", "info"}
Procs == {"x"} \cup Https                       \* "x" is the expiry of the maintenance loop

VARIABLES
    ent,      \* repository_entries: the rows of this machine's entries
    assets,   \* the Asset rows that exist
    tf,       \* the trash record of each trash id: which of file, directory, sidecar exist
    rest,     \* entries whose file a Restore has moved to its restored path and not committed yet
    claims,   \* trash-claim: pairs <<key, owner>>
    pg,       \* the purge calls
    rs,       \* the Restore request
    rj,       \* the Restore journal (trash_operations)
    up,       \* the Repository is reachable and its handle opens
    broken,   \* entries whose trashed file cannot be removed
    audit,    \* parity of the purge audit rows written
    nextT,    \* the next trash id a Delete mints
    boot,     \* the process is starting: nothing but recovery runs (DESIGN 8.2, step 5)
    cnt       \* bounds of the model

diskv == <<tf, rest>>
catv == <<ent, assets, audit>>
envv == <<up, broken, nextT>>
vars == <<ent, assets, tf, rest, claims, pg, rs, rj, up, broken, audit, nextT, boot, cnt>>

NoEnt == [st |-> "none", tid |-> 0, rev |-> 0, exp |-> FALSE, hold |-> FALSE]
NoX == [e |-> 0, tid |-> 0, rev |-> 0]
Idle == [pc |-> "idle", kind |-> "none", a |-> 0, list |-> {}, cur |-> NoX, work |-> {}, chunk |-> {},
         part |-> 0, done |-> {}, failed |-> {}, cursor |-> 0, stop |-> FALSE]
RIdle == [pc |-> "idle", a |-> 0, list |-> {}]
NoRj == [ph |-> "none", moves |-> {}]

Trashed0(e) == InitSt[e] \in {"retained", "expired", "held"}

Init ==
    /\ ent = [e \in Entries |->
                [st |-> IF Trashed0(e) THEN "trashed" ELSE InitSt[e], tid |-> IF Trashed0(e) THEN e ELSE 0,
                 rev |-> 1, exp |-> InitSt[e] = "expired", hold |-> InitSt[e] = "held"]]
    /\ assets = Assets
    /\ tf = [t \in Tids |-> IF t \in Entries /\ Trashed0(t) THEN AllParts ELSE {}]
    /\ rest = {}
    /\ claims = {}
    /\ pg = [p \in Procs |-> Idle]
    /\ rs = RIdle
    /\ rj = NoRj
    /\ up = TRUE
    /\ broken = {}
    /\ audit = 0
    /\ nextT = Len(InitSt) + 1
    /\ boot = FALSE
    /\ cnt = [purges |-> 0, restores |-> 0, abandons |-> 0, deletes |-> 0, crashes |-> 0, faults |-> 0,
              breaks |-> 0, downs |-> 0, passes |-> 0]

Bump(f) == cnt' = [cnt EXCEPT ![f] = @ + 1]

----------------------------------------------------------------------------
(* trash-claim: every key or none (K1); the release drops what the owner took (K2) *)

AssetKey(a) == <<"asset", a>>
Keys(x) == {<<"entry", x.e>>, <<"trash", x.tid>>}
Held == {c[1] : c \in claims}
Free(K) == K \cap Held = {}
Taken(K, o) == claims \cup {<<k, o>> : k \in K}
Dropped(o) == {c \in claims : c[2] # o}

FirstN(S, n) == {x \in S : Cardinality({y \in S : y.e < x.e}) < n}
First(S) == CHOOSE x \in S : \A y \in S : x.e <= y.e
Last(S) == CHOOSE x \in S : \A y \in S : y.e <= x.e
Rows(E, a) == {e \in Entries : E[e].st # "none" /\ AssetOf(e) = a}

----------------------------------------------------------------------------
(* The Restore journal, as far as a purge can meet it (restore-assets-operation R11, by its decision table).
   Recovery holds the journal's claims while it runs, so one step. *)

JournalKeys == (UNION {Keys(x) : x \in rj.moves}) \cup {AssetKey(AssetOf(x.e)) : x \in rj.moves}
CanRecover == rj.ph # "none" /\ rs.pc = "idle" /\ up /\ Free(JournalKeys)        \* else R12: left for the next pass

DoRecover ==
    LET moved == {x \in rj.moves : x.e \in rest}
        fin == IF rj.ph = "committed" THEN rj.moves ELSE moved
        hit == {x.e : x \in {y \in moved : ent[y.e].st = "trashed" /\ ent[y.e].tid = y.tid}}
    IN /\ ent' = [e \in Entries |-> IF e \in hit
                                    THEN [ent[e] EXCEPT !.st = "present", !.tid = 0, !.rev = @ + 1,
                                                        !.exp = FALSE, !.hold = FALSE]
                                    ELSE ent[e]]
       /\ rest' = rest \ {x.e : x \in moved}
       /\ tf' = [t \in Tids |-> IF \E x \in fin : x.tid = t THEN {} ELSE tf[t]]
       /\ rj' = NoRj

MaybeRecover == IF CanRecover THEN DoRecover ELSE UNCHANGED <<ent, rest, tf, rj>>

----------------------------------------------------------------------------
(* The purge call.  Expiry: recover, check, then list / claim / unlink / purge / release until nothing is
   claimed.  Empty trash: check, then the same loop until nothing is listed.  Delete permanently: Asset
   claims, list, claim everything, check, then unlink / purge per batch.  Remove missing: list / purge. *)

XStart ==
    /\ ~boot /\ pg["x"].pc = "idle"
    /\ MaxPass = 0 \/ cnt.passes < MaxPass
    /\ pg' = [pg EXCEPT !["x"] = [Idle EXCEPT !.pc = "recover", !.kind = "expire"]]
    /\ cnt' = IF MaxPass = 0 THEN cnt ELSE [cnt EXCEPT !.passes = @ + 1]
    /\ UNCHANGED <<diskv, catv, envv, claims, rs, rj, boot>>

\* trash-maintenance-pass: recovery precedes expiry in every pass.
XRecover ==
    /\ pg["x"].pc = "recover"
    /\ MaybeRecover
    /\ pg' = [pg EXCEPT !["x"].pc = "check"]
    /\ UNCHANGED <<assets, audit, envv, claims, rs, boot, cnt>>

HStart(p, k, a) ==
    /\ ~boot /\ p \in Https /\ pg[p].pc = "idle" /\ cnt.purges < MaxPurge
    /\ k = "perm" => a \in Assets
    /\ k # "perm" => a = 0
    /\ pg' = [pg EXCEPT ![p] = [Idle EXCEPT !.pc = CASE k = "perm" -> "akey" [] k = "empty" -> "check"
                                                     [] OTHER -> "list",
                                            !.kind = k, !.a = a]]
    /\ Bump("purges")
    /\ UNCHANGED <<diskv, catv, envv, claims, rs, rj, boot>>

\* Delete permanently claims its Assets before it reads their entries (T:purge.go:107).  P10: busy.
PAssetKey(p) ==
    /\ pg[p].pc = "akey"
    /\ IF Free({AssetKey(pg[p].a)})
       THEN /\ claims' = Taken({AssetKey(pg[p].a)}, p)
            /\ pg' = [pg EXCEPT ![p].pc = "list"]
       ELSE /\ claims' = claims
            /\ pg' = [pg EXCEPT ![p] = Idle]
    /\ UNCHANGED <<diskv, catv, envv, rs, rj, boot, cnt>>

\* P11.  Expiry skips the Repository; an HTTP purge is refused before any unlink.
PCheck(p) ==
    /\ pg[p].pc = "check"
    /\ LET c == pg[p]
       IN pg' = [pg EXCEPT ![p] = IF up THEN [c EXCEPT !.pc = IF c.kind = "perm" THEN "open" ELSE "list"]
                                  ELSE IF c.kind = "perm" THEN [c EXCEPT !.pc = "release", !.stop = TRUE]
                                  ELSE Idle]
    /\ UNCHANGED <<diskv, catv, envv, claims, rs, rj, boot, cnt>>

After(c, e) == Amend035 => e > c.cursor                                   \* G8 a call lists an entry once

Listed(c) ==
    LET L == CASE c.kind = "expire" -> {e \in Entries : /\ ent[e].st = "trashed" /\ After(c, e)
                                                        /\ ent[e].exp                 \* G4 past the cutoff
                                                        /\ ~ent[e].hold}              \* G3 not held (INV-30)
               [] c.kind = "perm" -> {e \in Entries : ent[e].st = "trashed" /\ AssetOf(e) = c.a}
               [] c.kind = "empty" -> {e \in Entries : ent[e].st = "trashed" /\ After(c, e)}
               [] OTHER -> {e \in Entries : ent[e].st = "missing" /\ After(c, e)}
        X == {[e |-> e, tid |-> ent[e].tid, rev |-> ent[e].rev] : e \in L}
    IN IF c.kind = "perm" THEN X ELSE FirstN(X, Batch)

\* P1, P2, P3, P4: one read.  Nothing listed ends the call (perm: `not_trashed`, with its Asset claim to drop).
PList(p) ==
    /\ pg[p].pc = "list"
    /\ LET c == pg[p]
           B == Listed(c)
       IN pg' = [pg EXCEPT ![p] =
                    IF B = {} THEN (IF c.kind = "perm" THEN [c EXCEPT !.pc = "release", !.stop = TRUE] ELSE Idle)
                    ELSE [c EXCEPT !.list = B,
                                   !.cursor = IF Amend035 THEN Last(B).e ELSE 0,
                                   !.pc = IF c.kind = "rm" THEN "commit" ELSE "claim"]]
    /\ UNCHANGED <<diskv, catv, envv, claims, rs, rj, boot, cnt>>

\* Where a call goes when the last listed entry has been claimed, skipped or dropped.
AfterClaims(c, L, W) ==
    IF L # {} THEN [c EXCEPT !.list = L, !.work = W, !.cur = NoX, !.pc = "claim"]
    ELSE IF W = {}
         THEN CASE c.kind = "empty" -> [c EXCEPT !.list = L, !.work = W, !.cur = NoX, !.pc = "commit"]
                [] c.kind = "perm" -> [c EXCEPT !.list = L, !.work = W, !.cur = NoX, !.pc = "release", !.stop = TRUE]
                [] OTHER -> [c EXCEPT !.list = L, !.work = W, !.cur = NoX, !.pc = "release",
                                      !.stop = ~Amend035]
         ELSE [c EXCEPT !.list = L, !.work = W, !.cur = NoX, !.pc = IF c.kind = "perm" THEN "check" ELSE "open"]

\* claimEntries, first half: K1 on the entry and its trash id.  P10: expiry leaves a held entry for the next
\* pass, an HTTP purge answers busy.
PClaim(p) ==
    /\ pg[p].pc = "claim"
    /\ LET c == pg[p]
           x == First(c.list)
       IN IF Free(Keys(x))                                                \* G1 a held key is not taken
          THEN /\ claims' = Taken(Keys(x), p)
               /\ pg' = [pg EXCEPT ![p] = [c EXCEPT !.list = @ \ {x}, !.cur = x, !.pc = "reread"]]
          ELSE /\ claims' = claims
               /\ pg' = [pg EXCEPT ![p] = IF c.kind = "expire" THEN AfterClaims(c, c.list \ {x}, c.work)
                                          ELSE [c EXCEPT !.list = {}, !.work = {}, !.pc = "release", !.stop = TRUE]]
    /\ UNCHANGED <<diskv, catv, envv, rs, rj, boot, cnt>>

\* claimEntries, second half: the row is read again under the claim.  P12: a row that is no longer the
\* trashed row that was listed is dropped (its keys stay claimed until the release, T:service.go:204-210).
PReread(p) ==
    /\ pg[p].pc = "reread"
    /\ LET c == pg[p]
           x == c.cur
           same == /\ ent[x.e].st = "trashed"
                   /\ ent[x.e].rev = x.rev                                \* G2 the revision that was listed
           W == IF same THEN c.work \cup {[e |-> x.e, tid |-> ent[x.e].tid]} ELSE c.work
       IN pg' = [pg EXCEPT ![p] = AfterClaims(c, c.list, W)]
    /\ UNCHANGED <<diskv, catv, envv, claims, rs, rj, boot, cnt>>

\* The handle window of one batch opens (P11 again: the Repository may have gone since the check).
POpen(p) ==
    /\ pg[p].pc = "open"
    /\ LET c == pg[p]
           ch == FirstN(c.work, Batch)
       IN pg' = [pg EXCEPT ![p] = IF up THEN [c EXCEPT !.chunk = ch, !.work = @ \ ch, !.done = {}, !.failed = {},
                                                       !.part = 0, !.pc = "unlink"]
                                  ELSE [c EXCEPT !.pc = "release", !.stop = TRUE]]
    /\ UNCHANGED <<diskv, catv, envv, claims, rs, rj, boot, cnt>>

Todo(c) == {y \in c.chunk : y.e \notin c.done \cup c.failed}

\* P5: one removal of [file, directory, sidecar]; one already gone is fine.  P6: the removal fails: as
\* written the call returns with the batch not purged.
PUnlink(p) ==
    /\ pg[p].pc = "unlink"
    /\ LET c == pg[p]
           y == First(Todo(c))
           rest1(D, F) == IF {z.e : z \in c.chunk} = D \cup F THEN "commit" ELSE "unlink"
       IN IF y.e \in broken /\ c.part = 0
          THEN /\ tf' = tf
               /\ pg' = [pg EXCEPT ![p] =
                            IF Amend035 THEN [c EXCEPT !.failed = c.failed \cup {y.e},
                                                       !.pc = rest1(c.done, c.failed \cup {y.e})]
                            ELSE [c EXCEPT !.pc = "release", !.stop = TRUE]]
          ELSE LET last == c.part = 2                                     \* G5 file, directory and sidecar
               IN /\ tf' = [tf EXCEPT ![y.tid] = @ \ {Parts[c.part + 1]}]
                  /\ pg' = [pg EXCEPT ![p] =
                               IF last THEN [c EXCEPT !.done = c.done \cup {y.e}, !.part = 0,
                                                      !.pc = rest1(c.done \cup {y.e}, c.failed)]
                               ELSE [c EXCEPT !.part = @ + 1]]
    /\ UNCHANGED <<rest, catv, envv, claims, rs, rj, boot, cnt>>

\* The entries of an Asset that a running journal names stay when the purge would take the Asset's last row
\* (amendment 015, remedy 1; the read is in the purge transaction).
Fenced(D) ==
    IF Amend015 /\ rj.ph # "none"
    THEN {e \in D : /\ \E x \in rj.moves : AssetOf(x.e) = AssetOf(e)
                    /\ Rows(ent, AssetOf(e)) \subseteq D}
    ELSE {}

\* P7: PurgeEntriesTx and the audit row, one transaction (INV-29, INV-33).
PCommit(p) ==
    /\ pg[p].pc = "commit"
    /\ LET c == pg[p]
           D0 == IF c.kind = "rm"
                 THEN {x.e : x \in {y \in c.list : /\ ent[y.e].st = "missing"   \* G6 read again in the transaction
                                                    /\ ent[y.e].rev = y.rev}}
                 ELSE {y.e : y \in {z \in c.chunk : z.e \in c.done}}             \* G7 only what is unlinked
           F == Fenced(D0)
           D == D0 \ F
           E1 == [e \in Entries |-> IF e \in D THEN NoEnt ELSE ent[e]]
           halt == c.stop \/ (F # {} /\ ~Amend035)
       IN /\ ent' = E1
          /\ assets' = {a \in assets : Rows(ent, a) \cap D = {} \/ Rows(E1, a) # {}}
          /\ audit' = 1 - audit
          /\ pg' = [pg EXCEPT ![p] = [c EXCEPT !.stop = halt,
                                               !.pc = IF c.kind = "perm" /\ c.work # {} /\ ~halt
                                                      THEN "open" ELSE "release"]]
    /\ UNCHANGED <<diskv, envv, claims, rs, rj, boot, cnt>>

\* P8: the transaction fails; the call returns the error.
PCommitError(p) ==
    /\ pg[p].pc = "commit" /\ cnt.faults < MaxFault
    /\ pg' = [pg EXCEPT ![p] = [@ EXCEPT !.stop = TRUE, !.pc = "release"]]     \* G9 every exit releases
    /\ Bump("faults")
    /\ UNCHANGED <<diskv, catv, envv, claims, rs, rj, boot>>

\* K2, then the loop of the call.
PRelease(p) ==
    /\ pg[p].pc = "release"
    /\ claims' = Dropped(p)
    /\ pg' = [pg EXCEPT ![p] = IF pg[p].stop \/ pg[p].kind = "perm" THEN Idle
                               ELSE [Idle EXCEPT !.pc = "list", !.kind = pg[p].kind, !.cursor = pg[p].cursor]]
    /\ UNCHANGED <<diskv, catv, envv, rs, rj, boot, cnt>>

PStep(p) ==
    \/ PAssetKey(p) \/ PCheck(p) \/ PList(p) \/ PClaim(p) \/ PReread(p) \/ POpen(p) \/ PUnlink(p)
    \/ PCommit(p) \/ PCommitError(p) \/ PRelease(p)

----------------------------------------------------------------------------
(* A Restore (restore-assets-operation), step by step where a purge can fall between. *)

RBegin(a) ==
    /\ ~boot /\ rs.pc = "idle" /\ rj.ph = "none" /\ cnt.restores < MaxRestore
    /\ Free({AssetKey(a)})                                                \* else R13: busy
    /\ claims' = Taken({AssetKey(a)}, "r")
    /\ rs' = [pc |-> "list", a |-> a, list |-> {}]
    /\ Bump("restores")
    /\ UNCHANGED <<diskv, catv, envv, pg, rj, boot>>

REnd == rs' = RIdle /\ claims' = Dropped("r")

\* The View.  No trashed entry: `not_trashed`.
RList ==
    /\ rs.pc = "list"
    /\ LET L == {[e |-> e, tid |-> ent[e].tid] : e \in {i \in Entries : ent[i].st = "trashed" /\ AssetOf(i) = rs.a}}
       IN IF L = {} THEN REnd ELSE rs' = [rs EXCEPT !.pc = "claim", !.list = L] /\ claims' = claims
    /\ UNCHANGED <<diskv, catv, envv, pg, rj, boot, cnt>>

\* K1 on every entry and trash id, or busy.  The rows are not read again (T:restore.go:92-96).
RClaim ==
    /\ rs.pc = "claim"
    /\ LET K == UNION {Keys(x) : x \in rs.list}
       IN IF Free(K) THEN claims' = Taken(K, "r") /\ rs' = [rs EXCEPT !.pc = "verify"] ELSE REnd
    /\ UNCHANGED <<diskv, catv, envv, pg, rj, boot, cnt>>

\* Every trashed file must exist, else `trash_file_missing` (T:restore.go:119-128).
RVerify ==
    /\ rs.pc = "verify"
    /\ IF up /\ \A x \in rs.list : "file" \in tf[x.tid]
       THEN rs' = [rs EXCEPT !.pc = "journal"] /\ claims' = claims
       ELSE REnd
    /\ UNCHANGED <<diskv, catv, envv, pg, rj, boot, cnt>>

RJournal ==                                                               \* R1
    /\ rs.pc = "journal"
    /\ rj' = [ph |-> "prepared", moves |-> rs.list]
    /\ rs' = [rs EXCEPT !.pc = "move"]
    /\ UNCHANGED <<diskv, catv, envv, claims, pg, boot, cnt>>

RMove(x) ==                                                               \* R2
    /\ rs.pc = "move" /\ x \in rs.list /\ "file" \in tf[x.tid]
    /\ tf' = [tf EXCEPT ![x.tid] = @ \ {"file"}]
    /\ rest' = rest \cup {x.e}
    /\ UNCHANGED <<catv, envv, claims, pg, rs, rj, boot, cnt>>

RAdvance ==                                                               \* R5
    /\ rs.pc = "move" /\ \A x \in rs.list : "file" \notin tf[x.tid]
    /\ rj' = [rj EXCEPT !.ph = "applied"]
    /\ rs' = [rs EXCEPT !.pc = "commit"]
    /\ UNCHANGED <<diskv, catv, envv, claims, pg, boot, cnt>>

RCommit ==                                                                \* R6; repository-entry C2
    /\ rs.pc = "commit"
    /\ ent' = [e \in Entries |-> IF \E x \in rs.list : x.e = e /\ ent[e].st = "trashed" /\ ent[e].tid = x.tid
                                 THEN [ent[e] EXCEPT !.st = "present", !.tid = 0, !.rev = @ + 1,
                                                     !.exp = FALSE, !.hold = FALSE]
                                 ELSE ent[e]]
    /\ rest' = rest \ {x.e : x \in rs.list}
    /\ rj' = [rj EXCEPT !.ph = "committed"]
    /\ rs' = [rs EXCEPT !.pc = "finish"]
    /\ UNCHANGED <<tf, assets, audit, envv, claims, pg, boot, cnt>>

RCleanup(x) ==                                                            \* R8: removeTrashRecord
    /\ rs.pc = "finish" /\ x \in rs.list /\ tf[x.tid] # {}
    /\ tf' = [tf EXCEPT ![x.tid] = {}]
    /\ UNCHANGED <<rest, catv, envv, claims, pg, rs, rj, boot, cnt>>

RComplete ==                                                              \* R8: the journal ends; K2
    /\ rs.pc = "finish" /\ \A x \in rs.list : tf[x.tid] = {}
    /\ rj' = NoRj
    /\ REnd
    /\ UNCHANGED <<diskv, catv, envv, pg, boot, cnt>>

\* R7, R9, R14: the request ends, its claims go, the journal stays `running` for recovery.
RAbandon ==
    /\ rs.pc \in {"move", "commit", "finish"} /\ cnt.abandons < MaxAbandon
    /\ REnd
    /\ Bump("abandons")
    /\ UNCHANGED <<diskv, catv, envv, pg, rj, boot>>

RStep == RList \/ RClaim \/ RVerify \/ RJournal \/ RAdvance \/ RCommit \/ RComplete
         \/ \E x \in rs.list : RMove(x) \/ RCleanup(x)

----------------------------------------------------------------------------
(* The other writers of the rows and of the disk. *)

\* A whole Delete of a present entry (trash-assets-operation): new trash id, `trashed_at` now.
Delete(e) ==
    /\ ~boot /\ ent[e].st = "present" /\ cnt.deletes < MaxDelete
    /\ Free({AssetKey(AssetOf(e)), <<"entry", e>>})
    /\ \A x \in rj.moves : x.e # e
    /\ ent' = [ent EXCEPT ![e] = [st |-> "trashed", tid |-> nextT, rev |-> @.rev + 1, exp |-> FALSE, hold |-> FALSE]]
    /\ tf' = [tf EXCEPT ![nextT] = AllParts]
    /\ nextT' = nextT + 1
    /\ Bump("deletes")
    /\ UNCHANGED <<rest, assets, audit, up, broken, claims, pg, rs, rj, boot>>

\* trash-retention H4.  The clock does not look at the hold: inherited Trash carries the `deleted_at` of its
\* sidecar and is as a rule older than the retention.
CutoffPasses(e) ==
    /\ ent[e].st = "trashed" /\ ~ent[e].exp
    /\ ent' = [ent EXCEPT ![e].exp = TRUE]
    /\ UNCHANGED <<diskv, assets, audit, envv, claims, pg, rs, rj, boot, cnt>>

\* H3, C6: one transaction, no claim; `trashed_at` becomes the time of the acceptance.
AcceptRetention(e) ==
    /\ ~boot /\ ent[e].st = "trashed" /\ ent[e].hold
    /\ ent' = [ent EXCEPT ![e].hold = FALSE, ![e].exp = FALSE, ![e].rev = @ + 1]
    /\ UNCHANGED <<diskv, assets, audit, envv, claims, pg, rs, rj, boot, cnt>>

ScanRevive(e) ==                                                          \* repository-entry A4a: the file is back
    /\ ~boot /\ ent[e].st = "missing"
    /\ ent' = [ent EXCEPT ![e].st = "present", ![e].rev = @ + 1]
    /\ UNCHANGED <<diskv, assets, audit, envv, claims, pg, rs, rj, boot, cnt>>

Break(e) ==
    /\ e \notin broken /\ cnt.breaks < MaxBreak
    /\ broken' = broken \cup {e}
    /\ Bump("breaks")
    /\ UNCHANGED <<diskv, catv, up, nextT, claims, pg, rs, rj, boot>>

RepoDown ==
    /\ up /\ cnt.downs < MaxDown
    /\ up' = FALSE
    /\ Bump("downs")
    /\ UNCHANGED <<diskv, catv, broken, nextT, claims, pg, rs, rj, boot>>

RepoUp ==
    /\ ~up /\ up' = TRUE
    /\ UNCHANGED <<diskv, catv, broken, nextT, claims, pg, rs, rj, boot, cnt>>

\* P9, K4, R10: memory is lost; rows, journal and disk stay.
Crash ==
    /\ cnt.crashes < MaxCrash
    /\ pg' = [p \in Procs |-> Idle] /\ rs' = RIdle /\ claims' = {}
    /\ boot' = TRUE
    /\ Bump("crashes")
    /\ UNCHANGED <<diskv, catv, envv, rj>>

\* DESIGN 8.2 step 5: trash journals are recovered before anything else runs.
BootDone ==
    /\ boot
    /\ MaybeRecover
    /\ boot' = FALSE
    /\ UNCHANGED <<assets, audit, envv, claims, pg, rs, cnt>>

Env == \/ \E e \in Entries : Delete(e) \/ CutoffPasses(e) \/ AcceptRetention(e) \/ ScanRevive(e) \/ Break(e)
       \/ RepoDown \/ RepoUp \/ Crash

Next ==
    \/ XStart \/ XRecover \/ BootDone
    \/ \E p \in Https, k \in {"perm", "empty", "rm"}, a \in Assets \cup {0} : HStart(p, k, a)
    \/ \E p \in Procs : PStep(p)
    \/ \E a \in Assets : RBegin(a)
    \/ RStep \/ RAbandon
    \/ Env

Spec == Init /\ [][Next]_vars

\* The server's own steps are fair; a request's arrival, a fault, an abandoned request and a crash are not.
LiveSpec ==
    /\ Spec
    /\ WF_vars(XStart) /\ WF_vars(XRecover) /\ WF_vars(BootDone) /\ WF_vars(RepoUp) /\ WF_vars(RStep)
    /\ \A p \in Procs : WF_vars(PStep(p))

----------------------------------------------------------------------------
(* Checks *)

XType == [e : Entries, tid : Tids, rev : Nat]
WType == [e : Entries, tid : Tids]

TypeOK ==
    /\ ent \in [Entries -> [st : {"none", "present", "missing", "trashed"}, tid : {0} \cup Tids, rev : Nat,
                            exp : BOOLEAN, hold : BOOLEAN]]
    /\ assets \subseteq Assets
    /\ tf \in [Tids -> SUBSET AllParts]
    /\ rest \subseteq Entries
    /\ \A c \in claims : c[2] \in Procs \cup {"r"}
    /\ \A p \in Procs :
        /\ pg[p].pc \in {"idle", "recover", "akey", "check", "list", "claim", "reread", "open", "unlink",
                         "commit", "release"}
        /\ pg[p].kind \in {"none", "expire", "perm", "empty", "rm"}
        /\ pg[p].a \in Assets \cup {0}
        /\ pg[p].list \subseteq [e : Entries, tid : {0} \cup Tids, rev : Nat]
        /\ pg[p].work \subseteq WType /\ pg[p].chunk \subseteq WType
        /\ pg[p].part \in 0..2
        /\ pg[p].done \subseteq Entries /\ pg[p].failed \subseteq Entries
        /\ pg[p].cursor \in {0} \cup Entries
        /\ pg[p].stop \in BOOLEAN
    /\ rs.pc \in {"idle", "list", "claim", "verify", "journal", "move", "commit", "finish"}
    /\ rj.ph \in {"none", "prepared", "applied", "committed"}
    /\ up \in BOOLEAN /\ broken \subseteq Entries /\ audit \in {0, 1} /\ boot \in BOOLEAN
    /\ nextT \in 1..(Len(InitSt) + MaxDelete + 1)

\* INV-32: a key has one owner, and the owner is an action in flight (nothing keeps a claim after it ends).
ClaimsOwned ==
    /\ \A c, d \in claims : c[1] = d[1] => c[2] = d[2]
    /\ \A c \in claims : IF c[2] = "r" THEN rs.pc # "idle" ELSE pg[c[2]].pc # "idle"

\* INV-33 and M:1169.
AssetHasEntry == \A a \in assets : Rows(ent, a) # {}
EntryHasAsset == \A e \in Entries : ent[e].st # "none" => AssetOf(e) \in assets
RowsWellFormed == \A e \in Entries : (ent[e].st = "trashed") = (ent[e].tid # 0)

\* INV-34: nothing of a trash record outlives its row, but for the cleanup a running Restore journal owes.
RecordKnown ==
    \A t \in Tids : tf[t] # {} =>
        \/ \E e \in Entries : ent[e].st = "trashed" /\ ent[e].tid = t
        \/ \E x \in rj.moves : x.tid = t

\* INV-28: the file a Restore has put back still has its Asset (amendment 015 when it does not).
RestoredHasAsset == \A e \in rest : AssetOf(e) \in assets

Mine(p, e, t) ==
    /\ <<<<"entry", e>>, p>> \in claims /\ <<<<"trash", t>>, p>> \in claims
    /\ \A c \in claims : c[1] \in {<<"entry", e>>, <<"trash", t>>} => c[2] = p

\* A trashed file leaves the trash by a Restore's move or by a purge that holds it; expiry takes only what
\* is past the cutoff and not held (INV-29, INV-30, INV-32).
FileLeaves ==
    \A t \in Tids : ("file" \in tf[t] /\ "file" \notin tf'[t]) =>
        \/ \E e \in rest' \ rest : ent[e].tid = t
        \/ \E p \in Procs, e \in Entries :
            /\ pg[p].pc = "unlink" /\ pg[p].kind \in {"expire", "perm", "empty"}
            /\ ent[e].st = "trashed" /\ ent[e].tid = t /\ Mine(p, e, t)
            /\ pg[p].kind = "expire" => ent[e].exp /\ ~ent[e].hold

\* The States column: `purged` is entered from `unlinked_pending_purge` (the whole record gone, the purge
\* holding the entry) or from `missing_entry` by remove-missing, with the audit row in the same step.
RowLeaves ==
    \A e \in Entries : (ent[e].st # "none" /\ ent'[e].st = "none") =>
        /\ audit' # audit
        /\ \E p \in Procs :
            /\ pg[p].pc = "commit" /\ pg'[p].pc # "commit"
            /\ \/ pg[p].kind = "rm" /\ ent[e].st = "missing"
               \/ /\ pg[p].kind \in {"expire", "perm", "empty"}
                  /\ ent[e].st = "trashed" /\ tf[ent[e].tid] = {} /\ Mine(p, e, ent[e].tid)

\* The one purge boundary: an Asset goes in the purge transaction that takes its last entry, and only there.
AssetLeaves ==
    \A a \in assets \ assets' : Rows(ent, a) # {} /\ Rows(ent', a) = {} /\ audit' # audit

AuditInPurge == audit' # audit => \E p \in Procs : pg[p].pc = "commit" /\ pg'[p].pc # "commit"

Conf == FileLeaves /\ RowLeaves /\ AssetLeaves /\ AuditInPurge
Conformance == [][Conf]_vars

\* Liveness.  An entry past its retention, not held, whose file can be removed, does not stay.
Stuck(e) == ent[e].st = "trashed" /\ ent[e].exp /\ ~ent[e].hold /\ e \notin broken
ExpiredGoes == \A e \in Entries : <>[]~Stuck(e)
\* Every purge call returns.
CallEnds == \A p \in Procs : [](pg[p].pc # "idle" => <>(pg[p].pc = "idle"))
=============================================================================
