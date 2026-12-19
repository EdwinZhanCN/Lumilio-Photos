package ops

import (
	"errors"
	"fmt"
	"io"
	"mime/multipart"
	"strconv"
	"strings"
	"time"

	"lumilio.dev/server/internal/kernel/id"
	"lumilio.dev/server/internal/kernel/owner"
	"lumilio.dev/server/internal/kernel/table"
	"lumilio.dev/server/internal/repofs"
	"lumilio.dev/server/internal/upload"
)

// BatchRequest is one multipart batch upload request.
type BatchRequest struct {
	// Repository is the target the query names; a repository_id form field read
	// before the files replaces it.
	Repository string
	// User owns the upload sessions: User of the signed-in caller. A text that
	// names no user is refused (ErrNoOwner) before any part is read.
	User string
	// Fingerprint is the client's content hash of the file, if it sent one.
	Fingerprint string
	Parts       *multipart.Reader
}

// BatchResult is the outcome of one upload session of a batch request.
type BatchResult struct {
	Success     bool
	SessionID   string
	Filename    string
	ContentHash string
	ReceiptID   *string
	Status      *string
	Size        *int64
	Message     *string
	// Failed is set when the file was not accepted; Retryable says whether
	// sending it again may succeed.
	Failed    bool
	Retryable bool
}

func failedResult(session, filename string, retryable bool) BatchResult {
	return BatchResult{SessionID: session, Filename: filename, Failed: true, Retryable: retryable}
}

// batchFile is what the request knows of one session it touches.
type batchFile struct {
	field       FileField
	filename    string
	contentType string
	// failed is set when a part of the session was refused busy: the session is
	// reported failed and retryable, and not finished (amendment 143).
	failed bool
}

// Batch streams every file part of the request into its upload session's
// staging directory, then finishes each session whose file is complete: a
// single file, or a chunked file with every chunk received, is hashed,
// validated and recorded with its ingest receipt (legacy: Service.Batch). A
// part the request cannot be read past fails the whole request: ErrInvalidUpload
// for one the client must correct, a *RepositoryError for an unusable target,
// any other error for a staging failure. A session that cannot be finished is a
// failed result, not an error. A request whose User names no user is
// ErrNoOwner before any part is read or Repository resolved: nothing is staged
// for nobody (DESIGN 9.2, amendment 571, B-566b).
func (s *Service) Batch(rq Request, req BatchRequest) ([]BatchResult, error) {
	if _, err := ownerOf(req.User); err != nil {
		return nil, fmt.Errorf("%w: %w", ErrNoOwner, err)
	}
	repositoryText := req.Repository
	var target Target
	resolved := false
	files := map[string]*batchFile{}
	var order []string

	for {
		part, err := req.Parts.NextPart()
		if errors.Is(err, io.EOF) {
			break
		}
		if err != nil {
			return nil, fmt.Errorf("%w: %w", ErrInvalidUpload, err)
		}
		if part.FileName() == "" {
			if part.FormName() == "repository_id" {
				data, _ := io.ReadAll(part)
				repositoryText = strings.TrimSpace(string(data))
				resolved = false
			}
			_ = part.Close()
			continue
		}
		field, err := ParseFileField(part.FormName())
		if err != nil {
			_ = part.Close()
			return nil, fmt.Errorf("%w: %w", ErrInvalidUpload, err)
		}
		filename, contentType := part.FileName(), part.Header.Get("Content-Type")
		key := field.SessionText
		if files[key] == nil {
			files[key] = &batchFile{field: field, filename: filename, contentType: contentType}
			order = append(order, key)
		}
		if !resolved {
			row, err := s.ResolveRepository(rq, repositoryText)
			if err == nil {
				target, err = s.Open(rq, row.Value, row.Cutover, 0)
			}
			if err != nil {
				_ = part.Close()
				return nil, err
			}
			resolved = true
		}
		if err := s.receive(rq, req, target, files[key], field, filename, contentType, part); err != nil {
			_ = part.Close()
			return nil, err
		}
		_ = part.Close()
	}
	if len(files) == 0 {
		return nil, fmt.Errorf("%w: no files provided", ErrInvalidUpload)
	}

	var results []BatchResult
	for _, key := range order {
		f := files[key]
		if f.failed {
			results = append(results, failedResult(f.field.SessionText, f.filename, true))
			continue
		}
		res, ok := s.finish(rq, target, key, f)
		if ok {
			results = append(results, res)
		}
	}
	// Every batch request that reaches its results ends the sessions idle past
	// the timeout, whoever owns them, as the loop does: one cell step, its
	// removals queued to the writer and not waited for (amendment 522; legacy:
	// service.go:639 `go s.cleanupExpiredSessions(ctx)`).
	s.Expire(rq)
	return results, nil
}

// receive handles one file part: the session it belongs to, the claim of its
// index (with the batch metadata guard first, amendment 521), the staging of
// its bytes and the record of the chunk. A busy Repository or a claimed index
// fails the session, not the request.
func (s *Service) receive(rq Request, req BatchRequest, t Target, f *batchFile, field FileField, filename, contentType string, part io.Reader) error {
	sid := field.SessionText
	now := s.now()
	if _, live := s.sessions.Get(sid); !live {
		if field.Kind == FieldChunk {
			return fmt.Errorf("%w: upload session must be created first", ErrInvalidUpload)
		}
		// The implicit create restores a matching manifest as CreateSession
		// does (legacy: service.go:531 calls CreateSession, which loads it;
		// upload-session (no session) x implicit-create, amendment 501): read
		// with the cell released, a busy read refusing the request.
		facts, kept, sizes, err := s.readManifest(t, field.Session)
		if err != nil {
			return err
		}
		res, err := s.sessions.Resume(ResumeIn{
			Request: upload.SessionRequest{Repository: t.Row.ID.String(), User: req.User, Filename: filename, TotalChunks: field.TotalChunks},
			ID:      sid, Content: contentType, Implicit: true, Manifest: facts, Kept: kept, Sizes: sizes, Now: now,
		})
		if err != nil {
			return err
		}
		// The manifest write of a fresh implicit create is the writer's, not
		// waited for (DESIGN 6.4, amendment 111(a); legacy wrote it on the
		// request, session_manager.go:145, and dropped the error). A restore
		// orders none (legacy: session_manager.go:128-133 writes nothing).
		s.enqueueLogged(rq, res.Op, "implicit create")
	}
	meta := upload.SessionMeta{Repository: t.Row.ID.String(), User: req.User, Filename: filename, TotalChunks: field.TotalChunks}
	dup, op, err := s.sessions.Claim(sid, field.ChunkIndex, meta, now)
	if err != nil {
		if mismatch := metadataMismatch(err); mismatch != nil {
			// The whole request fails before the part is read (legacy:
			// service.go:533-537).
			return mismatch
		}
		_, _ = io.Copy(io.Discard, part)
		return s.partRefused(f, err)
	}
	if dup {
		_, _ = io.Copy(io.Discard, part)
		return nil
	}
	if err := s.Enqueue(rq, op); err != nil {
		s.sessions.Release(sid, field.ChunkIndex)
		return err
	}
	if req.Fingerprint != "" {
		if err := s.Enqueue(rq, s.sessions.SetFingerprint(sid, req.Fingerprint, now)); err != nil {
			s.sessions.Release(sid, field.ChunkIndex)
			return err
		}
	}
	p, slot, err := s.partPath(field, filename)
	if err != nil {
		s.sessions.Release(sid, field.ChunkIndex)
		return fmt.Errorf("%w: %w", ErrInvalidUpload, err)
	}
	written, err := s.stage(t, p, slot, part)
	if err != nil {
		s.removeStaged(t, p)
		s.sessions.Release(sid, field.ChunkIndex)
		return err
	}
	rec, err := s.sessions.Record(sid, field.ChunkIndex, written, s.now())
	if err == nil {
		err = s.Persist(rq, rec)
	}
	return err
}

// metadataMismatch is the request's error when err is the batch metadata
// guard's refusal on a live session: ErrInvalidUpload, the old 400 for the
// whole request (legacy: uploads.go:256-257). It is that only when the cell
// refused (a *table.Refusal) the guard's event and no defect of the table
// (upload.ErrTarget) is in err, so a table that does not refuse is never
// answered 400. Otherwise nil.
func metadataMismatch(err error) error {
	var refusal *table.Refusal
	if !errors.Is(err, upload.ErrMetadataMismatch) || !errors.As(err, &refusal) || errors.Is(err, upload.ErrTarget) {
		return nil
	}
	return fmt.Errorf("%w: %w", ErrInvalidUpload, err)
}

// partRefused turns the refusal of a claim into the failure of its session when
// another receive holds the index (retryable, amendment 143), and into the
// error of the request otherwise: every other busy answer, an implicit create
// the sweep refuses, a full queue, a busy staging or a chunk record that did not
// settle, is `repository/busy` for the whole request (legacy:
// ingest/upload/service.go:557-565).
func (s *Service) partRefused(f *batchFile, err error) error {
	if errors.Is(err, upload.ErrChunkClaimed) {
		f.failed = true
		return nil
	}
	return err
}

// partPath is where a part is staged: the session's `chunk-<n>`, or its single
// file.
func (s *Service) partPath(field FileField, filename string) (repofs.Path, *chunkSlot, error) {
	if field.Kind == FieldChunk {
		p, err := repofs.UploadChunkPath(field.Session, field.ChunkIndex)
		return p, &chunkSlot{session: field.Session, index: field.ChunkIndex}, err
	}
	p, err := repofs.UploadFilePath(field.Session, stagedName(filename))
	return p, nil, err
}

// finish is the end of a batch request for one session: a single file or a
// merged chunked file is completed (hashed, validated, recorded with its
// receipt); an incomplete chunked session reports its progress. ok is false for
// a session that vanished or whose single file did not arrive.
func (s *Service) finish(rq Request, t Target, sid string, f *batchFile) (BatchResult, bool) {
	now := s.now()
	if f.field.Kind == FieldSingle {
		snap, live := s.sessions.Get(sid)
		if !live || len(snap.Received) != 1 {
			return BatchResult{}, false
		}
		p, err := repofs.UploadFilePath(f.field.Session, stagedName(f.filename))
		if err != nil {
			return BatchResult{}, false
		}
		res, cerr := s.complete(rq, t, f.filename, snap, f.field.Session, p)
		s.settle(rq, sid, upload.SessionOnSingleComplete, now)
		if cerr != nil {
			return failedResult(f.field.SessionText, f.filename, isBusy(cerr)), true
		}
		res.SessionID = f.field.SessionText
		return res, true
	}

	snap, complete, op, live, err := s.sessions.Finish(sid, now)
	if !live {
		return BatchResult{}, false
	}
	if err != nil {
		// A step the table does not take: the session is left as it is.
		s.log.Error("upload: the end of a chunked session", "session", sid, "error", err)
		return failedResult(f.field.SessionText, f.filename, false), true
	}
	if !complete {
		status := "uploading"
		message := fmt.Sprintf("Upload in progress: %.1f%% complete", snap.Progress()*100)
		return BatchResult{Success: true, SessionID: f.field.SessionText, Filename: f.filename, Status: &status, Message: &message}, true
	}
	if err := s.Enqueue(rq, op); err != nil {
		s.log.Warn("upload: manifest of a merging session", "session", sid, "error", err)
	}
	merged, mergedSession, err := s.merge(t, snap)
	if err != nil {
		retryable := s.settleFailedMerge(rq, t, sid, f.field.Session, err)
		return failedResult(f.field.SessionText, f.filename, retryable), true
	}
	res, cerr := s.complete(rq, t, f.filename, snap, mergedSession, merged)
	s.cleanupChunks(t, f.field.Session, snap)
	s.settle(rq, sid, upload.SessionOnMergeOk, s.now())
	if cerr != nil {
		s.removeStaged(t, merged)
		return failedResult(f.field.SessionText, f.filename, isBusy(cerr)), true
	}
	res.SessionID = f.field.SessionText
	return res, true
}

// complete finishes a complete upload (a single file or merged chunks): it
// hashes the staged bytes, validates the media type, and records the staging
// commit with its ingest receipt (legacy: completeUpload). Every failure
// quarantines the staged session first.
func (s *Service) complete(rq Request, t Target, filename string, snap Snapshot, session id.ID, p repofs.Path) (BatchResult, error) {
	h, err := s.hash(t, p)
	if err != nil {
		s.quarantine(t, session, "calculate completed upload hash")
		return BatchResult{}, fmt.Errorf("failed to calculate file hash: %w", err)
	}
	media, err := ValidateFile(filename)
	if err != nil {
		s.quarantine(t, session, "validate completed upload")
		return BatchResult{}, fmt.Errorf("unsupported file type: %w", err)
	}
	// Batch refuses a request that names no user before any part, so a
	// session made by this server always names one. The check stays for a
	// session restored from a manifest the old server wrote under
	// "anonymous" (contract/repository-format.md, work/uploads/<session>/
	// session.json): it names no user, and its completion is refused and
	// quarantined as the old server's was (DESIGN 9.2, amendment 571; legacy:
	// server/internal/ingest/upload/service.go:263-273, :676-680).
	user, err := ownerOf(snap.User)
	if err != nil {
		s.quarantine(t, session, "resolve completed upload owner")
		return BatchResult{}, err
	}
	receipt, err := s.enqueue(rq, t, user, p, snap.Filename, media.Mime, h)
	if err != nil {
		s.quarantine(t, session, "enqueue ingest task")
		return BatchResult{}, fmt.Errorf("failed to enqueue task: %w", err)
	}
	rid, status, size := receipt.String(), "processing", h.Size
	message := fmt.Sprintf("File uploaded with verified content hash and queued for processing in repository '%s'", t.Row.Name)
	return BatchResult{
		Success: true, SessionID: snap.ID, Filename: filename, ContentHash: h.Hash, ReceiptID: &rid, Status: &status, Size: &size, Message: &message,
	}, nil
}

// merge concatenates the chunks of a complete session, in order, into a staged
// file of a new session directory (legacy: ChunkMerger.MergeChunks), checking
// each chunk's recorded size. A partial result is removed.
func (s *Service) merge(t Target, snap Snapshot) (repofs.Path, id.ID, error) {
	session, err := id.Parse(snap.ID)
	if err != nil {
		return repofs.Path{}, id.ID{}, fmt.Errorf("upload session id: %w", err)
	}
	if !upload.HasAllChunks(snap.Received, snap.TotalChunks) {
		return repofs.Path{}, id.ID{}, fmt.Errorf("incomplete chunk sequence: have %d, need %d", len(snap.Received), snap.TotalChunks)
	}
	mergedSession := s.cfg.IDs.New()
	dest, err := repofs.UploadFilePath(mergedSession, stagedName(snap.Filename))
	if err != nil {
		return repofs.Path{}, id.ID{}, err
	}
	first := true
	fail := func(err error) (repofs.Path, id.ID, error) {
		if !first {
			s.removeStaged(t, dest)
		}
		return repofs.Path{}, id.ID{}, err
	}
	write := func(data []byte) error {
		var err error
		if first {
			err = s.cfg.Upload.Stage(t.Handle, t.Admission, dest, data)
		} else {
			err = s.cfg.Upload.Append(t.Handle, t.Admission, dest, data)
		}
		if err == nil {
			first = false
		}
		return err
	}
	var total int64
	for index := 0; index < snap.TotalChunks; index++ {
		src, err := repofs.UploadChunkPath(session, index)
		if err != nil {
			return fail(err)
		}
		var copied int64
		buf := make([]byte, segment)
		var err2 error
		for {
			n, rerr := s.readSegment(t, src, copied, buf)
			if rerr != nil {
				err2 = rerr
				break
			}
			if n > 0 {
				if err2 = write(buf[:n]); err2 != nil {
					break
				}
				copied += int64(n)
			}
			if n < len(buf) {
				break
			}
		}
		err = err2
		if err != nil {
			return fail(fmt.Errorf("open chunk %d: %w", index, err))
		}
		if copied != snap.Sizes[index] {
			return fail(fmt.Errorf("chunk %d size mismatch: got %d, want %d", index, copied, snap.Sizes[index]))
		}
		total += copied
	}
	if first {
		if err := write(nil); err != nil {
			return fail(err)
		}
	}
	e, err := s.cfg.Scan.Lstat(t.Handle, dest)
	if err != nil {
		return fail(err)
	}
	if e.Size != total {
		return fail(fmt.Errorf("merged file size mismatch: got %d, want %d", e.Size, total))
	}
	return dest, mergedSession, nil
}

// cleanupChunks removes the chunk files of a merged session.
func (s *Service) cleanupChunks(t Target, session id.ID, snap Snapshot) {
	for index := range snap.TotalChunks {
		if p, err := repofs.UploadChunkPath(session, index); err == nil {
			_ = s.cfg.Upload.RemoveStaged(t.Handle, p)
		}
	}
}

// settleFailedMerge decides what a session whose merge failed becomes and
// reports whether the client may retry it (legacy: SettleFailedMerge): a
// Repository under a barrier refused the merge before it read a chunk, so the
// session returns to `uploading` with its chunks; a session that cannot be
// assembled moves whole to quarantine and ends.
func (s *Service) settleFailedMerge(rq Request, t Target, sid string, session id.ID, cause error) bool {
	ev := upload.MergeEvent(false, isBusy(cause))
	if ev == upload.SessionOnMergeBusy {
		s.settle(rq, sid, ev, s.now())
		return true
	}
	s.quarantine(t, session, "merge failed")
	s.settle(rq, sid, ev, s.now())
	return false
}

// settle steps a session's end of a merge or of a single file and hands its
// manifest operation to the writer, not waited for (legacy: EndSession and
// UpdateSessionStatus answer nothing the request reads). A cell that refuses
// the step, or a queue that does not take it, is logged.
func (s *Service) settle(rq Request, sid string, ev upload.SessionEvent, now time.Time) {
	op, err := s.sessions.Settle(sid, ev, now)
	if err != nil {
		s.log.Warn("upload: settle a session", "session", sid, "event", string(ev), "error", err)
		return
	}
	if err := s.Enqueue(rq, op); err != nil {
		s.log.Warn("upload: manifest of a settled session", "session", sid, "event", string(ev), "error", err)
	}
}

// User is the owner text of the sessions of user u: the decimal text of u,
// whatever its sign (legacy: uploads.callerID, without its "anonymous"; DESIGN
// 9.2, amendment 571). A text of no positive id names no user (ownerOf).
func User(u owner.UserID) string {
	return strconv.FormatInt(int64(u), 10)
}

// readSegment reads up to len(buf) bytes of a staged file from offset off; fewer
// at its end. The handle is released before the caller writes the segment: a
// file step never holds a Repository handle while it waits for another (6.6).
func (s *Service) readSegment(t Target, p repofs.Path, off int64, buf []byte) (int, error) {
	n := 0
	err := s.cfg.Reads.WithStream(t.Handle, p, func(f io.ReadSeeker, _, _ int64) error {
		if _, err := f.Seek(off, io.SeekStart); err != nil {
			return err
		}
		var rerr error
		n, rerr = io.ReadFull(f, buf)
		if errors.Is(rerr, io.EOF) || errors.Is(rerr, io.ErrUnexpectedEOF) {
			return nil
		}
		return rerr
	})
	return n, err
}
