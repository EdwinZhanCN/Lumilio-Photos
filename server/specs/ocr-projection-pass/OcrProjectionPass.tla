------------------------------ MODULE OcrProjectionPass ------------------------------
\* The machines `ocr-projection-pass` and `ocr-index-outbox`
\* (migration/design/machines/), with the deriver (DESIGN 7.3), one projection
\* delivery per pass (DESIGN 7.2, 7.4; the ledger itself is specs/queue-job/)
\* and the search index, which is not in the catalog.
\* One action is one atomic step: one writer transaction, one View, one
\* cell.Do, one index write, one Signal.Wait return, one crash point.
EXTENDS Naturals, FiniteSets

CONSTANTS
    Assets,        \* asset ids
    Workers,       \* dispatcher workers
    BatchSize,     \* rows one delivery prepares (DefaultOutboxBatchSize)
    MaxSaves,      \* bound: OCR saves and lifecycle changes in all
    MaxFaults,     \* bound: handler errors
    MaxRestarts,   \* bound: crashes and generation ends
    MaxTerminal,   \* bound: E6 terminal_failure (no caller; kept because the table has the column)
    RepairWake     \* when the commit of the deriver's own pass-opening transaction (pass E1)
                   \* raises catalog.Changed.  "never": catalog-scheduler E2 ("any operation
                   \* except catalog_work_state_repair").  "always": DESIGN 6.1 read literally
                   \* ("after every commit").  "changed": only when it opened a pass.

VARIABLES
    meta,      \* ocr_index_metadata: per asset, the revision of its OCR document (0: none)
    outbox,    \* ocr_index_outbox: per asset, the queued revision (0: no row)
    index,     \* the search index: per asset, the document revision it holds (0: none)
    row,       \* ocr_projection_pipeline_state has its row
    ver,       \* projection_version (source_revision is the same number on every write, SC:153)
    applied,   \* applied_revision
    terr,      \* terminal_error IS NOT NULL
    gen,       \* run generation
    phase,     \* "up", or the step of the startup index rebuild that is next
    rb,        \* the revisions the rebuild read
    dpc,       \* deriver: "wait", "ensure", "derive", "insert"
    dseen,     \* the pass version the deriver's read returned a delivery for (0: none)
    sig,       \* the deriver's wait.Signal (one latch)
    led,       \* the ledger: per pass version, the state of the delivery with those arguments
    wpc, wkey, wbatch, wmore, wout,   \* the workers
    zombie,    \* a batch an abandoned worker of an older generation prepared and has not written
    saves, faults, terms

vars == <<meta, outbox, index, row, ver, applied, terr, gen, phase, rb, dpc, dseen, sig, led,
          wpc, wkey, wbatch, wmore, wout, zombie, saves, faults, terms>>
pass == <<row, ver, applied, terr>>
wvars == <<wpc, wkey, wbatch, wmore, wout>>
bounds == <<saves, faults, terms>>

Revs == 0..MaxSaves
Keys == 1..(MaxSaves + 1)
NoBatch == [a \in Assets |-> 0]
Active == {"available", "running"}
Rows == {a \in Assets : outbox[a] # 0}
PassOpen == row /\ applied < ver
PassState == IF ~row THEN "none"
             ELSE IF applied >= ver THEN "idle"
             ELSE IF terr THEN "failed" ELSE "running"
MaxOutboxRev == CHOOSE r \in Revs : (\E a \in Assets : outbox[a] = r) /\ \A a \in Assets : outbox[a] <= r
Min(x, y) == IF x < y THEN x ELSE y

LoopsRunning == phase = "up"                                         \* G8 loops start after the rebuild
NextPassVersion == ver + 1                                           \* G1 the row's own counter
ZombieMayWrite == FALSE                                              \* G9 index handle ends with its generation

Init ==
    /\ meta = NoBatch /\ outbox = NoBatch /\ index = NoBatch
    /\ row = FALSE /\ ver = 0 /\ applied = 0 /\ terr = FALSE
    /\ gen = 0 /\ phase = "up" /\ rb = NoBatch
    /\ dpc = "ensure" /\ dseen = 0 /\ sig = FALSE
    /\ led = [k \in Keys |-> "none"]
    /\ wpc = [w \in Workers |-> "idle"] /\ wkey = [w \in Workers |-> 0]
    /\ wbatch = [w \in Workers |-> NoBatch] /\ wmore = [w \in Workers |-> FALSE]
    /\ wout = [w \in Workers |-> "done"]
    /\ zombie = NoBatch
    /\ saves = 0 /\ faults = 0 /\ terms = 0

-----------------------------------------------------------------------------
\* Other units' writer transactions.

\* outbox E1 ocr_saved, E2 lifecycle_changed: bump the revision and upsert the
\* row with it, one transaction; its commit raises catalog.Changed.
Save(a) ==
    /\ saves < MaxSaves
    /\ saves' = saves + 1
    /\ meta' = [meta EXCEPT ![a] = meta[a] + 1]
    /\ outbox' = [outbox EXCEPT ![a] = meta[a] + 1]
    /\ sig' = TRUE                                                   \* G11 commit wake
    /\ UNCHANGED <<index, pass, gen, phase, rb, dpc, dseen, led, wvars, zombie, faults, terms>>

\* pass E6 terminal_failure: UPDATE ... WHERE applied_revision < projection_version.
Terminal ==
    /\ terms < MaxTerminal
    /\ row
    /\ applied < ver                                                 \* G6 only an open pass fails
    /\ terms' = terms + 1
    /\ terr' = TRUE
    /\ sig' = TRUE
    /\ UNCHANGED <<meta, outbox, index, row, ver, applied, gen, phase, rb, dpc, dseen, led, wvars,
                   zombie, saves, faults>>

\* pass E7 admin_retry: UPDATE ... SET terminal_error = NULL WHERE terminal_error IS NOT NULL.
\* With no such row the update changes nothing (refused: 0 rows accepted).
Retry ==
    /\ terr
    /\ terr' = FALSE
    /\ sig' = TRUE
    /\ UNCHANGED <<meta, outbox, index, row, ver, applied, gen, phase, rb, dpc, dseen, led, wvars,
                   zombie, bounds>>

-----------------------------------------------------------------------------
\* The deriver (catalog-scheduler): wait, open a pass, read, insert.

DWake ==
    /\ LoopsRunning /\ dpc = "wait" /\ sig
    /\ sig' = FALSE /\ dpc' = "ensure"
    /\ UNCHANGED <<meta, outbox, index, pass, gen, phase, rb, dseen, led, wvars, zombie, bounds>>

\* The DeriverIdle deadline.  No fairness: nothing may depend on it.
DIdle ==
    /\ LoopsRunning /\ dpc = "wait" /\ ~sig
    /\ dpc' = "ensure"
    /\ UNCHANGED <<meta, outbox, index, pass, gen, phase, rb, dseen, sig, led, wvars, zombie, bounds>>

\* pass E1 scheduler_pass, one writer transaction:
\* INSERT ... SELECT 'all',1,1,0 WHERE EXISTS(outbox) ON CONFLICT DO UPDATE
\* SET both versions = projection_version + 1 WHERE applied_revision >= projection_version.
Ensure ==
    /\ LoopsRunning /\ dpc = "ensure"
    /\ IF Rows # {}                                                  \* G3 only when the outbox has rows
       THEN IF ~row
            THEN /\ row' = TRUE /\ ver' = 1 /\ applied' = 0 /\ terr' = FALSE
            ELSE IF applied >= ver                                   \* G2 a running pass is left alone
                 THEN /\ ver' = NextPassVersion
                      /\ UNCHANGED <<row, applied, terr>>
                 ELSE UNCHANGED pass
       ELSE UNCHANGED pass
    /\ sig' = (sig \/ RepairWake = "always" \/ (RepairWake = "changed" /\ pass' # pass))
    /\ dpc' = "derive"
    /\ UNCHANGED <<meta, outbox, index, gen, phase, rb, dseen, led, wvars, zombie, bounds>>

\* One View: a delivery for a pass that is behind and has no terminal error.
Derive ==
    /\ LoopsRunning /\ dpc = "derive"
    /\ dseen' = IF /\ row /\ ver > applied
                   /\ ~terr                                          \* G5 a failed pass is skipped
                THEN ver ELSE 0
    /\ dpc' = "insert"
    /\ UNCHANGED <<meta, outbox, index, pass, gen, phase, rb, sig, led, wvars, zombie, bounds>>

\* One cell.Do: queue-job E1; a no-op when a delivery with these arguments is active.
Insert ==
    /\ LoopsRunning /\ dpc = "insert"
    /\ led' = IF dseen # 0 /\ led[dseen] \notin Active
              THEN [led EXCEPT ![dseen] = "available"] ELSE led
    /\ dseen' = 0 /\ dpc' = "wait"
    /\ UNCHANGED <<meta, outbox, index, pass, gen, phase, rb, sig, wvars, zombie, bounds>>

-----------------------------------------------------------------------------
\* One projection delivery: take, check, prepare, write the index, commit, settle.

Take(w) ==
    /\ LoopsRunning /\ wpc[w] = "idle"
    /\ \E k \in Keys :
          /\ led[k] = "available"
          /\ led' = [led EXCEPT ![k] = "running"]
          /\ wkey' = [wkey EXCEPT ![w] = k]
    /\ wpc' = [wpc EXCEPT ![w] = "check"]
    /\ UNCHANGED <<meta, outbox, index, pass, gen, phase, rb, dpc, dseen, sig, wbatch, wmore, wout,
                   zombie, bounds>>

\* queue-job E12, one View: is the pass the delivery was derived for still open?
Check(w) ==
    /\ LoopsRunning /\ wpc[w] = "check"
    /\ IF row /\ ver = wkey[w] /\ applied < ver
       THEN /\ wpc' = [wpc EXCEPT ![w] = "prepare"]
            /\ UNCHANGED wout
       ELSE /\ wpc' = [wpc EXCEPT ![w] = "settle"]
            /\ wout' = [wout EXCEPT ![w] = "done"]
    /\ UNCHANGED <<meta, outbox, index, pass, gen, phase, rb, dpc, dseen, sig, led, wkey, wbatch,
                   wmore, zombie, bounds>>

\* One View: up to BatchSize outbox rows with their revisions and documents;
\* More when rows are left over.  A row carries the document's revision.
Prepare(w) ==
    /\ LoopsRunning /\ wpc[w] = "prepare"
    /\ \E S \in SUBSET Rows :
          /\ Cardinality(S) = Min(BatchSize, Cardinality(Rows))
          /\ wbatch' = [wbatch EXCEPT ![w] = [a \in Assets |-> IF a \in S THEN outbox[a] ELSE 0]]
    /\ wmore' = [wmore EXCEPT ![w] = Cardinality(Rows) > BatchSize]
    /\ wpc' = [wpc EXCEPT ![w] = "apply"]
    /\ UNCHANGED <<meta, outbox, index, pass, gen, phase, rb, dpc, dseen, sig, led, wkey, wout,
                   zombie, bounds>>

\* One index batch, outside the catalog, before the acknowledgement.
Apply(w) ==
    /\ LoopsRunning /\ wpc[w] = "apply"
    /\ index' = [a \in Assets |-> IF wbatch[w][a] # 0 THEN wbatch[w][a] ELSE index[a]]
    /\ wpc' = [wpc EXCEPT ![w] = "commit"]
    /\ UNCHANGED <<meta, outbox, pass, gen, phase, rb, dpc, dseen, sig, led, wkey, wbatch, wmore, wout,
                   zombie, bounds>>

\* pass E2 to E5 and outbox E3, one writer transaction: no row or other
\* versions: stale; applied >= version: duplicate; else acknowledge each entry
\* whose row still has the prepared revision and, when Complete, close the pass.
Commit(w) ==
    /\ LoopsRunning /\ wpc[w] = "commit"
    /\ LET ok == /\ row /\ ver = wkey[w]
                 /\ applied < ver
       IN /\ IF ok
             THEN /\ outbox' = [a \in Assets |->
                                  IF /\ wbatch[w][a] # 0
                                     /\ outbox[a] = wbatch[w][a]     \* G4 the row's revision fence
                                  THEN 0 ELSE outbox[a]]
                  /\ IF ~wmore[w]                                    \* G7 only a Complete batch closes the pass
                     THEN applied' = ver /\ terr' = FALSE
                     ELSE UNCHANGED <<applied, terr>>
             ELSE UNCHANGED <<outbox, applied, terr>>
          /\ wout' = [wout EXCEPT ![w] = IF ok /\ wmore[w] THEN "more" ELSE "done"]
    /\ sig' = TRUE
    /\ wpc' = [wpc EXCEPT ![w] = "settle"]
    /\ UNCHANGED <<meta, index, row, ver, gen, phase, rb, dpc, dseen, led, wkey, wbatch, wmore,
                   zombie, bounds>>

\* The handler returns an error (or its deadline expired) at any point before
\* its commit: retried (queue-job E4, E8) or discarded on the last attempt (E5).
Fault(w, o) ==
    /\ LoopsRunning /\ wpc[w] \in {"check", "prepare", "apply", "commit"}
    /\ faults < MaxFaults
    /\ faults' = faults + 1
    /\ wout' = [wout EXCEPT ![w] = o]
    /\ wpc' = [wpc EXCEPT ![w] = "settle"]
    /\ UNCHANGED <<meta, outbox, index, pass, gen, phase, rb, dpc, dseen, sig, led, wkey, wbatch,
                   wmore, zombie, saves, terms>>

\* One cell.Do: record the outcome; the dispatcher raises the deriver's signal (7.3 (b)).
\* A "more" continuation is the same delivery, available again (queue-job E6).
Settle(w) ==
    /\ LoopsRunning /\ wpc[w] = "settle"
    /\ led' = [led EXCEPT ![wkey[w]] = IF wout[w] \in {"more", "retry"} THEN "available" ELSE "finished"]
    /\ sig' = TRUE                                                   \* G10 settle wake
    /\ wpc' = [wpc EXCEPT ![w] = "idle"] /\ wkey' = [wkey EXCEPT ![w] = 0]
    /\ wbatch' = [wbatch EXCEPT ![w] = NoBatch] /\ wmore' = [wmore EXCEPT ![w] = FALSE]
    /\ wout' = [wout EXCEPT ![w] = "done"]
    /\ UNCHANGED <<meta, outbox, index, pass, gen, phase, rb, dpc, dseen, zombie, bounds>>

-----------------------------------------------------------------------------
\* Crash or end of a generation, and the startup of the next one.

\* pass E8, outbox E5.  The ledger of the new generation is empty and the
\* deriver starts with a pass.  The startup may rebuild the index (pass E9,
\* outbox E4).  A worker that had prepared a batch and not written it may be
\* left behind (DESIGN 8.3); its catalog writes are refused (DESIGN 6.1).
Restart(rebuild) ==
    /\ gen < MaxRestarts
    /\ gen' = gen + 1
    /\ phase' = IF rebuild THEN "read" ELSE "up"
    /\ rb' = NoBatch
    /\ dpc' = "ensure" /\ dseen' = 0 /\ sig' = FALSE
    /\ led' = [k \in Keys |-> "none"]
    /\ wpc' = [w \in Workers |-> "idle"] /\ wkey' = [w \in Workers |-> 0]
    /\ wbatch' = [w \in Workers |-> NoBatch] /\ wmore' = [w \in Workers |-> FALSE]
    /\ wout' = [w \in Workers |-> "done"]
    /\ zombie' \in {NoBatch} \cup {wbatch[w] : w \in {x \in Workers : wpc[x] = "apply"}}
    /\ UNCHANGED <<meta, outbox, index, pass, bounds>>

\* The rebuild reads every document at its current revision (one snapshot),
RebuildRead ==
    /\ phase = "read"
    /\ rb' = meta
    /\ phase' = "swap"
    /\ UNCHANGED <<meta, outbox, index, pass, gen, dpc, dseen, sig, led, wvars, zombie, bounds>>

\* swaps the new index in,
RebuildSwap ==
    /\ phase = "swap"
    /\ index' = rb
    /\ phase' = "clear"
    /\ UNCHANGED <<meta, outbox, pass, gen, rb, dpc, dseen, sig, led, wvars, zombie, bounds>>

\* and clears, in one transaction, the outbox rows at or below the revisions
\* it read (QUESTIONS.md E155).  The pass row is untouched.
RebuildClear ==
    /\ phase = "clear"
    /\ outbox' = [a \in Assets |->
                    IF outbox[a] <= rb[a]                            \* G12 clear only what the rebuild read
                    THEN 0 ELSE outbox[a]]
    /\ sig' = TRUE
    /\ phase' = "up" /\ rb' = NoBatch
    /\ UNCHANGED <<meta, index, pass, gen, dpc, dseen, led, wvars, zombie, bounds>>

\* An abandoned worker writes the batch it prepared into the index.
ZombieApply ==
    /\ ZombieMayWrite
    /\ zombie # NoBatch
    /\ index' = [a \in Assets |-> IF zombie[a] # 0 THEN zombie[a] ELSE index[a]]
    /\ zombie' = NoBatch
    /\ UNCHANGED <<meta, outbox, pass, gen, phase, rb, dpc, dseen, sig, led, wvars, bounds>>

-----------------------------------------------------------------------------
DeriverStep == DWake \/ Ensure \/ Derive \/ Insert
WorkerStep(w) == Take(w) \/ Check(w) \/ Prepare(w) \/ Apply(w) \/ Commit(w) \/ Settle(w)
RebuildStep == RebuildRead \/ RebuildSwap \/ RebuildClear

Next ==
    \/ \E a \in Assets : Save(a)
    \/ Terminal \/ Retry
    \/ DeriverStep \/ DIdle
    \/ \E w \in Workers : WorkerStep(w) \/ \E o \in {"retry", "discard"} : Fault(w, o)
    \/ \E r \in BOOLEAN : Restart(r)
    \/ RebuildStep
    \/ ZombieApply

\* Weak fairness of what the loops and the startup do by themselves.  None for
\* the idle pass, saves, faults, terminal failure, retry, restarts, zombies.
Spec ==
    /\ Init /\ [][Next]_vars
    /\ WF_vars(DeriverStep)
    /\ \A w \in Workers : WF_vars(WorkerStep(w))
    /\ WF_vars(RebuildStep)

-----------------------------------------------------------------------------
TypeOK ==
    /\ RepairWake \in {"never", "always", "changed"}
    /\ meta \in [Assets -> Revs] /\ outbox \in [Assets -> Revs] /\ index \in [Assets -> Revs]
    /\ row \in BOOLEAN /\ ver \in 0..(MaxSaves + 1) /\ applied \in 0..(MaxSaves + 1) /\ terr \in BOOLEAN
    /\ gen \in 0..MaxRestarts /\ phase \in {"up", "read", "swap", "clear"} /\ rb \in [Assets -> Revs]
    /\ dpc \in {"wait", "ensure", "derive", "insert"} /\ dseen \in 0..(MaxSaves + 1) /\ sig \in BOOLEAN
    /\ led \in [Keys -> {"none", "available", "running", "finished"}]
    /\ wpc \in [Workers -> {"idle", "check", "prepare", "apply", "commit", "settle"}]
    /\ wkey \in [Workers -> 0..(MaxSaves + 1)]
    /\ wbatch \in [Workers -> [Assets -> Revs]] /\ wmore \in [Workers -> BOOLEAN]
    /\ wout \in [Workers -> {"done", "more", "retry", "discard"}]
    /\ zombie \in [Assets -> Revs]
    /\ saves \in 0..MaxSaves /\ faults \in 0..MaxFaults /\ terms \in 0..MaxTerminal

\* A pass counter never runs ahead of what was saved: each pass after the
\* first needs a save after the pass before it read the outbox.
VersionBounded == applied <= ver /\ ver <= MaxSaves

\* idle and (none) carry no terminal error (pass table: idle x E6 refused).
IdleHasNoError == (~row \/ applied >= ver) => ~terr

\* An outbox row carries its document's current revision (outbox E1, E2).
OutboxIsCurrent == \A a \in Assets : outbox[a] \in {0, meta[a]}

\* outbox state `clean`: "the index holds the document at the last
\* acknowledged revision".  Recognized text is searchable or queued.
CleanImpliesIndexed == phase = "up" => \A a \in Assets : outbox[a] = 0 => index[a] = meta[a]

\* I-6: never an outbox with rows, no pass open, and the deriver asleep with
\* no wake on the way.
NoStrandedOutbox == ~(phase = "up" /\ Rows # {} /\ ~PassOpen /\ dpc = "wait" /\ ~sig)

\* Never an open pass that is not failed, without a delivery, the deriver
\* asleep and no wake on the way.
NoLostDerive == ~(phase = "up" /\ PassOpen /\ ~terr /\ led[ver] \notin Active /\ dpc = "wait" /\ ~sig)

\* A delivery is running exactly while a worker holds it.
RunningOwned == \A k \in Keys : led[k] = "running" <=> \E w \in Workers : wkey[w] = k

\* I-6, second guard: a running (or failed) pass is not restarted by new rows.
PassNotRestarted == [][PassOpen => (row' /\ ver' = ver)]_vars

\* A pass opens only over an outbox that has rows.
OpensOnlyWithRows == [][ver' # ver => Rows # {}]_vars

\* Every step is a cell of the two tables.
PassCells == {<<"none", "running">>, <<"idle", "running">>, <<"running", "idle">>,
              <<"running", "failed">>, <<"failed", "running">>, <<"failed", "idle">>}
TableConformance ==
    [][/\ PassState' # PassState => <<PassState, PassState'>> \in PassCells
       /\ ver' >= ver /\ applied' >= applied
       /\ applied' # applied => (applied' = ver /\ ver' = ver)
       /\ \A a \in Assets : outbox'[a] # outbox[a] =>
              \/ outbox'[a] = 0
              \/ outbox'[a] = meta'[a] /\ meta'[a] = meta[a] + 1
       /\ (dpc = "derive" /\ dseen' # 0) => ~terr
       /\ (applied' # applied) => \E w \in Workers : wpc[w] = "commit" /\ ~wmore[w] /\ wpc'[w] = "settle"
      ]_vars

\* I-6 liveness: every outbox row is acknowledged, unless the pass is failed
\* (a failed pass waits for the admin retry, pass table row `failed`).
EventuallyIndexed == \A a \in Assets : (outbox[a] # 0) ~> (outbox[a] = 0 \/ PassState = "failed")
Searchable == \A a \in Assets : <>[](index[a] = meta[a] \/ PassState = "failed")

\* For the incident configurations of I-6 only (ACTION_CONSTRAINT): "a pass
\* completes before another asset's first save"; no save while a pass is open.
SavesBetweenPasses == saves' # saves => ~PassOpen

\* I-5: the deriver comes to rest.  After the last outside event it is woken
\* by its signal finitely often (the idle pass is not a signal wake).
DeriverRests == <>[][~(dpc = "wait" /\ sig /\ dpc' = "ensure")]_vars
=============================================================================
