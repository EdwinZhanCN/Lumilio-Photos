package recovery

import (
	"context"
	"database/sql"
	"testing"

	"server/internal/catalog/catalogtx"
	"server/internal/catalog/repo"
	"server/internal/storage/scan"
	"server/internal/storage/testfixture"
)

// parkingWriter parks the first catalog write of one operation at a gate,
// standing in for the commit coordinator's queue while recovery still holds
// its Repository handle.
type parkingWriter struct {
	inner     scan.Writer
	gate      *testfixture.Gate
	operation catalogtx.Operation
}

func (w parkingWriter) WithTx(ctx context.Context, operation catalogtx.Operation, fn func(*sql.Tx, *repo.Queries) error) error {
	if operation == w.operation {
		if err := w.gate.Park(ctx); err != nil {
			return err
		}
	}
	return w.inner.WithTx(ctx, operation, fn)
}

// Recovery maintenance audits each Studio reassociation through the catalog
// writer while it holds the Repository handle it rewrote the record through.
func TestRecoveryReconcileReleasesTheRepositoryWhileItWaitsForTheWriter(t *testing.T) {
	testfixture.AccessPhase0(t, "Phase 4 closes the reconcile pass's handle before it waits for the catalog writer")
	f := newFixture(t)
	opened, _ := f.openLeftover(nil)
	f.index(opened)
	gate := testfixture.NewGate(t)
	f.recovery.writer = parkingWriter{inner: f.database, gate: gate, operation: catalogtx.OperationRepositoryRecovery}

	type outcome struct {
		result ReconcileResult
		err    error
	}
	done := make(chan outcome, 1)
	go func() {
		result, err := f.recovery.Reconcile(f.ctx, opened.RepoID)
		done <- outcome{result, err}
	}()
	gate.WaitParked(t)
	testfixture.RequireMutationGranted(t, f.files.AccessCoordinator(), "recovery reconcile waiting for the catalog writer", opened.RepoID)
	gate.Release()
	finished := <-done
	if finished.err != nil || finished.result.StudioReassociated != 1 {
		t.Fatalf("reconcile = %+v, %v; want the Studio record reassociated", finished.result, finished.err)
	}
}
