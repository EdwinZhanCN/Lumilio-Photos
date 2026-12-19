package store

import (
	"errors"
	"fmt"
	"strings"

	"lumilio.dev/server/internal/kernel/db"
	"lumilio.dev/server/internal/kernel/id"
	"lumilio.dev/server/internal/kernel/owner"
	"lumilio.dev/server/internal/receipt"
	receiptstore "lumilio.dev/server/internal/receipt/store"
	"lumilio.dev/server/internal/upload"
)

// ErrNotFound is a staging commit that has no row: the `(no row)` of the
// machine (a Repository's removal took it, amendment 103).
var ErrNotFound = errors.New("upload store: staging commit not found")

// StagingCommits is the only writer of repository_staging_commits: machine
// repository-staging-commit.
type StagingCommits struct{}

// New is the facts of a staging commit to create: the bytes are durable at
// StagingPath and hashed (legacy: CreateRepositoryStagingCommit).
type New struct {
	Repository       id.ID
	Owner            owner.UserID
	SourceKind       string // upload.SourceUpload or upload.SourceCloud
	StagingPath      string
	OriginalFilename string
	MimeType         string
	FullHash         string // lower-cased here
	FileSize         int64
	QuickFingerprint string // "" for none
	QuickVersion     string // "" for none
}

func (n New) check() error {
	switch {
	case n.Repository.IsZero(), n.Owner <= 0, strings.TrimSpace(n.StagingPath) == "",
		strings.TrimSpace(n.OriginalFilename) == "", strings.TrimSpace(n.MimeType) == "", n.FileSize < 0:
		return fmt.Errorf("%w: a staging commit names its Repository, owner, path, file name, type and size", upload.ErrInvalid)
	case n.SourceKind != upload.SourceUpload && n.SourceKind != upload.SourceCloud:
		return fmt.Errorf("%w: source kind %q", upload.ErrInvalid, n.SourceKind)
	case len(n.FullHash) != 64:
		return fmt.Errorf("%w: a content hash is 64 digits", upload.ErrInvalid)
	}
	return nil
}

// Created is a new row and, for Enqueue, its ingest receipt.
type Created struct {
	Commit  id.ID
	Receipt id.ID // zero for Create
}

// Every function takes the owner.Scope first (INV-07): a row the scope does not
// see reads as `(no row)` and is not written; a create names an owner the scope
// sees. Work that belongs to no user passes owner.System().

// Create is `create`: it inserts the row `prepared` (a cloud source; the
// materializer's journal). The commit id is new.
func (StagingCommits) Create(scope owner.Scope, n New) db.Write[Created] {
	return func(tx db.Tx) (Created, error) {
		if err := n.check(); err != nil {
			return Created{}, err
		}
		if !scope.Sees(n.Owner) {
			return Created{}, fmt.Errorf("%w: the scope does not see owner %d", upload.ErrInvalid, n.Owner)
		}
		cid := tx.NewID()
		if err := insert(tx, cid, n); err != nil {
			return Created{}, err
		}
		return Created{Commit: cid}, nil
	}
}

// Enqueue is the upload commit (legacy: Service.EnqueueStagingCommit): the row
// `prepared` and its ingest receipt (operation-receipt E1) become visible in one
// transaction, and the receipt id is the upload's handle. A failed transaction
// leaves the staged file with the caller, which may quarantine it.
func (StagingCommits) Enqueue(scope owner.Scope, n New) db.Write[Created] {
	return func(tx db.Tx) (Created, error) {
		if err := n.check(); err != nil {
			return Created{}, err
		}
		if !scope.Sees(n.Owner) {
			return Created{}, fmt.Errorf("%w: the scope does not see owner %d", upload.ErrInvalid, n.Owner)
		}
		if n.SourceKind != upload.SourceUpload {
			return Created{}, fmt.Errorf("%w: only an upload has an ingest receipt", upload.ErrInvalid)
		}
		cid, rid := tx.NewID(), tx.NewID()
		if err := insert(tx, cid, n); err != nil {
			return Created{}, err
		}
		if err := receiptstore.Create(tx, rid, receipt.KindIngest, cid.String()); err != nil {
			return Created{}, err
		}
		return Created{Commit: cid, Receipt: rid}, nil
	}
}

// insert is `create`: the row's state is stepped from what the id names, `(no
// row)` or an existing row's state (DESIGN 5.3, amendment 443). From `(no row)`
// the cell gives the state the row is written in; an existing row answers its
// cell's refusal and nothing is written.
func insert(tx db.Tx, cid id.ID, n New) error {
	from := upload.StagingNoRow
	if c, found, err := load(tx, cid); err != nil {
		return err
	} else if found {
		from = c.State
	}
	to, err := upload.DecideStagingCreate(from)
	if err != nil {
		return fmt.Errorf("staging commit %s: %w", cid, err)
	}
	err = insertStagingCommit(tx, insertStagingCommitParams{
		CommitID: cid.String(), RepositoryID: n.Repository.String(), OwnerID: int64(n.Owner), SourceKind: n.SourceKind,
		StagingPath: n.StagingPath, OriginalFilename: n.OriginalFilename, MimeType: n.MimeType,
		FullHash: strings.ToLower(n.FullHash), FileSize: n.FileSize,
		QuickFingerprint: nullable(n.QuickFingerprint), QuickFingerprintVersion: nullable(n.QuickVersion),
		CreatedAt: db.TimeOf(tx.Now()), Status: string(to),
	})
	if err != nil {
		return fmt.Errorf("insert staging commit: %w", err)
	}
	return nil
}

// Get reads a staging commit; found is false for `(no row)`.
func (StagingCommits) Get(scope owner.Scope, cid id.ID) db.Read[*upload.StagingCommit] {
	return func(q db.Query) (*upload.StagingCommit, error) {
		c, found, err := loadScoped(q, scope, cid)
		if err != nil || !found {
			return nil, err
		}
		return &c, nil
	}
}

// Claim is `claim` (a materialize attempt starts, also a retry or a recovery):
// prepared, committing and committed go to committing; committed regresses.
// A quarantined or completed row refuses, and so does a missing one
// (ErrNotFound joined with the table's refusal).
func (StagingCommits) Claim(scope owner.Scope, cid id.ID) db.Write[upload.StagingCommit] {
	return transition(scope, cid, upload.StagingOnClaim, upload.StagingCommitting, func(tx db.Tx) (int64, error) {
		return claimStagingCommit(tx, claimStagingCommitParams{CommitID: cid.String(), UpdatedAt: db.TimeOf(tx.Now())})
	})
}

// SetTarget is `set-target`: the inbox path chosen (also after a collision
// re-pick). Only prepared and committing rows take it; the state is unchanged.
func (StagingCommits) SetTarget(scope owner.Scope, cid id.ID, target string) db.Write[upload.StagingCommit] {
	return func(tx db.Tx) (upload.StagingCommit, error) {
		if strings.TrimSpace(target) == "" {
			return upload.StagingCommit{}, fmt.Errorf("%w: a target path", upload.ErrInvalid)
		}
		return transition(scope, cid, upload.StagingOnSetTarget, "", func(tx db.Tx) (int64, error) {
			return setStagingCommitTarget(tx, setStagingCommitTargetParams{
				CommitID: cid.String(), TargetPath: &target, UpdatedAt: db.TimeOf(tx.Now()),
			})
		})(tx)
	}
}

// MarkOnDisk is `mark-on-disk`: the bytes are at the target. prepared,
// committing and committed go to committed.
func (StagingCommits) MarkOnDisk(scope owner.Scope, cid id.ID, target string) db.Write[upload.StagingCommit] {
	return func(tx db.Tx) (upload.StagingCommit, error) {
		if strings.TrimSpace(target) == "" {
			return upload.StagingCommit{}, fmt.Errorf("%w: a target path", upload.ErrInvalid)
		}
		return transition(scope, cid, upload.StagingOnMarkOnDisk, upload.StagingCommitted, func(tx db.Tx) (int64, error) {
			return markStagingCommitOnDisk(tx, markStagingCommitOnDiskParams{
				CommitID: cid.String(), TargetPath: &target, UpdatedAt: db.TimeOf(tx.Now()),
			})
		})(tx)
	}
}

// Complete is `complete`: the entry and the Asset are recorded, the failure
// fields cleared. committing and committed go to completed; a completed row
// completes again (idempotent, rewritten as the old UPDATE did).
func (StagingCommits) Complete(scope owner.Scope, cid, entry, asset id.ID) db.Write[upload.StagingCommit] {
	return func(tx db.Tx) (upload.StagingCommit, error) {
		if entry.IsZero() || asset.IsZero() {
			return upload.StagingCommit{}, fmt.Errorf("%w: a completed commit names its entry and Asset", upload.ErrInvalid)
		}
		return transition(scope, cid, upload.StagingOnComplete, upload.StagingCompleted, func(tx db.Tx) (int64, error) {
			e, a := entry.String(), asset.String()
			return completeStagingCommit(tx, completeStagingCommitParams{
				CommitID: cid.String(), EntryID: &e, AssetID: &a, CompletedAt: db.TimeOf(tx.Now()),
			})
		})(tx)
	}
}

// Quarantine is `quarantine`: the row fails with a durable code and the bytes
// are in failed/ at failedPath. Any state but quarantined and completed takes
// it; a quarantined row keeps its first failure fields (refused). The caller
// has made the amendment-101 View (upload.VerdictFor) and settles the ingest
// receipt failed in the same transaction through receipt/store.
func (StagingCommits) Quarantine(scope owner.Scope, cid id.ID, failedPath, code, detail string) db.Write[upload.StagingCommit] {
	return func(tx db.Tx) (upload.StagingCommit, error) {
		if !upload.ValidFailureCode(code) || strings.TrimSpace(failedPath) == "" {
			return upload.StagingCommit{}, fmt.Errorf("%w: a quarantine names a failure code and the path of the bytes", upload.ErrInvalid)
		}
		return transition(scope, cid, upload.StagingOnQuarantine, upload.StagingQuarantined, func(tx db.Tx) (int64, error) {
			return quarantineStagingCommit(tx, quarantineStagingCommitParams{
				CommitID: cid.String(), StagingPath: failedPath, FailureCode: &code, FailureDetail: nullable(detail),
				UpdatedAt: db.TimeOf(tx.Now()),
			})
		})(tx)
	}
}

// transition is one write: load the row, derive its state, ask the table
// (upload.Take) for ev to want, then run the event's one statement (write),
// which must write exactly the row. want "" names no state change
// (set-target): the state stays and the cell must name it. The row is read
// again after the write, so the state returned is derived from what was
// written.
func transition(scope owner.Scope, cid id.ID, ev upload.StagingEvent, want upload.StagingState,
	write func(tx db.Tx) (int64, error)) db.Write[upload.StagingCommit] {
	return func(tx db.Tx) (upload.StagingCommit, error) {
		c, found, err := loadScoped(tx, scope, cid)
		if err != nil {
			return upload.StagingCommit{}, err
		}
		from := upload.StagingNoRow
		if found {
			from = c.State
		}
		to := want
		if to == "" {
			to = from
		}
		if err := upload.Take(upload.StagingTable, from, ev, to); err != nil {
			if !found {
				return upload.StagingCommit{}, fmt.Errorf("%w: %w", ErrNotFound, err)
			}
			return upload.StagingCommit{}, err
		}
		n, err := write(tx)
		if err != nil {
			return upload.StagingCommit{}, fmt.Errorf("staging commit %s: %w", ev, err)
		}
		if n != 1 {
			return upload.StagingCommit{}, fmt.Errorf("staging commit %s: %d rows written", ev, n)
		}
		c, found, err = load(tx, cid)
		if err != nil {
			return upload.StagingCommit{}, err
		}
		if !found || c.State != to {
			return upload.StagingCommit{}, fmt.Errorf("staging commit %s: the row reads %q after the write, the cell stepped to %q", ev, c.State, to)
		}
		return c, nil
	}
}

// PendingStagingPaths is the staging paths of a Repository's commits in
// prepared, committing or committed: the files the work/ recovery and the
// staging sweep keep (legacy: ListPendingRepositoryStagingPaths). It is the
// read of this table's writer unit that DESIGN 8.2 step 5 and 6.4 name.
func PendingStagingPaths(q db.Query, repository id.ID) ([]string, error) {
	rows, err := pendingStagingPaths(q, pendingStagingPathsParams{RepositoryID: repository.String()})
	if err != nil {
		return nil, err
	}
	var out []string
	for _, r := range rows {
		out = append(out, r.StagingPath)
	}
	return out, nil
}

// nullable is NULL for "".
func nullable(s string) *string {
	if s == "" {
		return nil
	}
	return &s
}
