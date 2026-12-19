package app

import (
	"crypto/rand"
	"errors"
	"fmt"

	"lumilio.dev/server/internal/httpapi"
	"lumilio.dev/server/internal/kernel/wait"
	storagehttp "lumilio.dev/server/internal/storage/http"
	"lumilio.dev/server/internal/storage/ops"
)

// The storage service unit (manifest batch 14) wires the storage commands, the
// reads of the Storage page and the unit's part of startup (DESIGN 8.2). Its
// schema is registered by storage-core (schema_storage.go). It adds, by slot
// (slots run in ascending value, never by batch; amendment 453):
//
//	2    storage-claim         runtime ownership of every registered path
//	4    storage-recover       storage commands recovered, orphaned maintenance
//	                           released, then the Default Storage Location
//	                           bootstrap (no Repository is created: INV-01)
//	5.2  storage-work-recovery layout repair and the `work/` recovery, after
//	                           trash-svc's 5.1
//	6    storage-activity      held repository activity back to idle
//	7.1  storage-reconcile     reachability once
//	8    loops                 storage-reconciler (1 min), capacity-monitor (30 s)
func init() {
	Register(Wiring{Unit: "storage-svc", Batch: 14, Wire: wireStorage})
}

// consentKeyBytes is the size of the key that signs the consent tokens of the
// storage commands (DESIGN 11, "The token key").
const consentKeyBytes = 32

// newConsentKey is made once per run generation from crypto/rand, so a token
// dies with its generation as the old one died with its process; a failed read
// fails the generation's start. `setup` takes the same ops.Service through
// Provided (amendment 454), so one key signs and checks every token.
func newConsentKey() ([]byte, error) {
	key := make([]byte, consentKeyBytes)
	if _, err := rand.Read(key); err != nil {
		return nil, fmt.Errorf("generate the storage consent key: %w", err)
	}
	return key, nil
}

func wireStorage(g *Gen) error {
	key, err := newConsentKey()
	if err != nil {
		return err
	}
	svc := ops.New(storageConfig(g, key))
	// Later wirings take the service through Provided (DESIGN 8.2, amendment
	// 454): setup registers the adopt recoverer on it before step 4 runs.
	if err := Provide(g, svc); err != nil {
		return err
	}
	steps := []struct {
		n    int
		name string
		fn   func(wait.Deadline) error
	}{
		{StepClaim, "storage-claim", svc.Claim},
		{StepRecover, "storage-recover", func(dl wait.Deadline) error { return classifyDefaultStorage(svc.Recover(dl)) }},
		{StepWork, "storage-work-recovery", svc.RecoverWork},
		{StepSettle, "storage-activity", svc.SettleActivity},
		{StepReconcile, "storage-reconcile", svc.Reconcile},
	}
	for _, s := range steps {
		if err := g.Step(s.n, s.name, s.fn); err != nil {
			return err
		}
	}
	if err := g.Loop("storage-reconciler", svc.RunReconciler); err != nil {
		return err
	}
	if err := g.Loop("capacity-monitor", svc.RunCapacityMonitor); err != nil {
		return err
	}
	g.Register(func(api *httpapi.API) { storagehttp.Register(api, svc, svc) })
	return nil
}

// storageConfig is the operations' configuration of one generation: the
// generation's own parts, its Coordinator included, whose Stamper every
// stamped read of the unit takes (DESIGN 11, amendment 530).
func storageConfig(g *Gen, key []byte) ops.Config {
	return ops.Config{
		TokenKey:    key,
		Reads:       g.Reads,
		Catalog:     ops.NewCatalog(g.Catalog.Reader, g.Foreground, g.Background),
		Clock:       g.Clock,
		IDs:         g.IDs,
		Coordinator: g.Coordinator,
		Lifecycle:   g.FS.Lifecycle,
		Scan:        g.ScanFS,
		DefaultPath: g.Config.Storage.Path,
		Log:         g.Logs.Named("storage"),
	}
}

// classifyDefaultStorage wraps the bootstrap's two refusals into the app's
// startup failures, which name the operator's way out.
func classifyDefaultStorage(err error) error {
	switch {
	case err == nil:
		return nil
	case errors.Is(err, ops.ErrDefaultMigrationRejected):
		return fmt.Errorf("%w: %w", ErrDefaultStorageMigrationRejected, err)
	case errors.Is(err, ops.ErrDefaultUnavailable):
		return fmt.Errorf("%w: %w", ErrDefaultStorageUnavailable, err)
	}
	return err
}
