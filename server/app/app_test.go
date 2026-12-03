package app

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"server/config"
	"server/internal/catalog"
	"server/internal/catalog/repo"
	"server/internal/storage"
	"server/internal/storage/storagestate"

	"github.com/google/uuid"
)

type fakeRiverStopper struct {
	stopErr       error
	forcedErr     error
	stopped       chan struct{}
	stopCalls     int
	forcedCalls   int
	closeOnForced bool
}

type fakeDefaultStorageRuntimeManager struct {
	ensureStorageLocation *repo.StorageLocation
	ensureErr             error
	storageLocations      []repo.StorageLocation
	listErr               error
}

func (fake fakeDefaultStorageRuntimeManager) EnsureDefaultStorageLocation(context.Context, string, ...storage.LifecycleRequest) (*repo.StorageLocation, error) {
	return fake.ensureStorageLocation, fake.ensureErr
}

func (fake fakeDefaultStorageRuntimeManager) ListStorageLocations(context.Context) ([]repo.StorageLocation, error) {
	return fake.storageLocations, fake.listErr
}

func TestDefaultStorageRecoveryKeepsRuntimeStartableInDegradedMode(t *testing.T) {
	registered := repo.StorageLocation{
		StorageLocationID: uuid.New(), Kind: storagestate.StorageLocationKindDefault,
		Status: storagestate.StorageLocationStatusOffline, Path: "/missing/default",
	}
	startup, err := ensureDefaultStorageForRuntime(context.Background(), fakeDefaultStorageRuntimeManager{
		ensureErr:        storage.ErrStorageLocationOffline,
		storageLocations: []repo.StorageLocation{registered},
	}, registered.Path)
	if err != nil {
		t.Fatalf("registered default storage stopped runtime startup: %v", err)
	}
	if !startup.Degraded || startup.Location == nil || startup.Location.StorageLocationID != registered.StorageLocationID || startup.Reason != defaultStorageReasonOffline {
		t.Fatalf("degraded result = %+v", startup)
	}

	// A corrupt or newer marker at the registered path is the same restricted
	// runtime with its own reason; the marker is never replaced.
	startup, err = ensureDefaultStorageForRuntime(context.Background(), fakeDefaultStorageRuntimeManager{
		ensureErr:        storage.ErrStorageLocationInvalid,
		storageLocations: []repo.StorageLocation{registered},
	}, registered.Path)
	if err != nil || !startup.Degraded || startup.Location == nil || startup.Reason != defaultStorageReasonMarkerInvalid {
		t.Fatalf("invalid registered marker = %+v err=%v", startup, err)
	}

	// A first run that cannot create its default at all is fatal and classified.
	startup, err = ensureDefaultStorageForRuntime(context.Background(), fakeDefaultStorageRuntimeManager{
		ensureErr: storage.ErrStorageLocationOffline,
	}, "/fresh/unavailable")
	if err == nil || startup.Degraded || ClassifyStartupFailure(err).Code != StartupFailureDefaultStorageUnavailable {
		t.Fatalf("fresh initialization failure = %v startup=%+v", err, startup)
	}

	// A first run whose configured folder holds a marker this build cannot
	// adopt serves restricted: nothing registered, nothing provisioned.
	startup, err = ensureDefaultStorageForRuntime(context.Background(), fakeDefaultStorageRuntimeManager{
		ensureErr: storage.ErrStorageLocationInvalid,
	}, "/fresh/corrupt-marker")
	if err != nil || !startup.Degraded || startup.Location != nil || startup.Reason != defaultStorageReasonMarkerInvalid {
		t.Fatalf("fresh invalid marker = %+v err=%v", startup, err)
	}

	startup, err = ensureDefaultStorageForRuntime(context.Background(), fakeDefaultStorageRuntimeManager{
		ensureErr:        storage.ErrStorageLocationInvalid,
		storageLocations: []repo.StorageLocation{registered},
	}, "/different/identity")
	if err == nil || startup.Degraded || ClassifyStartupFailure(err).Code != StartupFailureDefaultStorageMigrationRejected {
		t.Fatalf("invalid migration target = %v startup=%+v", err, startup)
	}
}

func TestDefaultStorageRecoveryCanonicalizesOfflinePathAliases(t *testing.T) {
	realParent := t.TempDir()
	aliasParent := filepath.Join(t.TempDir(), "alias")
	if err := os.Symlink(realParent, aliasParent); err != nil {
		t.Skipf("filesystem does not permit symlink fixture: %v", err)
	}
	registered := repo.StorageLocation{
		StorageLocationID: uuid.New(), Kind: storagestate.StorageLocationKindDefault,
		Status: storagestate.StorageLocationStatusOffline, Path: filepath.Join(realParent, "offline-default"),
	}
	startup, err := ensureDefaultStorageForRuntime(context.Background(), fakeDefaultStorageRuntimeManager{
		ensureErr:        storage.ErrStorageLocationOffline,
		storageLocations: []repo.StorageLocation{registered},
	}, filepath.Join(aliasParent, "offline-default"))
	if err != nil || !startup.Degraded || startup.Location == nil || startup.Location.StorageLocationID != registered.StorageLocationID {
		t.Fatalf("canonical offline alias was not recognized: %+v err=%v", startup, err)
	}
}

func (fake *fakeRiverStopper) Stop(context.Context) error {
	fake.stopCalls++
	return fake.stopErr
}

func (fake *fakeRiverStopper) StopAndCancel(context.Context) error {
	fake.forcedCalls++
	if fake.closeOnForced {
		close(fake.stopped)
		fake.closeOnForced = false
	}
	return fake.forcedErr
}

func (fake *fakeRiverStopper) Stopped() <-chan struct{} {
	return fake.stopped
}

func TestStopRiverQueueUsesForcedCancellationAfterDrainFailure(t *testing.T) {
	fake := &fakeRiverStopper{
		stopErr:       context.DeadlineExceeded,
		stopped:       make(chan struct{}),
		closeOnForced: true,
	}
	if err := stopRiverQueue(fake, time.Millisecond, time.Millisecond); err != nil {
		t.Fatalf("stopRiverQueue: %v", err)
	}
	if fake.stopCalls != 1 || fake.forcedCalls != 1 {
		t.Fatalf("stop calls = %d/%d, want 1/1", fake.stopCalls, fake.forcedCalls)
	}
}

func TestStopRiverQueueRequiresStoppedConfirmation(t *testing.T) {
	fake := &fakeRiverStopper{
		stopped:       make(chan struct{}),
		closeOnForced: true,
	}
	if err := stopRiverQueue(fake, time.Millisecond, time.Millisecond); err != nil {
		t.Fatalf("stopRiverQueue: %v", err)
	}
	if fake.stopCalls != 1 || fake.forcedCalls != 1 {
		t.Fatalf("unconfirmed graceful stop calls = %d/%d, want 1/1", fake.stopCalls, fake.forcedCalls)
	}
}

func TestStopRiverQueueRejectsUnconfirmedStop(t *testing.T) {
	fake := &fakeRiverStopper{
		stopErr:   context.DeadlineExceeded,
		forcedErr: context.DeadlineExceeded,
		stopped:   make(chan struct{}),
	}
	err := stopRiverQueue(fake, time.Millisecond, time.Millisecond)
	if err == nil {
		t.Fatal("stopRiverQueue accepted an unconfirmed stop")
	}
	if !errors.Is(err, context.DeadlineExceeded) {
		t.Fatalf("stopRiverQueue error = %v", err)
	}
}

func TestPprofHostCanRestartOnSameAddress(t *testing.T) {
	first, err := startPprofHost("127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	addr := first.server.Addr
	shutdownCtx, cancel := context.WithTimeout(context.Background(), time.Second)
	if err := first.shutdown(shutdownCtx); err != nil {
		cancel()
		t.Fatal(err)
	}
	cancel()

	second, err := startPprofHost(addr)
	if err != nil {
		t.Fatalf("restart pprof host on %s: %v", addr, err)
	}
	shutdownCtx, cancel = context.WithTimeout(context.Background(), time.Second)
	defer cancel()
	if err := second.shutdown(shutdownCtx); err != nil {
		t.Fatal(err)
	}
}

func TestRunRejectsStructLiteralConfig(t *testing.T) {
	err := Run(context.Background(), config.AppConfig{}, OperatorControls{})
	if err == nil || !strings.Contains(err.Error(), "strict manifest loader") {
		t.Fatalf("expected unvalidated config rejection, got %v", err)
	}
}

func TestProductURLUsesLoopbackForDesktopListeners(t *testing.T) {
	for _, test := range []struct {
		listen string
		want   string
	}{
		{listen: ":6680", want: "http://127.0.0.1:6680"},
		{listen: "0.0.0.0:6680", want: "http://127.0.0.1:6680"},
		{listen: "127.0.0.1:6680", want: "http://127.0.0.1:6680"},
	} {
		if got := productURL(test.listen); got != test.want {
			t.Fatalf("productURL(%q) = %q, want %q", test.listen, got, test.want)
		}
	}
}

func TestWALStateOnlyRearmsCheckpointAfterFileChanges(t *testing.T) {
	checkpointed := catalog.WALState{SizeBytes: 8 << 20, ModifiedAt: time.Unix(10, 20)}
	if !walStateAlreadyCheckpointed(checkpointed, checkpointed, true) {
		t.Fatal("identical WAL version must not schedule another passive checkpoint")
	}
	if walStateAlreadyCheckpointed(checkpointed, checkpointed, false) {
		t.Fatal("WAL without a completed checkpoint must remain eligible")
	}
	changed := checkpointed
	changed.ModifiedAt = changed.ModifiedAt.Add(time.Nanosecond)
	if walStateAlreadyCheckpointed(changed, checkpointed, true) {
		t.Fatal("a new WAL file version must re-arm checkpoint maintenance")
	}
}
