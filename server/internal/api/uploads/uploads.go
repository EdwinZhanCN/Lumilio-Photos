package uploads

import (
	"context"
	"errors"
	"fmt"
	"log"
	"net/http"
	"strings"
	"time"

	"server/internal/api/httpx"
	"server/internal/api/problem"
	"server/internal/ingest/upload"
	filevalidator "server/internal/media/file"
	"server/internal/storage"
	"server/internal/storage/admission"

	"github.com/danielgtaylor/huma/v2"
	"github.com/google/uuid"
)

// Deps are what the upload operations call.
type Deps struct {
	Uploads *upload.Service
}

// Register adds the upload operations to api.
func Register(api huma.API, deps Deps) {
	registerUpload(api, deps)
	registerBatch(api, deps)
	registerSessions(api, deps)
	registerPrecheck(api, deps)
	registerOperations(api, deps)
}

// The upload operations' guards: the setup gate and optional
// authentication; an anonymous upload is owned by no user.
var uploadGuards = []httpx.Guard{httpx.Initialized, httpx.OptionalAuth}

func documented(status int, description string) httpx.Problem {
	return httpx.Problem{Status: status, Description: description}
}

// repositoryProblems document a target Repository the upload cannot use.
var repositoryProblems = []httpx.Problem{
	documented(http.StatusBadRequest, "Invalid repository ID, no repository available, or invalid request"),
	documented(http.StatusNotFound, "Repository not found"),
	documented(http.StatusConflict, "Repository offline, read-only, paused, or refusing uploads"),
	documented(http.StatusInternalServerError, "Internal server error"),
}

// capacityProblems add the capacity refusal to repositoryProblems.
var capacityProblems = append(append([]httpx.Problem(nil), repositoryProblems...),
	documented(http.StatusInsufficientStorage, "Repository volume has insufficient space"))

// The multipart bodies the upload operations read themselves.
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

// callerID names the upload sessions' owner: the caller's user ID, or
// "anonymous".
func callerID(ctx context.Context) string {
	if user, ok := httpx.Principal(ctx); ok {
		return fmt.Sprintf("%d", user.UserID)
	}
	return "anonymous"
}

// repositoryFailure answers a Repository the upload cannot use.
func repositoryFailure(ctx context.Context, err error) error {
	switch {
	case errors.Is(err, upload.ErrInvalidRepositoryID):
		return httpx.Fail(ctx, problem.About(http.StatusBadRequest, err))
	case errors.Is(err, upload.ErrRepositoryNotFound):
		return httpx.Fail(ctx, problem.About(http.StatusNotFound, err))
	case errors.Is(err, storage.ErrRepositoryOffline),
		errors.Is(err, storage.ErrRepositoryBusy),
		errors.Is(err, admission.ErrRepositoryIdentityError),
		errors.Is(err, admission.ErrRepositoryRecoveryRequired),
		errors.Is(err, admission.ErrRepositoryUploadPaused),
		errors.Is(err, admission.ErrRepositoryUploadLowSpace),
		errors.Is(err, storage.ErrRepositoryReadOnly):
		return httpx.Fail(ctx, problem.About(http.StatusConflict, err))
	default:
		return httpx.Fail(ctx, problem.About(http.StatusBadRequest, err))
	}
}

// capacityFailure answers a write the Repository cannot take.
func capacityFailure(ctx context.Context, err error) error {
	var refused *upload.RepositoryError
	switch {
	case errors.As(err, &refused):
		return repositoryFailure(ctx, err)
	case errors.Is(err, storage.ErrRepositoryReadOnly):
		return httpx.Fail(ctx, problem.About(http.StatusConflict, err))
	case errors.Is(err, storage.ErrInsufficientSpace):
		return httpx.Fail(ctx, problem.About(http.StatusInsufficientStorage, err))
	default:
		return httpx.Fail(ctx, problem.About(http.StatusInternalServerError, err))
	}
}

func badRequest(ctx context.Context, err error) error {
	return httpx.Fail(ctx, problem.About(http.StatusBadRequest, err))
}

type uploadInput struct {
	httpx.RequestBody
}

type uploadOutput struct {
	Body UploadResponseDTO
}

func registerUpload(api huma.API, deps Deps) {
	httpx.Register(api, httpx.Operation{
		Method:      http.MethodPost,
		Path:        "/api/v1/assets",
		Summary:     "Upload a single asset",
		Description: "Upload a single photo, video, audio file, or document to the system. The file is staged in a repository and queued for processing.",
		Tags:        []string{"assets"},
		Guards:      uploadGuards,
		Success:     "Upload successful",
		Request:     uploadBody,
		Problems: append(append([]httpx.Problem(nil), capacityProblems...),
			documented(http.StatusUnauthorized, "No signed-in user owns the upload")),
		// The file streams to staging, spilling past 32 MiB to a temporary
		// file; no size or time limit, as before Huma.
		MaxBodyBytes:    -1,
		BodyReadTimeout: -1,
	}, func(ctx context.Context, input *uploadInput) (*uploadOutput, error) {
		release := deps.Uploads.Admit()
		defer release()

		request := input.Request()
		if err := request.ParseMultipartForm(32 << 20); err != nil {
			return nil, badRequest(ctx, err)
		}
		file, header, err := request.FormFile("file")
		if err != nil {
			return nil, badRequest(ctx, errors.New("no file provided"))
		}
		defer file.Close()

		validation := filevalidator.ValidateFile(header.Filename, header.Header.Get("Content-Type"))
		if !validation.Valid {
			return nil, badRequest(ctx, fmt.Errorf("unsupported file type: %s", validation.ErrorReason))
		}
		log.Printf("Validated file %s as %s with canonical MIME %s (RAW: %v)",
			header.Filename, validation.AssetType, validation.MimeType, validation.IsRAW)

		repository, err := deps.Uploads.ResolveRepository(ctx, request.FormValue("repository_id"))
		if err != nil {
			return nil, repositoryFailure(ctx, err)
		}
		if err := deps.Uploads.CheckWriteCapacity(ctx, repository, uint64(max(header.Size, 0))); err != nil {
			return nil, capacityFailure(ctx, err)
		}

		staged, err := deps.Uploads.Stage(ctx, repository, header.Filename, file)
		if err != nil {
			return nil, err
		}
		user, ok := httpx.Principal(ctx)
		if !ok {
			deps.Uploads.Quarantine(ctx, repository, staged.File, "resolve upload owner")
			return nil, httpx.Fail(ctx, problem.About(http.StatusUnauthorized, errors.New("upload owner is unavailable")))
		}
		receiptID, err := deps.Uploads.EnqueueStagingCommit(ctx, repository, int32(user.UserID), staged.File,
			header.Filename, validation.MimeType, staged.Hashes)
		if err != nil {
			log.Printf("Failed to enqueue task: %v", err)
			deps.Uploads.Quarantine(ctx, repository, staged.File, "enqueue ingest task")
			return nil, err
		}
		log.Printf("Ingest receipt %s accepted for file %s in repository %s", receiptID, header.Filename, repository.Name)

		return &uploadOutput{Body: UploadResponseDTO{
			ReceiptID:   receiptID.String(),
			Status:      "processing",
			FileName:    header.Filename,
			Size:        header.Size,
			ContentHash: staged.Hashes.ContentHash,
			Message:     fmt.Sprintf("File received and queued for processing in repository '%s'", repository.Name),
		}}, nil
	})
}

type batchInput struct {
	httpx.RequestBody
	RepositoryID string `query:"repository_id" doc:"Repository UUID (uses default repository if not provided)" example:"550e8400-e29b-41d4-a716-446655440000"`
	Fingerprint  string `header:"X-Upload-Fingerprint" doc:"Client-computed content hash of the file"`
}

type batchOutput struct {
	Body BatchUploadResponseDTO
}

func registerBatch(api huma.API, deps Deps) {
	httpx.Register(api, httpx.Operation{
		Method:      http.MethodPost,
		Path:        "/api/v1/assets/batch",
		Summary:     "Batch upload assets with chunk support",
		Description: "Unified batch upload endpoint that supports both small files and chunked large files. Field names should follow format: single_{session_id} for single files or chunk_{session_id}_{index}_{total} for chunks.",
		Tags:        []string{"assets"},
		Guards:      uploadGuards,
		Success:     "Batch upload completed",
		Request:     batchBody,
		Problems:    repositoryProblems,
		// Parts stream to staging through a 1 MiB buffer; no size or time
		// limit, as before Huma.
		MaxBodyBytes:    -1,
		BodyReadTimeout: -1,
	}, func(ctx context.Context, input *batchInput) (*batchOutput, error) {
		release := deps.Uploads.Admit()
		defer release()

		parts, err := input.Request().MultipartReader()
		if err != nil {
			return nil, badRequest(ctx, err)
		}
		results, err := deps.Uploads.Batch(ctx, upload.BatchRequest{
			RepositoryID: strings.TrimSpace(input.RepositoryID),
			UserID:       callerID(ctx),
			Fingerprint:  input.Fingerprint,
			Parts:        parts,
		})
		var refused *upload.RepositoryError
		switch {
		case errors.As(err, &refused):
			return nil, repositoryFailure(ctx, err)
		case errors.Is(err, upload.ErrInvalidUpload):
			return nil, badRequest(ctx, err)
		case err != nil:
			return nil, err
		}

		response := BatchUploadResponseDTO{Results: make([]BatchUploadResultDTO, 0, len(results))}
		for _, result := range results {
			dto := BatchUploadResultDTO{
				Success:     result.Success,
				SessionID:   result.SessionID,
				FileName:    result.Filename,
				ContentHash: result.ContentHash,
				ReceiptID:   result.ReceiptID,
				Status:      result.Status,
				Size:        result.Size,
				Message:     result.Message,
			}
			if result.Failed {
				reference := problem.NewReference(problem.UploadProcessingFailed, result.Retryable)
				dto.Problem = &reference
			}
			response.Results = append(response.Results, dto)
		}
		if len(response.Results) == 0 {
			// As before: a batch whose sessions all vanished reports null.
			response.Results = nil
		}
		return &batchOutput{Body: response}, nil
	})
}

type configOutput struct {
	Body UploadConfigResponseDTO
}

type createSessionInput struct {
	Body CreateUploadSessionRequestDTO
}

type sessionOutput struct {
	Body UploadSessionResponseDTO
}

type progressInput struct {
	SessionIDs string `query:"session_ids" doc:"Comma-separated session IDs (optional)"`
}

type progressOutput struct {
	Body UploadProgressResponseDTO
}

func registerSessions(api huma.API, deps Deps) {
	httpx.Register(api, httpx.Operation{
		Method:      http.MethodGet,
		Path:        "/api/v1/assets/batch/config",
		Summary:     "Get upload configuration",
		Description: "Get current upload configuration including chunk size and concurrency limits based on system memory",
		Tags:        []string{"assets"},
		Guards:      uploadGuards,
		Success:     "Upload configuration",
	}, func(ctx context.Context, _ *struct{}) (*configOutput, error) {
		config := deps.Uploads.ChunkConfig()
		return &configOutput{Body: UploadConfigResponseDTO{
			ChunkSize:           config.ChunkSize,
			MaxConcurrent:       config.MaxConcurrent,
			MemoryBuffer:        config.MemoryBuffer,
			MergeConcurrency:    config.MergeConcurrency,
			MaxInFlightRequests: config.MaxInFlightRequests,
		}}, nil
	})

	httpx.Register(api, httpx.Operation{
		Method:   http.MethodPost,
		Path:     "/api/v1/assets/batch/sessions",
		Summary:  "Create or resume an upload session",
		Tags:     []string{"assets"},
		Guards:   uploadGuards,
		Success:  "Upload session state",
		Problems: capacityProblems,
	}, func(ctx context.Context, input *createSessionInput) (*sessionOutput, error) {
		request := input.Body
		if request.SessionID != "" {
			if _, err := uuid.Parse(request.SessionID); err != nil {
				return nil, badRequest(ctx, errors.New("session_id must be a UUID"))
			}
		}
		repository, err := deps.Uploads.ResolveRepository(ctx, request.RepositoryID)
		if err != nil {
			return nil, repositoryFailure(ctx, err)
		}
		if err := deps.Uploads.CheckWriteCapacity(ctx, repository, uint64(request.TotalSize)); err != nil {
			return nil, capacityFailure(ctx, err)
		}
		session := deps.Uploads.CreateSession(ctx, repository, callerID(ctx), request.SessionID, request.Filename,
			request.TotalSize, request.TotalChunks, request.ContentType, request.ClientFingerprint)
		return &sessionOutput{Body: UploadSessionResponseDTO{
			SessionID:      session.SessionID,
			Status:         session.Status,
			TotalChunks:    session.TotalChunks,
			ReceivedChunks: session.ReceivedChunks,
			BytesReceived:  session.BytesReceived,
			ReceiptID:      session.ReceiptID,
		}}, nil
	})

	httpx.Register(api, httpx.Operation{
		Method:      http.MethodGet,
		Path:        "/api/v1/assets/batch/progress",
		Summary:     "Get upload progress",
		Description: "Get detailed progress information for upload sessions",
		Tags:        []string{"assets"},
		Guards:      uploadGuards,
		Success:     "Upload progress details",
	}, func(ctx context.Context, input *progressInput) (*progressOutput, error) {
		sessions := deps.Uploads.Sessions()
		caller := callerID(ctx)
		var targets []*upload.UploadSession
		if input.SessionIDs != "" {
			for _, sessionID := range strings.Split(input.SessionIDs, ",") {
				if session, exists := sessions.GetSession(sessionID); exists && session.UserID == caller {
					targets = append(targets, session)
				}
			}
		} else {
			targets = sessions.GetSessionsByUser(caller)
		}

		var bytesDone, bytesTotal int64
		completed := 0
		progress := make([]SessionProgressDTO, len(targets))
		for i, session := range targets {
			fraction, _ := sessions.GetSessionProgress(session.SessionID)
			progress[i] = SessionProgressDTO{
				SessionID:       session.SessionID,
				Filename:        session.Filename,
				Status:          session.Status,
				Progress:        fraction,
				Received:        len(session.ReceivedChunks),
				Total:           session.TotalChunks,
				BytesDone:       session.BytesReceived,
				BytesTotal:      session.TotalSize,
				LastActivity:    session.LastActivity,
				CompletedChunks: append([]int(nil), session.ReceivedChunks...),
			}
			bytesDone += session.BytesReceived
			bytesTotal += session.TotalSize
			if session.Status == "completed" {
				completed++
			}
		}
		overall := 0.0
		if bytesTotal > 0 {
			overall = float64(bytesDone) / float64(bytesTotal)
		}
		return &progressOutput{Body: UploadProgressResponseDTO{
			Sessions: progress,
			Summary: ProgressSummaryDTO{
				TotalSessions:   len(targets),
				ActiveSessions:  sessions.GetActiveSessionCount(),
				CompletedFiles:  completed,
				FailedSessions:  0, // failures are not tracked per session
				OverallProgress: overall,
			},
		}}, nil
	})
}

type precheckInput struct {
	Body UploadPrecheckRequestDTO
}

type precheckOutput struct {
	Body UploadPrecheckResponseDTO
}

func registerPrecheck(api huma.API, deps Deps) {
	httpx.Register(api, httpx.Operation{
		Method:      http.MethodPost,
		Path:        "/api/v1/assets/precheck",
		Summary:     "Precheck uploads against existing content fingerprints",
		Description: "Given client-computed BLAKE3 fingerprints, reports advisory candidates. Candidates must still be uploaded for server-side full-file verification.",
		Tags:        []string{"assets"},
		Guards:      uploadGuards,
		Success:     "Advisory candidates, in request order",
		Problems:    repositoryProblems,
	}, func(ctx context.Context, input *precheckInput) (*precheckOutput, error) {
		files := make([]upload.PrecheckFile, len(input.Body.Files))
		for i, file := range input.Body.Files {
			if file.Size == 0 {
				return nil, badRequest(ctx, fmt.Errorf("files[%d].size is required", i))
			}
			files[i] = upload.PrecheckFile{Hash: file.Hash, Size: file.Size, IsQuick: file.IsQuick, FingerprintVersion: file.FingerprintVersion}
		}
		repository, err := deps.Uploads.ResolveRepository(ctx, input.Body.RepositoryID)
		if err != nil {
			return nil, repositoryFailure(ctx, err)
		}
		matches, err := deps.Uploads.Precheck(ctx, repository.RepoID, files)
		if err != nil {
			return nil, err
		}
		response := UploadPrecheckResponseDTO{Results: make([]UploadPrecheckResultDTO, len(files))}
		for i, file := range files {
			result := UploadPrecheckResultDTO{Hash: file.Hash}
			if match := matches[i]; match != nil {
				result.Candidate = true
				result.AssetID = &match.AssetID
				result.FileName = &match.Filename
				response.DuplicateCount++
			}
			response.Results[i] = result
		}
		return &precheckOutput{Body: response}, nil
	})
}

type operationsInput struct {
	ReceiptIDs string `query:"receipt_ids" required:"true" doc:"Comma-separated catalog receipt IDs, 1 to 100"`
}

type operationsOutput struct {
	Body UploadOperationStatusResponseDTO
}

func registerOperations(api huma.API, deps Deps) {
	httpx.Register(api, httpx.Operation{
		Method:      http.MethodGet,
		Path:        "/api/v1/assets/batch/operations",
		Summary:     "Get upload materialization status",
		Description: "Get ingest receipt state owned by the current caller",
		Tags:        []string{"assets"},
		Guards:      uploadGuards,
		Success:     "Upload materialization status",
		Problems:    []httpx.Problem{documented(http.StatusBadRequest, "Invalid receipt IDs, or no signed-in user")},
	}, func(ctx context.Context, input *operationsInput) (*operationsOutput, error) {
		ids, err := parseReceiptIDs(input.ReceiptIDs)
		if err != nil {
			return nil, badRequest(ctx, err)
		}
		statuses, err := operationStatuses(ctx, deps, ids)
		if err != nil {
			return nil, badRequest(ctx, err)
		}
		return &operationsOutput{Body: UploadOperationStatusResponseDTO{Operations: statuses}}, nil
	})

	httpx.Register(api, httpx.Operation{
		Method:      http.MethodGet,
		Path:        "/api/v1/assets/batch/operations/stream",
		Summary:     "Stream upload materialization status",
		Description: "Server-sent events: an operations event with an UploadOperationStatusResponseDTO every 500 ms, a done event with the last one once every requested receipt is terminal, a heartbeat event every 15 s, and an error event with a Problem Reference when the receipts cannot be read.",
		Tags:        []string{"assets"},
		Guards:      uploadGuards,
		Success:     "SSE stream",
		Stream:      []string{"text/event-stream"},
		Problems:    []httpx.Problem{documented(http.StatusBadRequest, "Invalid receipt IDs")},
	}, func(ctx context.Context, input *operationsInput) (*huma.StreamResponse, error) {
		ids, err := parseReceiptIDs(input.ReceiptIDs)
		if err != nil {
			return nil, badRequest(ctx, err)
		}
		// The stream reads with the operation's context, which carries the
		// caller; the request context of the stream need not.
		return httpx.EventStream(func(r *http.Request, send func(string, any) bool) {
			streamOperations(ctx, r.Context(), deps, ids, send)
		}), nil
	})
}

// streamOperations sends the receipts' state until each is terminal, the
// client leaves, or the state cannot be read.
func streamOperations(caller, request context.Context, deps Deps, ids []uuid.UUID, send func(string, any) bool) {
	ticker := time.NewTicker(500 * time.Millisecond)
	heartbeat := time.NewTicker(15 * time.Second)
	defer ticker.Stop()
	defer heartbeat.Stop()
	for {
		statuses, err := operationStatuses(caller, deps, ids)
		if err != nil {
			send("error", problem.NewReference(problem.UploadProcessingFailed, true))
			return
		}
		response := UploadOperationStatusResponseDTO{Operations: statuses}
		if !send("operations", response) {
			return
		}
		if allTerminal(ids, statuses) {
			send("done", response)
			return
		}
		select {
		case <-request.Done():
			return
		case <-ticker.C:
		case <-heartbeat.C:
			if !send("heartbeat", map[string]int64{"timestamp": time.Now().Unix()}) {
				return
			}
		}
	}
}

func parseReceiptIDs(raw string) ([]uuid.UUID, error) {
	rawIDs := strings.Split(strings.TrimSpace(raw), ",")
	if len(rawIDs) == 0 || len(rawIDs) > 100 || (len(rawIDs) == 1 && strings.TrimSpace(rawIDs[0]) == "") {
		return nil, errors.New("receipt_ids must contain between 1 and 100 IDs")
	}
	ids := make([]uuid.UUID, 0, len(rawIDs))
	for _, rawID := range rawIDs {
		id, err := uuid.Parse(strings.TrimSpace(rawID))
		if err != nil {
			return nil, errors.New("receipt_ids must be UUIDs")
		}
		ids = append(ids, id)
	}
	return ids, nil
}

// operationStatuses reads the caller's receipts of ids.
func operationStatuses(ctx context.Context, deps Deps, ids []uuid.UUID) ([]UploadOperationStatusDTO, error) {
	user, ok := httpx.Principal(ctx)
	if !ok {
		return nil, errors.New("upload owner is unavailable")
	}
	statuses, err := deps.Uploads.OperationStatuses(ctx, ids, int32(user.UserID))
	if err != nil {
		return nil, err
	}
	dtos := make([]UploadOperationStatusDTO, 0, len(statuses))
	for _, status := range statuses {
		dto := UploadOperationStatusDTO{
			ReceiptID: status.ReceiptID,
			FileName:  status.Filename,
			Status:    status.Status,
			Terminal:  status.Terminal(),
			Success:   status.Status == "completed",
		}
		if status.Failed {
			reference := problem.ReferenceFor(problem.UploadProcessingFailed, "receipt:"+status.ReceiptID, true)
			dto.Problem = &reference
		}
		dtos = append(dtos, dto)
	}
	return dtos, nil
}

// allTerminal is true only when every requested receipt is present in
// statuses and terminal: a set the ownership filter shortened must not end
// the stream early.
func allTerminal(requested []uuid.UUID, statuses []UploadOperationStatusDTO) bool {
	if len(requested) == 0 {
		return false
	}
	byID := make(map[string]UploadOperationStatusDTO, len(statuses))
	for _, status := range statuses {
		byID[status.ReceiptID] = status
	}
	for _, id := range requested {
		status, ok := byID[id.String()]
		if !ok || !status.Terminal {
			return false
		}
	}
	return true
}
