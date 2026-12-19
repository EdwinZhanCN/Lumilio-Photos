--------------------------- MODULE TrashRetention ---------------------------
(* The machine `trash-retention` (migration/design/machines/trash-retention.md): the retention row of
   one trashed entry (trash_retention: hold, trashed_at) beside the row of the entry itself
   (repository_entries, `repository-entry`), the trash record on disk, and every writer the table
   names: a Delete and its journal (H1), the trash rebuild (H2), accept-retention (H3), the clock
   (H4), the expiry of the maintenance pass (H5), a Restore (H6), an explicit purge (H7), a crash and
   the next start (H8).  One action per statement, transaction, claim or crash point.

   Time is one bit per row: `old` = trashed_at is before the cutoff.  A new clock (H1, H3) is young;
   Tick (H4) makes every clock old.  One Repository.  README.md has the cells behind each action. *)
EXTENDS Naturals, FiniteSets, TLC

CONSTANTS
    NF,             \* files; file f starts in row f, and a file trashed at the start has trash id f
    NR,             \* catalog rows; the rows above NF are entry ids the rebuild may insert
    NT,             \* trash ids; the ids above NF are minted by a Delete
    Start,          \* [1..NF -> {"present", "retained", "expired", "held", "inherited"}]
    MaxDelete, MaxEarly, MaxRestore, MaxPurge, MaxPass, MaxAccept, MaxCrash, MaxRemove,
    LivePasses,     \* TRUE: passes without bound (liveness)
    Amend018,       \* amendment 018: the rebuild claims the trash ids it read until its adopt transaction
    Amend063,       \* amendment 063: the adopt transaction skips a record a running journal names
    Amend064,       \* amendment 064: repository removal (repository-entry D2) deletes the retention rows
    C1ById          \* amendment 041: C1 writes nothing when a row already has the move's trash id

VARIABLES
    ent,            \* repository_entries: [st, f, tid, rev] per row
    ret,            \* trash_retention: [on, hold, old] per row
    tf,             \* the trash record of a trash id: the file in it, 0 when there is none
    tree,           \* the file is at its path in the user's tree
    fo,             \* the file a trash id was minted for (never changes once set)
    known,          \* ghost: this catalog wrote the record of the trash id, or has had a row for it
    tj, rj,         \* the Delete journal, the Restore journal (trash_operations)
    dl, rs, pg, ad, \* memory: a Delete request, a Restore request, the purge calls, the rebuild
    mp,             \* memory: the maintenance pass
    boot,           \* the process is starting: nothing but recovery runs (DESIGN 8.2 step 5)
    gone,           \* the Repository was removed
    aud,            \* parity of the audit rows `trash_hold_released`
    n, nt, nr       \* bounds; last trash id minted; last row inserted

vars == <<ent, ret, tf, tree, fo, known, tj, rj, dl, rs, pg, ad, mp, boot, gone, aud, n, nt, nr>>

Files == 1..NF
Rows == 1..NR
Tids == 1..NT
Kinds == {"x", "h"}                 \* "x": the expiry of the pass; "h": delete permanently or empty trash

NoEnt == [st |-> "none", f |-> 0, tid |-> 0, rev |-> 0]
NoRet == [on |-> FALSE, hold |-> FALSE, old |-> FALSE]
NoJ == [open |-> FALSE, r |-> 0, t |-> 0, old |-> FALSE]
NoRj == [open |-> FALSE, r |-> 0, t |-> 0]
IdleDl == [pc |-> "idle", r |-> 0, t |-> 0]
IdleRs == [pc |-> "idle", r |-> 0, t |-> 0]
IdlePg == [pc |-> "idle", r |-> 0, t |-> 0, rev |-> 0, ut |-> 0]
IdleAd == [pc |-> "idle", recs |-> {}]
IdleMp == [ph |-> "idle", tried |-> {}]

\* Initial states for the configurations (a sequence is a function on 1..NF).
S_present_expired == <<"present", "expired">>
S_present_retained == <<"present", "retained">>
S_held_inherited == <<"held", "inherited">>
S_held_expired == <<"held", "expired">>
S_inherited_expired == <<"inherited", "expired">>
S_present == <<"present">>
S_retained_held == <<"retained", "held">>

Trashed0(f) == Start[f] \in {"retained", "expired", "held"}

Init ==
    /\ ent = [r \in Rows |-> IF r \in Files /\ Start[r] = "present" THEN [st |-> "present", f |-> r, tid |-> 0, rev |-> 0]
                             ELSE IF r \in Files /\ Trashed0(r) THEN [st |-> "trashed", f |-> r, tid |-> r, rev |-> 0]
                             ELSE NoEnt]
    /\ ret = [r \in Rows |-> IF r \in Files /\ Trashed0(r)
                             THEN [on |-> TRUE, hold |-> Start[r] = "held", old |-> Start[r] # "retained"]
                             ELSE NoRet]
    /\ tf = [t \in Tids |-> IF t \in Files /\ Start[t] # "present" THEN t ELSE 0]
    /\ tree = [f \in Files |-> Start[f] = "present"]
    /\ fo = [t \in Tids |-> IF t \in Files THEN t ELSE 0]
    /\ known = [t \in Tids |-> t \in Files /\ Trashed0(t)]
    /\ tj = NoJ /\ rj = NoRj
    /\ dl = IdleDl /\ rs = IdleRs /\ pg = [k \in Kinds |-> IdlePg] /\ ad = IdleAd /\ mp = IdleMp
    /\ boot = FALSE /\ gone = FALSE /\ aud = FALSE
    /\ n = [del |-> 0, early |-> 0, rest |-> 0, purge |-> 0, pass |-> 0, acc |-> 0, crash |-> 0, rem |-> 0]
    /\ nt = NF /\ nr = NF

----------------------------------------------------------------------------
(* Claims (`trash-claim`): a key is held while its action is in flight.  K1 takes every key or none;
   K2 is the step that ends the action; K4 is Crash. *)

PgHolds(k) == pg[k].pc \in {"claimed", "ok", "unlinked"}
DlE == IF dl.pc # "idle" THEN {dl.r} ELSE {}
DlT == IF dl.pc # "idle" THEN {dl.t} ELSE {}
RsE == IF rs.pc # "idle" THEN {rs.r} ELSE {}
RsT == IF rs.pc # "idle" THEN {rs.t} ELSE {}
PgE(k) == IF PgHolds(k) THEN {pg[k].r} ELSE {}
PgT(k) == IF PgHolds(k) THEN {pg[k].t} ELSE {}
AdT == IF Amend018 /\ ad.pc = "read" THEN ad.recs ELSE {}
EClaims == DlE \cup RsE \cup PgE("x") \cup PgE("h")
TClaims == DlT \cup RsT \cup PgT("x") \cup PgT("h") \cup AdT

RowOf(E, t) == {k \in Rows : E[k].st = "trashed" /\ E[k].tid = t}
Expired(r) == ent[r].st = "trashed" /\ ret[r].on /\ ~ret[r].hold /\ ret[r].old

----------------------------------------------------------------------------
(* H1: a Delete (`trash-assets-operation`).  Claims and a new trash id; E1 the journal; E2 the
   sidecar and the move; E7 the commit, which is `repository-entry` C1 and H1 in one transaction,
   with trashed_at = the time of the request.  E13/E8: the request ends early, its claims are
   released and the journal stays running (QUESTIONS E271). *)

\* C1 and H1 on [e, r]; `old`: the request's time is before the cutoff by now.
TrashedBy(S, r, t, old) ==
    IF C1ById /\ RowOf(S.e, t) # {} THEN S
    ELSE [e |-> [S.e EXCEPT ![r] = [@ EXCEPT !.st = "trashed", !.tid = t, !.rev = @ + 1]],
          r |-> [S.r EXCEPT ![r] = [on |-> TRUE, hold |-> FALSE, old |-> old]]]

DBegin(r) ==
    /\ ~boot /\ ~gone /\ n.del < MaxDelete /\ dl.pc = "idle" /\ ~tj.open
    /\ ent[r].st = "present" /\ tree[ent[r].f] /\ r \notin EClaims /\ nt < NT
    /\ dl' = [pc |-> "claimed", r |-> r, t |-> nt + 1]
    /\ nt' = nt + 1 /\ fo' = [fo EXCEPT ![nt + 1] = ent[r].f]
    /\ n' = [n EXCEPT !.del = @ + 1]
    /\ UNCHANGED <<ent, ret, tf, tree, known, tj, rj, rs, pg, ad, mp, boot, gone, aud, nr>>

DJournal ==             \* E1: one writer transaction
    /\ dl.pc = "claimed"
    /\ tj' = [open |-> TRUE, r |-> dl.r, t |-> dl.t, old |-> FALSE]
    /\ dl' = [dl EXCEPT !.pc = "journaled"]
    /\ UNCHANGED <<ent, ret, tf, tree, fo, known, rj, rs, pg, ad, mp, boot, gone, aud, n, nt, nr>>

DMove ==                \* E2: the info sidecar, then the move into the trash
    /\ dl.pc = "journaled"
    /\ tf' = [tf EXCEPT ![dl.t] = ent[dl.r].f]
    /\ tree' = [tree EXCEPT ![ent[dl.r].f] = FALSE]
    /\ known' = [known EXCEPT ![dl.t] = TRUE]
    /\ dl' = [dl EXCEPT !.pc = "moved"]
    /\ UNCHANGED <<ent, ret, fo, tj, rj, rs, pg, ad, mp, boot, gone, aud, n, nt, nr>>

DCommit ==              \* E7: C1, H1 and the end of the journal in one transaction; then K2
    /\ dl.pc = "moved" /\ ent[dl.r].st = "present"
    /\ LET S == TrashedBy([e |-> ent, r |-> ret], dl.r, dl.t, tj.old) IN ent' = S.e /\ ret' = S.r
    /\ tj' = NoJ /\ dl' = IdleDl
    /\ UNCHANGED <<tf, tree, fo, known, rj, rs, pg, ad, mp, boot, gone, aud, n, nt, nr>>

DEarly ==               \* E13, E8: the request returns its error; K2/K5; the journal stays running
    /\ dl.pc \in {"journaled", "moved"} /\ n.early < MaxEarly
    /\ dl' = IdleDl
    /\ n' = [n EXCEPT !.early = @ + 1]
    /\ UNCHANGED <<ent, ret, tf, tree, fo, known, tj, rj, rs, pg, ad, mp, boot, gone, aud, nt, nr>>

\* E10 recovery of the Delete journal: the disk decides (decision table of trash-assets-operation).
RecDelete(S) == IF tj.open /\ tf[tj.t] # 0 THEN TrashedBy(S, tj.r, tj.t, tj.old) ELSE S

----------------------------------------------------------------------------
(* H6: a Restore (`restore-assets-operation`).  Its claims and its journal are one step here. *)

RBegin(r) ==
    /\ ~boot /\ ~gone /\ n.rest < MaxRestore /\ rs.pc = "idle" /\ ~rj.open
    /\ ent[r].st = "trashed" /\ r \notin EClaims /\ ent[r].tid \notin TClaims
    /\ tf[ent[r].tid] # 0 /\ ~tree[ent[r].f]
    /\ rs' = [pc |-> "begun", r |-> r, t |-> ent[r].tid]
    /\ rj' = [open |-> TRUE, r |-> r, t |-> ent[r].tid]
    /\ n' = [n EXCEPT !.rest = @ + 1]
    /\ UNCHANGED <<ent, ret, tf, tree, fo, known, tj, dl, pg, ad, mp, boot, gone, aud, nt, nr>>

RMove ==
    /\ rs.pc = "begun"
    /\ tf' = [tf EXCEPT ![rs.t] = 0]
    /\ tree' = [tree EXCEPT ![ent[rs.r].f] = TRUE]
    /\ rs' = [rs EXCEPT !.pc = "moved"]
    /\ UNCHANGED <<ent, ret, fo, known, tj, rj, dl, pg, ad, mp, boot, gone, aud, n, nt, nr>>

RCommit ==              \* C2 and H6 in one transaction, the journal ends; then K2
    /\ rs.pc = "moved"
    /\ ent' = [ent EXCEPT ![rs.r] = [@ EXCEPT !.st = "present", !.tid = 0, !.rev = @ + 1]]
    /\ ret' = [ret EXCEPT ![rs.r] = NoRet]                                \* G8 H6 clears the retention row
    /\ rj' = NoRj /\ rs' = IdleRs
    /\ UNCHANGED <<tf, tree, fo, known, tj, dl, pg, ad, mp, boot, gone, aud, n, nt, nr>>

\* Recovery of the Restore journal: a file that left the trash is committed present.
RecRestore(S) ==
    IF rj.open /\ tf[rj.t] = 0 /\ S.e[rj.r].st = "trashed" /\ S.e[rj.r].tid = rj.t
    THEN [e |-> [S.e EXCEPT ![rj.r] = [@ EXCEPT !.st = "present", !.tid = 0, !.rev = @ + 1]],
          r |-> [S.r EXCEPT ![rj.r] = NoRet]]
    ELSE S

----------------------------------------------------------------------------
(* H5 and H7: a purge call (`trash-purge`), one entry per turn.  P1/P2/P3 the listing; P10 the
   claim; P12 the second read; P5 the unlink; P7 the transaction (repository-entry D1 with H5/H7). *)

PList(k, r) ==
    /\ ~boot /\ ~gone /\ pg[k].pc = "idle" /\ ent[r].st = "trashed"
    /\ IF k = "x"
       THEN /\ mp.ph = "expire" /\ r \notin mp.tried
            /\ ret[r].on
            /\ ~ret[r].hold                                               \* G1 not held (INV-30)
            /\ ret[r].old                                                 \* G2 past the cutoff (INV-29)
            /\ mp' = [mp EXCEPT !.tried = @ \cup {r}]
            /\ n' = n
       ELSE /\ n.purge < MaxPurge
            /\ n' = [n EXCEPT !.purge = @ + 1]
            /\ mp' = mp
    /\ pg' = [pg EXCEPT ![k] = [pc |-> "listed", r |-> r, t |-> ent[r].tid, rev |-> ent[r].rev, ut |-> 0]]
    /\ UNCHANGED <<ent, ret, tf, tree, fo, known, tj, rj, dl, rs, ad, boot, gone, aud, nt, nr>>

PClaim(k) ==            \* K1 on the entry and its trash id, or the call ends (expiry skips, HTTP is busy)
    /\ pg[k].pc = "listed"
    /\ pg' = [pg EXCEPT ![k] =
                IF pg[k].r \notin EClaims /\ pg[k].t \notin TClaims       \* G9 a held key is not taken
                THEN [@ EXCEPT !.pc = "claimed"] ELSE IdlePg]
    /\ UNCHANGED <<ent, ret, tf, tree, fo, known, tj, rj, dl, rs, ad, mp, boot, gone, aud, n, nt, nr>>

PReread(k) ==           \* P12: the row as it is now, or the entry is left alone
    /\ pg[k].pc = "claimed"
    /\ pg' = [pg EXCEPT ![k] =
                IF /\ ent[pg[k].r].st = "trashed"
                   /\ ent[pg[k].r].rev = pg[k].rev                        \* G3 the revision that was listed
                THEN [@ EXCEPT !.pc = "ok", !.ut = ent[pg[k].r].tid] ELSE IdlePg]
    /\ UNCHANGED <<ent, ret, tf, tree, fo, known, tj, rj, dl, rs, ad, mp, boot, gone, aud, n, nt, nr>>

PUnlink(k) ==           \* P5: file, directory and sidecar of the row read again
    /\ pg[k].pc = "ok"
    /\ tf' = [tf EXCEPT ![pg[k].ut] = 0]
    /\ pg' = [pg EXCEPT ![k] = [@ EXCEPT !.pc = "unlinked"]]
    /\ UNCHANGED <<ent, ret, tree, fo, known, tj, rj, dl, rs, ad, mp, boot, gone, aud, n, nt, nr>>

PCommit(k) ==           \* P7: D1 and H5/H7 in one transaction; then K2
    /\ pg[k].pc = "unlinked"
    /\ ent' = [ent EXCEPT ![pg[k].r] = NoEnt]
    /\ ret' = [ret EXCEPT ![pg[k].r] = NoRet]                             \* G10 the retention row goes with the entry
    /\ pg' = [pg EXCEPT ![k] = IdlePg]
    /\ UNCHANGED <<tf, tree, fo, known, tj, rj, dl, rs, ad, mp, boot, gone, aud, n, nt, nr>>

----------------------------------------------------------------------------
(* H3: accept-retention.  One transaction, no claim (T:hold.go:52-99). *)

Accept(r) ==
    /\ ~boot /\ ~gone /\ n.acc < MaxAccept
    /\ ret[r].on
    /\ ret[r].hold                                                        \* G5 WHERE trash_hold IS NOT NULL
    /\ ret' = [ret EXCEPT ![r] = [on |-> TRUE, hold |-> FALSE,
                                  old |-> FALSE]]                         \* G4 trashed_at := the acceptance
    /\ ent' = [ent EXCEPT ![r] = [@ EXCEPT !.rev = @ + 1]]
    /\ aud' = ~aud
    /\ n' = [n EXCEPT !.acc = @ + 1]
    /\ UNCHANGED <<tf, tree, fo, known, tj, rj, dl, rs, pg, ad, mp, boot, gone, nt, nr>>

(* H4: the cutoff passes every clock that is running, the request time of an open Delete journal
   included. *)
Tick ==
    /\ ~gone
    /\ (\E r \in Rows : ret[r].on /\ ~ret[r].old) \/ (tj.open /\ ~tj.old)
    /\ ret' = [r \in Rows |-> IF ret[r].on THEN [ret[r] EXCEPT !.old = TRUE] ELSE ret[r]]
    /\ tj' = IF tj.open THEN [tj EXCEPT !.old = TRUE] ELSE tj
    /\ UNCHANGED <<ent, tf, tree, fo, known, rj, dl, rs, pg, ad, mp, boot, gone, aud, n, nt, nr>>

----------------------------------------------------------------------------
(* The maintenance pass (`trash-maintenance-pass`): recovery, then the rebuild (H2), then expiry (H5). *)

PassStart ==            \* M1, M4
    /\ ~boot /\ ~gone /\ mp.ph = "idle" /\ (LivePasses \/ n.pass < MaxPass)
    /\ mp' = [ph |-> "recover", tried |-> {}]
    /\ n' = IF LivePasses THEN n ELSE [n EXCEPT !.pass = @ + 1]
    /\ UNCHANGED <<ent, ret, tf, tree, fo, known, tj, rj, dl, rs, pg, ad, boot, gone, aud, nt, nr>>

PassRecover ==          \* E10 for a journal nobody holds; E11 otherwise (errInFlight)
    /\ mp.ph = "recover"
    /\ IF /\ tj.open
          /\ tj.r \notin EClaims /\ tj.t \notin TClaims                   \* G11 a journal still in flight is skipped
       THEN /\ LET S == RecDelete([e |-> ent, r |-> ret]) IN ent' = S.e /\ ret' = S.r
            /\ tj' = NoJ
       ELSE UNCHANGED <<ent, ret, tj>>
    /\ mp' = [mp EXCEPT !.ph = "rebuild"]
    /\ UNCHANGED <<tf, tree, fo, known, rj, dl, rs, pg, ad, boot, gone, aud, n, nt, nr>>

ACheck ==               \* one View: the rebuild waits while a trash journal is open (T:rebuild.go:58-67)
    /\ mp.ph = "rebuild" /\ ad.pc = "idle"
    /\ IF ~tj.open /\ ~rj.open
       THEN ad' = [pc |-> "checked", recs |-> {}] /\ mp' = mp
       ELSE ad' = ad /\ mp' = [mp EXCEPT !.ph = "expire"]
    /\ UNCHANGED <<ent, ret, tf, tree, fo, known, tj, rj, dl, rs, pg, boot, gone, aud, n, nt, nr>>

ARead ==                \* F12: the records whose file exists and whose id no action holds (K3; K1 with 018)
    /\ ad.pc = "checked"
    /\ LET recs == {t \in Tids : tf[t] # 0 /\ t \notin TClaims}
       IN IF recs = {} THEN ad' = IdleAd /\ mp' = [mp EXCEPT !.ph = "expire"]
          ELSE ad' = [pc |-> "read", recs |-> recs] /\ mp' = mp
    /\ UNCHANGED <<ent, ret, tf, tree, fo, known, tj, rj, dl, rs, pg, boot, gone, aud, n, nt, nr>>

Journaled(t) == (tj.open /\ tj.t = t) \/ (rj.open /\ rj.t = t)
ACommit ==              \* the adopt transaction: C4 and H2 per record; then K2 (with 018)
    /\ ad.pc = "read"
    /\ LET A == {t \in ad.recs : /\ RowOf(ent, t) = {}                    \* G7 a known trash id is skipped
                                 /\ ~(Amend063 /\ Journaled(t))}
           slot(t) == nr + Cardinality({u \in A : u <= t})
           tid(k) == CHOOSE t \in A : slot(t) = k
           new == {slot(t) : t \in A}
       IN /\ Assert(nr + Cardinality(A) <= NR, "NR is too small for this configuration")
          /\ ent' = [k \in Rows |-> IF k \in new THEN [st |-> "trashed", f |-> fo[tid(k)], tid |-> tid(k), rev |-> 0]
                                    ELSE ent[k]]
          /\ ret' = [k \in Rows |-> IF k \in new THEN [on |-> TRUE,
                                                       hold |-> TRUE,     \* G6 inherited Trash is held
                                                       old |-> TRUE]
                                    ELSE ret[k]]
          /\ known' = [t \in Tids |-> known[t] \/ t \in A]
          /\ nr' = nr + Cardinality(A)
    /\ ad' = IdleAd /\ mp' = [mp EXCEPT !.ph = "expire"]
    /\ UNCHANGED <<tf, tree, fo, tj, rj, dl, rs, pg, boot, gone, aud, n, nt>>

PassEnd ==              \* nothing left to list: M2 -> idle
    /\ mp.ph = "expire" /\ pg["x"].pc = "idle"
    /\ ~\E r \in Rows : Expired(r) /\ r \notin mp.tried
    /\ mp' = IdleMp
    /\ UNCHANGED <<ent, ret, tf, tree, fo, known, tj, rj, dl, rs, pg, ad, boot, gone, aud, n, nt, nr>>

----------------------------------------------------------------------------
(* H8: the process dies; memory and claims are lost (K4).  Startup recovers the trash journals
   before anything else runs. *)

Crash ==
    /\ ~gone /\ n.crash < MaxCrash
    /\ dl' = IdleDl /\ rs' = IdleRs /\ pg' = [k \in Kinds |-> IdlePg] /\ ad' = IdleAd /\ mp' = IdleMp
    /\ boot' = TRUE
    /\ n' = [n EXCEPT !.crash = @ + 1]
    /\ UNCHANGED <<ent, ret, tf, tree, fo, known, tj, rj, gone, aud, nt, nr>>

BootDone ==
    /\ boot
    /\ LET S == RecRestore(RecDelete([e |-> ent, r |-> ret])) IN ent' = S.e /\ ret' = S.r
    /\ tj' = NoJ /\ rj' = NoRj
    /\ boot' = FALSE
    /\ UNCHANGED <<tf, tree, fo, known, dl, rs, pg, ad, mp, gone, aud, n, nt, nr>>

(* `repository-entry` D2: the Repository is removed and every entry of it is deleted.  The files
   stay (INV-34).  Nothing of this model runs on a Repository that is gone. *)
RepoRemove ==
    /\ ~boot /\ n.rem < MaxRemove
    /\ dl.pc = "idle" /\ rs.pc = "idle" /\ ad.pc = "idle" /\ mp.ph = "idle" /\ \A k \in Kinds : pg[k].pc = "idle"
    /\ ~tj.open /\ ~rj.open
    /\ ent' = [r \in Rows |-> NoEnt]
    /\ ret' = IF Amend064 THEN [r \in Rows |-> NoRet] ELSE ret
    /\ gone' = TRUE
    /\ n' = [n EXCEPT !.rem = @ + 1]
    /\ UNCHANGED <<tf, tree, fo, known, tj, rj, dl, rs, pg, ad, mp, boot, aud, nt, nr>>

----------------------------------------------------------------------------
DeleteStep == DJournal \/ DMove \/ DCommit
RestoreStep == RMove \/ RCommit
PurgeStep(k) == PClaim(k) \/ PReread(k) \/ PUnlink(k) \/ PCommit(k)
PassStep == PassRecover \/ ACheck \/ ARead \/ ACommit \/ PassEnd \/ PurgeStep("x") \/ \E r \in Rows : PList("x", r)
HttpStep == DeleteStep \/ RestoreStep \/ PurgeStep("h")

Next ==          \* nothing is enabled once the Repository is gone: every action that begins something asks ~gone
    \/ \E r \in Rows : DBegin(r) \/ RBegin(r) \/ PList("h", r) \/ Accept(r)
    \/ HttpStep \/ DEarly
    \/ PassStart \/ PassStep
    \/ Tick \/ Crash \/ BootDone \/ RepoRemove

Spec == Init /\ [][Next]_vars
LiveSpec == Spec /\ WF_vars(PassStart) /\ WF_vars(PassStep) /\ WF_vars(HttpStep) /\ WF_vars(BootDone)

----------------------------------------------------------------------------
(* Checks *)

TypeOK ==
    /\ ent \in [Rows -> [st : {"none", "present", "trashed"}, f : 0..NF, tid : 0..NT, rev : 0..(MaxDelete + MaxRestore + MaxAccept + 2)]]
    /\ ret \in [Rows -> [on : BOOLEAN, hold : BOOLEAN, old : BOOLEAN]]
    /\ tf \in [Tids -> 0..NF] /\ tree \in [Files -> BOOLEAN] /\ fo \in [Tids -> 0..NF] /\ known \in [Tids -> BOOLEAN]
    /\ tj \in [open : BOOLEAN, r : 0..NR, t : 0..NT, old : BOOLEAN]
    /\ rj \in [open : BOOLEAN, r : 0..NR, t : 0..NT]
    /\ dl \in [pc : {"idle", "claimed", "journaled", "moved"}, r : 0..NR, t : 0..NT]
    /\ rs \in [pc : {"idle", "begun", "moved"}, r : 0..NR, t : 0..NT]
    /\ pg \in [Kinds -> [pc : {"idle", "listed", "claimed", "ok", "unlinked"}, r : 0..NR, t : 0..NT, rev : Nat, ut : 0..NT]]
    /\ ad \in [pc : {"idle", "checked", "read"}, recs : SUBSET Tids]
    /\ mp \in [ph : {"idle", "recover", "rebuild", "expire"}, tried : SUBSET Rows]
    /\ boot \in BOOLEAN /\ gone \in BOOLEAN /\ aud \in BOOLEAN
    /\ nt \in 0..NT /\ nr \in 0..NR

\* INV-32: a key has one owner.
ClaimsOwned ==
    /\ DlE \cap RsE = {} /\ DlE \cap PgE("x") = {} /\ DlE \cap PgE("h") = {}
    /\ RsE \cap PgE("x") = {} /\ RsE \cap PgE("h") = {} /\ PgE("x") \cap PgE("h") = {}
    /\ DlT \cap RsT = {} /\ DlT \cap PgT("x") = {} /\ DlT \cap PgT("h") = {} /\ DlT \cap AdT = {}
    /\ RsT \cap PgT("x") = {} /\ RsT \cap PgT("h") = {} /\ RsT \cap AdT = {}
    /\ PgT("x") \cap PgT("h") = {} /\ PgT("x") \cap AdT = {} /\ PgT("h") \cap AdT = {}

\* The States column: a retention row exists exactly while its entry is trashed.
RetentionIffTrashed == \A r \in Rows : ret[r].on <=> ent[r].st = "trashed"

\* INV-31: one trashed row per trash record.
OneRowPerRecord == \A t \in Tids : Cardinality(RowOf(ent, t)) <= 1

\* The row an open Delete journal names is still the present row the Delete read (so C1 is never refused here).
JournalRowPresent == tj.open => ent[tj.r].st = "present"

\* A file in the trash has a trashed row, or the running Delete journal that moved it, or is inherited.
RecordHasRow == gone \/ \A t \in Tids : tf[t] # 0 => (RowOf(ent, t) # {} \/ (tj.open /\ tj.t = t) \/ ~known[t])

\* INV-30, first half: a hold is set only when a row is inserted, and only for a record whose file is in
\* the trash and which this catalog neither wrote nor has known.
HeldInherited ==
    \A r \in Rows : (ret'[r].on /\ ret'[r].hold /\ ~(ret[r].on /\ ret[r].hold)) =>
        /\ ~ret[r].on /\ ent'[r].tid \in Tids
        /\ ~known[ent'[r].tid] /\ tf[ent'[r].tid] # 0

\* INV-30, second half: a row inserted for such a record is held.
InheritedHeld ==
    \A r \in Rows : (~ret[r].on /\ ret'[r].on /\ ent'[r].tid \in Tids /\ ~known[ent'[r].tid]) => ret'[r].hold

\* INV-29, INV-30, INV-32: a trashed file leaves the trash by a Restore's move, or by a purge that holds
\* its claim; by expiry only when a row has its trash id and every such row is unheld and past the cutoff.
FileLeaves ==
    \A t \in Tids : (tf[t] # 0 /\ tf'[t] = 0) =>
        \/ rs.pc = "begun" /\ rs.t = t
        \/ \E k \in Kinds :
              /\ pg[k].pc = "ok" /\ pg[k].ut = t
              /\ k = "x" => /\ RowOf(ent, t) # {}
                            /\ \A r \in RowOf(ent, t) : ret[r].on /\ ~ret[r].hold /\ ret[r].old

\* The clock of a row that stays: H3 starts it at the acceptance; nothing sets a hold on it; an expired
\* row never becomes retained again (retained, expired x H3 are refused).
ClockRules ==
    \A r \in Rows : (ret[r].on /\ ret'[r].on /\ ent'[r].tid = ent[r].tid) =>
        /\ (ret[r].hold /\ ~ret'[r].hold) => ~ret'[r].old
        /\ ~ret[r].hold => ~ret'[r].hold
        /\ (~ret[r].hold /\ ret[r].old) => ret'[r].old

\* `trash_hold_released` is written in the transaction that releases a hold, and in no other (0 rows, no audit).
AuditOnRelease ==
    (aud' # aud) <=> \E r \in Rows : ret[r].on /\ ret[r].hold /\ ret'[r].on /\ ~ret'[r].hold

\* A retention row goes with a Restore's commit (H6), with a purge transaction that holds the entry
\* (H5 only for an unheld row past the cutoff; H7), or with its Repository.
RowLeaves ==
    \A r \in Rows : (ret[r].on /\ ~ret'[r].on) =>
        \/ ent'[r].st = "present"
        \/ \E k \in Kinds : /\ pg[k].pc = "unlinked" /\ pg[k].r = r /\ ent'[r].st = "none"
                            /\ k = "x" => (~ret[r].hold /\ ret[r].old)
        \/ gone'

Conformance == [][HeldInherited /\ InheritedHeld /\ FileLeaves /\ ClockRules /\ AuditOnRelease /\ RowLeaves]_vars
FileLeavesOnly == [][FileLeaves]_vars

\* H5, H8: an entry past its retention and not held does not stay (purged, or restored).
ExpiredGoes == \A r \in Rows : Expired(r) ~> ~Expired(r)
=============================================================================
