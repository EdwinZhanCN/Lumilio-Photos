package queue

import (
	"context"
	"errors"
	"fmt"
	"testing"

	"github.com/google/uuid"
	"github.com/riverqueue/river"
	"github.com/riverqueue/river/rivertype"

	"server/internal/storage"
	"server/internal/work/jobs"
	"server/internal/work/qos"
)

func requireBusySnooze(t *testing.T, name string, err error) {
	t.Helper()
	var snooze *rivertype.JobSnoozeError
	if !errors.As(err, &snooze) {
		t.Fatalf("%s on a busy Repository returned %v, want a River snooze", name, err)
	}
	if snooze.Duration != RepositoryBusySnooze {
		t.Fatalf("%s snoozed %s, want %s", name, snooze.Duration, RepositoryBusySnooze)
	}
}

// A job whose Repository is under a maintenance barrier is snoozed: the
// refusal is not a failure, so it spends no River attempt and runs again
// once the storage command ends. Any other error is returned as it is.
func TestRepositoryBusyJobsSnoozeInsteadOfFailing(t *testing.T) {
	busy := fmt.Errorf("open repository: %w", storage.ErrRepositoryBusy)
	requireBusySnooze(t, "SnoozeWhenRepositoryBusy", SnoozeWhenRepositoryBusy(busy))
	other := errors.New("decode failed")
	if got := SnoozeWhenRepositoryBusy(other); got != other {
		t.Fatalf("a non-busy error became %v", got)
	}
	if got := SnoozeWhenRepositoryBusy(nil); got != nil {
		t.Fatalf("nil became %v", got)
	}

	priority, err := qos.Background.Priority()
	if err != nil {
		t.Fatal(err)
	}
	row := &rivertype.JobRow{Priority: priority}
	scan := &ScanRepositoryBatchWorker{Execute: func(context.Context, qos.Class, jobs.ScanRepositoryBatchArgs) (bool, error) {
		return false, busy
	}}
	requireBusySnooze(t, "scan batch", scan.Work(context.Background(), &river.Job[jobs.ScanRepositoryBatchArgs]{
		JobRow: row, Args: jobs.ScanRepositoryBatchArgs{RepositoryID: uuid.New()},
	}))
	ingest := &IngestMacroWorker{Execute: func(context.Context, qos.Class, jobs.IngestAssetArgs) error { return busy }}
	requireBusySnooze(t, "ingest", ingest.Work(context.Background(), &river.Job[jobs.IngestAssetArgs]{
		JobRow: row, Args: jobs.IngestAssetArgs{ReceiptID: uuid.New(), CommitID: uuid.New()},
	}))
}
