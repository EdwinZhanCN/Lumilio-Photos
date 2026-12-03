// Package admission decides, per registered Repository, whether an
// operation may run on it now, from the catalog facts of a
// [server/internal/storage.Repository] and optional live write facts.
//
// [OpenOriginal] admits reading an original from the Repository's own
// reachability; Storage Location status, capacity, and a manual write pause
// do not participate. [Upload] admits upload and cloud materialization:
// verification activity does not refuse writes, a pause and the space policy
// do. A [Decision] keeps every simultaneous reason as a closed code
// ([Offline], [Paused], [LowSpace], …), and [CheckUpload] answers the first
// one as a stable sentinel error for HTTP and service boundaries
// ([ErrRepositoryUploadPaused], or the storage package's
// [server/internal/storage.ErrRepositoryOffline] and its kin).
// [WriteFactsFromCapacity] turns a live capacity inspection into write facts
// without inventing a refusal from an unknown volume.
package admission
