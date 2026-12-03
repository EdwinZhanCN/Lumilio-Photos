package uploads

import (
	"time"

	"server/internal/api/problem"
)

// UploadResponseDTO represents the response structure for file upload
type UploadResponseDTO struct {
	ReceiptID   string `json:"receipt_id" example:"21a0a629-7329-4623-9f0c-a53b99878edc"`
	Status      string `json:"status" example:"processing"`
	FileName    string `json:"file_name" example:"photo.jpg"`
	Size        int64  `json:"size" example:"1048576"`
	ContentHash string `json:"content_hash" example:"abcd1234567890"`
	Message     string `json:"message" example:"File received and queued for processing"`
}

// BatchUploadResponseDTO represents the response structure for batch upload
type BatchUploadResponseDTO struct {
	Results []BatchUploadResultDTO `json:"results"`
}

// BatchUploadResultDTO represents a single result in a batch upload
type BatchUploadResultDTO struct {
	Success     bool               `json:"success"`
	SessionID   string             `json:"session_id,omitempty"`
	FileName    string             `json:"file_name,omitempty"`
	ContentHash string             `json:"content_hash"`
	ReceiptID   *string            `json:"receipt_id,omitempty"`
	Status      *string            `json:"status,omitempty"`
	Size        *int64             `json:"size,omitempty"`
	Message     *string            `json:"message,omitempty"`
	Problem     *problem.Reference `json:"problem,omitempty"`
}

// UploadPrecheckFileDTO is one candidate file in an upload precheck request.
// Hash is the client-computed BLAKE3 fingerprint, which for files over 100 MiB
// is the quick hash (little-endian size plus the first and last 1 MiB chunk).
// Size is matched alongside the hash so a quick-hash fingerprint cannot alias a
// file of a different length; it must not be zero.
type UploadPrecheckFileDTO struct {
	Hash               string  `json:"hash" minLength:"1" example:"abcd1234567890"`
	Size               int64   `json:"size" example:"1048576"`
	IsQuick            bool    `json:"is_quick" required:"false" example:"true"`
	FingerprintVersion *string `json:"fingerprint_version,omitempty" example:"blake3-size-first-last-1m-v1"`
}

// UploadPrecheckRequestDTO is the body for POST /assets/precheck.
type UploadPrecheckRequestDTO struct {
	// RepositoryID is optional; the primary repository is used when it is empty,
	// mirroring the upload endpoints.
	RepositoryID string                  `json:"repository_id,omitempty" doc:"Target Repository ID; the primary Repository when empty" example:"550e8400-e29b-41d4-a716-446655440000"`
	Files        []UploadPrecheckFileDTO `json:"files" minItems:"1"`
}

// UploadPrecheckResultDTO reports possible existing content. Candidate is only
// a preflight hint; Duplicate remains false until server-side full-file
// verification and must never cause the client to skip transport.
type UploadPrecheckResultDTO struct {
	Hash      string  `json:"hash" example:"abcd1234567890"`
	Duplicate bool    `json:"duplicate" example:"true"`
	Candidate bool    `json:"candidate" example:"true"`
	AssetID   *string `json:"asset_id,omitempty" example:"550e8400-e29b-41d4-a716-446655440000"`
	FileName  *string `json:"file_name,omitempty" example:"photo.jpg"`
}

// UploadPrecheckResponseDTO is the response for POST /assets/precheck.
type UploadPrecheckResponseDTO struct {
	Results        []UploadPrecheckResultDTO `json:"results"`
	DuplicateCount int                       `json:"duplicate_count" example:"3"`
}

// UploadConfigResponseDTO represents the response structure for upload configuration
type UploadConfigResponseDTO struct {
	ChunkSize           int64 `json:"chunk_size"`
	MaxConcurrent       int   `json:"max_concurrent"`
	MemoryBuffer        int64 `json:"memory_buffer"`
	MergeConcurrency    int   `json:"merge_concurrency"`
	MaxInFlightRequests int   `json:"max_in_flight_requests"`
}

// CreateUploadSessionRequestDTO creates or resumes a chunked upload session.
// An empty session ID lets the Server choose one; a non-empty one must be a
// UUID.
type CreateUploadSessionRequestDTO struct {
	SessionID         string `json:"session_id,omitempty"`
	Filename          string `json:"filename" minLength:"1"`
	TotalSize         int64  `json:"total_size" minimum:"1"`
	TotalChunks       int    `json:"total_chunks" minimum:"1"`
	ContentType       string `json:"content_type,omitempty"`
	RepositoryID      string `json:"repository_id,omitempty"`
	ClientFingerprint string `json:"client_fingerprint,omitempty"`
}

// UploadSessionResponseDTO is the state of a chunked upload session.
type UploadSessionResponseDTO struct {
	SessionID      string  `json:"session_id"`
	Status         string  `json:"status"`
	TotalChunks    int     `json:"total_chunks"`
	ReceivedChunks []int   `json:"received_chunks"`
	BytesReceived  int64   `json:"bytes_received"`
	ReceiptID      *string `json:"receipt_id,omitempty"`
}

// SessionProgressDTO represents progress information for an upload session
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

// ProgressSummaryDTO represents summary information for all upload sessions
type ProgressSummaryDTO struct {
	TotalSessions   int     `json:"total_sessions"`
	ActiveSessions  int     `json:"active_sessions"`
	CompletedFiles  int     `json:"completed_files"`
	FailedSessions  int     `json:"failed_sessions"`
	OverallProgress float64 `json:"overall_progress"`
}

// UploadProgressResponseDTO represents the response structure for upload progress
type UploadProgressResponseDTO struct {
	Sessions []SessionProgressDTO `json:"sessions"`
	Summary  ProgressSummaryDTO   `json:"summary"`
}

// UploadOperationStatusDTO reports catalog-owned ingest receipt state. It is
// independent of the disposable queue database.
type UploadOperationStatusDTO struct {
	ReceiptID string             `json:"receipt_id" example:"21a0a629-7329-4623-9f0c-a53b99878edc"`
	FileName  string             `json:"file_name" example:"photo.jpg"`
	Status    string             `json:"status" example:"completed"`
	Terminal  bool               `json:"terminal" example:"true"`
	Success   bool               `json:"success" example:"true"`
	Problem   *problem.Reference `json:"problem,omitempty"`
}

// UploadOperationStatusResponseDTO is the ingest state of the requested
// uploads the caller owns.
type UploadOperationStatusResponseDTO struct {
	Operations []UploadOperationStatusDTO `json:"operations"`
}
