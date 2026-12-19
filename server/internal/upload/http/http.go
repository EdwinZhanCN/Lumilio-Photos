// Package http is the HTTP edge of the upload unit: the single upload, the
// batch upload with its chunked sessions, the session and progress routes, the
// precheck, the receipts of accepted uploads and their event stream, registered
// through huma as the old server registered them (DESIGN 9.1, amendment 483;
// legacy: server/internal/api/uploads/uploads.go, types.go). huma has already
// checked the gates of gates.tsv (initialized, optional user), the parameters
// and the JSON bodies. The single upload, the batch, the session, the progress
// and the precheck need a signed-in caller: each handler's first statement is
// Call.RequirePrincipal, so an anonymous caller is refused 401
// auth/authentication-required before any body byte is read and before
// anything is resolved, staged, created or read (DESIGN 9.2, amendment 571).
// The two multipart bodies are read by the handlers themselves through the
// request, under bodyEdge's stall rule alone and with no size limit, as before
// (DESIGN 9.1, amendments 569 and 570). A body that stalls answers 408
// about/request-timeout. A handler maps what it is given to the operations of
// internal/upload/ops and the answers to the contract's DTOs.
package http

import (
	"errors"
	"fmt"
	nethttp "net/http"
	"strings"
	"time"

	"github.com/danielgtaylor/huma/v2"

	"lumilio.dev/server/internal/catalog"
	"lumilio.dev/server/internal/httpapi"
	"lumilio.dev/server/internal/kernel/id"
	"lumilio.dev/server/internal/kernel/owner"
	"lumilio.dev/server/internal/kernel/problem"
	"lumilio.dev/server/internal/kernel/wait"
	"lumilio.dev/server/internal/repofs"
	"lumilio.dev/server/internal/storage"
	"lumilio.dev/server/internal/upload"
	"lumilio.dev/server/internal/upload/compose"
	"lumilio.dev/server/internal/upload/ops"
)

// Reads is what the Read routes ask of the unit: the upload configuration, the
// receipts of the caller on the reader of the request's own read scope, and the
// live sessions. It holds no writer (DESIGN 9.3).
type Reads interface {
	Config() ops.ChunkConfig
	Operations(rd *catalog.Reader, dl wait.Deadline, user owner.UserID, ids []id.ID) ([]upload.Operation, error)
	Progress(user string, ids []string, all bool) ops.Progress
}

// Writes is what the Write routes ask of the unit.
type Writes interface {
	UploadOne(rq ops.Request, in ops.SingleIn) (ops.SingleOut, error)
	Batch(rq ops.Request, req ops.BatchRequest) ([]ops.BatchResult, error)
	CreateSession(rq ops.Request, in ops.CreateIn) (ops.Snapshot, error)
	Precheck(rq ops.Request, sc owner.Scope, repository string, files []compose.File) (ops.PrecheckOut, error)
}

var (
	_ Reads  = (*ops.Reads)(nil)
	_ Writes = (*ops.Service)(nil)
)

var assetTags = []string{"assets"}

// The documented refusals (legacy: uploads.go:39-55).
var (
	repositoryProblems = []httpapi.Problem{
		{Status: nethttp.StatusBadRequest, Description: "Invalid repository ID, no repository available, or invalid request"},
		{Status: nethttp.StatusNotFound, Description: "Repository not found"},
		{Status: nethttp.StatusConflict, Description: "Repository offline, read-only, paused, or refusing uploads"},
		{Status: nethttp.StatusInternalServerError, Description: "Internal server error"},
	}
	capacityProblems = append(append([]httpapi.Problem(nil), repositoryProblems...),
		httpapi.Problem{Status: nethttp.StatusInsufficientStorage, Description: "Repository volume has insufficient space"})
)

// The multipart bodies the upload operations read themselves (legacy:
// uploads.go:57-81).
var (
	uploadBody = &huma.RequestBody{
		Required: true,
		Content: map[string]*huma.MediaType{"multipart/form-data": {Schema: &huma.Schema{
			Type:     huma.TypeObject,
			Required: []string{"file"},
			Properties: map[string]*huma.Schema{
				"file":          {Type: huma.TypeString, Format: "binary", Description: "Asset file to upload"},
				"repository_id": {Type: huma.TypeString, Description: "Repository UUID (uses default repository if not provided)", Examples: []any{"550e8400-e29b-41d4-a716-446655440000"}},
			},
		}}},
	}
	batchBody = &huma.RequestBody{
		Required: true,
		Content: map[string]*huma.MediaType{"multipart/form-data": {Schema: &huma.Schema{
			Type:        huma.TypeObject,
			Description: "One file part per single file, named single_{session_id}, or per chunk, named chunk_{session_id}_{index}_{total}. A repository_id field before the files replaces the query parameter.",
			Properties: map[string]*huma.Schema{
				"repository_id": {Type: huma.TypeString, Description: "Repository UUID (uses default repository if not provided)", Examples: []any{"550e8400-e29b-41d4-a716-446655440000"}},
			},
			AdditionalProperties: &huma.Schema{Type: huma.TypeString, Format: "binary"},
		}}},
	}
)

// stalled is the answer to a body read that failed on bodyEdge's deadline,
// nil for any other failure (DESIGN 9.1, amendments 569 and 570): 408
// about/request-timeout. Each handler asks it first, before any other answer
// to a failed read. On HTTP/1 such a failed read has cancelled the request's
// context, so every c.Deadline has ended: nothing after it waits under one.
func stalled(c *httpapi.Call, err error) error {
	if c.BodyStalled() {
		return problem.Refuse(problem.AboutRequestTimeout, err)
	}
	return nil
}

// Register adds the eight operations to api in the old registration order
// (legacy: uploads.go:28-35): the single upload, the batch, the configuration,
// the sessions, the progress, the precheck, the receipts and their stream.
// Every POST is a write and every GET a read (DESIGN 9.3).
func Register(api *httpapi.API, reads Reads, writes Writes) {
	httpapi.Register(api, httpapi.Operation{
		Method:      nethttp.MethodPost,
		Path:        "/api/v1/assets",
		Summary:     "Upload a single asset",
		Description: "Upload a single photo, video, audio file, or document to the system. The file is staged in a repository and queued for processing.",
		Tags:        assetTags,
		Access:      httpapi.Write,
		Success:     "Upload successful",
		Request:     uploadBody,
		Problems: append(append([]httpapi.Problem(nil), capacityProblems...),
			httpapi.Problem{Status: nethttp.StatusUnauthorized, Description: "No signed-in user owns the upload"}),
		// The file streams to staging, spilling past 32 MiB to a temporary
		// file; no size limit, as before huma. An anonymous caller is refused
		// before the body is read (DESIGN 9.2, amendment 571). The body is
		// read under bodyEdge's stall rule alone (DESIGN 9.1, amendments 569
		// and 570): BodyReadTimeout stays 0.
		MaxBodyBytes: -1,
	}, write(writes, uploadOne))
	httpapi.Register(api, httpapi.Operation{
		Method:      nethttp.MethodPost,
		Path:        "/api/v1/assets/batch",
		Summary:     "Batch upload assets with chunk support",
		Description: "Unified batch upload endpoint that supports both small files and chunked large files. Field names should follow format: single_{session_id} for single files or chunk_{session_id}_{index}_{total} for chunks.",
		Tags:        assetTags,
		Access:      httpapi.Write,
		Success:     "Batch upload completed",
		Request:     batchBody,
		Problems:    repositoryProblems,
		// Parts stream to staging through a 1 MiB buffer; no size limit, as
		// before huma. An anonymous caller is refused before the body is
		// read (DESIGN 9.2, amendment 571). The body is read under bodyEdge's
		// stall rule alone (DESIGN 9.1, amendments 569 and 570):
		// BodyReadTimeout stays 0.
		MaxBodyBytes: -1,
	}, write(writes, batch))
	httpapi.Register(api, httpapi.Operation{
		Method:      nethttp.MethodGet,
		Path:        "/api/v1/assets/batch/config",
		Summary:     "Get upload configuration",
		Description: "Get current upload configuration including chunk size and concurrency limits based on system memory",
		Tags:        assetTags,
		Access:      httpapi.Read,
		Success:     "Upload configuration",
	}, read(reads, config))
	httpapi.Register(api, httpapi.Operation{
		Method:   nethttp.MethodPost,
		Path:     "/api/v1/assets/batch/sessions",
		Summary:  "Create or resume an upload session",
		Tags:     assetTags,
		Access:   httpapi.Write,
		Success:  "Upload session state",
		Problems: capacityProblems,
	}, write(writes, createSession))
	httpapi.Register(api, httpapi.Operation{
		Method:      nethttp.MethodGet,
		Path:        "/api/v1/assets/batch/progress",
		Summary:     "Get upload progress",
		Description: "Get detailed progress information for upload sessions",
		Tags:        assetTags,
		Access:      httpapi.Read,
		Success:     "Upload progress details",
	}, read(reads, progress))
	httpapi.Register(api, httpapi.Operation{
		Method:      nethttp.MethodPost,
		Path:        "/api/v1/assets/precheck",
		Summary:     "Precheck uploads against existing content fingerprints",
		Description: "Given client-computed BLAKE3 fingerprints, reports advisory candidates. Candidates must still be uploaded for server-side full-file verification.",
		Tags:        assetTags,
		Access:      httpapi.Write,
		Success:     "Advisory candidates, in request order",
		Problems:    repositoryProblems,
	}, write(writes, precheck))
	httpapi.Register(api, httpapi.Operation{
		Method:      nethttp.MethodGet,
		Path:        "/api/v1/assets/batch/operations",
		Summary:     "Get upload materialization status",
		Description: "Get ingest receipt state owned by the current caller",
		Tags:        assetTags,
		Access:      httpapi.Read,
		Success:     "Upload materialization status",
		Problems:    []httpapi.Problem{{Status: nethttp.StatusBadRequest, Description: "Invalid receipt IDs, or no signed-in user"}},
	}, read(reads, operations))
	httpapi.Register(api, httpapi.Operation{
		Method:      nethttp.MethodGet,
		Path:        "/api/v1/assets/batch/operations/stream",
		Summary:     "Stream upload materialization status",
		Description: "Server-sent events: an operations event with an UploadOperationStatusResponseDTO every 500 ms, a done event with the last one once every requested receipt is terminal, a heartbeat event every 15 s, and an error event with a Problem Reference when the receipts cannot be read.",
		Tags:        assetTags,
		Access:      httpapi.Read,
		Success:     "SSE stream",
		Stream:      []string{"text/event-stream"},
		Problems:    []httpapi.Problem{{Status: nethttp.StatusBadRequest, Description: "Invalid receipt IDs"}},
	}, read(reads, operationsStream))
}

func read[I, O any](reads Reads, f func(Reads, *httpapi.Call, *I) (*O, error)) func(*httpapi.Call, *I) (*O, error) {
	return func(c *httpapi.Call, in *I) (*O, error) { return f(reads, c, in) }
}

func write[I, O any](writes Writes, f func(Writes, *httpapi.Call, *I) (*O, error)) func(*httpapi.Call, *I) (*O, error) {
	return func(c *httpapi.Call, in *I) (*O, error) { return f(writes, c, in) }
}

// ---- inputs and outputs (legacy: uploads.go:124-130, 212-221, 279-298,
// 438-444, 491-497) ----

// UploadInput carries nothing huma reads: the multipart body is the
// handler's, through the request.
type UploadInput struct{}

// UploadOutput is the accepted single upload.
type UploadOutput struct{ Body UploadResponseDTO }

// BatchInput is the target Repository and the client's fingerprint; the
// multipart body is the handler's.
type BatchInput struct {
	RepositoryID string `query:"repository_id" doc:"Repository UUID (uses default repository if not provided)" example:"550e8400-e29b-41d4-a716-446655440000"`
	Fingerprint  string `header:"X-Upload-Fingerprint" doc:"Client-computed content hash of the file"`
}

// BatchOutput is the parts' results.
type BatchOutput struct{ Body BatchUploadResponseDTO }

// ConfigOutput is the upload configuration.
type ConfigOutput struct{ Body UploadConfigResponseDTO }

// CreateSessionInput is the session to create or resume.
type CreateSessionInput struct{ Body CreateUploadSessionRequestDTO }

// SessionOutput is the session's state.
type SessionOutput struct{ Body UploadSessionResponseDTO }

// ProgressInput names the sessions to report, all of the caller's when empty.
type ProgressInput struct {
	SessionIDs string `query:"session_ids" doc:"Comma-separated session IDs (optional)"`
}

// ProgressOutput is the sessions' progress.
type ProgressOutput struct{ Body UploadProgressResponseDTO }

// PrecheckInput is the fingerprints to check.
type PrecheckInput struct{ Body UploadPrecheckRequestDTO }

// PrecheckOutput is the advisory candidates.
type PrecheckOutput struct{ Body UploadPrecheckResponseDTO }

// OperationsInput names the receipts; parseReceiptIDs checks them.
type OperationsInput struct {
	ReceiptIDs string `query:"receipt_ids" required:"true" doc:"Comma-separated catalog receipt IDs, 1 to 100"`
}

// OperationsOutput is the receipts' state.
type OperationsOutput struct {
	Body UploadOperationStatusResponseDTO
}

// fail is the refusal an upload operation's error is (legacy: repositoryFailure,
// capacityFailure and the transport's Normalize): a Repository under a barrier
// is repository/busy whatever else it was, an invalid or unknown target is 400
// or 404, a Repository that refuses uploads 409, no space 507.
func fail(err error) error {
	var refusal problem.Refusal
	var repository *ops.RepositoryError
	switch {
	case err == nil:
		return nil
	case errors.As(err, &refusal):
		return err
	case errors.Is(err, repofs.ErrBusy), errors.Is(err, storage.ErrRepositoryBusy), errors.Is(err, upload.ErrBusy):
		return problem.Refuse(problem.RepositoryBusy, err)
	case errors.As(err, &repository):
		return repositoryFailure(repository.Err)
	case errors.Is(err, ops.ErrInvalidUpload):
		return problem.Refuse(problem.AboutBadRequest, err)
	case errors.Is(err, ops.ErrNoOwner):
		return problem.Refuse(problem.AboutUnauthorized, err)
	case errors.Is(err, storage.ErrInsufficientSpace):
		return problem.Refuse(problem.AboutInsufficientStorage, err)
	case errors.Is(err, storage.ErrRepositoryReadOnly):
		return problem.Refuse(problem.AboutConflict, err)
	}
	return err
}

// repositoryFailure answers a Repository the upload cannot use.
func repositoryFailure(err error) error {
	switch {
	case errors.Is(err, ops.ErrRepositoryNotFound), errors.Is(err, storage.ErrRepositoryNotFound):
		return problem.Refuse(problem.AboutNotFound, err)
	case errors.Is(err, storage.ErrRepositoryOffline), errors.Is(err, storage.ErrRepositoryIdentityError),
		errors.Is(err, storage.ErrRepositoryRecoveryRequired), errors.Is(err, storage.ErrRepositoryUploadPaused),
		errors.Is(err, storage.ErrRepositoryUploadLowSpace), errors.Is(err, storage.ErrRepositoryReadOnly):
		return problem.Refuse(problem.AboutConflict, err)
	}
	return problem.Refuse(problem.AboutBadRequest, err)
}

func badRequest(err error) error { return problem.Refuse(problem.AboutBadRequest, err) }

// ---- single upload ----

// UploadResponseDTO is the contract's UploadResponseDTO.
type UploadResponseDTO struct {
	ReceiptID   string `json:"receipt_id" example:"21a0a629-7329-4623-9f0c-a53b99878edc"`
	Status      string `json:"status" example:"processing"`
	FileName    string `json:"file_name" example:"photo.jpg"`
	Size        int64  `json:"size" example:"1048576"`
	ContentHash string `json:"content_hash" example:"abcd1234567890"`
	Message     string `json:"message" example:"File received and queued for processing"`
}

// formMemory is how much of a form is held in memory before it spills to a
// temporary file (legacy: ParseMultipartForm(32 << 20)).
const formMemory = 32 << 20

// TODO(port): the old service bounded the upload requests at once to 32 (a slot
// channel, Service.Admit, taken by the single and the batch upload and waited
// for with no bound). No wait of that kind is on the closed list of budgets
// (DESIGN 6.5), so the requests here are not counted; the memory of a request is
// one 1 MiB segment, and a form that is read whole spills to disk past 32 MiB.
func uploadOne(svc Writes, c *httpapi.Call, _ *UploadInput) (*UploadOutput, error) {
	p, err := c.RequirePrincipal()
	if err != nil {
		return nil, err
	}
	r := c.R
	if err := r.ParseMultipartForm(formMemory); err != nil {
		if refusal := stalled(c, err); refusal != nil {
			// Nothing was staged: UploadOne is not called and ReadForm
			// removed its own temporary files (mime/multipart
			// formdata.go:76), so no cleanup waits (DESIGN 9.1).
			return nil, refusal
		}
		return nil, badRequest(err)
	}
	defer func() {
		if r.MultipartForm != nil {
			_ = r.MultipartForm.RemoveAll()
		}
	}()
	file, header, err := r.FormFile("file")
	if err != nil {
		return nil, badRequest(errors.New("no file provided"))
	}
	defer func() { _ = file.Close() }()
	out, err := svc.UploadOne(c, ops.SingleIn{
		Repository: r.FormValue("repository_id"), Filename: header.Filename, Size: max(header.Size, 0), Body: file, User: p.User,
	})
	if err != nil {
		return nil, fail(err)
	}
	return &UploadOutput{Body: UploadResponseDTO{
		ReceiptID: out.Receipt.String(), Status: "processing", FileName: out.Filename, Size: header.Size, ContentHash: out.ContentHash,
		Message: fmt.Sprintf("File received and queued for processing in repository '%s'", out.Repository),
	}}, nil
}

// ---- batch upload ----

// ProblemReferenceDTO is a Problem reference: here always
// upload/processing-failed's (legacy: api/problem/problem.go:483-495).
type ProblemReferenceDTO struct {
	Type      string `json:"type"`
	Instance  string `json:"instance"`
	Retryable bool   `json:"retryable"`
}

// Schema documents the reference as the contract's ProblemReference union,
// as the old Reference did (legacy: api/problem/problem.go:491-495).
func (ProblemReferenceDTO) Schema(huma.Registry) *huma.Schema {
	return &huma.Schema{Ref: "#/components/schemas/ProblemReference"}
}

// referenceOf is the reference to an accepted upload that failed: the type of
// upload/processing-failed and an instance, derived from the operation when it
// has an identity (legacy: problem.NewReference, ReferenceFor).
func referenceOf(retryable bool, operation string) *ProblemReferenceDTO {
	row, _ := problem.Lookup(problem.UploadProcessingFailed)
	instance := problem.Instance(id.Random().New())
	if operation != "" {
		instance = problem.StableInstance(problem.UploadProcessingFailed, operation)
	}
	return &ProblemReferenceDTO{Type: row.Type, Instance: instance, Retryable: retryable}
}

// BatchUploadResultDTO is the contract's BatchUploadResultDTO.
type BatchUploadResultDTO struct {
	Success     bool                 `json:"success"`
	SessionID   string               `json:"session_id,omitempty"`
	FileName    string               `json:"file_name,omitempty"`
	ContentHash string               `json:"content_hash"`
	ReceiptID   *string              `json:"receipt_id,omitempty"`
	Status      *string              `json:"status,omitempty"`
	Size        *int64               `json:"size,omitempty"`
	Message     *string              `json:"message,omitempty"`
	Problem     *ProblemReferenceDTO `json:"problem,omitempty"`
}

// BatchUploadResponseDTO is the contract's BatchUploadResponseDTO. A batch whose
// sessions all vanished reports null, as the old handler set it on purpose
// (legacy: server/internal/api/uploads/uploads.go:280-283), so Results is a
// plain slice, not an httpapi.List: one of 9.1's three counted exceptions to
// INV-73 (amendment 523).
type BatchUploadResponseDTO struct {
	Results []BatchUploadResultDTO `json:"results"`
}

func batch(svc Writes, c *httpapi.Call, in *BatchInput) (*BatchOutput, error) {
	p, err := c.RequirePrincipal()
	if err != nil {
		return nil, err
	}
	parts, err := c.R.MultipartReader()
	if err != nil {
		return nil, badRequest(err)
	}
	results, err := svc.Batch(c, ops.BatchRequest{
		Repository: strings.TrimSpace(in.RepositoryID), User: ops.User(p.User), Fingerprint: in.Fingerprint, Parts: parts,
	})
	if err != nil {
		if refusal := stalled(c, err); refusal != nil {
			// The part being staged was removed (repofs RemoveStaged) and its
			// claim released in memory, neither waited; the parts recorded
			// before it stay, as after any other failed read (DESIGN 9.1).
			return nil, refusal
		}
	}
	if err != nil {
		return nil, fail(err)
	}
	var out BatchUploadResponseDTO
	for _, r := range results {
		dto := BatchUploadResultDTO{
			Success: r.Success, SessionID: r.SessionID, FileName: r.Filename, ContentHash: r.ContentHash,
			ReceiptID: r.ReceiptID, Status: r.Status, Size: r.Size, Message: r.Message,
		}
		if r.Failed {
			dto.Problem = referenceOf(r.Retryable, "")
		}
		out.Results = append(out.Results, dto)
	}
	return &BatchOutput{Body: out}, nil
}

// ---- configuration, sessions and progress ----

// UploadConfigResponseDTO is the contract's UploadConfigResponseDTO.
type UploadConfigResponseDTO struct {
	ChunkSize           int64 `json:"chunk_size"`
	MaxConcurrent       int   `json:"max_concurrent"`
	MemoryBuffer        int64 `json:"memory_buffer"`
	MergeConcurrency    int   `json:"merge_concurrency"`
	MaxInFlightRequests int   `json:"max_in_flight_requests"`
}

func config(svc Reads, _ *httpapi.Call, _ *struct{}) (*ConfigOutput, error) {
	k := svc.Config()
	return &ConfigOutput{Body: UploadConfigResponseDTO{
		ChunkSize: k.ChunkSize, MaxConcurrent: k.MaxConcurrent, MemoryBuffer: k.MemoryBuffer,
		MergeConcurrency: k.MergeConcurrency, MaxInFlightRequests: k.MaxInFlightRequests,
	}}, nil
}

// CreateUploadSessionRequestDTO creates or resumes a chunked upload session.
// An empty session ID lets the server choose one; a non-empty one must be a
// UUID (legacy: types.go CreateUploadSessionRequestDTO).
type CreateUploadSessionRequestDTO struct {
	SessionID         string `json:"session_id,omitempty"`
	Filename          string `json:"filename" minLength:"1"`
	TotalSize         int64  `json:"total_size" minimum:"1"`
	TotalChunks       int    `json:"total_chunks" minimum:"1"`
	ContentType       string `json:"content_type,omitempty"`
	RepositoryID      string `json:"repository_id,omitempty"`
	ClientFingerprint string `json:"client_fingerprint,omitempty"`
}

// UploadSessionResponseDTO is the contract's UploadSessionResponseDTO;
// received_chunks is null while none is received, as the old handler copied the
// session's slice (legacy: server/internal/api/uploads/uploads.go:356) that
// cloneSession rebuilds from nil
// (server/internal/ingest/upload/session_manager.go:334) and the recordings show
// (judge/recordings/upload-batch-chunked.json). It is a plain slice, not an
// httpapi.List: one of 9.1's three counted exceptions to INV-73 (amendment
// 523).
type UploadSessionResponseDTO struct {
	SessionID      string  `json:"session_id"`
	Status         string  `json:"status"`
	TotalChunks    int     `json:"total_chunks"`
	ReceivedChunks []int   `json:"received_chunks"`
	BytesReceived  int64   `json:"bytes_received"`
	ReceiptID      *string `json:"receipt_id,omitempty"`
}

func createSession(svc Writes, c *httpapi.Call, in *CreateSessionInput) (*SessionOutput, error) {
	p, err := c.RequirePrincipal()
	if err != nil {
		return nil, err
	}
	body := in.Body
	snap, err := svc.CreateSession(c, ops.CreateIn{
		ID: body.SessionID, Repository: body.RepositoryID, User: ops.User(p.User), Filename: body.Filename,
		TotalSize: body.TotalSize, TotalChunks: body.TotalChunks, ContentType: body.ContentType, Fingerprint: body.ClientFingerprint,
	})
	if err != nil {
		return nil, fail(err)
	}
	return &SessionOutput{Body: UploadSessionResponseDTO{
		SessionID: snap.ID, Status: snap.Status(), TotalChunks: snap.TotalChunks, ReceivedChunks: append([]int(nil), snap.Received...),
		BytesReceived: snap.BytesReceived,
	}}, nil
}

// SessionProgressDTO is the contract's SessionProgressDTO. completed_chunks is
// a copy of the received indexes, null while none is received, as the old
// handler built it (legacy: server/internal/api/uploads/uploads.go:399) and the
// recordings show (judge/recordings/upload-batch-chunked.json). It is a plain
// slice, not an httpapi.List: one of 9.1's three counted exceptions to INV-73
// (amendment 523).
type SessionProgressDTO struct {
	SessionID       string    `json:"session_id"`
	Filename        string    `json:"filename"`
	Status          string    `json:"status"`
	Progress        float64   `json:"progress"`
	Received        int       `json:"received_chunks"`
	Total           int       `json:"total_chunks"`
	BytesDone       int64     `json:"bytes_done"`
	BytesTotal      int64     `json:"bytes_total"`
	LastActivity    time.Time `json:"last_activity"`
	CompletedChunks []int     `json:"completed_chunks"`
}

// ProgressSummaryDTO is the contract's ProgressSummaryDTO.
type ProgressSummaryDTO struct {
	TotalSessions   int     `json:"total_sessions"`
	ActiveSessions  int     `json:"active_sessions"`
	CompletedFiles  int     `json:"completed_files"`
	FailedSessions  int     `json:"failed_sessions"`
	OverallProgress float64 `json:"overall_progress"`
}

// UploadProgressResponseDTO is the contract's UploadProgressResponseDTO.
type UploadProgressResponseDTO struct {
	Sessions httpapi.List[SessionProgressDTO] `json:"sessions"`
	Summary  ProgressSummaryDTO               `json:"summary"`
}

func progress(svc Reads, c *httpapi.Call, in *ProgressInput) (*ProgressOutput, error) {
	caller, err := c.RequirePrincipal()
	if err != nil {
		return nil, err
	}
	raw := in.SessionIDs
	var ids []string
	if raw != "" {
		// A session is found by the text it was created under (legacy:
		// uploads.go:375-390); a text that names none is left out.
		ids = strings.Split(raw, ",")
	}
	// The caller's own sessions, an administrator's too (DESIGN 9.2, amendment
	// 571): the session memory is not an owner table.
	p := svc.Progress(ops.User(caller.User), ids, raw == "")
	out := UploadProgressResponseDTO{Sessions: make([]SessionProgressDTO, len(p.Sessions))}
	var done, total int64
	for i, s := range p.Sessions {
		out.Sessions[i] = SessionProgressDTO{
			SessionID: s.ID, Filename: s.Filename, Status: s.Status(), Progress: s.Progress(), Received: len(s.Received),
			Total: s.TotalChunks, BytesDone: s.BytesReceived, BytesTotal: s.TotalSize, LastActivity: s.Last,
			CompletedChunks: append([]int(nil), s.Received...),
		}
		done += s.BytesReceived
		total += s.TotalSize
	}
	overall := 0.0
	if total > 0 {
		overall = float64(done) / float64(total)
	}
	out.Summary = ProgressSummaryDTO{TotalSessions: len(p.Sessions), ActiveSessions: p.Active, OverallProgress: overall}
	return &ProgressOutput{Body: out}, nil
}

// ---- precheck ----

// UploadPrecheckFileDTO is the contract's UploadPrecheckFileDTO.
type UploadPrecheckFileDTO struct {
	Hash               string  `json:"hash" minLength:"1" example:"abcd1234567890"`
	Size               int64   `json:"size" example:"1048576"`
	IsQuick            bool    `json:"is_quick" required:"false" example:"true"`
	FingerprintVersion *string `json:"fingerprint_version,omitempty" example:"blake3-size-first-last-1m-v1"`
}

// UploadPrecheckRequestDTO is the contract's UploadPrecheckRequestDTO.
type UploadPrecheckRequestDTO struct {
	// RepositoryID is optional; the primary Repository is used when it is
	// empty, as for the uploads.
	RepositoryID string                  `json:"repository_id,omitempty" doc:"Target Repository ID; the primary Repository when empty" example:"550e8400-e29b-41d4-a716-446655440000"`
	Files        []UploadPrecheckFileDTO `json:"files" minItems:"1"`
}

// UploadPrecheckResultDTO is the contract's UploadPrecheckResultDTO.
type UploadPrecheckResultDTO struct {
	Hash      string  `json:"hash" example:"abcd1234567890"`
	Duplicate bool    `json:"duplicate" example:"true"`
	Candidate bool    `json:"candidate" example:"true"`
	AssetID   *string `json:"asset_id,omitempty" example:"550e8400-e29b-41d4-a716-446655440000"`
	FileName  *string `json:"file_name,omitempty" example:"photo.jpg"`
}

// UploadPrecheckResponseDTO is the contract's UploadPrecheckResponseDTO.
type UploadPrecheckResponseDTO struct {
	Results        httpapi.List[UploadPrecheckResultDTO] `json:"results"`
	DuplicateCount int                                   `json:"duplicate_count" example:"3"`
}

func precheck(svc Writes, c *httpapi.Call, in *PrecheckInput) (*PrecheckOutput, error) {
	p, err := c.RequirePrincipal()
	if err != nil {
		return nil, err
	}
	body := in.Body
	files := make([]compose.File, len(body.Files))
	for i, f := range body.Files {
		if f.Size == 0 {
			return nil, badRequest(fmt.Errorf("files[%d].size is required", i))
		}
		files[i] = compose.File{Hash: f.Hash, Size: f.Size, IsQuick: f.IsQuick, FingerprintVersion: f.FingerprintVersion}
	}
	// The caller's own Assets only, an administrator's too, never
	// Principal.Scope(): an upload binds in its uploader's own partition
	// (INV-09), so another owner's Asset is no duplicate of it (DESIGN 6.3,
	// amendment 571, B-571a).
	res, err := svc.Precheck(c, owner.Of(p.User), body.RepositoryID, files)
	if err != nil {
		return nil, fail(err)
	}
	out := UploadPrecheckResponseDTO{Results: make([]UploadPrecheckResultDTO, len(files))}
	for i, f := range files {
		r := UploadPrecheckResultDTO{Hash: f.Hash}
		if m := res.Matches[i]; m != nil {
			r.Candidate = true
			asset, name := m.AssetID, m.Filename
			r.AssetID, r.FileName = &asset, &name
			out.DuplicateCount++
		}
		out.Results[i] = r
	}
	return &PrecheckOutput{Body: out}, nil
}
