package upload

import (
	"time"

	"lumilio.dev/server/internal/kernel/id"
	"lumilio.dev/server/internal/kernel/owner"
)

// Source kinds of a staging commit (the CHECK of source_kind).
const (
	SourceUpload = "upload"
	SourceCloud  = "cloud"
)

// Durable failure codes of a quarantined staging commit (legacy:
// sourcing/materializer.go:175,179,213,238,245,261,284).
const (
	FailUnsupportedMedia     = "unsupported_media"
	FailInvalidStagingHandle = "invalid_staging_handle"
	FailStagingContentChange = "staging_content_changed"
	FailTargetConflict       = "target_conflict"
	FailSourceMissing        = "source_missing"
	FailStagingCommitFailed  = "staging_commit_failed"
)

// FailureCodes is the closed set of quarantine codes.
var FailureCodes = []string{
	FailUnsupportedMedia, FailInvalidStagingHandle, FailStagingContentChange,
	FailTargetConflict, FailSourceMissing, FailStagingCommitFailed,
}

// ValidFailureCode reports whether code is one of the closed set.
func ValidFailureCode(code string) bool {
	for _, c := range FailureCodes {
		if c == code {
			return true
		}
	}
	return false
}

// StagingCommit is one row of repository_staging_commits.
type StagingCommit struct {
	ID                      id.ID
	Repository              id.ID
	Owner                   owner.UserID
	SourceKind              string
	StagingPath             string
	TargetPath              string // "" until set
	OriginalFilename        string
	MimeType                string
	FullHash                string
	FileSize                int64
	QuickFingerprint        string
	QuickFingerprintVersion string
	State                   StagingState
	Entry                   id.ID // zero until completed
	Asset                   id.ID // zero until completed
	FailureCode             string
	FailureDetail           string
	CreatedAt               time.Time
	UpdatedAt               time.Time
	CompletedAt             time.Time // zero until completed
}

// Pending reports whether a commit still has staging bytes the work/ recovery
// and the staging sweep must keep: prepared, committing or committed
// (legacy: ListPendingRepositoryStagingPaths).
func (s StagingState) Pending() bool {
	return s == StagingPrepared || s == StagingCommitting || s == StagingCommitted
}

// Terminal reports whether no event leaves the state but a deletion.
func (s StagingState) Terminal() bool { return s == StagingQuarantined || s == StagingCompleted }

// VerdictFor is the event of a failed materialize attempt (amendment 101): a
// failure other than unsupported_media is preceded by one View for an entry
// recorded in the Repository for the row's content hash, present or trashed,
// at any path. When there is one the commit's bytes were imported and the
// attempt takes complete instead of quarantine.
func VerdictFor(code string, entryRecorded bool) StagingEvent {
	if code != FailUnsupportedMedia && entryRecorded {
		return StagingOnComplete
	}
	return StagingOnQuarantine
}

// MoveFailureCode is the code of a failed move of the staging bytes to the
// inbox target (amendment 102, remedy a): `staging_commit_failed` is never the
// verdict of a move whose source is absent. The attempt inspects the target
// again: the row's bytes there are a finished move (ok, no code), another file
// is target_conflict, nothing is source_missing.
func MoveFailureCode(sourceExists, targetExists, targetIsRowBytes bool) (code string, finished bool) {
	switch {
	case targetExists && targetIsRowBytes:
		return "", true
	case targetExists:
		return FailTargetConflict, false
	case !sourceExists:
		return FailSourceMissing, false
	}
	return FailStagingCommitFailed, false
}

// DecideStagingCreate is repository-staging-commit `create` (DESIGN 5.3,
// amendment 443): from `(no row)` the state of the new row is the cell's,
// `prepared`; an existing row answers its cell's refusal (the primary key).
func DecideStagingCreate(from StagingState) (StagingState, error) {
	return after(StagingTable, from, StagingOnCreate)
}
