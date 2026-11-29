# Repository access: a maintenance barrier instead of a read/write lease

Status: active, created 2026-10-28. Phase 0 landed 2026-11-28 (RA0,
#286): one failing test per audited path plus the stress test, all
skipped unless `LUMILIO_ACCESS_PHASE0=1` (see Phase 0). Phase 1 landed
2026-11-28 (RA1): the lock order is in `docs/architecture.md`, the
context-free acquisition APIs are gone, and the Atlas `bounded-waits` rule
rejects an unbounded wait (see Phase 1). Phase 2 landed 2026-11-28 (RA2):
handles fail fast, lifecycle operations exclude one another through the
lifecycle mutex, the barrier operations drain under a deadline, and busy
maps to a retry (see Phase 2). Phase 3 landed 2026-11-29 (RA3): face
recognition is planned before the catalog transaction and re-checked inside
it, `clusterRebuildMu` is gone, and the `tx-purity` baseline is empty (see
Phase 3). Phases 4–5 have not started; next is Phase 4 (RA4). The
mitigation for [postmortem 0004](../../../.agents/postmortems/0004-repository-lease-deadlocks.md)
breaks the four cycles found on 2026-10-28 and bounds every lease wait to
`RepositoryLeaseWait` (30 s). Any cycle that is still possible now fails one
operation with `ErrRepositoryBusy`; it no longer wedges the Repository. This
plan lands before the rc.1 tag, under the "fix what is found" contract in
[rc-release.md](rc-release.md), as steps RA0–RA4 of
[rc1-sequence.md](rc1-sequence.md). Phase 3 publishes face crops through
the [repository layout](../../../.agents/decisions/2026-10-28-repository-private-layout.md)'s `cache/artifacts/`, so it starts after
that plan's Phase 3.

Goal: an ordinary media handle never waits for a Repository. It is either
granted at once or refused with `ErrRepositoryBusy`. The few lifecycle
operations that must exclude readers do so with an explicit maintenance
barrier. That barrier refuses new handles and waits a bounded time for the
handles already open to close. Nothing waits for any lock or for SQLite's
writer while it holds something another waiter needs, and the order of every
remaining blocking resource is written down. This plan does not redesign
storage lifecycle semantics, the catalog, or the execution governor.

## Why (2026-10-28, `dev` `ab1c3a45` plus the mitigation)

- `RepositoryAccessCoordinator` is a per-Repository FIFO read/write gate that
  prefers writers. It is not reentrant, and Storage Locations have a second
  gate of the same kind. Every `RepositoryFS` and `RepositoryFile` holds a
  read lease until Close.
  - About 25 production call sites open handles. They are in `scan`,
    `trash`, `recovery`, `sourcing`, the upload session and staging code, the
    face service, ML loaders, video frames, artifact cleanup, and the HTTP
    media handlers.
  - Fourteen lifecycle call sites take write leases:
    - add, initialize, and open a Repository;
    - adopt the primary;
    - remove and rename;
    - Repository reconnect and register-copy;
    - Storage Location reconnect and delete;
    - the reconciler.
- Writer preference means that one queued lifecycle operation makes every
  later handle wait. Combined with non-reentrancy, any nested acquisition
  deadlocks. So does any wait for another resource while a lease is held.
  Each new caller can reintroduce one of these cycles, and code review cannot
  see it. The 2026-08-31 governor cycle and the 2026-10-28 upload, face, and
  register-copy cycles all have this shape.
- The audit left seven paths that hold a handle across an unbounded or
  unrelated wait. The mitigation bounds them; it does not fix them.
  - Scan turns (`scan/walk.go`, `scan/hash.go`) keep the handle while they
    wait for the commit coordinator.
  - Trash and recovery maintenance (`trash/service.go`,
    `recovery/service.go`) do the same.
  - `AssetHandler.BatchUploadAssets` streams the HTTP request body while it
    holds a staging handle.
  - `SessionManager.openRepository` is called while the global `sm.mu` is
    held.
  - Video frame extraction (`processors/video_frames_task.go`) keeps the
    handle through inference.
  - Cloud import (`sourcing/materializer.go`) keeps the handle through
    downloads.
  - Lifecycle operations wait for SQLite's writer while they hold write
    leases.
- The catalog already has the barrier this plan needs.
  `RepositoryReachabilityMaintenance` is set by Repository reconnect and by
  Storage Location reconnect. `openOriginalReasons` and
  `RepositoryFSFactory.OpenContext` refuse it as `AdmissionBusy`, and the
  reconciler skips it. What is missing is an in-process count of open handles,
  so that the barrier can drain them instead of queueing.

## Non-goals

- Lifecycle semantics. Journaled `LifecycleReceipt`s, idempotency keys,
  startup recovery, reconnect admission, and marker refresh with guarded
  replace stay as decided in
  [storage command boundary](../../../.agents/decisions/2026-10-26-storage-command-boundary.md).
- Portable user facts. Writing ratings, albums, or people into Repository
  sidecars would revise the settled answer "promise nothing portable" in that
  record. That is a separate decision for the owner. If it is made, a sidecar
  assumes a writable Repository: a failed write is retried and is never
  redirected
  ([writable storage](../../../.agents/decisions/2026-10-28-repositories-require-writable-storage.md)).
- A catalog per Repository (see Decisions).
- Execution governor capacity and demand
  ([execution budget](../../../.agents/decisions/2026-08-31-execution-budget-demand.md)).
  This plan only enforces that handles are not held across an admission.
- Schema changes. The maintenance reachability state already exists.

## Fixed contracts

- **No write after commit.** No original or private write lands in a tree
  after a reconnect, register-copy, remove, or Storage Location change of that
  tree commits.
- **Open handles drain.** A lifecycle operation that changes a path or
  identity starts only after every handle already open on the affected
  Repositories has closed, or it returns busy within its deadline.
- **Every wait has a deadline.** No production code waits on a lease, a
  barrier, the governor, or SQLite's writer with `context.Background()`.
  `AcquireMutation`, `AcquireRootRead`, and the context-free `Open` either
  disappear or carry a bound.
- **The catalog transaction does no file I/O and takes no lock.** A commit
  coordinator `Apply` callback touches only the transaction. Files are read
  or written before the transaction or after it commits.

## Decisions (frozen 2026-10-28; extract at completion)

- **Readers fail fast; they never queue.** Opening a handle increments a
  per-Repository in-flight count under a short mutex. If the Repository is in
  maintenance, the open returns `ErrRepositoryBusy` at once. Every caller
  that opens a handle treats busy as retryable: River jobs snooze, and HTTP
  returns a busy Problem. Today only the lifecycle commands map
  `ErrRepositoryBusy` (`host_action.go`, `repository_actions.go`); Phase 2
  adds the mapping for media paths.
- **Lifecycle operations use a barrier, not a write lease.**
  - An operation that changes a path or identity enters maintenance in memory
    and in the catalog row. It then waits, with a deadline, for the in-flight
    count to reach zero, does its work, commits, and leaves maintenance.
    Those operations are remove, Repository reconnect, register-copy, and
    Storage Location reconnect and delete.
  - Because the barrier is a state and not a held lock, the operation may
    wait for SQLite's writer without forming a cycle: no reader waits on it.
  - Lifecycle operations still exclude one another through a separate
    per-Repository mutex with a bounded wait. Handles never touch that mutex.
- **Some operations need no barrier.**
  - Rename changes only the marker name, with a guarded replace.
  - Add, initialize, open, and adopt-primary act on an identity that has no
    handles yet.
  - The reconciler writes reachability and the config cache.
  - These operations take only the lifecycle mutex.
- **The central catalog stays the only runtime truth.** A SQLite catalog per
  Repository was considered and rejected:
  - Search, people, albums, events, and the Agent work across Repositories.
    They would need `ATTACH` fan-out and would lose cross-Repository
    indexes.
  - WAL mode gives no atomic commit across database files.
  - SQLite on removable or network storage risks lock and durability
    failures.
  - Migrations would run once per file, and owner partitioning would split
    across files.
- **Rejected alternatives.**
  - *Keep the lease and its bounds (the mitigation).* Every new caller can
    still close a cycle. The bound turns each cycle into a 30-second stall
    and a busy error instead of a correct answer.
  - *Make the lease reentrant by carrying it in the context.* That hides the
    nesting and still cycles with SQLite's writer and the governor.
  - *No in-process exclusion, as in Immich and PhotoPrism, where in-flight
    work fails after a path moves.* Lumilio promises that no write lands in
    a tree after reconnect or remove commits, so open handles have to drain.
    The barrier keeps that promise with readers that never wait.

## Execution phases

### Phase 0 — Lock the failures

Before any refactor, add one deterministic test for each audited path that
can still stall. Each test queues a lifecycle mutation while the path holds
its handle and asserts that the mutation completes. Each test must fail or
time out on the current code:

- a scan turn waiting for the commit coordinator;
- trash maintenance and recovery maintenance;
- `BatchUploadAssets` while it streams the request body;
- `SessionManager` while `sm.mu` is held;
- video frame inference;
- cloud import downloads;
- a lifecycle operation waiting for SQLite's writer while a handle waits for
  that operation.

Add one stress test. It runs upload merge, a scan, face apply, and the
reconciler tick against the same Repository, with reconnect and remove in
parallel, and asserts that nothing ever blocks past its deadline.

**Landed 2026-11-28 (RA0, #286).** Paths are read on `dev` after B1
and RL0–RL4, not from the audit above.

- *Opt-in.* Every test skips unless `LUMILIO_ACCESS_PHASE0=1`, and its skip
  reason names the phase that makes it pass; that phase deletes the skip.
  The harness is `testfixture.AccessPhase0`, `testfixture.Gate` (parks the
  path at its wait, deterministically), and
  `testfixture.RequireMutationGranted` (queues
  `AcquireMutationsContext` with a 1 s bound,
  `testfixture.MutationWait`). Phase 2 replaces the write lease with the
  barrier; it retargets that one helper at the barrier entry. The `storage`
  package's own test mirrors the skip helper, because it cannot import
  `testfixture`.
- *The tests, and what each showed on `dev` `ca604e12`.* Every
  mutation-shaped test failed with "a lifecycle mutation queued while it was
  parked waited 1s and was not granted: context deadline exceeded".
  - Scan walk turn, `TestScanWalkTurnReleasesTheRepositoryWhileItWaitsForTheWriter`
    (`storage/scan`). It parks the `ApplyDirectory` write, which the walk
    makes while it holds the turn's handle. Fixed by Phase 4.
  - Scan hash turn, `TestScanHashTurnReleasesTheRepositoryWhileItWaitsForTheWriter`.
    It parks the `HashCommit` write. Fixed by Phase 4.
  - Trash maintenance is `trash.Service.Expire` (`purge.go`), tested by
    `TestTrashExpiryReleasesTheRepositoryWhileItWaitsForTheWriter`. It
    parks the purge batch write. Fixed by Phase 4.
  - Recovery maintenance is `recovery.Service.Reconcile`, tested by
    `TestRecoveryReconcileReleasesTheRepositoryWhileItWaitsForTheWriter`.
    It parks the reassociation audit write. Fixed by Phase 4.
  - `BatchUploadAssets`, `TestBatchUploadReleasesTheRepositoryWhileItStreamsTheBody`
    (`api/handler`). The client stops mid-part, and the staging file stays
    open. Fixed by Phase 4.
  - `SessionManager`, `TestSessionManagerDoesNotWaitForARepositoryUnderItsMutex`
    (`ingest/upload`). This path has the inverse shape: it waits for a lease
    while it holds `sm.mu`. So the test holds a mutation on one Repository,
    parks a session open on it, and requires a progress read of a session
    on another Repository to answer within 1 s. It waited the whole second.
    Phase 4 fixes it; Phase 2's fail-fast open may already do so.
  - Video frames, `TestVideoFramesReleaseTheRepositoryWhileTheyWaitForInference`
    (`ingest/processors`). It parks `SemanticImageEmbed` on a real frame
    that ffmpeg extracts, and it self-skips without ffmpeg. The task holds
    its handle across inference (RA1 gave its open the job context). Fixed
    by Phase 4.
  - Cloud import, `TestCloudImportReleasesTheRepositoryWhileItDownloads`
    (`ingest/cloud`). The download lives in `CloudImportSource.ForEach`
    (`cloud/ingest_source.go`), not in `sourcing/materializer.go`, which only
    hashes a staged file. It parks `Download` while the staging file is
    open. Fixed by Phase 4.
  - Writer, `TestHandleOpenDoesNotWaitForALifecycleOperationWaitingForTheWriter`
    (`storage`). RL3 removed the crop open inside `ApplyFaceResultsTx`, so
    the 2026-10-28 cycle is gone. What remains is the stall: a rename holds
    the lease and, through `testHookBeforeRenameCatalogCommit`, waits for a
    writer another transaction holds. A handle open meanwhile waited out its
    whole 1 s deadline. A control subtest passes today: with only the writer
    held, the open answers, because its catalog refresh uses the read pool.
    Fixed by Phase 2.
- *The stress test.* `TestRepositoryAccessStressNothingWaitsPastItsDeadline`
  (`storage`, external package). It runs two upload-merge workers, two scan
  workers, one face publish-and-apply worker, and one `ReconcileAll` worker.
  Meanwhile the Repository is moved and reconnected 8 times, then removed.
  Every operation has a 2 s deadline, a goroutine dump is sampled every
  millisecond, and every workload must succeed at least once.
  - On `dev` no operation waited past 2 s. Every lease hold is short today.
  - The test fails on the dump. A reader was parked in
    `repositoryAccessLock.acquire` under `acquireReadContext` 129–165 times
    per run, in 10 of 10 runs (about 0.5 s each). That is the "readers never
    queue" decision failing.
  - Phase 2 removes the lease. If any reader wait remains, Phase 2 points
    the probe (`parkedInReadLease`) at it.

### Phase 1 — Lock order and bounded waits

- Write the order of blocking resources into
  [`docs/architecture.md`](../../architecture.md). The resources are runtime
  ownership, the lifecycle mutex, the maintenance barrier, governor
  admission, the upload session mutex, `clusterRebuildMu`, and SQLite's
  writer. Also write the rule: never wait while holding something another
  waiter needs.
- Delete the context-free acquisition APIs.
- Add a registered architecture behavior test that rejects
  `context.Background()` passed to a lease, barrier, or writer wait in
  non-test code.
- Landed 2026-11-28 (RA1):
  - The order is in [Lock order](../../architecture.md#lock-order). The
    places today's code still breaks it are listed there, each with the
    phase that removes it.
  - `AcquireMutation`, `AcquireRootRead`, `acquireRead`, and the
    context-free `RepositoryFSFactory.Open` are deleted, with the unused
    `AddRepository` and `InitializeRepository`. Staging, upload sessions, and
    the auth token paths take their caller's context. A lease wait whose
    context has no deadline ends after `RepositoryLeaseWait`.
  - Cleanup that must land after its caller's context ended uses
    `catalogtx.CleanupContext` (30 s). A commit coordinator batch has its own
    one-minute deadline.
  - The Atlas rule `bounded-waits` (fixtures in
    `server/tools/atlas/testdata/rules/bounded-waits/`) follows each wait's
    context back to where it was made. A `context.Background`,
    `context.TODO`, or `context.WithoutCancel` context that reaches a lease,
    runtime ownership, governor admission, the commit coordinator, or a
    SQLite write is a finding. There is no baseline.
  - The rule does not cover `sync` mutexes. `SessionManager.mu` and
    `clusterRebuildMu` stay on Phases 4 and 3. Phase 0 is unchanged: every
    test still fails with the opt-in.

### Phase 2 — Handles that never wait, and the maintenance barrier

- Replace `repositoryAccessLock` with a per-Repository gate holding a
  maintenance flag and an in-flight count, plus a lifecycle mutex. Treat
  Storage Locations the same way: the barrier on a Location covers its child
  Repositories.
- Map `ErrRepositoryBusy` from a handle open to a retry. River workers
  snooze, and media handlers return the busy Problem. Do this before any
  open stops waiting.
- Move the barrier operations listed in Decisions onto the gate.
- Move rename, add, initialize, open, adopt-primary, and reconcile onto the
  lifecycle mutex alone.
- Keep the catalog `maintenance` row in step with the in-memory flag, so
  that startup recovery still finds interrupted operations.
- Landed 2026-11-28 (RA2):
  - The gate moved out of `storage` into `server/internal/storage/access`:
    per Repository a maintenance count and an in-flight handle count, and a
    FIFO shared/exclusive lifecycle mutex with a bounded wait
    (`RepositoryLeaseWait`) that handles never take. `MaintenanceBarrier`
    enters, drains under a deadline (busy at the deadline), and leaves; a
    Storage Location's barrier covers its children.
  - `OpenContext` counts the handle before it re-reads the catalog row, then
    refuses busy under a barrier, a Location barrier, or a `maintenance` row.
    A barrier entered after the count waits for the handle; a handle that
    arrives after the barrier is refused before it reads the row. So no
    handle writes into a tree after a barrier operation commits.
  - Busy is a retry: scan batch and ingest macro jobs and the guarded asset
    stages snooze (`queue.RepositoryBusySnooze`, 5 s, no failure budget
    spent); `api.WriteProblem` answers every busy cause with the 503
    `repository/busy` Problem and `Retry-After: 5`, except the storage
    commands' own `storage/busy`. A busy merge keeps its upload session
    (`SessionManager.SettleFailedMerge`).
  - Catalog row: remove, Storage Location reconnect, and now every
    Repository reconnect record maintenance in the row. Two barriers stay in
    memory, because a row would be wrong there. Register-copy's new identity
    has no row until the copy commits, and the copied identity's row (if
    any) describes another tree that the copy does not touch. Storage
    Location delete has no child Repository and no journal: a `maintenance`
    status would outlive a crash with nothing to clear it.
  - Startup recovery ends the catalog maintenance an interrupted remove or
    reconnect left, and, once every journal is settled, any row still in
    maintenance that no journal owns (a reconnect enters maintenance before
    its journal begins). The reconciler skips `maintenance` rows and never
    clears them. A row stuck in maintenance makes that Repository's jobs
    snooze every 5 s and its requests answer busy; the operator's way out
    is a Server restart, which runs that recovery.
  - Phase 0: the writer test, the stress test (its probe now matches a
    goroutine parked under `OpenContext` in the access package), and the
    session-manager test pass without the opt-in. The Phase 4 tests still
    fail with it: the barrier drain answers busy after 1 s.
  - Limit: `DownloadAssets` writes its zip headers before it opens the
    first original, so a busy Repository there ends the stream, not a
    Problem.

### Phase 3 — Nothing waits inside the catalog transaction

- Publish face crops as `faces` artifacts through `artifact.Store` before
  `ApplyFaceResultsTx`. The transaction records only their identities, and
  the `RepositoryFS` open inside it is removed.
- Replace `clusterRebuildMu`, which is held while waiting for the writer,
  with ordering that SQLite's writer enforces. For example, the rebuild runs
  as writer transactions, and apply checks a rebuild generation.
- Move the DBSCAN core check (`isCoreFaceDBSCAN`, which runs the owner-wide
  `CountIncrementalFaceNeighbors` once per new face) out of
  `ApplyFaceResultsTx`, or bound it: no owner-wide COUNT runs inside the
  writer transaction. Atlas `tx-purity` forbids COUNT queries there, and its
  A2 baseline for face apply reaches zero in this phase.
- Audit every `commit.Coordinator` `Apply` callback for file I/O and for any
  wait.
- Landed 2026-11-29 (RA3):
  - *Crops.* RL3 (#281) had already removed the crop `RepositoryFS` open:
    `PublishFaceCrops` publishes `faces` artifacts before the commit, and
    `ApplyFaceResultsTx` records only their identities. Nothing was left.
  - *Planned recognition.* `Coordinator.ApplyEnrichment` calls
    `FaceService.PlanFaceRecognition` before it submits. On the query-only
    pool the plan reads the face high-water id, then each detected face's
    16 nearest neighbours within the recognition distance
    (`ListFaceNeighbors`, excluding the asset whose faces are replaced), its
    nearest clustered neighbour when none of them is clustered, and the same
    for every unclustered face among those neighbours. Inside the
    transaction, `recognizePlannedTx` reads only keyed or bounded rows: each
    planned face (`GetFaceItemByID`), the current cluster of every face the
    plan names (`GetFaceClusterMembershipsByFaceIDs`), and at most 128 faces
    inserted after the high-water id (`ListFaceItemsAfter`, a rowid range).
    Edges to faces the plan could not see are cosine similarities over that
    bounded set. It then runs the old two passes: a core face joins the
    cluster of its nearest clustered neighbour or founds one, and the rest
    join their nearest clustered neighbour.
  - *DBSCAN decision.* The core check left the transaction, and so did the
    nearest-cluster scan and the re-recognition of every unclustered face in
    the asset's Repository. That last one ran two owner-wide vector scans
    per noise face on every face apply. Staleness is bounded, not accepted.
    A face deleted since the plan is skipped. A neighbour whose cluster
    changed is joined where it is now, and the plan never stores a cluster
    id. A face inserted since the plan is in the id range, because
    `face_items.id` is now `AUTOINCREMENT` and never reused: this is the one
    baseline change. A face inserted since the plan that is still
    unclustered is decided too, with a neighbour count that is a lower
    bound. What is left: a planned neighbour deleted since the plan still
    counts toward the core count; more than 128 inserts between a plan and
    its transaction are not seen; and an apply re-decides only the
    unclustered faces near its own faces, not every unclustered face in the
    Repository. Such faces converge on the next apply near them, or at a
    rebuild.
  - *Rebuild ordering.* No lock. The reset deletes only automatic
    memberships (`DeleteAutomaticFaceClusterMembersForScope`), so a manual
    correction is never snapshotted and restored, and one made during the
    rebuild stands. Each rebuild step plans one face on the query-only pool
    and decides it in its own writer transaction with the same
    `recognizePlannedTx`. A face that an apply or a correction clustered
    meanwhile is skipped, a face an apply inserted meanwhile is a neighbour,
    and an apply during the rebuild needs no generation check: its own
    transaction decides against the same current state. Two rebuilds may
    overlap; every step still writes a valid assignment, so the second only
    repeats work. Person corrections no longer wait for a rebuild.
    `TestClusterRebuildAndFaceApplyInterleaveWithoutLostOrDuplicateAssignments`
    parks the rebuild after its reset and between a step's plan and its
    transaction. `TestConcurrentlyPlannedFacesOfOneNewPersonFormOneCluster`
    and `TestFaceApplyJoinsTheClusterItsNeighboursAreInWhenItCommits` cover
    applies. Each fails when its re-check is removed.
  - *Apply audit.* No `Apply` callback does file I/O (`tx-purity` checks it
    statically) or takes a lock or waits. Face apply was the only offender.
    The scan, trash, recovery, and staging callbacks are clean, but trash
    and recovery hold their service mutex across the coordinator wait,
    outside the transaction; Phase 4 owns that (see below).
  - *Baselines.* The `tx-purity` baseline entry for `isCoreFaceDBSCAN` is
    deleted and the baseline is empty. `package-size` for `service` and
    `catalog/repo`, and `catalog-sql-sites` for `service`, fell. Unused
    cluster queries (`MergeFaceClusters`, `CopyFaceClusterMembersToCluster`,
    `DeleteFaceClusterMembersByCluster`, `GetClusterMergeCandidates`,
    `GetManualFaceClusterMembershipsForScope`, `CountIncrementalFaceNeighbors`)
    were deleted to stay under the `repo` ceiling.

### Phase 4 — Short handle lifetimes

- Close handles before any wait on the commit coordinator, the governor, the
  network, inference, or an HTTP body. This covers each path in Phase 0.
- Make `SessionManager` open handles outside `sm.mu`.
- Found by RA3: `trash.Service` and `recovery.Service` hold their service
  mutex while they wait for the commit coordinator, so a second user action
  waits for that mutex with no deadline. Shorten the hold, or bound the
  wait, and name what remains in the lock order.

### Phase 5 — Queue recovery after a forced stop

- At startup, once runtime ownership proves that no other process owns the
  QueueDB, return River jobs left `running` to `available`. Do not wait an
  hour for River's stuck-job rescue.
- Record this behavior beside the
  [disposable macro queue](../../../.agents/decisions/2026-08-30-catalog-truth-disposable-macro-queue.md)
  decision.

## Validation boundaries

- Every Phase 0 test and the stress test pass. Under the stress test, a
  goroutine dump shows no goroutine waiting for a Repository or a Storage
  Location.
- Each lifecycle operation either completes or returns busy within its
  deadline while handles are open. No original or private write lands in a
  tree after its reconnect, remove, or register-copy commits.
- The architecture test rejects an unbounded wait, and the lock order in
  `docs/architecture.md` names every blocking resource that remains.
- After a forced kill during processing, no River job stays `running` once
  startup completes.
- `task server:test`, `task atlas:check`, and the `storage-recovery` E2E
  slice are green.
