package store

import (
	"errors"
	"fmt"

	"lumilio.dev/server/internal/kernel/db"
	"lumilio.dev/server/internal/kernel/id"
	"lumilio.dev/server/internal/kernel/owner"
	"lumilio.dev/server/internal/upload"
)

// loadScoped is load for a scope: a row of an owner the scope does not see is
// `(no row)`.
func loadScoped(q db.Query, scope owner.Scope, cid id.ID) (upload.StagingCommit, bool, error) {
	c, found, err := load(q, cid)
	if err != nil || !found || !scope.Sees(c.Owner) {
		return upload.StagingCommit{}, false, err
	}
	return c, true, nil
}

// load is the row of a staging commit; found is false for `(no row)`.
func load(q db.Query, cid id.ID) (upload.StagingCommit, bool, error) {
	r, err := stagingCommitByID(q, stagingCommitByIDParams{CommitID: cid.String()})
	if errors.Is(err, db.ErrNoRows) {
		return upload.StagingCommit{}, false, nil
	}
	if err != nil {
		return upload.StagingCommit{}, false, err
	}
	c := upload.StagingCommit{
		Owner: owner.UserID(r.OwnerID), SourceKind: r.SourceKind, StagingPath: r.StagingPath, TargetPath: deref(r.TargetPath),
		OriginalFilename: r.OriginalFilename, MimeType: r.MimeType, FullHash: r.FullHash, FileSize: r.FileSize,
		QuickFingerprint: deref(r.QuickFingerprint), QuickFingerprintVersion: deref(r.QuickFingerprintVersion),
		State: upload.StagingState(r.Status), FailureCode: deref(r.FailureCode), FailureDetail: deref(r.FailureDetail),
		CreatedAt: r.CreatedAt.Time, UpdatedAt: r.UpdatedAt.Time,
	}
	var perr error
	if c.ID, perr = id.Parse(r.CommitID); perr != nil {
		return c, false, fmt.Errorf("upload store: bad commit id %q: %w", r.CommitID, perr)
	}
	if c.Repository, perr = id.Parse(r.RepositoryID); perr != nil {
		return c, false, fmt.Errorf("upload store: bad repository id %q: %w", r.RepositoryID, perr)
	}
	if r.EntryID != nil {
		if c.Entry, perr = id.Parse(*r.EntryID); perr != nil {
			return c, false, perr
		}
	}
	if r.AssetID != nil {
		if c.Asset, perr = id.Parse(*r.AssetID); perr != nil {
			return c, false, perr
		}
	}
	if r.CompletedAt.Valid {
		c.CompletedAt = r.CompletedAt.Time
	}
	return c, true, nil
}

func deref(s *string) string {
	if s == nil {
		return ""
	}
	return *s
}
