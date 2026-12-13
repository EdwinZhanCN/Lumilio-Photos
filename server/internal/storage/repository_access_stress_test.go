package storage_test

import (
	"bytes"
	"context"
	"database/sql"
	"errors"
	"fmt"
	"image"
	"image/jpeg"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/edwinzhancn/lumen-sdk/pkg/homenative"
	"github.com/google/uuid"
	"go.uber.org/zap"

	"server/config"
	"server/internal/catalog"
	"server/internal/catalog/catalogtx"
	"server/internal/catalog/repo"
	"server/internal/ingest/upload"
	"server/internal/media/imaging"
	"server/internal/people"
	"server/internal/storage"
	"server/internal/storage/access"
	"server/internal/storage/scan"
	"server/internal/storage/storagestate"
	"server/internal/storage/testfixture"
)

// stressDeadline bounds every operation of the stress test. None of them has
// a reason to wait anywhere near this long for a Repository.
const stressDeadline = 2 * time.Second

// stressReconnects is how many times the Repository moves and is reconnected
// while the workloads run, before it is removed.
const stressReconnects = 8

// Upload merge, scan, face apply, and the reconciler run against one
// Repository while it is moved and reconnected over and over, then removed.
// Every operation must finish, done or refused, within its deadline, and no
// goroutine may ever be parked waiting for a Repository on its way to a
// handle: handles fail fast, they never queue.
func TestRepositoryAccessStressNothingWaitsPastItsDeadline(t *testing.T) {
	if err := imaging.StartVips(); err != nil {
		t.Skipf("libvips is required for face crops: %v", err)
	}
	ctx := context.Background()
	s := newAccessStress(t)

	// Index the Repository once so face apply has an Asset to apply to.
	s.scanOnce(ctx)
	assetID, contentID := s.indexedAsset(ctx)

	var source bytes.Buffer
	if err := jpeg.Encode(&source, image.NewRGBA(image.Rect(0, 0, 80, 60)), nil); err != nil {
		t.Fatal(err)
	}
	faces := &homenative.Faces{Faces: []homenative.Face{{Box: homenative.Box{X: 10, Y: 10, Width: 30, Height: 30}, Confidence: 0.9}}}
	faceService := people.New(s.db.Queries, s.files, s.db.Writer)

	staging := storage.NewStagingManager(s.files)
	merger := upload.NewChunkMerger(staging)
	chunk := bytes.Repeat([]byte{0xd8}, 256<<10)

	s.workload("upload merge", 2, func(ctx context.Context) error {
		repository, err := s.repository(ctx)
		if err != nil {
			return err
		}
		session := uuid.New()
		var chunks []upload.ChunkInfo
		for index := 0; index < 2; index++ {
			_, destination, err := staging.CreateSessionChunk(context.Background(), repository, session, index)
			if err != nil {
				return err
			}
			_, writeErr := destination.Write(chunk)
			if err := errors.Join(writeErr, destination.Close()); err != nil {
				return err
			}
			chunks = append(chunks, upload.ChunkInfo{SessionID: session.String(), ChunkIndex: index, Size: int64(len(chunk))})
		}
		merger.AddChunks(session.String(), chunks)
		defer merger.ClearSession(session.String())
		merged, err := merger.MergeChunks(context.Background(), repository, session.String(), len(chunks), "upload.jpg")
		if err != nil {
			return err
		}
		return staging.RemoveStagingFile(context.Background(), repository, merged.StagingFile)
	})
	s.workload("scan", 2, func(ctx context.Context) error {
		if _, _, err := s.scanner.Request(ctx, s.id, scan.TriggerManual, "", "stress", time.Time{}); err != nil {
			return err
		}
		for turn := 0; turn < 64; turn++ {
			result, err := s.scanner.RunTurn(ctx, s.id)
			if err != nil {
				return err
			}
			if !result.HasMore || !result.NotBefore.IsZero() {
				break
			}
		}
		_, err := s.scanner.HashTurn(ctx, s.id, scan.MaxBatchRows)
		return err
	})
	s.workload("face apply", 1, func(ctx context.Context) error {
		repository, err := s.repository(ctx)
		if err != nil {
			return err
		}
		crops, err := people.PublishFaceCrops(ctx, s.files, repository, contentID, faces, source.Bytes())
		if err != nil {
			return err
		}
		plan, err := faceService.PlanFaceRecognition(ctx, assetID, faces)
		if err != nil {
			return err
		}
		return s.db.WithTx(ctx, catalogtx.OperationFaceMutation, func(tx *sql.Tx, _ *repo.Queries) error {
			return faceService.ApplyFaceResultsTx(ctx, tx, assetID, faces, crops, plan, 1)
		})
	})
	s.workload("reconciler tick", 1, func(ctx context.Context) error {
		return s.manager.ReconcileAll(ctx)
	})
	stopSampler := s.sampleReaderWaits()

	// The reconnect cycles move the tree while the workloads hold handles in
	// it, which Windows refuses; there the workloads and the removal still run.
	reconnects := stressReconnects
	if runtime.GOOS == "windows" {
		reconnects = 0
	}
	for cycle := 1; cycle <= reconnects; cycle++ {
		s.awaitProgress()
		current, err := s.db.ReaderQueries.GetRepository(ctx, s.id)
		if err != nil {
			t.Fatal(err)
		}
		moved := filepath.Join(s.location, fmt.Sprintf("photos-%d", cycle))
		if err := os.Rename(current.Path, moved); err != nil {
			t.Fatal(err)
		}
		s.lifecycle("reconnect", func(ctx context.Context) error {
			_, err := s.manager.ReconnectRepository(ctx, s.id.String(), moved, storage.LifecycleRequest{
				RequestID: fmt.Sprintf("stress-reconnect-%d", cycle), Actor: "test", ConfirmationType: "update_location",
			})
			return err
		})
	}
	s.awaitProgress()
	s.lifecycle("remove", func(ctx context.Context) error {
		_, err := s.manager.RemoveRepository(ctx, s.id.String(), storage.LifecycleRequest{RequestID: "stress-remove", Actor: "test"})
		return err
	})
	s.awaitProgress()
	s.stop()
	stopSampler()

	s.mu.Lock()
	defer s.mu.Unlock()
	for _, stall := range s.stalls {
		t.Error(stall)
	}
	if len(s.readerWaits) > 0 {
		t.Errorf("%d goroutine samples were parked waiting for a Repository to open a handle; the first:\n%s",
			s.readerWaitCount, strings.Join(s.readerWaits, "\n\n"))
	}
	for name, done := range s.succeeded {
		if done == 0 {
			t.Errorf("workload %q never succeeded, so the stress did not exercise it; last error: %v", name, s.lastErr[name])
		}
	}
	t.Logf("operations that succeeded: %v; refused or failed: %v", s.succeeded, s.failed)
}

type accessStress struct {
	t        *testing.T
	db       *catalog.DB
	files    *storage.RepositoryFSFactory
	manager  *storage.DefaultRepositoryManager
	scanner  *scan.Scanner
	location string
	id       uuid.UUID

	done     chan struct{}
	workers  sync.WaitGroup
	progress []*atomic.Int64

	mu              sync.Mutex
	stalls          []string
	readerWaits     []string
	readerWaitCount int
	succeeded       map[string]int
	failed          map[string]int
	lastErr         map[string]error
}

func newAccessStress(t *testing.T) *accessStress {
	t.Helper()
	ctx := context.Background()
	catalogDirectory := t.TempDir()
	if err := os.Chmod(catalogDirectory, 0o700); err != nil {
		t.Fatal(err)
	}
	database, err := catalog.Open(ctx, config.DatabaseConfig{Path: filepath.Join(catalogDirectory, "catalog.sqlite3")})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = database.Close(context.Background()) })
	if err := database.Migrate(ctx); err != nil {
		t.Fatal(err)
	}
	owner, err := database.Queries.CreateUser(ctx, repo.CreateUserParams{
		Username: "stress-owner", Password: "unused", DisplayName: "Stress Owner", Role: "admin",
		WebauthnUserHandle: []byte("stress-owner"),
	})
	if err != nil {
		t.Fatal(err)
	}
	files := storage.NewRepositoryFSFactory(access.NewRepositoryAccessCoordinator(), database.Queries)
	manager, err := storage.NewRepositoryManager(database.Writer, database.Reader, database.Queries, database.ReaderQueries, zap.NewNop(), nil, files)
	if err != nil {
		t.Fatal(err)
	}
	scanner, err := scan.New(database.ReaderQueries, database, files, scan.Config{})
	if err != nil {
		t.Fatal(err)
	}
	location := testfixture.NewLocation(t, testfixture.Valid)
	tree := location.Repository(t, "photos", testfixture.Valid, testfixture.Full)
	if _, err := manager.AddStorageLocation(ctx, location.Path, "Stress", storage.LifecycleRequest{RequestID: "stress-add", Actor: "test"}); err != nil {
		t.Fatal(err)
	}
	opened, err := manager.OpenRepository(ctx, tree.Path, &owner.UserID, storagestate.RepoRoleRegular,
		storage.LifecycleRequest{RequestID: "stress-open", Actor: "test"})
	if err != nil {
		t.Fatal(err)
	}
	return &accessStress{
		t: t, db: database, files: files, manager: manager, scanner: scanner, location: location.Path, id: opened.RepoID,
		done: make(chan struct{}), succeeded: map[string]int{}, failed: map[string]int{}, lastErr: map[string]error{},
	}
}

func (s *accessStress) repository(ctx context.Context) (storage.Repository, error) {
	return storage.ReadRepository(ctx, s.db.ReaderQueries, s.id)
}

func (s *accessStress) scanOnce(ctx context.Context) {
	s.t.Helper()
	if _, _, err := s.scanner.Request(ctx, s.id, scan.TriggerManual, "", "stress", time.Time{}); err != nil {
		s.t.Fatal(err)
	}
	for turn := 0; turn < 1_000; turn++ {
		result, err := s.scanner.RunTurn(ctx, s.id)
		if err != nil {
			s.t.Fatal(err)
		}
		if !result.HasMore {
			break
		}
	}
	for pass := 0; pass < 1_000; pass++ {
		result, err := s.scanner.HashTurn(ctx, s.id, scan.MaxBatchRows)
		if err != nil {
			s.t.Fatal(err)
		}
		if result.Bound+result.Deferred+result.Errors == 0 {
			return
		}
	}
	s.t.Fatal("hashing did not drain")
}

func (s *accessStress) indexedAsset(ctx context.Context) (uuid.UUID, uuid.UUID) {
	s.t.Helper()
	var assetID, contentID uuid.UUID
	if err := s.db.ReaderSQL.QueryRowContext(ctx, `
		SELECT asset_id, content_id FROM repository_entries
		WHERE repository_id = ? AND path = ? AND state = 'present'`, s.id, testfixture.OriginalPath).Scan(&assetID, &contentID); err != nil {
		s.t.Fatalf("the fixture original was not indexed: %v", err)
	}
	return assetID, contentID
}

// record files one operation's outcome: past its deadline is a stall, and
// any other result, done or refused, is fine.
func (s *accessStress) record(name string, started time.Time, ctx context.Context, err error) {
	elapsed := time.Since(started)
	s.mu.Lock()
	defer s.mu.Unlock()
	if elapsed >= stressDeadline || ctx.Err() != nil {
		s.stalls = append(s.stalls, fmt.Sprintf("%s waited %s, past its %s deadline: %v", name, elapsed.Round(time.Millisecond), stressDeadline, err))
	}
	if err == nil {
		s.succeeded[name]++
		return
	}
	s.failed[name]++
	s.lastErr[name] = err
}

// workload runs op in parallel goroutines until the stress stops.
func (s *accessStress) workload(name string, parallel int, op func(context.Context) error) {
	s.mu.Lock()
	s.succeeded[name] += 0
	s.mu.Unlock()
	for worker := 0; worker < parallel; worker++ {
		progress := &atomic.Int64{}
		s.progress = append(s.progress, progress)
		s.workers.Add(1)
		go func() {
			defer s.workers.Done()
			for {
				select {
				case <-s.done:
					return
				default:
				}
				ctx, cancel := context.WithTimeout(context.Background(), stressDeadline)
				started := time.Now()
				err := op(ctx)
				s.record(name, started, ctx, err)
				cancel()
				progress.Add(1)
			}
		}()
	}
}

// lifecycle runs one lifecycle operation under the stress deadline.
func (s *accessStress) lifecycle(name string, op func(context.Context) error) {
	ctx, cancel := context.WithTimeout(context.Background(), stressDeadline)
	defer cancel()
	started := time.Now()
	s.record(name, started, ctx, op(ctx))
}

// awaitProgress returns once every workload goroutine has finished two more
// operations, so each lifecycle step overlaps running work.
func (s *accessStress) awaitProgress() {
	s.t.Helper()
	marks := make([]int64, len(s.progress))
	for index, progress := range s.progress {
		marks[index] = progress.Load()
	}
	deadline := time.Now().Add(time.Minute)
	for index, progress := range s.progress {
		for progress.Load() < marks[index]+2 {
			if time.Now().After(deadline) {
				s.t.Fatal("a workload stopped making progress")
			}
			runtime.Gosched()
		}
	}
}

func (s *accessStress) stop() {
	close(s.done)
	s.workers.Wait()
}

// sampleReaderWaits dumps every goroutine's stack continuously and keeps the
// ones parked waiting for a Repository on their way to a handle, until the
// returned stop is called.
func (s *accessStress) sampleReaderWaits() func() {
	stop := make(chan struct{})
	stopped := make(chan struct{})
	go func() {
		defer close(stopped)
		buffer := make([]byte, 8<<20)
		for {
			select {
			case <-stop:
				return
			default:
			}
			dump := string(buffer[:runtime.Stack(buffer, true)])
			for _, goroutine := range strings.Split(dump, "\n\n") {
				if !parkedInReadLease(goroutine) {
					continue
				}
				s.mu.Lock()
				s.readerWaitCount++
				if len(s.readerWaits) == 0 {
					s.readerWaits = append(s.readerWaits, goroutine)
				}
				s.mu.Unlock()
			}
			time.Sleep(time.Millisecond)
		}
	}()
	return func() {
		close(stop)
		<-stopped
	}
}

// parkedInReadLease reports a goroutine parked waiting for a Repository on
// its way to a handle: a RepositoryFS or RepositoryFile open blocked on a
// channel inside the access coordinator, its lifecycle mutex, or a
// maintenance barrier's drain. Every Repository wait is built on a channel,
// so this is where a reader that queued would park. Handles fail fast, so a
// reader has nowhere to park: the coordinator's own mutex is held only to
// update counters and is not a wait for a Repository.
func parkedInReadLease(goroutine string) bool {
	if !strings.Contains(goroutine, "[select") && !strings.Contains(goroutine, "[chan receive") {
		return false
	}
	if !strings.Contains(goroutine, "storage.(*RepositoryFSFactory).OpenContext") {
		return false
	}
	return strings.Contains(goroutine, "storage/access.(*RepositoryAccessCoordinator).") ||
		strings.Contains(goroutine, "storage/access.(*lifecycleLock).acquire") ||
		strings.Contains(goroutine, "storage/access.(*MaintenanceBarrier).DrainContext")
}

// The probe is what makes the stress test's "no reader parked" meaningful,
// so it must recognize a reader parked in the coordinator and nothing else.
func TestParkedReaderProbeRecognizesAReaderWaitingForARepository(t *testing.T) {
	parked := `goroutine 7 [select]:
server/internal/storage/access.(*lifecycleLock).acquire(0x1, {0x2, 0x3}, 0x1)
	/server/internal/storage/repository_access.go:1 +0x1
server/internal/storage.(*RepositoryFSFactory).OpenContext(0x1, {0x2, 0x3}, {0x4})
	/server/internal/storage/repository_fs.go:1 +0x1`
	if !parkedInReadLease(parked) {
		t.Error("a reader parked in the lifecycle mutex was not recognized")
	}
	for name, goroutine := range map[string]string{
		"running reader": strings.Replace(parked, "[select]", "[running]", 1),
		"lifecycle operation": `goroutine 9 [select]:
server/internal/storage/access.(*MaintenanceBarrier).DrainContext(0x1, {0x2, 0x3})
	/server/internal/storage/repository_access.go:1 +0x1
server/internal/storage.(*DefaultRepositoryManager).RemoveRepository(0x1)
	/server/internal/storage/repo_manager.go:1 +0x1`,
		"reader waiting for the catalog": `goroutine 8 [select]:
database/sql.(*DB).conn(0x1, {0x2, 0x3}, 0x1)
	/go/src/database/sql/sql.go:1 +0x1
server/internal/storage.(*RepositoryFSFactory).OpenContext(0x1, {0x2, 0x3}, {0x4})
	/server/internal/storage/repository_fs.go:1 +0x1`,
	} {
		if parkedInReadLease(goroutine) {
			t.Errorf("%s was counted as a reader parked for a Repository", name)
		}
	}
}
