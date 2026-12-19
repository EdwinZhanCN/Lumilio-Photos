------------------------- MODULE UploadChunk -------------------------
(***************************************************************************)
(* Machine `upload-chunk` (migration/design/machines/upload-chunk.md): the *)
(* chunks of one chunked upload session, kept in `ops.Sessions` (one       *)
(* cell.Cell, DESIGN 6.4), their files `work/uploads/<session>/chunk-<n>`  *)
(* (contract/repository-format.md 4.3, 5), and the merge that copies them  *)
(* into a staging file of a fresh session (DESIGN 6.7, row "upload chunk   *)
(* merge"), beside the storage command whose barrier excludes handles      *)
(* (DESIGN 6.6, resource 3) and the catalog writer (resource 7).           *)
(*                                                                         *)
(* In scope for I-4 cycle A (migration/MODEL-SCOPE.md): "the upload merge  *)
(* holds Lr(R) and opens a chunk through the staging open".                *)
(*                                                                         *)
(* One action is one atomic step of the implementation:                    *)
(*   - one `cell.Do` on ops.Sessions (Start, Abort, Record, Register,      *)
(*     Begin, MMark, Settle, MClean, Expire, Resume);                      *)
(*   - one `repofs` call, which admits a handle through the barrier and,   *)
(*     for a whole-operation function, releases it before it returns       *)
(*     (Create, Append, Drop, MDest, MChunk, MCopy, MClose, MDrop,         *)
(*     MRemove, ExpRm);                                                    *)
(*   - the return of one wait: drain done, a submission taken by the       *)
(*     writer, a transaction committed, or its deadline;                   *)
(*   - one crash.                                                          *)
(*                                                                         *)
(* SV: = legacy server/internal/ingest/upload/service.go,                  *)
(* CM: = legacy server/internal/ingest/upload/chunk_merger.go,              *)
(* SM: = legacy server/internal/ingest/upload/session_manager.go,          *)
(* SP: = legacy server/internal/ingest/upload/stage_part.go,               *)
(* ST: = legacy server/internal/storage/staging_manager.go.                *)
(*                                                                         *)
(* Lines marked G<n> are the guards the mutants drop, one each             *)
(* (mutants/generate.py).  `hwait` and HWake are the old server's queued   *)
(* open (I-4 A); no reachable state of the model uses them.                *)
(***************************************************************************)
EXTENDS Naturals, FiniteSets

CONSTANTS
    NChunks,    \* chunks of the upload: indexes 0..NChunks-1
    NParts,     \* part requests 1..NParts; request p carries chunk (p-1) % NChunks
    NCmds,      \* storage commands on the Repository (each enters the barrier once)
    Timeouts,   \* TRUE: the drain and the writer waits may end at their deadline
    MaxCrash,   \* crashes
    MaxFail,    \* merges whose copy fails (I/O error, size mismatch)
    MaxExpire,  \* expiries of the idle session
    Amend116,   \* TRUE: a receive claims its index in the cell and replaces an unrecorded chunk file (amendment 116)
    Amend117    \* TRUE: register and all-chunks-merge are one cell step (amendment 117)

ASSUME NChunks \in Nat \ {0} /\ NParts \in Nat /\ NCmds \in Nat
ASSUME Timeouts \in BOOLEAN /\ Amend116 \in BOOLEAN /\ Amend117 \in BOOLEAN

Chunks == 0..(NChunks - 1)
Last   == NChunks - 1
Parts  == 1..NParts
Cmds   == (NParts + 1)..(NParts + NCmds)
Procs  == Parts \cup Cmds
Idx(p) == (p - 1) % NChunks

VARIABLES
    sst,        \* the session in the cell: "uploading", "merging", "ended", "none" (not in the map after a crash; the manifest is on disk)
    cs,         \* per chunk, the table's state ("staged" is staged-recorded, "registered" is registered-for-merge)
    cf,         \* disk: the file chunk-<n>: "none", "partial", "full"
    claim,      \* memory, amendment 116 only: the request receiving the index (0: none)
    pc,         \* each request and command
    k,          \* the merge: the chunk it is at
    hd,         \* the handles a request holds (only a merge holds one across steps)
    cause,      \* the merge: why it stops ("none", "busy", "fail", "incomplete")
    maint,      \* the barrier: commands that entered it and have not left
    wq, wrun,   \* the writer: submissions queued, the one whose transaction runs (0: none)
    xpc,        \* the expiry ticker: "idle", "rm" (its directory removal is still to do)
    evc,        \* ghost: per chunk, the table event the last step took ("none": none)
    faulted,    \* ghost: a merge's copy failed
    quar,       \* ghost: a merge-failed settled the session (quarantine)
    nCrash, nFail, nExp

vars == <<sst, cs, cf, claim, pc, k, hd, cause, maint, wq, wrun, xpc, evc, faulted, quar, nCrash, nFail, nExp>>

States  == {"absent", "staged", "registered", "merged", "removed"}
Events  == {"receive", "receive-duplicate", "register", "merge", "merge-ok-cleanup",
            "merge-failed", "merge-busy", "expiry", "crash"}
PartPcs == {"idle", "create", "append", "drop", "abort", "record", "register", "begin",
            "mdest", "mchunk", "hwait", "mcopy", "mmark", "mclose", "mdrop", "settle",
            "msubmit", "mwait", "mclean", "mremove"}
CmdPcs  == {"cidle", "drain", "csubmit", "cwait", "leave", "cdone"}
MergePcs == {"mdest", "mchunk", "hwait", "mcopy", "mmark", "mclose", "mdrop", "settle",
             "msubmit", "mwait", "mclean"}

(***************************************************************************)
(* The state table, cell by cell.  Cell(s, e) is the set of states the     *)
(* cell allows; a refusal leaves the state.  NA(s, e): the cell is         *)
(* `refused(not-applicable)` ("default: refuse"); Conformance asks that no *)
(* step takes one.                                                         *)
(***************************************************************************)
Cell(s, e) ==
    CASE e = "crash" -> IF s \in {"registered", "merged"} THEN {"staged"} ELSE {s}
      [] s = "absent" -> IF e = "receive" THEN {"staged"} ELSE {s}
      [] s = "staged" ->
            CASE e = "register" -> {"registered"}
              [] e \in {"merge-failed", "expiry"} -> {"removed"}
              [] OTHER -> {s}
      [] s = "registered" ->
            CASE e = "merge" -> {"merged"}
              [] e \in {"merge-ok-cleanup", "merge-failed", "expiry"} -> {"removed"}
              [] OTHER -> {s}
      [] s = "merged" ->
            CASE e = "merge-busy" -> {"registered"}
              [] e \in {"merge-ok-cleanup", "merge-failed", "expiry"} -> {"removed"}
              [] OTHER -> {s}
      [] OTHER -> {s}

NA(s, e) ==
    \/ s = "absent" /\ e \in {"receive-duplicate", "register", "merge-ok-cleanup",
                              "merge-failed", "merge-busy", "expiry"}
    \/ s = "staged" /\ e = "merge-ok-cleanup"
    \/ s = "registered" /\ e = "receive"
    \/ s = "merged" /\ e \in {"receive", "receive-duplicate", "register", "merge"}
    \/ s = "removed" /\ e # "crash"

NoEv == [i \in Chunks |-> "none"]
Ev1(i, e) == [j \in Chunks |-> IF j = i THEN e ELSE "none"]
Listed(i) == cs[i] \notin {"absent", "removed"}          \* in the session's chunk list
EvListed(e) == [i \in Chunks |-> IF Listed(i) THEN e ELSE "none"]

RECURSIVE SumOver(_, _)
SumOver(f, S) == IF S = {} THEN 0
                 ELSE LET x == CHOOSE y \in S : TRUE IN f[x] + SumOver(f, S \ {x})
Inflight == SumOver(hd, Parts)                          \* the open handles on the Repository

QueueOpen == FALSE                                      \* G2 admission never waits (DESIGN 6.6; I-4 A)
BatchEnd == IF Amend117 THEN "begin" ELSE "register"
FailTo   == IF Amend116 THEN "abort" ELSE "idle"

Init ==
    /\ sst = "uploading"
    /\ cs = [i \in Chunks |-> "absent"]
    /\ cf = [i \in Chunks |-> "none"]
    /\ claim = [i \in Chunks |-> 0]
    /\ pc = [p \in Procs |-> IF p \in Parts THEN "idle" ELSE "cidle"]
    /\ k = [p \in Parts |-> 0]
    /\ hd = [p \in Parts |-> 0]
    /\ cause = [p \in Parts |-> "none"]
    /\ maint = 0 /\ wq = {} /\ wrun = 0 /\ xpc = "idle"
    /\ evc = NoEv /\ faulted = FALSE /\ quar = FALSE
    /\ nCrash = 0 /\ nFail = 0 /\ nExp = 0

(***************************************************************************)
(* A part request: SV:526-566, SP:18-45, SM:156-171.                       *)
(***************************************************************************)
\* cell.Do: the session is looked up, marked uploading; the index is looked
\* up (SV:538-548).  Received: drained, to the batch end.  Not received: the
\* request goes on to stage it.  The client sends again after any failure.
Start(p) ==
    /\ p \in Parts /\ pc[p] = "idle" /\ sst = "uploading"
    /\ LET i == Idx(p) IN
       IF cs[i] # "absent"
       THEN /\ pc' = [pc EXCEPT ![p] = BatchEnd]
            /\ evc' = Ev1(i, "receive-duplicate")
            /\ UNCHANGED claim
       ELSE /\ (Amend116 => claim[i] = 0)                              \* G8 one receive of an index at a time (amendment 116)
            /\ claim' = IF Amend116 THEN [claim EXCEPT ![i] = p] ELSE claim
            /\ pc' = [pc EXCEPT ![p] = "create"]
            /\ evc' = NoEv
    /\ UNCHANGED <<sst, cs, cf, k, hd, cause, maint, wq, wrun, xpc, faulted, quar, nCrash, nFail, nExp>>

\* repofs: CreateSessionChunk, O_CREATE|O_EXCL (ST:86-122; contract 3.6:
\* "Uploads are staged O_CREATE|O_EXCL").  Busy under a barrier.  With
\* amendment 116 an unrecorded file at the name is replaced.
Create(p) ==
    /\ pc[p] = "create"
    /\ LET i == Idx(p) IN
       IF maint > 0 \/ (~Amend116 /\ cf[i] # "none")
       THEN pc' = [pc EXCEPT ![p] = FailTo] /\ UNCHANGED cf
       ELSE /\ cf' = [cf EXCEPT ![i] = "partial"]
            /\ pc' = [pc EXCEPT ![p] = "append"]                       \* G11 recorded only after the last append
    /\ evc' = NoEv
    /\ UNCHANGED <<sst, cs, claim, k, hd, cause, maint, wq, wrun, xpc, faulted, quar, nCrash, nFail, nExp>>

\* repofs: the StagingWriter's appends and sync, each inside one short handle
\* (sourcing/staging_writer.go:91-105); busy under a barrier.  One step: the
\* last append.  A file an expiry removed meanwhile fails the append.
Append(p) ==
    /\ pc[p] = "append"
    /\ LET i == Idx(p) IN
       IF maint > 0 \/ cf[i] = "none"
       THEN pc' = [pc EXCEPT ![p] = "drop"] /\ UNCHANGED cf
       ELSE /\ cf' = [cf EXCEPT ![i] = "full"]
            /\ pc' = [pc EXCEPT ![p] = "record"]
    /\ evc' = NoEv
    /\ UNCHANGED <<sst, cs, claim, k, hd, cause, maint, wq, wrun, xpc, faulted, quar, nCrash, nFail, nExp>>

\* repofs: removePart (SP:47-52), a new admission: refused under a barrier,
\* and the partial file stays.
Drop(p) ==
    /\ pc[p] = "drop"
    /\ LET i == Idx(p) IN
       cf' = IF maint > 0 THEN cf ELSE [cf EXCEPT ![i] = "none"]
    /\ pc' = [pc EXCEPT ![p] = FailTo]
    /\ evc' = NoEv
    /\ UNCHANGED <<sst, cs, claim, k, hd, cause, maint, wq, wrun, xpc, faulted, quar, nCrash, nFail, nExp>>

\* cell.Do, amendment 116 only: a failed receive gives its claim back.
Abort(p) ==
    /\ pc[p] = "abort"
    /\ claim' = [claim EXCEPT ![Idx(p)] = 0]
    /\ pc' = [pc EXCEPT ![p] = "idle"]
    /\ evc' = NoEv
    /\ UNCHANGED <<sst, cs, cf, k, hd, cause, maint, wq, wrun, xpc, faulted, quar, nCrash, nFail, nExp>>

\* cell.Do: UpdateSessionChunk (SM:156-171) with the manifest it orders
\* (README, reading 2).  A session that ended or is merging refuses it
\* (upload-session: merging x chunk-staged, (ended) x chunk-staged).
Record(p) ==
    /\ pc[p] = "record"
    /\ LET i == Idx(p) IN
       IF sst = "uploading"
       THEN /\ cs' = [cs EXCEPT ![i] = IF @ = "absent" THEN "staged" ELSE @]
            /\ evc' = Ev1(i, "receive")
            /\ pc' = [pc EXCEPT ![p] = BatchEnd]
       ELSE /\ pc' = [pc EXCEPT ![p] = "idle"]
            /\ evc' = NoEv /\ UNCHANGED cs
    /\ claim' = IF Amend116 THEN [claim EXCEPT ![Idx(p)] = 0] ELSE claim
    /\ UNCHANGED <<sst, cf, k, hd, cause, maint, wq, wrun, xpc, faulted, quar, nCrash, nFail, nExp>>

\* cell.Do, the design as written (Amend117 = FALSE): AddChunks at the batch
\* end (SV:600) of what is recorded now.
Register(p) ==
    /\ pc[p] = "register"
    /\ IF sst = "uploading"
       THEN /\ cs' = [i \in Chunks |-> IF cs[i] = "staged" THEN "registered" ELSE cs[i]]
            /\ evc' = EvListed("register")
            /\ pc' = [pc EXCEPT ![p] = "begin"]
       ELSE /\ pc' = [pc EXCEPT ![p] = "idle"]
            /\ evc' = NoEv /\ UNCHANGED cs
    /\ UNCHANGED <<sst, cf, claim, k, hd, cause, maint, wq, wrun, xpc, faulted, quar, nCrash, nFail, nExp>>

\* cell.Do: all-chunks-merge of upload-session (uploading -> merging) and the
\* merge's guard (CM:94-103).
\*  As written: the session merges when every index is received (SV:602,616);
\*  the merge then refuses a chunk that is not registered (CM:96-98) and the
\*  session settles as a failed merge (SM:229-233).
\*  Amendment 117: every recorded chunk is registered in the same step, and the
\*  session merges only when every chunk is registered.
AllRegistered(c) == \A i \in Chunks : c[i] = "registered"

Begin(p) ==
    /\ pc[p] = "begin"
    /\ IF Amend117
       THEN IF sst = "uploading"                                        \* G4 one merge per session (E293: merging x all-chunks-merge refused)
            THEN LET c1 == [i \in Chunks |-> IF cs[i] = "staged" THEN "registered" ELSE cs[i]] IN
                 /\ cs' = c1
                 /\ evc' = EvListed("register")
                 /\ IF AllRegistered(c1)                                \* G5 the merge needs every chunk
                    THEN /\ sst' = "merging"
                         /\ pc' = [pc EXCEPT ![p] = "mdest"]
                         /\ k' = [k EXCEPT ![p] = 0]
                    ELSE /\ pc' = [pc EXCEPT ![p] = "idle"]
                         /\ UNCHANGED <<sst, k>>
                 /\ UNCHANGED cause
            ELSE /\ pc' = [pc EXCEPT ![p] = "idle"]
                 /\ evc' = NoEv
                 /\ UNCHANGED <<sst, cs, k, cause>>
       ELSE IF sst = "uploading" /\ \A i \in Chunks : cs[i] \in {"staged", "registered"}
            THEN /\ sst' = "merging"
                 /\ k' = [k EXCEPT ![p] = 0]
                 /\ IF AllRegistered(cs)
                    THEN /\ pc' = [pc EXCEPT ![p] = "mdest"]
                         /\ evc' = NoEv /\ UNCHANGED cause
                    ELSE /\ pc' = [pc EXCEPT ![p] = "settle"]
                         /\ cause' = [cause EXCEPT ![p] = "incomplete"]
                         /\ evc' = [i \in Chunks |-> IF cs[i] = "staged" THEN "merge" ELSE "none"]
                 /\ UNCHANGED cs
            ELSE /\ pc' = [pc EXCEPT ![p] = "idle"]
                 /\ evc' = NoEv
                 /\ UNCHANGED <<sst, cs, k, cause>>
    /\ UNCHANGED <<cf, claim, hd, maint, wq, wrun, xpc, faulted, quar, nCrash, nFail, nExp>>

(***************************************************************************)
(* The merge: CM:94-157, SV:616-627, SM:220-235.  The destination is       *)
(* created in a fresh session (ST:64-66) and held; each chunk is a second  *)
(* handle under it (DESIGN 6.6; specs/repository-access-barrier: "a second *)
(* one under the first is allowed").                                       *)
(***************************************************************************)
MDest(p) ==
    /\ pc[p] = "mdest"
    /\ IF maint > 0                                                     \* G1 no handle under a barrier
       THEN /\ pc' = [pc EXCEPT ![p] = "settle"]
            /\ cause' = [cause EXCEPT ![p] = "busy"]
            /\ UNCHANGED hd
       ELSE /\ hd' = [hd EXCEPT ![p] = 1]
            /\ pc' = [pc EXCEPT ![p] = "mchunk"]
            /\ UNCHANGED cause
    /\ evc' = NoEv
    /\ UNCHANGED <<sst, cs, cf, claim, k, maint, wq, wrun, xpc, faulted, quar, nCrash, nFail, nExp>>

\* The chunk's open: admitted at once, or refused busy at once (G2).
MChunk(p) ==
    /\ pc[p] = "mchunk"
    /\ IF maint = 0                                                     \* (README, reading 5)
       THEN /\ hd' = [hd EXCEPT ![p] = 2]
            /\ pc' = [pc EXCEPT ![p] = "mcopy"]
            /\ UNCHANGED cause
       ELSE IF QueueOpen
       THEN /\ pc' = [pc EXCEPT ![p] = "hwait"]
            /\ UNCHANGED <<hd, cause>>
       ELSE /\ pc' = [pc EXCEPT ![p] = "mdrop"]
            /\ cause' = [cause EXCEPT ![p] = "busy"]
            /\ UNCHANGED hd
    /\ evc' = NoEv
    /\ UNCHANGED <<sst, cs, cf, claim, k, maint, wq, wrun, xpc, faulted, quar, nCrash, nFail, nExp>>

\* Old server only (I-4 A): a queued open is served when the barrier has left.
HWake(p) ==
    /\ pc[p] = "hwait" /\ maint = 0
    /\ hd' = [hd EXCEPT ![p] = 2]
    /\ pc' = [pc EXCEPT ![p] = "mcopy"]
    /\ evc' = NoEv
    /\ UNCHANGED <<sst, cs, cf, claim, k, cause, maint, wq, wrun, xpc, faulted, quar, nCrash, nFail, nExp>>

\* io.CopyBuffer and the chunk's Close (CM:126-137): the chunk's handle is
\* released.  The copy fails on a fault, or when the file is not the whole
\* chunk (size mismatch, CM:134-135).
MCopy(p) ==
    /\ pc[p] = "mcopy"
    /\ hd' = [hd EXCEPT ![p] = 1]
    /\ \/ /\ cf[k[p]] = "full"
          /\ pc' = [pc EXCEPT ![p] = "mmark"]
          /\ UNCHANGED <<cause, faulted, nFail>>
       \/ /\ cf[k[p]] = "full" /\ nFail < MaxFail
          /\ pc' = [pc EXCEPT ![p] = "mdrop"]
          /\ cause' = [cause EXCEPT ![p] = "fail"]
          /\ faulted' = TRUE /\ nFail' = nFail + 1
       \/ /\ cf[k[p]] # "full"
          /\ pc' = [pc EXCEPT ![p] = "mdrop"]
          /\ cause' = [cause EXCEPT ![p] = "fail"]
          /\ UNCHANGED <<faulted, nFail>>
    /\ evc' = NoEv
    /\ UNCHANGED <<sst, cs, cf, claim, k, maint, wq, wrun, xpc, quar, nCrash, nExp>>

\* cell.Do: the chunk is in the merged file (the table's `merged`).  A cell
\* under a handle is in order (6 < 8).
MMark(p) ==
    /\ pc[p] = "mmark"
    /\ LET i == k[p] IN
       /\ cs' = [cs EXCEPT ![i] = IF @ = "registered" THEN "merged" ELSE @]
       /\ evc' = Ev1(i, "merge")
       /\ IF i = Last                                                   \* G6 the chunks are copied in index order, each once
          THEN pc' = [pc EXCEPT ![p] = "mclose"] /\ UNCHANGED k
          ELSE pc' = [pc EXCEPT ![p] = "mchunk"] /\ k' = [k EXCEPT ![p] = i + 1]
    /\ UNCHANGED <<sst, cf, claim, hd, cause, maint, wq, wrun, xpc, faulted, quar, nCrash, nFail, nExp>>

\* Sync, Stat, Close of the destination (CM:140-152): its handle is released.
MClose(p) ==
    /\ pc[p] = "mclose"
    /\ hd' = [hd EXCEPT ![p] = 0]                                       \* G3 the handle is released before the writer is called
    /\ pc' = [pc EXCEPT ![p] = "msubmit"]
    /\ evc' = NoEv
    /\ UNCHANGED <<sst, cs, cf, claim, k, cause, maint, wq, wrun, xpc, faulted, quar, nCrash, nFail, nExp>>

\* The deferred cleanup of MergeChunks (CM:109-117): the destination is
\* closed; its removal is a new admission (refused under a barrier: the
\* fresh session is left to the staging sweep; not modelled).
MDrop(p) ==
    /\ pc[p] = "mdrop"
    /\ hd' = [hd EXCEPT ![p] = 0]
    /\ pc' = [pc EXCEPT ![p] = "settle"]
    /\ evc' = NoEv
    /\ UNCHANGED <<sst, cs, cf, claim, k, cause, maint, wq, wrun, xpc, faulted, quar, nCrash, nFail, nExp>>

\* cell.Do: SettleFailedMerge (SM:220-235).  Busy: the session is kept for
\* the retry (INV-13; the cell merged x merge-busy, E290).  Otherwise the
\* session is quarantined and ended; the quarantine's move goes with the step
\* (README, reading 3), refused under a barrier.
Settle(p) ==
    /\ pc[p] = "settle"
    /\ IF cause[p] = "busy"                                            \* G7 a busy Repository keeps the session (INV-13)
       THEN /\ sst' = "uploading"
            /\ cs' = [i \in Chunks |-> IF cs[i] = "merged" THEN "registered" ELSE cs[i]]   \* G9 merged x merge-busy -> registered (E290)
            /\ evc' = EvListed("merge-busy")
            /\ UNCHANGED <<cf, quar>>
       ELSE /\ sst' = "ended"
            /\ cs' = [i \in Chunks |-> IF Listed(i) THEN "removed" ELSE cs[i]]
            /\ evc' = EvListed("merge-failed")
            /\ cf' = IF maint > 0 THEN cf ELSE [i \in Chunks |-> "none"]
            /\ quar' = TRUE
    /\ pc' = [pc EXCEPT ![p] = "idle"]
    /\ cause' = [cause EXCEPT ![p] = "none"]
    /\ UNCHANGED <<claim, k, hd, maint, wq, wrun, xpc, faulted, nCrash, nFail, nExp>>

\* completeUpload (SV:624): the staging commit and the receipt, one transaction.
MSubmit(p) ==
    /\ pc[p] = "msubmit"
    /\ wq' = wq \cup {p}
    /\ pc' = [pc EXCEPT ![p] = "mwait"]
    /\ evc' = NoEv
    /\ UNCHANGED <<sst, cs, cf, claim, k, hd, cause, maint, wrun, xpc, faulted, quar, nCrash, nFail, nExp>>

MCommit(p) ==
    /\ pc[p] = "mwait" /\ wrun = p
    /\ wrun' = 0
    /\ pc' = [pc EXCEPT ![p] = "mclean"]
    /\ evc' = NoEv
    /\ UNCHANGED <<sst, cs, cf, claim, k, hd, cause, maint, wq, xpc, faulted, quar, nCrash, nFail, nExp>>

\* Budget WriteForeground: the submission is withdrawn; the old code cleans
\* up and ends the session all the same (SV:625-631).
MTimeout(p) ==
    /\ Timeouts /\ pc[p] = "mwait" /\ p \in wq
    /\ wq' = wq \ {p}
    /\ pc' = [pc EXCEPT ![p] = "mclean"]
    /\ evc' = NoEv
    /\ UNCHANGED <<sst, cs, cf, claim, k, hd, cause, maint, wrun, xpc, faulted, quar, nCrash, nFail, nExp>>

\* cell.Do: CleanupChunks' map step and EndSession (SV:625-626; CM:159-163).
MClean(p) ==
    /\ pc[p] = "mclean"
    /\ cs' = [i \in Chunks |-> IF Listed(i) THEN "removed" ELSE cs[i]]
    /\ evc' = EvListed("merge-ok-cleanup")
    /\ sst' = "ended"
    /\ pc' = [pc EXCEPT ![p] = "mremove"]
    /\ UNCHANGED <<cf, claim, k, hd, cause, maint, wq, wrun, xpc, faulted, quar, nCrash, nFail, nExp>>

\* repofs: the chunk files are removed (CM:164-168); refused under a barrier
\* (the old code ignores the error; the staging sweep has them later).
MRemove(p) ==
    /\ pc[p] = "mremove"
    /\ cf' = IF maint > 0 THEN cf ELSE [i \in Chunks |-> "none"]
    /\ pc' = [pc EXCEPT ![p] = "idle"]
    /\ evc' = NoEv
    /\ UNCHANGED <<sst, cs, claim, k, hd, cause, maint, wq, wrun, xpc, faulted, quar, nCrash, nFail, nExp>>

(***************************************************************************)
(* A storage command on the Repository: barrier (3), then writer (7).      *)
(* Its lease (2) is taken before and returned after; with one command it   *)
(* changes nothing here (specs/repository-lifecycle-lease/).               *)
(***************************************************************************)
CStart(c) ==
    /\ c \in Cmds /\ pc[c] = "cidle"
    /\ maint' = maint + 1
    /\ pc' = [pc EXCEPT ![c] = "drain"]
    /\ evc' = NoEv
    /\ UNCHANGED <<sst, cs, cf, claim, k, hd, cause, wq, wrun, xpc, faulted, quar, nCrash, nFail, nExp>>

DrainDone(c) ==
    /\ pc[c] = "drain" /\ Inflight = 0
    /\ pc' = [pc EXCEPT ![c] = "csubmit"]
    /\ evc' = NoEv
    /\ UNCHANGED <<sst, cs, cf, claim, k, hd, cause, maint, wq, wrun, xpc, faulted, quar, nCrash, nFail, nExp>>

DrainTimeout(c) ==
    /\ Timeouts /\ pc[c] = "drain" /\ Inflight > 0
    /\ pc' = [pc EXCEPT ![c] = "leave"]
    /\ evc' = NoEv
    /\ UNCHANGED <<sst, cs, cf, claim, k, hd, cause, maint, wq, wrun, xpc, faulted, quar, nCrash, nFail, nExp>>

CSubmit(c) ==
    /\ pc[c] = "csubmit"
    /\ wq' = wq \cup {c}
    /\ pc' = [pc EXCEPT ![c] = "cwait"]
    /\ evc' = NoEv
    /\ UNCHANGED <<sst, cs, cf, claim, k, hd, cause, maint, wrun, xpc, faulted, quar, nCrash, nFail, nExp>>

CCommit(c) ==
    /\ pc[c] = "cwait" /\ wrun = c
    /\ wrun' = 0
    /\ pc' = [pc EXCEPT ![c] = "leave"]
    /\ evc' = NoEv
    /\ UNCHANGED <<sst, cs, cf, claim, k, hd, cause, maint, wq, xpc, faulted, quar, nCrash, nFail, nExp>>

CTimeout(c) ==
    /\ Timeouts /\ pc[c] = "cwait" /\ c \in wq
    /\ wq' = wq \ {c}
    /\ pc' = [pc EXCEPT ![c] = "leave"]
    /\ evc' = NoEv
    /\ UNCHANGED <<sst, cs, cf, claim, k, hd, cause, maint, wrun, xpc, faulted, quar, nCrash, nFail, nExp>>

Leave(c) ==
    /\ pc[c] = "leave"
    /\ maint' = maint - 1
    /\ pc' = [pc EXCEPT ![c] = "cdone"]
    /\ evc' = NoEv
    /\ UNCHANGED <<sst, cs, cf, claim, k, hd, cause, wq, wrun, xpc, faulted, quar, nCrash, nFail, nExp>>

\* The writer takes a queued submission (BEGIN IMMEDIATE).
WTake(q) ==
    /\ wrun = 0 /\ q \in wq
    /\ wrun' = q /\ wq' = wq \ {q}
    /\ evc' = NoEv
    /\ UNCHANGED <<sst, cs, cf, claim, pc, k, hd, cause, maint, xpc, faulted, quar, nCrash, nFail, nExp>>

(***************************************************************************)
(* Environment: expiry, crash, resume.                                     *)
(***************************************************************************)
\* cell.Do: CleanupExpiredSessions (SM:259-278); a merging session is skipped
\* (E293), and the chunk list goes with the session (E289).
Expire ==
    /\ nExp < MaxExpire
    /\ sst = "uploading"                                                \* G10 expiry skips a merging session (E293)
    /\ sst' = "ended"
    /\ cs' = [i \in Chunks |-> IF Listed(i) THEN "removed" ELSE cs[i]]
    /\ evc' = EvListed("expiry")
    /\ xpc' = "rm" /\ nExp' = nExp + 1
    /\ UNCHANGED <<cf, claim, pc, k, hd, cause, maint, wq, wrun, faulted, quar, nCrash, nFail>>

\* repofs: the session directory is removed; refused under a barrier.
ExpRm ==
    /\ xpc = "rm"
    /\ cf' = IF maint > 0 THEN cf ELSE [i \in Chunks |-> "none"]
    /\ xpc' = "idle"
    /\ evc' = NoEv
    /\ UNCHANGED <<sst, cs, claim, pc, k, hd, cause, maint, wq, wrun, faulted, quar, nCrash, nFail, nExp>>

\* The process dies and starts again: memory, handles, barrier, writer queue
\* are gone; the files and the manifest stay.  Requests in flight die (the
\* client sends again); storage commands are settled by their own recovery.
Crash ==
    /\ nCrash < MaxCrash
    /\ nCrash' = nCrash + 1
    /\ sst' = IF sst \in {"uploading", "merging"} THEN "none" ELSE sst
    /\ cs' = [i \in Chunks |-> IF cs[i] \in {"registered", "merged"} THEN "staged" ELSE cs[i]]
    /\ evc' = [i \in Chunks |-> "crash"]
    /\ claim' = [i \in Chunks |-> 0]
    /\ pc' = [p \in Procs |-> IF p \in Parts THEN "idle"
                              ELSE IF pc[p] = "cidle" THEN "cidle" ELSE "cdone"]
    /\ k' = [p \in Parts |-> 0]
    /\ hd' = [p \in Parts |-> 0]
    /\ cause' = [p \in Parts |-> "none"]
    /\ maint' = 0 /\ wq' = {} /\ wrun' = 0 /\ xpc' = "idle"
    /\ UNCHANGED <<cf, faulted, quar, nFail, nExp>>

\* cell.Do: create-or-resume restores the session from its manifest (a
\* recorded index is kept when its file has the recorded size, SM:430-451)
\* and registers its chunks (SV:432).
Resume ==
    /\ sst = "none"
    /\ sst' = "uploading"
    /\ cs' = [i \in Chunks |-> IF cs[i] = "staged" /\ cf[i] = "full" THEN "registered"
                               ELSE IF cs[i] = "staged" THEN "absent" ELSE cs[i]]
    /\ evc' = [i \in Chunks |-> IF cs[i] = "staged" /\ cf[i] = "full" THEN "register" ELSE "none"]
    /\ UNCHANGED <<cf, claim, pc, k, hd, cause, maint, wq, wrun, xpc, faulted, quar, nCrash, nFail, nExp>>

\* Nothing left to do: the session ended and nobody is running.
Finished ==
    /\ sst = "ended" /\ xpc = "idle"
    /\ \A p \in Parts : pc[p] = "idle"
    /\ \A c \in Cmds : pc[c] \in {"cidle", "cdone"}
Done == Finished /\ (\A c \in Cmds : pc[c] = "cdone") /\ UNCHANGED vars

PartStep(p) ==
    \/ Start(p) \/ Create(p) \/ Append(p) \/ Drop(p) \/ Abort(p) \/ Record(p)
    \/ Register(p) \/ Begin(p) \/ MDest(p) \/ MChunk(p) \/ HWake(p) \/ MCopy(p)
    \/ MMark(p) \/ MClose(p) \/ MDrop(p) \/ Settle(p) \/ MSubmit(p) \/ MCommit(p)
    \/ MClean(p) \/ MRemove(p)
CmdStep(c) == DrainDone(c) \/ CSubmit(c) \/ CCommit(c) \/ Leave(c)

Next ==
    \/ \E p \in Parts : PartStep(p) \/ MTimeout(p)
    \/ \E c \in Cmds : CStart(c) \/ CmdStep(c) \/ DrainTimeout(c) \/ CTimeout(c)
    \/ \E q \in Procs : WTake(q)
    \/ Expire \/ ExpRm \/ Crash \/ Resume
    \/ Done

Fairness ==
    /\ \A p \in Parts : WF_vars(PartStep(p))
    /\ \A c \in Cmds : WF_vars(CmdStep(c))
    /\ \A q \in Procs : WF_vars(WTake(q))
    /\ WF_vars(ExpRm) /\ WF_vars(Resume)

Spec == Init /\ [][Next]_vars /\ Fairness

(***************************************************************************)
(* Checks.                                                                 *)
(***************************************************************************)
TypeOK ==
    /\ sst \in {"uploading", "merging", "ended", "none"}
    /\ cs \in [Chunks -> States]
    /\ cf \in [Chunks -> {"none", "partial", "full"}]
    /\ claim \in [Chunks -> 0..NParts]
    /\ \A p \in Parts : pc[p] \in PartPcs
    /\ \A c \in Cmds : pc[c] \in CmdPcs
    /\ k \in [Parts -> Chunks]
    /\ hd \in [Parts -> 0..2]
    /\ cause \in [Parts -> {"none", "busy", "fail", "incomplete"}]
    /\ maint \in 0..NCmds
    /\ wq \subseteq Procs /\ wrun \in Procs \cup {0}
    /\ xpc \in {"idle", "rm"}
    /\ evc \in [Chunks -> Events \cup {"none"}]
    /\ faulted \in BOOLEAN /\ quar \in BOOLEAN

\* A recorded chunk's bytes are on disk, whole: what a merge, a resume or a
\* retry reads (staged-recorded: "Bytes staged on disk and index in the
\* session manifest").
RecordedIsStaged == \A i \in Chunks : cs[i] \in {"staged", "registered", "merged"} => cf[i] = "full"

\* One merge per session, and the session is `merging` exactly while it runs.
OneMerge == \A p, q \in Parts : pc[p] \in MergePcs /\ pc[q] \in MergePcs => p = q
MergingIsOwned == (sst = "merging") <=> (\E p \in Parts : pc[p] \in MergePcs)

\* The merge guard (the input, Guards; CM:96-103): a chunk is merged only
\* when every chunk is in the merge, in index order.
MergedOnlyWhenComplete ==
    (\E i \in Chunks : cs[i] = "merged") => \A j \in Chunks : cs[j] \in {"registered", "merged"}
MergedInOrder == \A i, j \in Chunks : i < j /\ cs[j] = "merged" => cs[i] = "merged"

\* What reaches the writer is the whole file: every chunk is merged.
CommittedWhole == \A p \in Parts : pc[p] \in {"msubmit", "mwait", "mclean"} => \A i \in Chunks : cs[i] = "merged"

\* A session is quarantined only when one of its files was really bad.
FailedOnlyOnFault == quar => faulted

\* INV-52: after a drain returned, no handle is open until the barrier is left.
DrainedExclusive == \A c \in Cmds : pc[c] \in {"csubmit", "cwait"} => Inflight = 0

\* I-4: nothing waits while it holds a handle; the writer is reached without one.
NoWaitHoldingHandle == \A p \in Parts : pc[p] \in {"hwait", "mwait"} => hd[p] = 0
WriterIsLeaf == \A p \in Parts : pc[p] \in {"msubmit", "mwait"} => hd[p] = 0

\* I-4, deadlock freedom, on the wait-for graph (the definition of
\* specs/repository-access-barrier/): a drain waits for every holder of a
\* handle; a queued submission for the running transaction; the old queued
\* open for every command whose barrier is entered.
WaitsFor(p) ==
    CASE p \in Cmds /\ pc[p] = "drain" -> {q \in Parts : hd[q] > 0}
      [] p \in wq -> IF wrun = 0 THEN {} ELSE {wrun}
      [] p \in Parts /\ pc[p] = "hwait" -> {c \in Cmds : pc[c] \in {"drain", "csubmit", "cwait", "leave"}}
      [] OTHER -> {}
RECURSIVE Reach(_, _)
Reach(S, n) == IF n = 0 THEN S ELSE Reach(S \cup UNION {WaitsFor(q) : q \in S}, n - 1)
NoWaitCycle == \A p \in Procs : p \notin Reach(WaitsFor(p), Cardinality(Procs))

\* The table: every step of every chunk is a cell; no `refused(not-applicable)`
\* cell is taken; a step that takes no cell leaves the chunk.
Conformance ==
    [][\A i \in Chunks :
         IF evc'[i] = "none" THEN cs'[i] = cs[i]
         ELSE cs'[i] \in Cell(cs[i], evc'[i]) /\ ~NA(cs[i], evc'[i])]_vars

\* Liveness: a client that keeps sending gets its session to an end: merged
\* and committed, or quarantined after a fault, or expired.
UploadEnds == <>(sst = "ended")
=============================================================================
