--------------------------- MODULE UploadOperationStatus ---------------------------
\* The derived status of an upload, upload.OperationStatus(receipt, listable),
\* as its readers see it: the status stream of DESIGN 9.5 (one View per
\* receipt, the operations event, the done event, the wait on
\* catalog.Changed) and one client that is told "completed" and then lists
\* the library.  The writers of its inputs run between any two steps: the
\* ingest receipt (operation-receipt), the first analyze of an asset
\* (asset-pipeline-stage), trash and restore (asset-lifecycle), and the
\* structural merge of two media items (asset-stack).  Aimed at incident I-7.
\* One action is one transaction, one View, one event written, or one wait.
EXTENDS Naturals, FiniteSets

CONSTANTS NUploads,       \* uploads 1..NUploads: one receipt and one asset each
          Foreign,        \* uploads whose staging commit belongs to another user
          Req,            \* the receipt ids the stream was opened with
          MaxRestores,    \* returns of an asset to active (asset-lifecycle)
          MaxMerges,      \* structural merges of two media items (asset-stack)
          SharedLatch     \* TRUE: another waiter can consume catalog.Changed (amendment 002)

Uploads == 1..NUploads

VARIABLES receipt,        \* [upload -> "none" | "pending" | "completed" | "failed"]
          asset,          \* [upload -> "none" | "active" | "inactive"] (trashed or missing)
          fact,           \* [upload -> BOOLEAN] the asset's first analyze applied, stopped or failed once (set once)
          item,           \* [upload -> media item] the media item that holds the asset
          primary,        \* [media item -> upload] its primary asset
          restores, merges,
          sig,            \* the stream's latch of catalog.Changed
          pc,             \* stream: "closed", "read", "derive", "send", "check", "wait", "done"
          todo,           \* ids of this pass not yet read
          snap,           \* what the last View returned: [u, r, l]
          resp,           \* the response under construction
          sent,           \* the last operations event
          rSince, sSince, \* what happened to an upload since the View behind resp, behind sent
          browse,         \* the client's list after it was told: "unread", "present", "absent", "hidden"
          bwhy            \* sSince at that list

cat   == <<receipt, asset, fact, item, primary, restores, merges>>
strm  == <<pc, todo, snap, resp, sent>>
since == <<rSince, sSince>>
cli   == <<browse, bwhy>>
vars  == <<cat, sig, strm, since, cli>>

Max(S) == CHOOSE x \in S : \A y \in S : y <= x

Owned(u) == u \notin Foreign                                         \* G5 the View joins the staging commit's owner
Row(u) == IF receipt[u] = "none" \/ ~Owned(u) THEN "none" ELSE receipt[u]

InactiveListed(u) == asset[u] # "active"                             \* G8 a gone or inactive asset reads as listed (E5)
Listable(u) == InactiveListed(u) \/ fact[primary[item[u]]]

\* upload.OperationStatus(receipt, listable): the only producer of the API status.
OperationStatus(r, l) ==
    IF r = "none" THEN "none"
    ELSE IF r = "failed" THEN "failed"
    ELSE IF r = "completed" /\ l                                     \* G1 completed only when listed
         THEN "completed"
         ELSE "pending"

Status(u) == OperationStatus(Row(u), Listable(u))

Present(s, u) == s[u] # "none"                                       \* G3 a requested id that is left out is not terminal
AllTerminal(s) == \A u \in Req : Present(s, u) /\ s[u] # "pending"   \* G4 every requested receipt

Notified == pc \notin {"closed", "done"}        \* a commit raises catalog.Changed; the latch exists while the stream does

NoSnap == [u |-> 0, r |-> "none", l |-> FALSE]

Init ==
    /\ receipt = [u \in Uploads |-> "none"] /\ asset = [u \in Uploads |-> "none"]
    /\ fact = [u \in Uploads |-> FALSE]
    /\ item = [u \in Uploads |-> u] /\ primary = [i \in Uploads |-> i]
    /\ restores = 0 /\ merges = 0 /\ sig = FALSE
    /\ pc = "closed" /\ todo = {} /\ snap = NoSnap
    /\ resp = [u \in Uploads |-> "none"] /\ sent = [u \in Uploads |-> "none"]
    /\ rSince = [u \in Uploads |-> {}] /\ sSince = [u \in Uploads |-> {}]
    /\ browse = [u \in Uploads |-> "unread"] /\ bwhy = [u \in Uploads |-> {}]

-----------------------------------------------------------------------------
\* The writers.  Each is one writer transaction; its commit raises the signal.

\* The primary asset of every media item after a change: the preferred active
\* component (the old query: jpeg_original first), here the highest upload.
RePick(it, as) ==
    [i \in Uploads |->
        LET act == {u \in Uploads : it[u] = i /\ as[u] = "active"}
        IN  IF act = {} THEN primary[i] ELSE Max(act)]

\* Remember, for the client's excuse, what this step did to each upload.
Mark(it, pr, returned) ==
    LET m == [u \in Uploads |->
                 (IF pr[it[u]] # primary[item[u]] THEN {"primary"} ELSE {})
                 \cup (IF u = returned THEN {"restored"} ELSE {})]
    IN  /\ rSince' = [u \in Uploads |-> rSince[u] \cup m[u]]
        /\ sSince' = [u \in Uploads |-> sSince[u] \cup m[u]]

Commit(u) ==
    /\ receipt[u] = "none"
    /\ receipt' = [receipt EXCEPT ![u] = "pending"]
    /\ sig' = Notified
    /\ UNCHANGED <<asset, fact, item, primary, restores, merges, strm, since, cli>>

\* Ingest job, first transaction: asset, media item, stage requests.
IngestCreate(u) ==
    /\ receipt[u] = "pending" /\ asset[u] = "none"
    /\ asset' = [asset EXCEPT ![u] = "active"]
    /\ sig' = Notified
    /\ UNCHANGED <<receipt, fact, item, primary, restores, merges, strm, since, cli>>

\* Ingest job, second transaction: the receipt is settled.
SettleOk(u) ==
    /\ receipt[u] = "pending" /\ asset[u] # "none"
    /\ receipt' = [receipt EXCEPT ![u] = "completed"]
    /\ sig' = Notified
    /\ UNCHANGED <<asset, fact, item, primary, restores, merges, strm, since, cli>>

\* The staging commit was quarantined: the receipt is settled failed.
SettleFailed(u) ==
    /\ receipt[u] = "pending" /\ asset[u] = "none"
    /\ receipt' = [receipt EXCEPT ![u] = "failed"]
    /\ sig' = Notified
    /\ UNCHANGED <<asset, fact, item, primary, restores, merges, strm, since, cli>>

\* The first analyze of the asset applies, stops, or records a failure row.
Analyze(u) ==
    /\ asset[u] = "active" /\ ~fact[u]
    /\ fact' = [fact EXCEPT ![u] = TRUE]
    /\ sig' = Notified                                               \* G6 every commit raises catalog.Changed (6.1)
    /\ UNCHANGED <<receipt, asset, item, primary, restores, merges, strm, since, cli>>

Trash(u) ==
    /\ asset[u] = "active"
    /\ asset' = [asset EXCEPT ![u] = "inactive"]
    /\ primary' = RePick(item, asset')
    /\ Mark(item, primary', 0)
    /\ sig' = Notified
    /\ UNCHANGED <<receipt, fact, item, restores, merges, strm, cli>>

Restore(u) ==
    /\ asset[u] = "inactive" /\ restores < MaxRestores
    /\ asset' = [asset EXCEPT ![u] = "active"]
    /\ restores' = restores + 1
    /\ primary' = RePick(item, asset')
    /\ Mark(item, primary', u)
    /\ sig' = Notified
    /\ UNCHANGED <<receipt, fact, item, merges, strm, cli>>

\* Structural merge (asset-stack): the components of media item s move to t.
Merge(s, t) ==
    /\ s # t /\ merges < MaxMerges
    /\ \E u \in Uploads : item[u] = s /\ asset[u] = "active"
    /\ \E u \in Uploads : item[u] = t /\ asset[u] = "active"
    /\ item' = [u \in Uploads |-> IF item[u] = s THEN t ELSE item[u]]
    /\ merges' = merges + 1
    /\ primary' = RePick(item', asset)
    /\ Mark(item', primary', 0)
    /\ sig' = Notified
    /\ UNCHANGED <<receipt, asset, fact, restores, strm, cli>>

\* Another waiter of catalog.Changed consumes the wake (amendment 002).
Steal ==
    /\ SharedLatch /\ sig
    /\ sig' = FALSE
    /\ UNCHANGED <<cat, strm, since, cli>>

-----------------------------------------------------------------------------
\* The stream (DESIGN 9.5; the old loop is uploads.go:526-557).

Open ==
    /\ pc = "closed"
    /\ pc' = "read" /\ todo' = Req                                   \* G7 a stream reads before its first wait
    /\ sig' = FALSE
    /\ UNCHANGED <<cat, snap, resp, sent, since, cli>>

\* One View: the receipt row, its owner and the listable fact in one snapshot.
View(u) ==
    /\ pc = "read" /\ u \in todo
    /\ snap' = [u |-> u, r |-> Row(u), l |-> Listable(u)]
    /\ rSince' = [rSince EXCEPT ![u] = {}]
    /\ pc' = "derive"
    /\ UNCHANGED <<cat, sig, todo, resp, sent, sSince, cli>>

\* The pure function, on what that View returned.
Derive ==
    /\ pc = "derive"
    /\ resp' = [resp EXCEPT ![snap.u] = OperationStatus(snap.r, snap.l)]     \* G2 both facts from the one View
    /\ todo' = todo \ {snap.u}
    /\ pc' = IF todo' = {} THEN "send" ELSE "read"
    /\ snap' = NoSnap
    /\ UNCHANGED <<cat, sig, sent, since, cli>>

\* The operations event: the client is told.
Send ==
    /\ pc = "send"
    /\ sent' = resp /\ sSince' = rSince
    /\ browse' = [u \in Uploads |-> "unread"] /\ bwhy' = [u \in Uploads |-> {}]
    /\ pc' = "check"
    /\ UNCHANGED <<cat, sig, todo, snap, resp, rSince>>

\* The done event, with the response just sent; the stream ends.
Done ==
    /\ pc = "check" /\ AllTerminal(sent)
    /\ pc' = "done"
    /\ UNCHANGED <<cat, sig, todo, snap, resp, sent, since, cli>>

Park ==
    /\ pc = "check" /\ ~AllTerminal(sent)
    /\ pc' = "wait"
    /\ UNCHANGED <<cat, sig, todo, snap, resp, sent, since, cli>>

\* Signal.Wait returns: the latch is consumed and every id is read again.
\* The expiry of StreamIdle is no action: the model has to end without it.
Wake ==
    /\ pc = "wait" /\ sig
    /\ sig' = FALSE
    /\ pc' = "read" /\ todo' = Req
    /\ UNCHANGED <<cat, snap, resp, sent, since, cli>>

\* The client, told "completed" for u, lists the library: one View.
Browse(u) ==
    /\ sent[u] = "completed" /\ browse[u] = "unread"
    /\ browse' = [browse EXCEPT ![u] =
                     IF asset[u] # "active" THEN "hidden"
                     ELSE IF fact[primary[item[u]]] THEN "present" ELSE "absent"]
    /\ bwhy' = [bwhy EXCEPT ![u] = sSince[u]]
    /\ UNCHANGED <<cat, sig, strm, since>>

Writers(u) == Commit(u) \/ IngestCreate(u) \/ SettleOk(u) \/ SettleFailed(u) \/ Analyze(u)
              \/ Trash(u) \/ Restore(u)

Next == \/ \E u \in Uploads : Writers(u) \/ View(u) \/ Browse(u)
        \/ \E s, t \in Uploads : Merge(s, t)
        \/ Steal \/ Open \/ Derive \/ Send \/ Done \/ Park \/ Wake

Spec == /\ Init /\ [][Next]_vars
        /\ \A u \in Uploads : WF_vars(IngestCreate(u)) /\ WF_vars(SettleOk(u)) /\ WF_vars(Analyze(u))
        /\ \A u \in Uploads : WF_vars(View(u))
        /\ WF_vars(Derive) /\ WF_vars(Send) /\ WF_vars(Done) /\ WF_vars(Park) /\ WF_vars(Wake)

-----------------------------------------------------------------------------
StatusSet == {"none", "pending", "completed", "failed"}
Causes == {"restored", "primary"}

TypeOK ==
    /\ receipt \in [Uploads -> StatusSet]
    /\ asset \in [Uploads -> {"none", "active", "inactive"}]
    /\ fact \in [Uploads -> BOOLEAN]
    /\ item \in [Uploads -> Uploads] /\ primary \in [Uploads -> Uploads]
    /\ restores \in 0..MaxRestores /\ merges \in 0..MaxMerges
    /\ sig \in BOOLEAN
    /\ pc \in {"closed", "read", "derive", "send", "check", "wait", "done"}
    /\ todo \subseteq Req
    /\ snap.u \in 0..NUploads /\ snap.r \in StatusSet /\ snap.l \in BOOLEAN
    /\ resp \in [Uploads -> StatusSet] /\ sent \in [Uploads -> StatusSet]
    /\ rSince \in [Uploads -> SUBSET Causes] /\ sSince \in [Uploads -> SUBSET Causes]
    /\ browse \in [Uploads -> {"unread", "present", "absent", "hidden"}]
    /\ bwhy \in [Uploads -> SUBSET Causes]

Unlisted(u) == sent[u] = "completed" /\ browse[u] = "absent"

\* INV-12 as written (I-7): told "completed", the client finds the item listed.
CompleteMeansListed == \A u \in Uploads : ~Unlisted(u)
\* INV-12 as amendment 007 (a) words it: unless the asset returned to active since.
CompleteMeansListedUnlessRestored == \A u \in Uploads : Unlisted(u) => "restored" \in bwhy[u]
\* INV-12 as far as it holds: or the primary asset of its media item changed since.
CompleteMeansListedUnlessMoved == \A u \in Uploads : Unlisted(u) => bwhy[u] # {}

\* done is sent only when every requested receipt was reported and terminal.
DoneCoversRequest == pc = "done" => \A u \in Req : sent[u] \in {"completed", "failed"}
\* Another user's receipt is never reported; a set it shortened never ends the stream.
ForeignOmitted == \A u \in Foreign : resp[u] = "none" /\ sent[u] = "none"
ShortenedNeverDone == (Req \cap Foreign # {}) => pc # "done"

\* A stream that waits with no wake pending has told the client the current status.
NoLostWake == (pc = "wait" /\ ~sig) => \A u \in Req : sent[u] = Status(u)

Settled(u) == Status(u) \in {"completed", "failed"}
Returned(u) == asset[u] = "inactive" /\ asset'[u] = "active"
PrimaryMoved(u) == primary'[item'[u]] # primary[item[u]]

\* upload-operation-status as written: completed and failed are terminal.
StatusTerminal == [][\A u \in Uploads : Settled(u) => Status(u)' = Status(u)]_vars
\* As amendment 007 (a) words it: except in the step that returns the asset to active.
StatusTerminalUnlessRestored ==
    [][\A u \in Uploads : (Settled(u) /\ ~Returned(u)) => Status(u)' = Status(u)]_vars
\* As far as it holds: every arrow of the table, and completed -> pending only
\* in a step that returns the asset to active or changes its item's primary.
StatusTable ==
    [][\A u \in Uploads : Status(u)' # Status(u) =>
          \/ Status(u) = "none" /\ Status(u)' = "pending"
          \/ Status(u) = "pending" /\ Status(u)' \in {"completed", "failed"}
          \/ Status(u) = "completed" /\ Status(u)' = "pending" /\ (Returned(u) \/ PrimaryMoved(u))]_vars

\* The stream ends with done when every requested receipt is the caller's and exists.
EventuallyDone ==
    (pc # "closed" /\ \A u \in Req : Owned(u) /\ receipt[u] # "none") ~> (pc = "done")
=============================================================================
