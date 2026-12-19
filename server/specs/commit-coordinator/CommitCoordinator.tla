------------------------- MODULE CommitCoordinator -------------------------
(* The machine `commit-coordinator` (migration/design/machines/commit-coordinator.md): the catalog writer of
   DESIGN 6.1 as its table describes it: a run loop that collects queued submissions into batches of one
   kind, runs a batch as one transaction, splits a failed batch, and is stopped or killed.
   `specs/repository-access-barrier/` has the writer in `running` with one submission per transaction and
   proves the lock order; this model has what it left out.  One action is one atomic step.
   README.md maps the actions to the cells of the table. *)
EXTENDS Naturals, Sequences, FiniteSets

CONSTANTS
    Subs,        \* submitters; each submits one operation
    KindA,       \* the submitters whose operation is of kind "a"; the others are of kind "b"
    Bad,         \* the submitters whose operation's Apply fails
    Holders,     \* submitters that hold the outside resource L (a lease, 6.7) while they call the writer
    Grabbers,    \* operations whose body would take L, were a body able to (mutant M06 only)
    MaxBatch,
    Cap,         \* capacity of the buffer (a `wait.Queue`)
    MaxCrash,
    Deadlines,   \* TRUE: a deadline may fire wherever a wait is on
    TxDeadline,  \* TRUE: batch-timeout as the table has it (an open transaction is given up);
                 \* FALSE: as DESIGN 6.1 has it (only a queued submission is withdrawn). Amendment 011
    Amend010,    \* FALSE: created x stop as the table has it; TRUE: as amendment 010 proposes
    None

VARIABLES
    st,        \* the state of the table
    wpc,       \* the run loop: "off", "collect", "tx" (BEGIN IMMEDIATE done), "ack" (COMMIT or ROLLBACK done)
    queue,     \* the buffer of submissions
    carry,     \* the item of another kind taken while collecting, kept for the next batch
    batch,     \* the batch being collected
    work,      \* halves of a split batch that are still to run
    cur,       \* the batch of the open transaction
    res,       \* its answer
    wblock,    \* the open transaction waits for L (never, in the model)
    sub,       \* what each submitter knows
    durable,   \* the operations the catalog file has; survives a crash
    lock,      \* the holder of L
    crashes

vars == <<st, wpc, queue, carry, batch, work, cur, res, wblock, sub, durable, lock, crashes>>

Kind(p) == IF p \in KindA THEN "a" ELSE "b"
Range(s) == {s[i] : i \in DOMAIN s}
Remove(s, p) == SelectSeq(s, LAMBDA x : x # p)
Answered == {"ok", "err", "timeout", "stopped", "notrunning"}
InWork == UNION {Range(work[i]) : i \in DOMAIN work}
InLoop == Range(queue) \cup Range(carry) \cup Range(batch) \cup InWork \cup Range(cur)

Init ==
    /\ st = "created" /\ wpc = "off"
    /\ queue = <<>> /\ carry = <<>> /\ batch = <<>> /\ work = <<>> /\ cur = <<>>
    /\ res = "none" /\ wblock = FALSE
    /\ sub = [p \in Subs |-> "idle"]
    /\ durable = {} /\ lock = None /\ crashes = 0

----------------------------------------------------------------------------
(* Start, Stop *)

Start ==
    /\ st = "created"                                                 \* G11 a stopped writer is not started again
    /\ st' = "running" /\ wpc' = "collect"
    /\ UNCHANGED <<queue, carry, batch, work, cur, res, wblock, sub, durable, lock, crashes>>

Stop ==
    /\ st \in {"created", "running"}
    /\ st' = IF st = "created" /\ Amend010 THEN "stopped" ELSE "stopping"
    /\ UNCHANGED <<wpc, queue, carry, batch, work, cur, res, wblock, sub, durable, lock, crashes>>

----------------------------------------------------------------------------
(* Submitters *)

Acquire(p) ==
    /\ p \in Holders /\ sub[p] = "idle" /\ lock = None
    /\ lock' = p
    /\ UNCHANGED <<st, wpc, queue, carry, batch, work, cur, res, wblock, sub, durable, crashes>>

Release(p) ==
    /\ lock = p /\ sub[p] \in Answered
    /\ lock' = None
    /\ UNCHANGED <<st, wpc, queue, carry, batch, work, cur, res, wblock, sub, durable, crashes>>

Accepts == st = "running"                                             \* G1 submit is accepted in `running` only

SubmitBegin(p) ==
    /\ sub[p] = "idle"
    /\ p \in Holders => lock = p
    /\ sub' = [sub EXCEPT ![p] = IF Accepts THEN "putting"
                                 ELSE IF st = "created" THEN "notrunning" ELSE "stopped"]
    /\ UNCHANGED <<st, wpc, queue, carry, batch, work, cur, res, wblock, durable, lock, crashes>>

SubmitPut(p) ==
    /\ sub[p] = "putting" /\ Len(queue) < Cap
    /\ queue' = Append(queue, p)
    /\ sub' = [sub EXCEPT ![p] = "waiting"]
    /\ UNCHANGED <<st, wpc, carry, batch, work, cur, res, wblock, durable, lock, crashes>>

PutTimeout(p) ==
    /\ Deadlines /\ sub[p] = "putting" /\ Len(queue) >= Cap
    /\ sub' = [sub EXCEPT ![p] = "timeout"]
    /\ UNCHANGED <<st, wpc, queue, carry, batch, work, cur, res, wblock, durable, lock, crashes>>

Withdraw(p) ==
    /\ Deadlines /\ sub[p] = "waiting"
    /\ p \in Range(queue) \cup Range(carry) \cup Range(batch)
    /\ sub' = [sub EXCEPT ![p] = "timeout"]
    /\ queue' = Remove(queue, p)                                      \* G5 a withdrawn submission never runs
    /\ carry' = Remove(carry, p)
    /\ batch' = Remove(batch, p)
    /\ UNCHANGED <<st, wpc, work, cur, res, wblock, durable, lock, crashes>>

----------------------------------------------------------------------------
(* The run loop *)

Take ==
    /\ wpc = "collect" /\ st = "running" /\ work = <<>> /\ carry = <<>> /\ queue # <<>>
    /\ Len(batch) < MaxBatch                                          \* G10 a batch has at most MaxBatch items
    /\ LET p == Head(queue) IN
        IF batch = <<>> \/ Kind(p) = Kind(batch[1])                   \* G9 a batch is of one kind
        THEN batch' = Append(batch, p) /\ carry' = carry
        ELSE carry' = <<p>> /\ batch' = batch
    /\ queue' = Tail(queue)
    /\ UNCHANGED <<st, wpc, work, cur, res, wblock, sub, durable, lock, crashes>>

TakeCarry ==
    /\ wpc = "collect" /\ st = "running" /\ work = <<>> /\ batch = <<>> /\ carry # <<>>
    /\ batch' = carry /\ carry' = <<>>
    /\ UNCHANGED <<st, wpc, queue, work, cur, res, wblock, sub, durable, lock, crashes>>

BodyWants(b) == FALSE                                                 \* G6 a body is SQL only: it takes nothing

Begin ==
    /\ wpc = "collect" /\ work = <<>> /\ batch # <<>>
    /\ cur' = batch /\ batch' = <<>> /\ wpc' = "tx"
    /\ wblock' = BodyWants(batch)
    /\ UNCHANGED <<st, queue, carry, work, res, sub, durable, lock, crashes>>

BeginHalf ==
    /\ wpc = "collect" /\ work # <<>>
    /\ cur' = Head(work) /\ work' = Tail(work) /\ wpc' = "tx"
    /\ wblock' = BodyWants(Head(work))
    /\ UNCHANGED <<st, queue, carry, batch, res, sub, durable, lock, crashes>>

BodyGets ==
    /\ wpc = "tx" /\ wblock /\ lock = None
    /\ wblock' = FALSE
    /\ UNCHANGED <<st, wpc, queue, carry, batch, work, cur, res, sub, durable, lock, crashes>>

Commit ==
    /\ wpc = "tx" /\ ~wblock
    /\ Range(cur) \cap Bad = {}                                       \* G8 a batch with a failed Apply is rolled back
    /\ durable' = durable \cup Range(cur)
    /\ res' = "ok" /\ wpc' = "ack"
    /\ UNCHANGED <<st, queue, carry, batch, work, cur, wblock, sub, lock, crashes>>

Fail ==
    /\ wpc = "tx" /\ ~wblock
    /\ Range(cur) \cap Bad # {}
    /\ IF Len(cur) > 1                                                \* G7 a failed batch of several is split
       THEN LET h == Len(cur) \div 2 IN
            /\ work' = <<SubSeq(cur, 1, h), SubSeq(cur, h + 1, Len(cur))>> \o work
            /\ cur' = <<>> /\ wpc' = "collect" /\ res' = res
       ELSE res' = "err" /\ wpc' = "ack" /\ UNCHANGED <<work, cur>>
    /\ UNCHANGED <<st, queue, carry, batch, wblock, sub, durable, lock, crashes>>

BatchTimeout ==
    /\ Deadlines /\ TxDeadline /\ wpc = "tx"
    /\ res' = "timeout" /\ wpc' = "ack" /\ wblock' = FALSE
    /\ UNCHANGED <<st, queue, carry, batch, work, cur, sub, durable, lock, crashes>>

Ack ==
    /\ wpc = "ack"
    /\ sub' = [p \in Subs |-> IF p \in Range(cur) /\ sub[p] = "waiting" THEN res ELSE sub[p]]
    /\ cur' = <<>> /\ res' = "none" /\ wpc' = "collect"
    /\ UNCHANGED <<st, queue, carry, batch, work, wblock, durable, lock, crashes>>

DrainOne ==
    /\ st = "stopping" /\ wpc = "collect" /\ batch = <<>> /\ work = <<>>
    /\ carry \o queue # <<>>
    /\ LET p == Head(carry \o queue) IN
        sub' = [sub EXCEPT ![p] = IF @ = "waiting" THEN "stopped" ELSE @]
    /\ IF carry # <<>> THEN carry' = <<>> /\ queue' = queue
                       ELSE queue' = Tail(queue) /\ carry' = carry
    /\ UNCHANGED <<st, wpc, batch, work, cur, res, wblock, durable, lock, crashes>>

Exit ==
    /\ st = "stopping" /\ wpc = "collect"
    /\ batch = <<>> /\ work = <<>>                                    \* G12 the collected batch runs before the exit
    /\ carry = <<>>                                                   \* G4 the carried item is answered before the exit
    /\ queue = <<>>                                                   \* G3 the buffer is drained before the exit
    /\ \A p \in Subs : sub[p] # "putting"                             \* G2 the exit waits for in-flight submitters
    /\ st' = "stopped" /\ wpc' = "off"
    /\ UNCHANGED <<queue, carry, batch, work, cur, res, wblock, sub, durable, lock, crashes>>

----------------------------------------------------------------------------
(* The process dies and is started again: memory is lost, the catalog file is not. *)

Crash ==
    /\ crashes < MaxCrash
    /\ crashes' = crashes + 1
    /\ st' = "created" /\ wpc' = "off"
    /\ queue' = <<>> /\ carry' = <<>> /\ batch' = <<>> /\ work' = <<>> /\ cur' = <<>>
    /\ res' = "none" /\ wblock' = FALSE /\ lock' = None
    /\ sub' = [p \in Subs |-> IF sub[p] \in {"putting", "waiting"} THEN "lost" ELSE sub[p]]
    /\ UNCHANGED durable

Rest == st = "stopped" /\ UNCHANGED vars

LoopStep == Take \/ TakeCarry \/ Begin \/ BeginHalf \/ BodyGets \/ Commit \/ Fail \/ Ack \/ DrainOne \/ Exit

Next ==
    \/ Start \/ Stop \/ LoopStep \/ BatchTimeout \/ Crash \/ Rest
    \/ \E p \in Subs : Acquire(p) \/ Release(p) \/ SubmitBegin(p) \/ SubmitPut(p) \/ PutTimeout(p) \/ Withdraw(p)

Spec ==
    /\ Init /\ [][Next]_vars
    /\ WF_vars(LoopStep)
    /\ \A p \in Subs : WF_vars(SubmitPut(p)) /\ WF_vars(Release(p))

----------------------------------------------------------------------------
(* Checks *)

TypeOK ==
    /\ st \in {"created", "running", "stopping", "stopped"}
    /\ wpc \in {"off", "collect", "tx", "ack"}
    /\ queue \in Seq(Subs) /\ carry \in Seq(Subs) /\ batch \in Seq(Subs) /\ cur \in Seq(Subs)
    /\ work \in Seq(Seq(Subs))
    /\ res \in {"none", "ok", "err", "timeout"}
    /\ wblock \in BOOLEAN
    /\ sub \in [Subs -> {"idle", "putting", "waiting", "lost"} \cup Answered]
    /\ durable \subseteq Subs
    /\ lock \in Subs \cup {None}
    /\ crashes \in 0..MaxCrash

\* DESIGN 6.1: told ok, it is in the catalog; told anything else, it is not and never will be.
AnswerAgrees ==
    \A p \in Subs :
        /\ sub[p] = "ok" => p \in durable
        /\ sub[p] \in Answered \ {"ok"} => p \notin durable

\* Every accepted submission that has not been answered is somewhere the loop will find it.
WaitingIsHeld == \A p \in Subs : sub[p] = "waiting" => p \in InLoop

\* run-loop-exit: the loop is gone only when nobody waits for it.
NoOrphan == wpc = "off" => \A p \in Subs : sub[p] \notin {"putting", "waiting"}

LoopShape ==
    /\ wpc # "off" => st \in {"running", "stopping"}
    /\ st = "running" => wpc # "off"
    /\ (cur # <<>>) <=> (wpc \in {"tx", "ack"})
    /\ Len(carry) <= 1

OneKindPerBatch ==
    /\ \A i, j \in DOMAIN batch : Kind(batch[i]) = Kind(batch[j])
    /\ \A i, j \in DOMAIN cur : Kind(cur[i]) = Kind(cur[j])

BatchBounded == Len(batch) <= MaxBatch /\ Len(cur) <= MaxBatch

BadNeverDurable == durable \cap Bad = {}

ErrOnlyForBad == \A p \in Subs : sub[p] = "err" => p \in Bad

\* I-4, DESIGN 6.2: the writer waits for nothing while it holds the write transaction.
WriterIsLeaf == ~wblock

\* I-4 B, D: no cycle writer -> L -> its holder -> writer.
NoWaitCycle == ~(wblock /\ lock # None /\ sub[lock] = "waiting")

TableStep ==
    /\ \/ st' = st
       \/ st = "created" /\ st' = "running"
       \/ st = "running" /\ st' = "stopping"
       \/ st = "created" /\ st' = (IF Amend010 THEN "stopped" ELSE "stopping")
       \/ st = "stopping" /\ st' = "stopped" /\ \A p \in Subs : sub[p] \notin {"putting", "waiting"}
       \/ st' = "created" /\ crashes' = crashes + 1
    /\ \A p \in Subs :
        /\ sub[p] = "idle" /\ sub'[p] = "putting" => st = "running"
        /\ sub[p] = "idle" /\ sub'[p] = "notrunning" => st = "created"
        /\ sub[p] = "idle" /\ sub'[p] = "stopped" => st \in {"stopping", "stopped"}
    /\ durable' # durable =>
        st \in {"running", "stopping"} /\ st' = st /\ durable' = durable \cup Range(cur)
TableConformance == [][TableStep]_vars

\* DESIGN 6.1: "once it has started it runs to the end and the caller gets its result".
StartedRunsToEnd ==
    [][\A p \in Subs : sub[p] = "waiting" /\ p \in Range(cur) /\ sub'[p] \in Answered
                            => sub'[p] \in {"ok", "err"}]_vars

EveryAcceptedAnswered ==
    \A p \in Subs : (sub[p] \in {"putting", "waiting"}) ~> (sub[p] \in Answered)

StopEnds == (st = "stopping") ~> (st = "stopped")
=============================================================================
