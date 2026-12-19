------------------------------ MODULE AssetPipelineStage ------------------------------
\* One row of asset_pipeline_stages (the transcode stage of one asset), the
\* deliveries that run it, the artifact it publishes, and one client that
\* reads the web media URL of that asset in several range requests.
\*
\* migration/design/machines/asset-pipeline-stage.md (the table, E1 to E9),
\* migration/inputs/machines/asset-pipeline-stage.md (Guards, Writers),
\* DESIGN 6.1 (one write transaction per transition), 7.3 (the wake at the
\* earliest due instant), 9.5 (media), INV-69 (artifact identity).
\* Each action is one step of the implementation: one View, one writer
\* transaction, one artifact publish, one HTTP response, or one crash.
EXTENDS Naturals, FiniteSets

CONSTANTS
    Workers,       \* deliveries that can run at once
    Limit,         \* the failure that makes a generation terminal (5 in the design)
    MaxRequests,   \* E1 requests
    MaxRestarts,   \* E9
    MaxToggles,    \* E8: the asset leaves active (it may always return)
    MaxContent,    \* E8: the asset is repointed to another content object
    MaxPurges,     \* E7
    MaxBusy,       \* deliveries that end with nothing recorded (busy Repository, cancel, withdrawn submission)
    MaxReads       \* range requests of the one reader

VARIABLES
    asset,     \* "active" | "inactive" | "purged"
    content,   \* assets.content_id: which content object the asset points to
    des,       \* desired_version; 0 = no row
    src,       \* source_content_id of the row (the fence); 0 = no row
    app,       \* applied_version
    term,      \* terminal_error IS NOT NULL
    appBy,     \* history: the generation the run that set app was started for
    fd,        \* failure row: the desired_version it was recorded for; 0 = no failure row
    fn,        \* failure row: failure_count
    fhot,      \* failure row: retry_after is in the future
    sleeping,  \* the deriver skipped the stage as not yet due and waits
    wk,        \* per delivery: pc, the generation, fence and failure count it read, its result
    artifact,  \* per content object, the transcode artifact at its identity: 0 = no file, else the generation whose run wrote the bytes
    env,       \* what is left of each bound
    rd         \* the reader: the URL it holds, the representations its reads were served from, reads so far

vars == <<asset, content, des, src, app, term, appBy, fd, fn, fhot, sleeping, wk, artifact, env, rd>>
row  == <<des, src, app, term, appBy>>
frow == <<fd, fn, fhot>>

Contents == 1..(1 + MaxContent)
Idle == [pc |-> "idle", d |-> 0, c |-> 0, prev |-> 0, res |-> "none"]

FailCurrent == des > 0 /\ fd = des                 \* the failure row matches the row (PF:37-43)
CurCount    == IF FailCurrent THEN fn ELSE 0

\* The derivation of the States table, in its order.
StateOf(d, a, t, cur, hot) ==
    IF d = 0 THEN "none"
    ELSE IF a >= d THEN "applied"
    ELSE IF t THEN "terminal"
    ELSE IF cur /\ hot THEN "backing_off"
    ELSE "pending"
State == StateOf(des, app, term, FailCurrent, fhot)

Init ==
    /\ asset = "active" /\ content = 1
    /\ des = 0 /\ src = 0 /\ app = 0 /\ term = FALSE /\ appBy = 0
    /\ fd = 0 /\ fn = 0 /\ fhot = FALSE
    /\ sleeping = FALSE
    /\ wk = [w \in Workers |-> Idle]
    /\ artifact = [c \in Contents |-> 0]
    /\ env = [req |-> MaxRequests, restart |-> MaxRestarts, toggle |-> MaxToggles, content |-> MaxContent,
              purge |-> MaxPurges, busy |-> MaxBusy]
    /\ rd = [url |-> "unpinned", seen |-> {}, n |-> 0]

-----------------------------------------------------------------------------
\* E1 request_stage: one writer transaction (RequestAssetStagesTx).
Request ==
    /\ env.req > 0
    /\ asset # "purged"
    /\ des' = des + 1
    /\ src' = content            \* the upsert takes the asset's content as the fence (PC:81)
    /\ term' = FALSE                                                     \* G6 a request clears terminal_error
    /\ sleeping' = FALSE          \* the commit wakes the deriver (6.1); the failure row no longer matches
    /\ env' = [env EXCEPT !.req = @ - 1]
    /\ UNCHANGED <<asset, content, app, appBy, frow, wk, artifact, rd>>

\* A delivery starts: the handler's one View (ReadAssetExecutionState) and its
\* pre-checks.  Two deliveries of one generation may both start (the ledger's
\* uniqueness is not relied on: specs/queue-job/).
Start(w) ==
    /\ wk[w].pc = "idle"
    /\ asset = "active" /\ src = content
    /\ State = "pending"          \* Current, and not before retry_after (the delivery snoozes)
    /\ ~sleeping                  \* a delivery was derived
    /\ wk' = [wk EXCEPT ![w] = [pc |-> "running", d |-> des, c |-> src, prev |-> CurCount, res |-> "none"]]
    /\ UNCHANGED <<asset, content, row, frow, sleeping, artifact, env, rd>>

\* The run itself, outside the writer: output made, or an error.
Work(w) ==
    /\ wk[w].pc = "running"
    /\ \/ wk' = [wk EXCEPT ![w].pc = "made"]
       \/ \E r \in {"retriable", "unsupported"} : wk' = [wk EXCEPT ![w].pc = "failed", ![w].res = r]
    /\ UNCHANGED <<asset, content, row, frow, sleeping, artifact, env, rd>>

\* A delivery ends at any point and records nothing: a busy Repository or a
\* cancel during the run (PFA:37-45), a deadline before the publish, a
\* submission withdrawn from the writer's queue (6.1).  One crash point each.
Drop(w) ==
    /\ env.busy > 0
    /\ wk[w].pc # "idle"
    /\ wk' = [wk EXCEPT ![w] = Idle]
    /\ env' = [env EXCEPT !.busy = @ - 1]
    /\ UNCHANGED <<asset, content, row, frow, sleeping, artifact, rd>>

\* ArtifactFS.Publish: one call, not in the catalog.
Publish(w) ==
    /\ wk[w].pc = "made"
    /\ artifact' = [artifact EXCEPT ![wk[w].c] = IF @ = 0 THEN wk[w].d ELSE @]   \* G8 create or adopt, never overwrite (INV-69)
    /\ wk' = [wk EXCEPT ![w].pc = "published"]
    /\ UNCHANGED <<asset, content, row, frow, sleeping, env, rd>>

\* E2 stage_success: one writer transaction.
CommitSuccess(w) ==
    /\ wk[w].pc = "published"                                            \* G7 the row is written after the publish step
    /\ IF /\ des > 0                  \* (none): stale
          /\ des = wk[w].d /\ src = wk[w].c                              \* G2 fence: the generation the run was started for
          /\ app < des                \* applied: duplicate
       THEN /\ app' = des /\ term' = FALSE /\ appBy' = wk[w].d
            /\ sleeping' = FALSE
            /\ UNCHANGED <<des, src>>
       ELSE UNCHANGED <<row, sleeping>>
    /\ wk' = [wk EXCEPT ![w] = Idle]
    /\ UNCHANGED <<asset, content, frow, artifact, env, rd>>

\* E3, E4, E5: one writer transaction (applyAssetFailure).
CommitFailure(w) ==
    /\ wk[w].pc = "failed"
    /\ LET current == /\ asset = "active" /\ content = src
                      /\ des > 0 /\ des = wk[w].d /\ src = wk[w].c
                      /\ app < des                                       \* G4 Current: applied_version < desired_version
                      /\ ~term
           cas == CurCount = wk[w].prev                                  \* G3 PreviousFailures = stored count
           n == CurCount + 1
           terminal == \/ wk[w].res = "unsupported"
                       \/ n >= Limit                                     \* G5 the last failure of the budget is terminal
       IN IF current /\ cas
          THEN /\ fd' = des /\ fn' = n /\ fhot' = TRUE
               /\ term' = terminal
               /\ sleeping' = ~terminal   \* the pass woken by this commit skips the stage until retry_after
               /\ UNCHANGED <<des, src, app, appBy>>
          ELSE UNCHANGED <<row, frow, sleeping>>
    /\ wk' = [wk EXCEPT ![w] = Idle]
    /\ UNCHANGED <<asset, content, artifact, env, rd>>

\* E6 cooldown_elapsed: the wall clock passes retry_after.  No write, no commit, no signal.
Cooldown ==
    /\ fhot
    /\ fhot' = FALSE
    /\ UNCHANGED <<asset, content, row, fd, fn, sleeping, wk, artifact, env, rd>>

\* DESIGN 7.3: the deriver's wait ends at the earliest due instant.
DueWakeArmed == TRUE                                                     \* G9 wait deadline = min(DeriverIdle, earliest due)
DueWake ==
    /\ DueWakeArmed
    /\ sleeping
    /\ State # "backing_off"
    /\ sleeping' = FALSE
    /\ UNCHANGED <<asset, content, row, frow, wk, artifact, env, rd>>

\* E7 asset_purged: FK cascade, one transaction.
Purge ==
    /\ env.purge > 0
    /\ asset # "purged"
    /\ asset' = "purged"
    /\ des' = 0 /\ src' = 0 /\ app' = 0 /\ term' = FALSE /\ appBy' = 0
    /\ fd' = 0 /\ fn' = 0 /\ fhot' = FALSE
    /\ sleeping' = FALSE
    /\ env' = [env EXCEPT !.purge = @ - 1]
    /\ UNCHANGED <<content, wk, artifact, rd>>

\* E8: no write to the row.
Deactivate ==
    /\ env.toggle > 0
    /\ asset = "active"
    /\ asset' = "inactive"
    /\ env' = [env EXCEPT !.toggle = @ - 1]
    /\ UNCHANGED <<content, row, frow, sleeping, wk, artifact, rd>>
Reactivate ==
    /\ asset = "inactive"
    /\ asset' = "active"
    /\ UNCHANGED <<content, row, frow, sleeping, wk, artifact, env, rd>>
\* The asset is repointed to another content object (legacy RepointAssetContent:
\* UPDATE assets SET content_id).  The row keeps its fence until the next request.
ContentChange ==
    /\ env.content > 0
    /\ asset # "purged"
    /\ content' = content + 1
    /\ env' = [env EXCEPT !.content = @ - 1]
    /\ UNCHANGED <<asset, row, frow, sleeping, wk, artifact, rd>>

\* E9 restart: the ledger is empty, every running delivery is gone, no row is
\* touched; the first pass derives what is due and waits for the rest.
Restart ==
    /\ env.restart > 0
    /\ wk' = [w \in Workers |-> Idle]
    /\ sleeping' = (State = "backing_off")
    /\ env' = [env EXCEPT !.restart = @ - 1]
    /\ UNCHANGED <<asset, content, row, frow, artifact, rd>>

-----------------------------------------------------------------------------
\* The reader (I-3, DESIGN 9.5).
\* The web representation is the artifact at the identity of the asset's
\* content (legacy assetfiles.OpenVariant: the file exists or it does not).
WebServable == artifact[content] # 0

\* The URL without `variant`: 307, no-store, to the pinned URL.
Redirect ==
    /\ rd.url = "unpinned"
    /\ asset # "purged"
    /\ rd' = [rd EXCEPT !.url = IF WebServable THEN "web" ELSE "original"]
    /\ UNCHANGED <<asset, content, row, frow, sleeping, wk, artifact, env>>

Variant == rd.url                                                        \* G1 the handler serves the variant the URL names
\* One range request on the URL the reader holds.
Read ==
    /\ rd.url # "unpinned"
    /\ rd.n < MaxReads
    /\ asset # "purged"
    /\ LET served == IF Variant = "web"
                     THEN (IF WebServable THEN {<<"web", content, artifact[content]>>} ELSE {})   \* else refused, no bytes
                     ELSE {<<"original", content, 0>>}
       IN rd' = [rd EXCEPT !.seen = @ \cup served, !.n = @ + 1]
    /\ UNCHANGED <<asset, content, row, frow, sleeping, wk, artifact, env>>

-----------------------------------------------------------------------------
Next ==
    \/ Request \/ Cooldown \/ DueWake \/ Purge \/ Deactivate \/ Reactivate \/ ContentChange \/ Restart
    \/ Redirect \/ Read
    \/ \E w \in Workers : Start(w) \/ Work(w) \/ Drop(w) \/ Publish(w) \/ CommitSuccess(w) \/ CommitFailure(w)

Fairness ==
    /\ WF_vars(Cooldown) /\ WF_vars(DueWake) /\ WF_vars(Reactivate)
    /\ \A w \in Workers :
         /\ WF_vars(Start(w)) /\ WF_vars(Work(w)) /\ WF_vars(Publish(w))
         /\ WF_vars(CommitSuccess(w)) /\ WF_vars(CommitFailure(w))

Spec == Init /\ [][Next]_vars /\ Fairness

-----------------------------------------------------------------------------
TypeOK ==
    /\ asset \in {"active", "inactive", "purged"} /\ content \in Contents
    /\ des \in 0..MaxRequests /\ app \in 0..MaxRequests /\ appBy \in 0..MaxRequests
    /\ src \in {0} \cup Contents
    /\ term \in BOOLEAN /\ fhot \in BOOLEAN /\ sleeping \in BOOLEAN
    /\ fd \in 0..MaxRequests /\ fn \in Nat
    /\ wk \in [Workers -> [pc : {"idle", "running", "made", "published", "failed"}, d : 0..MaxRequests,
                           c : {0} \cup Contents, prev : Nat, res : {"none", "retriable", "unsupported"}]]
    /\ artifact \in [Contents -> 0..MaxRequests]
    /\ rd.url \in {"unpinned", "web", "original"} /\ rd.n \in 0..MaxReads

\* The CHECK of the table (MIG:216-217) and the derivation of `terminal`.
RowShape ==
    /\ app <= des
    /\ des = 0 <=> src = 0
    /\ des = 0 => ~term
    /\ term => app < des

\* A generation is applied only by a run that was started for it.
AppliedWasRun == app > 0 => appBy = app

\* INV-68: a generation that can still run has budget left.
Budget == State \in {"pending", "backing_off"} => CurCount < Limit

\* INV-69: the row is activated after the publish step.
AppliedMeansPublished == (des > 0 /\ app = des) => artifact[src] # 0

\* The deriver never forgets a stage that is backing off, and waits only for one.
BackoffSleeps == State = "backing_off" => sleeping

\* I-3 as migration/inputs/incidents.md states it: all reads of one reader are
\* served from one representation.  Fails when the asset is repointed
\* (migration/amendments/009.md); holds with MaxContent = 0.
OneRepresentation == Cardinality(rd.seen) <= 1

\* I-3 in the form that holds: one representation per content object.
OneRepresentationPerContent ==
    \A c \in Contents : Cardinality({s \in rd.seen : s[2] = c}) <= 1

\* The table: no step takes the row along an arrow the table does not have.
Arrows ==
    {<<"none", "none">>, <<"none", "pending">>}
    \cup ({"pending", "backing_off"} \X {"pending", "backing_off", "applied", "terminal", "none"})
    \cup ({"applied"} \X {"applied", "pending", "none"})
    \cup ({"terminal"} \X {"terminal", "pending", "applied", "none"})
Arrow(s, t) == <<s, t>> \in Arrows
StageTable == [][Arrow(State, State')]_vars

\* Column E1: a request leaves every state for pending.
RequestReopens == [][des' > des => State' = "pending"]_vars

\* The failure count of a generation rises by one, and only from the count the
\* recording run read when it started (AF:43-45).
OneFailurePerRun ==
    [][(des' = des /\ CurCount' # CurCount) =>
         \E w \in Workers : /\ wk[w].pc = "failed" /\ wk'[w].pc = "idle"
                            /\ wk[w].prev = CurCount /\ CurCount' = CurCount + 1]_vars

\* INV-68 and I-5 C: with no periodic pass, every generation of an asset that
\* stays active ends applied or terminal.
Settles == <>[](asset = "active" /\ des > 0 /\ src = content => app = des \/ term)
=============================================================================
