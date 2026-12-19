package store

import (
	"fmt"

	"lumilio.dev/server/internal/kernel/db"
	"lumilio.dev/server/internal/kernel/id"
	"lumilio.dev/server/internal/kernel/owner"
	"lumilio.dev/server/internal/place"
	"lumilio.dev/server/internal/receipt"
	receiptstore "lumilio.dev/server/internal/receipt/store"
	"lumilio.dev/server/internal/work/states"
)

// Projection is the only writer of location_projection_state and
// location_projection_receipt_scopes: machine location-projection. The
// source-advance event is not written here: the followers of this schema
// (location_projection_*) raise it in the statement that changed the fact.
type Projection struct{}

func loadProjection(sc owner.Scope, q db.Query, repo id.ID, user owner.UserID) (*place.ProjectionRow, error) {
	if !sees(sc, user) {
		return nil, nil
	}
	row, err := projectionRow(q, projectionRowParams{RepositoryID: repo.String(), OwnerID: int64(user)})
	if noRows(err) {
		return nil, nil
	}
	if err != nil {
		return nil, fmt.Errorf("read location projection state: %w", err)
	}
	r := place.ProjectionRow{Source: row.SourceRevision, Published: row.PublishedRevision}
	if row.TerminalError != nil {
		r.TerminalError = *row.TerminalError
	}
	return &r, nil
}

// State reads the projection state of one scope; Absent when there is no row
// or the scope does not see the owner.
func (Projection) State(sc owner.Scope, repo id.ID, user owner.UserID) db.Read[place.ProjectionState] {
	return func(q db.Query) (place.ProjectionState, error) {
		r, err := loadProjection(sc, q, repo, user)
		return place.ProjectionOf(r), err
	}
}

// Row reads the row of one scope, nil for none.
func (Projection) Row(sc owner.Scope, repo id.ID, user owner.UserID) db.Read[*place.ProjectionRow] {
	return func(q db.Query) (*place.ProjectionRow, error) { return loadProjection(sc, q, repo, user) }
}

// Prepared is one bounded turn of a projection, planned from a snapshot
// (legacy: PreparedLocationRebuild). Noop says there is nothing to commit.
type Prepared struct {
	Repository id.ID
	Owner      owner.UserID
	// Source and Published are the revisions of the row it was planned from.
	Source    int64
	Published int64
	Turn      place.Turn
	Noop      bool
}

// Prepare plans one turn for the scope at the source revision the delivery
// was derived for, in one snapshot (legacy: PrepareLocationRebuild). A scope
// with no row, or none the caller sees, is a Noop; a row whose source
// revision is not expected is place.ErrStale. newID names a new cluster.
func (Projection) Prepare(sc owner.Scope, repo id.ID, user owner.UserID, expected int64, newID func() id.ID) db.Read[Prepared] {
	return func(q db.Query) (Prepared, error) {
		if repo.IsZero() || user <= 0 || expected <= 0 {
			return Prepared{}, fmt.Errorf("%w: invalid location projection fence", place.ErrIncomplete)
		}
		row, err := loadProjection(sc, q, repo, user)
		if err != nil {
			return Prepared{}, err
		}
		if row == nil {
			return Prepared{Repository: repo, Owner: user, Source: expected, Turn: place.Turn{Complete: true}, Noop: true}, nil
		}
		if row.Source != expected {
			return Prepared{}, stale("source revision %d, planned for %d", row.Source, expected)
		}
		snap, err := (Clusters{}).Snapshot(sc, repo, user)(q)
		if err != nil {
			return Prepared{}, err
		}
		turn, err := place.PlanTurn(snap.Desired, snap.Stored, newID)
		if err != nil {
			return Prepared{}, err
		}
		p := Prepared{Repository: repo, Owner: user, Source: row.Source, Published: row.Published, Turn: turn}
		if row.Source <= row.Published && len(turn.Mutations) == 0 {
			p.Noop = true
		}
		return p, nil
	}
}

// Commit applies a prepared turn (events apply-partial and apply-complete,
// or commit-stale and commit-duplicate): the claim is decided against the row
// by place.DecideProjectionCommit; an applied turn writes its mutations, a
// complete one publishes the source revision, requests the resolution when
// geocoding is enabled and completes the rebuild receipts whose scopes have
// all published (legacy: applyProjections, catalog_handlers.go:455-490). A
// commit that finds the catalog changed under it is rolled back with
// place.ErrStale.
func (Projection) Commit(sc owner.Scope, p Prepared, version uint64) db.Write[CommitResult] {
	return func(tx db.Tx) (CommitResult, error) {
		if p.Repository.IsZero() || p.Owner <= 0 || p.Source <= 0 || version == 0 {
			return CommitResult{}, fmt.Errorf("%w: location projection commit", place.ErrIncomplete)
		}
		row, err := loadProjection(sc, tx, p.Repository, p.Owner)
		if err != nil {
			return CommitResult{}, err
		}
		dec, err := place.DecideProjectionCommit(row, place.ProjectionClaim{Source: p.Source, Version: version, Complete: p.Turn.Complete})
		if err != nil {
			return CommitResult{}, err
		}
		res := CommitResult{Outcome: dec.Outcome, Event: string(dec.Event)}
		if !dec.Apply {
			return res, nil
		}
		g, err := loadGeocoding(tx)
		if err != nil {
			return CommitResult{}, err
		}
		enabled := g.Geocoding.IsEnabled()
		if err := (Clusters{}).applyMutations(sc, tx, p.Repository, p.Owner, p.Turn.Mutations, enabled); err != nil {
			return CommitResult{}, err
		}
		if !dec.Publish {
			return res, nil
		}
		n, err := publishProjection(tx, publishProjectionParams{
			SourceRevision: p.Source, UpdatedAt: db.TimeOf(tx.Now()), RepositoryID: p.Repository.String(), OwnerID: int64(p.Owner),
		})
		if err != nil {
			return CommitResult{}, fmt.Errorf("publish location projection revision: %w", err)
		}
		if n != 1 {
			return CommitResult{}, stale("publish location projection revision: affected=%d", n)
		}
		if enabled {
			if err := (Resolution{}).Request(tx, uint64(g.Revision)); err != nil {
				return CommitResult{}, fmt.Errorf("enqueue location cluster resolution: %w", err)
			}
		}
		if err := (Projection{}).settleReceipts(tx, p.Repository, p.Owner); err != nil {
			return CommitResult{}, err
		}
		return res, nil
	}
}

// settleReceipts completes the pending rebuild receipts that name this scope
// and whose every scope has published the revision the request moved it to.
func (Projection) settleReceipts(tx db.Tx, repo id.ID, user owner.UserID) error {
	found, err := scopeReceipts(tx, scopeReceiptsParams{RepositoryID: repo.String(), OwnerID: int64(user)})
	if err != nil {
		return fmt.Errorf("read rebuild receipts of a location scope: %w", err)
	}
	for _, r := range found {
		rid, err := parseID(r.ReceiptID)
		if err != nil {
			return fmt.Errorf("read rebuild receipts of a location scope: %w", err)
		}
		links, err := scopeLinks(tx, rid)
		if err != nil {
			return err
		}
		if !place.ScopesPublished(links) {
			continue
		}
		if _, err := receiptstore.Settle(tx, rid, receipt.OnE14RebuildScopesPublished, receipt.KindRebuild, "", ""); err != nil {
			return fmt.Errorf("complete location rebuild receipt: %w", err)
		}
	}
	return nil
}

func scopeLinks(q db.Query, rid id.ID) ([]place.ScopeLink, error) {
	rows, err := receiptScopeLinks(q, receiptScopeLinksParams{ReceiptID: rid.String()})
	if err != nil {
		return nil, fmt.Errorf("read rebuild receipt scopes: %w", err)
	}
	var out []place.ScopeLink
	for _, r := range rows {
		out = append(out, place.ScopeLink{Desired: r.DesiredRevision, Published: r.PublishedRevision})
	}
	return out, nil
}

// Rebuilt is what RequestRebuild made.
type Rebuilt struct {
	Receipt id.ID
	// Scopes is how many scopes were moved on; with none the receipt is
	// completed at once (Absent x rebuild-request).
	Scopes int
}

// RequestRebuild is the event rebuild-request of POST /api/v1/locations/rebuild:
// a pending rebuild receipt for the Repository (the text the caller gave; ""
// for all) and, for every scope of the owners the caller sees that matches,
// source revision + 1 with a terminal error cleared and a link from the
// receipt to the revision it waits for; a request that matches no scope
// completes the receipt at once (legacy: RequestLocationRebuild). The filter
// compares the text as the old statement did.
func (Projection) RequestRebuild(sc owner.Scope, repository string) db.Write[Rebuilt] {
	return func(tx db.Tx) (Rebuilt, error) {
		rid := tx.NewID()
		subject := "all"
		if repository != "" {
			subject = repository
		}
		if err := receiptstore.Create(tx, rid, receipt.KindRebuild, subject); err != nil {
			return Rebuilt{}, err
		}
		arg, ok := ownerArg(sc)
		type scope struct {
			repo string
			user int64
		}
		var scopes []scope
		if ok {
			rows, err := rebuildScopes(tx, rebuildScopesParams{RepositoryID: optText(repository), OwnerID: arg})
			if err != nil {
				return Rebuilt{}, fmt.Errorf("list location projection scopes: %w", err)
			}
			for _, r := range rows {
				scopes = append(scopes, scope{repo: r.RepositoryID, user: r.OwnerID})
			}
		}
		for _, s := range scopes {
			repo, err := parseID(s.repo)
			if err != nil {
				return Rebuilt{}, err
			}
			row, err := loadProjection(sc, tx, repo, owner.UserID(s.user))
			if err != nil {
				return Rebuilt{}, err
			}
			if _, err := place.DecideProjectionRequest(place.ProjectionOf(row)); err != nil {
				return Rebuilt{}, err
			}
			rev, err := bump(tx, s.repo, s.user)
			if err != nil {
				return Rebuilt{}, err
			}
			if err := linkReceiptScope(tx, linkReceiptScopeParams{
				ReceiptID: rid.String(), RepositoryID: s.repo, OwnerID: s.user, DesiredRevision: rev,
			}); err != nil {
				return Rebuilt{}, fmt.Errorf("link location rebuild receipt: %w", err)
			}
		}
		if len(scopes) == 0 {
			if _, err := receiptstore.Settle(tx, rid, receipt.OnE14RebuildScopesPublished, receipt.KindRebuild, "", ""); err != nil {
				return Rebuilt{}, fmt.Errorf("complete location rebuild receipt: %w", err)
			}
		}
		return Rebuilt{Receipt: rid, Scopes: len(scopes)}, nil
	}
}

// bump is source_revision + 1 with the terminal error cleared (the events
// rebuild-request and mark-dirty), and the new revision.
func bump(tx db.Tx, repo string, user int64) (int64, error) {
	if err := bumpProjection(tx, bumpProjectionParams{RepositoryID: repo, OwnerID: user, UpdatedAt: db.TimeOf(tx.Now())}); err != nil {
		return 0, fmt.Errorf("advance location projection source revision: %w", err)
	}
	r, err := projectionSource(tx, projectionSourceParams{RepositoryID: repo, OwnerID: user})
	if err != nil {
		return 0, fmt.Errorf("read location source revision: %w", err)
	}
	return r.SourceRevision, nil
}

// MarkDirty is the event mark-dirty on one scope (legacy:
// MarkLocationProjectionScopeDirty): source revision + 1 and the terminal
// error cleared; a scope with no row is left alone. It reports whether a row
// was moved on.
func (Projection) MarkDirty(sc owner.Scope, repo id.ID, user owner.UserID) db.Write[bool] {
	return func(tx db.Tx) (bool, error) {
		row, err := loadProjection(sc, tx, repo, user)
		if err != nil {
			return false, err
		}
		if _, err := place.DecideProjectionMarkDirty(place.ProjectionOf(row)); err != nil {
			return false, err
		}
		if row == nil {
			return false, nil
		}
		if _, err := bump(tx, repo.String(), int64(user)); err != nil {
			return false, err
		}
		return true, nil
	}
}

// Fail is the event terminal-failure (legacy: applyProjectionTerminalFailures
// kind location) for a delivery derived at source: a row with work left at
// that source revision records the error; a row whose source revision moved
// since the delivery keeps its state and nothing is written
// (catalog_handlers.go:435-438, amendment 495); a clean or absent row refuses
// and changes nothing.
func (Projection) Fail(sc owner.Scope, repo id.ID, user owner.UserID, source int64, msg string) db.Write[struct{}] {
	return func(tx db.Tx) (struct{}, error) {
		row, err := loadProjection(sc, tx, repo, user)
		if err != nil {
			return struct{}{}, err
		}
		_, write, err := place.DecideProjectionTerminal(row, source, msg)
		if err != nil {
			return struct{}{}, err
		}
		if !write {
			return struct{}{}, nil
		}
		err = failProjection(tx, failProjectionParams{
			TerminalError: &msg, UpdatedAt: db.TimeOf(tx.Now()), RepositoryID: repo.String(), OwnerID: int64(user), SourceRevision: source,
		})
		if err != nil {
			return struct{}{}, fmt.Errorf("record location projection failure: %w", err)
		}
		return struct{}{}, nil
	}
}

// RetryTerminal is the event retry (legacy: retryPlaces): at most limit rows
// of the scope's owners that hold a terminal error are requested again, their
// error cleared; every other row is not selected and stays. It returns how
// many were accepted. A caller composing it (processing) passes its tx.
func (Projection) RetryTerminal(sc owner.Scope, tx db.Tx, limit int) (int64, error) {
	arg, ok := ownerArg(sc)
	if !ok {
		return 0, nil
	}
	scopes, err := failedProjections(tx, failedProjectionsParams{OwnerID: arg, Limit: int64(limit)})
	if err != nil {
		return 0, fmt.Errorf("list failed location scopes: %w", err)
	}
	for _, s := range scopes {
		if _, err := place.DecideProjectionRetry(place.ProjectionTerminalFailed); err != nil {
			return 0, err
		}
		if err := clearProjectionFailure(tx, clearProjectionFailureParams(s)); err != nil {
			return 0, fmt.Errorf("clear location terminal failure: %w", err)
		}
	}
	return int64(len(scopes)), nil
}

// Retry is RetryTerminal as one write.
func (p Projection) Retry(sc owner.Scope, limit int) db.Write[int64] {
	return func(tx db.Tx) (int64, error) { return p.RetryTerminal(sc, tx, limit) }
}

// Derive is the deriver's read (legacy: scheduler.go:337): the scopes whose
// source revision is ahead of the published one and hold no terminal error,
// oldest update first, as location deliveries at the source revision.
func (Projection) Derive(sc owner.Scope, limit int) db.Read[states.Plan] {
	return func(q db.Query) (states.Plan, error) {
		arg, ok := ownerArg(sc)
		if !ok {
			return states.Plan{}, nil
		}
		rows, err := dueProjections(q, dueProjectionsParams{OwnerID: arg, Limit: int64(limit)})
		if err != nil {
			return states.Plan{}, fmt.Errorf("derive location projection: %w", err)
		}
		var plan states.Plan
		for _, r := range rows {
			k := place.LocationKey{Owner: owner.UserID(r.OwnerID), Source: r.SourceRevision}
			if k.Repository, err = parseID(r.RepositoryID); err != nil {
				return states.Plan{}, fmt.Errorf("derive location projection: %w", err)
			}
			plan.Due = append(plan.Due, states.Insert{Kind: place.Kind, Key: k.String(), Group: place.GroupLocation, Priority: states.Background})
		}
		return plan, nil
	}
}
