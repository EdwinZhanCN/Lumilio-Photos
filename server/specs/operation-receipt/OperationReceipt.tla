------------------------------ MODULE OperationReceipt ------------------------------
\* One upload: its ingest receipt (operation-receipt), the first analyze stage
\* of its asset (asset-pipeline-stage, stage analyze), the status the API
\* derives from both (upload-operation-status), and one client that reads the
\* status and then lists the library.  Aimed at incident I-7.
\* One action is one transaction, one View, or one crash point.
EXTENDS Naturals

CONSTANTS MaxRedeliver,   \* redeliveries of the ingest job (crash, duplicate)
          MaxReprocess,   \* stage requests after the first (reprocess, retry)
          MaxFails,       \* retriable analyze failures per generation
          MaxRestores     \* returns of the asset to active (asset-lifecycle)

VARIABLES receipt,        \* catalog_operation_receipts.state, "none" for no row
          asset,          \* "none", "active", "inactive" (trashed or missing)
          stage,          \* analyze row: "none", "pending", "applied", "terminal"
          everApplied,    \* applied_version > 0
          fails,          \* current failure rows of the analyze stage
          fact,           \* the set-once fact column behind browsestore.listable (INV-14)
          quar,           \* the staging commit is quarantined
          job,            \* ingest delivery: "idle", "created", "done"
          redel, repro, restores,
          seen,           \* the client's last status read
          browse,         \* the client's list after it: "unread", "present", "absent", "hidden"
          restoredSince   \* the asset returned to active after the last status read

vars == <<receipt, asset, stage, everApplied, fails, fact, quar, job, redel, repro,
          restores, seen, browse, restoredSince>>

MetaRead == fact                                                     \* G2 the fact is set once
StatusListable == asset # "active" \/ MetaRead                       \* G4 a gone or inactive asset reads as listed
Settleable == receipt = "pending"                                    \* G3 UPDATE ... WHERE state='pending'

\* upload.OperationStatus(receipt, listable): the only producer of the API status.
Status ==
    IF receipt = "none" THEN "none"
    ELSE IF receipt = "failed" THEN "failed"
    ELSE IF receipt = "completed" /\ StatusListable                  \* G1 completed only when listed
         THEN "completed"
         ELSE "pending"

Init ==
    /\ receipt = "none" /\ asset = "none" /\ stage = "none"
    /\ everApplied = FALSE /\ fails = 0 /\ fact = FALSE /\ quar = FALSE
    /\ job = "idle" /\ redel = 0 /\ repro = 0 /\ restores = 0
    /\ seen = "none" /\ browse = "unread" /\ restoredSince = FALSE

\* The upload commit transaction.
Commit ==
    /\ receipt = "none"
    /\ receipt' = "pending"
    /\ UNCHANGED <<asset, stage, everApplied, fails, fact, quar, job, redel, repro,
                   restores, seen, browse, restoredSince>>

\* The staging commit is quarantined (environment; the design does not say when).
Quarantine ==
    /\ receipt # "none" /\ ~quar
    /\ quar' = TRUE
    /\ UNCHANGED <<receipt, asset, stage, everApplied, fails, fact, job, redel, repro,
                   restores, seen, browse, restoredSince>>

\* Ingest job, first transaction: asset, media item, stage requests.
IngestCreate ==
    /\ job = "idle" /\ receipt # "none" /\ ~quar
    /\ job' = "created"
    /\ IF asset = "none"
       THEN asset' = "active" /\ stage' = "pending"
       ELSE UNCHANGED <<asset, stage>>
    /\ UNCHANGED <<receipt, everApplied, fails, fact, quar, redel, repro, restores,
                   seen, browse, restoredSince>>

\* Ingest job, second transaction: the coordinator settles the receipt.
SettleOk ==
    /\ job = "created"
    /\ job' = "done"
    /\ receipt' = IF Settleable THEN "completed" ELSE receipt
    /\ UNCHANGED <<asset, stage, everApplied, fails, fact, quar, redel, repro, restores,
                   seen, browse, restoredSince>>

\* Ingest job found the staging commit quarantined.
SettleTerminal ==
    /\ job = "idle" /\ receipt # "none" /\ quar
    /\ job' = "done"
    /\ receipt' = IF Settleable THEN "failed" ELSE receipt
    /\ UNCHANGED <<asset, stage, everApplied, fails, fact, quar, redel, repro, restores,
                   seen, browse, restoredSince>>

\* Crash between the two transactions, or a duplicate delivery after the second.
Redeliver ==
    /\ job \in {"created", "done"} /\ redel < MaxRedeliver
    /\ job' = "idle" /\ redel' = redel + 1
    /\ UNCHANGED <<receipt, asset, stage, everApplied, fails, fact, quar, repro,
                   restores, seen, browse, restoredSince>>

Runnable == asset = "active" /\ stage = "pending"

AnalyzeApply ==
    /\ Runnable
    /\ stage' = "applied" /\ everApplied' = TRUE /\ fact' = TRUE
    /\ UNCHANGED <<receipt, asset, fails, quar, job, redel, repro, restores, seen,
                   browse, restoredSince>>

AnalyzeFail ==
    /\ Runnable /\ fails < MaxFails
    /\ fails' = fails + 1
    /\ fact' = TRUE                                                  \* G5 a first failure sets the fact
    /\ UNCHANGED <<receipt, asset, stage, everApplied, quar, job, redel, repro,
                   restores, seen, browse, restoredSince>>

AnalyzeTerminal ==
    /\ Runnable
    /\ stage' = "terminal" /\ fact' = TRUE
    /\ UNCHANGED <<receipt, asset, everApplied, fails, quar, job, redel, repro,
                   restores, seen, browse, restoredSince>>

Analyze == AnalyzeApply \/ AnalyzeFail \/ AnalyzeTerminal

\* A new stage request: desired + 1, terminal error cleared, failure rows no longer current.
Reprocess ==
    /\ stage # "none" /\ repro < MaxReprocess
    /\ stage' = "pending" /\ fails' = 0 /\ repro' = repro + 1
    /\ UNCHANGED <<receipt, asset, everApplied, fact, quar, job, redel, restores,
                   seen, browse, restoredSince>>

Trash ==
    /\ asset = "active"
    /\ asset' = "inactive"
    /\ UNCHANGED <<receipt, stage, everApplied, fails, fact, quar, job, redel, repro,
                   restores, seen, browse, restoredSince>>

Restore ==
    /\ asset = "inactive" /\ restores < MaxRestores
    /\ asset' = "active" /\ restores' = restores + 1 /\ restoredSince' = TRUE
    /\ UNCHANGED <<receipt, stage, everApplied, fails, fact, quar, job, redel, repro,
                   seen, browse>>

\* The client reads the status: one View.
Poll ==
    /\ seen' = Status /\ browse' = "unread" /\ restoredSince' = FALSE
    /\ UNCHANGED <<receipt, asset, stage, everApplied, fails, fact, quar, job, redel,
                   repro, restores>>

\* The client, told "completed", lists the library: one View.
Browse ==
    /\ seen = "completed" /\ browse = "unread"
    /\ browse' = IF asset # "active" THEN "hidden"
                 ELSE IF MetaRead THEN "present" ELSE "absent"
    /\ UNCHANGED <<receipt, asset, stage, everApplied, fails, fact, quar, job, redel,
                   repro, restores, seen, restoredSince>>

Next == \/ Commit \/ Quarantine \/ IngestCreate \/ SettleOk \/ SettleTerminal \/ Redeliver
        \/ Analyze \/ Reprocess \/ Trash \/ Restore \/ Poll \/ Browse

Spec == /\ Init /\ [][Next]_vars
        /\ WF_vars(IngestCreate) /\ WF_vars(SettleOk) /\ WF_vars(SettleTerminal)
        /\ WF_vars(Analyze)

-----------------------------------------------------------------------------
TypeOK ==
    /\ receipt \in {"none", "pending", "completed", "failed"}
    /\ asset \in {"none", "active", "inactive"}
    /\ stage \in {"none", "pending", "applied", "terminal"}
    /\ everApplied \in BOOLEAN /\ fact \in BOOLEAN /\ quar \in BOOLEAN
    /\ fails \in 0..MaxFails
    /\ job \in {"idle", "created", "done"}
    /\ redel \in 0..MaxRedeliver /\ repro \in 0..MaxReprocess /\ restores \in 0..MaxRestores
    /\ seen \in {"none", "pending", "completed", "failed"}
    /\ browse \in {"unread", "present", "absent", "hidden"}
    /\ restoredSince \in BOOLEAN

\* INV-12 as written (I-7): told "completed", the client finds the item listed.
CompleteMeansListed == ~(seen = "completed" /\ browse = "absent")
\* INV-12 as far as it holds: unless the asset returned to active in between.
CompleteMeansListedUnlessRestored ==
    ~(seen = "completed" /\ browse = "absent" /\ ~restoredSince)

\* INV-14: listed once the first analyze applied, stopped, or failed once.
ListedOnceAttempted == (everApplied \/ stage = "terminal" \/ fails > 0) => fact

\* operation-receipt, every cell: (none) -> pending -> completed | failed.
ReceiptTable ==
    [][receipt' # receipt =>
          \/ receipt = "none" /\ receipt' = "pending"
          \/ receipt = "pending" /\ receipt' \in {"completed", "failed"}]_vars

Settled == Status \in {"completed", "failed"}
\* upload-operation-status as written: completed and failed are terminal.
StatusTerminal == [][Settled => Status' = Status]_vars
\* As far as it holds: except in the step that returns the asset to active.
StatusTerminalUnlessRestored ==
    [][(Settled /\ ~(asset = "inactive" /\ asset' = "active")) => Status' = Status]_vars

\* The status stream ends: every upload reads completed or failed.
EventuallyDone == (receipt # "none") ~> Settled
=============================================================================
