----------------------------- MODULE AgentRun -----------------------------
(* The machine `agent-run` (migration/design/machines/agent-run.md): the
   runs of one agent thread, as the statements `FinishRun`, `CancelRun` and
   the resume handler will be made of, with what they share: the thread row
   (agent-thread-status), the activation column (agent-run-activation), the
   cancel handles (agent-run-registry), the SSE handler and its drain
   goroutine (agent-chat-stream), the agent library's iterator, one pending
   effect (agent-pending-effect), the checkpoint (agent-checkpoint), and the
   process dying at any step.

   One action is one atomic step: one statement or one writer transaction,
   one call of the registry cell, one event of the iterator, or the crash.
   Citations: S = legacy server/internal/agent/core/agent_service.go,
   Q = legacy server/internal/catalog/repo/queries/agent.sql,
   H = legacy server/internal/api/agent/stream.go. *)
EXTENDS Naturals, FiniteSets

CONSTANTS
    Runs,        \* run ids; a new run takes the smallest unused one
    Resumers,    \* resume requests that can run side by side: "a" approves, any other rejects
    MaxChat,     \* POST /agent/chat requests
    MaxResume,   \* POST /agent/chat/resume requests
    MaxCancel,   \* POST /agent/chat/cancel requests (one in flight at a time)
    MaxDisc,     \* SSE clients that go away
    MaxErr,      \* iterator errors and setup failures (event C)
    MaxIntr,     \* interrupts (a confirmation-gated tool)
    MaxCrash,    \* crashes
    Amend055,    \* migration/amendments/055.md: the cleanup of a finish is in its transaction, and only for the run the thread was bound to
    Amend056,    \* migration/amendments/056.md, remedy a: a resumed iterator runs no tool before its run is activated
    Amend057     \* migration/amendments/057.md: recovery finishes a cancel_requested run with a committed effect `completed`

VARIABLES
    st,     \* agent_runs.status per run ("none": no row)
    act,    \* agent_runs.activation_state per run
    th,     \* the thread row: status and active_run_id (0 = NULL)
    eff,    \* the thread's effect: status, the run that prepared it, executing_run_id
    ckpt,   \* the checkpoint row: the run whose interrupt wrote it (0 = absent)
    known,  \* run ids a client has been sent (the first run_status event)
    n,      \* counters of the bounds
    reg,    \* memory: the registry entry per run
    it,     \* memory: the iterator per run
    tool,   \* memory: what a resumed iterator's tool still has to do
    str,    \* memory: the SSE handler per run
    call,   \* memory: a CancelRun / FinishRun in flight per caller (0 = the cancel handler, r = the stream of run r)
    chat,   \* memory: the chat handler
    rs,     \* memory: the resume handlers
    boot    \* TRUE between a crash and the end of startup step 6

disk == <<st, act, th, eff, ckpt, known>>
mem  == <<reg, it, tool, str, call, chat, rs>>
vars == <<st, act, th, eff, ckpt, known, n, reg, it, tool, str, call, chat, rs, boot>>

Live     == {"running", "cancel_requested", "awaiting_confirmation"}
Terminal == {"cancelled", "completed", "failed"}
Ended    == {"done", "intr", "err", "cerr"}
Callers  == Runs \cup {0}
Idle     == [pc |-> "idle", run |-> 0, want |-> "none"]
RsIdle   == [pc |-> "idle", old |-> 0, new |-> 0]
Dec(j)   == IF j = "a" THEN "approve" ELSE "reject"
Free     == {r \in Runs : st[r] = "none"}
NextId   == CHOOSE r \in Free : \A q \in Free : r <= q
ThSt(w)  == IF w \in {"awaiting_confirmation", "cancelled", "failed"} THEN w ELSE "completed"   \* Q:96-103
Committed(r) == eff.st = "committed" /\ eff.exec = r                                            \* Q:244-252

Init ==
    /\ st = [r \in Runs |-> "none"] /\ act = [r \in Runs |-> "none"]
    /\ th = [status |-> "active", run |-> 0]
    /\ eff = [st |-> "none", by |-> 0, exec |-> 0]
    /\ ckpt = 0 /\ known = {}
    /\ n = [chats |-> 0, resume |-> 0, cancel |-> 0, disc |-> 0, err |-> 0, intr |-> 0, crash |-> 0]
    /\ reg = [r \in Runs |-> "absent"] /\ it = [r \in Runs |-> "off"]
    /\ tool = [r \in Runs |-> "none"] /\ str = [r \in Runs |-> "off"]
    /\ call = [k \in Callers |-> Idle]
    /\ chat = [pc |-> "idle", run |-> 0]
    /\ rs = [j \in Resumers |-> RsIdle]
    /\ boot = FALSE

\* ---------------------------------------------------------------- chat
\* S:299-303: the pre-check on the thread and the INSERT (status running,
\* activation active).  The partial unique index refuses a second live run.
ChatInsert ==
    /\ ~boot /\ chat.pc = "idle" /\ n.chats < MaxChat /\ Free # {}
    /\ th.run = 0
    /\ ~\E q \in Runs : act[q] = "active" /\ st[q] \in Live
    /\ LET r == NextId IN
        /\ st' = [st EXCEPT ![r] = "running"] /\ act' = [act EXCEPT ![r] = "active"]
        /\ chat' = [pc |-> "bind", run |-> r]
    /\ n' = [n EXCEPT !.chats = @ + 1]
    /\ UNCHANGED <<th, eff, ckpt, known, reg, it, tool, str, call, rs, boot>>

\* S:230-245, :304-312: bind, or finish the record `failed`.
ChatBind ==
    /\ chat.pc = "bind"
    /\ LET r == chat.run IN
        IF th.run = 0
        THEN /\ th' = [status |-> "active", run |-> r]
             /\ chat' = [chat EXCEPT !.pc = "start"]
             /\ UNCHANGED <<st, act>>
        ELSE /\ st' = [st EXCEPT ![r] = "failed"] /\ act' = [act EXCEPT ![r] = "terminal"]
             /\ chat' = [pc |-> "idle", run |-> 0]
             /\ UNCHANGED th
    /\ UNCHANGED <<eff, ckpt, known, n, reg, it, tool, str, call, rs, boot>>

\* S:350-352, H:55-58: runner.Run, Register, the stream starts and sends the id.
ChatStart ==
    /\ chat.pc = "start"
    /\ LET r == chat.run IN
        /\ it' = [it EXCEPT ![r] = "live"] /\ reg' = [reg EXCEPT ![r] = "registered"]
        /\ str' = [str EXCEPT ![r] = "loop"] /\ known' = known \cup {r}
    /\ chat' = [pc |-> "idle", run |-> 0]
    /\ UNCHANGED <<st, act, th, eff, ckpt, n, tool, call, rs, boot>>

\* S:336-341: buildAgent fails: FinishRun("failed"), no stream (event C, setup failure).
ChatSetupFail ==
    /\ chat.pc = "start" /\ n.err < MaxErr
    /\ LET r == chat.run IN
        /\ call' = [call EXCEPT ![r] = [pc |-> "f_del", run |-> r, want |-> "failed"]]
        /\ str' = [str EXCEPT ![r] = "fin"]
    /\ chat' = [pc |-> "idle", run |-> 0]
    /\ n' = [n EXCEPT !.err = @ + 1]
    /\ UNCHANGED <<disk, reg, it, tool, rs, boot>>

\* ------------------------------------------------------------ iterator
\* A resumed iterator runs the confirmed tool first: Effects.Commit or
\* Effects.Reject, one transaction (effect_runtime.go:131-137, :139-307).
ItTool(r) ==
    /\ it[r] = "live" /\ tool[r] \in {"approve", "reject"}
    /\ Amend056 => act[r] = "active"                                         \* G10 no tool before activation (amendment 056)
    /\ eff' = IF tool[r] = "approve"
              THEN IF eff.st = "pending" /\ eff.exec = 0 THEN [eff EXCEPT !.st = "committed", !.exec = r] ELSE eff
              ELSE IF eff.st = "pending" THEN [eff EXCEPT !.st = "rejected"] ELSE eff
    /\ tool' = [tool EXCEPT ![r] = "ran"]
    /\ UNCHANGED <<st, act, th, ckpt, known, n, reg, it, str, call, chat, rs, boot>>

\* A confirmation-gated tool: the effect is prepared, the library saves the
\* checkpoint, the iterator ends (events N then K of agent-chat-stream).
ItInterrupt(r) ==
    /\ it[r] = "live" /\ tool[r] = "none" /\ n.intr < MaxIntr
    /\ eff' = [st |-> "pending", by |-> r, exec |-> 0]
    /\ ckpt' = r
    /\ it' = [it EXCEPT ![r] = "intr"]
    /\ n' = [n EXCEPT !.intr = @ + 1]
    /\ UNCHANGED <<st, act, th, known, reg, tool, str, call, chat, rs, boot>>

ItDone(r) ==
    /\ it[r] = "live" /\ tool[r] \in {"none", "ran"}
    /\ it' = [it EXCEPT ![r] = "done"]
    /\ UNCHANGED <<disk, n, reg, tool, str, call, chat, rs, boot>>

ItErr(r) ==
    /\ it[r] = "live" /\ tool[r] \in {"none", "ran"} /\ n.err < MaxErr
    /\ it' = [it EXCEPT ![r] = "err"]
    /\ n' = [n EXCEPT !.err = @ + 1]
    /\ UNCHANGED <<disk, reg, tool, str, call, chat, rs, boot>>

\* The cancel func was called (registry `cancel_flagged`): adk.CancelError.
ItCancelAck(r) ==
    /\ it[r] = "live" /\ reg[r] = "flagged"
    /\ it' = [it EXCEPT ![r] = "cerr"]
    /\ UNCHANGED <<disk, n, reg, tool, str, call, chat, rs, boot>>

\* -------------------------------------------------------------- stream
\* H:154-162, :174-183: the loop sees the end of the iterator and calls finish.
StreamEnd(r) ==
    /\ str[r] = "loop" /\ it[r] \in Ended
    /\ call' = [call EXCEPT ![r] = [pc |-> "f_del", run |-> r,
                  want |-> CASE it[r] = "done" -> "completed"
                             [] it[r] = "intr" -> "awaiting_confirmation"
                             [] it[r] = "err"  -> "failed"
                             [] it[r] = "cerr" -> "cancelled"]]
    /\ str' = [str EXCEPT ![r] = "fin"]
    /\ UNCHANGED <<disk, n, reg, it, tool, chat, rs, boot>>

\* H:113-116: the client is gone: CancelRun, then the drain goroutine.
Disconnect(r) ==
    /\ str[r] = "loop" /\ n.disc < MaxDisc
    /\ call' = [call EXCEPT ![r] = [pc |-> "c_req", run |-> r, want |-> "cancelled"]]
    /\ str' = [str EXCEPT ![r] = "cancel"]
    /\ n' = [n EXCEPT !.disc = @ + 1]
    /\ UNCHANGED <<disk, reg, it, tool, chat, rs, boot>>

\* H:117-125: the drain goroutine finishes `cancelled` when the iterator closed.
DrainEnd(r) ==
    /\ str[r] = "drain"
    /\ it[r] \in Ended                                                       \* G6 the drain waits for the iterator
    /\ call' = [call EXCEPT ![r] = [pc |-> "f_del", run |-> r, want |-> "cancelled"]]
    /\ str' = [str EXCEPT ![r] = "dfin"]
    /\ UNCHANGED <<disk, n, reg, it, tool, chat, rs, boot>>

\* ------------------------------------------------- CancelRun, FinishRun
\* What a call's return does to the handler that made it.
StrRet(k) == IF k \in Runs THEN [str EXCEPT ![k] = IF @ = "cancel" THEN "drain" ELSE "closed"] ELSE str

CancelStart(r) ==
    /\ ~boot /\ call[0].pc = "idle" /\ r \in known /\ n.cancel < MaxCancel
    /\ call' = [call EXCEPT ![0] = [pc |-> "c_req", run |-> r, want |-> "cancelled"]]
    /\ n' = [n EXCEPT !.cancel = @ + 1]
    /\ UNCHANGED <<disk, reg, it, tool, str, chat, rs, boot>>

\* Q:67-76 RequestAgentRunCancel; S:443-451 when it matches no row.
CReq(k) ==
    /\ call[k].pc = "c_req"
    /\ LET r == call[k].run IN
        IF st[r] \in Live
        THEN /\ st' = [st EXCEPT ![r] = IF st[r] = "running"                  \* G3 only a running run becomes cancel_requested
                                        THEN "cancel_requested" ELSE @]
             /\ call' = [call EXCEPT ![k].pc = "c_reg"]
             /\ UNCHANGED str
        ELSE /\ call' = [call EXCEPT ![k] = Idle] /\ str' = StrRet(k)
             /\ UNCHANGED st
    /\ UNCHANGED <<act, th, eff, ckpt, known, n, reg, it, tool, chat, rs, boot>>

\* S:454-466: the registry's RequestCancel; no handle: FinishRun("cancelled").
CReg(k) ==
    /\ call[k].pc = "c_reg"
    /\ LET r == call[k].run IN
        IF reg[r] # "absent"
        THEN /\ reg' = [reg EXCEPT ![r] = "flagged"]
             /\ call' = [call EXCEPT ![k] = Idle] /\ str' = StrRet(k)
        ELSE /\ call' = [call EXCEPT ![k].pc = "f_del"]
             /\ UNCHANGED <<reg, str>>
    /\ UNCHANGED <<disk, n, it, tool, chat, rs, boot>>

\* S:470: FinishRun's first statement.
FDel(k) ==
    /\ call[k].pc = "f_del"
    /\ reg' = [reg EXCEPT ![call[k].run] = "absent"]                         \* G4 the handle goes first
    /\ call' = [call EXCEPT ![k].pc = IF call[k].want = "cancelled" THEN "f_chk" ELSE "f_tx"]
    /\ UNCHANGED <<disk, n, it, tool, str, chat, rs, boot>>

\* S:471-481: a cancel after a committed effect finishes `completed`.
FChk(k) ==
    /\ call[k].pc = "f_chk"
    /\ call' = [call EXCEPT ![k].pc = "f_tx",
                            ![k].want = IF Committed(call[k].run) THEN "completed" ELSE "cancelled"]   \* G5 cancelled-after-commit is completed
    /\ UNCHANGED <<disk, n, reg, it, tool, str, chat, rs, boot>>

\* What a finish clears: S:510-513 (completed, failed), S:521-530 (cancelled).
CleanEff(w)  == IF w = "cancelled" /\ eff.st = "pending" THEN [eff EXCEPT !.st = "cancelled"] ELSE eff

\* S:483-503: FinishAgentRun and FinishAgentThread in one transaction.
FTx(k) ==
    /\ call[k].pc = "f_tx"
    /\ LET r == call[k].run
           \* agent-checkpoint `absent x A`: a run that ends awaiting without a checkpoint is finished failed
           w == IF call[k].want = "awaiting_confirmation" /\ ckpt = 0 THEN "failed" ELSE call[k].want
           runOk == st[r] \notin Terminal                                    \* G1 a terminal run is not finished again (Q:94)
           thOk  == th.run = r                                               \* G2 only the thread bound to this run (Q:111)
       IN /\ st'  = IF runOk THEN [st EXCEPT ![r] = w] ELSE st
          /\ act' = IF runOk /\ w \in Terminal THEN [act EXCEPT ![r] = "terminal"] ELSE act
          /\ th'  = IF thOk THEN [status |-> ThSt(w), run |-> IF w = "awaiting_confirmation" THEN r ELSE 0] ELSE th
          /\ IF Amend055
             THEN LET clean == w \in Terminal
                               /\ thOk                                       \* G9 cleanup only for the run the thread was bound to (amendment 055)
                  IN /\ eff'  = IF clean THEN CleanEff(w) ELSE eff
                     /\ ckpt' = IF clean THEN 0 ELSE ckpt
                     /\ call' = [call EXCEPT ![k] = Idle] /\ str' = StrRet(k)
             ELSE /\ UNCHANGED <<eff, ckpt>>
                  /\ IF w \in Terminal
                     THEN call' = [call EXCEPT ![k].pc = "f_clean", ![k].want = w] /\ UNCHANGED str
                     ELSE call' = [call EXCEPT ![k] = Idle] /\ str' = StrRet(k)
    /\ UNCHANGED <<known, n, reg, it, tool, chat, rs, boot>>

\* As written (Amend055 = FALSE): the statements after the transaction.
FClean(k) ==
    /\ call[k].pc = "f_clean"
    /\ eff' = CleanEff(call[k].want) /\ ckpt' = 0
    /\ call' = [call EXCEPT ![k] = Idle] /\ str' = StrRet(k)
    /\ UNCHANGED <<st, act, th, known, n, reg, it, tool, chat, rs, boot>>

\* -------------------------------------------------------------- resume
\* S:355-365: the thread must be awaiting; the prepared run row.
RsBegin(j) ==
    /\ ~boot /\ rs[j].pc = "idle" /\ n.resume < MaxResume /\ Free # {}
    /\ th.status = "awaiting_confirmation" /\ th.run # 0
    /\ LET r == NextId IN
        /\ st' = [st EXCEPT ![r] = "running"] /\ act' = [act EXCEPT ![r] = "prepared_resume"]
        /\ rs' = [rs EXCEPT ![j] = [pc |-> "accept", old |-> th.run, new |-> r]]
    /\ n' = [n EXCEPT !.resume = @ + 1]
    /\ UNCHANGED <<th, eff, ckpt, known, reg, it, tool, str, call, chat, boot>>

\* S:383-394: ResumeWithParams reads the checkpoint; the iterator starts.
RsAccept(j) ==
    /\ rs[j].pc = "accept"
    /\ LET r == rs[j].new IN
        IF ckpt # 0
        THEN /\ it' = [it EXCEPT ![r] = "live"] /\ tool' = [tool EXCEPT ![r] = Dec(j)]
             /\ rs' = [rs EXCEPT ![j].pc = "trans"]
             /\ UNCHANGED <<st, act>>
        ELSE /\ st' = [st EXCEPT ![r] = "failed"] /\ act' = [act EXCEPT ![r] = "terminal"]
             /\ rs' = [rs EXCEPT ![j] = RsIdle]
             /\ UNCHANGED <<it, tool>>
    /\ UNCHANGED <<th, eff, ckpt, known, n, reg, str, call, chat, boot>>

\* S:248-296 transitionAwaitingRun (event G), then Register and the stream;
\* S:399-409 when it loses: the iterator is cancelled, the record `failed`.
RsTransition(j) ==
    /\ rs[j].pc = "trans"
    /\ LET o == rs[j].old
           r == rs[j].new
           ok == /\ st[o] = "awaiting_confirmation" /\ act[o] = "active"
                 /\ st[r] = "running" /\ act[r] = "prepared_resume"
                 /\ th.run = o
       IN IF ok
          THEN /\ st' = [st EXCEPT ![o] = "completed"]
               /\ act' = [act EXCEPT ![o] = "terminal", ![r] = "active"]
               /\ th' = [status |-> "active", run |-> r]
               /\ reg' = [reg EXCEPT ![r] = "registered"] /\ str' = [str EXCEPT ![r] = "loop"]
               /\ known' = known \cup {r}
               /\ UNCHANGED <<it, tool>>
          ELSE /\ st' = [st EXCEPT ![r] = "failed"] /\ act' = [act EXCEPT ![r] = "terminal"]
               /\ it' = [it EXCEPT ![r] = "off"] /\ tool' = [tool EXCEPT ![r] = "none"]
               /\ UNCHANGED <<th, reg, str, known>>
    /\ rs' = [rs EXCEPT ![j] = RsIdle]
    /\ UNCHANGED <<eff, ckpt, n, call, chat, boot>>

\* ------------------------------------------------------ crash, startup
Crash ==
    /\ n.crash < MaxCrash
    /\ n' = [n EXCEPT !.crash = @ + 1]
    /\ reg' = [r \in Runs |-> "absent"] /\ it' = [r \in Runs |-> "off"]
    /\ tool' = [r \in Runs |-> "none"] /\ str' = [r \in Runs |-> "off"]
    /\ call' = [k \in Callers |-> Idle]
    /\ chat' = [pc |-> "idle", run |-> 0]
    /\ rs' = [j \in Resumers |-> RsIdle]
    /\ boot' = TRUE
    /\ UNCHANGED disk

\* DESIGN 8.2 step 6 (running x H, cancel_requested x H; agent-run-activation
\* x restart; agent-thread-status x H), before the router is bound.  The
\* effect and the checkpoint stay (agent-pending-effect x H, agent-checkpoint x H).
Settled(r) ==
    CASE st[r] = "running" -> "failed"
      [] st[r] = "cancel_requested" -> IF Amend057 /\ Committed(r) THEN "completed" ELSE "cancelled"
      [] OTHER -> st[r]

Recover ==
    /\ boot
    /\ LET left == {r \in Runs : st[r] \in {"running", "cancel_requested"}}     \* G8 startup settles what a dead process left
           b == th.run
           unbind == b # 0
                     /\ b \in left                                           \* G7 only the thread of a run that is settled
       IN /\ st' = [r \in Runs |-> IF r \in left THEN Settled(r) ELSE st[r]]
          /\ act' = [r \in Runs |-> IF r \in left THEN "terminal" ELSE act[r]]
          /\ th' = IF unbind THEN [status |-> ThSt(Settled(b)), run |-> 0] ELSE th
    /\ boot' = FALSE
    /\ UNCHANGED <<eff, ckpt, known, n, mem>>

\* ---------------------------------------------------------------- spec
Progress ==
    \/ ChatBind \/ ChatStart \/ Recover
    \/ \E r \in Runs : ItTool(r) \/ ItDone(r) \/ StreamEnd(r) \/ DrainEnd(r)
    \/ \E k \in Callers : CReq(k) \/ CReg(k) \/ FDel(k) \/ FChk(k) \/ FTx(k) \/ FClean(k)
    \/ \E j \in Resumers : RsAccept(j) \/ RsTransition(j)

Next ==
    \/ Progress
    \/ ChatInsert \/ ChatSetupFail \/ Crash
    \/ \E r \in Runs : ItInterrupt(r) \/ ItErr(r) \/ ItCancelAck(r) \/ Disconnect(r) \/ CancelStart(r)
    \/ \E j \in Resumers : RsBegin(j)

Spec     == Init /\ [][Next]_vars
LiveSpec == Spec /\ WF_vars(Progress)

\* -------------------------------------------------------------- checks
TypeOK ==
    /\ st \in [Runs -> Live \cup Terminal \cup {"none"}]
    /\ act \in [Runs -> {"none", "prepared_resume", "active", "terminal"}]
    /\ th \in [status : {"active", "awaiting_confirmation", "completed", "cancelled", "failed"}, run : Runs \cup {0}]
    /\ eff \in [st : {"none", "pending", "committed", "rejected", "cancelled"}, by : Runs \cup {0}, exec : Runs \cup {0}]
    /\ ckpt \in Runs \cup {0} /\ known \subseteq Runs
    /\ reg \in [Runs -> {"absent", "registered", "flagged"}]
    /\ it \in [Runs -> {"off", "live"} \cup Ended]
    /\ tool \in [Runs -> {"none", "approve", "reject", "ran"}]
    /\ str \in [Runs -> {"off", "loop", "fin", "cancel", "drain", "dfin", "closed"}]
    /\ call \in [Callers -> [pc : {"idle", "c_req", "c_reg", "f_del", "f_chk", "f_tx", "f_clean"},
                             run : Runs \cup {0}, want : Live \cup Terminal \cup {"none"}]]
    /\ chat \in [pc : {"idle", "bind", "start"}, run : Runs \cup {0}]
    /\ rs \in [Resumers -> [pc : {"idle", "accept", "trans"}, old : Runs \cup {0}, new : Runs \cup {0}]]
    /\ boot \in BOOLEAN

\* The partial unique index idx_agent_runs_one_active_thread.
OneLive == Cardinality({r \in Runs : act[r] = "active" /\ st[r] \in Live}) <= 1

\* agent-run-activation beside agent-run: terminal together; prepared only while running.
ActMatches ==
    \A r \in Runs : /\ (st[r] = "none") = (act[r] = "none")
                    /\ (st[r] \in Terminal) = (act[r] = "terminal")
                    /\ act[r] = "prepared_resume" => st[r] = "running"

\* agent-thread-status beside agent-run: the thread names its one live run,
\* and is awaiting exactly when that run is.
ThreadBinding ==
    /\ th.run # 0 => act[th.run] = "active" /\ st[th.run] \in Live
    /\ (th.status = "awaiting_confirmation") = (th.run # 0 /\ st[th.run] = "awaiting_confirmation")
    /\ \A r \in Runs : act[r] = "active" /\ st[r] \in Live
                       => th.run = r \/ (chat.pc = "bind" /\ chat.run = r) \/ boot

\* agent-run-registry: a handle only for a run that executes.
RegistryLive == \A r \in Runs : reg[r] # "absent" => st[r] \in {"running", "cancel_requested"}

\* questions.md A8: no run is left executing with nothing that will finish it.
Owned(r) == \/ chat.pc # "idle" /\ chat.run = r
            \/ \E j \in Resumers : rs[j].pc # "idle" /\ rs[j].new = r
            \/ str[r] \in {"loop", "fin", "cancel", "drain", "dfin"}
NoOrphan == ~boot => \A r \in Runs : st[r] \in {"running", "cancel_requested"} => Owned(r)

\* An awaiting thread can be resumed: its checkpoint is its run's (amendment 055).
AwaitingHasCheckpoint == th.status = "awaiting_confirmation" => ckpt = th.run

\* With the gate of amendment 056 the effect of an awaiting run is still pending.
AwaitingPending ==
    Amend056 /\ th.status = "awaiting_confirmation" /\ eff.by = th.run => eff.st = "pending"

\* A run that reads `cancelled` neither executed nor prepared an effect that
\* is committed (the note of the input: cancelled-after-commit is completed).
CancelledNotApplied ==
    \A r \in Runs : st[r] = "cancelled" => ~(eff.st = "committed" /\ (eff.exec = r \/ eff.by = r))

\* The table: every change of agent_runs.status is one of its cells.
Cell(a, b) ==
    \/ a = b
    \/ a = "none" /\ b = "running"
    \/ a = "running" /\ b \in {"cancel_requested", "awaiting_confirmation"} \cup Terminal
    \/ a = "cancel_requested" /\ b \in {"awaiting_confirmation"} \cup Terminal
    \/ a = "awaiting_confirmation" /\ b \in {"cancelled", "completed"}
ActCell(a, b) ==
    \/ a = b
    \/ a = "none" /\ b \in {"prepared_resume", "active"}
    \/ a = "prepared_resume" /\ b \in {"active", "terminal"}
    \/ a = "active" /\ b = "terminal"
Conformance ==
    [][\A r \in Runs : Cell(st[r], st'[r]) /\ ActCell(act[r], act'[r])]_vars

\* Liveness: a run does not stay running or cancel_requested.
Settles == \A r \in Runs : (st[r] \in {"running", "cancel_requested"}) ~> (st[r] \notin {"running", "cancel_requested"})
=============================================================================
