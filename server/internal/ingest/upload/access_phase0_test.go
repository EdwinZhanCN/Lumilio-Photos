package upload

import (
	"context"
	"runtime"
	"testing"
	"time"

	"server/internal/storage/testfixture"

	"github.com/google/uuid"
)

// SessionManager persists a session through a Repository handle it opens
// while it holds sm.mu, the one mutex of every session on every Repository.
// A lifecycle mutation on one Repository then stalls every upload session on
// the server, here a progress read of a session on another Repository, for
// as long as that open waits.
func TestSessionManagerDoesNotWaitForARepositoryUnderItsMutex(t *testing.T) {
	testfixture.AccessPhase0(t, "Phase 4 opens SessionManager handles outside sm.mu")
	catalog, repository, files, _ := newPersistentSessionFixture(t)
	manager := NewSessionManager(time.Hour, catalog.Queries, files)
	// The other session's Repository is not registered, so it lives only in
	// memory and needs no Repository to answer.
	other := uuid.NewString()
	manager.CreateSession(context.Background(), other, "other.jpg", 10, 1, "image/jpeg", uuid.NewString(), "user")

	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	releaseMutation, err := files.AccessCoordinator().AcquireMutationsContext(ctx, []uuid.UUID{repository.RepoID})
	if err != nil {
		t.Fatal(err)
	}
	released := false
	release := func() {
		if !released {
			released = true
			releaseMutation()
		}
	}
	defer release()

	created := make(chan struct{})
	go func() {
		defer close(created)
		manager.CreateSession(context.Background(), uuid.NewString(), "photo.jpg", 10, 1, "image/jpeg", repository.RepoID.String(), "user")
	}()
	waitUntilHeld(t, manager)

	answered := make(chan struct{})
	go func() {
		defer close(answered)
		manager.GetSessionProgress(other)
	}()
	started := time.Now()
	select {
	case <-answered:
	case <-time.After(testfixture.MutationWait):
		t.Errorf("a progress read of a session on another Repository waited %s behind a session open on a Repository under a lifecycle mutation",
			time.Since(started).Round(time.Millisecond))
	}
	release()
	<-answered
	<-created
}

// waitUntilHeld blocks until another goroutine holds the manager's mutex.
func waitUntilHeld(t *testing.T, manager *SessionManager) {
	t.Helper()
	deadline := time.Now().Add(30 * time.Second)
	for manager.mu.TryRLock() {
		manager.mu.RUnlock()
		if time.Now().After(deadline) {
			t.Fatal("the session operation never took the session mutex")
		}
		runtime.Gosched()
	}
}
