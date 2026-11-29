package upload

import (
	"context"
	"testing"
	"time"

	"server/internal/storage/testfixture"

	"github.com/google/uuid"
)

// SessionManager persists a session through a Repository handle it opens
// while it holds sm.mu, the one mutex of every session on every Repository.
// While a lifecycle operation holds one Repository's maintenance barrier, the
// open answers busy at once, so the mutex is not held across a wait and a
// progress read of a session on another Repository answers. Phase 4 moves
// the open out of sm.mu altogether.
func TestSessionManagerDoesNotWaitForARepositoryUnderItsMutex(t *testing.T) {
	catalog, repository, files, _ := newPersistentSessionFixture(t)
	manager := NewSessionManager(time.Hour, catalog.Queries, files)
	// The other session's Repository is not registered, so it lives only in
	// memory and needs no Repository to answer.
	other := uuid.NewString()
	manager.CreateSession(context.Background(), other, "other.jpg", 10, 1, "image/jpeg", uuid.NewString(), "user")

	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	access := files.AccessCoordinator()
	releaseLifecycle, err := access.AcquireRepositoryLifecycleContext(ctx, []uuid.UUID{repository.RepoID})
	if err != nil {
		t.Fatal(err)
	}
	defer releaseLifecycle()
	barrier := access.EnterMaintenance(repository.RepoID)
	defer barrier.Leave()
	if err := barrier.DrainContext(ctx); err != nil {
		t.Fatal(err)
	}

	created := make(chan struct{})
	go func() {
		defer close(created)
		manager.CreateSession(context.Background(), uuid.NewString(), "photo.jpg", 10, 1, "image/jpeg", repository.RepoID.String(), "user")
	}()
	started := time.Now()
	select {
	case <-created:
	case <-time.After(testfixture.MutationWait):
		t.Errorf("a session open on a Repository under a maintenance barrier waited %s under sm.mu instead of answering busy",
			time.Since(started).Round(time.Millisecond))
	}

	answered := make(chan struct{})
	go func() {
		defer close(answered)
		manager.GetSessionProgress(other)
	}()
	select {
	case <-answered:
	case <-time.After(testfixture.MutationWait):
		t.Errorf("a progress read of a session on another Repository waited %s behind a session open on a Repository under maintenance",
			time.Since(started).Round(time.Millisecond))
	}
	barrier.Leave()
	<-answered
	<-created
}
