package upload

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"log"
	"path"
	"sort"
	"strings"
	"sync"
	"time"

	"server/internal/catalog/repo"
	"server/internal/storage"
	"server/internal/storage/layout"

	"github.com/google/uuid"
)

type UploadSession struct {
	SessionID         string        `json:"session_id"`
	Filename          string        `json:"filename"`
	TotalSize         int64         `json:"total_size"`
	TotalChunks       int           `json:"total_chunks"`
	ReceivedChunks    []int         `json:"received_chunks"`
	ContentType       string        `json:"content_type"`
	ClientFingerprint string        `json:"client_fingerprint"`
	RepositoryID      string        `json:"repository_id"`
	UserID            string        `json:"user_id"`
	Status            string        `json:"status"`
	CreatedAt         time.Time     `json:"created_at"`
	LastActivity      time.Time     `json:"last_activity"`
	BytesReceived     int64         `json:"bytes_received"`
	Error             string        `json:"error,omitempty"`
	ReceiptID         *string       `json:"receipt_id,omitempty"`
	ChunkSizes        map[int]int64 `json:"chunk_sizes,omitempty"`
}

// The session's manifest and chunks live in its upload session directory,
// work/uploads/<session_id>/; layout derives every name, so the manifest
// stores no path.

// SessionManager keeps the live upload sessions. mu guards only the session
// maps: a mutation changes the session in memory under it, then persists a
// snapshot of the session after releasing it, so no Repository handle is
// opened while mu is held.
type SessionManager struct {
	sessions map[string]*UploadSession
	writers  map[string]*manifestWriter
	mu       sync.RWMutex
	timeout  time.Duration
	queries  *repo.Queries
	files    *storage.RepositoryFSFactory
}

// manifestWriter orders one session's manifest writes. Each snapshot takes
// the next revision under the manager's mu; the writer writes a snapshot
// only when it is newer than the last one written, and nothing once the
// session ended, so a late write never resurrects or rolls back a manifest.
// Its mutex is held across one manifest write, never across a wait.
type manifestWriter struct {
	mu       sync.Mutex
	revision uint64 // guarded by SessionManager.mu
	written  uint64
	ended    bool
}

func NewSessionManager(timeout time.Duration, queries *repo.Queries, files *storage.RepositoryFSFactory) *SessionManager {
	return &SessionManager{sessions: make(map[string]*UploadSession), writers: make(map[string]*manifestWriter), timeout: timeout, queries: queries, files: files}
}

// snapshotLocked takes the session's next manifest revision; mu is held.
func (sm *SessionManager) snapshotLocked(session *UploadSession) (*manifestWriter, uint64, *UploadSession) {
	writer, ok := sm.writers[session.SessionID]
	if !ok {
		writer = &manifestWriter{}
		sm.writers[session.SessionID] = writer
	}
	writer.revision++
	return writer, writer.revision, cloneSession(session)
}

// write persists a snapshot unless a newer one was written or the session
// ended. It runs with mu released.
func (sm *SessionManager) write(ctx context.Context, writer *manifestWriter, revision uint64, snapshot *UploadSession) error {
	writer.mu.Lock()
	defer writer.mu.Unlock()
	if writer.ended || revision <= writer.written {
		return nil
	}
	if err := sm.persistSession(ctx, snapshot); err != nil {
		return err
	}
	writer.written = revision
	return nil
}

// end detaches a session's writer; mu is held. The caller removes the files
// through finish once mu is released.
func (sm *SessionManager) endLocked(sessionID string) *manifestWriter {
	writer, ok := sm.writers[sessionID]
	if !ok {
		writer = &manifestWriter{}
	}
	delete(sm.writers, sessionID)
	delete(sm.sessions, sessionID)
	return writer
}

// finish removes an ended session's files after every write it ordered.
func (writer *manifestWriter) finish(remove func() error) {
	writer.mu.Lock()
	defer writer.mu.Unlock()
	writer.ended = true
	_ = remove()
}

func (sm *SessionManager) CreateSession(ctx context.Context, sessionID, filename string, totalSize int64, totalChunks int, contentType, repositoryID, userID string) *UploadSession {
	if sessionID == "" {
		sessionID = uuid.NewString()
	}
	restored, err := sm.loadSession(ctx, repositoryID, sessionID)
	sm.mu.Lock()
	if err == nil && restored != nil &&
		restored.Filename == portableFilename(filename) && restored.TotalSize == totalSize &&
		restored.TotalChunks == totalChunks && restored.UserID == userID {
		sm.sessions[sessionID] = restored
		sm.mu.Unlock()
		return cloneSession(restored)
	}
	now := time.Now().UTC()
	session := &UploadSession{
		SessionID: sessionID, Filename: portableFilename(filename), TotalSize: totalSize, TotalChunks: totalChunks,
		ReceivedChunks: []int{}, ContentType: contentType, RepositoryID: repositoryID, UserID: userID,
		Status: "pending", CreatedAt: now, LastActivity: now,
		ChunkSizes: make(map[int]int64),
	}
	sm.sessions[sessionID] = session
	writer, revision, snapshot := sm.snapshotLocked(session)
	sm.mu.Unlock()
	_ = sm.write(ctx, writer, revision, snapshot)
	return cloneSession(snapshot)
}

func (sm *SessionManager) GetSession(sessionID string) (*UploadSession, bool) {
	sm.mu.RLock()
	defer sm.mu.RUnlock()
	session, ok := sm.sessions[sessionID]
	return cloneSession(session), ok
}

func (sm *SessionManager) UpdateSessionChunk(ctx context.Context, sessionID string, chunkIndex int, chunkSize int64) bool {
	return sm.mutate(ctx, sessionID, func(session *UploadSession) {
		for _, received := range session.ReceivedChunks {
			if received == chunkIndex {
				return
			}
		}
		session.ReceivedChunks = append(session.ReceivedChunks, chunkIndex)
		sort.Ints(session.ReceivedChunks)
		session.BytesReceived += chunkSize
		session.ChunkSizes[chunkIndex] = chunkSize
		if session.Status == "pending" {
			session.Status = "uploading"
		}
	})
}

func (sm *SessionManager) mutate(ctx context.Context, sessionID string, apply func(*UploadSession)) bool {
	sm.mu.Lock()
	session, ok := sm.sessions[sessionID]
	if !ok {
		sm.mu.Unlock()
		return false
	}
	apply(session)
	session.LastActivity = time.Now().UTC()
	writer, revision, snapshot := sm.snapshotLocked(session)
	sm.mu.Unlock()
	return sm.write(ctx, writer, revision, snapshot) == nil
}

func (sm *SessionManager) UpdateSessionStatus(ctx context.Context, sessionID, status string) bool {
	return sm.mutate(ctx, sessionID, func(session *UploadSession) { session.Status = status })
}

func (sm *SessionManager) SetSessionFingerprint(ctx context.Context, sessionID, fingerprint string) bool {
	return sm.mutate(ctx, sessionID, func(session *UploadSession) { session.ClientFingerprint = fingerprint })
}

func (sm *SessionManager) SetSessionError(ctx context.Context, sessionID, message string) bool {
	return sm.mutate(ctx, sessionID, func(session *UploadSession) { session.Error, session.Status = message, "failed" })
}

func (sm *SessionManager) SetSessionReceiptID(ctx context.Context, sessionID, receiptID string) bool {
	return sm.mutate(ctx, sessionID, func(session *UploadSession) { session.ReceiptID = &receiptID })
}

// EndSession ends a session that completed or failed: it forgets the
// session and removes its manifest, and its directory once nothing else is
// in it. A staged file still awaiting commit keeps the directory until the
// commit moves it out; a failed session was already moved to quarantine.
func (sm *SessionManager) EndSession(ctx context.Context, sessionID string) bool {
	sm.mu.Lock()
	session, ok := sm.sessions[sessionID]
	if !ok {
		sm.mu.Unlock()
		return false
	}
	writer := sm.endLocked(sessionID)
	sm.mu.Unlock()
	writer.finish(func() error { return sm.removeManifest(ctx, session.RepositoryID, sessionID) })
	return true
}

// SettleFailedMerge decides what a session whose merge failed becomes, and
// reports whether the client may retry it. A Repository under a maintenance
// barrier refused the merge before it read a chunk, so the session stays as
// it is for the retry. A session that cannot be assembled moves whole to
// quarantine and ends.
func (sm *SessionManager) SettleFailedMerge(ctx context.Context, staging storage.StagingManager, merger *ChunkMerger, repository storage.Repository, sessionID string, session uuid.UUID, cause error) bool {
	if errors.Is(cause, storage.ErrRepositoryBusy) {
		sm.UpdateSessionStatus(ctx, sessionID, "uploading")
		return true
	}
	if quarantineErr := staging.QuarantineSession(ctx, repository, session); quarantineErr != nil {
		log.Printf("Failed to quarantine upload session %s: %v", sessionID, quarantineErr)
	}
	merger.ClearSession(sessionID)
	sm.EndSession(ctx, sessionID)
	return false
}

func (sm *SessionManager) GetAllSessions() []*UploadSession {
	sm.mu.RLock()
	defer sm.mu.RUnlock()
	result := make([]*UploadSession, 0, len(sm.sessions))
	for _, session := range sm.sessions {
		result = append(result, cloneSession(session))
	}
	return result
}

func (sm *SessionManager) GetSessionsByUser(userID string) []*UploadSession {
	all := sm.GetAllSessions()
	result := all[:0]
	for _, session := range all {
		if session.UserID == userID {
			result = append(result, session)
		}
	}
	return result
}

func (sm *SessionManager) CleanupExpiredSessions(ctx context.Context) int {
	type expired struct {
		id, repositoryID string
		writer           *manifestWriter
	}
	sm.mu.Lock()
	now := time.Now().UTC()
	var ended []expired
	for id, session := range sm.sessions {
		if now.Sub(session.LastActivity) > sm.timeout {
			ended = append(ended, expired{id: id, repositoryID: session.RepositoryID, writer: sm.endLocked(id)})
		}
	}
	sm.mu.Unlock()
	for _, session := range ended {
		session.writer.finish(func() error { return sm.removeSessionDirectory(ctx, session.repositoryID, session.id) })
	}
	return len(ended)
}

// SweepStaging removes the repository's upload sessions idle for longer
// than maxAge that nothing will finish: no live session owns them and no
// pending staging commit still needs their file.
func (sm *SessionManager) SweepStaging(ctx context.Context, staging storage.StagingManager, repository storage.Repository, maxAge time.Duration) error {
	if sm.queries == nil {
		return errors.New("upload session persistence unavailable")
	}
	keep := map[uuid.UUID]bool{}
	for _, session := range sm.GetAllSessions() {
		if id, err := uuid.Parse(session.SessionID); err == nil {
			keep[id] = true
		}
	}
	pending, err := sm.queries.ListPendingRepositoryStagingPaths(ctx, repository.RepoID)
	if err != nil {
		return fmt.Errorf("list pending staging commits: %w", err)
	}
	for _, stored := range pending {
		if staged, err := layout.ParseStaged(stored); err == nil {
			if id, ok := layout.StagedSession(staged); ok {
				keep[id] = true
			}
		}
	}
	return staging.CleanupStaging(ctx, repository, maxAge, func(id uuid.UUID) bool { return keep[id] })
}

func (sm *SessionManager) GetSessionProgress(sessionID string) (float64, bool) {
	session, ok := sm.GetSession(sessionID)
	if !ok || session.TotalChunks == 0 {
		return 0, ok
	}
	return float64(len(session.ReceivedChunks)) / float64(session.TotalChunks), true
}

func (sm *SessionManager) IsSessionComplete(sessionID string) bool {
	session, ok := sm.GetSession(sessionID)
	return ok && len(session.ReceivedChunks) == session.TotalChunks
}

func (sm *SessionManager) GetActiveSessionCount() int {
	count := 0
	for _, session := range sm.GetAllSessions() {
		if session.Status != "completed" && session.Status != "failed" {
			count++
		}
	}
	return count
}

func cloneSession(session *UploadSession) *UploadSession {
	if session == nil {
		return nil
	}
	clone := *session
	clone.ReceivedChunks = append([]int(nil), session.ReceivedChunks...)
	clone.ChunkSizes = make(map[int]int64, len(session.ChunkSizes))
	for index, value := range session.ChunkSizes {
		clone.ChunkSizes[index] = value
	}
	return &clone
}

func portableFilename(filename string) string {
	return path.Base(strings.ReplaceAll(filename, "\\", "/"))
}

func sessionManifestPath(sessionID string) (layout.Path, error) {
	id, err := uuid.Parse(sessionID)
	if err != nil {
		return layout.Path{}, err
	}
	return layout.UploadManifest(id)
}

// SessionChunks lists the chunks a session received.
func SessionChunks(session *UploadSession) []ChunkInfo {
	chunks := make([]ChunkInfo, 0, len(session.ReceivedChunks))
	for _, index := range session.ReceivedChunks {
		chunks = append(chunks, ChunkInfo{SessionID: session.SessionID, ChunkIndex: index, Size: session.ChunkSizes[index]})
	}
	return chunks
}

func (sm *SessionManager) openRepository(ctx context.Context, repositoryID string) (*storage.RepositoryFS, error) {
	if sm.queries == nil || sm.files == nil {
		return nil, errors.New("upload session persistence unavailable")
	}
	id, err := uuid.Parse(repositoryID)
	if err != nil {
		return nil, err
	}
	repository, err := storage.ReadRepository(ctx, sm.queries, id)
	if err != nil {
		return nil, err
	}
	return sm.files.OpenContext(ctx, repository)
}

func (sm *SessionManager) persistSession(ctx context.Context, session *UploadSession) error {
	if sm.queries == nil || sm.files == nil {
		return nil
	}
	manifest, err := sessionManifestPath(session.SessionID)
	if err != nil {
		return err
	}
	data, err := json.Marshal(session)
	if err != nil {
		return err
	}
	repositoryFS, err := sm.openRepository(ctx, session.RepositoryID)
	if err != nil {
		return err
	}
	defer repositoryFS.Close()
	directory, err := manifest.Dir()
	if err != nil {
		return err
	}
	if err := repositoryFS.MkdirAllPrivate(directory, 0o700); err != nil {
		return err
	}
	_, err = repositoryFS.WritePrivateFileAtomic(manifest, bytes.NewReader(data), 0o600)
	return err
}

func (sm *SessionManager) loadSession(ctx context.Context, repositoryID, sessionID string) (*UploadSession, error) {
	if sm.queries == nil || sm.files == nil {
		return nil, fs.ErrNotExist
	}
	manifest, err := sessionManifestPath(sessionID)
	if err != nil {
		return nil, err
	}
	repositoryFS, err := sm.openRepository(ctx, repositoryID)
	if err != nil {
		return nil, err
	}
	defer repositoryFS.Close()
	data, err := repositoryFS.ReadPrivateFile(manifest)
	if err != nil {
		return nil, err
	}
	var session UploadSession
	if err := json.Unmarshal(data, &session); err != nil {
		return nil, err
	}
	if session.RepositoryID != repositoryID {
		return nil, errors.New("upload session repository mismatch")
	}
	if session.ChunkSizes == nil {
		session.ChunkSizes = make(map[int]int64)
	}
	valid := session.ReceivedChunks[:0]
	var bytesReceived int64
	id, err := uuid.Parse(sessionID)
	if err != nil {
		return nil, err
	}
	for _, index := range session.ReceivedChunks {
		privatePath, chunkErr := layout.UploadChunk(id, index)
		if chunkErr != nil {
			continue
		}
		info, statErr := repositoryFS.StatPrivate(privatePath)
		if statErr == nil && info.Size() == session.ChunkSizes[index] {
			valid = append(valid, index)
			bytesReceived += info.Size()
		}
	}
	session.ReceivedChunks, session.BytesReceived = valid, bytesReceived
	return &session, nil
}

func (sm *SessionManager) removeManifest(ctx context.Context, repositoryID, sessionID string) error {
	if sm.queries == nil || sm.files == nil {
		return nil
	}
	manifest, err := sessionManifestPath(sessionID)
	if err != nil {
		return err
	}
	repositoryFS, err := sm.openRepository(ctx, repositoryID)
	if err != nil {
		return err
	}
	defer repositoryFS.Close()
	if err := repositoryFS.RemovePrivate(manifest); err != nil && !errors.Is(err, fs.ErrNotExist) {
		return err
	}
	if directory, err := manifest.Dir(); err == nil {
		_ = repositoryFS.RemovePrivate(directory) // only once it is empty
	}
	return nil
}

// removeSessionDirectory ends an expired session: its whole directory goes.
func (sm *SessionManager) removeSessionDirectory(ctx context.Context, repositoryID, sessionID string) error {
	if sm.queries == nil || sm.files == nil {
		return nil
	}
	id, err := uuid.Parse(sessionID)
	if err != nil {
		return err
	}
	directory, err := layout.UploadSession(id)
	if err != nil {
		return err
	}
	repositoryFS, err := sm.openRepository(ctx, repositoryID)
	if err != nil {
		return err
	}
	defer repositoryFS.Close()
	return repositoryFS.RemoveAllPrivate(directory)
}
