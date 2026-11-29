# Decision: Repository access is a maintenance barrier over handles that never wait

Status: implemented 2026-11-29. Decided 2026-10-28 and landed in rc.1 steps
RA0–RA4 (#286–#289 and RA4), which completed and deleted the
repository-access plan. It replaces the read/write lease that
[postmortem 0004](../postmortems/0004-repository-lease-deadlocks.md) traced
four deadlocks to. The queue half of RA4 is its own record:
[2026-11-29-queue-startup-requeue.md](2026-11-29-queue-startup-requeue.md).

## Problem

`RepositoryAccessCoordinator` was a per-Repository FIFO read/write gate that
preferred writers and was not reentrant, with a second gate of the same kind
per Storage Location. Every `RepositoryFS` and `RepositoryFile` held a read
lease until Close; fourteen lifecycle call sites took write leases. One
queued lifecycle operation made every later handle wait, so any nested
acquisition deadlocked, and so did any wait for another resource (the
governor, SQLite's writer, the network) while a lease was held. Each new
caller could reintroduce such a cycle and review could not see it: the
2026-08-31 governor cycle and the 2026-10-28 upload, face, and register-copy
cycles all had this shape. The mitigation bounded every lease wait to
`RepositoryLeaseWait` (30 s), which turned a wedge into a 30-second stall and
a busy error, not a correct answer, and seven paths still held a handle
across an unrelated wait.

## Decision

**Fixed contracts.**

- *No write after commit.* No original or private write lands in a tree
  after a reconnect, register-copy, remove, or Storage Location change of
  that tree commits.
- *Open handles drain.* A lifecycle operation that changes a path or
  identity starts only after every handle already open on the affected
  Repositories has closed, or it returns busy within its deadline.
- *Every wait has a deadline.* No production code waits on the lifecycle
  mutex, a barrier, runtime ownership, the governor, the commit coordinator,
  or SQLite's writer with a context that cannot end. The Atlas
  `bounded-waits` rule enforces it, with no baseline.
- *The catalog transaction does no file I/O and takes no lock.* Files are
  read or written before the transaction or after it commits; work that must
  be ordered against other writers plans before the transaction and
  re-checks inside it (face recognition, RA3). The `tx-purity` baseline is
  empty.

**Readers fail fast; they never queue.** `RepositoryFSFactory.OpenContext`
counts the handle in `server/internal/storage/access` under a short mutex,
then re-reads the catalog row; under a barrier, a Storage Location barrier, or
a `maintenance` row it answers `ErrRepositoryBusy` at once. Busy is a retry
everywhere: River jobs snooze (`queue.RepositoryBusySnooze`, 5 s, no failure
budget spent), `api.WriteProblem` answers the 503 `repository/busy` Problem
with `Retry-After: 5`, and a busy merge keeps its upload session.

**Lifecycle operations use a barrier, not a write lease.** Remove,
Repository reconnect, register-copy, Storage Location reconnect, and Storage
Location delete enter maintenance under their lifecycle mutex (in memory, and
in the catalog row where a row can describe it), wait with a deadline for the
open handles to drain, do their work, commit, and leave. Because the barrier
is a state and not a held lock, the operation may wait for SQLite's writer
without a cycle: no reader waits on it. Startup recovery ends any catalog
maintenance an interrupted operation left. Lifecycle operations exclude one
another through a separate per-Repository and per-Location lifecycle mutex
with a bounded wait, which handles never touch. Rename, add, initialize, open,
adopt-primary, and the reconciler need no barrier and take only that mutex.

**Handles live only as long as the disk work.** A handle is closed before
its holder waits for governor admission, the network, inference, or SQLite's
writer (RA4): scan walk and hash turns, Trash, and recovery touch the disk in
short handle windows and commit outside them; upload bodies and cloud
downloads stream through `sourcing.StagingWriter`, which buffers a segment in
memory and opens the staging file only to append it; video frames close the
handle before inference; `SessionManager` persists manifests after releasing
its mutex. The one handle kept across a wait is one streaming its own file's
bytes to an HTTP client (media, downloads, recovery export): the handle is the
read, and the barrier's drain deadline bounds it.

**No service mutex across the writer.** Trash actions exclude one another
through claims on the Assets, entries, trash records, and restore targets
they touch: a conflicting user action is refused busy at once, and expiry,
recovery, and rebuild skip what is claimed until their next pass. Recovery's
receipt mutex covers only the receipt file work; audits commit after it is
released.

The resulting order of every blocking resource, and the rule "never wait
while holding something another waiter needs", is
[Lock order](../../docs/architecture.md#lock-order).

**The central catalog stays the only runtime truth**; a catalog per
Repository was rejected (see Alternatives).

Known limit: `DownloadAssets` writes its zip headers before it opens the first
original, so a busy Repository there ends the stream instead of answering a
Problem.

## Alternatives considered

**Keep the lease and its bounds (the mitigation)** — rejected. Every new
caller could still close a cycle; the bound turns each into a 30-second stall
and a busy error instead of a correct answer.

**Make the lease reentrant by carrying it in the context** — rejected. It
hides the nesting and still cycles with SQLite's writer and the governor.

**No in-process exclusion, as in Immich and PhotoPrism, where in-flight work
fails after a path moves** — rejected. Lumilio promises that no write lands in
a tree after reconnect or remove commits, so open handles have to drain. The
barrier keeps that promise with readers that never wait.

**A SQLite catalog per Repository** — rejected. Search, people, albums,
events, and the Agent work across Repositories and would need `ATTACH`
fan-out without cross-Repository indexes; WAL mode gives no atomic commit
across database files; SQLite on removable or network storage risks lock and
durability failures; and migrations and owner partitioning would split across
files.

**Bound the Trash and recovery service mutexes instead of removing the hold**
— rejected for Trash. A bounded mutex still makes every second action wait
behind the first one's writer wait, then fail; claims refuse only a real
conflict and never wait. Recovery keeps its mutex because it never waits
while holding it.

**Close the handle of an HTTP media stream once its file is open** —
rejected for now. The open file outlives the handle, so a barrier operation
could proceed while bytes are still read from the tree; on Windows an open
file blocks renaming its directory, so the operation would fail part-way
instead of answering busy within its deadline.
