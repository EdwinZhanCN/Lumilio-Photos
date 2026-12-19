// Package http is the HTTP edge of the scan service unit: the five operations
// of a Repository's verifications (a scan is a verification run: request, read
// by operation id, latest, history and cancel), registered through huma as the
// old server registered them (DESIGN 9.1, amendment 483; legacy:
// server/internal/api/storage/verifications.go). huma has already checked the
// gates of gates.tsv (signed in, administrator, initialized) and the
// parameters; a handler maps what it is given to the operations of
// internal/scan/ops and the answers to the contract's DTOs and Problems.
package http

import (
	"errors"
	nethttp "net/http"
	"time"

	"github.com/danielgtaylor/huma/v2"

	"lumilio.dev/server/internal/catalog"
	"lumilio.dev/server/internal/httpapi"
	"lumilio.dev/server/internal/kernel/id"
	"lumilio.dev/server/internal/kernel/owner"
	"lumilio.dev/server/internal/kernel/problem"
	"lumilio.dev/server/internal/kernel/wait"
	"lumilio.dev/server/internal/scan"
	"lumilio.dev/server/internal/scan/ops"
)

// Reads is what the Read operations ask of the unit, on the request's own
// reader. It holds no writer (DESIGN 9.3).
type Reads interface {
	Get(r *catalog.Reader, dl wait.Deadline, repository, operation string) (scan.Scan, error)
	Latest(r *catalog.Reader, dl wait.Deadline, repository string) (scan.Scan, error)
	List(r *catalog.Reader, dl wait.Deadline, repository string, limit, offset int64) ([]scan.Scan, error)
}

// Writes is what the Write operations ask of the unit.
type Writes interface {
	Queue(rq ops.Request, repository string, user owner.UserID) (ops.Queued, error)
	Cancel(rq ops.Request, repository, operation string) (scan.Scan, error)
}

var (
	_ Reads  = (*ops.Reads)(nil)
	_ Writes = (*ops.Service)(nil)
)

var repoTags = []string{"repositories"}

// Register adds the five operations to api, in the old registration order
// (legacy: verifications.go:35-145). The reads are Read operations; the
// request and the cancel write.
func Register(api *httpapi.API, reads Reads, writes Writes) {
	httpapi.Register(api, httpapi.Operation{
		Method:      nethttp.MethodPost,
		Path:        "/api/v1/storage/repositories/{id}/verifications",
		Summary:     "Queue repository scan",
		Description: "Queue a full scan of a repository. A request joins a scan that is already queued.",
		Tags:        repoTags,
		Access:      httpapi.Write,
		Success:     "Repository scan queued successfully",
		Problems: []httpapi.Problem{
			{Status: nethttp.StatusBadRequest, Description: "Invalid request"},
			{Status: nethttp.StatusUnauthorized, Description: "Unauthorized"},
			{Status: nethttp.StatusForbidden, Description: "Forbidden"},
		},
	}, write(writes, queue))
	httpapi.Register(api, httpapi.Operation{
		Method:      nethttp.MethodGet,
		Path:        "/api/v1/storage/repositories/{id}/verifications/latest",
		Summary:     "Get latest repository scan",
		Description: "Return the latest scan run for a repository.",
		Tags:        repoTags,
		Access:      httpapi.Read,
		Success:     "Latest repository scan retrieved successfully",
		Problems:    []httpapi.Problem{{Status: nethttp.StatusNotFound, Description: "No scan run found"}},
	}, read(reads, latest))
	httpapi.Register(api, httpapi.Operation{
		Method:      nethttp.MethodGet,
		Path:        "/api/v1/storage/repositories/{id}/verifications/{operation_id}",
		Summary:     "Get repository scan operation",
		Description: "Return one durable Repository scan operation by immutable operation ID.",
		Tags:        repoTags,
		Access:      httpapi.Read,
		Success:     "Repository scan operation retrieved successfully",
		Problems:    []httpapi.Problem{{Status: nethttp.StatusNotFound, Description: "Scan operation not found"}},
	}, read(reads, one))
	httpapi.Register(api, httpapi.Operation{
		Method:      nethttp.MethodPost,
		Path:        "/api/v1/storage/repositories/{id}/verifications/{operation_id}/cancel",
		Summary:     "Cancel repository scan operation",
		Description: "Request cancellation of one exact Repository scan. A queued scan ends at once; a running scan stops at its next turn and marks nothing further missing.",
		Tags:        repoTags,
		Access:      httpapi.Write,
		Success:     "Repository scan cancellation requested",
		Problems:    []httpapi.Problem{{Status: nethttp.StatusNotFound, Description: "Scan operation not found"}},
	}, write(writes, cancel))
	httpapi.Register(api, httpapi.Operation{
		Method:      nethttp.MethodGet,
		Path:        "/api/v1/storage/repositories/{id}/verifications",
		Summary:     "List repository scans",
		Description: "List recent scan runs for a repository.",
		Tags:        repoTags,
		Access:      httpapi.Read,
		Success:     "Repository scan runs retrieved successfully",
	}, read(reads, list))
}

func read[I, O any](reads Reads, f func(Reads, *httpapi.Call, *I) (*O, error)) func(*httpapi.Call, *I) (*O, error) {
	return func(c *httpapi.Call, in *I) (*O, error) { return f(reads, c, in) }
}

func write[I, O any](writes Writes, f func(Writes, *httpapi.Call, *I) (*O, error)) func(*httpapi.Call, *I) (*O, error) {
	return func(c *httpapi.Call, in *I) (*O, error) { return f(writes, c, in) }
}

// ---- inputs and outputs (legacy: verifications.go:16-33) ----

// RepositoryPath names the Repository (legacy: repositories.go:18-20).
type RepositoryPath struct {
	ID string `path:"id" doc:"Repository UUID"`
}

// ScanPath names one scan of a Repository.
type ScanPath struct {
	ID          string `path:"id" doc:"Repository UUID"`
	OperationID string `path:"operation_id" doc:"Scan operation UUID"`
}

// ListScansInput is a page of a Repository's scans. Out-of-range values keep
// the scanner's clamp: a limit outside 1-100 is 20, a negative offset 0.
type ListScansInput struct {
	ID     string `path:"id" doc:"Repository UUID"`
	Limit  int32  `query:"limit" default:"20" doc:"Limit"`
	Offset int32  `query:"offset" default:"0" doc:"Offset"`
}

// ScanQueuedOutput is the scan a request queued or joined.
type ScanQueuedOutput struct{ Body RepositoryScanQueuedDTO }

// ScanRunOutput is one scan.
type ScanRunOutput struct{ Body RepositoryScanRunDTO }

// ScanRunListOutput is a page of scans.
type ScanRunListOutput struct{ Body RepositoryScanRunListDTO }

// ---- the DTOs, field for field and tag for tag the old server's (legacy:
// api/storage/types.go:483-528) ----

// RepositoryScanQueuedDTO is the scan a verification request queued or
// joined.
type RepositoryScanQueuedDTO struct {
	OperationID  string `json:"operation_id" example:"550e8400-e29b-41d4-a716-446655440000"`
	RepositoryID string `json:"repository_id" example:"550e8400-e29b-41d4-a716-446655440000"`
	// Mode is the scan trigger: manual, periodic, watcher, startup, or settle.
	Mode      string `json:"mode" example:"manual" enum:"manual,periodic,watcher,startup,settle"`
	Status    string `json:"status" example:"queued"`
	Inserted  bool   `json:"inserted" example:"true"`
	Coalesced bool   `json:"coalesced" example:"false"`
}

// ProblemReferenceDTO is the Problem reference of a scan that did not
// complete: repository/scan-failed or repository/scan-incomplete (legacy:
// api/problem/problem.go:483-495).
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

// RepositoryScanRunDTO is one scan of the repository index. Counters are
// incremental: seen entries, new and changed entries, hashed files, entries
// marked missing, restored, removed as moves, deferred inside the settle
// window, and read errors.
type RepositoryScanRunDTO struct {
	OperationID  string `json:"operation_id" example:"550e8400-e29b-41d4-a716-446655440000"`
	RepositoryID string `json:"repository_id" example:"550e8400-e29b-41d4-a716-446655440000"`
	// Mode is the scan trigger: manual, periodic, watcher, startup, or settle.
	Mode        string  `json:"mode" example:"manual" enum:"manual,periodic,watcher,startup,settle"`
	RequestedBy *string `json:"requested_by,omitempty" example:"edwin"`
	// ScopePath is the scanned subtree; empty means the whole repository.
	ScopePath             string               `json:"scope_path" example:""`
	Status                string               `json:"status" example:"completed" enum:"queued,walking,sweeping,completed,offline,failed,cancelled"`
	CreatedAt             time.Time            `json:"created_at"`
	StartedAt             *time.Time           `json:"started_at,omitempty"`
	FinishedAt            *time.Time           `json:"finished_at,omitempty"`
	Seen                  int64                `json:"seen" example:"1200"`
	NewEntries            int64                `json:"new_entries" example:"12"`
	Changed               int64                `json:"changed" example:"3"`
	Hashed                int64                `json:"hashed" example:"15"`
	BytesHashed           int64                `json:"bytes_hashed" example:"524288"`
	Missing               int64                `json:"missing" example:"1"`
	Restored              int64                `json:"restored" example:"0"`
	Moved                 int64                `json:"moved" example:"2"`
	Deferred              int64                `json:"deferred" example:"0"`
	Errors                int64                `json:"errors" example:"0"`
	CancellationRequested bool                 `json:"cancellation_requested" example:"false"`
	Problem               *ProblemReferenceDTO `json:"problem,omitempty"`
}

// RepositoryScanRunListDTO lists recent scans of a Repository.
type RepositoryScanRunListDTO struct {
	Scans httpapi.List[RepositoryScanRunDTO] `json:"scans"`
}

// reference is the stable Problem Reference of a scan that failed or ended
// offline, derived from its operation id (legacy: problem.ReferenceFor).
func reference(code problem.Code, sid id.ID) *ProblemReferenceDTO {
	row, _ := problem.Lookup(code)
	return &ProblemReferenceDTO{Type: row.Type, Instance: problem.StableInstance(code, sid.String()), Retryable: true}
}

func runDTO(s scan.Scan) RepositoryScanRunDTO {
	dto := RepositoryScanRunDTO{
		OperationID: s.ID.String(), RepositoryID: s.Repository.String(), Mode: string(s.Trigger), ScopePath: s.Scope,
		Status: string(s.State), CreatedAt: s.CreatedAt, StartedAt: s.StartedAt, FinishedAt: s.FinishedAt,
		Seen: s.Counters.Seen, NewEntries: s.Counters.NewEntries, Changed: s.Counters.Changed, Hashed: s.Counters.Hashed,
		BytesHashed: s.Counters.BytesHashed, Missing: s.Counters.Missing, Restored: s.Counters.Restored,
		Moved: s.Counters.Moved, Deferred: s.Counters.Deferred, Errors: s.Counters.Errors,
		CancellationRequested: s.CancelRequested,
	}
	if s.RequestedBy != "" {
		by := s.RequestedBy
		dto.RequestedBy = &by
	}
	switch s.State {
	case scan.ScanFailed:
		dto.Problem = reference(problem.RepositoryScanFailed, s.ID)
	case scan.ScanOffline:
		dto.Problem = reference(problem.RepositoryScanIncomplete, s.ID)
	case scan.ScanNone, scan.ScanQueued, scan.ScanWalking, scan.ScanSweeping, scan.ScanCompleted, scan.ScanCancelled:
	}
	return dto
}

// notFoundOr is the old answer of a read of one scan: a scan that is not there
// is a 404, every other failure a 400 (legacy: notFoundOr(err, 400)).
func notFoundOr(err error) error {
	if errors.Is(err, scan.ErrNotFound) {
		return problem.Refuse(problem.AboutNotFound, err)
	}
	return httpapi.BadRequest(err)
}

// queue is the request of a full scan by the caller (legacy:
// verifications.go:48-70): every refusal is a 400.
func queue(svc Writes, c *httpapi.Call, in *RepositoryPath) (*ScanQueuedOutput, error) {
	var user owner.UserID
	if c.Principal != nil {
		user = c.Principal.User
	}
	q, err := svc.Queue(c, in.ID, user)
	if err != nil {
		return nil, httpapi.BadRequest(err)
	}
	s := q.Scan
	return &ScanQueuedOutput{Body: RepositoryScanQueuedDTO{
		OperationID: s.ID.String(), RepositoryID: s.Repository.String(), Mode: string(s.Trigger), Status: string(s.State),
		Inserted: !q.Coalesced, Coalesced: q.Coalesced,
	}}, nil
}

func latest(svc Reads, c *httpapi.Call, in *RepositoryPath) (*ScanRunOutput, error) {
	s, err := svc.Latest(c.Read.Reader, c.Deadline(wait.ReadSnapshot), in.ID)
	if err != nil {
		return nil, notFoundOr(err)
	}
	return &ScanRunOutput{Body: runDTO(s)}, nil
}

func one(svc Reads, c *httpapi.Call, in *ScanPath) (*ScanRunOutput, error) {
	s, err := svc.Get(c.Read.Reader, c.Deadline(wait.ReadSnapshot), in.ID, in.OperationID)
	if err != nil {
		return nil, notFoundOr(err)
	}
	return &ScanRunOutput{Body: runDTO(s)}, nil
}

func cancel(svc Writes, c *httpapi.Call, in *ScanPath) (*ScanRunOutput, error) {
	s, err := svc.Cancel(c, in.ID, in.OperationID)
	if err != nil {
		return nil, notFoundOr(err)
	}
	return &ScanRunOutput{Body: runDTO(s)}, nil
}

func list(svc Reads, c *httpapi.Call, in *ListScansInput) (*ScanRunListOutput, error) {
	scans, err := svc.List(c.Read.Reader, c.Deadline(wait.ReadSnapshot), in.ID, int64(in.Limit), int64(in.Offset))
	if err != nil {
		return nil, httpapi.BadRequest(err)
	}
	out := make(httpapi.List[RepositoryScanRunDTO], 0, len(scans))
	for _, s := range scans {
		out = append(out, runDTO(s))
	}
	return &ScanRunListOutput{Body: RepositoryScanRunListDTO{Scans: out}}, nil
}
