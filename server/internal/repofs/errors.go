package repofs

import "errors"

var (
	// ErrStopped: the generation's fence is closed; nothing touched the disk.
	ErrStopped = errors.New("repofs: the generation has ended")
	// ErrOffline: the Repository's root cannot be opened, or (a handle) its
	// .lumiliorepo is missing or unreadable (amendment 472). Its text is the
	// old one's, "repository is offline".
	ErrOffline = errors.New("repository is offline")
	// ErrBusy: admission through the access barrier was refused at once
	// (repository/busy, INV-52), or another program keeps the file to move open
	// (Windows). Later it may work.
	ErrBusy = errors.New("repofs: repository is busy")
	// ErrPathInvalid: a repository-relative path is not valid (3.4).
	ErrPathInvalid = errors.New("repofs: invalid repository-relative path")
	// ErrPathNamespace: a path is in the wrong namespace for the function.
	ErrPathNamespace = errors.New("repofs: repository path is outside the requested namespace")
	// ErrDestinationExists: a no-replace operation found its destination taken.
	ErrDestinationExists = errors.New("repofs: destination exists")
	// ErrEntryUnsupported: the entry or the volume cannot do what was asked
	// (a non-regular file, or a volume with neither links nor a no-replace rename).
	ErrEntryUnsupported = errors.New("repofs: repository entry unsupported")
	// ErrImmutableConflict: a file is already there with other bytes.
	ErrImmutableConflict = errors.New("repofs: immutable file holds different bytes")
	// ErrSourceChanged: the source of a publish is not the size the caller read.
	ErrSourceChanged = errors.New("repofs: the source is not the size the caller read")
	// ErrIdentityChanged: the file at a path is not the one the caller saw.
	ErrIdentityChanged = errors.New("repofs: the file is not the one that was moved")
	// ErrMarkerIdentity: the marker is not valid or names another Repository
	// (the open of a handle, ProveAbsent), or it changed under a guarded write.
	ErrMarkerIdentity = errors.New("repofs: marker identity changed")
	// ErrVolumeRules: the volume rules are the zero value or not valid (INV-48).
	ErrVolumeRules = errors.New("repofs: volume rules are not set")
	// ErrWrongRepository: a proof or a handle names another Repository.
	ErrWrongRepository = errors.New("repofs: proof names another repository")
	// ErrTreeUnrepairable: the Repository's layout has an entry of the wrong
	// kind or one that cannot be read; nothing was written (8.2 step 5).
	ErrTreeUnrepairable = errors.New("repofs: repository layout cannot be repaired")
	// ErrNotEmpty is returned where a directory was expected to be empty.
	ErrNotEmpty = errors.New("repofs: directory is not empty")
)
