package store

import (
	"fmt"
	"time"

	"lumilio.dev/server/internal/kernel/db"
	"lumilio.dev/server/internal/kernel/owner"
	"lumilio.dev/server/internal/place"
	"lumilio.dev/server/internal/work/states"
)

// Resolution is the only writer of location_resolution_pipeline_state: machine
// location-resolution-pipeline, the one row (scope 'all') that says whether
// the clusters' names are up to date with the geocoding revision.
type Resolution struct{}

func loadResolution(q db.Query) (*place.ResolutionRow, error) {
	row, err := resolutionRow(q)
	if noRows(err) {
		return nil, nil
	}
	if err != nil {
		return nil, fmt.Errorf("read location resolution state: %w", err)
	}
	r := place.ResolutionRow{Source: uint64(row.SourceRevision), Version: uint64(row.ProjectionVersion), Applied: uint64(row.AppliedRevision)}
	if row.TerminalError != nil {
		r.TerminalError = *row.TerminalError
	}
	return &r, nil
}

// Row reads the row, nil for none.
func (Resolution) Row() db.Read[*place.ResolutionRow] {
	return func(q db.Query) (*place.ResolutionRow, error) { return loadResolution(q) }
}

// Request is the event request inside the caller's transaction (legacy:
// RequestLocationResolutionTx): the source revision is the larger of the
// stored and the geocoding revision given, the version moves on and a
// terminal error is cleared, so the row is pending after it from every state.
func (Resolution) Request(tx db.Tx, revision uint64) error {
	if revision == 0 {
		return fmt.Errorf("%w: invalid geocoding revision", place.ErrIncomplete)
	}
	row, err := loadResolution(tx)
	if err != nil {
		return err
	}
	if _, err := place.DecideResolutionRequest(place.ResolutionOf(row)); err != nil {
		return err
	}
	err = requestResolution(tx, requestResolutionParams{SourceRevision: int64(revision), UpdatedAt: db.TimeOf(tx.Now())})
	if err != nil {
		return fmt.Errorf("request location resolution: %w", err)
	}
	return nil
}

// RequestWrite is Request as one write.
func (r Resolution) RequestWrite(revision uint64) db.Write[struct{}] {
	return func(tx db.Tx) (struct{}, error) { return struct{}{}, r.Request(tx, revision) }
}

// RetryTerminal is the event retry (legacy: retryPlaces, retry.go:196-200): a
// row that holds a terminal error is requested again at its source revision;
// every other state is not selected. It reports whether a row was accepted.
func (r Resolution) RetryTerminal(tx db.Tx) (bool, error) {
	row, err := loadResolution(tx)
	if err != nil {
		return false, err
	}
	from := place.ResolutionOf(row)
	if _, err := place.DecideResolutionRetry(from); err != nil {
		return false, err
	}
	if from != place.ResolutionTerminalFailed {
		return false, nil
	}
	return true, r.Request(tx, row.Source)
}

// Fail is the event terminal-failure (legacy: applyProjectionTerminalFailures
// kind location_resolution) for a delivery derived at (source, version): a
// pending or terminal-failed row at that revision and version records the
// error; a row whose revision or version moved since the delivery keeps its
// state and nothing is written (catalog_handlers.go:435-438, amendment 495);
// an applied or absent row refuses and changes nothing.
func (Resolution) Fail(source, version uint64, msg string) db.Write[struct{}] {
	return func(tx db.Tx) (struct{}, error) {
		row, err := loadResolution(tx)
		if err != nil {
			return struct{}{}, err
		}
		_, write, err := place.DecideResolutionTerminal(row, source, version, msg)
		if err != nil {
			return struct{}{}, err
		}
		if !write {
			return struct{}{}, nil
		}
		err = failResolution(tx, failResolutionParams{
			TerminalError: &msg, UpdatedAt: db.TimeOf(tx.Now()), SourceRevision: int64(source), ProjectionVersion: int64(version),
		})
		if err != nil {
			return struct{}{}, fmt.Errorf("record location resolution failure: %w", err)
		}
		return struct{}{}, nil
	}
}

// PreparedResolution is one bounded batch of provider and cache work (legacy:
// PreparedLocationResolution): the outcomes of up to 25 clusters, whether
// none is left, and how long to wait before the next batch.
type PreparedResolution struct {
	// Revision is the geocoding revision the batch was prepared at.
	Revision  int64
	Items     []Resolved
	Complete  bool
	NextDelay time.Duration
}

// Commit applies a prepared batch (events apply-partial, apply-complete and
// apply-disabled, or commit-stale and commit-duplicate): the claim is decided
// by place.DecideResolutionCommit against the row and the geocoding settings
// read in this transaction; the items are written to their clusters, and a
// complete batch, or any batch while geocoding is disabled, advances the
// applied revision to the version (legacy: applyProjections and
// ApplyPreparedLocationResolutionTx).
func (Resolution) Commit(sc owner.Scope, p PreparedResolution, version uint64) db.Write[CommitResult] {
	return func(tx db.Tx) (CommitResult, error) {
		if p.Revision <= 0 || version == 0 {
			return CommitResult{}, fmt.Errorf("%w: location resolution commit", place.ErrIncomplete)
		}
		row, err := loadResolution(tx)
		if err != nil {
			return CommitResult{}, err
		}
		g, err := loadGeocoding(tx)
		if err != nil {
			return CommitResult{}, err
		}
		dec, err := place.DecideResolutionCommit(row, place.ResolutionClaim{Revision: p.Revision, Version: version, Complete: p.Complete},
			place.ResolutionFacts{RevisionMatches: g.Revision == p.Revision, Enabled: g.Geocoding.IsEnabled()})
		if err != nil {
			return CommitResult{}, err
		}
		res := CommitResult{Outcome: dec.Outcome, Event: string(dec.Event)}
		if dec.Outcome != place.CommitApplied {
			return res, nil
		}
		if dec.Items {
			if err := (Clusters{}).applyResolved(sc, tx, p.Items); err != nil {
				return CommitResult{}, err
			}
		}
		if dec.Advance {
			if err := advanceResolution(tx, advanceResolutionParams{
				UpdatedAt: db.TimeOf(tx.Now()), SourceRevision: p.Revision, ProjectionVersion: int64(version),
			}); err != nil {
				return CommitResult{}, fmt.Errorf("advance location resolution projection: %w", err)
			}
		}
		return res, nil
	}
}

// Derive is the deriver's read (legacy: scheduler.go:363): the row and the
// geocoding settings are read in one snapshot and the delivery is returned
// exactly when place.ResolutionDue says so.
func (Resolution) Derive() db.Read[states.Plan] {
	return func(q db.Query) (states.Plan, error) {
		row, err := loadResolution(q)
		if err != nil || row == nil {
			return states.Plan{}, err
		}
		g, err := loadGeocoding(q)
		if err != nil {
			return states.Plan{}, err
		}
		k, due := place.ResolutionDue(row, g.Revision)
		if !due {
			return states.Plan{}, nil
		}
		return states.Plan{Due: []states.Insert{{Kind: place.Kind, Key: k.String(), Group: place.GroupResolution, Priority: states.Background}}}, nil
	}
}
