package app

import (
	"context"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/riverqueue/river"
	"go.uber.org/zap"

	"server/config"
	"server/internal/catalog"
)

type orphanedJobArgs struct{}

func (orphanedJobArgs) Kind() string { return "orphaned_job_test" }

// leaveRunningJob records a job the way a Server killed while it ran the job
// leaves it: running, attempted before the kill. Its queue is one no Server
// serves, so after startup nothing but the requeue can have touched it.
func leaveRunningJob(t *testing.T, queuePath string) int64 {
	t.Helper()
	ctx := context.Background()
	queueDatabase := openRecoveryQueue(t, ctx, config.DatabaseConfig{QueuePath: queuePath})
	defer func() { _ = queueDatabase.Close(ctx) }()
	client, err := river.NewClient(queueDatabase.RiverDriver(), &river.Config{})
	if err != nil {
		t.Fatal(err)
	}
	inserted, err := client.Insert(ctx, orphanedJobArgs{}, &river.InsertOpts{Queue: "orphaned_job_test", MaxAttempts: 8})
	if err != nil {
		t.Fatal(err)
	}
	attempted := time.Now().Add(-time.Minute).UTC().Format("2006-01-02 15:04:05.999")
	if _, err := queueDatabase.SQL.ExecContext(ctx,
		`UPDATE river_job SET state = 'running', attempt = 1, attempted_at = ? WHERE id = ?`, attempted, inserted.Job.ID); err != nil {
		t.Fatal(err)
	}
	return inserted.Job.ID
}

// After a forced stop, no River job the stopped Server was running stays
// running once the next Server has started: each is available again at
// once, instead of waiting out River's hour-long stuck-job rescue.
func TestStartupRequeuesJobsAForcedStopLeftRunning(t *testing.T) {
	first := startBlackboxServerWith(t, blackboxOptions{skipPrimary: true})
	root := first.root
	first.stop()
	queuePath := filepath.Join(root, "state", "river.sqlite3")
	orphan := leaveRunningJob(t, queuePath)

	startBlackboxServerWith(t, blackboxOptions{root: root, login: true, skipPrimary: true})
	ctx := context.Background()
	queueDatabase, err := catalog.OpenQueue(ctx, config.DatabaseConfig{QueuePath: queuePath})
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = queueDatabase.Close(ctx) }()
	var state string
	var rescues int
	if err := queueDatabase.ReaderSQL.QueryRowContext(ctx,
		`SELECT state, coalesce(json_extract(metadata, '$."river:rescue_count"'), 0) FROM river_job WHERE id = ?`, orphan).Scan(&state, &rescues); err != nil {
		t.Fatal(err)
	}
	if state != "available" || rescues != 1 {
		t.Fatalf("orphaned job is %s after %d rescues, want available after one", state, rescues)
	}
	var stale int
	if err := queueDatabase.ReaderSQL.QueryRowContext(ctx,
		`SELECT count(*) FROM river_job WHERE state = 'running' AND attempted_at < ?`,
		time.Now().Add(-30*time.Second).UTC().Format("2006-01-02 15:04:05.999")).Scan(&stale); err != nil {
		t.Fatal(err)
	}
	if stale != 0 {
		t.Fatalf("%d jobs from before the restart are still running", stale)
	}
}

// A queue another live Server owns is refused, so its running jobs are
// never mistaken for orphans.
func TestQueueOwnershipRefusesAQueueAnotherServerOwns(t *testing.T) {
	ctx := context.Background()
	root := t.TempDir()
	if err := os.Chmod(root, 0o700); err != nil {
		t.Fatal(err)
	}
	queueDatabase := openRecoveryQueue(t, ctx, config.DatabaseConfig{QueuePath: filepath.Join(root, "river.sqlite3")})
	defer func() { _ = queueDatabase.Close(ctx) }()
	release, owned, err := claimQueueOwnership(ctx, queueDatabase, zap.NewNop())
	if err != nil {
		t.Fatal(err)
	}
	defer release()
	if !owned {
		t.Skip("the test directory's filesystem has no reliable lock")
	}
	short, cancel := context.WithTimeout(ctx, 200*time.Millisecond)
	defer cancel()
	if _, _, err := claimQueueOwnership(short, queueDatabase, zap.NewNop()); err == nil {
		t.Fatal("a second owner claimed the queue")
	}
}
