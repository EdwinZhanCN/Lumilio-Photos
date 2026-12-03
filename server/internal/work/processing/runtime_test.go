//go:build sqlite_fts5

package processing

import (
	"context"
	"database/sql"
	"testing"
	"time"

	"server/internal/catalog/catalogtx"
)

func TestRuntimeDiagnosticsReadCatalogAndMacroTruth(t *testing.T) {
	startedAt := time.Unix(100, 0).UTC()
	endedAt := startedAt.Add(10 * time.Second)

	catalog, err := sql.Open("sqlite3", ":memory:")
	if err != nil {
		t.Fatal(err)
	}
	catalog.SetMaxOpenConns(1)
	t.Cleanup(func() { _ = catalog.Close() })
	for _, statement := range []string{
		`CREATE TABLE asset_pipeline_state(desired_version INTEGER,applied_version INTEGER,terminal_error TEXT,updated_at INTEGER)`,
		`CREATE TABLE repository_scan_state(pending INTEGER,completed_at INTEGER)`,
		`CREATE TABLE event_projection_pipeline_state(source_revision INTEGER,applied_revision INTEGER,terminal_error TEXT,updated_at INTEGER)`,
		`CREATE TABLE location_projection_state(source_revision INTEGER,published_revision INTEGER,terminal_error TEXT,updated_at INTEGER)`,
		`CREATE TABLE location_resolution_pipeline_state(projection_version INTEGER,applied_revision INTEGER,terminal_error TEXT,updated_at INTEGER)`,
		`CREATE TABLE ocr_projection_pipeline_state(projection_version INTEGER,applied_revision INTEGER,terminal_error TEXT,updated_at INTEGER)`,
		`CREATE TABLE asset_reindex_requests(requested_revision INTEGER,applied_revision INTEGER,updated_at INTEGER)`,
		`CREATE TABLE catalog_operation_receipts(desired_version INTEGER,applied_version INTEGER,state TEXT,updated_at INTEGER)`,
		`INSERT INTO asset_pipeline_state VALUES(3,1,NULL,1)`,
		`INSERT INTO repository_scan_state VALUES(1,NULL)`,
		`INSERT INTO event_projection_pipeline_state VALUES(5,2,'attempts_exhausted',1)`,
		`INSERT INTO location_projection_state VALUES(2,2,NULL,105000000)`,
		`INSERT INTO asset_reindex_requests VALUES(4,4,106000000)`,
		`INSERT INTO catalog_operation_receipts VALUES(1,1,'completed',107000000)`,
	} {
		if _, err := catalog.Exec(statement); err != nil {
			t.Fatal(err)
		}
	}
	catalogSnapshot, err := ReadCatalogPipeline(context.Background(), catalogtx.NewReader(catalog, nil), startedAt, endedAt)
	if err != nil {
		t.Fatal(err)
	}
	if catalogSnapshot.Backlog != 3 || catalogSnapshot.RunnableBacklog != 2 || catalogSnapshot.TerminalBacklog != 1 || catalogSnapshot.DesiredAppliedLag != 6 {
		t.Fatalf("catalog backlog snapshot = %+v", catalogSnapshot)
	}
	if catalogSnapshot.AppliedTransitions != 3 || catalogSnapshot.AppliedTransitionsPerSecond != 0.3 {
		t.Fatalf("catalog throughput snapshot = %+v", catalogSnapshot)
	}

	queueDatabase, err := sql.Open("sqlite3", ":memory:")
	if err != nil {
		t.Fatal(err)
	}
	queueDatabase.SetMaxOpenConns(1)
	t.Cleanup(func() { _ = queueDatabase.Close() })
	if _, err := queueDatabase.Exec(`CREATE TABLE river_job(queue TEXT,state TEXT,created_at TIMESTAMP,attempted_at TIMESTAMP,finalized_at TIMESTAMP)`); err != nil {
		t.Fatal(err)
	}
	if _, err := queueDatabase.Exec(
		`INSERT INTO river_job VALUES('catalog_macro','completed',?,?,?),('catalog_macro','available',?,NULL,NULL),('other','available',?,NULL,NULL)`,
		startedAt.Add(time.Second), startedAt.Add(3*time.Second), startedAt.Add(4*time.Second),
		endedAt.Add(-5*time.Second), endedAt.Add(-9*time.Second),
	); err != nil {
		t.Fatal(err)
	}
	queueSnapshot, err := ReadMacroQueue(context.Background(), catalogtx.NewReader(queueDatabase, nil), startedAt, endedAt)
	if err != nil {
		t.Fatal(err)
	}
	if queueSnapshot.Available != 1 || queueSnapshot.Remaining != 1 || queueSnapshot.Completed != 1 || queueSnapshot.CompletedInterval != 1 || queueSnapshot.CompletedPerSecond != 0.1 {
		t.Fatalf("macro queue counts = %+v", queueSnapshot)
	}
	if durationDelta(queueSnapshot.AverageLatency, 3*time.Second) > 100*time.Microsecond ||
		durationDelta(queueSnapshot.AverageRuntime, time.Second) > 100*time.Microsecond ||
		queueSnapshot.OldestRemainingAge != 5*time.Second {
		t.Fatalf("macro queue latency = %+v", queueSnapshot)
	}
}

func durationDelta(left, right time.Duration) time.Duration {
	if left < right {
		return right - left
	}
	return left - right
}
