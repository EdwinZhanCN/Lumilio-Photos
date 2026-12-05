package upload

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"io"
	"log"
	"mime/multipart"
	"path"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"server/internal/catalog/catalogtx"
	"server/internal/catalog/dbtypes"
	"server/internal/catalog/repo"
	"server/internal/foundation/memory"
	filevalidator "server/internal/media/file"
	"server/internal/media/hash"
	"server/internal/storage"
	"server/internal/storage/admission"
	"server/internal/storage/storagestate"
	"server/internal/work/pipeline"

	"github.com/google/uuid"
)

// Upload targets a request names that the Service cannot use.
var (
	ErrInvalidRepositoryID = errors.New("invalid repository ID")
	ErrRepositoryNotFound  = errors.New("repository not found")
	ErrNoRepository        = errors.New("no repository available")
)

// ErrInvalidUpload wraps an upload request the client must correct: a
// malformed multipart body, a field that names no upload session, a chunk
// for a session that was never created, or a request with no file.
var ErrInvalidUpload = errors.New("invalid upload")

// RepositoryError is a target Repository an upload cannot use: an invalid
// or unknown ID ([ErrInvalidRepositoryID], [ErrRepositoryNotFound]), no
// primary Repository ([ErrNoRepository]), or a Repository whose upload
// admission refuses the write ([admission.CheckUpload]).
type RepositoryError struct {
	Err error
}

func (e *RepositoryError) Error() string { return e.Err.Error() }

func (e *RepositoryError) Unwrap() error { return e.Err }

// Service accepts uploads into Repository staging. It resolves and admits
// the target Repository, stages and hashes the bytes, and records each
// staged file with its pending ingest receipt in one catalog transaction;
// the ingest itself is background work the catalog scheduler derives from
// that receipt. It owns the live chunked-upload sessions and the bound on
// concurrent upload requests.
type Service struct {
	queries      *repo.Queries
	readQueries  *repo.Queries
	writer       *catalogtx.Writer
	repositories storage.RepositoryManager
	staging      storage.StagingManager
	sessions     *SessionManager
	chunks       *ChunkMerger
	memory       *memory.MemoryMonitor
	limiter      chan struct{}
}

// NewService builds the upload Service. queries resolve Repositories,
// owners, and precheck matches; readQueries read ingest receipts; writer
// records staging commits.
func NewService(
	queries, readQueries *repo.Queries,
	writer *catalogtx.Writer,
	repositories storage.RepositoryManager,
	staging storage.StagingManager,
	files *storage.RepositoryFSFactory,
) *Service {
	return &Service{
		queries:      queries,
		readQueries:  readQueries,
		writer:       writer,
		repositories: repositories,
		staging:      staging,
		sessions:     NewSessionManager(30*time.Minute, queries, files),
		chunks:       NewChunkMerger(staging),
		memory:       memory.NewMemoryMonitor(),
		// 32 concurrent upload requests, enough for HTTP/2 multiplexing of
		// chunked uploads.
		limiter: make(chan struct{}, 32),
	}
}

// Admit waits for a free upload slot; release returns it.
func (s *Service) Admit() (release func()) {
	s.limiter <- struct{}{}
	return func() { <-s.limiter }
}

// Sessions are the live chunked-upload sessions.
func (s *Service) Sessions() *SessionManager { return s.sessions }

// ChunkConfig is the chunk size and concurrency the client should use,
// sized from the system's memory.
func (s *Service) ChunkConfig() memory.ChunkConfig {
	config, err := s.memory.GetOptimalChunkConfig()
	if err != nil {
		return memory.ChunkConfig{
			ChunkSize:           5 * 1024 * 1024,
			MaxConcurrent:       3,
			MemoryBuffer:        100 * 1024 * 1024,
			UpdateInterval:      30,
			MergeConcurrency:    2,
			MaxInFlightRequests: 3,
		}
	}
	return *config
}

// ResolveRepository resolves an explicit Repository UUID, or the primary
// Repository when repositoryID is empty, and checks it admits uploads. Every
// failure is a [*RepositoryError].
func (s *Service) ResolveRepository(ctx context.Context, repositoryID string) (storage.Repository, error) {
	if strings.TrimSpace(repositoryID) == "" {
		repository, err := storage.ReadPrimaryRepository(ctx, s.queries)
		if err != nil {
			return storage.Repository{}, &RepositoryError{Err: ErrNoRepository}
		}
		if err := admission.CheckUpload(repository, admission.WriteFacts{}); err != nil {
			return storage.Repository{}, &RepositoryError{Err: err}
		}
		return repository, nil
	}

	repoUUID, err := uuid.Parse(repositoryID)
	if err != nil {
		return storage.Repository{}, &RepositoryError{Err: ErrInvalidRepositoryID}
	}
	repository, err := storage.ReadRepository(ctx, s.queries, repoUUID)
	if err != nil {
		return storage.Repository{}, &RepositoryError{Err: ErrRepositoryNotFound}
	}
	if err := admission.CheckUpload(repository, admission.WriteFacts{}); err != nil {
		return storage.Repository{}, &RepositoryError{Err: err}
	}
	return repository, nil
}

// CheckWriteCapacity checks repository can take size more bytes. A refusal
// of the upload admission is a [*RepositoryError]; a capacity failure
// ([storage.ErrRepositoryReadOnly], [storage.ErrInsufficientSpace], or an
// unreadable volume) is returned as is.
func (s *Service) CheckWriteCapacity(ctx context.Context, repository storage.Repository, size uint64) error {
	decision, err := s.repositories.CheckRepositoryWriteCapacity(ctx, repository.RepoID.String(), size)
	if admErr := admission.CheckUpload(repository, admission.WriteFactsFromCapacity(decision)); admErr != nil {
		return &RepositoryError{Err: admErr}
	}
	return err
}

// Staged is a file staged in a Repository with its authoritative hashes.
type Staged struct {
	File   *storage.StagingFile
	Hashes *hash.LayeredHashResult
}

// Stage copies src into a new staging file of repository and hashes the
// staged bytes. A file that fails after it was created is quarantined.
func (s *Service) Stage(ctx context.Context, repository storage.Repository, filename string, src io.Reader) (Staged, error) {
	stagingFile, stagingWriter, err := s.staging.CreateStagingFile(ctx, repository, filename)
	if err != nil {
		log.Printf("Failed to create staging file: %v", err)
		return Staged{}, err
	}
	if _, err := io.Copy(stagingWriter, src); err != nil {
		_ = stagingWriter.Close()
		log.Printf("Failed to copy file to staging: %v", err)
		s.Quarantine(ctx, repository, stagingFile, "copy upload data to staging")
		return Staged{}, err
	}
	if err := stagingWriter.Sync(); err != nil {
		_ = stagingWriter.Close()
		s.Quarantine(ctx, repository, stagingFile, "sync upload staging file")
		return Staged{}, err
	}
	stagingInfo, err := stagingWriter.Stat()
	if err != nil {
		_ = stagingWriter.Close()
		s.Quarantine(ctx, repository, stagingFile, "stat upload staging file")
		return Staged{}, err
	}
	hashResult, err := hash.CalculateLayeredBLAKE3Reader(stagingWriter, stagingInfo.Size())
	closeErr := stagingWriter.Close()
	if err = errors.Join(err, closeErr); err != nil {
		log.Printf("Failed to calculate authoritative hash: %v", err)
		s.Quarantine(ctx, repository, stagingFile, "calculate upload hash")
		return Staged{}, err
	}
	return Staged{File: stagingFile, Hashes: hashResult}, nil
}

// Quarantine moves a staged file to the Repository's failed staging area,
// also after the client went away.
func (s *Service) Quarantine(ctx context.Context, repository storage.Repository, stagingFile *storage.StagingFile, reason string) {
	if stagingFile == nil || strings.TrimSpace(stagingFile.PrivatePath) == "" {
		return
	}
	cleanup, cancel := catalogtx.CleanupContext(ctx)
	defer cancel()
	if err := s.staging.MoveStagingToFailed(cleanup, repository, stagingFile); err != nil {
		log.Printf("Failed to quarantine upload file %s (%s): %v", stagingFile.PrivatePath, reason, err)
	}
}

// EnqueueStagingCommit makes the recoverable staging journal and its ID-only
// River delivery visible atomically, and returns the ingest receipt. A failed
// transaction leaves ownership with the caller, which may safely quarantine
// the unclaimed file.
func (s *Service) EnqueueStagingCommit(
	ctx context.Context,
	repository storage.Repository,
	ownerID int32,
	stagingFile *storage.StagingFile,
	originalFilename string,
	mimeType string,
	hashes *hash.LayeredHashResult,
) (uuid.UUID, error) {
	if hashes == nil || stagingFile == nil || ownerID <= 0 {
		return uuid.Nil, errors.New("staging commit identity is incomplete")
	}
	tx, err := s.writer.BeginTx(ctx, catalogtx.OperationAssetStagingCommit, nil)
	if err != nil {
		return uuid.Nil, err
	}
	defer tx.Rollback()
	commitID := uuid.New()
	now := dbtypes.NewTimestamp(time.Now().UTC())
	queries := s.queries.WithTx(tx.Raw())
	if _, err := queries.CreateRepositoryStagingCommit(ctx, repo.CreateRepositoryStagingCommitParams{
		CommitID: commitID, RepositoryID: repository.RepoID, OwnerID: ownerID,
		SourceKind: "upload", StagingPath: stagingFile.PrivatePath,
		OriginalFilename: originalFilename, MimeType: mimeType,
		FullHash: strings.ToLower(hashes.ContentHash), FileSize: hashes.FileSize,
		QuickFingerprint:        hashes.QuickFingerprint,
		QuickFingerprintVersion: hashes.QuickFingerprintVersion, CreatedAt: now,
	}); err != nil {
		return uuid.Nil, err
	}
	receiptID := uuid.New()
	if err := pipeline.RequestIngestTx(ctx, tx.Raw(), commitID, receiptID); err != nil {
		return uuid.Nil, err
	}
	if err := tx.Commit(); err != nil {
		return uuid.Nil, err
	}
	return receiptID, nil
}

// resolveOwnerID reads a session's owner: a numeric user ID, else a
// username.
func (s *Service) resolveOwnerID(ctx context.Context, raw string) (int32, error) {
	if parsed, err := strconv.ParseInt(strings.TrimSpace(raw), 10, 32); err == nil && parsed > 0 {
		return int32(parsed), nil
	}
	user, err := s.queries.GetUserByUsername(ctx, strings.TrimSpace(raw))
	if err != nil {
		return 0, fmt.Errorf("resolve upload owner: %w", err)
	}
	return user.UserID, nil
}

// PrecheckFile is a client-computed fingerprint of one candidate file: the
// full BLAKE3 hash, or for a large file the quick fingerprint of the
// version named.
type PrecheckFile struct {
	Hash               string
	Size               int64
	IsQuick            bool
	FingerprintVersion *string
}

// PrecheckMatch is an existing Asset whose content may match a candidate.
type PrecheckMatch struct {
	AssetID  string
	Filename string
}

// Precheck reports, for each candidate file in order, an existing Asset in
// the Repository whose content may match it, or nil. A match is only a
// hint: the server verifies the full file after transport. A quick
// fingerprint of an unknown version never matches.
func (s *Service) Precheck(ctx context.Context, repositoryID uuid.UUID, files []PrecheckFile) ([]*PrecheckMatch, error) {
	contentHashes := make([]string, 0, len(files))
	quickFingerprints := make([]string, 0, len(files))
	for _, file := range files {
		if file.IsQuick {
			if !currentQuickVersion(file) {
				continue
			}
			quickFingerprints = append(quickFingerprints, file.Hash)
		} else {
			contentHashes = append(contentHashes, file.Hash)
		}
	}

	contentRows, err := s.queries.ListAssetFullHashPrecheckMatches(ctx, repo.ListAssetFullHashPrecheckMatchesParams{
		FullHashes:   precheckJSONHashes(contentHashes),
		RepositoryID: repositoryID,
	})
	if err != nil {
		return nil, err
	}

	// Keyed by hash and size together: a quick hash only covers the first and
	// last 1 MiB, so size is part of the identity matched on.
	type fingerprint struct {
		hash string
		size int64
	}
	existing := make(map[fingerprint]PrecheckMatch, len(contentRows))
	for _, row := range contentRows {
		key := fingerprint{hash: row.FullHash, size: row.FileSize}
		if _, seen := existing[key]; seen {
			continue
		}
		existing[key] = PrecheckMatch{AssetID: row.AssetID.String(), Filename: row.OriginalFilename}
	}
	quickRows, err := s.queries.ListAssetQuickFingerprintPrecheckMatches(ctx, repo.ListAssetQuickFingerprintPrecheckMatchesParams{
		QuickFingerprints: precheckJSONHashes(quickFingerprints),
		RepositoryID:      repositoryID,
	})
	if err != nil {
		return nil, err
	}
	quickCandidates := make(map[fingerprint]PrecheckMatch, len(quickRows))
	for _, row := range quickRows {
		if row.QuickFingerprint == nil {
			continue
		}
		key := fingerprint{hash: *row.QuickFingerprint, size: row.FileSize}
		quickCandidates[key] = PrecheckMatch{AssetID: row.AssetID.String(), Filename: row.OriginalFilename}
	}

	matches := make([]*PrecheckMatch, len(files))
	for index, file := range files {
		key := fingerprint{hash: file.Hash, size: file.Size}
		var match PrecheckMatch
		var ok bool
		if file.IsQuick {
			if !currentQuickVersion(file) {
				continue
			}
			match, ok = quickCandidates[key]
		} else {
			match, ok = existing[key]
		}
		if ok {
			matches[index] = &match
		}
	}
	return matches, nil
}

func currentQuickVersion(file PrecheckFile) bool {
	return file.FingerprintVersion != nil && *file.FingerprintVersion == hash.QuickFingerprintVersion
}

// Precheck collections are required membership sets, not optional filters.
func precheckJSONHashes(values []string) string {
	encoded := dbtypes.StringsJSONParam(values)
	if encoded == nil {
		return "[]"
	}
	return *encoded
}

// OperationStatus is the state of one accepted upload as its client sees
// it: the catalog state of its ingest receipt, except that a completed
// receipt reads as pending until the uploaded Asset is on the browse wall.
// The receipt completes once ingest has made the Asset, but the wall lists
// a media item only after its primary asset's first metadata read (decision
// 2026-12-01-assets-arrive-once-read), a separate analyze job; a client told
// "completed" must find its file when it lists the library.
type OperationStatus struct {
	ReceiptID string
	Filename  string
	Status    string
	// Failed is set when the receipt ended with a terminal error.
	Failed bool
}

// Terminal reports whether the ingest finished, successfully or not.
func (o OperationStatus) Terminal() bool { return o.Status == "completed" || o.Status == "failed" }

// OperationStatuses reads the ingest receipts of ids that belong to ownerID,
// in order; a receipt that is unknown or another owner's is left out.
func (s *Service) OperationStatuses(ctx context.Context, ids []uuid.UUID, ownerID int32) ([]OperationStatus, error) {
	statuses := make([]OperationStatus, 0, len(ids))
	for _, id := range ids {
		row, err := s.readQueries.GetOwnedIngestReceipt(ctx, repo.GetOwnedIngestReceiptParams{ReceiptID: id.String(), OwnerID: ownerID})
		if errors.Is(err, sql.ErrNoRows) {
			continue
		}
		if err != nil {
			return nil, err
		}
		status := row.State
		if status == "completed" && row.Listed == 0 {
			status = "pending"
		}
		statuses = append(statuses, OperationStatus{
			ReceiptID: row.ReceiptID,
			Filename:  row.OriginalFilename,
			Status:    status,
			Failed:    row.TerminalError != nil,
		})
	}
	return statuses, nil
}

// CreateSession creates or resumes the durable chunked-upload session
// sessionID of userID in repository.
func (s *Service) CreateSession(ctx context.Context, repository storage.Repository, userID, sessionID, filename string, totalSize int64, totalChunks int, contentType, fingerprint string) *UploadSession {
	session := s.sessions.CreateSession(ctx, sessionID, filepath.Base(filename), totalSize, totalChunks, contentType, repository.RepoID.String(), userID)
	if fingerprint != "" {
		s.sessions.SetSessionFingerprint(ctx, session.SessionID, fingerprint)
	}
	s.chunks.AddChunks(session.SessionID, SessionChunks(session))
	return session
}

// BatchResult is the outcome of one upload session in a batch request.
type BatchResult struct {
	Success     bool
	SessionID   string
	Filename    string
	ContentHash string
	ReceiptID   *string
	Status      *string
	Size        *int64
	Message     *string
	// Failed is set when the file was not accepted; Retryable tells whether
	// sending it again may succeed.
	Failed    bool
	Retryable bool
}

// BatchRequest is one multipart batch upload request.
type BatchRequest struct {
	// RepositoryID is the target named by the query; a repository_id form
	// field read before the files replaces it.
	RepositoryID string
	// UserID owns the upload sessions: the caller's ID, or "anonymous".
	UserID string
	// Fingerprint is the client's content hash of the file, if it sent one.
	Fingerprint string
	Parts       *multipart.Reader
}

// Batch streams every file part of request into its upload session's
// staging directory, then finishes each session whose file is complete: a
// single file, or a chunked file with every chunk received, is hashed,
// validated, and recorded with its ingest receipt. A part the request cannot
// be read past fails the whole request: [ErrInvalidUpload] for one the
// client must correct, a [*RepositoryError] for an unusable target, any
// other error for a staging failure. A session that cannot be finished is a
// failed [BatchResult], not an error.
func (s *Service) Batch(ctx context.Context, request BatchRequest) ([]BatchResult, error) {
	repositoryID := request.RepositoryID
	var repository storage.Repository
	repositoryResolved := false

	type sessionState struct {
		info        *FileFieldInfo
		filename    string
		contentType string
	}

	sessions := make(map[string]*sessionState)
	buf := make([]byte, 1<<20) // the 1 MiB segment each part streams through

	for {
		part, perr := request.Parts.NextPart()
		if perr == io.EOF {
			break
		}
		if perr != nil {
			return nil, fmt.Errorf("%w: %w", ErrInvalidUpload, perr)
		}
		if part.FileName() == "" {
			if part.FormName() == "repository_id" {
				data, _ := io.ReadAll(part)
				repositoryID = strings.TrimSpace(string(data))
				repositoryResolved = false
			}
			part.Close()
			continue
		}

		fileInfo, err := ParseFileField(part.FormName())
		if err != nil {
			part.Close()
			return nil, fmt.Errorf("%w: %w", ErrInvalidUpload, err)
		}

		filename := part.FileName()
		contentType := part.Header.Get("Content-Type")

		if sessions[fileInfo.SessionID] == nil {
			sessions[fileInfo.SessionID] = &sessionState{info: fileInfo, filename: filename, contentType: contentType}
		}

		if !repositoryResolved {
			resolved, err := s.ResolveRepository(ctx, repositoryID)
			if err != nil {
				return nil, err
			}
			repository = resolved
			repositoryResolved = true
		}

		if _, exists := s.sessions.GetSession(fileInfo.SessionID); !exists {
			if fileInfo.Type == "chunk" {
				part.Close()
				return nil, fmt.Errorf("%w: upload session must be created first", ErrInvalidUpload)
			}
			s.sessions.CreateSession(ctx, fileInfo.SessionID, filename, 0, fileInfo.TotalChunks, contentType, repository.RepoID.String(), request.UserID)
		}
		session, _ := s.sessions.GetSession(fileInfo.SessionID)
		if session.UserID != request.UserID || session.RepositoryID != repository.RepoID.String() || session.TotalChunks != fileInfo.TotalChunks || session.Filename != path.Base(strings.ReplaceAll(filename, `\`, "/")) {
			part.Close()
			return nil, fmt.Errorf("%w: upload session metadata mismatch", ErrInvalidUpload)
		}
		alreadyReceived := false
		for _, index := range session.ReceivedChunks {
			if index == fileInfo.ChunkIndex {
				alreadyReceived = true
				break
			}
		}
		if alreadyReceived {
			_, _ = io.Copy(io.Discard, part)
			part.Close()
			continue
		}

		if request.Fingerprint != "" {
			s.sessions.SetSessionFingerprint(ctx, fileInfo.SessionID, request.Fingerprint)
		}

		s.sessions.UpdateSessionStatus(ctx, fileInfo.SessionID, "uploading")

		written, err := StagePart(ctx, s.staging, repository, fileInfo, filename, part, buf)
		part.Close()
		if err != nil {
			return nil, err
		}

		if !s.sessions.UpdateSessionChunk(ctx, fileInfo.SessionID, fileInfo.ChunkIndex, written) {
			return nil, errors.New("failed to persist upload session")
		}
	}

	if len(sessions) == 0 {
		return nil, fmt.Errorf("%w: no files provided", ErrInvalidUpload)
	}

	var results []BatchResult
	for sessionID, state := range sessions {
		session, ok := s.sessions.GetSession(sessionID)
		if !ok {
			continue
		}
		allChunks := SessionChunks(session)
		if state.info.Type == "single" {
			if len(allChunks) != 1 {
				continue
			}
			staged, err := storage.SessionFilePath(state.info.Session, state.filename)
			if err != nil {
				continue
			}
			result, err := s.completeUpload(ctx, state.filename, session, repository, &storage.StagingFile{
				ID: sessionID, RepositoryID: repository.RepoID, PrivatePath: staged.String(), Filename: state.filename,
			})
			s.sessions.EndSession(ctx, sessionID)
			if err != nil {
				results = append(results, failedResult(sessionID, state.filename, errors.Is(err, storage.ErrRepositoryBusy)))
				continue
			}
			result.SessionID = sessionID
			results = append(results, *result)
			continue
		}

		s.chunks.AddChunks(sessionID, allChunks)

		if !s.sessions.IsSessionComplete(sessionID) {
			progress, _ := s.sessions.GetSessionProgress(sessionID)
			status := "uploading"
			message := fmt.Sprintf("Upload in progress: %.1f%% complete", progress*100)
			results = append(results, BatchResult{
				Success:   true,
				SessionID: sessionID,
				Filename:  state.filename,
				Status:    &status,
				Message:   &message,
			})
			continue
		}

		s.sessions.UpdateSessionStatus(ctx, sessionID, "merging")
		mergeResult, err := s.chunks.MergeChunks(ctx, repository, sessionID, state.info.TotalChunks, state.filename)
		if err != nil {
			retryable := s.sessions.SettleFailedMerge(ctx, s.staging, s.chunks, repository, sessionID, state.info.Session, err)
			results = append(results, failedResult(sessionID, state.filename, retryable))
			continue
		}

		result, err := s.completeUpload(ctx, state.filename, session, repository, mergeResult.StagingFile)
		s.chunks.CleanupChunks(ctx, repository, sessionID)
		s.sessions.EndSession(ctx, sessionID)
		if err != nil {
			cleanup, cancel := catalogtx.CleanupContext(ctx)
			_ = s.staging.RemoveStagingFile(cleanup, repository, mergeResult.StagingFile)
			cancel()
			results = append(results, failedResult(sessionID, state.filename, errors.Is(err, storage.ErrRepositoryBusy)))
			continue
		}

		result.SessionID = sessionID
		results = append(results, *result)
	}

	go s.cleanupExpiredSessions(ctx)
	return results, nil
}

func failedResult(sessionID, filename string, retryable bool) BatchResult {
	return BatchResult{SessionID: sessionID, Filename: filename, Failed: true, Retryable: retryable}
}

// completeUpload finishes a complete upload (a single file or merged
// chunks): it hashes the staged bytes, validates the media type, and
// records the staging commit with its ingest receipt.
func (s *Service) completeUpload(ctx context.Context, filename string, session *UploadSession, repository storage.Repository, stagingFile *storage.StagingFile) (*BatchResult, error) {
	if stagingFile == nil {
		return nil, errors.New("completed upload has no staging file")
	}
	opened, err := s.staging.OpenStagingFile(ctx, repository, stagingFile)
	if err != nil {
		return nil, err
	}
	info, err := opened.Stat()
	if err != nil {
		_ = opened.Close()
		return nil, err
	}
	hashResult, err := hash.CalculateLayeredBLAKE3Reader(opened, info.Size())
	err = errors.Join(err, opened.Close())
	if err != nil {
		s.Quarantine(ctx, repository, stagingFile, "calculate completed upload hash")
		return nil, fmt.Errorf("failed to calculate file hash: %w", err)
	}

	validationResult := filevalidator.ValidateFile(filename, session.ContentType)
	if !validationResult.Valid {
		s.Quarantine(ctx, repository, stagingFile, "validate completed upload")
		return nil, fmt.Errorf("unsupported file type: %s", validationResult.ErrorReason)
	}

	ownerID, err := s.resolveOwnerID(ctx, session.UserID)
	if err != nil {
		s.Quarantine(ctx, repository, stagingFile, "resolve completed upload owner")
		return nil, err
	}
	receiptID, err := s.EnqueueStagingCommit(ctx, repository, ownerID, stagingFile, session.Filename, validationResult.MimeType, hashResult)
	if err != nil {
		s.Quarantine(ctx, repository, stagingFile, "enqueue ingest task")
		return nil, fmt.Errorf("failed to enqueue task: %w", err)
	}

	receipt := receiptID.String()
	status := "processing"
	size := hashResult.FileSize
	message := fmt.Sprintf("File uploaded with verified content hash and queued for processing in repository '%s'", repository.Name)
	return &BatchResult{
		Success:     true,
		SessionID:   session.SessionID,
		Filename:    filename,
		ContentHash: hashResult.ContentHash,
		ReceiptID:   &receipt,
		Status:      &status,
		Size:        &size,
		Message:     &message,
	}, nil
}

// cleanupExpiredSessions ends the upload sessions idle past their timeout.
func (s *Service) cleanupExpiredSessions(ctx context.Context) {
	if expiredCount := s.sessions.CleanupExpiredSessions(ctx); expiredCount > 0 {
		log.Printf("Cleaned up %d expired upload sessions", expiredCount)
	}
}

// StartCleanupTasks ends expired sessions and sweeps orphaned staging now,
// then every 5 and 30 minutes until ctx is done.
func (s *Service) StartCleanupTasks(ctx context.Context) {
	s.cleanupExpiredSessions(ctx)
	s.cleanupOrphanedChunks(ctx)

	go func() {
		sessionTicker := time.NewTicker(5 * time.Minute)
		defer sessionTicker.Stop()
		orphanedChunkTicker := time.NewTicker(30 * time.Minute)
		defer orphanedChunkTicker.Stop()

		for {
			select {
			case <-ctx.Done():
				return
			case <-sessionTicker.C:
				s.cleanupExpiredSessions(ctx)
			case <-orphanedChunkTicker.C:
				s.cleanupOrphanedChunks(ctx)
			}
		}
	}()
}

// cleanupOrphanedChunks removes upload sessions that nothing will finish
// from every reachable Repository.
func (s *Service) cleanupOrphanedChunks(ctx context.Context) {
	repositories, err := s.repositories.ListRepositories()
	if err != nil {
		log.Printf("Failed to list repositories for upload session cleanup: %v", err)
		return
	}
	for _, repository := range repositories {
		// An offline repository has no reachable work directory.
		if repository.Reachability != storagestate.RepositoryReachabilityActive {
			continue
		}
		if err := s.sessions.SweepStaging(ctx, s.staging, *repository, time.Hour); err != nil {
			log.Printf("Failed to clean upload sessions for repository %s: %v", repository.Name, err)
		}
	}
}
