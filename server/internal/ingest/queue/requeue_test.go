package queue

import (
	"context"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/riverqueue/river"

	"server/config"
	"server/internal/catalog"
)

type orphanArgs struct{ N int }

func (orphanArgs) Kind() string { return "orphan_test" }

// seedRunningJob inserts a job and marks it running since attempted, as a
// Server killed while it ran the job leaves it.
func seedRunningJob(t *testing.T, ctx context.Context, database *catalog.QueueDB, n, attempt int, attempted time.Time, metadata string) int64 {
	t.Helper()
	client, err := river.NewClient(database.RiverDriver(), &river.Config{})
	if err != nil {
		t.Fatal(err)
	}
	inserted, err := client.Insert(ctx, orphanArgs{N: n}, &river.InsertOpts{Queue: "orphan_test", MaxAttempts: 3})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := database.SQL.ExecContext(ctx, `
		UPDATE river_job SET state = 'running', attempt = ?, attempted_at = ?, metadata = jsonb(?) WHERE id = ?
	`, attempt, attempted.UTC().Format("2006-01-02 15:04:05.999"), metadata, inserted.Job.ID); err != nil {
		t.Fatal(err)
	}
	return inserted.Job.ID
}

func TestRequeueOrphanedJobsReturnsRunningJobsToAvailable(t *testing.T) {
	ctx := context.Background()
	root := t.TempDir()
	if err := os.Chmod(root, 0o700); err != nil {
		t.Fatal(err)
	}
	database, err := catalog.OpenQueue(ctx, config.DatabaseConfig{Path: filepath.Join(root, "catalog.sqlite3"), QueuePath: filepath.Join(root, "river.sqlite3")})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = database.Close(context.Background()) })
	if err := database.Migrate(ctx); err != nil {
		t.Fatal(err)
	}
	now := time.Now().UTC()
	requeued := seedRunningJob(t, ctx, database, 1, 1, now.Add(-time.Minute), `{}`)
	lastAttempt := seedRunningJob(t, ctx, database, 2, 3, now.Add(-time.Minute), `{}`)
	cancelled := seedRunningJob(t, ctx, database, 3, 1, now.Add(-time.Minute), `{"cancel_attempted_at":"`+now.Add(-time.Second).Format(time.RFC3339Nano)+`"}`)

	result, err := RequeueOrphanedJobs(ctx, database.RiverDriver(), now)
	if err != nil {
		t.Fatal(err)
	}
	if result != (RequeueResult{Requeued: 1, Discarded: 1, Cancelled: 1}) {
		t.Fatalf("requeue = %+v, want one of each", result)
	}
	want := map[int64]string{requeued: "available", lastAttempt: "discarded", cancelled: "cancelled"}
	for id, state := range want {
		var got, errors string
		if err := database.SQL.QueryRowContext(ctx, `SELECT state, json(errors) FROM river_job WHERE id = ?`, id).Scan(&got, &errors); err != nil {
			t.Fatal(err)
		}
		if got != state {
			t.Fatalf("job %d state = %s, want %s", id, got, state)
		}
		if errors == "" || errors == "[]" {
			t.Fatalf("job %d recorded no attempt error", id)
		}
	}
	var running int
	if err := database.SQL.QueryRowContext(ctx, `SELECT count(*) FROM river_job WHERE state = 'running'`).Scan(&running); err != nil {
		t.Fatal(err)
	}
	if running != 0 {
		t.Fatalf("%d jobs still running after the requeue", running)
	}
	// Idempotent: nothing is left to requeue.
	if again, err := RequeueOrphanedJobs(ctx, database.RiverDriver(), now); err != nil || again != (RequeueResult{}) {
		t.Fatalf("second requeue = %+v, %v; want nothing", again, err)
	}
}
