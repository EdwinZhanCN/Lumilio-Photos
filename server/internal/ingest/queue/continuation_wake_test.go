package queue

import (
	"context"
	"database/sql"
	"io"
	"log/slog"
	"os"
	"path/filepath"
	"sync/atomic"
	"testing"
	"time"

	"server/config"
	"server/internal/catalog"
	"server/internal/work/jobs"
	"server/internal/work/qos"

	"github.com/google/uuid"
	"github.com/riverqueue/river"
	"github.com/riverqueue/river/rivertype"
)

// startTestClient starts a River client from New over a fresh QueueDB; the
// fetch poll is New's thirty-second fallback, so a job that waits for it fails
// any test whose deadline is a few seconds.
func startTestClient(t *testing.T, workers *river.Workers, jobsSettled func()) *river.Client[*sql.Tx] {
	t.Helper()
	root := t.TempDir()
	if err := os.Chmod(root, 0700); err != nil {
		t.Fatal(err)
	}
	database, err := catalog.OpenQueue(context.Background(), config.DatabaseConfig{Path: filepath.Join(root, "catalog.sqlite3"), QueuePath: filepath.Join(root, "river.sqlite3")})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = database.Close(context.Background()) })
	if err := database.Migrate(context.Background()); err != nil {
		t.Fatal(err)
	}
	client, err := New(database.RiverDriver(), workers, slog.New(slog.NewTextHandler(io.Discard, nil)), 2, jobsSettled)
	if err != nil {
		t.Fatal(err)
	}
	if err := client.Start(context.Background()); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		stopCtx, stopCancel := context.WithTimeout(context.Background(), 3*time.Second)
		defer stopCancel()
		if err := client.Stop(stopCtx); err != nil {
			t.Error(err)
		}
	})
	return client
}

func TestLowLoadShortSnoozeWakesAfterCommitAndDeadline(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 8*time.Second)
	defer cancel()
	workers := river.NewWorkers()
	var turns atomic.Int32
	reached := make(chan time.Time, 3)
	river.AddWorker(workers, &ScanRepositoryBatchWorker{Execute: func(context.Context, qos.Class, jobs.ScanRepositoryBatchArgs) (bool, error) {
		reached <- time.Now()
		return turns.Add(1) < 3, nil
	}})
	client := startTestClient(t, workers, nil)
	_, err := client.Insert(ctx, jobs.ScanRepositoryBatchArgs{RepositoryID: uuid.New()}, nil)
	if err != nil {
		t.Fatal(err)
	}
	var previous time.Time
	for i := 0; i < 3; i++ {
		select {
		case at := <-reached:
			if !previous.IsZero() && at.Sub(previous) < 25*time.Millisecond {
				t.Fatalf("continuation ran before deadline: %s", at.Sub(previous))
			}
			previous = at
		case <-ctx.Done():
			t.Fatalf("only %d bounded turns ran before deadline: %v", turns.Load(), ctx.Err())
		}
	}
}

// River sends one insert notification per queue per fetch cooldown. A job
// inserted while an earlier one runs, inside that window, must still start
// without waiting for the fetch poll: the earlier job keeps running, so its
// completion cannot trigger the fetch instead. The first insert waits out
// the client's startup fetch and its cooldown, whose trailing fetch would
// otherwise collect the second job, as no fetch does in a running Server.
func TestJobInsertedInsideTheNotificationCooldownStartsWithoutThePoll(t *testing.T) {
	first, second := uuid.New(), uuid.New()
	started := make(chan uuid.UUID, 2)
	release := make(chan struct{})
	defer close(release)
	workers := river.NewWorkers()
	river.AddWorker(workers, &ScanRepositoryBatchWorker{Execute: func(ctx context.Context, _ qos.Class, args jobs.ScanRepositoryBatchArgs) (bool, error) {
		started <- args.RepositoryID
		if args.RepositoryID == first {
			select {
			case <-release:
			case <-ctx.Done():
			}
		}
		return false, nil
	}})
	client := startTestClient(t, workers, nil)
	time.Sleep(300 * time.Millisecond)
	ctx := context.Background()
	if _, err := client.InsertMany(ctx, []river.InsertManyParams{{Args: jobs.ScanRepositoryBatchArgs{RepositoryID: first}}}); err != nil {
		t.Fatal(err)
	}
	select {
	case got := <-started:
		if got != first {
			t.Fatalf("started %s first, want %s", got, first)
		}
	case <-time.After(3 * time.Second):
		t.Fatal("the first job did not start")
	}
	inserted := time.Now()
	if _, err := client.InsertMany(ctx, []river.InsertManyParams{{Args: jobs.ScanRepositoryBatchArgs{RepositoryID: second}}}); err != nil {
		t.Fatal(err)
	}
	select {
	case got := <-started:
		if got != second {
			t.Fatalf("started %s, want %s", got, second)
		}
	case <-time.After(3 * time.Second):
		t.Fatalf("a job inserted while its predecessor ran had not started %s later: it is waiting for the fetch poll", time.Since(inserted).Round(time.Millisecond))
	}
}

// The catalog scheduler skips work whose job is still running as a unique
// duplicate, so New must report each finished job once River has committed
// it: the hook runs with the job's row already out of its unique slot.
func TestFinishingAJobRunsJobsSettledAfterTheCommit(t *testing.T) {
	workers := river.NewWorkers()
	river.AddWorker(workers, &ScanRepositoryBatchWorker{Execute: func(context.Context, qos.Class, jobs.ScanRepositoryBatchArgs) (bool, error) {
		return false, nil
	}})
	settled := make(chan struct{}, 8)
	client := startTestClient(t, workers, func() {
		select {
		case settled <- struct{}{}:
		default:
		}
	})
	ctx := context.Background()
	result, err := client.Insert(ctx, jobs.ScanRepositoryBatchArgs{RepositoryID: uuid.New()}, nil)
	if err != nil {
		t.Fatal(err)
	}
	select {
	case <-settled:
	case <-time.After(3 * time.Second):
		t.Fatal("finishing a job did not run jobsSettled")
	}
	job, err := client.JobGet(ctx, result.Job.ID)
	if err != nil {
		t.Fatal(err)
	}
	if job.State != rivertype.JobStateCompleted {
		t.Fatalf("job state when jobsSettled ran = %s, want completed", job.State)
	}
}
