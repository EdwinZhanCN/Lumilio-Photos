--------------------------- MODULE UploadSession ---------------------------
(* The machine `upload-session` (migration/design/machines/upload-session.md):
   one upload session id in `ops.Sessions` (one cell.Cell, DESIGN 6.4) and
   its manifest `work/uploads/<session>/session.json`, with the statements of
   its writers: a create-or-resume request, a batch request that carries one
   chunk, a single-file batch request, the expiry ticker, the staging sweep,
   a crash.  Beside them, for incident I-4, the Repository's access gate
   (DESIGN 6.6, resources 3 and 6): a storage command that enters the barrier
   and drains, a media stream that holds a handle, and a progress read of
   another session (one step of the same cell).

   One action is one `cell.Do`, one file operation (a handle admitted at
   once or refused busy, the operation, the release), one wait that returns,
   or one crash point.  A manifest operation is a step of its own after the
   cell step that ordered it (the cell cannot be held across a file
   operation: DESIGN 6.4, 6.6).
   SM: = legacy server/internal/ingest/upload/session_manager.go,
   SV: = server/internal/ingest/upload/service.go,
   ST: = server/internal/storage/staging_manager.go. *)
EXTENDS Naturals, FiniteSets

CONSTANTS
    Amend111,   \* TRUE: one writer applies a session id's manifest operations; its revision check and the file operation are one step (amendment 111)
    Amend112,   \* TRUE: a manifest that reads `merging` is restored as `uploading` (amendment 112)
    Amend113,   \* TRUE: the cell remembers an end; a create restores only an id with no entry and no end in this generation (amendment 113)
    Amend114,   \* TRUE: the sweep holds the id in the cell from its list to after its removal; a request for it is refused busy (amendment 114)
    Creators,   \* create-or-resume requests (strings)
    Batches,    \* batch requests that carry one chunk each
    Singles,    \* single-file batch requests
    Probes,     \* progress reads (GET) of another session: one step of the same cell
    Other,      \* the requests of another upload under the same session id (other filename, size or user)
    Chunks,     \* the chunk indexes of the chunked upload; 1 is among them
    Sweeps,     \* TRUE: the staging sweep runs
    MaxCmd,     \* storage commands that enter the Repository's barrier, one after the other
    MaxOpen,    \* media streams opened on the Repository, one after the other
    Deadlines,  \* TRUE: a drain may give up at its deadline (`BarrierDrain`)
    MaxCrash, MaxBusy, MaxFail, MaxCancel, MaxEnv

ASSUME 1 \in Chunks

Parts   == Batches \cup Singles
Reqs    == Creators \cup Parts \cup Probes
Actors  == Creators \cup Parts \cup {"x"}           \* who orders manifest operations; "x" is the expiry ticker
Meta(p) == IF p \in Other THEN "m2" ELSE "m1"
KindOf(p) == IF p \in Singles THEN "single" ELSE "chunked"
Need(k) == IF k = "single" THEN {1} ELSE Chunks
Rec(s, r, k, m) == [st |-> s, rcv |-> r, kind |-> k, meta |-> m]
NoM     == Rec("absent", {}, "-", "-")

VARIABLES
    st, rcv, kind, meta,   \* memory, in the cell: the map entry ("none": not in the map), its received chunks, single or chunked, whose upload
    idle,                  \* memory: LastActivity is older than the 30 minutes (SM:268)
    tomb,                  \* memory, in the cell: the id ended in this generation (amendments 113, 114)
    claim,                 \* memory, in the cell: the sweep holds the id (amendment 114)
    cellBy,                \* who holds the cell between steps: always "none" (the cell is a leaf; DESIGN 6.4); a mutant holds it
    life,                  \* ghost: "ended" once an end took the entry out of the map; "none" before, and after a crash that found the files
    rev, written,          \* memory: the manifest writer of this session id: last revision taken, last revision settled (SM:65-70)
    op, snap, rv, chk,     \* per actor: the manifest operation it ordered ("none", "write", "remove"), its snapshot, its revision, "check passed"
    applied, lag,          \* ghosts: the revision whose effect the manifest shows; a manifest operation was refused busy since
    mf, aged, online,      \* disk: the manifest; its directory is older than the sweep's hour; the Repository is active
    pc, ck, out, canc,     \* per request: where it is; the chunk it carries; what its merge answered; its deadline has passed
    lm,                    \* per create request: the manifest it loaded
    wpc, wkeep, wgone,     \* the sweep: where it is; "a live session has this id" as its cell step read it; it removed the directory
    bar, spc, hold,        \* the access gate: barrier entered; the storage command's step; the stream holds a handle
    ev, who,               \* ghosts: the table event the last step took ("none": no event), and whose step it was
    nCrash, nBusy, nFail, nCancel, nEnv, nCmd, nOpen

sess  == <<st, rcv, kind, meta>>
wr    == <<rev, written, op, snap, rv, chk>>
gh    == <<applied, lag>>
disk  == <<mf, aged, online>>
req   == <<pc, ck, out, canc>>
sw    == <<wpc, wkeep, wgone>>
gate  == <<bar, spc, hold>>
count == <<nCrash, nBusy, nFail, nCancel, nEnv, nCmd, nOpen>>
vars  == <<sess, idle, tomb, claim, cellBy, life, wr, gh, disk, req, lm, sw, gate, ev, who, count>>

Quiet == \A p \in Actors : op[p] = "none"        \* no manifest operation is ordered and not yet settled

Init ==
    /\ st = "none" /\ rcv = {} /\ kind = "-" /\ meta = "-" /\ idle = FALSE
    /\ tomb = FALSE /\ claim = FALSE /\ cellBy = "none" /\ life = "none"
    /\ rev = 0 /\ written = 0
    /\ op = [p \in Actors |-> "none"] /\ snap = [p \in Actors |-> NoM]
    /\ rv = [p \in Actors |-> 0] /\ chk = [p \in Actors |-> FALSE]
    /\ applied = 0 /\ lag = FALSE
    /\ mf = NoM /\ aged = FALSE /\ online = TRUE
    /\ pc = [p \in Reqs |-> "idle"] /\ ck = [p \in Parts |-> 1]
    /\ out = [p \in Parts |-> "-"] /\ canc = [p \in Parts |-> FALSE]
    /\ lm = [c \in Creators |-> NoM]
    /\ wpc = "idle" /\ wkeep = FALSE /\ wgone = FALSE
    /\ bar = FALSE /\ spc = "idle" /\ hold = FALSE
    /\ ev = "none" /\ who = "-"
    /\ nCrash = 0 /\ nBusy = 0 /\ nFail = 0 /\ nCancel = 0 /\ nEnv = 0 /\ nCmd = 0 /\ nOpen = 0

\* A file operation: the handle is admitted at once or refused busy at once (DESIGN 6.6, INV-52).
Access(doIt, busyIt) == IF bar THEN busyIt ELSE doIt                        \* A1

\* A cell step may run only while nobody holds the cell across steps.
CellFor(p) == cellBy \in {"none", p}

\* A cell step that changes the session takes the next revision and orders one manifest operation (SM:77-85, 173-185).
Order(p, o, s, r, k, m) ==
    /\ rev' = rev + 1
    /\ rv' = [rv EXCEPT ![p] = rev + 1]
    /\ op' = [op EXCEPT ![p] = o]
    /\ snap' = [snap EXCEPT ![p] = Rec(s, r, k, m)]
    /\ idle' = FALSE
    /\ cellBy' = "none"                                                     \* L1 the cell is released at the end of its step; the file operation is a step of its own
NoOrder == UNCHANGED <<rev, rv, op, snap, idle, cellBy>>

Set(s, r, k, m) == st' = s /\ rcv' = r /\ kind' = k /\ meta' = m
End(p) ==
    /\ Set("none", {}, "-", "-") /\ life' = "ended" /\ tomb' = (tomb \/ Amend113)
    /\ Order(p, "remove", "absent", {}, "-", "-")
Same == UNCHANGED <<sess, life, tomb>> /\ NoOrder                           \* a cell step that changes nothing of the session
Done(p) == pc' = [pc EXCEPT ![p] = "done"]
Took(e, p) == ev' = e /\ who' = p

-----------------------------------------------------------------------------
(* The manifest writer (SM:60-120).  The old one held its own mutex across
   the revision check and the file write.  DESIGN 6.4 and 6.5 leave the cell
   as the only mutex and no file operation inside it: as written the check is
   a cell step and the write a file step (MCheck, MPut).  With amendment 111
   one writer applies them, check and file operation in one step (MApply). *)

Pass(p) ==
    /\ (op[p] = "write"  => rv[p] > written)                                \* W1 a snapshot older than the last one settled is not written
    /\ (op[p] = "remove" => rv[p] > written)                                \* W2 a removal older than the last one settled removes nothing

Put(p) ==
    /\ mf' = IF op[p] = "write" THEN snap[p] ELSE NoM
    /\ aged' = FALSE
    /\ applied' = rv[p] /\ lag' = FALSE

Refused == UNCHANGED <<mf, aged, applied>> /\ lag' = TRUE                   \* busy: the operation is lost; the session in memory stays (SM:95-97)
Release(p) == cellBy' = IF cellBy = p THEN "none" ELSE cellBy

MApply(p) ==
    /\ Amend111 /\ op[p] # "none"
    /\ IF Pass(p) THEN Access(Put(p), Refused) /\ written' = rv[p]              \* a refused operation is settled too: nothing older is applied after it
       ELSE UNCHANGED <<mf, aged, applied, lag, written>>
    /\ op' = [op EXCEPT ![p] = "none"] /\ Release(p)
    /\ Took("none", p)
    /\ UNCHANGED <<sess, idle, tomb, claim, life, rev, snap, rv, chk, online, req, lm, sw, gate, count>>

MCheck(p) ==                                \* a cell step
    /\ ~Amend111 /\ op[p] # "none" /\ ~chk[p] /\ CellFor(p)
    /\ IF Pass(p) THEN written' = rv[p] /\ chk' = [chk EXCEPT ![p] = TRUE] /\ op' = op /\ UNCHANGED cellBy
       ELSE op' = [op EXCEPT ![p] = "none"] /\ Release(p) /\ UNCHANGED <<written, chk>>
    /\ Took("none", p)
    /\ UNCHANGED <<sess, idle, tomb, claim, life, rev, snap, rv, gh, disk, req, lm, sw, gate, count>>

MPut(p) ==                                  \* a file step
    /\ ~Amend111 /\ chk[p]
    /\ Access(Put(p), Refused)
    /\ chk' = [chk EXCEPT ![p] = FALSE] /\ op' = [op EXCEPT ![p] = "none"] /\ Release(p)
    /\ Took("none", p)
    /\ UNCHANGED <<sess, idle, tomb, claim, life, rev, written, snap, rv, online, req, lm, sw, gate, count>>

MStep(p) == MApply(p) \/ MCheck(p) \/ MPut(p)

-----------------------------------------------------------------------------
(* POST /assets/batch/sessions (SV:427-433, SM:122-147): the manifest is read
   with the cell released, then one cell step decides. *)

RestoreSt(s) == IF s = "merging" /\ Amend112 THEN "uploading" ELSE s

CLoad(c) ==                                 \* one file read: SM:126, 406-452; a refused read is read as no manifest (SM:126-128)
    /\ pc[c] = "idle"
    /\ Access(lm' = [lm EXCEPT ![c] = mf], lm' = [lm EXCEPT ![c] = NoM])
    /\ pc' = [pc EXCEPT ![c] = "loaded"]
    /\ Took("none", c)
    /\ UNCHANGED <<sess, idle, tomb, claim, cellBy, life, wr, gh, disk, ck, out, canc, sw, gate, count>>

CDecide(c) ==                               \* one cell step: every row x create-or-resume
    /\ pc[c] = "loaded" /\ CellFor(c)
    /\ IF claim                                                             \* S1 the sweep holds the id: refused busy (amendment 114)
       THEN Same /\ Took("none", c)
       ELSE IF st \in {"uploading", "merging"}                              \* C1 a live session is returned, not replaced (E294)
       THEN Same /\ Took("create-or-resume", c)
       ELSE IF /\ lm[c].st # "absent"
               /\ lm[c].kind = "chunked"
               /\ lm[c].meta = Meta(c)                                      \* R1 the manifest is this upload's: filename, size, chunk count, user (SM:128-130)
               /\ ~tomb                                                     \* R2 the id did not end in this generation (amendments 113, 114)
               /\ (Amend113 => st = "none")                                 \* R3 a live pending entry is replaced, not restored over (amendment 113)
            THEN /\ Set(RestoreSt(lm[c].st), lm[c].rcv, "chunked", lm[c].meta)
                 /\ life' = "none" /\ idle' \in BOOLEAN                     \* LastActivity is the manifest's
                 /\ UNCHANGED <<tomb, rev, rv, op, snap, cellBy>>
                 /\ Took("create-or-resume", c)
            ELSE /\ Set("pending", {}, "chunked", Meta(c)) /\ life' = "none" /\ UNCHANGED tomb
                 /\ Order(c, "write", "pending", {}, "chunked", Meta(c))
                 /\ Took("create-or-resume", c)
    /\ Done(c)
    /\ UNCHANGED <<claim, written, chk, gh, disk, ck, out, canc, lm, sw, gate, count>>

-----------------------------------------------------------------------------
(* POST /assets/batch, one part (SV:472-566) and the end of the request
   (SV:572-640).  p carries chunk ck[p]; a single-file request carries 1. *)

Get(p) ==                                   \* one cell step: the session is looked up, guarded, and marked `uploading` (SV:526-555)
    /\ pc[p] \in {"idle", "got"} /\ op[p] = "none" /\ CellFor(p)
    /\ \E i \in (IF p \in Singles THEN {1} ELSE Chunks) :
        /\ ck' = [ck EXCEPT ![p] = i]
        /\ IF claim                                                         \* S2 the sweep holds the id: refused busy (amendment 114)
           THEN Same /\ Done(p) /\ Took("none", p)
           ELSE IF st = "none"
           THEN IF p \in Singles /\ pc[p] = "idle"                          \* G1 a chunk never creates its session (SV:527-529)
                THEN /\ Set("pending", {}, "single", Meta(p)) /\ life' = "none" /\ UNCHANGED tomb
                     /\ Order(p, "write", "pending", {}, "single", Meta(p))
                     /\ pc' = [pc EXCEPT ![p] = "got"] /\ Took("implicit-create", p)
                ELSE /\ Same
                     /\ Done(p) /\ Took(IF p \in Singles THEN "none" ELSE "chunk-staged", p)
           ELSE IF meta # Meta(p) \/ kind # KindOf(p)                       \* G2 the request names this session's upload (SV:534-537)
           THEN Same /\ Done(p) /\ Took("none", p)
           ELSE IF st = "merging"                                           \* G3 a chunk for a merging session is refused (E293)
           THEN Same /\ Done(p) /\ Took("chunk-staged", p)
           ELSE IF i \in rcv                                                \* already received: drained and skipped (SV:538-548)
           THEN Same /\ pc' = [pc EXCEPT ![p] = "fin"] /\ Took("none", p)
           ELSE /\ Set("uploading", rcv, kind, meta) /\ UNCHANGED <<life, tomb>>
                /\ Order(p, "write", "uploading", rcv, kind, meta)
                /\ pc' = [pc EXCEPT ![p] = "stage"] /\ Took("chunk-staged", p)
    /\ UNCHANGED <<claim, written, chk, gh, disk, out, canc, lm, sw, gate, count>>

Stage(p) ==                                 \* file operations: the part is staged (stage_part.go); a failure or busy ends the request
    /\ pc[p] = "stage" /\ op[p] = "none"
    /\ Access(\/ pc' = [pc EXCEPT ![p] = "rec"] /\ aged' = FALSE /\ UNCHANGED nFail
              \/ nFail < MaxFail /\ Done(p) /\ nFail' = nFail + 1 /\ UNCHANGED aged,
              Done(p) /\ UNCHANGED <<aged, nFail>>)
    /\ Took("none", p)
    /\ UNCHANGED <<sess, idle, tomb, claim, cellBy, life, wr, gh, mf, online, ck, out, canc, lm, sw, gate,
                   nCrash, nBusy, nCancel, nEnv, nCmd, nOpen>>

Record(p) ==                                \* one cell step: the chunk is recorded (SM:156-171)
    /\ pc[p] = "rec" /\ CellFor(p)
    /\ IF st \in {"pending", "uploading"} /\ meta = Meta(p) /\ kind = KindOf(p)    \* D1
       THEN /\ Set("uploading", rcv \cup {ck[p]}, kind, meta) /\ UNCHANGED <<life, tomb>>
            /\ Order(p, "write", "uploading", rcv \cup {ck[p]}, kind, meta)
            /\ pc' = [pc EXCEPT ![p] = "fin"]
       ELSE Same /\ Done(p)                                                 \* "failed to persist upload session" (SV:563-565); merging: E293
    /\ Took("chunk-staged", p)
    /\ UNCHANGED <<claim, written, chk, gh, disk, ck, out, canc, lm, sw, gate, count>>

Fin(p) ==                                   \* one cell step at the end of the request: complete or not (SV:602-616; SV:579-590)
    /\ pc[p] = "fin" /\ op[p] = "none" /\ CellFor(p)
    /\ IF st # "none" /\ meta = Meta(p) /\ kind = KindOf(p) /\ p \in Singles
       THEN IF st \in {"pending", "uploading"} /\ rcv = {1}
            THEN End(p) /\ Done(p) /\ Took("single-complete", p)            \* completeUpload is a step of `repository-staging-commit`
            ELSE Same /\ Done(p) /\ Took("none", p)
       ELSE IF /\ st # "none" /\ meta = Meta(p) /\ kind = KindOf(p)
               /\ st \in {"pending", "uploading"}                           \* F1 a merge starts once: merging x all-chunks-merge is refused
               /\ rcv = Need(kind)                                          \* F2 every chunk index is received (SM:314-317)
       THEN /\ Set("merging", rcv, kind, meta) /\ UNCHANGED <<life, tomb>>
            /\ Order(p, "write", "merging", rcv, kind, meta)
            /\ pc' = [pc EXCEPT ![p] = "merge"] /\ Took("all-chunks-merge", p)
       ELSE Same /\ Done(p) /\ Took(IF st = "merging" THEN "all-chunks-merge" ELSE "none", p)
    /\ UNCHANGED <<claim, written, chk, gh, disk, ck, out, canc, lm, sw, gate, count>>

Cancel(p) ==                                \* the request's deadline passes under the merge
    /\ pc[p] = "merge" /\ ~canc[p] /\ nCancel < MaxCancel
    /\ canc' = [canc EXCEPT ![p] = TRUE] /\ nCancel' = nCancel + 1
    /\ Took("none", p)
    /\ UNCHANGED <<sess, idle, tomb, claim, cellBy, life, wr, gh, disk, pc, ck, out, lm, sw, gate,
                   nCrash, nBusy, nFail, nEnv, nCmd, nOpen>>

Merge(p) ==                                 \* file operations, no cell: chunk_merger.go:94-157; busy is the gate's answer (INV-13)
    /\ pc[p] = "merge" /\ op[p] = "none"
    /\ Access(\/ ~canc[p] /\ out' = [out EXCEPT ![p] = "ok"] /\ UNCHANGED <<nBusy, nFail>>
              \/ ~canc[p] /\ nBusy < MaxBusy /\ out' = [out EXCEPT ![p] = "busy"] /\ nBusy' = nBusy + 1 /\ UNCHANGED nFail
              \/ ~canc[p] /\ nFail < MaxFail /\ out' = [out EXCEPT ![p] = "failed"] /\ nFail' = nFail + 1 /\ UNCHANGED nBusy
              \/ canc[p] /\ out' = [out EXCEPT ![p] = "failed"] /\ UNCHANGED <<nBusy, nFail>>,
              out' = [out EXCEPT ![p] = "busy"] /\ UNCHANGED <<nBusy, nFail>>)
    /\ pc' = [pc EXCEPT ![p] = "settle"]
    /\ Took("none", p)
    /\ UNCHANGED <<sess, idle, tomb, claim, cellBy, life, wr, gh, disk, ck, canc, lm, sw, gate,
                   nCrash, nCancel, nEnv, nCmd, nOpen>>

Settle(p) ==                                \* one cell step: merging x merge-ok, merge-busy, merge-failed (SV:619-626, SM:225-235); not on the request's deadline
    /\ pc[p] = "settle" /\ CellFor(p)
    /\ IF st # "merging"
       THEN Same /\ Took("none", p)
       ELSE IF out[p] = "busy"                                              \* B1 a busy Repository keeps the session for the retry (INV-13)
            THEN /\ Set("uploading", rcv, kind, meta) /\ UNCHANGED <<life, tomb>>
                 /\ Order(p, "write", "uploading", rcv, kind, meta)
                 /\ Took("merge-busy", p)
            ELSE End(p) /\ Took(IF out[p] = "ok" THEN "merge-ok" ELSE "merge-failed", p)
    /\ Done(p)
    /\ UNCHANGED <<claim, written, chk, gh, disk, ck, out, canc, lm, sw, gate, count>>

-----------------------------------------------------------------------------
(* GET of another session's progress (SM:306-312): one step of the same cell,
   which holds every session of the process. *)

PArrive(g) ==
    /\ pc[g] = "idle" /\ pc' = [pc EXCEPT ![g] = "wait"]
    /\ Took("none", g)
    /\ UNCHANGED <<sess, idle, tomb, claim, cellBy, life, wr, gh, disk, ck, out, canc, lm, sw, gate, count>>

PRead(g) ==
    /\ pc[g] = "wait" /\ CellFor(g) /\ Done(g)
    /\ Took("none", g)
    /\ UNCHANGED <<sess, idle, tomb, claim, cellBy, life, wr, gh, disk, ck, out, canc, lm, sw, gate, count>>

-----------------------------------------------------------------------------
(* The expiry ticker (SV:717, 726; SM:259-278) and the clock. *)

Tick ==                                     \* thirty minutes pass without a mutation
    /\ st # "none" /\ ~idle
    /\ idle' = TRUE
    /\ Took("none", "x")
    /\ UNCHANGED <<sess, tomb, claim, cellBy, life, wr, gh, disk, req, lm, sw, gate, count>>

Expire ==                                   \* one cell step: pending, uploading x expire; the directory is removed after it
    /\ op["x"] = "none" /\ CellFor("x")
    /\ st # "none"
    /\ idle                                                                 \* X2 only a session idle for the timeout (SM:268)
    /\ st # "merging"                                                       \* X1 expiry skips a session that is merging (E293)
    /\ End("x")
    /\ Took("expire", "x")
    /\ UNCHANGED <<claim, written, chk, gh, disk, req, lm, sw, gate, count>>

-----------------------------------------------------------------------------
(* The staging sweep (loop `upload-staging-sweep`, DESIGN 8.2 step 8; SV:735-750,
   SM:282-303, ST:292-323): a cell step lists the live sessions, then the
   directory is removed.  With amendment 114 the list step claims the id and
   a cell step after the removal returns it. *)

Hour ==                                     \* an hour passes; not inside one sweep pass
    /\ mf.st # "absent" /\ ~aged /\ wpc = "idle"
    /\ aged' = TRUE
    /\ Took("none", "-")
    /\ UNCHANGED <<sess, idle, tomb, claim, cellBy, life, wr, gh, mf, online, req, lm, sw, gate, count>>

Env ==                                      \* the Repository leaves `active`, or comes back
    /\ nEnv < MaxEnv
    /\ online' = ~online /\ nEnv' = nEnv + 1
    /\ Took("none", "-")
    /\ UNCHANGED <<sess, idle, tomb, claim, cellBy, life, wr, gh, mf, aged, req, lm, sw, gate,
                   nCrash, nBusy, nFail, nCancel, nCmd, nOpen>>

WList ==                                    \* one cell step: SM:286-291
    /\ Sweeps /\ wpc = "idle" /\ CellFor("w")
    /\ wkeep' = (st # "none") /\ wpc' = "listed"
    /\ claim' = (Amend114 /\ st = "none")                                   \* K1 the sweep holds an id no live session has (amendment 114)
    /\ Took("none", "-")
    /\ UNCHANGED <<sess, idle, tomb, cellBy, life, wr, gh, disk, req, lm, wgone, gate, count>>

WRemove ==                                  \* the file step: ST:313-317
    /\ wpc = "listed"
    /\ IF /\ online                                                         \* SW0 the sweep skips a Repository that is not active (SV:743-746)
          /\ ~wkeep                                                         \* SW1 a live session is not touched (SM:287-291)
          /\ aged                                                           \* SW2 only staging idle for the hour (ST:313-317)
          /\ mf.st # "absent"
       THEN Access(/\ mf' = NoM /\ aged' = FALSE /\ lag' = FALSE /\ wgone' = TRUE
                   /\ Took("staging-sweep", "-"),
                   UNCHANGED <<mf, aged, lag, wgone>> /\ Took("none", "-"))
       ELSE UNCHANGED <<mf, aged, lag, wgone>> /\ Took("none", "-")
    /\ wpc' = IF Amend114 THEN "removed" ELSE "idle"
    /\ UNCHANGED <<sess, idle, tomb, claim, cellBy, life, wr, applied, online, req, lm, wkeep, gate, count>>

WDone ==                                    \* one cell step (amendment 114): the claim is returned; a removed id counts as ended
    /\ wpc = "removed" /\ CellFor("w")
    /\ claim' = FALSE /\ tomb' = (tomb \/ wgone) /\ wgone' = FALSE /\ wpc' = "idle"
    /\ Took("none", "-")
    /\ UNCHANGED <<sess, idle, cellBy, life, wr, gh, disk, req, lm, wkeep, gate, count>>

-----------------------------------------------------------------------------
(* The Repository's access gate (DESIGN 6.6, `specs/repository-access-barrier/`):
   a storage command enters the barrier, drains, works, leaves; a media stream
   holds a handle as long as its client likes. *)

SEnter ==                                   \* one cell.Do of the gate: enter-barrier
    /\ nCmd < MaxCmd /\ spc = "idle"
    /\ bar' = TRUE /\ spc' = "drain"
    /\ Took("none", "s")
    /\ UNCHANGED <<sess, idle, tomb, claim, cellBy, life, wr, gh, disk, req, lm, sw, hold, count>>

SDrain ==                                   \* the drain's wait returns: no handle is open
    /\ spc = "drain" /\ ~hold
    /\ spc' = "work"
    /\ Took("none", "s")
    /\ UNCHANGED <<sess, idle, tomb, claim, cellBy, life, wr, gh, disk, req, lm, sw, bar, hold, count>>

SLeave ==                                   \* the command's work is done, or its drain gave up at `BarrierDrain`: leave-barrier
    /\ \/ spc = "work"
       \/ spc = "drain" /\ Deadlines
    /\ bar' = FALSE /\ spc' = "idle" /\ nCmd' = nCmd + 1
    /\ Took("none", "s")
    /\ UNCHANGED <<sess, idle, tomb, claim, cellBy, life, wr, gh, disk, req, lm, sw, hold,
                   nCrash, nBusy, nFail, nCancel, nEnv, nOpen>>

TOpen ==                                    \* a media stream is admitted (WithStream)
    /\ nOpen < MaxOpen /\ ~hold
    /\ Access(hold' = TRUE, UNCHANGED hold) /\ nOpen' = nOpen + 1
    /\ Took("none", "t")
    /\ UNCHANGED <<sess, idle, tomb, claim, cellBy, life, wr, gh, disk, req, lm, sw, bar, spc,
                   nCrash, nBusy, nFail, nCancel, nEnv, nCmd>>

TClose ==
    /\ hold /\ hold' = FALSE
    /\ Took("none", "t")
    /\ UNCHANGED <<sess, idle, tomb, claim, cellBy, life, wr, gh, disk, req, lm, sw, bar, spc, count>>

-----------------------------------------------------------------------------
Crash ==                                    \* the process dies: the map, the writer, the gate and every request are gone; the disk stays
    /\ nCrash < MaxCrash /\ nCrash' = nCrash + 1
    /\ Set("none", {}, "-", "-") /\ idle' = FALSE
    /\ tomb' = FALSE /\ claim' = FALSE /\ cellBy' = "none"
    /\ life' = IF st = "none" /\ life = "ended" /\ mf.st = "absent" /\ Quiet THEN "ended" ELSE "none"
    /\ rev' = 0 /\ written' = 0
    /\ op' = [p \in Actors |-> "none"] /\ snap' = [p \in Actors |-> NoM]
    /\ rv' = [p \in Actors |-> 0] /\ chk' = [p \in Actors |-> FALSE]
    /\ applied' = 0 /\ lag' = FALSE
    /\ pc' = [p \in Reqs |-> IF pc[p] = "idle" THEN "idle" ELSE "done"]
    /\ out' = [p \in Parts |-> "-"] /\ canc' = [p \in Parts |-> FALSE]
    /\ lm' = [c \in Creators |-> NoM]
    /\ wpc' = "idle" /\ wkeep' = FALSE /\ wgone' = FALSE
    /\ bar' = FALSE /\ spc' = "idle" /\ hold' = FALSE
    /\ Took("crash-restart", "-")
    /\ UNCHANGED <<disk, ck, nBusy, nFail, nCancel, nEnv, nCmd, nOpen>>

Next ==
    \/ \E c \in Creators : CLoad(c) \/ CDecide(c)
    \/ \E p \in Parts : Get(p) \/ Stage(p) \/ Record(p) \/ Fin(p) \/ Cancel(p) \/ Merge(p) \/ Settle(p)
    \/ \E g \in Probes : PArrive(g) \/ PRead(g)
    \/ \E p \in Actors : MStep(p)
    \/ Tick \/ Expire \/ Hour \/ Env \/ WList \/ WRemove \/ WDone
    \/ SEnter \/ SDrain \/ SLeave \/ TOpen \/ TClose
    \/ Crash

Spec == Init /\ [][Next]_vars

Fair ==                                     \* a request that has arrived goes on; the clock, the ticker, the sweep and the storage command go on; a stream does not
    /\ \A c \in Creators : WF_vars(CDecide(c))
    /\ \A p \in Parts : WF_vars(Get(p) /\ pc[p] = "got") /\ WF_vars(Stage(p)) /\ WF_vars(Record(p))
                        /\ WF_vars(Fin(p)) /\ WF_vars(Merge(p)) /\ WF_vars(Settle(p))
    /\ \A g \in Probes : WF_vars(PRead(g))
    /\ \A p \in Actors : WF_vars(MStep(p))
    /\ WF_vars(Tick) /\ WF_vars(Expire)
    /\ WF_vars(WRemove) /\ WF_vars(WDone)
    /\ WF_vars(SDrain) /\ WF_vars(SLeave)

LiveSpec == Spec /\ Fair

-----------------------------------------------------------------------------
(* The table of migration/design/machines/upload-session.md, cell by cell.
   An empty set is a cell that only refuses. *)

TS(s, l) == IF s = "none" THEN (IF l = "ended" THEN "ended" ELSE "no session") ELSE s
Gone == {"no session", "ended"}
Open == {"pending", "uploading"}

Table(s, e) ==
    CASE e = "create-or-resume" -> IF s = "no session" THEN {"pending", "uploading"}
                                   ELSE IF s = "ended" THEN {"pending"} ELSE {s}
      [] e = "implicit-create"  -> IF s \in Gone THEN {"pending"} ELSE {}
      [] e = "chunk-staged"     -> IF s \in Open THEN {"uploading"} ELSE {}
      [] e = "all-chunks-merge" -> IF s \in Open THEN {"merging"} ELSE {}
      [] e = "merge-ok"         -> IF s = "merging" THEN {"ended"} ELSE {}
      [] e = "merge-busy"       -> IF s = "merging" THEN {"uploading"} ELSE {}
      [] e = "merge-failed"     -> IF s = "merging" THEN {"ended"} ELSE {}
      [] e = "single-complete"  -> IF s \in Open THEN {"ended"} ELSE {}
      [] e = "expire"           -> IF s \in Open THEN {"ended"} ELSE {s}
      [] e = "crash-restart"    -> IF s = "ended" THEN {"ended", "no session"} ELSE {"no session"}
      [] e = "staging-sweep"    -> {s}
      [] OTHER                  -> {}

MRec == [st : {"absent", "pending", "uploading", "merging"}, rcv : SUBSET Chunks,
         kind : {"-", "single", "chunked"}, meta : {"-", "m1", "m2"}]

TypeOK ==
    /\ st \in {"none", "pending", "uploading", "merging"} /\ rcv \subseteq Chunks
    /\ kind \in {"-", "single", "chunked"} /\ meta \in {"-", "m1", "m2"}
    /\ idle \in BOOLEAN /\ tomb \in BOOLEAN /\ claim \in BOOLEAN /\ cellBy \in Actors \cup {"none"}
    /\ life \in {"none", "ended"}
    /\ rev \in Nat /\ written \in Nat
    /\ op \in [Actors -> {"none", "write", "remove"}] /\ snap \in [Actors -> MRec]
    /\ rv \in [Actors -> Nat] /\ chk \in [Actors -> BOOLEAN]
    /\ applied \in Nat /\ lag \in BOOLEAN
    /\ mf \in MRec /\ aged \in BOOLEAN /\ online \in BOOLEAN
    /\ pc \in [Reqs -> {"idle", "loaded", "got", "stage", "rec", "fin", "merge", "settle", "wait", "done"}]
    /\ ck \in [Parts -> Chunks] /\ out \in [Parts -> {"-", "ok", "busy", "failed"}] /\ canc \in [Parts -> BOOLEAN]
    /\ lm \in [Creators -> MRec]
    /\ wpc \in {"idle", "listed", "removed"} /\ wkeep \in BOOLEAN /\ wgone \in BOOLEAN
    /\ bar \in BOOLEAN /\ spc \in {"idle", "drain", "work"} /\ hold \in BOOLEAN

\* The entry is a session or nothing.
Shape == (st = "none") <=> (kind = "-")
\* When no manifest operation is in flight and none was refused busy since the last one applied, the manifest is
\* the session's: there for a live session, with at least its chunks, and gone once the session ended.
ManifestFollows ==
    (Quiet /\ ~lag) => /\ (st # "none" => (mf.st # "absent" /\ rcv \subseteq mf.rcv /\ mf.meta = meta))
                       /\ ((st = "none" /\ life = "ended") => mf.st = "absent")
\* One merge of a session at a time, and the session reads `merging` under it.
Mergers == {p \in Batches : pc[p] \in {"merge", "settle"}}
OneMerger == Cardinality(Mergers) <= 1
MergeUndisturbed == Mergers # {} => st = "merging"
\* DESIGN 6.4, 6.6: the cell is a leaf; nobody holds it across a file operation or a wait.
CellIsLeaf == cellBy = "none"

Conformance ==
    [][IF ev' = "none" THEN sess' = sess /\ TS(st', life') = TS(st, life)
       ELSE \/ sess' = sess /\ TS(st', life') = TS(st, life)
            \/ TS(st', life') \in Table(TS(st, life), ev')]_vars
\* A chunk never creates its session (SV:526-529).
ChunkNeedsSession == [][(who' \in Batches /\ st = "none") => st' = "none"]_vars
\* The batch metadata guard (SV:534-537).
BatchMatches ==
    [][(who' \in Parts /\ st # "none" /\ sess' # sess) => (meta = Meta(who') /\ kind = KindOf(who'))]_vars
\* The manifest restore guard (SM:126-130): what a create leaves, when it did not find a live session, is its own upload.
RestoreMatches ==
    [][(ev' = "create-or-resume" /\ st \notin {"uploading", "merging"}) => meta' = Meta(who')]_vars
\* Completeness (SM:314-317).
MergeOnlyComplete == [][(ev' = "all-chunks-merge" /\ st' # st) => rcv = Need(kind)]_vars
\* INV-13: a merge the Repository refused as busy leaves the session `uploading` with what it received.
BusyKeeps ==
    [][\A p \in Batches : (pc[p] = "settle" /\ pc'[p] = "done" /\ who' = p /\ out[p] = "busy" /\ st = "merging")
                             => (st' = "uploading" /\ rcv' = rcv)]_vars
\* The expiry's timeout (SM:268).
ExpireOnlyIdle == [][(ev' = "expire" /\ st' # st) => idle]_vars
\* The added columns: the sweep touches no live session, no Repository that is not active, no staging younger than the hour.
SweepSpares == [][ev' = "staging-sweep" => (st = "none" /\ online /\ aged)]_vars
\* SM:60-64: "a late write never resurrects or rolls back a manifest": the writer applies revisions in increasing order.
ManifestMonotone == [][ev' # "crash-restart" => applied' >= applied]_vars

\* A merge ends (the shape of I-1: `merging` has no exit but its own request's settle).
MergingEnds == (st = "merging") ~> (st # "merging")
\* A session leaves the map.
SessionLeaves == (st # "none") ~> (st = "none")
\* I-4: every request that has arrived ends; none waits for ever behind the session cell.
RequestsEnd == \A p \in Reqs : (pc[p] \notin {"idle", "done"}) ~> (pc[p] = "done")
=============================================================================
