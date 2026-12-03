package storage

import (
	"context"
	"net/http"
	"strconv"
	"strings"
	"time"

	"server/internal/api/httpx"
	"server/internal/api/problem"
	"server/internal/catalog/repo"
	"server/internal/storage/scan"

	"github.com/danielgtaylor/huma/v2"
)

type scanPath struct {
	ID          string `path:"id" doc:"Repository UUID"`
	OperationID string `path:"operation_id" doc:"Scan operation UUID"`
}

type listScansInput struct {
	ID string `path:"id" doc:"Repository UUID"`
	// Out-of-range values keep the scanner's clamp: a limit outside 1-100
	// is 20, a negative offset 0.
	Limit  int32 `query:"limit" default:"20" doc:"Limit"`
	Offset int32 `query:"offset" default:"0" doc:"Offset"`
}

type scanQueuedOutput struct{ Body RepositoryScanQueuedDTO }

type scanRunOutput struct{ Body RepositoryScanRunDTO }

type scanRunListOutput struct{ Body RepositoryScanRunListDTO }

func registerVerifications(api huma.API, deps Deps) {
	httpx.Register(api, httpx.Operation{
		Method:      http.MethodPost,
		Path:        "/api/v1/storage/repositories/{id}/verifications",
		Summary:     "Queue repository scan",
		Description: "Queue a full scan of a repository. A request joins a scan that is already queued.",
		Tags:        repoTags,
		Guards:      adminGuards,
		Success:     "Repository scan queued successfully",
		Problems: []httpx.Problem{
			documented(http.StatusBadRequest, "Invalid request"),
			documented(http.StatusUnauthorized, "Unauthorized"),
			documented(http.StatusForbidden, "Forbidden"),
		},
	}, func(ctx context.Context, input *repositoryPath) (*scanQueuedOutput, error) {
		user, err := httpx.RequirePrincipal(ctx)
		if err != nil {
			return nil, err
		}
		requestedBy := strings.TrimSpace(user.Username)
		if requestedBy == "" {
			requestedBy = strconv.Itoa(user.UserID)
		}
		result, err := deps.Scans.RequestScan(ctx, strings.TrimSpace(input.ID), scan.TriggerManual, requestedBy)
		if err != nil {
			return nil, httpx.Fail(ctx, problem.About(http.StatusBadRequest, err))
		}
		return &scanQueuedOutput{Body: RepositoryScanQueuedDTO{
			OperationID:  result.ScanID.String(),
			RepositoryID: result.RepositoryID.String(),
			Mode:         result.Trigger,
			Status:       result.Status,
			Inserted:     result.Inserted,
			Coalesced:    result.Coalesced,
		}}, nil
	})

	httpx.Register(api, httpx.Operation{
		Method:      http.MethodGet,
		Path:        "/api/v1/storage/repositories/{id}/verifications/latest",
		Summary:     "Get latest repository scan",
		Description: "Return the latest scan run for a repository.",
		Tags:        repoTags,
		Guards:      adminGuards,
		Success:     "Latest repository scan retrieved successfully",
		Problems:    []httpx.Problem{documented(http.StatusNotFound, "No scan run found")},
	}, func(ctx context.Context, input *repositoryPath) (*scanRunOutput, error) {
		scanRun, err := deps.Scans.GetLatestScan(ctx, strings.TrimSpace(input.ID))
		if err != nil {
			return nil, httpx.Fail(ctx, notFoundOr(err, http.StatusBadRequest))
		}
		return &scanRunOutput{Body: toRepositoryScanRunDTO(scanRun)}, nil
	})

	httpx.Register(api, httpx.Operation{
		Method:      http.MethodGet,
		Path:        "/api/v1/storage/repositories/{id}/verifications/{operation_id}",
		Summary:     "Get repository scan operation",
		Description: "Return one durable Repository scan operation by immutable operation ID.",
		Tags:        repoTags,
		Guards:      adminGuards,
		Success:     "Repository scan operation retrieved successfully",
		Problems:    []httpx.Problem{documented(http.StatusNotFound, "Scan operation not found")},
	}, func(ctx context.Context, input *scanPath) (*scanRunOutput, error) {
		scanRun, err := deps.Scans.GetScan(ctx, strings.TrimSpace(input.ID), strings.TrimSpace(input.OperationID))
		if err != nil {
			return nil, httpx.Fail(ctx, notFoundOr(err, http.StatusBadRequest))
		}
		return &scanRunOutput{Body: toRepositoryScanRunDTO(scanRun)}, nil
	})

	httpx.Register(api, httpx.Operation{
		Method:      http.MethodPost,
		Path:        "/api/v1/storage/repositories/{id}/verifications/{operation_id}/cancel",
		Summary:     "Cancel repository scan operation",
		Description: "Request cancellation of one exact Repository scan. A queued scan ends at once; a running scan stops at its next turn and marks nothing further missing.",
		Tags:        repoTags,
		Guards:      adminGuards,
		Success:     "Repository scan cancellation requested",
		Problems:    []httpx.Problem{documented(http.StatusNotFound, "Scan operation not found")},
	}, func(ctx context.Context, input *scanPath) (*scanRunOutput, error) {
		scanRun, err := deps.Scans.CancelScan(ctx, strings.TrimSpace(input.ID), strings.TrimSpace(input.OperationID))
		if err != nil {
			return nil, httpx.Fail(ctx, notFoundOr(err, http.StatusBadRequest))
		}
		return &scanRunOutput{Body: toRepositoryScanRunDTO(scanRun)}, nil
	})

	httpx.Register(api, httpx.Operation{
		Method:      http.MethodGet,
		Path:        "/api/v1/storage/repositories/{id}/verifications",
		Summary:     "List repository scans",
		Description: "List recent scan runs for a repository.",
		Tags:        repoTags,
		Guards:      adminGuards,
		Success:     "Repository scan runs retrieved successfully",
	}, func(ctx context.Context, input *listScansInput) (*scanRunListOutput, error) {
		scans, err := deps.Scans.ListScans(ctx, strings.TrimSpace(input.ID), input.Limit, input.Offset)
		if err != nil {
			return nil, httpx.Fail(ctx, problem.About(http.StatusBadRequest, err))
		}
		items := make([]RepositoryScanRunDTO, 0, len(scans))
		for _, scanRun := range scans {
			items = append(items, toRepositoryScanRunDTO(scanRun))
		}
		return &scanRunListOutput{Body: RepositoryScanRunListDTO{Scans: items}}, nil
	})
}

func toRepositoryScanRunDTO(scanRun repo.RepositoryScan) RepositoryScanRunDTO {
	var startedAt *time.Time
	if scanRun.StartedAt.Valid {
		t := scanRun.StartedAt.Time
		startedAt = &t
	}
	var finishedAt *time.Time
	if scanRun.FinishedAt.Valid {
		t := scanRun.FinishedAt.Time
		finishedAt = &t
	}
	var operationProblem *problem.Reference
	switch scanRun.Status {
	case scan.StatusFailed:
		value := problem.ReferenceFor(problem.RepositoryScanFailed, scanRun.ScanID.String(), true)
		operationProblem = &value
	case scan.StatusOffline:
		value := problem.ReferenceFor(problem.RepositoryScanIncomplete, scanRun.ScanID.String(), true)
		operationProblem = &value
	}
	return RepositoryScanRunDTO{
		OperationID: scanRun.ScanID.String(), RepositoryID: scanRun.RepositoryID.String(),
		Mode: scanRun.Trigger, RequestedBy: scanRun.RequestedBy, ScopePath: scanRun.ScopePath,
		Status: scanRun.Status, CreatedAt: scanRun.CreatedAt.Time, StartedAt: startedAt, FinishedAt: finishedAt,
		Seen: scanRun.Seen, NewEntries: scanRun.NewEntries, Changed: scanRun.Changed,
		Hashed: scanRun.Hashed, BytesHashed: scanRun.BytesHashed, Missing: scanRun.Missing,
		Restored: scanRun.Restored, Moved: scanRun.Moved, Deferred: scanRun.Deferred, Errors: scanRun.Errors,
		CancellationRequested: scanRun.CancellationRequested != 0,
		Problem:               operationProblem,
	}
}
