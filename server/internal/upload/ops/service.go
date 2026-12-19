// Package ops is the operations of the upload service unit: the single and the
// batch upload, the sessions of a chunked upload and the manifest writer that
// keeps them, the staging commit that accepts a file, the precheck, the
// operation statuses, and the `ingest_asset` delivery that materializes a
// staging commit into the Repository and the catalog (legacy:
// server/internal/ingest/upload, ingest/sourcing, api/uploads). Every
// transaction body is a function of upload/store or upload/compose; every file
// is changed through repofs.UploadFS under the proof of an admission (INV-11).
// This package decides the order, the lane, the budget and the refusal each
// failure is.
package ops

import (
	"errors"
	"fmt"
	"io"
	"log/slog"
	"strconv"
	"strings"
	"time"

	"lumilio.dev/server/internal/catalog"
	"lumilio.dev/server/internal/kernel/clock"
	"lumilio.dev/server/internal/kernel/id"
	"lumilio.dev/server/internal/kernel/owner"
	"lumilio.dev/server/internal/kernel/proof"
	"lumilio.dev/server/internal/kernel/wait"
	"lumilio.dev/server/internal/repofs"
	"lumilio.dev/server/internal/repofs/access"
	"lumilio.dev/server/internal/storage"
	storagestore "lumilio.dev/server/internal/storage/store"
	"lumilio.dev/server/internal/upload"
	"lumilio.dev/server/internal/upload/compose"
	uploadstore "lumilio.dev/server/internal/upload/store"
	"lumilio.dev/server/internal/work"
	"lumilio.dev/server/internal/work/states"
)

// Refusals of a request's target and body, which the http package maps.
var (
	// ErrInvalidRepositoryID is a repository_id that is not a UUID.
	ErrInvalidRepositoryID = errors.New("invalid repository ID")
	// ErrRepositoryNotFound is a repository_id of no Repository.
	ErrRepositoryNotFound = errors.New("repository not found")
	// ErrNoRepository is no primary Repository to default to.
	ErrNoRepository = errors.New("no repository available")
	// ErrInvalidUpload wraps an upload request the client must correct.
	ErrInvalidUpload = errors.New("invalid upload")
	// ErrNoOwner is an upload with no signed-in user to own it (legacy:
	// uploads.go "upload owner is unavailable"), refused before any work is
	// done (DESIGN 9.2, amendment 571). A session restored from an old
	// manifest that names no user is quarantined at its completion instead
	// (complete).
	ErrNoOwner = errors.New("upload owner is unavailable")
)

// RepositoryError is a target Repository an upload cannot use: an invalid or
// unknown id, no primary Repository, or a Repository whose upload admission
// refuses the write (storage.Err…).
type RepositoryError struct{ Err error }

func (e *RepositoryError) Error() string { return e.Err.Error() }
func (e *RepositoryError) Unwrap() error { return e.Err }

// Request is what the steps of a request ask for their deadlines: each step
// has a budget of its own that starts when the step does and ends no later than
// the request (its client leaving, the generation's shutdown). An upload streams
// for as long as the client sends, so no one deadline can be made at its start
// (legacy: no size or time limit on the body). *httpapi.Call is one.
type Request interface {
	Deadline(b wait.Budget) wait.Deadline
}

// Within is the Request of work that has a deadline already, a loop's stop or a
// test's: every budget is cut at it.
type Within wait.Deadline

// Deadline is the budget b, never later than the deadline w is.
func (w Within) Deadline(b wait.Budget) wait.Deadline { return wait.Deadline(w).Within(b) }

// Config is what New needs.
type Config struct {
	// Reader is the generation's catalog reader, which Admit reads the Repository
	// on; Catalog is everything else the operations ask of the catalog.
	Reader  *catalog.Reader
	Catalog Catalog
	// Admit is storage/ops.Service.Admit, the one maker of an admission (11).
	Admit func(r *catalog.Reader, dl wait.Deadline, rid id.ID, expectedBytes uint64) (proof.Admission, error)
	// Stamper stamps the read of a Repository's row with the cutover sequence a
	// handle made from it carries (access.View, DESIGN 11, amendment 530).
	Stamper access.Stamper
	Upload  repofs.UploadFS
	Scan    repofs.ScanFS
	Reads   repofs.Reads
	// Sidecars reads the sidecar at the target of a materialized file; nil reads
	// none (a test).
	Sidecars SidecarReader
	Clock    clock.Clock
	IDs      id.Source
	Sessions *Sessions
	// Admission is the governor of the generation; the ingest delivery runs
	// under its ingest demand. Nil runs the delivery with no admission (a test).
	Admission Admission
	Log       *slog.Logger
}

// SidecarReader is what the ingest delivery uses of repofs.SidecarFS.
type SidecarReader interface {
	ReadSidecar(repo repofs.Repo, entry repofs.Path, content repofs.SidecarContent) (repofs.SidecarRecord, error)
}

var _ SidecarReader = repofs.SidecarFS{}

// Admission is the governor as the ingest delivery uses it.
type Admission interface {
	Demands() states.DemandCatalog
	Run(dl wait.Deadline, d work.Demand, fn func() error) error
}

var _ Admission = (*work.Governor)(nil)

// Service is the upload unit's operations that write: the files and the
// catalog. Its read operations are on Reads.
type Service struct {
	cfg       Config
	log       *slog.Logger
	sessions  *Sessions
	manifests *wait.Queue[*ManifestOp]
}

// ManifestQueue is the capacity of the manifest writer's queue.
const ManifestQueue = 1024

// New returns the service.
func New(cfg Config) *Service {
	log := cfg.Log
	if log == nil {
		log = slog.New(slog.DiscardHandler)
	}
	if cfg.Sessions == nil {
		cfg.Sessions = NewSessions()
	}
	return &Service{cfg: cfg, log: log, sessions: cfg.Sessions, manifests: wait.NewQueue[*ManifestOp](ManifestQueue)}
}

// Target is a Repository an upload writes to: its row, the handle repofs opens
// and the admission of the write.
type Target struct {
	Row       storagestore.Repo
	Handle    repofs.Repo
	Admission proof.Admission
}

// handle is the Repository as repofs opens it: its row, and the cutover of
// the access.View that read the row.
func handle(r storagestore.Repo, cutover repofs.Cutover) repofs.Repo {
	return repofs.Repo{ID: r.ID, Location: r.Location, Dir: r.Path,
		Rules:        repofs.VolumeRules{Case: repofs.CaseMode(r.Rules.Case), Norm: repofs.Normalization(r.Rules.Norm)},
		Cutover:      cutover,
		Reachability: string(r.Reachability)}
}

// ResolveRepository resolves an explicit Repository id, or the primary
// Repository when text is blank, and checks it admits uploads (legacy:
// Service.ResolveRepository). Every failure is a *RepositoryError. The row
// comes with the cutover of the access.View that read it.
func (s *Service) ResolveRepository(rq Request, text string) (access.Stamped[storagestore.Repo], error) {
	var found access.Stamped[storagestore.Found]
	var err error
	if strings.TrimSpace(text) == "" {
		found, err = s.cfg.Catalog.Primary(s.cfg.Stamper, rq.Deadline(wait.ReadSnapshot))
		if err != nil {
			return access.Stamped[storagestore.Repo]{}, err
		}
		if !found.Value.Found {
			return access.Stamped[storagestore.Repo]{}, &RepositoryError{Err: ErrNoRepository}
		}
	} else {
		rid, perr := id.Parse(text)
		if perr != nil {
			return access.Stamped[storagestore.Repo]{}, &RepositoryError{Err: ErrInvalidRepositoryID}
		}
		found, err = s.cfg.Catalog.Repository(s.cfg.Stamper, rq.Deadline(wait.ReadSnapshot), rid)
		if err != nil {
			return access.Stamped[storagestore.Repo]{}, err
		}
		if !found.Value.Found {
			return access.Stamped[storagestore.Repo]{}, &RepositoryError{Err: ErrRepositoryNotFound}
		}
	}
	row := found.Value.Repo
	if err := storage.Upload(row.Repository, storage.WriteFacts{}).Refusal(row.Name); err != nil {
		return access.Stamped[storagestore.Repo]{}, &RepositoryError{Err: err}
	}
	return access.Stamped[storagestore.Repo]{Value: row, Cutover: found.Cutover}, nil
}

// Open admits a write of size bytes to the Repository (legacy:
// CheckWriteCapacity): the live facts of its directory decide, and the proof
// the file steps take is made here. A refusal of the admission is a
// *RepositoryError. cutover is that of the access.View that read row.
func (s *Service) Open(rq Request, row storagestore.Repo, cutover repofs.Cutover, size int64) (Target, error) {
	adm, err := s.cfg.Admit(s.cfg.Reader, rq.Deadline(wait.ReadSnapshot), row.ID, uint64(max(size, 0)))
	if err != nil {
		return Target{}, admitError(err)
	}
	return Target{Row: row, Handle: handle(row, cutover), Admission: adm}, nil
}

// admitError wraps the refusals of an admission as a *RepositoryError.
func admitError(err error) error {
	switch {
	case errors.Is(err, storage.ErrRepositoryNotFound), errors.Is(err, storage.ErrRepositoryOffline),
		errors.Is(err, storage.ErrRepositoryIdentityError), errors.Is(err, storage.ErrRepositoryRecoveryRequired),
		errors.Is(err, storage.ErrRepositoryBusy), errors.Is(err, storage.ErrRepositoryUploadPaused),
		errors.Is(err, storage.ErrRepositoryUploadLowSpace), errors.Is(err, storage.ErrRepositoryReadOnly):
		return &RepositoryError{Err: err}
	}
	return err
}

// targetOf is the Target of a Repository by id, for the loops and deliveries
// that have no request: no resolution, only the row and the admission.
func (s *Service) targetOf(dl wait.Deadline, rid id.ID, size int64) (Target, error) {
	stamped, err := s.cfg.Catalog.Repository(s.cfg.Stamper, dl, rid)
	if err != nil {
		return Target{}, err
	}
	found := stamped.Value
	if !found.Found {
		return Target{}, storage.ErrRepositoryNotFound
	}
	adm, err := s.cfg.Admit(s.cfg.Reader, dl, rid, uint64(max(size, 0)))
	if err != nil {
		return Target{}, err
	}
	return Target{Row: found.Repo, Handle: handle(found.Repo, stamped.Cutover), Admission: adm}, nil
}

// reachable is the Repo of a Repository by id for the removals of staging,
// which need no upload admission (amendment 470; legacy: OpenContext checks
// only the row's reachability). It reads the row (not found is
// storage.ErrRepositoryNotFound) and returns its handle, whose Reachability the
// removal's handle open decides after the barrier admitted it (DESIGN 11,
// amendment 529): a barrier answers busy whatever the row reads, as
// OpenContext's AdmitHandle came before reachabilityAdmitsHandle (legacy:
// storage/repository_fs.go:124-139). No live fact is read and no proof is made.
func (s *Service) reachable(dl wait.Deadline, rid id.ID) (repofs.Repo, error) {
	stamped, err := s.cfg.Catalog.Repository(s.cfg.Stamper, dl, rid)
	if err != nil {
		return repofs.Repo{}, err
	}
	found := stamped.Value
	if !found.Found {
		return repofs.Repo{}, storage.ErrRepositoryNotFound
	}
	return handle(found.Repo, stamped.Cutover), nil
}

// segment is the size of one append to a staged file: the 1 MiB buffer the old
// batch streamed each part through.
const segment = 1 << 20

// stage copies src into the staged file at p, in segments: the first creates
// the file exclusively (a chunk of a claimed index replaces it), each next one
// is appended. A part that fails part-way is left to the caller: a batch part is
// removed so the client may resend it, a single upload is quarantined. It
// returns the bytes written.
func (s *Service) stage(t Target, p repofs.Path, chunk *chunkSlot, src io.Reader) (int64, error) {
	buf := make([]byte, segment)
	var written int64
	first := true
	for {
		n, rerr := io.ReadFull(src, buf)
		end := errors.Is(rerr, io.EOF) || errors.Is(rerr, io.ErrUnexpectedEOF)
		failed := rerr != nil && !end
		// The bytes read before a failure are written first, as io.Copy does
		// (legacy: ingest/upload/service.go:179-183).
		if n > 0 || first {
			var err error
			switch {
			case !first:
				err = s.cfg.Upload.Append(t.Handle, t.Admission, p, buf[:n])
			case chunk != nil:
				err = s.cfg.Upload.StageChunk(t.Handle, t.Admission, chunk.session, chunk.index, buf[:n], true)
			default:
				err = s.cfg.Upload.Stage(t.Handle, t.Admission, p, buf[:n])
			}
			if err != nil {
				return written, err
			}
			first = false
			written += int64(n)
		}
		if failed {
			return written, rerr
		}
		if end { // EOF or a short last segment
			return written, nil
		}
	}
}

type chunkSlot struct {
	session id.ID
	index   int
}

// removeStaged drops a staged file after a failed part, even after the client
// went away (legacy: removePart).
func (s *Service) removeStaged(t Target, p repofs.Path) {
	if err := s.cfg.Upload.RemoveStaged(t.Handle, p); err != nil {
		s.log.Warn("upload: remove staged part", "path", p.String(), "error", err)
	}
}

// quarantine moves the whole session directory of a staged file to
// `quarantine/uploads` (legacy: MoveStagingToFailed), whatever happened to the
// request.
func (s *Service) quarantine(t Target, session id.ID, why string) {
	if err := s.cfg.Upload.Quarantine(t.Handle, t.Admission, session); err != nil {
		s.log.Warn("upload: quarantine staged session", "session", session.String(), "reason", why, "error", err)
	}
}

// hashed is the identity of a staged file under its authoritative hash.
type hashed struct {
	Hash string
	Size int64
	// Quick and QuickVersion are the quick fingerprint of a file over
	// repofs.QuickThreshold, "" otherwise (amendment 469).
	Quick, QuickVersion string
}

// hash is the authoritative content hash of a staged file (legacy: Stage and
// completeUpload).
func (s *Service) hash(t Target, p repofs.Path) (hashed, error) {
	h, err := s.cfg.Scan.Hash(t.Handle, p)
	if err != nil {
		return hashed{}, err
	}
	quick, version := h.Ingested()
	return hashed{Hash: h.Hash, Size: h.Size, Quick: quick, QuickVersion: version}, nil
}

// ownerOf is the user a session text names (legacy: resolveOwnerID). TODO(port):
// the old function fell back to a user NAME when the text was not a number; no
// caller reached it through HTTP, since an old session's owner is a user id or
// "anonymous" and a new one's a user id (User), and this function reads any
// other text, "anonymous" included, as no user (the conservative reading: an
// account named "anonymous" would have owned anonymous uploads in the old
// server).
func ownerOf(text string) (owner.UserID, error) {
	n, err := strconv.ParseInt(strings.TrimSpace(text), 10, 32)
	if err != nil || n <= 0 {
		return 0, fmt.Errorf("resolve upload owner: %q names no user", text)
	}
	return owner.UserID(n), nil
}

// enqueue is the upload commit (legacy: EnqueueStagingCommit): the row
// `prepared` and its ingest receipt become visible in one transaction on the
// foreground writer; the receipt id is the upload's handle.
func (s *Service) enqueue(rq Request, t Target, user owner.UserID, staged repofs.Path, filename, mime string, h hashed) (id.ID, error) {
	created, err := s.cfg.Catalog.Enqueue(rq.Deadline(wait.WriteForeground), user, uploadstore.New{
		Repository: t.Row.ID, Owner: user, SourceKind: upload.SourceUpload, StagingPath: staged.String(),
		OriginalFilename: filename, MimeType: mime, FullHash: h.Hash, FileSize: h.Size,
		QuickFingerprint: h.Quick, QuickVersion: h.QuickVersion,
	})
	if err != nil {
		return id.ID{}, err
	}
	return created.Receipt, nil
}

// SingleIn is a `POST /assets` upload whose form was read: the file, and the
// repository_id field.
type SingleIn struct {
	Repository string
	Filename   string
	Size       int64
	Body       io.Reader
	// User is the signed-in caller; a value <= 0 names no user and is refused
	// (ErrNoOwner) before anything else.
	User owner.UserID
}

// SingleOut is the accepted upload.
type SingleOut struct {
	Receipt     id.ID
	Filename    string
	Size        int64
	ContentHash string
	Repository  string
}

// UploadOne is `POST /assets` (legacy: the handler of registerUpload): the
// owner first, then the file type, the Repository, the capacity, the staging
// and the hash. An upload with no signed-in user is refused (ErrNoOwner) before
// any of them, so nothing is staged or quarantined for nobody (DESIGN 9.2,
// amendment 571, B-566b; the old server staged, hashed and quarantined it).
func (s *Service) UploadOne(rq Request, in SingleIn) (SingleOut, error) {
	if in.User <= 0 {
		return SingleOut{}, ErrNoOwner
	}
	media, err := ValidateFile(in.Filename)
	if err != nil {
		return SingleOut{}, fmt.Errorf("%w: unsupported file type: %w", ErrInvalidUpload, err)
	}
	row, err := s.ResolveRepository(rq, in.Repository)
	if err != nil {
		return SingleOut{}, err
	}
	t, err := s.Open(rq, row.Value, row.Cutover, in.Size)
	if err != nil {
		return SingleOut{}, err
	}
	session := s.cfg.IDs.New()
	name := stagedName(in.Filename)
	p, err := repofs.UploadFilePath(session, name)
	if err != nil {
		return SingleOut{}, fmt.Errorf("%w: %w", ErrInvalidUpload, err)
	}
	if _, err := s.stage(t, p, nil, in.Body); err != nil {
		// A body that cannot be read or written leaves its partial file in
		// quarantine (legacy: ingest/upload/service.go:179-189, MoveStagingToFailed).
		s.quarantine(t, session, "stage upload body")
		return SingleOut{}, err
	}
	h, err := s.hash(t, p)
	if err != nil {
		s.quarantine(t, session, "calculate upload hash")
		return SingleOut{}, err
	}
	receipt, err := s.enqueue(rq, t, in.User, p, in.Filename, media.Mime, h)
	if err != nil {
		s.quarantine(t, session, "enqueue ingest task")
		return SingleOut{}, err
	}
	return SingleOut{Receipt: receipt, Filename: in.Filename, Size: in.Size, ContentHash: h.Hash, Repository: row.Value.Name}, nil
}

// stagedName is the file name a staged file gets: the portable base of the
// client's name.
func stagedName(filename string) string { return upload.PortableFilename(filename) }

// CreateIn is `POST /assets/batch/sessions`.
type CreateIn struct {
	ID         string // "" lets the server choose; otherwise a UUID
	Repository string
	// User is User of the signed-in caller; a text that names no user is
	// refused (ErrNoOwner) before anything else.
	User        string
	Filename    string
	TotalSize   int64
	TotalChunks int
	ContentType string
	Fingerprint string
}

// CreateSession creates or resumes the durable chunked-upload session (legacy:
// Service.CreateSession; amendments 111 to 114): the manifest on disk is read
// with the cell released, the restore is decided in one cell step, and the
// manifest write is the writer's: the request does not wait for it. A request
// whose User names no user is ErrNoOwner first, before the session id is
// parsed or the Repository resolved (DESIGN 9.2, amendment 571).
func (s *Service) CreateSession(rq Request, in CreateIn) (Snapshot, error) {
	if _, err := ownerOf(in.User); err != nil {
		return Snapshot{}, fmt.Errorf("%w: %w", ErrNoOwner, err)
	}
	// The session id is read before anything is resolved or admitted (legacy:
	// uploads.go:338-345); the session keeps the text as it was sent.
	var session id.ID
	text := in.ID
	if text != "" {
		var err error
		if session, err = id.Parse(text); err != nil {
			return Snapshot{}, fmt.Errorf("%w: session_id must be a UUID", ErrInvalidUpload)
		}
	}
	row, err := s.ResolveRepository(rq, in.Repository)
	if err != nil {
		return Snapshot{}, err
	}
	t, err := s.Open(rq, row.Value, row.Cutover, in.TotalSize)
	if err != nil {
		return Snapshot{}, err
	}
	if text == "" {
		session = s.cfg.IDs.New()
		text = session.String()
	}
	facts, kept, sizes, err := s.readManifest(t, session)
	if err != nil {
		return Snapshot{}, err
	}
	res, err := s.sessions.Resume(ResumeIn{
		Request: upload.SessionRequest{Repository: row.Value.ID.String(), User: in.User, Filename: in.Filename, TotalSize: in.TotalSize, TotalChunks: in.TotalChunks},
		ID:      text, Content: in.ContentType, Print: in.Fingerprint, Manifest: facts, Kept: kept, Sizes: sizes, Now: s.cfg.Clock.Now().UTC(),
	})
	if err != nil {
		return Snapshot{}, err
	}
	// The manifest writes are the writer's: the response does not wait for them
	// or fail with them (DESIGN 6.4, amendment 111(a); legacy wrote them on the
	// request, session_manager.go:145, service.go:427-433, and dropped the
	// error). A fresh session orders its write; a restore or a live session
	// orders none (res.Op is nil).
	s.enqueueLogged(rq, res.Op, "create")
	snap := res.Session
	// A non-empty fingerprint is always set, even the one the session holds:
	// SetSessionFingerprint is a mutation, last activity now and the manifest
	// written (legacy: service.go:429-430, session_manager.go:173-184).
	if in.Fingerprint != "" {
		s.enqueueLogged(rq, s.sessions.SetFingerprint(snap.ID, in.Fingerprint, s.cfg.Clock.Now().UTC()), "fingerprint")
		snap.Fingerprint = in.Fingerprint
	}
	return snap, nil
}

// manifestLimit bounds the read of a session manifest.
const manifestLimit = 1 << 20

// readManifest reads the manifest of a session on disk (legacy: loadSession):
// nil when there is none, it does not parse, or the Repository cannot be read;
// the chunks it lists are kept only when `chunk-<n>` has exactly the recorded
// size (upload.KeptChunks). A read or a chunk's stat refused busy (a barrier
// committed after the row the handle was made from was read) is the error: the
// caller is refused busy and queues no manifest write, which the writer would
// admit with a fresh stamp over the manifest it could not read (DESIGN 11, "The
// callers"; amendment 530).
func (s *Service) readManifest(t Target, session id.ID) (*upload.ManifestFacts, []int, map[int]int64, error) {
	facts, kept, sizes, err := s.loadManifest(t, session)
	if err != nil {
		return nil, nil, nil, onlyBusy(err)
	}
	return facts, kept, sizes, nil
}

// onlyBusy is err when it is a busy refusal, nil for every other failure of a
// manifest read, which reads as no manifest (legacy: CreateSession makes a
// fresh session whatever loadSession failed with).
func onlyBusy(err error) error {
	if isBusy(err) {
		return err
	}
	return nil
}

// loadManifest is readManifest with every failure its error.
func (s *Service) loadManifest(t Target, session id.ID) (*upload.ManifestFacts, []int, map[int]int64, error) {
	p, err := repofs.UploadManifestPath(session)
	if err != nil {
		return nil, nil, nil, err
	}
	data, err := s.cfg.Reads.ReadAll(t.Handle, p, manifestLimit)
	if err != nil {
		return nil, nil, nil, err
	}
	m, err := repofs.ParseUploadManifest(data)
	if err != nil {
		return nil, nil, nil, err
	}
	sizes := upload.ChunkSizes(m.ChunkSizes)
	var busy error
	kept, _, err := upload.KeptChunks(m.ReceivedChunks, sizes, func(index int) (int64, bool) {
		cp, err := repofs.UploadChunkPath(session, index)
		if err != nil {
			return 0, false
		}
		e, err := s.cfg.Scan.Lstat(t.Handle, cp)
		if isBusy(err) && busy == nil {
			busy = err
		}
		if err != nil || e.Kind != repofs.KindFile {
			return 0, false
		}
		return e.Size, true
	})
	if busy != nil {
		return nil, nil, nil, busy
	}
	if err != nil {
		return nil, nil, nil, err // a step the table does not take: read as no manifest
	}
	return &upload.ManifestFacts{
		Repository: m.RepositoryID, User: m.UserID, Filename: m.Filename, TotalSize: m.TotalSize, TotalChunks: m.TotalChunks, Status: m.Status,
		ContentType: m.ContentType, Fingerprint: m.ClientFingerprint, CreatedAt: m.CreatedAt, LastActivity: m.LastActivity,
	}, kept, sizes, nil
}

// PrecheckOut is the precheck's matches, in request order.
type PrecheckOut struct {
	Matches []*compose.Match
}

// Precheck reports, for each candidate in order, an existing Asset of the
// Repository, in the scope sc, that may have the same content (legacy:
// Service.Precheck, which read every owner's). The route passes the caller's
// own owner.Of (DESIGN 6.3, amendment 571). It reads on the generation's
// reader and writes nothing.
func (s *Service) Precheck(rq Request, sc owner.Scope, repository string, files []compose.File) (PrecheckOut, error) {
	row, err := s.ResolveRepository(rq, repository)
	if err != nil {
		return PrecheckOut{}, err
	}
	matches, err := s.cfg.Catalog.Precheck(rq.Deadline(wait.ReadSnapshot), sc, row.Value.ID, files)
	return PrecheckOut{Matches: matches}, err
}

// Timestamp is the instant sessions record.
func (s *Service) now() time.Time { return s.cfg.Clock.Now().UTC() }

// frozenClock is a clock that stands still at one instant.
type frozenClock struct {
	clock.Clock
	at time.Time
}

func (f frozenClock) Now() time.Time { return f.at }

// rowOf reads a Repository row by id, with the cutover of the access.View that
// read it.
func (s *Service) rowOf(dl wait.Deadline, rid id.ID) (access.Stamped[storagestore.Repo], error) {
	found, err := s.cfg.Catalog.Repository(s.cfg.Stamper, dl, rid)
	if err != nil {
		return access.Stamped[storagestore.Repo]{}, err
	}
	if !found.Value.Found {
		return access.Stamped[storagestore.Repo]{}, storage.ErrRepositoryNotFound
	}
	return access.Stamped[storagestore.Repo]{Value: found.Value.Repo, Cutover: found.Cutover}, nil
}
