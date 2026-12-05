package sourcing

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/google/uuid"
)

// ErrStagingQuarantined marks a staging commit that reached a durable
// quarantined terminal state and must not be retried automatically.
var ErrStagingQuarantined = errors.New("staging commit quarantined")

// StagingQuarantinedError carries the durable failure code and detail recorded
// on a quarantined repository staging commit.
type StagingQuarantinedError struct {
	CommitID uuid.UUID
	Code     string
	Detail   string
	Err      error
}

func newStagingQuarantinedError(commitID uuid.UUID, code, detail string, cause error) *StagingQuarantinedError {
	return &StagingQuarantinedError{
		CommitID: commitID,
		Code:     strings.TrimSpace(code),
		Detail:   strings.TrimSpace(detail),
		Err:      cause,
	}
}

func (e *StagingQuarantinedError) Error() string {
	if e.Detail != "" {
		return fmt.Sprintf("staging commit %s is quarantined (%s): %s", e.CommitID, e.TerminalCode(), e.Detail)
	}
	return fmt.Sprintf("staging commit %s is quarantined (%s)", e.CommitID, e.TerminalCode())
}

func (e *StagingQuarantinedError) Unwrap() error {
	if e.Err != nil {
		return e.Err
	}
	return ErrStagingQuarantined
}

func (e *StagingQuarantinedError) Is(target error) bool {
	return target == ErrStagingQuarantined
}

// TerminalCode returns the non-empty failure code suitable for catalog receipt
// terminal_error recording.
func (e *StagingQuarantinedError) TerminalCode() string {
	if e != nil && e.Code != "" {
		return e.Code
	}
	return "staging_quarantined"
}

// StagingMaterializationError records whether the materializer established a
// durable prepared-asset claim before failing. Sources may clean unclaimed
// staging, but must preserve prepared staging for deterministic resume.
type StagingMaterializationError struct {
	Err      error
	Prepared bool
}

func (e *StagingMaterializationError) Error() string { return e.Err.Error() }
func (e *StagingMaterializationError) Unwrap() error { return e.Err }

func WithStagingOwnership(err error, prepared bool) error {
	if err == nil {
		return nil
	}
	var existing *StagingMaterializationError
	if errors.As(err, &existing) {
		return err
	}
	return &StagingMaterializationError{Err: err, Prepared: prepared}
}

func StagingIsPrepared(err error) bool {
	var ownership *StagingMaterializationError
	return errors.As(err, &ownership) && ownership.Prepared
}

// IngestSourceKind identifies the origin of an asset being ingested.
type IngestSourceKind string

const (
	IngestSourceUpload IngestSourceKind = "upload" // HTTP upload
	IngestSourceCloud  IngestSourceKind = "cloud"  // cloud sync (S3, iCloud, GDrive, etc.)
)

// IngestSource is a unified asset candidate produced by any AssetSource.
// The SourceMaterializer consumes these to validate, materialize, and
// enqueue into the asset ingest pipeline.
type IngestSource struct {
	CommitID                uuid.UUID // durable staging journal identity; River carries only this value
	RepositoryID            uuid.UUID
	OwnerID                 *int32 // nullable; when nil the materializer falls back to repository default
	Kind                    IngestSourceKind
	StagingPath             string // private repository-relative path under .lumilio/
	OriginalFilename        string
	Size                    int64   // optional hint; the materializer always stats the file for the authoritative size
	ContentHash             *string // authoritative full hash for trusted in-place sources
	QuickFingerprint        *string // non-authoritative large-file precheck hint
	QuickFingerprintVersion *string
	Timestamp               time.Time
	ContentType             string
	Metadata                map[string]any // source-specific metadata (e.g. cloud object key, upload session ID)
}

// AssetSource produces IngestSource candidates from a specific origin. The
// callback is synchronous so a source advances durable cursors only after the
// materializer has accepted each candidate.
type AssetSource interface {
	// Kind returns the source kind identifier.
	Kind() IngestSourceKind

	// ForEach visits candidates in source order. Returning an error prevents
	// cursor advancement for the containing source page.
	ForEach(ctx context.Context, consume func(IngestSource) error) error
}
