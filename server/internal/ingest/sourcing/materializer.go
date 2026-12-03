package sourcing

import (
	"context"
	"errors"
	"fmt"
	"io/fs"
	"path"
	"strings"
	"time"

	"github.com/google/uuid"
	"go.uber.org/zap"

	"server/internal/catalog/dbtypes"
	"server/internal/catalog/repo"
	"server/internal/foundation/logging"
	fileutil "server/internal/media/file"
	"server/internal/media/hash"
	"server/internal/storage"
	"server/internal/storage/admission"
	"server/internal/storage/layout"
	"server/internal/storage/scan"
)

// SourceMaterializer owns the recoverable private-staging to scan-index
// commit boundary for upload and cloud sources. Asset processing is activated
// by the entry binding; this type never inserts processing jobs directly.
type SourceMaterializer struct {
	reader         SourceReader
	journal        StagingJournal
	stagingManager storage.StagingManager
	files          *storage.RepositoryFSFactory
	activate       func(context.Context, scan.KnownContent) (scan.KnownBinding, error)
	logger         *zap.Logger
	auditProvider  logging.RepositoryAuditProvider
	capacityGuard  interface {
		CheckRepositoryWriteCapacity(context.Context, string, uint64) (storage.CapacityDecision, error)
	}
}

type SourceReader interface {
	GetRepositoryStagingCommit(context.Context, uuid.UUID) (repo.RepositoryStagingCommit, error)
	GetAssetByIDAny(context.Context, uuid.UUID) (repo.Asset, error)
	GetRepository(context.Context, uuid.UUID) (repo.Repository, error)
	GetPrimaryRepository(context.Context) (repo.Repository, error)
}

func NewSourceMaterializer(
	reader SourceReader,
	journal StagingJournal,
	stagingManager storage.StagingManager,
	logger *zap.Logger,
	auditProvider logging.RepositoryAuditProvider,
	files *storage.RepositoryFSFactory,
) *SourceMaterializer {
	if logger == nil {
		logger = zap.NewNop()
	}
	return &SourceMaterializer{
		reader: reader, journal: journal, stagingManager: stagingManager, files: files,
		logger:        logger.With(zap.String("component", "source_materializer")),
		auditProvider: auditProvider,
	}
}

func (m *SourceMaterializer) SetCapacityGuard(guard interface {
	CheckRepositoryWriteCapacity(context.Context, string, uint64) (storage.CapacityDecision, error)
}) {
	m.capacityGuard = guard
}

// SetActivation installs the sole catalog publication boundary for immutable
// source facts. Production wires it to the commit coordinator; this type never
// receives a catalog writer or a materializer with a write method.
func (m *SourceMaterializer) SetActivation(activate func(context.Context, scan.KnownContent) (scan.KnownBinding, error)) {
	m.activate = activate
}

// MaterializeStaged registers an unjournaled source when needed and resumes the
// durable commit. A returned prepared error means catalog state owns the bytes
// and callers must not remove them.
func (m *SourceMaterializer) MaterializeStaged(ctx context.Context, source IngestSource) (result *repo.Asset, resultErr error) {
	prepared := source.CommitID != uuid.Nil
	defer func() {
		if resultErr != nil {
			resultErr = WithStagingOwnership(resultErr, prepared)
		}
	}()
	if m == nil || m.reader == nil || m.journal == nil || m.stagingManager == nil {
		return nil, errors.New("source materializer unavailable")
	}
	if source.Kind != IngestSourceUpload && source.Kind != IngestSourceCloud {
		return nil, fmt.Errorf("source %q is not staged ingest", source.Kind)
	}
	if source.CommitID != uuid.Nil {
		return m.MaterializeCommit(ctx, source.CommitID)
	}

	validation := fileutil.ValidateFile(source.OriginalFilename, source.ContentType)
	if !validation.Valid {
		return nil, fmt.Errorf("file validation failed: %s", validation.ErrorReason)
	}
	repository, err := m.resolveRepository(ctx, source.RepositoryID)
	if err != nil {
		return nil, err
	}
	ownerID, err := resolvedOwner(source.OwnerID, repository.DefaultOwnerID)
	if err != nil {
		return nil, err
	}
	stagingFile, err := stagingHandle(repository.RepoID, source.StagingPath, source.OriginalFilename, source.Timestamp)
	if err != nil {
		return nil, err
	}
	verified, err := m.hashStaging(ctx, repository, stagingFile)
	if err != nil {
		return nil, err
	}
	if source.ContentHash != nil && !strings.EqualFold(strings.TrimSpace(*source.ContentHash), verified.ContentHash) {
		return nil, errors.New("staged file does not match the server-verified source hash")
	}
	commitID := uuid.New()
	now := dbtypes.NewTimestamp(time.Now().UTC())
	err = m.journal.Create(ctx, repo.CreateRepositoryStagingCommitParams{
		CommitID: commitID, RepositoryID: repository.RepoID, OwnerID: ownerID,
		SourceKind: string(source.Kind), StagingPath: stagingFile.PrivatePath,
		OriginalFilename: source.OriginalFilename, MimeType: validation.MimeType,
		FullHash: strings.ToLower(verified.ContentHash), FileSize: verified.FileSize,
		QuickFingerprint:        verified.QuickFingerprint,
		QuickFingerprintVersion: verified.QuickFingerprintVersion, CreatedAt: now,
	})
	if err != nil {
		return nil, fmt.Errorf("journal source staging: %w", err)
	}
	prepared = true
	return m.materializeCommit(ctx, commitID, verified)
}

// MaterializeCommit resumes one staging journal by stable identifier. It is
// safe after crashes before/after the filesystem rename, scan binding, or
// journal completion.
func (m *SourceMaterializer) MaterializeCommit(ctx context.Context, commitID uuid.UUID) (*repo.Asset, error) {
	return m.materializeCommit(ctx, commitID, nil)
}

func (m *SourceMaterializer) materializeCommit(ctx context.Context, commitID uuid.UUID, preverified *hash.LayeredHashResult) (*repo.Asset, error) {
	record, err := m.reader.GetRepositoryStagingCommit(ctx, commitID)
	if err != nil {
		return nil, fmt.Errorf("load staging commit: %w", err)
	}
	if record.Status == "completed" && record.AssetID.Valid {
		asset, assetErr := m.reader.GetAssetByIDAny(ctx, record.AssetID.UUID)
		return &asset, assetErr
	}
	if record.Status == "quarantined" {
		return nil, newStagingQuarantinedError(commitID, valueOrEmptyString(record.FailureCode), valueOrEmptyString(record.FailureDetail), nil)
	}
	previousStatus := record.Status
	record, err = m.journal.Claim(ctx, repo.ClaimRepositoryStagingCommitParams{
		CommitID: commitID, UpdatedAt: dbtypes.NewTimestamp(time.Now().UTC()),
	})
	if err != nil {
		return nil, fmt.Errorf("claim staging commit: %w", err)
	}
	repository, err := storage.ReadRepository(ctx, m.reader, record.RepositoryID)
	if err != nil {
		return nil, err
	}
	if err := admission.CheckUpload(repository, admission.WriteFacts{}); err != nil {
		return nil, err
	}
	validation := fileutil.ValidateFile(record.OriginalFilename, record.MimeType)
	if !validation.Valid {
		return nil, m.quarantine(ctx, repository, record, "unsupported_media", errors.New(validation.ErrorReason))
	}
	stagingFile, err := stagingHandle(record.RepositoryID, record.StagingPath, record.OriginalFilename, record.CreatedAt.Time)
	if err != nil {
		return nil, m.quarantine(ctx, repository, record, "invalid_staging_handle", err)
	}
	target := ""
	if record.TargetPath != nil {
		target = *record.TargetPath
	} else {
		target, err = m.stagingManager.ResolveInboxPath(ctx, repository, record.OriginalFilename, record.FullHash)
		if err != nil {
			return nil, err
		}
		record, err = m.journal.SetTarget(ctx, repo.SetRepositoryStagingCommitTargetParams{
			CommitID: commitID, TargetPath: &target, UpdatedAt: dbtypes.NewTimestamp(time.Now().UTC()),
		})
		if err != nil {
			return nil, err
		}
	}

	verified := preverified
	opened, openErr := m.stagingManager.OpenStagingFile(ctx, repository, stagingFile)
	stagingExists := openErr == nil
	if openErr != nil && !errors.Is(openErr, fs.ErrNotExist) {
		return nil, openErr
	}
	if stagingExists {
		if verified == nil {
			verified, err = hashOpenedStaging(opened)
		} else {
			err = opened.Close()
		}
		if err != nil {
			return nil, err
		}
		if verified.FileSize != record.FileSize || !strings.EqualFold(verified.ContentHash, record.FullHash) {
			return nil, m.quarantine(ctx, repository, record, "staging_content_changed", errors.New("staging bytes no longer match their durable identity"))
		}
	}

	const maxCommitTargetAttempts = 16
	for attempt := 0; ; attempt++ {
		finalObservation, finalExists, inspectErr := m.inspectFinal(ctx, repository, target, storage.HashFull)
		if inspectErr != nil {
			return nil, inspectErr
		}
		if finalExists {
			if finalObservation.Size == record.FileSize && finalObservation.ContentHash != nil &&
				strings.EqualFold(*finalObservation.ContentHash, record.FullHash) {
				if stagingExists {
					if err := m.stagingManager.RemoveStagingFile(ctx, repository, stagingFile); err != nil {
						return nil, err
					}
				}
				break
			}
			// Another concurrent upload may claim the resolved inbox path with
			// different bytes before this commit moves on disk. While staging
			// bytes still exist and this commit has not yet been marked on
			// disk, resolve a fresh non-colliding inbox target and retry.
			if !stagingExists || previousStatus == "committed" {
				return nil, m.quarantine(ctx, repository, record, "target_conflict", errors.New("inbox target contains different bytes"))
			}
			nextTarget, resolveErr := m.stagingManager.ResolveInboxPath(ctx, repository, record.OriginalFilename, record.FullHash)
			if resolveErr != nil {
				return nil, resolveErr
			}
			if nextTarget == target {
				return nil, m.quarantine(ctx, repository, record, "target_conflict", errors.New("inbox target contains different bytes"))
			}
			if attempt+1 >= maxCommitTargetAttempts {
				return nil, fmt.Errorf("resolve non-conflicting inbox target for %s: %w", record.OriginalFilename, fs.ErrExist)
			}
			record, err = m.journal.SetTarget(ctx, repo.SetRepositoryStagingCommitTargetParams{
				CommitID: commitID, TargetPath: &nextTarget, UpdatedAt: dbtypes.NewTimestamp(time.Now().UTC()),
			})
			if err != nil {
				return nil, err
			}
			target = nextTarget
			continue
		}

		if !stagingExists {
			return nil, m.quarantine(ctx, repository, record, "source_missing", errors.New("neither staged nor committed source exists"))
		}
		if err := m.checkWriteAdmission(ctx, repository, uint64(record.FileSize)); err != nil {
			return nil, err
		}
		commitErr := m.stagingManager.CommitStagingFile(ctx, repository, stagingFile, target)
		if commitErr == nil {
			break
		}
		// A busy Repository refused the handle before any byte moved; the
		// commit is retried, never quarantined.
		if errors.Is(commitErr, storage.ErrRepositoryBusy) {
			return nil, commitErr
		}
		// A concurrent upload raced to create the same target path between
		// inspectFinal and CommitStagingFile. Re-inspect to deduplicate if the
		// winning bytes match or allocate a fresh inbox filename if they differ.
		if errors.Is(commitErr, fs.ErrExist) {
			if attempt+1 >= maxCommitTargetAttempts {
				return nil, commitErr
			}
			continue
		}
		return nil, m.quarantine(ctx, repository, record, "staging_commit_failed", commitErr)
	}
	if err := m.journal.MarkOnDisk(ctx, repo.MarkRepositoryStagingCommitOnDiskParams{
		CommitID: commitID, TargetPath: &target, UpdatedAt: dbtypes.NewTimestamp(time.Now().UTC()),
	}); err != nil {
		return nil, err
	}
	finalObservation, finalExists, err := m.inspectFinal(ctx, repository, target, storage.HashNone)
	if err != nil || !finalExists || finalObservation.Size != record.FileSize {
		return nil, fmt.Errorf("verify committed source stability: %w", err)
	}
	finalObservation.QuickFingerprint = record.QuickFingerprint
	finalObservation.QuickFingerprintVer = record.QuickFingerprintVersion
	fact := scan.KnownContent{
		RepositoryID: record.RepositoryID, OwnerID: record.OwnerID, RelativePath: target,
		MimeType: record.MimeType, AssetType: string(validation.AssetType),
		FullHash: record.FullHash, Observation: finalObservation,
	}
	if m.activate == nil {
		return nil, errors.New("source activation boundary is not configured")
	}
	result, err := m.activate(ctx, fact)
	if err != nil {
		return nil, fmt.Errorf("activate materialized asset: %w", err)
	}
	completedAt := dbtypes.NewTimestamp(time.Now().UTC())
	completedAtMicros := completedAt.Time.UnixMicro()
	if err := m.journal.Complete(ctx, repo.CompleteRepositoryStagingCommitParams{
		CommitID: commitID, EntryID: uuid.NullUUID{UUID: result.EntryID, Valid: true},
		AssetID: uuid.NullUUID{UUID: result.AssetID, Valid: true}, CompletedAt: &completedAtMicros,
	}); err != nil {
		return nil, err
	}
	asset, err := m.reader.GetAssetByIDAny(ctx, result.AssetID)
	if err != nil {
		return nil, err
	}
	m.audit(repository.Path).Operation("asset.materialize.staging",
		zap.String("repository_id", repository.RepoID.String()),
		zap.String("asset_id", asset.AssetID.String()),
		zap.String("commit_id", commitID.String()),
		zap.String("source_kind", record.SourceKind),
	)
	return &asset, nil
}

func (m *SourceMaterializer) hashStaging(ctx context.Context, repository storage.Repository, stagingFile *storage.StagingFile) (*hash.LayeredHashResult, error) {
	opened, err := m.stagingManager.OpenStagingFile(ctx, repository, stagingFile)
	if err != nil {
		return nil, err
	}
	info, err := opened.Stat()
	if err != nil {
		_ = opened.Close()
		return nil, err
	}
	if err := m.checkWriteAdmission(ctx, repository, uint64(max(info.Size(), 0))); err != nil {
		_ = opened.Close()
		return nil, err
	}
	return hashOpenedStaging(opened)
}

func (m *SourceMaterializer) checkWriteAdmission(ctx context.Context, repository storage.Repository, size uint64) error {
	facts := admission.WriteFacts{}
	if m.capacityGuard != nil {
		decision, capErr := m.capacityGuard.CheckRepositoryWriteCapacity(ctx, repository.RepoID.String(), size)
		facts = admission.WriteFactsFromCapacity(decision)
		if err := admission.CheckUpload(repository, facts); err != nil {
			return err
		}
		return capErr
	}
	return admission.CheckUpload(repository, facts)
}

func hashOpenedStaging(opened *storage.RepositoryFile) (*hash.LayeredHashResult, error) {
	before, err := opened.Stat()
	if err != nil {
		_ = opened.Close()
		return nil, err
	}
	result, hashErr := hash.CalculateLayeredBLAKE3Reader(opened, before.Size())
	after, statErr := opened.Stat()
	closeErr := opened.Close()
	if err := errors.Join(hashErr, statErr, closeErr); err != nil {
		return nil, err
	}
	if before.Size() != after.Size() || !before.ModTime().Equal(after.ModTime()) {
		return nil, storage.ErrRepositoryFileUnstable
	}
	return result, nil
}

func (m *SourceMaterializer) inspectFinal(ctx context.Context, repository storage.Repository, target string, mode storage.HashMode) (storage.FileObservation, bool, error) {
	repositoryPath, err := layout.ParseMedia(target)
	if err != nil {
		return storage.FileObservation{}, false, err
	}
	repositoryFS, err := m.files.OpenContext(ctx, repository)
	if err != nil {
		return storage.FileObservation{}, false, err
	}
	defer repositoryFS.Close()
	if _, err := repositoryFS.StatMedia(repositoryPath); err != nil {
		if errors.Is(err, fs.ErrNotExist) {
			return storage.FileObservation{}, false, nil
		}
		return storage.FileObservation{}, false, err
	}
	observation, err := repositoryFS.InspectMedia(ctx, repositoryPath, mode)
	if err != nil {
		return storage.FileObservation{}, true, err
	}
	if err := repositoryFS.Revalidate(ctx, observation); err != nil {
		return storage.FileObservation{}, true, err
	}
	return observation, true, nil
}

func (m *SourceMaterializer) quarantine(ctx context.Context, repository storage.Repository, record repo.RepositoryStagingCommit, code string, cause error) error {
	stagingPath := record.StagingPath
	handle, handleErr := stagingHandle(record.RepositoryID, record.StagingPath, record.OriginalFilename, record.CreatedAt.Time)
	if handleErr == nil {
		if moveErr := m.stagingManager.MoveStagingToFailed(ctx, repository, handle); moveErr == nil {
			stagingPath = handle.PrivatePath
		} else if !errors.Is(moveErr, fs.ErrNotExist) {
			cause = errors.Join(cause, fmt.Errorf("quarantine staging bytes: %w", moveErr))
		}
	}
	now := dbtypes.NewTimestamp(time.Now().UTC())
	detail := cause.Error()
	updateErr := m.journal.Quarantine(ctx, repo.QuarantineRepositoryStagingCommitParams{
		CommitID: record.CommitID, StagingPath: stagingPath, FailureCode: &code,
		FailureDetail: &detail, UpdatedAt: now,
	})
	if updateErr != nil {
		return errors.Join(cause, updateErr)
	}
	m.logger.Warn("staging commit quarantined", zap.String("commit_id", record.CommitID.String()), zap.String("code", code), zap.Error(cause))
	return newStagingQuarantinedError(record.CommitID, code, detail, cause)
}

func stagingHandle(repositoryID uuid.UUID, privatePath, filename string, createdAt time.Time) (*storage.StagingFile, error) {
	parsed, err := layout.ParseStaged(privatePath)
	if err != nil {
		return nil, err
	}
	sessionID, _ := layout.StagedSession(parsed)
	return &storage.StagingFile{
		ID: sessionID.String(), RepositoryID: repositoryID,
		PrivatePath: parsed.String(), Filename: path.Base(strings.ReplaceAll(filename, "\\", "/")),
		CreatedAt: createdAt,
	}, nil
}

func resolvedOwner(sourceOwner, repositoryDefault *int32) (int32, error) {
	if sourceOwner != nil && *sourceOwner > 0 {
		return *sourceOwner, nil
	}
	if repositoryDefault != nil && *repositoryDefault > 0 {
		return *repositoryDefault, nil
	}
	return 0, errors.New("source has no resolved owner")
}

func (m *SourceMaterializer) resolveRepository(ctx context.Context, repositoryID uuid.UUID) (storage.Repository, error) {
	if repositoryID != uuid.Nil {
		return storage.ReadRepository(ctx, m.reader, repositoryID)
	}
	repository, err := storage.ReadPrimaryRepository(ctx, m.reader)
	if err != nil {
		return storage.Repository{}, fmt.Errorf("no repository available: %w", err)
	}
	return repository, nil
}

func (m *SourceMaterializer) audit(repositoryPath string) logging.RepositoryAuditLogger {
	if m.auditProvider == nil {
		return logging.NoopRepositoryAuditLogger()
	}
	return m.auditProvider.ForPath(repositoryPath)
}

func valueOrEmptyString(value *string) string {
	if value == nil {
		return ""
	}
	return *value
}
