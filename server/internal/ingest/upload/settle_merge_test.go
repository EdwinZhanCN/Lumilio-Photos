package upload

import (
	"context"
	"errors"
	"fmt"
	"testing"
	"time"

	"github.com/google/uuid"

	"server/internal/catalog/repo"
	"server/internal/storage"
)

// quarantineRecorder is a staging manager that records the sessions moved
// to quarantine; nothing else is called.
type quarantineRecorder struct {
	storage.StagingManager
	quarantined []uuid.UUID
}

func (r *quarantineRecorder) QuarantineSession(_ context.Context, _ repo.Repository, session uuid.UUID) error {
	r.quarantined = append(r.quarantined, session)
	return nil
}

// A merge a busy Repository refused keeps its session for the retry; any
// other failed merge quarantines the session and ends it.
func TestSettleFailedMergeKeepsABusySessionAndQuarantinesTheRest(t *testing.T) {
	ctx := context.Background()
	manager := NewSessionManager(time.Hour, nil, nil)
	merger := NewChunkMerger(nil)
	staging := &quarantineRecorder{}
	repository := repo.Repository{RepoID: uuid.New()}

	busyID := uuid.New()
	manager.CreateSession(ctx, busyID.String(), "busy.jpg", 10, 2, "image/jpeg", repository.RepoID.String(), "user")
	manager.UpdateSessionStatus(ctx, busyID.String(), "merging")
	busy := fmt.Errorf("open staging: %w", storage.ErrRepositoryBusy)
	if !manager.SettleFailedMerge(ctx, staging, merger, repository, busyID.String(), busyID, busy) {
		t.Fatal("a busy merge was not retryable")
	}
	kept, ok := manager.GetSession(busyID.String())
	if !ok || kept.Status != "uploading" {
		t.Fatalf("busy session = %+v (kept %v), want it kept as uploading", kept, ok)
	}
	if len(staging.quarantined) != 0 {
		t.Fatalf("a busy merge quarantined %v", staging.quarantined)
	}

	brokenID := uuid.New()
	manager.CreateSession(ctx, brokenID.String(), "broken.jpg", 10, 2, "image/jpeg", repository.RepoID.String(), "user")
	if manager.SettleFailedMerge(ctx, staging, merger, repository, brokenID.String(), brokenID, errors.New("chunk 1 missing")) {
		t.Fatal("a broken merge was retryable")
	}
	if _, ok := manager.GetSession(brokenID.String()); ok {
		t.Fatal("a broken merge kept its session")
	}
	if len(staging.quarantined) != 1 || staging.quarantined[0] != brokenID {
		t.Fatalf("quarantined %v, want [%s]", staging.quarantined, brokenID)
	}
}
