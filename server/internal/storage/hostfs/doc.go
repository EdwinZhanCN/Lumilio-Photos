// Package hostfs samples the host filesystem under Lumilio's storage paths and
// holds the platform code for it. It knows paths, volumes, mounts, open files,
// and lock files; it knows nothing about Repositories, Storage Locations, or
// the catalog, so it never decides admission or risk. Every platform-specific
// file of the storage capability lives here (darwin, linux, windows, and an
// unsupported-platform fallback for each fact).
//
// # Facts
//
//   - [InspectPath] and [InspectPathReadOnly] describe the filesystem that
//     actually backs a path as a [PathInfo]: capacity, filesystem type, mount
//     identity and fingerprint, the capacity group key, network and removable
//     hints, the cloud sync provider ([CloudSyncProvider]), and, for the
//     probing variant only, writability and case sensitivity. The read-only
//     variant creates no probe files, so an observation never causes its own
//     filesystem event.
//   - [GroupCapacityByBackingStorage] folds [PathInfo] values into one
//     [CapacityGroup] per proven backing pool. A key is proven only by a
//     statfs filesystem ID (Linux, Darwin) or a volume GUID path and serial
//     (Windows); an unknown key stays ungrouped and never invents a total.
//   - [StatVolume], [CapacityGroupKeyForPath], [InspectPlatform], and
//     [PlaceholderUnavailable] are the single platform samples the storage
//     observer reads; [IsLinuxMountPoint] reads /proc/self/mountinfo.
//   - [RequireWritable] and [RequireMaterializable] are preflight checks; the
//     second refuses cloud placeholders with [ErrUnavailableCloudPlaceholder]
//     without opening file contents.
//   - [FileIdentity] is the native identity of an opened file (device and
//     inode, or volume serial and file index), and [SyncDirectory] makes a
//     directory's entries durable where the platform can.
//
// # Locks
//
// [AcquireLock] takes the OS advisory lock on a lock file (flock on Darwin
// and Linux, LockFileEx on Windows) and records the holder in it;
// [InspectLock] reports a [LockInfo] only while a process really holds the
// lock, so a crash never leaves a phantom holder. Network filesystems fail
// closed with [ErrLockUnsupported]; a held lock is [ErrLockUnavailable] once
// the context ends. Which file a Repository or Storage Location locks is the
// caller's: see [server/internal/storage.RepositoryLockProvider].
package hostfs
