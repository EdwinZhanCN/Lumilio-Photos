// Package access is the in-process access state of every Repository and
// Storage Location: who may open a handle, and which lifecycle operations
// exclude one another. It holds no catalog or filesystem state; the storage
// package consults it when it opens a Repository handle and when it runs a
// lifecycle operation.
//
// # Handles fail fast
//
// A Repository handle is admitted at once or refused with
// [ErrRepositoryBusy] ([RepositoryAccessCoordinator.AdmitHandle]). A handle
// never waits for a Repository, so no reader queues behind a lifecycle
// operation, and through it behind SQLite's writer.
//
// # The lifecycle mutex
//
// Lifecycle operations exclude one another through a FIFO shared/exclusive
// mutex with a bounded wait
// ([RepositoryAccessCoordinator.AcquireRepositoryLifecycleContext],
// [RepositoryAccessCoordinator.AcquireStorageLocationLifecycleContext],
// [RepositoryAccessCoordinator.AcquireStorageLocationChildLifecycleContext]).
// A Repository's mutex is exclusive; a Storage Location's is shared by the
// operations on its child Repositories and exclusive for an operation on the
// Location. Handles never take it. A wait without a deadline of its own ends
// after [RepositoryLeaseWait].
//
// # The maintenance barrier
//
// An operation that changes a path or an identity enters a
// [MaintenanceBarrier] under its lifecycle mutex
// ([RepositoryAccessCoordinator.EnterMaintenance],
// [RepositoryAccessCoordinator.EnterStorageLocationMaintenance]). From then
// on every new handle is refused; [MaintenanceBarrier.DrainContext] waits,
// with a deadline, for the handles already open to close, and answers
// [ErrRepositoryBusy] at the deadline. A Storage Location's barrier covers its
// child Repositories. [MaintenanceBarrier.Leave] lifts it.
//
// The order of these resources against runtime ownership and SQLite's writer
// is in docs/architecture.md ("Lock order").
package access
