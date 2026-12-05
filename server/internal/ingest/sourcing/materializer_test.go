package sourcing

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"

	"server/internal/catalog/dbtypes"
	"server/internal/catalog/repo"
	"server/internal/media/hash"
	"server/internal/storage"
	"server/internal/storage/repocfg"
	"server/internal/storage/scan"
	"server/internal/storage/storagestate"
)

type memorySourceReader struct {
	commit     repo.RepositoryStagingCommit
	repository repo.Repository
	assets     map[uuid.UUID]repo.Asset
}

func (r *memorySourceReader) GetRepositoryStagingCommit(_ context.Context, commitID uuid.UUID) (repo.RepositoryStagingCommit, error) {
	if r.commit.CommitID != commitID {
		return repo.RepositoryStagingCommit{}, os.ErrNotExist
	}
	return r.commit, nil
}

func (r *memorySourceReader) GetAssetByIDAny(_ context.Context, assetID uuid.UUID) (repo.Asset, error) {
	asset, ok := r.assets[assetID]
	if !ok {
		return repo.Asset{}, os.ErrNotExist
	}
	return asset, nil
}

func (r *memorySourceReader) GetRepository(_ context.Context, repositoryID uuid.UUID) (repo.Repository, error) {
	if r.repository.RepoID != repositoryID {
		return repo.Repository{}, os.ErrNotExist
	}
	return r.repository, nil
}

func (r *memorySourceReader) GetPrimaryRepository(context.Context) (repo.Repository, error) {
	return r.repository, nil
}

type memoryStagingJournal struct {
	reader *memorySourceReader
}

func (j *memoryStagingJournal) Create(_ context.Context, params repo.CreateRepositoryStagingCommitParams) error {
	j.reader.commit = repo.RepositoryStagingCommit{
		CommitID:                params.CommitID,
		RepositoryID:            params.RepositoryID,
		OwnerID:                 params.OwnerID,
		SourceKind:              params.SourceKind,
		StagingPath:             params.StagingPath,
		OriginalFilename:        params.OriginalFilename,
		MimeType:                params.MimeType,
		FullHash:                params.FullHash,
		FileSize:                params.FileSize,
		QuickFingerprint:        params.QuickFingerprint,
		QuickFingerprintVersion: params.QuickFingerprintVersion,
		Status:                  "prepared",
		CreatedAt:               params.CreatedAt,
		UpdatedAt:               params.CreatedAt,
	}
	return nil
}

func (j *memoryStagingJournal) Claim(_ context.Context, params repo.ClaimRepositoryStagingCommitParams) (repo.RepositoryStagingCommit, error) {
	j.reader.commit.Status = "committing"
	j.reader.commit.UpdatedAt = params.UpdatedAt
	return j.reader.commit, nil
}

func (j *memoryStagingJournal) SetTarget(_ context.Context, params repo.SetRepositoryStagingCommitTargetParams) (repo.RepositoryStagingCommit, error) {
	j.reader.commit.TargetPath = params.TargetPath
	j.reader.commit.UpdatedAt = params.UpdatedAt
	return j.reader.commit, nil
}

func (j *memoryStagingJournal) MarkOnDisk(_ context.Context, params repo.MarkRepositoryStagingCommitOnDiskParams) error {
	j.reader.commit.Status = "committed"
	j.reader.commit.TargetPath = params.TargetPath
	j.reader.commit.UpdatedAt = params.UpdatedAt
	return nil
}

func (j *memoryStagingJournal) Complete(_ context.Context, params repo.CompleteRepositoryStagingCommitParams) error {
	j.reader.commit.Status = "completed"
	j.reader.commit.EntryID = params.EntryID
	j.reader.commit.AssetID = params.AssetID
	j.reader.commit.FailureCode = nil
	j.reader.commit.FailureDetail = nil
	j.reader.commit.CompletedAt = params.CompletedAt
	return nil
}

func (j *memoryStagingJournal) Quarantine(_ context.Context, params repo.QuarantineRepositoryStagingCommitParams) error {
	j.reader.commit.Status = "quarantined"
	j.reader.commit.StagingPath = params.StagingPath
	j.reader.commit.FailureCode = params.FailureCode
	j.reader.commit.FailureDetail = params.FailureDetail
	j.reader.commit.UpdatedAt = params.UpdatedAt
	return nil
}

type racingStagingManager struct {
	storage.StagingManager
	onFirstCommit func(target string) error
	committedOnce bool
}

func (m *racingStagingManager) CommitStagingFile(ctx context.Context, repository storage.Repository, stagingFile *storage.StagingFile, finalPath string) error {
	if !m.committedOnce && m.onFirstCommit != nil {
		m.committedOnce = true
		if err := m.onFirstCommit(finalPath); err != nil {
			return err
		}
	}
	return m.StagingManager.CommitStagingFile(ctx, repository, stagingFile, finalPath)
}

func newMaterializerFixture(t *testing.T, strategy string, filename string, payload []byte) (*SourceMaterializer, *memorySourceReader, *storage.DefaultStagingManager, *storage.StagingFile) {
	t.Helper()
	root := t.TempDir()
	if err := storage.NewDirectoryManager().CreateStructure(root); err != nil {
		t.Fatal(err)
	}
	repoID := uuid.New()
	cfg := repocfg.NewRepositoryConfig("Test", repocfg.WithStorageStrategy(strategy), repocfg.WithLocalSettings("rename"))
	cfg.ID = repoID.String()
	if err := cfg.SaveConfigToFile(root); err != nil {
		t.Fatal(err)
	}
	row := repo.Repository{
		RepoID:       repoID,
		Name:         "Test",
		Path:         root,
		Reachability: storagestate.RepositoryReachabilityActive,
	}
	repository := storage.Repository{RepoID: row.RepoID, Name: row.Name, Path: row.Path, Reachability: row.Reachability}
	files := storage.NewRepositoryFSFactory(nil, nil)
	stagingManager := storage.NewStagingManager(files)

	staged, opened, err := stagingManager.CreateStagingFile(context.Background(), repository, filename)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := opened.Write(payload); err != nil {
		_ = opened.Close()
		t.Fatal(err)
	}
	if err := opened.Close(); err != nil {
		t.Fatal(err)
	}
	layered, err := hash.CalculateLayeredBLAKE3Reader(strings.NewReader(string(payload)), int64(len(payload)))
	if err != nil {
		t.Fatal(err)
	}

	commitID := uuid.New()
	now := dbtypes.NewTimestamp(time.Now().UTC())
	reader := &memorySourceReader{
		repository: row,
		assets:     map[uuid.UUID]repo.Asset{},
		commit: repo.RepositoryStagingCommit{
			CommitID:                commitID,
			RepositoryID:            repoID,
			OwnerID:                 1,
			SourceKind:              string(IngestSourceUpload),
			StagingPath:             staged.PrivatePath,
			OriginalFilename:        filename,
			MimeType:                "image/jpeg",
			FullHash:                strings.ToLower(layered.ContentHash),
			FileSize:                layered.FileSize,
			QuickFingerprint:        layered.QuickFingerprint,
			QuickFingerprintVersion: layered.QuickFingerprintVersion,
			Status:                  "prepared",
			CreatedAt:               now,
			UpdatedAt:               now,
		},
	}
	journal := &memoryStagingJournal{reader: reader}
	materializer := NewSourceMaterializer(reader, journal, stagingManager, nil, nil, files)
	materializer.SetActivation(func(_ context.Context, fact scan.KnownContent) (scan.KnownBinding, error) {
		assetID := uuid.New()
		ownerID := fact.OwnerID
		reader.assets[assetID] = repo.Asset{
			AssetID:          assetID,
			OwnerID:          &ownerID,
			OriginalFilename: filename,
		}
		return scan.KnownBinding{EntryID: uuid.New(), AssetID: assetID, ContentID: uuid.New()}, nil
	})
	return materializer, reader, stagingManager, staged
}

func TestMaterializeCommitDeduplicatesOnConcurrentExistRace(t *testing.T) {
	payload := []byte("same-image-bytes-from-concurrent-upload")
	materializer, reader, baseStaging, staged := newMaterializerFixture(t, "flat", "DSC_1923.jpg", payload)

	materializer.stagingManager = &racingStagingManager{
		StagingManager: baseStaging,
		onFirstCommit: func(target string) error {
			abs := filepath.Join(reader.repository.Path, filepath.FromSlash(target))
			if err := os.MkdirAll(filepath.Dir(abs), 0o755); err != nil {
				return err
			}
			return os.WriteFile(abs, payload, 0o644)
		},
	}

	asset, err := materializer.MaterializeCommit(context.Background(), reader.commit.CommitID)
	if err != nil {
		t.Fatalf("concurrent duplicate commit failed: %v", err)
	}
	if asset == nil || reader.commit.Status != "completed" {
		t.Fatalf("commit status=%q asset=%v, want completed asset", reader.commit.Status, asset)
	}
	if reader.commit.TargetPath == nil || *reader.commit.TargetPath != "inbox/DSC_1923.jpg" {
		t.Fatalf("target path=%v, want inbox/DSC_1923.jpg", reader.commit.TargetPath)
	}
	if _, err := os.Stat(filepath.Join(reader.repository.Path, filepath.FromSlash(staged.PrivatePath))); !os.IsNotExist(err) {
		t.Fatalf("redundant staging file remained after deduplication: %v", err)
	}
}

func TestMaterializeCommitReallocatesInboxPathOnDifferentBytesExistRace(t *testing.T) {
	winnerBytes := []byte("camera-A-photo-bytes")
	loserBytes := []byte("camera-B-different-photo-bytes")
	materializer, reader, baseStaging, staged := newMaterializerFixture(t, "flat", "IMG_0001.jpg", loserBytes)

	materializer.stagingManager = &racingStagingManager{
		StagingManager: baseStaging,
		onFirstCommit: func(target string) error {
			abs := filepath.Join(reader.repository.Path, filepath.FromSlash(target))
			if err := os.MkdirAll(filepath.Dir(abs), 0o755); err != nil {
				return err
			}
			return os.WriteFile(abs, winnerBytes, 0o644)
		},
	}

	asset, err := materializer.MaterializeCommit(context.Background(), reader.commit.CommitID)
	if err != nil {
		t.Fatalf("concurrent different-byte commit failed: %v", err)
	}
	if asset == nil || reader.commit.Status != "completed" {
		t.Fatalf("commit status=%q asset=%v, want completed asset", reader.commit.Status, asset)
	}
	if reader.commit.TargetPath == nil || *reader.commit.TargetPath != "inbox/IMG_0001 (1).jpg" {
		t.Fatalf("target path=%v, want inbox/IMG_0001 (1).jpg", reader.commit.TargetPath)
	}
	gotWinner, err := os.ReadFile(filepath.Join(reader.repository.Path, "inbox", "IMG_0001.jpg"))
	if err != nil || string(gotWinner) != string(winnerBytes) {
		t.Fatalf("winner file=%q err=%v, want %q", gotWinner, err, winnerBytes)
	}
	gotLoser, err := os.ReadFile(filepath.Join(reader.repository.Path, "inbox", "IMG_0001 (1).jpg"))
	if err != nil || string(gotLoser) != string(loserBytes) {
		t.Fatalf("reallocated file=%q err=%v, want %q", gotLoser, err, loserBytes)
	}
	if _, err := os.Stat(filepath.Join(reader.repository.Path, filepath.FromSlash(staged.PrivatePath))); !os.IsNotExist(err) {
		t.Fatalf("staging file remained after reallocated commit: %v", err)
	}
}

func TestMaterializeCommitQuarantineReturnsTypedErrorAndPersistsAcrossReentry(t *testing.T) {
	payload := []byte("cas-conflict-source-bytes")
	materializer, reader, _, _ := newMaterializerFixture(t, "cas", "photo.jpg", payload)

	repository, err := storage.ReadRepository(context.Background(), reader, reader.repository.RepoID)
	if err != nil {
		t.Fatal(err)
	}
	target, err := materializer.stagingManager.ResolveInboxPath(context.Background(), repository, "photo.jpg", reader.commit.FullHash)
	if err != nil {
		t.Fatal(err)
	}
	abs := filepath.Join(reader.repository.Path, filepath.FromSlash(target))
	if err := os.MkdirAll(filepath.Dir(abs), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(abs, []byte("corrupted-cas-bytes"), 0o644); err != nil {
		t.Fatal(err)
	}

	_, err = materializer.MaterializeCommit(context.Background(), reader.commit.CommitID)
	if !errors.Is(err, ErrStagingQuarantined) {
		t.Fatalf("first quarantine err=%v, want ErrStagingQuarantined", err)
	}
	var quarantined *StagingQuarantinedError
	if !errors.As(err, &quarantined) || quarantined.TerminalCode() != "target_conflict" {
		t.Fatalf("quarantined=%+v, want target_conflict", quarantined)
	}
	if reader.commit.Status != "quarantined" {
		t.Fatalf("commit status=%q, want quarantined", reader.commit.Status)
	}

	// Re-entering MaterializeCommit after a crash before receipt acknowledgement
	// must still return a typed StagingQuarantinedError carrying the stored code.
	_, err = materializer.MaterializeCommit(context.Background(), reader.commit.CommitID)
	if !errors.Is(err, ErrStagingQuarantined) {
		t.Fatalf("re-entry err=%v, want ErrStagingQuarantined", err)
	}
	quarantined = nil
	if !errors.As(err, &quarantined) || quarantined.TerminalCode() != "target_conflict" {
		t.Fatalf("re-entry quarantined=%+v, want target_conflict", quarantined)
	}
}
