package queue

import (
	"context"
	"database/sql"
	"os"
	"path/filepath"
	"testing"
	"time"

	"server/config"
	"server/internal/catalog"
	"server/internal/catalog/catalogtx"
	"server/internal/foundation/testutil"
	"server/internal/ingest/commit"
	"server/internal/search/bleveocr"
	"server/internal/search/indexing"
	"server/internal/work/jobs"

	"github.com/edwinzhancn/lumen-sdk/pkg/homenative"
	"github.com/google/uuid"
)

// The OCR index revision counts per Asset: every Asset's first OCR save is
// revision 1. So after one Asset's pass has completed, a second Asset's first
// save must still schedule a pass, and its text must reach the index. Each
// pass below is what the pipeline runtime's "ocr" projection does: derive the
// delivery, publish the Bleve batch, and apply it through the coordinator.
func TestSchedulerIndexesTheOCRSavedAfterAnotherAssetsPassCompleted(t *testing.T) {
	f := newOCRSchedulingFixture(t)
	first, second := f.asset(t), f.asset(t)

	f.save(t, first, "alpha harbour")
	if !f.pass(t) {
		t.Fatal("the first Asset's OCR save scheduled no OCR index pass")
	}
	if got := f.found(t, "harbour"); len(got) != 1 || got[0] != first.String() {
		t.Fatalf("search after the first pass found %v, want only %s", got, first)
	}

	f.save(t, second, "bravo lighthouse")
	if !f.pass(t) {
		t.Fatal("the second Asset's first OCR save scheduled no OCR index pass: its revision 1 does not exceed the completed pass's version")
	}
	if got := f.found(t, "lighthouse"); len(got) != 1 || got[0] != second.String() {
		t.Fatalf("search after the second pass found %v, want only %s", got, second)
	}
	if pending := f.pending(t); pending != 0 {
		t.Fatalf("%d OCR outbox rows are left after both passes", pending)
	}
	if f.pass(t) {
		t.Fatal("an empty OCR outbox still scheduled a pass")
	}
}

// A running pass is not restarted. A delivery of a completed pass that
// arrives late (a River duplicate, or a job restarted after QueueDB recovery)
// may read rows saved after that pass. Once the scheduler has started the
// next pass, its apply is stale: it acknowledges none of the rows it read,
// and the new pass indexes them.
func TestOCRDeliveryOfAnOlderPassIsStaleAndKeepsItsRows(t *testing.T) {
	f := newOCRSchedulingFixture(t)
	first, second := f.asset(t), f.asset(t)

	f.save(t, first, "alpha harbour")
	old, ok := f.derive(t)
	if !ok {
		t.Fatal("the first save scheduled no OCR index pass")
	}
	// A pass that has not completed is never restarted, so a steady stream of
	// saves cannot keep every batch of a running pass stale.
	if again, ok := f.derive(t); !ok || again != old {
		t.Fatalf("a second scheduler pass derived %+v (ok=%t) while %+v was running, want the same delivery", again, ok, old)
	}
	if outcome := f.deliver(t, old); outcome != commit.OutcomeApplied {
		t.Fatalf("the first pass committed outcome %d, want applied", outcome)
	}

	f.save(t, second, "bravo lighthouse")
	late, err := f.writer.PrepareBatch(context.Background(), bleveocr.DefaultOutboxBatchSize)
	if err != nil {
		t.Fatal(err)
	}
	if len(late.Entries) != 1 || late.Entries[0].AssetID != second {
		t.Fatalf("the late delivery read %+v, want the second Asset's row", late.Entries)
	}
	current, ok := f.derive(t)
	if !ok || current.ProjectionVersion <= old.ProjectionVersion {
		t.Fatalf("after the first pass completed the scheduler derived %+v (ok=%t), want a pass newer than %+v", current, ok, old)
	}
	if outcome := f.apply(t, old, late); outcome != commit.OutcomeStale {
		t.Fatalf("the older pass's late apply committed outcome %d, want stale", outcome)
	}
	if pending := f.pending(t); pending != 1 {
		t.Fatalf("the stale apply left %d OCR outbox rows, want the second Asset's row kept", pending)
	}
	if outcome := f.deliver(t, current); outcome != commit.OutcomeApplied {
		t.Fatalf("the new pass committed outcome %d, want applied", outcome)
	}
	if got := f.found(t, "lighthouse"); len(got) != 1 || got[0] != second.String() {
		t.Fatalf("search after the new pass found %v, want only %s", got, second)
	}
	if pending := f.pending(t); pending != 0 {
		t.Fatalf("%d OCR outbox rows are left after the new pass", pending)
	}
}

type ocrSchedulingFixture struct {
	database     *catalog.DB
	repositoryID uuid.UUID
	index        *bleveocr.Index
	writer       *bleveocr.Writer
	coordinator  *commit.Coordinator
	scheduler    *Scheduler
}

func newOCRSchedulingFixture(t *testing.T) *ocrSchedulingFixture {
	t.Helper()
	root := t.TempDir()
	if err := os.Chmod(root, 0o700); err != nil {
		t.Fatal(err)
	}
	ctx := context.Background()
	database, err := catalog.Open(ctx, config.DatabaseConfig{Path: filepath.Join(root, "catalog.sqlite3")})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = database.Close(context.Background()) })
	if err := database.Migrate(ctx); err != nil {
		t.Fatal(err)
	}
	location, repositoryID := uuid.New(), uuid.New()
	if _, err := database.SQL.ExecContext(ctx, `
 INSERT INTO users(user_id,username,password,created_at,updated_at,webauthn_user_handle) VALUES(1,'owner','x',1,1,x'01');
 INSERT INTO storage_locations(storage_location_id,name,path,kind,created_at,updated_at) VALUES(?,'location','/media','external',1,1);
 INSERT INTO repositories(repo_id,name,path,created_at,updated_at,default_owner_id,storage_location_id,path_case,path_normalization) VALUES(?,'ocr','/ocr',1,1,1,?,'sensitive','none');`,
		location, repositoryID, location); err != nil {
		t.Fatal(err)
	}
	index, err := bleveocr.Open(ctx, database.Path, database.Queries, false, nil)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = index.Close() })
	coordinator, err := commit.New(database.Writer, commit.Config{Capacity: 8, MaxBatch: 1, OldestWait: time.Millisecond}, commit.CatalogDependencies{})
	if err != nil {
		t.Fatal(err)
	}
	coordinator.Start()
	t.Cleanup(func() { _ = coordinator.Stop(context.Background()) })
	return &ocrSchedulingFixture{
		database: database, repositoryID: repositoryID, index: index,
		writer:      bleveocr.NewWriter(database.Writer, database.Queries, index),
		coordinator: coordinator,
		scheduler:   &Scheduler{reader: database.Reader, writer: database.Writer, queries: database.ReaderQueries, batchSize: 8, interval: time.Minute},
	}
}

func (f *ocrSchedulingFixture) asset(t *testing.T) uuid.UUID {
	t.Helper()
	assetID := uuid.New()
	if _, err := testutil.InsertAssetOccurrence(context.Background(), f.database.SQL, testutil.AssetOccurrenceParams{
		AssetID: assetID, RepositoryID: f.repositoryID, OwnerID: 1,
		AssetType: "PHOTO", Filename: assetID.String() + ".jpg", MIMEType: "image/jpeg", FileSize: 1,
	}); err != nil {
		t.Fatal(err)
	}
	return assetID
}

// save commits OCR text the way the enrich stage does.
func (f *ocrSchedulingFixture) save(t *testing.T, assetID uuid.UUID, text string) {
	t.Helper()
	ctx := context.Background()
	regions := &homenative.TextRegions{Regions: []homenative.TextRegion{{
		Text: text, Confidence: 0.9, Polygon: [][2]float32{{0, 0}, {1, 0}, {1, 1}, {0, 1}},
	}}}
	if err := f.database.Writer.Transact(ctx, catalogtx.OperationBackgroundCommitBatch, nil, func(tx *sql.Tx) error {
		return indexing.ApplyOCRResultsTx(ctx, tx, f.database.Queries.WithTx(tx), assetID, regions, 1)
	}); err != nil {
		t.Fatal(err)
	}
}

// derive runs one scheduler pass and returns the OCR delivery it derived.
func (f *ocrSchedulingFixture) derive(t *testing.T) (jobs.RebuildProjectionBatchArgs, bool) {
	t.Helper()
	ctx := context.Background()
	if err := f.scheduler.ensureOCRState(ctx); err != nil {
		t.Fatal(err)
	}
	work, err := f.scheduler.derive(ctx)
	if err != nil {
		t.Fatal(err)
	}
	for _, item := range work {
		if args, ok := item.args.(jobs.RebuildProjectionBatchArgs); ok && args.ProjectionKind == "ocr" {
			return args, true
		}
	}
	return jobs.RebuildProjectionBatchArgs{}, false
}

// apply commits one prepared batch for a delivery, as the pipeline runtime
// does after publishing it to Bleve.
func (f *ocrSchedulingFixture) apply(t *testing.T, args jobs.RebuildProjectionBatchArgs, prepared bleveocr.PreparedBatch) commit.Outcome {
	t.Helper()
	if err := f.writer.ApplyPreparedBatch(prepared); err != nil {
		t.Fatal(err)
	}
	entries := make([]commit.OCRIndexEntry, 0, len(prepared.Entries))
	for _, entry := range prepared.Entries {
		entries = append(entries, commit.OCRIndexEntry{AssetID: entry.AssetID, Revision: entry.Revision})
	}
	result, err := f.coordinator.ApplyOCRProjection(context.Background(), commit.OCRProjectionApplied{
		Entries: entries, SourceRevision: args.SourceRevision,
		ProjectionVersion: args.ProjectionVersion, Complete: !prepared.More,
	})
	if err != nil {
		t.Fatal(err)
	}
	return result.Outcome
}

// deliver runs one delivery batch by batch until it completes or stops.
func (f *ocrSchedulingFixture) deliver(t *testing.T, args jobs.RebuildProjectionBatchArgs) commit.Outcome {
	t.Helper()
	for {
		prepared, err := f.writer.PrepareBatch(context.Background(), bleveocr.DefaultOutboxBatchSize)
		if err != nil {
			t.Fatal(err)
		}
		outcome := f.apply(t, args, prepared)
		if outcome != commit.OutcomeApplied || !prepared.More {
			return outcome
		}
	}
}

// pass derives and runs every OCR delivery of one scheduler pass, and
// reports whether it derived one.
func (f *ocrSchedulingFixture) pass(t *testing.T) bool {
	t.Helper()
	args, ok := f.derive(t)
	if !ok {
		return false
	}
	if outcome := f.deliver(t, args); outcome != commit.OutcomeApplied {
		t.Fatalf("OCR pass %+v committed outcome %d, want applied", args, outcome)
	}
	return true
}

func (f *ocrSchedulingFixture) found(t *testing.T, text string) []string {
	t.Helper()
	page, err := f.index.SearchPage(context.Background(), text, bleveocr.BasicFilters{}, bleveocr.QueryStrict, 0, 10)
	if err != nil {
		t.Fatal(err)
	}
	ids := make([]string, 0, len(page.Hits))
	for _, hit := range page.Hits {
		ids = append(ids, hit.AssetID)
	}
	return ids
}

func (f *ocrSchedulingFixture) pending(t *testing.T) int {
	t.Helper()
	var count int
	if err := f.database.SQL.QueryRowContext(context.Background(), `SELECT count(*) FROM ocr_index_outbox`).Scan(&count); err != nil {
		t.Fatal(err)
	}
	return count
}
