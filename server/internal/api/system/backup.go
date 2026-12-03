package system

import (
	"context"
	"errors"
	"log"
	"net/http"
	"net/url"
	"os"
	"strings"

	"server/internal/api/httpx"
	"server/internal/api/problem"
	"server/internal/system"

	"github.com/danielgtaylor/huma/v2"
)

// Database-backup administration (Settings → Server). Every filename from
// the client goes through BackupService.ResolvePath, which accepts only
// names matching the backup filename grammar: path traversal is rejected
// by construction.

type backupNamePath struct {
	Name string `path:"name" doc:"Backup file name"`
}

type restoreOperationPath struct {
	ID string `path:"id" doc:"Restore operation ID"`
}

type backupListOutput struct{ Body BackupListDTO }

type backupMessageOutput struct{ Body httpx.SuccessResponse }

type restoreOperationOutput struct{ Body RestoreOperationDTO }

func registerBackups(api huma.API, deps Deps) {
	httpx.Register(api, httpx.Operation{
		Method:      http.MethodGet,
		Path:        "/api/v1/settings/backups",
		Summary:     "List database backups",
		Description: "List SQLite snapshots (routine backups and restore points), newest first.",
		Tags:        []string{"settings"},
		Guards:      settingsGuards,
		Success:     "Backups listed successfully",
		Problems: []httpx.Problem{
			{Status: http.StatusUnauthorized, Description: "Unauthorized"},
			{Status: http.StatusInternalServerError, Description: "Internal server error"},
		},
	}, func(ctx context.Context, _ *struct{}) (*backupListOutput, error) {
		entries, err := deps.Backups.List(ctx)
		if err != nil {
			return nil, err
		}
		return &backupListOutput{Body: ToBackupListDTO(entries)}, nil
	})

	httpx.Register(api, httpx.Operation{
		Method:      http.MethodPost,
		Path:        "/api/v1/settings/backups",
		Summary:     "Create a database backup now",
		Description: "Enqueue an immediate SQLite snapshot; it appears in the list when the job finishes.",
		Tags:        []string{"settings"},
		Guards:      settingsGuards,
		Status:      http.StatusAccepted,
		Success:     "Backup enqueued",
		Problems: []httpx.Problem{
			{Status: http.StatusUnauthorized, Description: "Unauthorized"},
			{Status: http.StatusInternalServerError, Description: "Internal server error"},
		},
	}, func(ctx context.Context, _ *struct{}) (*backupMessageOutput, error) {
		if err := deps.Backups.TriggerNow(ctx); err != nil {
			return nil, err
		}
		return &backupMessageOutput{Body: httpx.SuccessResponse{Message: "backup enqueued"}}, nil
	})

	httpx.Register(api, httpx.Operation{
		Method:      http.MethodGet,
		Path:        "/api/v1/settings/backups/{name}/download",
		Summary:     "Download a database backup",
		Description: "Download one standalone SQLite snapshot.",
		Tags:        []string{"settings"},
		Guards:      settingsGuards,
		Success:     "Backup file",
		Stream:      []string{"application/octet-stream"},
		Problems: []httpx.Problem{
			{Status: http.StatusBadRequest, Description: "Invalid backup name"},
			{Status: http.StatusUnauthorized, Description: "Unauthorized"},
			{Status: http.StatusNotFound, Description: "Backup not found"},
		},
	}, func(ctx context.Context, input *backupNamePath) (*huma.StreamResponse, error) {
		path, err := deps.Backups.ResolvePath(input.Name)
		if err != nil {
			return nil, httpx.Fail(ctx, problem.About(http.StatusBadRequest, err))
		}
		return httpx.Stream(func(w http.ResponseWriter, r *http.Request) {
			w.Header().Set("Content-Disposition", attachmentDisposition(input.Name))
			http.ServeFile(w, r, path)
		}), nil
	})

	httpx.Register(api, httpx.Operation{
		Method:      http.MethodDelete,
		Path:        "/api/v1/settings/backups/{name}",
		Summary:     "Delete a database backup",
		Description: "Delete one SQLite snapshot and its manifest from the backups directory.",
		Tags:        []string{"settings"},
		Guards:      settingsGuards,
		Success:     "Backup deleted",
		Problems: []httpx.Problem{
			{Status: http.StatusBadRequest, Description: "Invalid backup name"},
			{Status: http.StatusUnauthorized, Description: "Unauthorized"},
			{Status: http.StatusInternalServerError, Description: "Internal server error"},
		},
	}, func(ctx context.Context, input *backupNamePath) (*backupMessageOutput, error) {
		if err := deps.Backups.Delete(ctx, input.Name); err != nil {
			if errors.Is(err, system.ErrInvalidBackupName) {
				return nil, httpx.Fail(ctx, problem.About(http.StatusBadRequest, err))
			}
			return nil, err
		}
		return &backupMessageOutput{Body: httpx.SuccessResponse{Message: "backup deleted"}}, nil
	})

	httpx.Register(api, httpx.Operation{
		Method:      http.MethodPost,
		Path:        "/api/v1/settings/backups/{name}/restore",
		Summary:     "Restore a database backup",
		Description: "Validate and stage the named SQLite snapshot. The accepted operation continues across a runtime restart; poll the returned operation ID for completion or rollback.",
		Tags:        []string{"settings"},
		Guards:      settingsGuards,
		Status:      http.StatusAccepted,
		Success:     "Restore accepted",
		StreamJSON:  RestoreOperationDTO{},
		Problems: []httpx.Problem{
			{Status: http.StatusBadRequest, Description: "Invalid backup name"},
			{Status: http.StatusUnauthorized, Description: "Unauthorized"},
			{Status: http.StatusConflict, Description: "Another restore is already in progress"},
			{Status: http.StatusInternalServerError, Description: "Restore could not be staged"},
		},
	}, func(ctx context.Context, input *backupNamePath) (*huma.StreamResponse, error) {
		operation, err := deps.Backups.Restore(ctx, input.Name)
		if err != nil {
			switch {
			case errors.Is(err, system.ErrInvalidBackupName):
				return nil, httpx.Fail(ctx, problem.About(http.StatusBadRequest, err))
			case errors.Is(err, system.ErrRestoreInProgress):
				return nil, httpx.Fail(ctx, problem.About(http.StatusConflict, err))
			default:
				return nil, err
			}
		}
		// The receipt is flushed before the runtime generation begins
		// draining, so the client always learns the operation it polls.
		return httpx.JSONStream(http.StatusAccepted, ToRestoreOperationDTO(operation), func() {
			if err := deps.Backups.RestartRestore(operation.ID); err != nil {
				// The operation receipt is already on the wire. Preserve the
				// real error in server logs; the durable operation endpoint
				// remains the user-facing source.
				log.Printf("failed to restart into restore operation %s: %v", operation.ID, err)
			}
		}), nil
	})

	httpx.Register(api, httpx.Operation{
		Method:      http.MethodGet,
		Path:        "/api/v1/settings/backup-restores/latest",
		Summary:     "Get latest database restore operation",
		Description: "Return the latest durable restore receipt, if one exists.",
		Tags:        []string{"settings"},
		Guards:      settingsGuards,
		Success:     "Latest restore operation",
		Problems: []httpx.Problem{
			{Status: http.StatusUnauthorized, Description: "Unauthorized"},
			{Status: http.StatusNotFound, Description: "No restore operation exists"},
			{Status: http.StatusInternalServerError, Description: "Restore operation could not be read"},
		},
	}, func(ctx context.Context, _ *struct{}) (*restoreOperationOutput, error) {
		operation, err := deps.Backups.LatestRestoreOperation(ctx)
		if err != nil {
			return nil, restoreReadFailure(ctx, err)
		}
		return &restoreOperationOutput{Body: ToRestoreOperationDTO(operation)}, nil
	})

	httpx.Register(api, httpx.Operation{
		Method:      http.MethodGet,
		Path:        "/api/v1/settings/backup-restores/{id}",
		Summary:     "Get database restore operation",
		Description: "Return the latest durable phase for an accepted restore operation, including completion or successful rollback after a runtime restart.",
		Tags:        []string{"settings"},
		Guards:      settingsGuards,
		Success:     "Restore operation",
		Problems: []httpx.Problem{
			{Status: http.StatusUnauthorized, Description: "Unauthorized"},
			{Status: http.StatusNotFound, Description: "Restore operation not found"},
			{Status: http.StatusInternalServerError, Description: "Restore operation could not be read"},
		},
	}, func(ctx context.Context, input *restoreOperationPath) (*restoreOperationOutput, error) {
		operation, err := deps.Backups.GetRestoreOperation(ctx, input.ID)
		if err != nil {
			return nil, restoreReadFailure(ctx, err)
		}
		return &restoreOperationOutput{Body: ToRestoreOperationDTO(operation)}, nil
	})
}

// restoreReadFailure is a 404 for a restore receipt that does not exist.
func restoreReadFailure(ctx context.Context, err error) error {
	if os.IsNotExist(err) {
		return httpx.Fail(ctx, problem.About(http.StatusNotFound, err))
	}
	return err
}

// attachmentDisposition names a download as gin's FileAttachment did: a
// quoted ASCII filename, or the RFC 5987 form for any other name.
func attachmentDisposition(name string) string {
	for _, r := range name {
		if r > 0x7f {
			return `attachment; filename*=UTF-8''` + url.QueryEscape(name)
		}
	}
	return `attachment; filename="` + quoteEscaper.Replace(name) + `"`
}

var quoteEscaper = strings.NewReplacer(`\`, `\\`, `"`, `\"`)
