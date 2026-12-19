------------------------- MODULE RepositoryStagingCommit -------------------------
\* The machine repository-staging-commit (migration/design/machines/repository-staging-commit.md):
\* one row of repository_staging_commits under its writers.  One action is one View, one write
\* transaction, one look at the disk, one file operation or one crash point.  README.md has the
\* map from actions to cells, the readings taken, and the receipts.
EXTENDS Naturals, FiniteSets

CONSTANTS
    Attempts,     \* goroutines that can run one materialize attempt (an ingest delivery's handler)
    Dedup,        \* DESIGN 7.2: one active ingest delivery per commit in a generation
    Fence,        \* DESIGN 6.1: an abandoned goroutine holds a stopped writer (and a closed reader)
    Amend101,     \* amendments/101.md: catalog evidence is read before a verdict of quarantine
    Amend102,     \* amendments/102.md: a move that finds the staging gone looks at the target again
    Amend103,     \* amendments/103.md: an attempt that finds no row settles the receipt
    BadMedia,     \* the staged file's name and type do not validate (unsupported_media)
    WithSweep, WithScan, WithDelete,
    MaxCrash, MaxRestart, MaxFail, MaxOther, MaxStage, MaxTrash

VARIABLES
    \* the row (survives a crash)
    st, tgt, sp, fc,
    \* other catalog facts: the ingest receipt; the entry (and asset) recorded at an inbox path
    rc, ent,
    \* the Repository tree
    stage,        \* work/uploads/<session>/<name>
    failed,       \* quarantine/uploads/<session>/<name>
    disk,         \* the inbox paths
    trash,        \* the commit's bytes are in .lumilio/trash
    recov,        \* quarantine/recovery/<receipt>/work/...
    tampered,     \* ghost: the staging bytes were changed from outside
    old,          \* the staging is idle for longer than the sweep's hour
    \* memory of an attempt
    pc, ab, prev, lt, sx, code,
    \* the upload request, the sweep, startup
    cpc, spc, keep, boot,
    nCrash, nRestart, nFail, nOther, nStage, nTrash,
    \* ghosts: the table event of the last step, and whether it was taken (wrote the row)
    ev, took

row == <<st, tgt, sp, fc>>
cat == <<rc, ent>>
fs  == <<stage, failed, disk, trash, recov, tampered, old>>
loc == <<pc, ab, prev, lt, sx, code>>
oth == <<cpc, spc, keep, boot>>
cnt == <<nCrash, nRestart, nFail, nOther, nStage, nTrash>>
vars == <<row, cat, fs, loc, oth, cnt, ev, took>>

Paths   == {"p1", "p2"}
Pending == {"prepared", "committing", "committed"}
States  == {"none", "prepared", "committing", "committed", "quarantined", "completed", "deleted"}
Codes   == {"", "unsupported_media", "staging_content_changed", "target_conflict", "source_missing",
            "staging_commit_failed", "commit_missing"}
Events  == {"none", "create", "claim", "set-target", "mark-on-disk", "complete", "quarantine",
            "crash-restart", "repository-deleted", "external"}
Pcs     == {"idle", "view", "claim", "resolve", "settgt", "retgt", "open", "inspect", "evid", "rmstage",
            "move", "unlink", "mark", "verify", "activate", "complete", "rcok", "qmove", "qtx", "rcfail"}
CatalogPcs == {"view", "claim", "settgt", "retgt", "evid", "mark", "activate", "complete", "rcok", "qtx",
               "rcfail"}

\* The table, cell by cell: <<state, event, state after>> of every cell with an outcome `-> state`.
Allowed ==
    {<<"none", "create", "prepared">>}
    \cup {<<s, "claim", "committing">> : s \in Pending}
    \cup {<<s, "set-target", s>> : s \in {"prepared", "committing"}}
    \cup {<<s, "mark-on-disk", "committed">> : s \in Pending}
    \cup {<<s, "complete", "completed">> : s \in {"committing", "committed", "completed"}}
    \cup {<<s, "quarantine", "quarantined">> : s \in Pending}
    \cup {<<s, "crash-restart", s>> : s \in States}
    \cup {<<s, "repository-deleted", "deleted">> : s \in States}
    \cup {<<s, "external", s>> : s \in States}

\* ResolveInboxPath: the first free name; the last candidate is not checked (contract 3.3, `uuid`).
Pick == IF disk["p1"] = "none" THEN "p1" ELSE "p2"

Can(a) == ~(Fence /\ ab[a])                                                     \* F1

Ghost(e, t) == ev' = e /\ took' = t
Goto(a, q)  == pc' = [pc EXCEPT ![a] = q]
End(a) ==
    /\ pc' = [pc EXCEPT ![a] = "idle"]
    /\ ab' = [ab EXCEPT ![a] = FALSE]
    /\ prev' = [prev EXCEPT ![a] = "none"]
    /\ lt' = [lt EXCEPT ![a] = "none"]
    /\ sx' = [sx EXCEPT ![a] = FALSE]
    /\ code' = [code EXCEPT ![a] = ""]

Init ==
    /\ st = "none" /\ tgt = "none" /\ sp = "work" /\ fc = ""
    /\ rc = "none" /\ ent = [p \in Paths |-> "none"]
    /\ stage = "none" /\ failed = "none" /\ disk = [p \in Paths |-> "none"]
    /\ trash = FALSE /\ recov = "none" /\ tampered = FALSE /\ old = FALSE
    /\ pc = [a \in Attempts |-> "idle"] /\ ab = [a \in Attempts |-> FALSE]
    /\ prev = [a \in Attempts |-> "none"] /\ lt = [a \in Attempts |-> "none"]
    /\ sx = [a \in Attempts |-> FALSE] /\ code = [a \in Attempts |-> ""]
    /\ cpc = "none" /\ spc = "idle" /\ keep = FALSE /\ boot = FALSE
    /\ nCrash = 0 /\ nRestart = 0 /\ nFail = 0 /\ nOther = 0 /\ nStage = 0 /\ nTrash = 0
    /\ ev = "none" /\ took = FALSE

-----------------------------------------------------------------------------
\* The upload request: the staged bytes are durable, then one transaction creates the row and
\* the pending ingest receipt (operation-receipt E1).
CStage ==
    /\ cpc = "none" /\ ~boot
    /\ cpc' = "staged" /\ stage' = "good" /\ old' = FALSE
    /\ Ghost("none", FALSE)
    /\ UNCHANGED <<row, cat, failed, disk, trash, recov, tampered, loc, spc, keep, boot, cnt>>

CCreate ==
    /\ cpc = "staged" /\ ~boot /\ st = "none"
    /\ cpc' = "done" /\ st' = "prepared" /\ rc' = "pending"
    /\ Ghost("create", TRUE)
    /\ UNCHANGED <<tgt, sp, fc, ent, fs, loc, spc, keep, boot, cnt>>

-----------------------------------------------------------------------------
\* One materialize attempt.
Start(a) ==
    /\ pc[a] = "idle" /\ ~boot
    /\ rc = "pending"                                  \* the deriver: a pending ingest receipt
    /\ (Dedup => \A b \in Attempts : pc[b] = "idle" \/ ab[b])                    \* L1
    /\ Goto(a, "view")
    /\ Ghost("none", FALSE)
    /\ UNCHANGED <<row, cat, fs, ab, prev, lt, sx, code, oth, cnt>>

View(a) ==
    /\ pc[a] = "view" /\ Can(a)
    /\ Ghost(IF st \in Pending THEN "none" ELSE "claim", FALSE)
    /\ IF st \in {"none", "deleted"}
       THEN IF Amend103
            THEN /\ Goto(a, "rcfail") /\ code' = [code EXCEPT ![a] = "commit_missing"]
                 /\ UNCHANGED <<ab, prev, lt, sx>>
            ELSE End(a)
       ELSE IF st = "completed"                                                 \* V1
       THEN Goto(a, "rcok") /\ UNCHANGED <<ab, prev, lt, sx, code>>
       ELSE IF st = "quarantined"                                               \* V2
       THEN Goto(a, "rcfail") /\ UNCHANGED <<ab, prev, lt, sx, code>>
       ELSE /\ Goto(a, "claim") /\ prev' = [prev EXCEPT ![a] = st]
            /\ UNCHANGED <<ab, lt, sx, code>>
    /\ UNCHANGED <<row, cat, fs, oth, cnt>>

Claim(a) ==
    /\ pc[a] = "claim" /\ Can(a)
    /\ IF st \in Pending                                                        \* C1
       THEN /\ st' = "committing"
            /\ lt' = [lt EXCEPT ![a] = tgt]
            /\ IF BadMedia
               THEN Goto(a, "qmove") /\ code' = [code EXCEPT ![a] = "unsupported_media"]
               ELSE Goto(a, IF tgt = "none" THEN "resolve" ELSE "open") /\ UNCHANGED code
            /\ Ghost("claim", TRUE)
            /\ UNCHANGED <<ab, prev, sx>>
       ELSE /\ End(a) /\ Ghost("claim", FALSE) /\ UNCHANGED st
    /\ UNCHANGED <<tgt, sp, fc, cat, fs, oth, cnt>>

Resolve(a) ==
    /\ pc[a] = "resolve"
    /\ lt' = [lt EXCEPT ![a] = Pick]
    /\ Goto(a, "settgt")
    /\ Ghost("none", FALSE)
    /\ UNCHANGED <<row, cat, fs, ab, prev, sx, code, oth, cnt>>

SetTarget(a) ==
    /\ pc[a] \in {"settgt", "retgt"} /\ Can(a)
    /\ IF st \in {"prepared", "committing"}                                     \* T1
       THEN /\ tgt' = lt[a]
            /\ Goto(a, IF pc[a] = "settgt" THEN "open" ELSE "inspect")
            /\ Ghost("set-target", TRUE)
            /\ UNCHANGED <<ab, prev, lt, sx, code>>
       ELSE /\ End(a) /\ Ghost("set-target", FALSE) /\ UNCHANGED tgt
    /\ UNCHANGED <<st, sp, fc, cat, fs, oth, cnt>>

\* A verdict of quarantine.  Amendment 101: catalog evidence is read first.
Verdict(a, c) ==
    /\ code' = [code EXCEPT ![a] = c]
    /\ Goto(a, IF Amend101 THEN "evid" ELSE "qmove")

\* The staging file is opened and hashed against the row's identity.
Open(a) ==
    /\ pc[a] = "open"
    /\ IF stage = "bad"                                                         \* O1
       THEN Verdict(a, "staging_content_changed") /\ UNCHANGED sx
       ELSE Goto(a, "inspect") /\ sx' = [sx EXCEPT ![a] = (stage # "none")] /\ UNCHANGED code
    /\ Ghost("none", FALSE)
    /\ UNCHANGED <<row, cat, fs, ab, prev, lt, oth, cnt>>

\* The target is inspected and hashed.
Inspect(a) ==
    /\ pc[a] = "inspect"
    /\ IF disk[lt[a]] = "mine"                                                  \* R1
       THEN Goto(a, IF sx[a] THEN "rmstage" ELSE "mark") /\ UNCHANGED <<lt, code>>
       ELSE IF disk[lt[a]] # "none"
       THEN IF ~sx[a] \/ prev[a] = "committed" \/ Pick = lt[a]
            THEN Verdict(a, "target_conflict") /\ UNCHANGED lt
            ELSE Goto(a, "retgt") /\ lt' = [lt EXCEPT ![a] = Pick] /\ UNCHANGED code
       ELSE IF ~sx[a]
            THEN Verdict(a, "source_missing") /\ UNCHANGED lt
            ELSE Goto(a, "move") /\ UNCHANGED <<lt, code>>
    /\ Ghost("none", FALSE)
    /\ UNCHANGED <<row, cat, fs, ab, prev, sx, oth, cnt>>

\* Amendment 101: an entry recorded for the row's content, present or trashed, at whatever
\* path, is evidence that the commit did its work.  One View.
Evidence(a) ==
    /\ pc[a] = "evid" /\ Can(a)
    /\ Goto(a, IF \E p \in Paths : ent[p] # "none" THEN "complete" ELSE "qmove")
    /\ Ghost("none", FALSE)
    /\ UNCHANGED <<row, cat, fs, ab, prev, lt, sx, code, oth, cnt>>

RemoveStaging(a) ==
    /\ pc[a] = "rmstage"
    /\ stage' = "none"
    /\ Goto(a, "mark")
    /\ Ghost("none", FALSE)
    /\ UNCHANGED <<row, cat, failed, disk, trash, recov, tampered, old, ab, prev, lt, sx, code, oth, cnt>>

\* CommitStagingFile, first half: the hard link, an exclusive create (contract 5; DESIGN 11).
Move(a) ==
    /\ pc[a] = "move"
    /\ IF stage = "none"                              \* the source is resolved first (ENOENT)
       THEN IF Amend102
            THEN Goto(a, "inspect") /\ sx' = [sx EXCEPT ![a] = FALSE] /\ UNCHANGED <<disk, code>>
            ELSE Verdict(a, "staging_commit_failed") /\ UNCHANGED <<disk, sx>>
       ELSE IF disk[lt[a]] # "none"                                             \* X1
       THEN Goto(a, "inspect") /\ UNCHANGED <<disk, sx, code>>
       ELSE /\ disk' = [disk EXCEPT ![lt[a]] = IF stage = "good" THEN "mine" ELSE "bad"]
            /\ Goto(a, "unlink") /\ UNCHANGED <<sx, code>>
    /\ Ghost("none", FALSE)
    /\ UNCHANGED <<row, cat, stage, failed, trash, recov, tampered, old, ab, prev, lt, oth, cnt>>

\* Second half: the staged name is removed.
Unlink(a) ==
    /\ pc[a] = "unlink"
    /\ stage' = "none"
    /\ Goto(a, "mark")
    /\ Ghost("none", FALSE)
    /\ UNCHANGED <<row, cat, failed, disk, trash, recov, tampered, old, ab, prev, lt, sx, code, oth, cnt>>

Mark(a) ==
    /\ pc[a] = "mark" /\ Can(a)
    /\ IF st \in Pending                                                        \* K1
       THEN /\ st' = "committed" /\ tgt' = lt[a]
            /\ Goto(a, "verify") /\ Ghost("mark-on-disk", TRUE)
            /\ UNCHANGED <<ab, prev, lt, sx, code>>
       ELSE /\ End(a) /\ Ghost("mark-on-disk", FALSE) /\ UNCHANGED <<st, tgt>>
    /\ UNCHANGED <<sp, fc, cat, fs, oth, cnt>>

\* "verify committed source stability": the target exists with the row's size.
Verify(a) ==
    /\ pc[a] = "verify"
    /\ IF disk[lt[a]] \in {"mine", "bad"}
       THEN Goto(a, "activate") /\ UNCHANGED <<ab, prev, lt, sx, code>>
       ELSE End(a)
    /\ Ghost("none", FALSE)
    /\ UNCHANGED <<row, cat, fs, oth, cnt>>

\* The activation: one transaction of the asset store records the entry and the asset
\* under the row's hash.  Idempotent: an entry already at the path is kept.
Activate(a) ==
    /\ pc[a] = "activate" /\ Can(a)
    /\ ent' = [ent EXCEPT ![lt[a]] = IF @ # "none" THEN @
                                     ELSE IF disk[lt[a]] = "bad" THEN "wrong" ELSE "present"]
    /\ Goto(a, "complete")
    /\ Ghost("none", FALSE)
    /\ UNCHANGED <<row, rc, fs, ab, prev, lt, sx, code, oth, cnt>>

Complete(a) ==
    /\ pc[a] = "complete" /\ Can(a)
    /\ IF st \in {"committing", "committed", "completed"}                       \* D1
       THEN /\ st' = "completed"
            /\ Goto(a, "rcok") /\ Ghost("complete", TRUE)
            /\ UNCHANGED <<ab, prev, lt, sx, code>>
       ELSE /\ End(a) /\ Ghost("complete", FALSE) /\ UNCHANGED st
    /\ UNCHANGED <<tgt, sp, fc, cat, fs, oth, cnt>>

\* operation-receipt E7 and E8 (E15 when it is settled already).
ReceiptOk(a) ==
    /\ pc[a] = "rcok" /\ Can(a)
    /\ rc' = IF rc = "pending" THEN "completed" ELSE rc
    /\ End(a) /\ Ghost("none", FALSE)
    /\ UNCHANGED <<row, ent, fs, oth, cnt>>

ReceiptFail(a) ==
    /\ pc[a] = "rcfail" /\ Can(a)
    /\ rc' = IF rc = "pending" THEN "failed" ELSE rc
    /\ End(a) /\ Ghost("none", FALSE)
    /\ UNCHANGED <<row, ent, fs, oth, cnt>>

\* MoveStagingToFailed: the session directory moves to quarantine/uploads.
QMove(a) ==
    /\ pc[a] = "qmove"
    /\ IF stage # "none"
       THEN failed' = stage /\ stage' = "none"
       ELSE UNCHANGED <<failed, stage>>
    /\ Goto(a, "qtx")
    /\ Ghost("none", FALSE)
    /\ UNCHANGED <<row, cat, disk, trash, recov, tampered, old, ab, prev, lt, sx, code, oth, cnt>>

QTx(a) ==
    /\ pc[a] = "qtx" /\ Can(a)
    /\ IF /\ st \notin {"none", "deleted", "completed"}                         \* Q1
          /\ st # "quarantined"                                                 \* Q2
       THEN /\ st' = "quarantined" /\ sp' = "failed" /\ fc' = code[a]
            /\ Goto(a, "rcfail") /\ Ghost("quarantine", TRUE)
            /\ UNCHANGED <<ab, prev, lt, sx, code>>
       ELSE /\ End(a) /\ Ghost("quarantine", FALSE) /\ UNCHANGED <<st, sp, fc>>
    /\ UNCHANGED <<tgt, cat, fs, oth, cnt>>

\* A goroutine behind the fence: its next catalog call is refused and it returns.
Fenced(a) ==
    /\ pc[a] \in CatalogPcs /\ ~Can(a)
    /\ End(a) /\ Ghost("none", FALSE)
    /\ UNCHANGED <<row, cat, fs, oth, cnt>>

Run(a) ==
    \/ View(a) \/ Claim(a) \/ Resolve(a) \/ SetTarget(a) \/ Open(a) \/ Inspect(a) \/ Evidence(a)
    \/ RemoveStaging(a) \/ Move(a) \/ Unlink(a) \/ Mark(a) \/ Verify(a) \/ Activate(a) \/ Complete(a)
    \/ ReceiptOk(a) \/ ReceiptFail(a) \/ QMove(a) \/ QTx(a) \/ Fenced(a)

\* A step that does not happen: the delivery's deadline, a busy Repository, admission, a
\* transaction withdrawn or failed.  The attempt returns an error; the delivery is retried.
Fail(a) ==
    /\ pc[a] # "idle" /\ nFail < MaxFail
    /\ nFail' = nFail + 1
    /\ End(a) /\ Ghost("none", FALSE)
    /\ UNCHANGED <<row, cat, fs, oth, nCrash, nRestart, nOther, nStage, nTrash>>

\* An abandoned goroutine returns.
Quit(a) ==
    /\ pc[a] # "idle" /\ ab[a]
    /\ End(a) /\ Ghost("none", FALSE)
    /\ UNCHANGED <<row, cat, fs, oth, cnt>>

-----------------------------------------------------------------------------
\* The process dies.  The row is kept (column crash-restart).
Crash ==
    /\ nCrash < MaxCrash
    /\ nCrash' = nCrash + 1
    /\ pc' = [a \in Attempts |-> "idle"] /\ ab' = [a \in Attempts |-> FALSE]
    /\ prev' = [a \in Attempts |-> "none"] /\ lt' = [a \in Attempts |-> "none"]
    /\ sx' = [a \in Attempts |-> FALSE] /\ code' = [a \in Attempts |-> ""]
    /\ cpc' = IF cpc = "staged" THEN "done" ELSE cpc
    /\ spc' = "idle" /\ keep' = FALSE /\ boot' = TRUE
    /\ Ghost("crash-restart", TRUE)
    /\ UNCHANGED <<row, cat, fs, nRestart, nFail, nOther, nStage, nTrash>>

\* The generation ends in the running process (DESIGN 8.1, a catalog restore).  An attempt
\* that has not returned within Shutdown is abandoned behind the fence (8.3).
Restart ==
    /\ nRestart < MaxRestart
    /\ nRestart' = nRestart + 1
    /\ ab' = [a \in Attempts |-> pc[a] # "idle"]
    /\ cpc' = IF cpc = "staged" THEN "done" ELSE cpc
    /\ spc' = "idle" /\ keep' = FALSE /\ boot' = TRUE
    /\ Ghost("crash-restart", TRUE)
    /\ UNCHANGED <<row, cat, fs, pc, prev, lt, sx, code, nCrash, nFail, nOther, nStage, nTrash>>

\* Startup step 5: no row is written; every work/ file nothing can finish moves under a
\* recovery receipt, except the staging a pending commit names (INV at contract 6, 9).
Boot ==
    /\ boot
    /\ boot' = FALSE
    /\ IF stage # "none" /\ st \notin Pending                                   \* B1
       THEN recov' = stage /\ stage' = "none"
       ELSE UNCHANGED <<recov, stage>>
    /\ Ghost("none", FALSE)
    /\ UNCHANGED <<row, cat, failed, disk, trash, tampered, old, loc, cpc, spc, keep, cnt>>

\* The staging sweep (upload-session, staging-sweep): one View of the pending commits and the
\* live sessions, then the removal of idle staging nothing names.
SweepView ==
    /\ WithSweep /\ ~boot /\ spc = "idle"
    /\ spc' = "listed"
    /\ keep' = (cpc = "staged" \/ st \in Pending)                               \* S1
    /\ Ghost("none", FALSE)
    /\ UNCHANGED <<row, cat, fs, loc, cpc, boot, cnt>>

SweepRemove ==
    /\ spc = "listed"
    /\ spc' = "idle" /\ keep' = FALSE
    /\ IF ~keep /\ old /\ stage # "none"
       THEN stage' = "none"
       ELSE UNCHANGED stage
    /\ Ghost("none", FALSE)
    /\ UNCHANGED <<row, cat, failed, disk, trash, recov, tampered, old, loc, cpc, boot, cnt>>

\* The hour passes (not inside one pass of the sweep).
Age ==
    /\ WithSweep /\ ~old /\ stage # "none" /\ cpc # "staged" /\ spc = "idle"
    /\ old' = TRUE
    /\ Ghost("none", FALSE)
    /\ UNCHANGED <<row, cat, stage, failed, disk, trash, recov, tampered, loc, oth, cnt>>

\* The Repository is removed: the row goes with it (cascade).
Delete ==
    /\ WithDelete /\ st \notin {"none", "deleted"}
    /\ st' = "deleted" /\ tgt' = "none" /\ fc' = ""
    /\ Ghost("repository-deleted", TRUE)
    /\ UNCHANGED <<sp, cat, fs, loc, oth, cnt>>

-----------------------------------------------------------------------------
\* Other writers of the tree and of the catalog.
\* Another file takes an inbox name (a concurrent upload, the user).
EnvOther(p) ==
    /\ nOther < MaxOther /\ disk[p] = "none"
    /\ nOther' = nOther + 1
    /\ disk' = [disk EXCEPT ![p] = "other"]
    /\ Ghost("external", TRUE)
    /\ UNCHANGED <<row, cat, stage, failed, trash, recov, tampered, old, loc, oth,
                   nCrash, nRestart, nFail, nStage, nTrash>>

\* The staged bytes change (column timeout / external fs change).  Not between an attempt's
\* hash and its move, and not once the bytes are linked into the inbox: see README.
EnvStage ==
    /\ nStage < MaxStage /\ stage = "good"
    /\ \A a \in Attempts : ~sx[a]
    /\ \A p \in Paths : disk[p] # "mine"
    /\ nStage' = nStage + 1
    /\ stage' = "bad" /\ tampered' = TRUE
    /\ Ghost("external", TRUE)
    /\ UNCHANGED <<row, cat, failed, disk, trash, recov, old, loc, oth,
                   nCrash, nRestart, nFail, nOther, nTrash>>

\* A scan finds the file in the inbox and records its entry and asset (repository-entry).
Scan(p) ==
    /\ WithScan /\ ~boot /\ disk[p] = "mine" /\ ent[p] = "none"
    /\ ent' = [ent EXCEPT ![p] = "present"]
    /\ Ghost("none", FALSE)
    /\ UNCHANGED <<row, rc, fs, loc, oth, cnt>>

\* The user deletes the asset: its file moves to the trash (trash-assets-operation).
TrashAsset(p) ==
    /\ nTrash < MaxTrash /\ ~boot /\ ent[p] = "present" /\ disk[p] = "mine"
    /\ nTrash' = nTrash + 1
    /\ ent' = [ent EXCEPT ![p] = "trashed"]
    /\ disk' = [disk EXCEPT ![p] = "none"]
    /\ trash' = TRUE
    /\ Ghost("none", FALSE)
    /\ UNCHANGED <<row, rc, stage, failed, recov, tampered, old, loc, oth,
                   nCrash, nRestart, nFail, nOther, nStage>>

Next ==
    \/ CStage \/ CCreate
    \/ \E a \in Attempts : Start(a) \/ Run(a) \/ Fail(a) \/ Quit(a)
    \/ Crash \/ Restart \/ Boot
    \/ SweepView \/ SweepRemove \/ Age \/ Delete
    \/ EnvStage
    \/ \E p \in Paths : EnvOther(p) \/ Scan(p) \/ TrashAsset(p)

Spec == Init /\ [][Next]_vars

LiveSpec ==
    /\ Spec
    /\ WF_vars(Boot)
    /\ \A a \in Attempts : WF_vars(Start(a)) /\ WF_vars(Run(a))

-----------------------------------------------------------------------------
TypeOK ==
    /\ st \in States /\ tgt \in Paths \cup {"none"} /\ sp \in {"work", "failed"} /\ fc \in Codes
    /\ rc \in {"none", "pending", "completed", "failed"}
    /\ ent \in [Paths -> {"none", "present", "trashed", "wrong"}]
    /\ stage \in {"none", "good", "bad"} /\ failed \in {"none", "good", "bad"}
    /\ recov \in {"none", "good", "bad"}
    /\ disk \in [Paths -> {"none", "mine", "bad", "other"}]
    /\ trash \in BOOLEAN /\ tampered \in BOOLEAN /\ old \in BOOLEAN
    /\ pc \in [Attempts -> Pcs] /\ ab \in [Attempts -> BOOLEAN]
    /\ prev \in [Attempts -> States] /\ lt \in [Attempts -> Paths \cup {"none"}]
    /\ sx \in [Attempts -> BOOLEAN] /\ code \in [Attempts -> Codes]
    /\ cpc \in {"none", "staged", "done"} /\ spc \in {"idle", "listed"}
    /\ keep \in BOOLEAN /\ boot \in BOOLEAN
    /\ ev \in Events /\ took \in BOOLEAN

\* The columns agree with the status.
RowShape ==
    /\ (st \in {"committed", "completed"} => tgt # "none")
    /\ (st = "quarantined" <=> fc # "")
    /\ (st = "quarantined" => sp = "failed")
    /\ (st \in Pending => sp = "work")
    /\ (st = "none" <=> rc = "none")

\* committed: "Bytes are at the inbox target on disk": the staged name is gone by then, so the
\* `previousStatus = committed` of an attempt (read before its Claim regresses the row, E230)
\* never meets staging.
CommittedMovedOut == st = "committed" => stage = "none"

\* completed: "Entry and asset recorded".
CompletedRecorded == st = "completed" => \E p \in Paths : ent[p] # "none"

\* No asset is recorded under the row's hash over other bytes.
NoWrongAsset == \A p \in Paths : ent[p] # "wrong"

\* The server never removes the last copy of the bytes it accepted.
Reachable == stage = "good" \/ failed = "good" \/ trash \/ \E p \in Paths : disk[p] = "mine"
BytesKept == (st \in Pending \cup {"completed", "quarantined"} /\ ~tampered) => Reachable

\* quarantined: "Failed with a durable code; bytes moved to failed/".  The upload reads as
\* failed (receipt E8): its bytes are not an original in the inbox, and no asset was recorded.
QuarantinedNotInInbox == st = "quarantined" => \A p \in Paths : disk[p] # "mine"
QuarantinedNotImported == st = "quarantined" => \A p \in Paths : ent[p] = "none"

\* The receipt says what the row says.
ReceiptAgrees ==
    /\ (rc = "completed" => st \in {"completed", "deleted"})
    /\ (rc = "failed" => st \in {"quarantined", "deleted"})

\* Every write of the row is a taken cell of the table; a refused event and a step of
\* another machine leave the row.
Conformance ==
    [][ /\ (took' => <<st, ev', st'>> \in Allowed)
        /\ (~took' => st' = st /\ tgt' = tgt /\ fc' = fc /\ sp' = sp)
        /\ (tgt' # tgt => ev' \in {"set-target", "mark-on-disk", "repository-deleted"})
        /\ (fc' # fc => ev' \in {"quarantine", "repository-deleted"})
      ]_vars

\* Readings (README): three cells of the row `prepared` have no caller.
PreparedOnlyClaimed ==
    [][ (st = "prepared" /\ took') =>
            ev' \in {"claim", "crash-restart", "repository-deleted", "external"} ]_vars

\* INV-35: no step of this machine replaces or removes a file it did not put in the inbox.
OtherKept == [][ \A p \in Paths : disk[p] = "other" => disk'[p] = "other" ]_vars

\* A pending commit is settled, and its receipt with it.
Settles == (st \in Pending) ~> (st \notin Pending)
ReceiptSettles == (rc = "pending") ~> (rc # "pending")
=============================================================================
