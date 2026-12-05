package assetsidecar

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"sync"
	"time"

	"github.com/google/uuid"
	"go.uber.org/zap"

	"server/internal/catalog/dbtypes"
	"server/internal/catalog/repo"
	"server/internal/storage"
	"server/internal/storage/layout"
	"server/internal/storage/storagestate"
)

const (
	// DefaultBatchSize is how many queued Assets one drain pass publishes.
	DefaultBatchSize = 64
	// BusyRetry is how long an Asset waits after its Repository refused a
	// handle as busy, the same wait as a busy River job.
	BusyRetry = 5 * time.Second
	// FailureRetry is how long an Asset waits after its Repository could not
	// be opened or a sidecar could not be written, for example on storage
	// that is no longer writable.
	FailureRetry = time.Minute
)

// Drainer publishes the facts of the Assets queued in asset_sidecar_outbox
// to the sidecars of their entries. A pass reads the catalog with no handle
// open, then for each Repository opens one handle, which never waits,
// writes, and closes it, and returns a [Batch]: what [AcknowledgeTx] records
// in the commit coordinator's short writer transaction afterwards. Passes
// never overlap, and a pass handles one Asset at a time, so [Delete]'s
// pruning of emptied mirror directories never races the drain's own
// [Write].
type Drainer struct {
	queries *repo.Queries
	files   *storage.RepositoryFSFactory
	logger  *zap.Logger
	running sync.Mutex
}

// NewDrainer builds the drain over the catalog's reader-side queries and the
// Repository handle factory.
func NewDrainer(queries *repo.Queries, files *storage.RepositoryFSFactory, logger *zap.Logger) *Drainer {
	if logger == nil {
		logger = zap.NewNop()
	}
	return &Drainer{queries: queries, files: files, logger: logger}
}

// Batch is one drain pass: the sidecars it removed, the Assets it
// published, and whether more were due than it took.
type Batch struct {
	Removals []Removal
	Assets   []Published
	More     bool
}

// Empty reports a pass that did nothing to acknowledge.
func (b Batch) Empty() bool { return len(b.Removals) == 0 && len(b.Assets) == 0 }

// Removal is what one pass did with one queued removal: the sidecar at Path
// is gone, or another entry owns it now, unless RetryAfter defers it.
// UpdatedAt fences the acknowledgement: a removal queued again for the path
// during the pass stays.
type Removal struct {
	RepositoryID uuid.UUID
	Path         string
	UpdatedAt    dbtypes.Timestamp
	RetryAfter   time.Duration
}

// Published is what one pass did for one Asset at one outbox revision. Each
// entry it brought up to that revision, or skipped, is in Entries. An Asset
// that met a busy or failing Repository carries the wait before its next
// try in RetryAfter; one whose other entries sit in a Repository that is not
// active carries nothing for them and waits until that Repository is.
type Published struct {
	AssetID    uuid.UUID
	Revision   int64
	Entries    []EntryOutcome
	RetryAfter time.Duration
}

// EntryOutcome is one entry the pass reached: its sidecar written or
// removed, or the typed Skip that left it alone.
type EntryOutcome struct {
	EntryID uuid.UUID
	Path    string
	Skip    Skip
}

// Due reports whether a queued Asset can be published now, so the catalog
// scheduler derives a drain delivery only when it has work: an Asset whose
// entries all sit in Repositories that are not active, or that waits out a
// retry, is not due.
func Due(ctx context.Context, queries *repo.Queries, now time.Time) (bool, error) {
	rows, err := queries.ListDueAssetSidecarFacts(ctx, repo.ListDueAssetSidecarFactsParams{Now: now.UnixMicro(), RowLimit: 1})
	if err != nil || len(rows) > 0 {
		return len(rows) > 0, err
	}
	removals, err := queries.ListDueAssetSidecarRemovals(ctx, repo.ListDueAssetSidecarRemovalsParams{Now: now.UnixMicro(), RowLimit: 1})
	return len(removals) > 0, err
}

// Publish runs one bounded pass over at most limit due Assets. It returns an
// empty Batch when another pass is running. An error is a catalog read or a
// canceled context; a Repository that fails is a RetryAfter, not an error.
func (d *Drainer) Publish(ctx context.Context, limit int) (Batch, error) {
	if d == nil || d.queries == nil || d.files == nil {
		return Batch{}, errors.New("asset sidecar drain is not configured")
	}
	if limit < 1 {
		limit = DefaultBatchSize
	}
	if !d.running.TryLock() {
		return Batch{}, nil
	}
	defer d.running.Unlock()

	repositories := map[uuid.UUID]storage.Repository{}
	// Removals go first: a path one of them frees may be written again by
	// an Asset later in the same pass, never the other way round.
	removals, more, err := d.removeSidecars(ctx, limit, repositories)
	if err != nil {
		return Batch{}, err
	}
	// The revision and the facts come from one statement, so the facts are
	// at least as new as the revision acknowledged for them.
	rows, err := d.queries.ListDueAssetSidecarFacts(ctx, repo.ListDueAssetSidecarFactsParams{Now: time.Now().UnixMicro(), RowLimit: int64(limit) + 1})
	if err != nil {
		return Batch{}, fmt.Errorf("list queued asset sidecars: %w", err)
	}
	batch := Batch{Removals: removals, More: more || len(rows) > limit}
	if len(rows) > limit {
		rows = rows[:limit]
	}
	for _, row := range rows {
		published, err := d.publishAsset(ctx, row, repositories)
		if err != nil {
			return Batch{}, err
		}
		batch.Assets = append(batch.Assets, published)
	}
	return batch, nil
}

func (d *Drainer) publishAsset(ctx context.Context, row repo.ListDueAssetSidecarFactsRow, repositories map[uuid.UUID]storage.Repository) (Published, error) {
	published := Published{AssetID: row.AssetID, Revision: row.Revision}
	facts, err := factsOf(row)
	if err != nil {
		return Published{}, err
	}
	entries, err := d.queries.ListAssetSidecarEntries(ctx, uuid.NullUUID{UUID: row.AssetID, Valid: true})
	if err != nil {
		return Published{}, fmt.Errorf("list entries of asset %s: %w", row.AssetID, err)
	}
	pending := map[uuid.UUID][]repo.ListAssetSidecarEntriesRow{}
	var order []uuid.UUID
	for _, entry := range entries {
		if reached(entry, row) {
			continue
		}
		if _, seen := pending[entry.RepositoryID]; !seen {
			order = append(order, entry.RepositoryID)
		}
		pending[entry.RepositoryID] = append(pending[entry.RepositoryID], entry)
	}
	for _, repositoryID := range order {
		repository, err := d.repository(ctx, repositoryID, repositories)
		if err != nil {
			return Published{}, err
		}
		if repository.Reachability != storagestate.RepositoryReachabilityActive {
			continue
		}
		outcomes, retry, err := d.publishInRepository(ctx, repository, row, facts, pending[repositoryID])
		if err != nil {
			return Published{}, err
		}
		published.Entries = append(published.Entries, outcomes...)
		if retry > 0 && (published.RetryAfter == 0 || retry < published.RetryAfter) {
			published.RetryAfter = retry
		}
	}
	return published, nil
}

// publishInRepository holds one handle on the Repository for the disk work
// of one Asset's entries there and closes it before returning, so no handle
// outlives the pass's next wait.
func (d *Drainer) publishInRepository(ctx context.Context, repository storage.Repository, row repo.ListDueAssetSidecarFactsRow, facts Facts, entries []repo.ListAssetSidecarEntriesRow) ([]EntryOutcome, time.Duration, error) {
	// Which paths other entries hold is read before the handle opens.
	plans := make([]entryPlan, 0, len(entries))
	for _, entry := range entries {
		plan := entryPlan{entry: entry}
		if entry.PublishedPath != "" && entry.PublishedPath != entry.Path && entry.PublishedSkip != string(SkipNameTooLong) {
			holders, err := d.holders(ctx, repository, entry.PublishedPath, entry.EntryID)
			if err != nil {
				return nil, 0, err
			}
			plan.releaseOld = holders.Held == 0
		}
		if entry.State != "present" {
			holders, err := d.holders(ctx, repository, entry.Path, entry.EntryID)
			if err != nil {
				return nil, 0, err
			}
			plan.pathHeld = holders.Occupied != 0
		}
		plans = append(plans, plan)
	}
	files, err := d.files.OpenContext(ctx, repository)
	if err != nil {
		if ctxErr := ctx.Err(); ctxErr != nil {
			return nil, 0, ctxErr
		}
		retry := FailureRetry
		if errors.Is(err, storage.ErrRepositoryBusy) {
			retry = BusyRetry
		}
		d.logger.Info("asset sidecars wait for their repository",
			zap.String("asset_id", row.AssetID.String()), zap.String("repository_id", repository.RepoID.String()),
			zap.Duration("retry_after", retry), zap.Error(err))
		return nil, retry, nil
	}
	defer files.Close()
	var outcomes []EntryOutcome
	var retry time.Duration
	for _, plan := range plans {
		entry := plan.entry
		skip, err := publishEntry(files, row, facts, plan)
		if err != nil {
			d.logger.Warn("asset sidecar not written",
				zap.String("asset_id", row.AssetID.String()), zap.String("entry_id", entry.EntryID.String()), zap.Error(err))
			retry = FailureRetry
			continue
		}
		outcomes = append(outcomes, EntryOutcome{EntryID: entry.EntryID, Path: entry.Path, Skip: skip})
	}
	return outcomes, retry, nil
}

// entryPlan is one entry's disk work, decided before the handle opens.
// releaseOld: the sidecar a rename left at the entry's old path is no other
// entry's, so it goes. pathHeld: another live or trashed entry is at a
// missing entry's path, so the missing one leaves it alone.
type entryPlan struct {
	entry      repo.ListAssetSidecarEntriesRow
	releaseOld bool
	pathHeld   bool
}

// publishEntry brings one entry's sidecar to the Asset's facts: it removes
// the sidecar a rename left at the entry's old path, then writes the current
// facts, or removes the sidecar of facts that are now empty. A missing entry
// may come back, so it keeps a sidecar like a present one; only the deletion
// of the entry removes it. A present entry owns its path; a missing one
// leaves a path another entry holds alone. A name over the portable limit
// is decided by the path alone, so it is not tried again until the path
// changes.
func publishEntry(files *storage.RepositoryFS, row repo.ListDueAssetSidecarFactsRow, facts Facts, plan entryPlan) (Skip, error) {
	entry := plan.entry
	target, err := layout.ParseMedia(entry.Path)
	if err != nil {
		return "", err
	}
	if plan.releaseOld {
		if old, err := layout.ParseMedia(entry.PublishedPath); err == nil {
			if _, err := Delete(files, old); err != nil {
				return "", err
			}
		}
	}
	if plan.pathHeld {
		return "", nil
	}
	if facts.Empty() {
		return Delete(files, target)
	}
	if entry.PublishedSkip == string(SkipNameTooLong) && entry.PublishedPath == entry.Path {
		return SkipNameTooLong, nil
	}
	return Write(files, target, Record{
		Content: Content{HashAlgorithm: entry.HashAlgorithm, ContentHash: entry.FullHash, Size: entry.FileSize},
		Facts:   facts,
		// When the facts changed, which the trigger stamped: a later pass at
		// the same revision writes the same bytes.
		UpdatedAt: row.UpdatedAt.Time,
	})
}

// reached reports an entry that already holds the Asset's revision at its
// current path.
func reached(entry repo.ListAssetSidecarEntriesRow, row repo.ListDueAssetSidecarFactsRow) bool {
	return entry.PublishedAssetID == row.AssetID.String() && entry.PublishedRevision >= row.Revision && entry.PublishedPath == entry.Path
}

func factsOf(row repo.ListDueAssetSidecarFactsRow) (Facts, error) {
	var facts Facts
	if row.Rating != nil {
		rating := int(*row.Rating)
		facts.Rating = &rating
	}
	facts.Liked = row.Liked
	if err := json.Unmarshal([]byte(row.UserTags), &facts.Tags); err != nil {
		return Facts{}, fmt.Errorf("read user tags of asset %s: %w", row.AssetID, err)
	}
	facts.Tags = canonicalTags(facts.Tags)
	return facts, nil
}

// AcknowledgeTx records a pass inside the commit coordinator's writer
// transaction; it does no file I/O and takes no lock. Each reached entry is
// recorded at the pass's revision. An Asset is marked published only when
// every entry holds that revision and the outbox still names it: a fact that
// changed during the pass bumped the revision, so the newer revision stays
// queued. An Asset that met a busy or failing Repository is deferred
// instead. The pass's removals are forgotten or deferred the same way.
func AcknowledgeTx(ctx context.Context, queries *repo.Queries, batch Batch, now time.Time) error {
	if err := acknowledgeRemovalsTx(ctx, queries, batch.Removals, now); err != nil {
		return err
	}
	for _, asset := range batch.Assets {
		for _, entry := range asset.Entries {
			var skip *string
			if entry.Skip != "" {
				value := string(entry.Skip)
				skip = &value
			}
			if err := queries.RecordAssetSidecarEntry(ctx, repo.RecordAssetSidecarEntryParams{
				EntryID: entry.EntryID.String(), AssetID: asset.AssetID.String(), Path: entry.Path,
				Revision: asset.Revision, Skip: skip, RecordedAt: now.UnixMicro(),
			}); err != nil {
				return fmt.Errorf("record asset sidecar of entry %s: %w", entry.EntryID, err)
			}
		}
		if asset.RetryAfter > 0 {
			if err := queries.DeferAssetSidecarOutbox(ctx, repo.DeferAssetSidecarOutboxParams{
				AssetID: asset.AssetID, Revision: asset.Revision, RetryAfter: now.Add(asset.RetryAfter).UnixMicro(),
			}); err != nil {
				return fmt.Errorf("defer asset sidecars of %s: %w", asset.AssetID, err)
			}
			continue
		}
		if _, err := queries.AcknowledgeAssetSidecarOutbox(ctx, repo.AcknowledgeAssetSidecarOutboxParams{AssetID: asset.AssetID, Revision: asset.Revision}); err != nil {
			return fmt.Errorf("acknowledge asset sidecars of %s@%d: %w", asset.AssetID, asset.Revision, err)
		}
	}
	return nil
}
